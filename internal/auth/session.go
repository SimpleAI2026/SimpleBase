// 文件说明：session.go — OAuth2 Password Grant 的会话签发与 JWT 校验（planv3.0 §4.3）
//
// 用法
//
//	NewSessionService(users *UserService, repo SessionRepository, secret string, cfg ...
//	(s *SessionService) OnWrite(fn func(ctx context.Context))  // OnWrite 注册写成功后的同步通知（SYNC-01）：session 仓储直接写
//	(s *SessionService) WithAuthObserver(o AuthObserver) *SessionService  // WithAuthObserver 注入认证阶段观察者（P0 诊断
//	同包调用：SessionService → middleware.go, observer.go；PrincipalFromClaims() → middleware.go, observer.go；VerifyAccess() → middleware.go
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/auth/session.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/hashx
//	[同包] api_key_repository.go, cache.go, delegation.go, id.go, jwt.go 等 15 个
//	[关键引用] SessionService ← middleware.go, observer.go
//
// 主要符号
//
//	var ErrInvalidRefreshToken
//	var ErrSessionRevoked
//	type Session struct {…}
//	type SessionRepository interface {…}
//	type LoginProvisionFunc func(context.Context, User) error
//	type TokenPair struct {…}
//	type SessionConfig struct {…}
//	... 另有 26 个顶层符号
//	session.go 实现 OAuth2 Password Grant 的会话签发与 JWT 校验（planv3.0 §4.3）。

package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase/hashx"
)

// 会话错误。
var (
	ErrInvalidRefreshToken = errors.New("auth: invalid refresh token")
	ErrSessionRevoked      = errors.New("auth: session revoked")
)

// Session 是 refresh token 会话（sys_user_sessions）。
type Session struct {
	ID               string
	UserID           string
	RefreshTokenHash string
	AccessJTI        string
	UserAgent        string
	IP               string
	ExpiresAt        time.Time
	CreatedAt        time.Time
	RevokedAt        *time.Time
}

// SessionRepository 抽象 sys_user_sessions。
type SessionRepository interface {
	Create(ctx context.Context, s Session) error
	GetByRefreshHash(ctx context.Context, hash string) (Session, error)
	GetByID(ctx context.Context, id string) (Session, error)
	Update(ctx context.Context, s Session) error
	RevokeByUser(ctx context.Context, userID string, at time.Time) error
	RevokeByIDs(ctx context.Context, ids []string, at time.Time) error
}

// LoginProvisionFunc 在登录和初始改密后的正式会话签发前准备用户默认资源。
type LoginProvisionFunc func(ctx context.Context, user User) error

// TokenPair 是登录/刷新响应中的令牌。
type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
	SessionID    string
	AccessJTI    string
}

// SessionConfig 会话 TTL。
type SessionConfig struct {
	AccessTTL  time.Duration // 默认 2h
	RefreshTTL time.Duration // 默认 168h
}

// SessionService 签发/校验 access JWT 与 refresh token。
type SessionService struct {
	users  *UserService
	repo   SessionRepository
	secret string
	cfg    SessionConfig
	now    func() time.Time

	principalMu sync.Mutex
	principals  map[string]cachedPrincipal

	// inFlightMu 保护 per-user 加载单飞表（planv5.0 §4 P1.1）。
	// 同一用户缓存未命中时只有一个 goroutine 查库，其余等待复用结果；
	// 不同用户互不阻塞，缓存读写仍走 principalMu（仅 map 操作，无 I/O）。
	inFlightMu sync.Mutex
	inFlight   map[string]*principalFlight

	// generation 是缓存失效代数：InvalidateUser/InvalidatePrincipals 前进，
	// 用于阻止「查询期间权限被改，旧结果晚到写回」（P1.1）。
	generation uint64

	// authObs 是 P0 诊断观察者（planv5.0 §4 P0.1）；nil 时全部 no-op。
	authObs AuthObserver

	// onWrite 是写成功后的同步通知（SYNC-01）；nil 时 no-op。
	onWrite func(ctx context.Context)
	// loginProvision 只用于 Login 与初始改密后的正式签发；Refresh 不调用。
	loginProvision LoginProvisionFunc
}

// written 在会话写成功后触发同步通知（SYNC-01）。
func (s *SessionService) written(ctx context.Context) {
	if s.onWrite != nil {
		s.onWrite(ctx)
	}
}

// OnWrite 注册写成功后的同步通知（SYNC-01）：session 仓储直接写
// sys_sessions，绕过 systemdb 的 notifyWrite；吊销会话（改密/禁用触发的
// RevokeAllForUser 等）需要写后标记 catalog 待同步。
func (s *SessionService) OnWrite(fn func(ctx context.Context)) {
	s.onWrite = fn
}

// principalCacheTTL 是 Principal/User 缓存的 TTL。
// planv5.0 §4 P1.1 后续：失效链路（Update/Disable/ChangePassword/MarkLogin
// → InvalidateUser；CreateProject/AssignProjectOwner → InvalidatePrincipals）
// 均即时失效并有代数保护，TTL 只是兜底；从 5s 延长到 30s 把 5s TTL 过期
// 波次的 auth_user_load 远端点查（1.4–2.4s/次）频率降为 1/6。
// 多实例部署时其他实例仍受此 TTL 兜底约束。
const principalCacheTTL = 30 * time.Second

type cachedPrincipal struct {
	principal Principal
	user      User
	expires   time.Time
	// generation 记录写入时的失效代数；回填时代数已前进则丢弃（P1.1）。
	generation uint64
}

// principalFlight 是同用户加载单飞的共享载体：owner 查库，follower 等 done。
type principalFlight struct {
	done chan struct{}
	// failure 只在 done 关闭前写入，失败的同批 follower 共用结果；
	// 下一批请求重新查库，错误不持久缓存。
	failure error
}

// NewSessionService 构造 SessionService。secret 与 API Key HMAC 盐共用。
func NewSessionService(users *UserService, repo SessionRepository, secret string, cfg SessionConfig) *SessionService {
	if cfg.AccessTTL <= 0 {
		cfg.AccessTTL = 2 * time.Hour
	}
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 7 * 24 * time.Hour
	}
	s := &SessionService{
		users:      users,
		repo:       repo,
		secret:     secret,
		cfg:        cfg,
		now:        time.Now,
		principals: make(map[string]cachedPrincipal),
		inFlight:   make(map[string]*principalFlight),
	}
	if users != nil {
		users.OnChange(s.InvalidateUser)
		users.OnProjectsChange(s.InvalidatePrincipals)
	}
	return s
}

// WithAuthObserver 注入认证阶段观察者（P0 诊断；多次调用以最后一个为准，
// 传 nil 恢复 no-op）。观察者只收到低基数标签与时长，不含凭据。
func (s *SessionService) WithAuthObserver(o AuthObserver) *SessionService {
	if o == nil {
		o = noopAuthObserver{}
	}
	s.authObs = o
	return s
}

// WithLoginProvision 注入正式会话签发前的用户默认资源供给。
func (s *SessionService) WithLoginProvision(provision LoginProvisionFunc) *SessionService {
	s.loginProvision = provision
	return s
}

// WithClock 注入时钟（测试）。
func (s *SessionService) WithClock(now func() time.Time) *SessionService {
	s.now = now
	return s
}

// HashRefresh 计算 refresh token 摘要（绝不存原文）。
func HashRefresh(raw string) string {
	return hashx.SumString(raw)
}

func newRefreshToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "rt_" + hex.EncodeToString(b), nil
}

// Login 校验口令并签发 TokenPair。must_change_password 时返回 ErrMustChangePasswd
// （handler 可单独回 423 + user，不发正式 token）。
func (s *SessionService) Login(ctx context.Context, username, password, userAgent, ip string) (User, TokenPair, error) {
	u, err := s.users.VerifyCredentials(ctx, username, password)
	if err != nil {
		return User{}, TokenPair{}, err
	}
	if u.MustChangePassword {
		return u, TokenPair{}, ErrMustChangePasswd
	}
	if err := s.provisionLogin(ctx, u); err != nil {
		return User{}, TokenPair{}, err
	}
	pair, err := s.issue(ctx, u, userAgent, ip)
	if err != nil {
		return User{}, TokenPair{}, err
	}
	_ = s.users.MarkLogin(ctx, u.ID)
	return u, pair, nil
}

// IssueAfterPasswordChange 用于强制改密后补发 token。
func (s *SessionService) IssueAfterPasswordChange(ctx context.Context, u User, userAgent, ip string) (TokenPair, error) {
	if err := s.provisionLogin(ctx, u); err != nil {
		return TokenPair{}, err
	}
	return s.issue(ctx, u, userAgent, ip)
}

func (s *SessionService) provisionLogin(ctx context.Context, u User) error {
	if s.loginProvision == nil {
		return nil
	}
	if err := s.loginProvision(ctx, u); err != nil {
		return err
	}
	if s.users != nil {
		s.users.ProjectsChanged()
	}
	return nil
}

func (s *SessionService) issue(ctx context.Context, u User, userAgent, ip string) (TokenPair, error) {
	sid := newID()
	jti := newID()
	now := s.now().UTC()
	rt, err := newRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}
	sess := Session{
		ID:               sid,
		UserID:           u.ID,
		RefreshTokenHash: HashRefresh(rt),
		AccessJTI:        jti,
		UserAgent:        userAgent,
		IP:               ip,
		ExpiresAt:        now.Add(s.cfg.RefreshTTL),
		CreatedAt:        now,
	}
	if err := s.repo.Create(ctx, sess); err != nil {
		return TokenPair{}, err
	}
	s.written(ctx) // SYNC-01
	access, err := s.signAccess(u, sid, jti, now)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:  access,
		RefreshToken: rt,
		ExpiresIn:    int64(s.cfg.AccessTTL.Seconds()),
		SessionID:    sid,
		AccessJTI:    jti,
	}, nil
}

func (s *SessionService) signAccess(u User, sid, jti string, now time.Time) (string, error) {
	return SignJWT(s.secret, JWTClaims{
		Issuer:    jwtIssuer,
		Subject:   u.ID,
		Username:  u.Username,
		Role:      string(u.Role),
		SessionID: sid,
		JWTID:     jti,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(s.cfg.AccessTTL).Unix(),
	})
}

// Refresh 轮转 refresh token：旧的作废，签发新的一对。
// 使用已撤销 refresh 重放 → 吊销该用户全部会话。
func (s *SessionService) Refresh(ctx context.Context, refreshToken, userAgent, ip string) (User, TokenPair, error) {
	if refreshToken == "" {
		return User{}, TokenPair{}, ErrInvalidRefreshToken
	}
	hash := HashRefresh(refreshToken)
	obs := s.authObs
	if obs == nil {
		obs = noopAuthObserver{}
	}
	sessStart := time.Now()
	sess, err := s.repo.GetByRefreshHash(ctx, hash)
	obs.ObserveAuthStage(ctx, AuthStageSessionLoad, time.Since(sessStart))
	if err != nil {
		return User{}, TokenPair{}, ErrInvalidRefreshToken
	}
	now := s.now().UTC()
	if sess.RevokedAt != nil {
		// 重放检测：吊销该用户全部会话。
		_ = s.repo.RevokeByUser(ctx, sess.UserID, now)
		return User{}, TokenPair{}, ErrSessionRevoked
	}
	if now.After(sess.ExpiresAt) {
		return User{}, TokenPair{}, ErrInvalidRefreshToken
	}
	userStart := time.Now()
	u, err := s.users.GetByID(withUserReadObserver(ctx, obs), sess.UserID)
	obs.ObserveAuthStage(ctx, AuthStageUserLoad, time.Since(userStart))
	if err != nil {
		return User{}, TokenPair{}, ErrInvalidRefreshToken
	}
	if u.Status != UserStatusActive {
		return User{}, TokenPair{}, ErrUserDisabled
	}

	// 轮转：旧会话作废，发新会话。
	rev := now
	sess.RevokedAt = &rev
	updStart := time.Now()
	if err := s.repo.Update(ctx, sess); err != nil {
		return User{}, TokenPair{}, err
	}
	obs.ObserveAuthStage(ctx, AuthStageSessionUpdate, time.Since(updStart))
	issueStart := time.Now()
	pair, err := s.issue(ctx, u, userAgent, ip)
	obs.ObserveAuthStage(ctx, AuthStageSessionIssue, time.Since(issueStart))
	if err != nil {
		return User{}, TokenPair{}, err
	}
	return u, pair, nil
}

// Logout 吊销当前会话；refreshToken 为空时按 sessionID 吊销。
func (s *SessionService) Logout(ctx context.Context, sessionID, refreshToken string) error {
	now := s.now().UTC()
	if refreshToken != "" {
		sess, err := s.repo.GetByRefreshHash(ctx, HashRefresh(refreshToken))
		if err != nil {
			return nil
		}
		sess.RevokedAt = &now
		return s.repo.Update(ctx, sess)
	}
	if sessionID == "" {
		return nil
	}
	sess, err := s.repo.GetByID(ctx, sessionID)
	if err != nil {
		return nil
	}
	sess.RevokedAt = &now
	if err := s.repo.Update(ctx, sess); err != nil {
		return err
	}
	s.written(ctx) // SYNC-01
	return nil
}

// RevokeAllForUser 吊销用户全部会话（禁用/删用户/改密）。
func (s *SessionService) RevokeAllForUser(ctx context.Context, userID string) error {
	err := s.repo.RevokeByUser(ctx, userID, s.now().UTC())
	if err == nil {
		s.written(ctx) // SYNC-01
	}
	s.InvalidateUser(userID)
	return err
}

// InvalidateUser 在账号或项目权限变更后移除已缓存的身份。
// 代数 +1 使仍在途的旧查询结果失效（P1.1）。
func (s *SessionService) InvalidateUser(userID string) {
	s.principalMu.Lock()
	delete(s.principals, userID)
	s.generation++
	s.principalMu.Unlock()
}

// InvalidatePrincipals 用于项目集合变动时清空身份缓存。
func (s *SessionService) InvalidatePrincipals() {
	s.principalMu.Lock()
	clear(s.principals)
	s.generation++
	s.principalMu.Unlock()
}

// VerifyAccess 校验 access JWT（签名+exp），不查库。
// 用户 status 校验由 PrincipalFromClaims 负责（缓存未命中时查 sys_users）。
func (s *SessionService) VerifyAccess(token string) (JWTClaims, error) {
	return VerifyJWT(s.secret, token, s.now().UTC())
}

// PrincipalFromClaims 载入用户并展开 Principal；disabled/缺失返回错误。
// P1.1（planv5.0 §4 P1.1）：全局锁内只做 map 查询/回填，库 I/O 移到锁外；
// 同用户未命中单飞共享一次加载，不同用户并行认证互不阻塞；失效代数
// 阻止查询期间权限变更后旧结果写回；错误不缓存。
func (s *SessionService) PrincipalFromClaims(ctx context.Context, claims JWTClaims) (Principal, error) {
	obs := s.authObs
	if obs == nil {
		obs = noopAuthObserver{}
	}

	// 快路径：锁内仅 map 查询。
	lockStart := time.Now()
	s.principalMu.Lock()
	if entry, ok := s.principals[claims.Subject]; ok && s.now().Before(entry.expires) {
		p := entry.principal
		s.principalMu.Unlock()
		obs.ObserveAuthStage(ctx, AuthStageLockWait, time.Since(lockStart))
		p.SessionID = claims.SessionID
		p.AccessJTI = claims.JWTID
		obs.ObserveAuthCache(ctx, AuthCacheHit)
		return p, nil
	}
	s.principalMu.Unlock()
	obs.ObserveAuthStage(ctx, AuthStageLockWait, time.Since(lockStart))
	obs.ObserveAuthCache(ctx, AuthCacheMiss)

	// 同用户单飞：抢先者加载，后来者等待结果。不同用户各自独立加载。
	flight, owner := s.joinFlight(claims.Subject)
	if !owner {
		waitStart := time.Now()
		select {
		case <-ctx.Done():
			obs.ObserveAuthStage(ctx, AuthStageFlightWait, time.Since(waitStart))
			return Principal{}, ctx.Err()
		case <-flight.done:
			obs.ObserveAuthStage(ctx, AuthStageFlightWait, time.Since(waitStart))
		}
		if err := ctx.Err(); err != nil {
			return Principal{}, err
		}
		if flight.failure != nil {
			return Principal{}, flight.failure
		}
		s.principalMu.Lock()
		entry, ok := s.principals[claims.Subject]
		p := entry.principal
		valid := ok && s.now().Before(entry.expires)
		s.principalMu.Unlock()
		if !valid {
			// 权限变更期间 owner 的结果不可缓存；改由新一轮单飞加载。
			return s.PrincipalFromClaims(ctx, claims)
		}
		p.SessionID = claims.SessionID
		p.AccessJTI = claims.JWTID
		return p, nil
	}

	loadStart := time.Now()
	p, err := s.loadPrincipal(ctx, claims, obs)
	obs.ObserveAuthStage(ctx, AuthStageFlightLoad, time.Since(loadStart))
	s.inFlightMu.Lock()
	flight.failure = err
	delete(s.inFlight, claims.Subject)
	close(flight.done)
	s.inFlightMu.Unlock()
	return p, err
}

// joinFlight 返回该用户的单飞载体与是否为 owner（负责加载）。
func (s *SessionService) joinFlight(userID string) (*principalFlight, bool) {
	s.inFlightMu.Lock()
	defer s.inFlightMu.Unlock()
	if f, ok := s.inFlight[userID]; ok {
		return f, false
	}
	f := &principalFlight{done: make(chan struct{})}
	s.inFlight[userID] = f
	return f, true
}

// loadPrincipal 在锁外完成查用户与项目集展开，并按当前代数回填缓存。
// 加载开始前记录失效代数，回填时代数已前进则丢弃（权限已变更，不得写回）；
// 本次响应仍返回刚读出的数据，可见性不劣于改前路径。
func (s *SessionService) loadPrincipal(ctx context.Context, claims JWTClaims, obs AuthObserver) (Principal, error) {
	s.principalMu.Lock()
	gen := s.generation
	s.principalMu.Unlock()

	loadStart := time.Now()
	u, err := s.users.GetByID(withUserReadObserver(ctx, obs), claims.Subject)
	obs.ObserveAuthStage(ctx, AuthStageUserLoad, time.Since(loadStart))
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	if u.Status != UserStatusActive {
		return Principal{}, ErrUserDisabled
	}
	expandStart := time.Now()
	p, err := s.users.PrincipalFromUser(ctx, u, claims.SessionID)
	obs.ObserveAuthStage(ctx, AuthStageProjectExpand, time.Since(expandStart))
	if err != nil {
		return Principal{}, err
	}
	s.principalMu.Lock()
	if s.generation == gen {
		if len(s.principals) >= 256 {
			clear(s.principals)
		}
		s.principals[claims.Subject] = cachedPrincipal{principal: p, user: u, expires: s.now().Add(principalCacheTTL), generation: gen}
	}
	s.principalMu.Unlock()
	p.AccessJTI = claims.JWTID
	return p, nil
}

// CachedUser 返回 Principal 缓存条目内同源的 sys_users 行（P1.3）。
// 新鲜度与 Principal 完全一致：30s TTL + OnChange/Disable 即时失效；
// 未命中或已过期返回 false，调用方回查仓储。禁用用户的条目在
// 加载时即被拒且失效链路清缓存，不会经此返回。
func (s *SessionService) CachedUser(userID string) (User, bool) {
	s.principalMu.Lock()
	entry, ok := s.principals[userID]
	valid := ok && s.now().Before(entry.expires)
	s.principalMu.Unlock()
	if !valid {
		return User{}, false
	}
	return entry.user, true
}
