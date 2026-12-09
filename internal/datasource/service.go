// 文件说明：service.go — 外部 SQL 数据源的挂接、拨号与探测
//
// 用法
//
//	svc := datasource.NewService(repo, drivers).WithHostPolicy(policy)
//	ds, err := svc.Attach(ctx, projectID, input)
//	conn, release, err := svc.Dial(ctx, ds)
//
// 调用架构
//
//	[上游] internal/api（挂接 / SQL 路由）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/datasource/service.go
//	         │ 依赖
//	         ▼
//	[下游] internal/datasource（模型）、internal/systemdb（目录，经仓储接口）
//
// 主要符号
//
//	type Repository interface {…}
//	type Service struct{…}
//	NewService / WithHostPolicy / Attach / Detach / List / Get / Dial / Probe / ProbeDatabases
package datasource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/linkxzhou/SimpleBase/godatabase/sqldrivers"
)

// Repository 是外部数据源目录的仓储接口（systemdb 提供 SQL 实现）。
type Repository interface {
	List(ctx context.Context, projectID string) ([]DataSource, error)
	Get(ctx context.Context, projectID, id string) (DataSource, error)
	Upsert(ctx context.Context, ds DataSource) error
	Delete(ctx context.Context, projectID, id string) error
	ResolveCredential(ctx context.Context, projectID, ref string) (string, error)
}

// DriverOpener 打开一个外部数据源连接池。driverName 为 "postgres" 或 "mysql"。
type DriverOpener func(driverName, dsn string) (*sql.DB, error)

// Service 管理外部 SQL 数据源。
type Service struct {
	repo      Repository
	open      DriverOpener
	policy    HostPolicy
	lookupIP  func(ctx context.Context, host string) ([]net.IPAddr, error)
	now       func() time.Time
	statement time.Duration
}

// NewService 构造服务。open 为 nil 时使用 sql.Open。
func NewService(repo Repository, open DriverOpener) *Service {
	if open == nil {
		open = func(driverName, dsn string) (*sql.DB, error) { return sqldrivers.Open(driverName, dsn) }
	}
	return &Service{
		repo:      repo,
		open:      open,
		policy:    DefaultHostPolicy,
		lookupIP:  net.DefaultResolver.LookupIPAddr,
		now:       time.Now,
		statement: DefaultStatementTimeout,
	}
}

// WithHostPolicy 替换出网地址策略（放行内网时使用 AllowAllHosts）。
func (s *Service) WithHostPolicy(policy HostPolicy) *Service {
	if policy != nil {
		s.policy = policy
	}
	return s
}

// WithStatementTimeout 设置单条语句超时。
func (s *Service) WithStatementTimeout(d time.Duration) *Service {
	if d > 0 {
		s.statement = d
	}
	return s
}

// List 列出项目的外部数据源。
func (s *Service) List(ctx context.Context, projectID string) ([]DataSource, error) {
	return s.repo.List(ctx, projectID)
}

// Get 读取一个外部数据源。
func (s *Service) Get(ctx context.Context, projectID, id string) (DataSource, error) {
	return s.repo.Get(ctx, projectID, id)
}

// Attach 挂接外部数据源：校验入参 → 出网校验 → 探测 → 落库。
// 探测失败时拒绝挂接（不写入就绪状态）。
func (s *Service) Attach(ctx context.Context, projectID string, in AttachInput) (DataSource, error) {
	if err := in.Validate(); err != nil {
		return DataSource{}, err
	}
	existing, err := s.repo.List(ctx, projectID)
	if err != nil {
		return DataSource{}, err
	}
	if len(existing) >= MaxPerProject {
		return DataSource{}, ErrLimitReached
	}
	if err := s.checkHost(ctx, in.Host); err != nil {
		return DataSource{}, err
	}
	ds := DataSource{
		ID:            uuid.NewString(),
		ProjectID:     projectID,
		Kind:          in.Kind,
		Host:          in.Host,
		Port:          in.Port,
		Database:      in.Database,
		Username:      in.Username,
		CredentialRef: in.CredentialRef,
		Password:      in.Password,
		ReadOnly:      *in.ReadOnly,
		Status:        "ready",
		CreatedAt:     s.now().UTC(),
		UpdatedAt:     s.now().UTC(),
	}
	if ds.CredentialRef == "" {
		ds.CredentialRef = uuid.NewString()
	}
	if ds.Password == "" {
		secret, err := s.repo.ResolveCredential(ctx, projectID, ds.CredentialRef)
		if err != nil {
			return DataSource{}, err
		}
		if secret == "" {
			return DataSource{}, ErrMissingSecret
		}
		ds.Password = secret
	}
	if err := s.Probe(ctx, ds); err != nil {
		return DataSource{}, err
	}
	if err := s.repo.Upsert(ctx, ds); err != nil {
		return DataSource{}, err
	}
	return ds, nil
}

// Detach 移除外部数据源。
func (s *Service) Detach(ctx context.Context, projectID, id string) error {
	return s.repo.Delete(ctx, projectID, id)
}

// Probe 建立一次连接并 Ping，验证凭据与可达性。
func (s *Service) Probe(ctx context.Context, ds DataSource) error {
	db, err := s.openAndPing(ctx, ds)
	if err != nil {
		return err
	}
	defer db.Close()
	return nil
}

// ProbeDatabases 验证连接并返回账号可访问的数据库，不保存数据源或凭据。
func (s *Service) ProbeDatabases(ctx context.Context, projectID string, in AttachInput) ([]string, error) {
	if err := in.validate(false); err != nil {
		return nil, err
	}
	if err := s.checkHost(ctx, in.Host); err != nil {
		return nil, err
	}
	ds := DataSource{
		Kind: in.Kind, Host: in.Host, Port: in.Port, Database: in.Database,
		Username: in.Username, Password: in.Password, CredentialRef: in.CredentialRef,
	}
	if ds.Database == "" {
		if ds.Kind == KindPostgres {
			ds.Database = "postgres"
		} else {
			ds.Database = "information_schema"
		}
	}
	if ds.Password == "" {
		secret, err := s.repo.ResolveCredential(ctx, projectID, ds.CredentialRef)
		if err != nil {
			return nil, err
		}
		if secret == "" {
			return nil, ErrMissingSecret
		}
		ds.Password = secret
	}
	db, err := s.openAndPing(ctx, ds)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	query := `SELECT schema_name FROM information_schema.schemata ORDER BY schema_name LIMIT 200`
	if ds.Kind == KindPostgres {
		query = `SELECT datname FROM pg_database WHERE datistemplate = false AND has_database_privilege(datname, 'CONNECT') ORDER BY datname LIMIT 200`
	}
	queryCtx, cancel := context.WithTimeout(ctx, s.StatementTimeout())
	defer cancel()
	rows, err := db.QueryContext(queryCtx, query)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	defer rows.Close()
	databases := make([]string, 0)
	for rows.Next() {
		if len(databases) >= 200 {
			break
		}
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
		}
		databases = append(databases, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	return databases, nil
}

func (s *Service) openAndPing(ctx context.Context, ds DataSource) (*sql.DB, error) {
	dsn, err := ds.DSN()
	if err != nil {
		return nil, err
	}
	db, err := s.open(string(ds.Kind), dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, DefaultConnectTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	return db, nil
}

// Conn 是一次拨号得到的连接池；用完必须 Release。
type Conn struct {
	DB      *sql.DB
	Dialect Kind
	// ReadOnly 为 true 时，查询在数据库只读事务内执行。
	ReadOnly bool
	tx       *sql.Tx
}

// QueryContext 在只读数据源上开启只读事务后查询，其他数据源直接查询。
func (c *Conn) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if c != nil && c.ReadOnly {
		if c.tx == nil {
			tx, err := c.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				return nil, err
			}
			c.tx = tx
		}
		return c.tx.QueryContext(ctx, query, args...)
	}
	return c.DB.QueryContext(ctx, query, args...)
}

// Release 回滚只读事务并关闭连接池。
func (c *Conn) Release() {
	if c != nil && c.tx != nil {
		_ = c.tx.Rollback()
		c.tx = nil
	}
	if c != nil && c.DB != nil {
		_ = c.DB.Close()
	}
}

// Dial 打开数据源连接池。每次 SQL 请求拨号并在请求结束后关闭，
// 避免把外部凭据长期保存在内存连接池中。
func (s *Service) Dial(ctx context.Context, ds DataSource) (*Conn, error) {
	if err := s.checkHost(ctx, ds.Host); err != nil {
		return nil, err
	}
	dsn, err := ds.DSN()
	if err != nil {
		return nil, err
	}
	db, err := s.open(string(ds.Kind), dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetMaxOpenConns(2)
	return &Conn{DB: db, Dialect: ds.Kind, ReadOnly: ds.ReadOnly}, nil
}

// StatementTimeout 返回单条语句超时。
func (s *Service) StatementTimeout() time.Duration { return s.statement }

// checkHost 解析主机名并逐个 IP 套用出网策略。
// 解析失败或任一地址被拒绝都拒绝连接，防止 DNS 重绑定绕过。
func (s *Service) checkHost(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if !s.policy(ip) {
			return fmt.Errorf("%w: %s", ErrHostNotAllowed, host)
		}
		return nil
	}
	addrs, err := s.lookupIP(ctx, host)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrHostNotAllowed, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("%w: %s", ErrHostNotAllowed, host)
	}
	for _, addr := range addrs {
		if !s.policy(addr.IP) {
			return fmt.Errorf("%w: %s", ErrHostNotAllowed, host)
		}
	}
	return nil
}

// ErrDialFailed 表示拨号失败。
var ErrDialFailed = errors.New("datasource: dial failed")
