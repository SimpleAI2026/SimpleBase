// 文件说明：inspect_test.go — godatabase/ducklake 的检查辅助测试代码（Snapshot、TableFile 类型与 ListSnapshots、ListTableFiles 测试辅助）
//
// 用法
//
//	go test ./godatabase/ducklake -run 'TestInspectClosedDBAndListFiles|TestInspectInvalidAlias|TestPhase1_CreateInsertTransactionTimeTravelChangeFeed'
//
// 调用架构
//
//	[上游] 仅测试引用：godatabase/ducklake 的单元测试
//	         │ 调用本文件测试辅助
//	         ▼
//	[本文件] godatabase/ducklake/inspect_test.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/sqlx
//	[同包] coverage_test.go, more_test.go, runtime_test.go
//
// 主要符号
//
//	type Snapshot struct{…}
//	type TableFile struct{…}
//	ListSnapshots(ctx context.Context, db *sql.DB, alias string) ([]Snapshot, error)
//	ListTableFiles(ctx context.Context, db *sql.DB, alias, table string) ([]TableFile, error)

package ducklake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase/sqlx"
)

// Snapshot 是 lake.snapshots() 的一行。
type Snapshot struct {
	ID        int64
	Time      time.Time
	SchemaVer int64
	Changes   string
	Author    string
	Message   string
	ExtraInfo string
}

// TableFile 是 ducklake_list_files 的一行。
type TableFile struct {
	DataFile   string
	DeleteFile string
	FileSize   int64
}

// ListSnapshots 返回全部快照（管理面 / 审计流水）。
func ListSnapshots(ctx context.Context, db *sql.DB, alias string) ([]Snapshot, error) {
	if !sqlx.IsSafeIdent(alias) {
		return nil, fmt.Errorf("ducklake: invalid lake alias")
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT snapshot_id, snapshot_time, schema_version,
		       CAST(changes AS VARCHAR),
		       COALESCE(author, ''),
		       COALESCE(commit_message, ''),
		       COALESCE(CAST(commit_extra_info AS VARCHAR), '')
		FROM %s.snapshots()
		ORDER BY snapshot_id`, sqlx.Ident(alias)))
	if err != nil {
		return nil, fmt.Errorf("ducklake: snapshots: %w", err)
	}
	defer rows.Close()

	var out []Snapshot
	for rows.Next() {
		var s Snapshot
		if err := rows.Scan(&s.ID, &s.Time, &s.SchemaVer, &s.Changes, &s.Author, &s.Message, &s.ExtraInfo); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListTableFiles 列出表的数据/删除文件。
func ListTableFiles(ctx context.Context, db *sql.DB, alias, table string) ([]TableFile, error) {
	if !sqlx.IsSafeIdent(alias) || !sqlx.IsSafeIdent(table) {
		return nil, fmt.Errorf("ducklake: invalid identifier")
	}
	rows, err := db.QueryContext(ctx,
		"SELECT CAST(data_file AS VARCHAR), COALESCE(CAST(delete_file AS VARCHAR), ''), COALESCE(file_size_bytes, 0) FROM ducklake_list_files(?, ?)",
		alias, table)
	if err != nil {
		return nil, fmt.Errorf("ducklake: list_files: %w", err)
	}
	defer rows.Close()

	var out []TableFile
	for rows.Next() {
		var f TableFile
		if err := rows.Scan(&f.DataFile, &f.DeleteFile, &f.FileSize); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
