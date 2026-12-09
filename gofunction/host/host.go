// 文件说明：host.go — gofunction 宿主数据绑定的接口契约
//
// 用法
//
//	type Host interface {…}  // Host 由宿主实现；每次云函数调用一个实例
//	type Rows []map[string]any  // Rows 是查询结果的一行集合
//	var ErrHostUnavailable  // ErrHostUnavailable 表示本次调用未注入数据绑定
//	var ErrForbidden  // ErrForbidden 表示当前主体权限不足
//
// 调用架构
//
//	[上游] gofunction/internal/interp（首参注入）, 宿主进程（实现）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/host/host.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] 无
//
// 主要符号
//
//	type Host interface {…}
//	type Rows []map[string]any
//	var ErrHostUnavailable
//	var ErrForbidden
//	var ErrCrossProject

// Package host 定义云函数访问本项目数据时宿主必须实现的接口。
//
// 设计要点：
//   - 接口定义在 gofunction 模块内，实现留在宿主进程，依赖方向不变
//     （gofunction 不 import 根模块，架构门禁无需放宽）。
//   - 每次调用一个实例，由 interp.Context 携带，不进入 Program/importer，
//     因此编译缓存（programCache.fork）不会跨请求共享绑定。
//   - Host 的方法签名只出现标准库类型，脚本侧看不到密钥原文。
package host

import "context"

// Rows 是查询结果：每个元素是一行，键为列名。
// 接口直接使用匿名切片类型，避免解释器对具名类型做反射转换时
// 与 SSA 侧的类型产生偏差。
type Rows = []map[string]any

// Host 由宿主实现，向云函数提供本项目内的数据访问。
//
// 所有方法 MUST 以 ctx 为取消信号，MUST 复用 HTTP 通道相同的 SQL 守卫
// 与权限判定。实现 MUST NOT 把 API Key / JWT 等密钥原文放入返回值或错误。
type Host interface {
	// ProjectID 返回本次调用所属项目。
	ProjectID() string
	// Query 执行只读 SQL，返回结果行。
	Query(ctx context.Context, sql string, args []any) (Rows, error)
	// Exec 执行写入语句，返回影响行数。
	Exec(ctx context.Context, sql string, args []any) (int64, error)
	// KVGet 读取键值；ok 为 false 表示键不存在（与 KV GET 返回 null 一致）。
	KVGet(ctx context.Context, key string) (value string, ok bool, err error)
	// KVSet 写入键值，ttlSeconds <= 0 表示不过期。
	KVSet(ctx context.Context, key, value string, ttlSeconds int) error
	// PutObject 写入对象。
	PutObject(ctx context.Context, key string, data []byte, contentType string) error
	// GetObject 读取对象。
	GetObject(ctx context.Context, key string) ([]byte, error)
}

// 错误哨兵：宿主实现可用 %w 包裹后返回，脚本侧以字符串形式看到原因。
var (
	// ErrHostUnavailable 表示本次调用没有注入数据绑定。
	ErrHostUnavailable = errString("simplebase/sdk: data binding unavailable")
	// ErrForbidden 表示当前主体权限不足。
	ErrForbidden = errString("simplebase/sdk: permission denied")
	// ErrCrossProject 表示尝试访问本项目之外的数据。
	ErrCrossProject = errString("simplebase/sdk: cross-project access denied")
)

// errString 用值类型实现 error，避免 errors.New 引入的额外分配。
type errString string

func (e errString) Error() string { return string(e) }
