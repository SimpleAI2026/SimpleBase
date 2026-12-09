// 文件说明：datasource.go — 外部 SQL 数据源（远端 Postgres / MySQL）的领域模型与连接管理
// （add-row-rules-remote-databases-and-vectors 第二章）
//
// 用法
//
//	svc := datasource.NewService(store, cfg)
//	ds, err := svc.Attach(ctx, projectID, AttachInput{Kind: "postgres", Host: ..., ...})
//	conn, release, err := svc.Dial(ctx, projectID, dsID)
//
// 调用架构
//
//	[上游] internal/api（挂接 / SQL 路由）、internal/app（装配）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/datasource/service.go
//	         │ 依赖
//	         ▼
//	[下游] database/sql（驱动由 app 注入）、internal/systemdb（目录）
//
// 主要符号
//
//	type Kind / type DataSource / type Service
//	NewService / Attach / Detach / List / Get / Dial / Probe / ProbeDatabases
package datasource

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Kind 是外部数据源类型。
type Kind string

// P0 支持的外部数据源。
const (
	KindPostgres Kind = "postgres"
	KindMySQL    Kind = "mysql"
)

// MaxPerProject 是每项目外部数据源数量上限（P0 为 1）。
const MaxPerProject = 1

// DefaultConnectTimeout / DefaultStatementTimeout 是连接与语句超时。
const (
	DefaultConnectTimeout   = 5 * time.Second
	DefaultStatementTimeout = 30 * time.Second
	DefaultMaxRows          = 1000
)

// 领域错误。
var (
	ErrNotFound        = errors.New("datasource: not found")
	ErrInvalidKind     = errors.New("datasource: invalid kind")
	ErrLimitReached    = errors.New("datasource: project limit reached")
	ErrHostNotAllowed  = errors.New("datasource: host not allowed")
	ErrMissingSecret   = errors.New("datasource: password or credential_ref required")
	ErrProbeFailed     = errors.New("datasource: connection probe failed")
	ErrInvalidSettings = errors.New("datasource: invalid settings")
)

// DataSource 是已挂接的外部 SQL 数据源（不含密码）。
type DataSource struct {
	ID        string
	ProjectID string
	Kind      Kind
	Host      string
	Port      int
	Database  string
	Username  string
	// CredentialRef 指向独立凭据存储；不得出现在响应、日志或审计中。
	CredentialRef string
	// Password 只从凭据存储短暂解析用于拨号，不序列化、不记日志。
	Password  string
	ReadOnly  bool
	Status    string // ready | degraded
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DSN 按数据源类型构造连接串（含密码；调用方不得记录）。
func (d DataSource) DSN() (string, error) {
	switch d.Kind {
	case KindPostgres:
		u := url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(d.Username, d.Password),
			Host:   net.JoinHostPort(d.Host, fmt.Sprint(d.Port)),
			Path:   d.Database,
		}
		// 默认要求 TLS；本地调试可在挂接时通过 sslmode 显式放宽（见 ParseOptions）。
		query := url.Values{}
		query.Set("sslmode", "require")
		u.RawQuery = query.Encode()
		return u.String(), nil
	case KindMySQL:
		cfg := mysql.Config{
			User: d.Username, Passwd: d.Password, Net: "tcp",
			Addr: net.JoinHostPort(d.Host, fmt.Sprint(d.Port)), DBName: d.Database,
			TLSConfig: "true", ParseTime: true, Timeout: DefaultConnectTimeout,
		}
		return cfg.FormatDSN(), nil
	default:
		return "", ErrInvalidKind
	}
}

// PublicView 是对外返回的数据源视图（不含密码）。
func (d DataSource) PublicView() map[string]any {
	return map[string]any{
		"id":         d.ID,
		"kind":       d.Kind,
		"host":       d.Host,
		"port":       d.Port,
		"database":   d.Database,
		"username":   d.Username,
		"read_only":  d.ReadOnly,
		"status":     d.Status,
		"created_at": d.CreatedAt,
		"updated_at": d.UpdatedAt,
	}
}

// AttachInput 是挂接入参。
type AttachInput struct {
	Kind          Kind
	Host          string
	Port          int
	Database      string
	Username      string
	Password      string
	CredentialRef string
	ReadOnly      *bool
}

// Validate 校验并规整挂接入参。
func (in *AttachInput) Validate() error {
	return in.validate(true)
}

func (in *AttachInput) validate(requireDatabase bool) error {
	in.Host = strings.TrimSpace(in.Host)
	in.Database = strings.TrimSpace(in.Database)
	in.Username = strings.TrimSpace(in.Username)
	if in.Kind != KindPostgres && in.Kind != KindMySQL {
		return ErrInvalidKind
	}
	if in.Host == "" || in.Username == "" || (requireDatabase && in.Database == "") {
		return ErrInvalidSettings
	}
	in.CredentialRef = strings.TrimSpace(in.CredentialRef)
	if in.Password == "" && in.CredentialRef == "" {
		return ErrMissingSecret
	}
	if in.Port == 0 {
		if in.Kind == KindPostgres {
			in.Port = 5432
		} else {
			in.Port = 3306
		}
	}
	if in.Port < 1 || in.Port > 65535 {
		return ErrInvalidSettings
	}
	if in.ReadOnly == nil {
		yes := true
		in.ReadOnly = &yes
	}
	return nil
}

// HostPolicy 决定某个解析后的 IP 是否允许出网连接。
type HostPolicy func(ip net.IP) bool

// DefaultHostPolicy 拒绝回环、链路本地、云元数据与内网私有地址。
// 实例可通过 AllowPrivateHosts 显式放行（见 Service.WithHostPolicy）。
func DefaultHostPolicy(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// 云元数据地址（169.254.0.0/16 已由 IsLinkLocalUnicast 覆盖）与私有网段。
	if ip.IsPrivate() {
		return false
	}
	return true
}

// AllowAllHosts 是测试或显式信任内网时使用的放行策略。
func AllowAllHosts(net.IP) bool { return true }
