// 文件说明：inspect.go — godatabase/ducklake 中 Setting、CurrentSnapshot 等符号的实现
//
// 用法
//
//	type Setting struct{…}  // Setting 是 lake.settings() 的一行
//	CurrentSnapshot(ctx context.Context, db queryRower, alias string) (int64, error)  // CurrentSnapshot 返回 lake.current_snapshot() 的最新快照 id
//	ListSettings(ctx context.Context, db *sql.DB, alias string) ([]Setting, error)  // ListSettings 返回 lake.settings()
//
// 调用架构
//
//	[上游] internal/app, internal/systemdb
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/ducklake/inspect.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] c4_syncer_lease_test.go, c4_syncer_ordering_test.go, catalog_syncer.go, catalog_syncer_test.go, coverage_test.go 等 36 个
//	[关键引用] CurrentSnapshot ← c4_syncer_lease_test.go, c4_syncer_ordering_test.go；ListSettings ← coverage_test.go, factory.go
//
// 主要符号
//
//	type Setting struct{…}
//	type queryRower interface{…}
//	CurrentSnapshot(ctx context.Context, db queryRower, alias string) (int64, error)
//	ListSettings(ctx context.Context, db *sql.DB, alias string) ([]Setting, error)

package ducklake

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/linkxzhou/SimpleBase/godatabase/sqlx"
)

// Setting 是 lake.settings() 的一行。
type Setting struct {
	Key   string
	Value string
	Scope string
}

// queryRower 是 *sql.DB 与 *sql.Conn 都能满足的点查面。
// sync 在持有写锁期间必须用已经借出的 *sql.Conn，不能再向池申请连接。
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// CurrentSnapshot 返回 lake.current_snapshot() 的最新快照 id。
func CurrentSnapshot(ctx context.Context, db queryRower, alias string) (int64, error) {
	if !sqlx.IsSafeIdent(alias) {
		return 0, fmt.Errorf("ducklake: invalid lake alias")
	}
	var id int64
	err := db.QueryRowContext(ctx, fmt.Sprintf("SELECT id FROM %s.current_snapshot()", sqlx.Ident(alias))).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("ducklake: current_snapshot: %w", err)
	}
	return id, nil
}

// ListSettings 返回 lake.settings()。
// DuckLake 扩展存在两套形态：
//  1. 旧：行式 option_name / value / scope
//  2. 新：宽表，列即配置项（如 data_path、extension_version）
//
// Open 路径的 data_path 校验依赖本函数，必须兼容当前已加载的扩展。
func ListSettings(ctx context.Context, db *sql.DB, alias string) ([]Setting, error) {
	if !sqlx.IsSafeIdent(alias) {
		return nil, fmt.Errorf("ducklake: invalid lake alias")
	}
	q := fmt.Sprintf("SELECT * FROM %s.settings()", sqlx.Ident(alias))
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("ducklake: settings: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("ducklake: settings columns: %w", err)
	}
	if len(cols) == 0 {
		return nil, nil
	}

	// 行式：option_name + value（scope 可选）
	lower := make([]string, len(cols))
	idx := map[string]int{}
	for i, c := range cols {
		lower[i] = strings.ToLower(c)
		idx[lower[i]] = i
	}
	rawRows, err := scanDynamicRows(rows, len(cols))
	if err != nil {
		return nil, err
	}
	if optIdx, okName := idx["option_name"]; okName {
		if valIdx, okVal := idx["value"]; okVal {
			out := make([]Setting, 0, len(rawRows))
			for _, raw := range rawRows {
				s := Setting{Key: fmt.Sprint(raw[optIdx]), Value: fmt.Sprint(raw[valIdx])}
				if i, ok := idx["scope"]; ok && raw[i] != nil {
					s.Scope = fmt.Sprint(raw[i])
				}
				out = append(out, s)
			}
			return out, nil
		}
	}

	// 宽表：每一列是一项设置，通常一行。
	var out []Setting
	for _, raw := range rawRows {
		for i, name := range lower {
			val := ""
			if raw[i] != nil {
				val = fmt.Sprint(raw[i])
			}
			out = append(out, Setting{Key: name, Value: val})
		}
	}
	return out, nil
}

func scanDynamicRows(rows *sql.Rows, width int) ([][]any, error) {
	var out [][]any
	for rows.Next() {
		raw := make([]any, width)
		ptrs := make([]any, width)
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, rows.Err()
}
