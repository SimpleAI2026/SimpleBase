// 文件说明：guard.go — 外部 SQL 数据源的方言守卫（Postgres / MySQL）
//
// 用法
//
//	if err := datasource.ValidateSQL(ds.Kind, req.SQL, datasource.IntentReadOnly); err != nil { ... }
//
// 调用架构
//
//	[上游] internal/api（外部数据源 SQL 路由）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/datasource/guard.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/sqlguard（通用分类）、仅标准库
//
// 主要符号
//
//	Intent / IntentReadOnly / IntentWrite
//	ValidateSQL / DenyListFor
package datasource

import (
	"strings"

	"github.com/linkxzhou/SimpleBase/godatabase/sqlguard"
)

// Intent 是调用方期望的 SQL 意图。
type Intent int

// 支持的意图。
const (
	IntentReadOnly Intent = iota
	IntentWrite
)

// ErrDialectDenied 表示 SQL 命中方言级拒绝规则。
var ErrDialectDenied = sqlguard.ErrSQLNotAllowed

// denyList 是各方言必须拒绝的函数与语句片段（小写比较）。
// 这些能力可读写服务器文件或发起外联，不能暴露给项目成员。
var denyList = map[Kind][]string{
	KindPostgres: {
		"pg_read_file", "pg_read_binary_file", "pg_ls_dir", "pg_stat_file",
		"lo_import", "lo_export", "lo_get", "lo_put",
		"dblink", "dblink_connect", "dblink_exec", "dblink_send_query",
		"copy ", "copy(", "program", "pg_terminate_backend", "pg_cancel_backend",
		"pg_sleep", "set_config", "current_setting", "pg_reload_conf",
		"pg_read_all_data", "pg_write_all_data",
	},
	KindMySQL: {
		"load_file", "load data", "into outfile", "into dumpfile",
		"outfile", "dumpfile", "sys_exec", "sys_eval",
		"sleep(", "benchmark(", "get_lock", "release_lock",
		"is_used_lock", "master_pos_wait", "source_pos_wait",
	},
}

// DenyListFor 返回方言的拒绝片段（测试与控制台提示用）。
func DenyListFor(kind Kind) []string {
	return append([]string(nil), denyList[kind]...)
}

// ValidateSQL 对外部数据源执行 SQL 前做方言级校验：
//
//   - 先走通用 sqlguard（只读 / 写意图、危险关键字、多语句）；
//   - 再拒绝方言特有的文件读写与外联函数 / 语句；
//   - read_only 数据源只允许只读意图。
func ValidateSQL(kind Kind, statement string, intent Intent, readOnly bool) error {
	if kind != KindPostgres && kind != KindMySQL {
		return ErrInvalidKind
	}
	general := sqlguard.ReadOnly
	if intent == IntentWrite && !readOnly {
		general = sqlguard.WriteAllowed
	}
	if err := sqlguard.Validate(statement, general); err != nil {
		return err
	}
	lower := strings.ToLower(statement)
	for _, fragment := range denyList[kind] {
		if strings.Contains(lower, fragment) {
			return ErrDialectDenied
		}
	}
	return nil
}

// IsReadOnlyIntent 判断 SQL 是否为只读意图（首关键字分类）。
func IsReadOnlyIntent(statement string) bool {
	kw := sqlguard.FirstKeyword(statement)
	switch kw {
	case "SELECT", "WITH", "EXPLAIN", "DESCRIBE", "DESC", "SHOW":
		return true
	}
	return false
}
