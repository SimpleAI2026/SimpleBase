// 文件说明：user.go — 定义控制台用户模型与 UserService（CRUD + 登录校验 + Principal 展开）
//
// 用法
//
//	NewUserService(repo UserRepository, tenantID string) *UserService
//	(s *UserService) WithClock(now func() time.Time) *UserService  // WithClock 注入时钟（测试用）
//	(s *UserService) OnChange(fn func(string))  // OnChange 设置用户和项目归属变更后的缓存失效通知
//	同包调用：GetByID() → observer.go, session.go 等；Create() → session.go, session_repository.go 等；Update() → session.go, session_repository.go 等
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/auth/user.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/limit, internal/utils/strutil
//	[同包] api_key_repository.go, cache.go, delegation.go, id.go, jwt.go 等 15 个
//	[关键引用] GetByID() ← observer.go, session.go, session_repository.go
//
// 主要符号
//
//	var ErrUserNotFound
//	var ErrUsernameTaken
//	var ErrUserDisabled
//	var ErrUserProtected
//	var ErrInvalidRole
//	var ErrWeakPassword
//	var ErrInvalidUsername
//	... 另有 36 个顶层符号
//	user.go 定义控制台用户模型与 UserService（CRUD + 登录校验 + Principal 展开）。

package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	pagelimit "github.com/linkxzhou/SimpleBase/godatabase/limit"
	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"
)

// 用户领域错误（api 层映射到 4xx）。
var (
	ErrUserNotFound     = errors.New("auth: user not found")
	ErrUsernameTaken    = errors.New("auth: username already exists")
	ErrUserDisabled     = errors.New("auth: user disabled")
	ErrUserProtected    = errors.New("auth: user is protected")
	ErrInvalidRole      = errors.New("auth: invalid role")
	ErrWeakPassword     = errors.New("auth: password too weak")
	ErrMustChangePasswd = errors.New("auth: must change password")
	// ErrInvalidUsername 表示创建账号时用户名格式不合规（见 usernamePattern）；只由 UserService.Create 返回。
	ErrInvalidUsername = errors.New("auth: invalid username")
)

// MinPasswordLength 是口令最小长度（development）。
const MinPasswordLength = 8

// weakPasswords 是常见弱口令表（§8.2.2，20 条；小写比较）。
var weakPasswords = map[string]struct{}{
	"123456": {}, "12345678": {}, "123456789": {}, "1234567890": {},
	"password": {}, "password1": {}, "password123": {}, "qwerty": {},
	"qwertyuiop": {}, "abc123": {}, "111111": {}, "000000": {},
	"admin": {}, "admin123": {}, "letmein": {}, "welcome": {},
	"monkey": {}, "dragon": {}, "iloveyou": {}, "simplebase2026": {},
}

// ValidatePassword 检查口令强度（development 口径，§8.2.2）：长度 ≥ 8。
func ValidatePassword(p string) error {
	if len(p) < MinPasswordLength {
		return ErrWeakPassword
	}
	return nil
}

// UserStatus 账号状态。
const (
	UserStatusActive   = "active"
	UserStatusDisabled = "disabled"
)

// User 是控制台账号（不含口令哈希的对外视图由 handler 裁剪）。
type User struct {
	ID                 string
	Username           string
	PasswordHash       string // 仅仓储/服务内部使用，绝不进 API/日志
	Role               Role
	DisplayName        string
	Email              string
	Status             string
	MustChangePassword bool
	CreatedBy          string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	LastLoginAt        *time.Time
	DisabledAt         *time.Time
}

// CreateUserInput 创建账号输入。
type CreateUserInput struct {
	Username    string
	Password    string
	Role        Role
	DisplayName string
	Email       string
	CreatedBy   string
}

// UpdateUserInput 改账号输入；指针字段为 nil 表示不改。
type UpdateUserInput struct {
	Role               *Role
	DisplayName        *string
	Email              *string
	Status             *string
	Password           *string
	MustChangePassword *bool
}

// UserListFilter 是分页前的平台账号筛选条件。
type UserListFilter struct {
	Keyword string
	Role    Role
	Status  string
}

// UserListPage 是一页平台账号及筛选后的完整结果数。
type UserListPage struct {
	Users      []User
	NextCursor string
	Total      int64
}

// UserRepository 抽象 sys_users / sys_project_owners 持久化。
type UserRepository interface {
	Create(ctx context.Context, u User) error
	GetByID(ctx context.Context, id string) (User, error)
	GetByUsername(ctx context.Context, username string) (User, error)
	List(ctx context.Context, limit int, cursor string, filter UserListFilter) (UserListPage, error)
	Update(ctx context.Context, u User) error
	CountByUsername(ctx context.Context, username string) (int, error)

	SetProjectOwner(ctx context.Context, projectID, userID string, at time.Time) error
	GetProjectOwner(ctx context.Context, projectID string) (string, error)
	ListProjectIDsByUser(ctx context.Context, userID string) ([]string, error)
	ListAllProjectIDs(ctx context.Context) ([]string, error)
}

// UserService 提供账号管理与登录校验。
type UserService struct {
	repo             UserRepository
	tenant           string // 默认租户（ReservedTenantID）
	now              func() time.Time
	onChange         func(string)
	onProjectsChange func()
	onWrite          func(ctx context.Context) // SYNC-01：写成功后的同步通知
}

// NewUserService 构造 UserService。
func NewUserService(repo UserRepository, tenantID string) *UserService {
	return &UserService{repo: repo, tenant: tenantID, now: time.Now}
}

// OnChange 设置用户和项目归属变更后的缓存失效通知。
func (s *UserService) OnChange(fn func(string)) {
	s.onChange = fn
}

// ProjectsChanged 在项目新增后使管理员的项目集合立即刷新。
func (s *UserService) ProjectsChanged() {
	if s.onProjectsChange != nil {
		s.onProjectsChange()
	}
}

// OnProjectsChange 注册全局项目集合变更回调。
func (s *UserService) OnProjectsChange(fn func()) {
	s.onProjectsChange = fn
}

// OnWrite 注册写成功后的同步通知（SYNC-01）：user/session 仓储直接写
// sys_users 等表，不经过 systemdb 的 notifyWrite；改密/禁用这类安全敏感
// 写若是唯一一次写入，必须在写后立即标记 catalog 待同步。
func (s *UserService) OnWrite(fn func(ctx context.Context)) {
	s.onWrite = fn
}

// written 在写成功后触发同步通知（SYNC-01）；回调异常不打断业务路径。
func (s *UserService) written(ctx context.Context) {
	if s.onWrite != nil {
		s.onWrite(ctx)
	}
}

func (s *UserService) changed(userID string) {
	if s.onChange != nil {
		s.onChange(userID)
	}
}

func normalizeUsername(u string) string { return strutil.Normalize(u) }

// usernamePattern 是新建账号用户名的格式：规整（小写、去首尾空白）后以字母或数字开头，
// 其余只含字母、数字、'_'、'.'、'-'，总长 1–64。
// 只在 Create 校验：既有账号（含历史上以其它字符创建的）的登录与更新路径不受影响。
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

// Create 创建账号。role 仅允许 admin|user（禁止建第二个 superadminl1）。
// 用户名不合规（含空白）返回 ErrInvalidUsername；该错误在 HTTP 层是 400，
// 不能复用 ErrInvalidCredentials（后者是 401，会被前端当作会话失效）。
func (s *UserService) Create(ctx context.Context, in CreateUserInput) (User, error) {
	uname := normalizeUsername(in.Username)
	if !usernamePattern.MatchString(uname) {
		return User{}, ErrInvalidUsername
	}
	if !in.Role.Valid() || in.Role.IsSuper() {
		return User{}, ErrInvalidRole
	}
	if err := ValidatePassword(in.Password); err != nil {
		return User{}, err
	}
	n, err := s.repo.CountByUsername(ctx, uname)
	if err != nil {
		return User{}, err
	}
	if n > 0 {
		return User{}, ErrUsernameTaken
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return User{}, err
	}
	now := s.now().UTC()
	u := User{
		ID:           newID(),
		Username:     uname,
		PasswordHash: hash,
		Role:         in.Role,
		DisplayName:  strings.TrimSpace(in.DisplayName),
		Email:        strings.TrimSpace(in.Email),
		Status:       UserStatusActive,
		CreatedBy:    in.CreatedBy,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.Create(ctx, u); err != nil {
		return User{}, err
	}
	s.written(ctx) // SYNC-01
	return u, nil
}

// GetByID / GetByUsername / List 透传仓储。
func (s *UserService) GetByID(ctx context.Context, id string) (User, error) {
	u, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *UserService) GetByUsername(ctx context.Context, username string) (User, error) {
	return s.repo.GetByUsername(ctx, normalizeUsername(username))
}

func (s *UserService) List(ctx context.Context, limit int, cursor string, filter UserListFilter) (UserListPage, error) {
	limit = pagelimit.Normalize(limit, 20, 100)
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	return s.repo.List(ctx, limit, cursor, filter)
}

// Update 修改账号。禁止把任何人升为 superadminl1；禁止改/禁用保护账号。
func (s *UserService) Update(ctx context.Context, id string, in UpdateUserInput) (User, error) {
	u, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	if u.Username == BootstrapUsername {
		// 保护账号：允许改密码/显示名，禁止改角色/状态。
		if in.Role != nil && *in.Role != u.Role {
			return User{}, ErrUserProtected
		}
		if in.Status != nil && *in.Status != u.Status {
			return User{}, ErrUserProtected
		}
	}
	if in.Role != nil {
		if !in.Role.Valid() || in.Role.IsSuper() {
			return User{}, ErrInvalidRole
		}
		u.Role = *in.Role
	}
	if in.DisplayName != nil {
		u.DisplayName = strings.TrimSpace(*in.DisplayName)
	}
	if in.Email != nil {
		u.Email = strings.TrimSpace(*in.Email)
	}
	if in.Status != nil {
		switch *in.Status {
		case UserStatusActive, UserStatusDisabled:
			u.Status = *in.Status
			if u.Status == UserStatusDisabled {
				t := s.now().UTC()
				u.DisabledAt = &t
			} else {
				u.DisabledAt = nil
			}
		default:
			return User{}, ErrInvalidRole
		}
	}
	if in.MustChangePassword != nil {
		u.MustChangePassword = *in.MustChangePassword
	}
	if in.Password != nil && *in.Password != "" {
		if err := ValidatePassword(*in.Password); err != nil {
			return User{}, err
		}
		hash, err := HashPassword(*in.Password)
		if err != nil {
			return User{}, err
		}
		u.PasswordHash = hash
		u.MustChangePassword = true
	}
	u.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, u); err != nil {
		return User{}, err
	}
	s.changed(id)
	s.written(ctx) // SYNC-01
	return u, nil
}

// Disable 软删：status=disabled。禁止禁用超管与自己（由 handler 传 actor 校验）。
func (s *UserService) Disable(ctx context.Context, id string) (User, error) {
	st := UserStatusDisabled
	return s.Update(ctx, id, UpdateUserInput{Status: &st})
}

// ChangePassword 修改自己的口令；需验旧密。
func (s *UserService) ChangePassword(ctx context.Context, id, oldPassword, newPassword string) error {
	u, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !VerifyPassword(oldPassword, u.PasswordHash) {
		return ErrInvalidCredentials
	}
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	u.MustChangePassword = false
	u.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, u); err != nil {
		return err
	}
	s.changed(id)
	s.written(ctx) // SYNC-01：改密是安全敏感写
	return nil
}

// VerifyCredentials 校验用户名口令，返回用户。错误统一语义防枚举。
func (s *UserService) VerifyCredentials(ctx context.Context, username, password string) (User, error) {
	u, err := s.repo.GetByUsername(ctx, normalizeUsername(username))
	if err != nil {
		return User{}, ErrInvalidCredentials
	}
	if !VerifyPassword(password, u.PasswordHash) {
		return User{}, ErrInvalidCredentials
	}
	if u.Status != UserStatusActive {
		return User{}, ErrUserDisabled
	}
	return u, nil
}

// MarkLogin 写入 last_login_at。
func (s *UserService) MarkLogin(ctx context.Context, id string) error {
	u, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	u.LastLoginAt = &now
	u.UpdatedAt = now
	if err := s.repo.Update(ctx, u); err != nil {
		return err
	}
	// last_login_at 会经 /auth/me 等响应展示，变更后失效 Principal 缓存
	// 同源的 sys_users 行，避免延长 TTL 后读到旧登录时间。
	s.changed(id)
	return nil
}

// AssignProjectOwner 记录项目归属（user 项目隔离）。
func (s *UserService) AssignProjectOwner(ctx context.Context, projectID, userID string) error {
	if projectID == "" || userID == "" {
		return errors.New("auth: project and user required")
	}
	if err := s.repo.SetProjectOwner(ctx, projectID, userID, s.now().UTC()); err != nil {
		return err
	}
	s.ProjectsChanged() // owner 转移时旧 owner 的权限也必须立即失效。
	return nil
}

// ProjectIDsFor 根据角色展开 Principal.ProjectIDs。
// super/admin：全部项目 + admin 系统项目；user：仅自己拥有的项目（不含 admin）。
func (s *UserService) ProjectIDsFor(ctx context.Context, u User) (map[string]struct{}, error) {
	switch u.Role {
	case RoleSuperAdmin, RoleAdmin:
		ids, err := s.repo.ListAllProjectIDs(ctx)
		if err != nil {
			return nil, err
		}
		out := make(map[string]struct{}, len(ids)+1)
		for _, id := range ids {
			out[id] = struct{}{}
		}
		out[AdminProjectID] = struct{}{}
		return out, nil
	case RoleUser:
		ids, err := s.repo.ListProjectIDsByUser(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		out := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if id == AdminProjectID {
				continue
			}
			out[id] = struct{}{}
		}
		return out, nil
	default:
		return map[string]struct{}{}, nil
	}
}

// AdminProjectID 与 catalog.ReservedSystemProjectID 保持一致（避免 auth→catalog 依赖）。
const AdminProjectID = "sb-admin"

// BootstrapUsername 是首启种子超管的用户名（production-readiness-plan §8.2.2：
// 口令不再硬编码，由调用方注入；development 未注入时用 DefaultBootstrapPassword 保持零配置）。
const BootstrapUsername = "simplebase2026"

// DefaultBootstrapPassword 仅在 development 档位未注入 SIMPLEBASE_BOOTSTRAP_PASSWORD
// 时使用；production 档位在 config.validateProduction 拒绝启动。
const DefaultBootstrapPassword = "simplebase2026"

// EnsureBootstrapUser 幂等种子超管；不存在则创建，存在则不动。
// 超管只能由此处创建（Create API 显式拒绝 superadminl1）。
// password 为注入的引导口令（§8.2.2）；空串退化为 DefaultBootstrapPassword。
func (s *UserService) EnsureBootstrapUser(ctx context.Context, password string) (User, bool, error) {
	if password == "" {
		password = DefaultBootstrapPassword
	}
	existing, err := s.repo.GetByUsername(ctx, BootstrapUsername)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, ErrUserNotFound) {
		return User{}, false, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, false, err
	}
	now := s.now().UTC()
	u := User{
		ID:                 newID(),
		Username:           BootstrapUsername,
		PasswordHash:       hash,
		Role:               RoleSuperAdmin,
		Status:             UserStatusActive,
		MustChangePassword: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.repo.Create(ctx, u); err != nil {
		if errors.Is(err, ErrUsernameTaken) {
			existing, err2 := s.repo.GetByUsername(ctx, BootstrapUsername)
			return existing, false, err2
		}
		return User{}, false, err
	}
	return u, true, nil
}
func (s *UserService) PrincipalFromUser(ctx context.Context, u User, sessionID string) (Principal, error) {
	pids, err := s.ProjectIDsFor(ctx, u)
	if err != nil {
		return Principal{}, err
	}
	return Principal{
		UserID:      u.ID,
		Username:    u.Username,
		Role:        u.Role,
		SessionID:   sessionID,
		TenantID:    s.tenant,
		ProjectIDs:  pids,
		Permissions: PermissionsForRole(u.Role),
	}, nil
}
