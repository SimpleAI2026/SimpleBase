// 文件说明：systemdb 内部的查询 / 写入样板收敛。
//
// 把分散在各实体文件里逐字重复的四段样板集中到这里：
//   - conn：「nil Store 可调用」契约，nil Store 或未打开库时统一返回 ErrUnavailable；
//   - queryOne：单行查询 + scan，行不存在时原样返回 sql.ErrNoRows；
//   - queryList：多行查询 + 逐行 scan，无行时返回非 nil 空切片；
//   - countRows：返回单个整数的聚合查询（COUNT(*) 等）；
//   - execTx：通用事务执行，错误与 panic 回滚，提交后 notifyWrite；
//   - execAffectOne：软删除 / 状态更新，0 行受影响返回 sql.ErrNoRows，成功后 notifyWrite；
//   - execNotify：幂等归档，0 行受影响仍成功，执行成功后 notifyWrite；
//   - flushBatch：批量落库失败时把批次退回缓冲头部，等待下一轮重试；
//   - execAffectRows：写语句返回受影响行数，仅命中时通知；
//   - cursorRowExists：keyset 分页游标行归属校验；
//   - observeList：带 query / scan 分段观测的多行查询；
//   - queryOneDB / queryListDB / queryScalarDB / execRowsDB / execAffectOneDB：
//     直接持有 *sql.DB 的独立仓储复用同一套扫描 / 执行骨架；
//   - sqlPlaceholders / insertTupes / insertBatch：IN 占位符与多行 VALUES 批量插入。
//
// 用法：各实体的 Get* / Archive* / flush*Batch 以一两行调用这些助手，
// 不再各自手写守卫与错误转换。
//
// 调用架构：
//
//	Store.GetXxx / ListXxx / CountXxx / ArchiveXxx / flushXxxBatch
//	      │
//	      ▼
//	conn → queryOne / queryList / countRows / execAffectOne / flushBatch → database/sql
//
// 主要符号：Store.conn、queryOne、queryList、Store.countRows、Store.execAffectOne、Store.execNotify、flushBatch。
package systemdb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// conn 返回已打开的库连接。nil Store 与未打开的库都返回 ErrUnavailable，
// 所以公开方法可以直接对 nil *Store 调用。
func (s *Store) conn() (*sql.DB, error) {
	if s == nil || s.db == nil {
		return nil, ErrUnavailable
	}
	return s.db, nil
}

// onConn 在连接可用时执行写回调，保持 nil Store 的 ErrUnavailable 契约。
func (s *Store) onConn(fn func(*sql.DB) error) error {
	db, err := s.conn()
	if err != nil {
		return err
	}
	return fn(db)
}

// queryOne 执行单行查询并交给 scan 解析。
// 行不存在时 scan 返回的 sql.ErrNoRows 原样透传，调用方用 errors.Is 判断；
// 所有 scan 函数出错时都返回零值，所以这里直接把 (T, error) 交还即可。
func queryOne[T any](ctx context.Context, s *Store, scan func(rowScanner) (T, error), q string, args ...any) (T, error) {
	db, err := s.conn()
	if err != nil {
		var zero T
		return zero, err
	}
	return queryOneDB(ctx, db, scan, q, args...)
}

// queryOneDB 是 queryOne 的 *sql.DB 版本，供直接持有连接的独立仓储复用。
func queryOneDB[T any](ctx context.Context, db *sql.DB, scan func(rowScanner) (T, error), q string, args ...any) (T, error) {
	return scan(db.QueryRowContext(ctx, q, args...))
}

// mapNoRows 把无行结果映射为调用方约定的默认值或领域错误，其它错误原样返回。
func mapNoRows[T any](value T, err error, fallback T, fallbackErr error) (T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, fallbackErr
	}
	return value, err
}

// queryScalar 查询单个标量，sql.ErrNoRows 原样透传。
func queryScalar[T any](ctx context.Context, s *Store, q string, args ...any) (T, error) {
	return queryOne(ctx, s, func(row rowScanner) (T, error) {
		var value T
		err := row.Scan(&value)
		return value, err
	}, q, args...)
}

// queryList 执行多行查询并逐行交给 scan 解析；无行时返回非 nil 的空切片。
// scan 出错与 rows.Err() 原样返回，调用方只负责 SQL 与参数。
func queryList[T any](ctx context.Context, s *Store, scan func(rowScanner) (T, error), q string, args ...any) ([]T, error) {
	db, err := s.conn()
	if err != nil {
		return nil, err
	}
	return queryListDB(ctx, db, scan, q, args...)
}

// queryListDB 是 queryList 的 *sql.DB 版本，无行时返回非 nil 空切片。
func queryListDB[T any](ctx context.Context, db *sql.DB, scan func(rowScanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// queryScalarDB 查询单个标量（独立仓储复用）。
func queryScalarDB[T any](ctx context.Context, db *sql.DB, q string, args ...any) (T, error) {
	return queryOneDB(ctx, db, func(row rowScanner) (T, error) {
		var value T
		err := row.Scan(&value)
		return value, err
	}, q, args...)
}

// execRowsDB 执行写语句并返回受影响行数（部分驱动不实现 RowsAffected 时按 0 处理）。
func execRowsDB(ctx context.Context, db *sql.DB, q string, args ...any) (int64, error) {
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// execAffectOneDB 执行应当命中一行的写语句；0 行受影响返回 sql.ErrNoRows。
func execAffectOneDB(ctx context.Context, db *sql.DB, q string, args ...any) error {
	n, err := execRowsDB(ctx, db, q, args...)
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// countRows 执行返回单个整数的聚合查询（COUNT(*) 等）。
func (s *Store) countRows(ctx context.Context, q string, args ...any) (int, error) {
	db, err := s.conn()
	if err != nil {
		return 0, err
	}
	var n int64
	if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return int(n), nil
}

// addTimeRange 给查询追加统一的闭区间时间过滤；nil converter 使用 UTC 时间值。
func addTimeRange(sqlStr string, args []any, column string, from, to time.Time, convert func(time.Time) any) (string, []any) {
	if convert == nil {
		convert = func(t time.Time) any { return t.UTC() }
	}
	if !from.IsZero() {
		sqlStr += " AND " + column + " >= ?"
		args = append(args, convert(from))
	}
	if !to.IsZero() {
		sqlStr += " AND " + column + " <= ?"
		args = append(args, convert(to))
	}
	return sqlStr, args
}

// execAffectOne 执行一条应当恰好命中目标行的写语句（软删除 / 归档）。
// 0 行受影响返回 sql.ErrNoRows；成功后调用 notifyWrite。
// RowsAffected 的错误被有意忽略：部分驱动不实现它，此时按 0 行处理与历史行为一致。
func (s *Store) execAffectOne(ctx context.Context, q string, args ...any) error {
	db, err := s.conn()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	s.notifyWrite(ctx)
	return nil
}

// execNotify 执行幂等写并在成功后通知同步；0 行受影响也返回成功。
func (s *Store) execNotify(ctx context.Context, q string, args ...any) error {
	db, err := s.conn()
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, q, args...); err != nil {
		return err
	}
	s.notifyWrite(ctx)
	return nil
}

// exec 执行写语句并返回原始结果，不触发 notifyWrite；
// 供需要在多步写入末尾统一通知时机的组合写使用。
func (s *Store) exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	db, err := s.conn()
	if err != nil {
		return nil, err
	}
	return db.ExecContext(ctx, q, args...)
}

// execAffectRows 执行写语句并返回受影响行数；仅 n > 0 时调用 notifyWrite。
func (s *Store) execAffectRows(ctx context.Context, q string, args ...any) (int64, error) {
	db, err := s.conn()
	if err != nil {
		return 0, err
	}
	n, err := execRowsDB(ctx, db, q, args...)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		s.notifyWrite(ctx)
	}
	return n, nil
}

// execTx 在单事务中执行 fn，错误与 panic 回滚；仅在 Commit 成功后通知写同步。
func execTx[T any](ctx context.Context, s *Store, fn func(context.Context, *sql.Tx) (T, error)) (T, error) {
	var zero T
	db, err := s.conn()
	if err != nil {
		return zero, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	value, err := fn(ctx, tx)
	if err != nil {
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, err
	}
	s.notifyWrite(ctx)
	return value, nil
}

// flushBatch 把 batch 交给 insert 落库。失败时在 s.mu 保护下调用 requeue
// 把批次退回缓冲头部，避免整批丢失；成功后 notifyWrite。空批与不可用的 Store 是 no-op。
// requeue 在锁内执行，闭包里不得再获取 s.mu。
func flushBatch[T any](ctx context.Context, s *Store, batch []T, insert func(context.Context, execer, []T) error, requeue func([]T)) error {
	if len(batch) == 0 {
		return nil
	}
	db, err := s.conn()
	if err != nil {
		return nil
	}
	if err := insert(ctx, db, batch); err != nil {
		s.mu.Lock()
		requeue(batch)
		s.mu.Unlock()
		return err
	}
	s.notifyWrite(ctx)
	return nil
}

// sqlPlaceholders 生成 n 个以逗号分隔的 ? 占位符。
func sqlPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?, ", n-1) + "?"
}

// cursorRowExists 校验 keyset 分页游标行属于该项目（软删行仍可定位）。
func cursorRowExists(ctx context.Context, s *Store, table, projectID, cursor string) (bool, error) {
	n, err := s.countRows(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id = ? AND project_id = ?`, cursor, projectID)
	return n > 0, err
}

// observeList 执行带 query / scan 分段观测的多行查询；operation 为固定低基数名称。
func observeList[T any](ctx context.Context, s *Store, operation string, scan func(rowScanner) (T, error), q string, args ...any) ([]T, error) {
	start := time.Now()
	db, err := s.conn()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, q, args...)
	s.observeReadPart(operation, "query", time.Since(start), err)
	if err != nil {
		s.observeRead(operation, time.Since(start), 0, err)
		return nil, err
	}
	defer rows.Close()
	scanStart := time.Now()
	out := make([]T, 0)
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			s.observeReadPart(operation, "scan", time.Since(scanStart), err)
			s.observeRead(operation, time.Since(start), len(out), err)
			return nil, err
		}
		out = append(out, v)
	}
	rerr := rows.Err()
	s.observeReadPart(operation, "scan", time.Since(scanStart), rerr)
	s.observeRead(operation, time.Since(start), len(out), rerr)
	return out, rerr
}

// insertTuples 生成 rows 组、每组 cols 列的 (?, ?) 值元组。
func insertTuples(rows, cols int) string {
	if rows <= 0 {
		return ""
	}
	tuple := "(" + sqlPlaceholders(cols) + ")"
	return strings.Repeat(tuple+",", rows-1) + tuple
}

// insertBatch 拼装多行 VALUES 并一次执行；prefix 需以 `... VALUES ` 结尾。
func insertBatch[T any](ctx context.Context, ex execer, prefix string, cols int, batch []T, appendRow func([]any, T) []any) error {
	args := make([]any, 0, len(batch)*cols)
	for _, item := range batch {
		args = appendRow(args, item)
	}
	_, err := ex.ExecContext(ctx, prefix+insertTuples(len(batch), cols), args...)
	return err
}

// queryIndexMap 按 ids IN (?,...) 批量读取并按 keyFn 建去重索引 map；ids 为空返回空 map。
func queryIndexMap[T any](ctx context.Context, s *Store, scan func(rowScanner) (T, error), keyFn func(T) string, queryPrefix, projectID string, ids []string) (map[string]T, error) {
	if _, err := s.conn(); err != nil {
		return nil, err
	}
	out := make(map[string]T, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, projectID)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := queryList(ctx, s, scan, queryPrefix+"("+sqlPlaceholders(len(ids))+")", args...)
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		k := keyFn(item)
		if _, dup := out[k]; !dup {
			out[k] = item
		}
	}
	return out, nil
}
