// 文件说明：core.go — godatabase/kv 中 TypeID、ParseType 等符号的实现
//
// 用法
//
//	type TypeID int16  // TypeID 是 key 的类型标识（取值与 redka internal/core 对齐）
//	ParseType(s string) (TypeID, bool)  // ParseType 解析 API/UI 传入的类型名；ok=false 表示非法类型名
//	type KeyMeta struct{…}  // KeyMeta 描述 key 的元数据（对应 __sb_kv_keys 行）
//	同包调用：dataTableFor() → key.go, ttl.go
//
// 调用架构
//
//	[上游] tools/godb-cli, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/kv/core.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] bugfix_test.go, collections_test.go, conn_schema_test.go, executor.go, export_test.go 等 20 个
//	[关键引用] TypeID ← key.go, key_test.go；ParseType ← key_test.go；KeyMeta ← key.go
//
// 主要符号
//
//	type TypeID int16
//	const TypeString / TypeList / TypeSet / TypeHash / TypeZSet
//	const TypeAll
//	(t TypeID) String() string
//	ParseType(s string) (TypeID, bool)
//	var ErrNotFound / ErrKeyType / ErrValueType / ErrKeyExists / ErrArgument
//	type KeyMeta struct{…}
//	dataTableFor(t TypeID) (string, error)

package kv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// TypeID 是 key 的类型标识（取值与 redka internal/core 对齐）。
type TypeID int16

const (
	TypeString TypeID = 1
	TypeList   TypeID = 2
	TypeSet    TypeID = 3
	TypeHash   TypeID = 4
	TypeZSet   TypeID = 5
)

// TypeAll 作为 Scan 的类型筛选零值：不匹配任何存储类型，表示「全部」。
const TypeAll TypeID = 0

func (t TypeID) String() string {
	switch t {
	case TypeString:
		return "string"
	case TypeList:
		return "list"
	case TypeSet:
		return "set"
	case TypeHash:
		return "hash"
	case TypeZSet:
		return "zset"
	default:
		return "unknown"
	}
}

// ParseType 解析 API/UI 传入的类型名；ok=false 表示非法类型名。
func ParseType(s string) (TypeID, bool) {
	switch s {
	case "string":
		return TypeString, true
	case "list":
		return TypeList, true
	case "set":
		return TypeSet, true
	case "hash":
		return TypeHash, true
	case "zset":
		return TypeZSet, true
	default:
		return TypeAll, false
	}
}

// 通用错误。HTTP 映射见 internal/api/error.go（404/409/400）。
var (
	// ErrNotFound：key 不存在或已过期。
	ErrNotFound = errors.New("kv: key not found")
	// ErrKeyType：对已有 key 执行了类型不符的写操作（Redis WRONGTYPE）。
	ErrKeyType = errors.New("kv: key type mismatch")
	// ErrValueType：INCR 等数值操作遇到非数值内容。
	ErrValueType = errors.New("kv: value is not a valid number")
	// ErrKeyExists：RenameNX 等场景目标 key 已存在。
	ErrKeyExists = errors.New("kv: key already exists")
	// ErrArgument：非法参数（负 TTL、越界下标等）。
	ErrArgument = errors.New("kv: invalid argument")
)

// KeyMeta 描述 key 的元数据（对应 __sb_kv_keys 行）。
type KeyMeta struct {
	Key     string
	Type    TypeID
	Version int64
	// Etime 为过期时间（unix 毫秒）；nil 表示永久。
	Etime *int64
	// Mtime 为最后修改时间（unix 毫秒）。
	Mtime int64
	// Len 为元素计数（list/set/hash/zset）；string 类型为 nil。
	Len *int64
}

// dataTableFor 返回类型对应的数据表名（用于级联删除）。
func dataTableFor(t TypeID) (string, error) {
	switch t {
	case TypeString:
		return "__sb_kv_strings", nil
	case TypeList:
		return "__sb_kv_lists", nil
	case TypeSet:
		return "__sb_kv_sets", nil
	case TypeHash:
		return "__sb_kv_hashes", nil
	case TypeZSet:
		return "__sb_kv_zsets", nil
	default:
		return "", fmt.Errorf("kv: unknown type id %d", int16(t))
	}
}

func collectRows[T any](rows *sql.Rows, capacity int64, scan func(*sql.Rows) (T, error)) ([]T, error) {
	out := make([]T, 0, capacity)
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func anyValues[T any](values []T) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

func queryRows[T any](ctx context.Context, tx *sql.Tx, query, op string, capacity int64, args []any, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("kv: %s: %w", op, err)
	}
	defer rows.Close()
	return collectRows(rows, capacity, scan)
}

// queryScalar 执行单行查询：sql.ErrNoRows 统一映射为 ErrNotFound，
// 其他错误按 "kv: <op>: <err>" 包装。scan 负责把列扫描为目标值。
func queryScalar[T any](ctx context.Context, tx *sql.Tx, op, query string, scan func(*sql.Row) (T, error), args ...any) (T, error) {
	var zero T
	value, err := scan(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return zero, ErrNotFound
	}
	if err != nil {
		return zero, fmt.Errorf("kv: %s: %w", op, err)
	}
	return value, nil
}

// scanOne 是单列查询的通用扫描函数。
func scanOne[T any](row *sql.Row) (T, error) {
	var v T
	err := row.Scan(&v)
	return v, err
}

// execCheckAffected 执行写语句并返回受影响行数；
// 错误按 "kv: <op>: <err>" 包装。
func execCheckAffected(ctx context.Context, tx *sql.Tx, op, query string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("kv: %s: %w", op, err)
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

func missingMany(n int) ([][]byte, []bool, error) {
	return make([][]byte, n), make([]bool, n), nil
}

// getMany 按下标回填批量读取结果；重复名字命中所有对应下标。
// B18：同一 field 重复出现时按下标全量回填（对齐 Redis HMGET 的重复
// 输入语义；旧实现 name→单索引只填首次位置，其余误报 not-found）。
// B18：同一 key 重复出现时按下标全量回填（对齐 Redis MGET 的重复输入语义）。
func getMany(ctx context.Context, tx *sql.Tx, names []string, query, op string, args ...any) ([][]byte, []bool, error) {
	if len(names) == 0 {
		return missingMany(0)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("kv: %s: %w", op, err)
	}
	defer rows.Close()
	values, found, _ := missingMany(len(names))
	idx := make(map[string][]int, len(names))
	for i, name := range names {
		idx[name] = append(idx[name], i)
	}
	for rows.Next() {
		var name string
		var value []byte
		if err := rows.Scan(&name, &value); err != nil {
			return nil, nil, fmt.Errorf("kv: %s row: %w", op, err)
		}
		for _, i := range idx[name] {
			values[i] = value
			found[i] = true
		}
	}
	return values, found, rows.Err()
}
