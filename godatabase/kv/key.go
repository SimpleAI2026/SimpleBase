// 文件说明：key.go — godatabase/kv 中 KeyRepo 等符号的实现
//
// 用法
//
//	type KeyRepo struct{…}  // KeyRepo 是 key 元数据仓库（事务版，由 Tx.Key() 返回）
//	同包调用：scanParams() → hash.go；parseInt64() → hash.go, string.go；addInt64() → hash.go, string.go
//
// 调用架构
//
//	[上游] godatabase/cmd, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/kv/key.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] bugfix_test.go, collections_test.go, conn_schema_test.go, core.go, executor.go 等 20 个
//	[关键引用] KeyRepo ← executor.go, export_test.go；scanParams ← hash.go；parseInt64 ← hash.go, string.go
//
// 主要符号
//
//	type KeyRepo struct{…}
//	scanKeyMeta(row *sql.Row) (KeyMeta, error)
//	(r *KeyRepo) getMeta(ctx context.Context, key string) (KeyMeta, error)
//	(r *KeyRepo) getMetaAny(ctx context.Context, key string) (KeyMeta, error)
//	(r *KeyRepo) guardWrite(ctx context.Context, key string, want TypeID) (bool, KeyMeta, error)
//	(r *KeyRepo) getMetaOf(ctx context.Context, key string, want TypeID) (KeyMeta, error)
//	(r *KeyRepo) insertKey(ctx context.Context, key string, typ TypeID, etime *int64, initialLen *int64) error
//	(r *KeyRepo) touchAfterWrite(ctx context.Context, key string, lenDelta int64) error
//	(r *KeyRepo) writeCollectionMeta(ctx context.Context, key string, typ TypeID, exists bool, lenDelta int64) error
//	... 另有 18 个顶层符号

package kv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// KeyRepo 是 key 元数据仓库（事务版，由 Tx.Key() 返回）。
type KeyRepo struct{ t *Tx }

// —— 内部辅助（供各类型仓库复用，DuckLake 无触发器/外键的应用层补偿）——

func scanKeyMeta(row *sql.Row) (KeyMeta, error) {
	var m KeyMeta
	var typ int16
	err := row.Scan(&m.Key, &typ, &m.Version, &m.Etime, &m.Mtime, &m.Len)
	if errors.Is(err, sql.ErrNoRows) {
		return KeyMeta{}, ErrNotFound
	}
	if err != nil {
		return KeyMeta{}, fmt.Errorf("kv: get key meta: %w", err)
	}
	m.Type = TypeID(typ)
	return m, nil
}

// getMeta 读取 key 元数据；过期或不存在返回 ErrNotFound。
func (r *KeyRepo) getMeta(ctx context.Context, key string) (KeyMeta, error) {
	return scanKeyMeta(r.t.tx.QueryRowContext(ctx,
		`SELECT "key", "type", version, etime, mtime, len FROM __sb_kv_keys
		 WHERE "key" = ? AND (etime IS NULL OR etime > ?)`,
		key, r.t.nowMs(),
	))
}

// getMetaAny 读取 key 元数据（含已过期的）；不存在返回 ErrNotFound。
func (r *KeyRepo) getMetaAny(ctx context.Context, key string) (KeyMeta, error) {
	return scanKeyMeta(r.t.tx.QueryRowContext(ctx,
		`SELECT "key", "type", version, etime, mtime, len FROM __sb_kv_keys WHERE "key" = ?`,
		key,
	))
}

// guardWrite 写前类型守卫（所有写路径第一步）：
//   - 不存在 → 返回 (false, nil, nil)，调用方可按新 key 插入
//   - 存在且类型匹配 → (true, meta, nil)
//   - 存在但类型不符 → ErrKeyType
//   - 已过期 → 级联删除后视为不存在 (false, nil, nil)（Redis 惰性过期语义）
//
// meta 与 exists 同时返回，调用方无需再读一次（K3：减少写路径往返）。
func (r *KeyRepo) guardWrite(ctx context.Context, key string, want TypeID) (bool, KeyMeta, error) {
	m, err := r.getMetaAny(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return false, KeyMeta{}, nil
	}
	if err != nil {
		return false, KeyMeta{}, err
	}
	if m.Etime != nil && *m.Etime <= r.t.nowMs() {
		if err := r.deleteCascade(ctx, key, m.Type); err != nil {
			return false, KeyMeta{}, err
		}
		return false, KeyMeta{}, nil
	}
	if m.Type != want {
		return false, KeyMeta{}, ErrKeyType
	}
	return true, m, nil
}

// getMetaOf 读取 key 元数据并校验类型；类型不符返回 ErrKeyType（Redis WRONGTYPE），
// 不存在/已过期返回 ErrNotFound。供各类型仓库的读路径使用。
func (r *KeyRepo) getMetaOf(ctx context.Context, key string, want TypeID) (KeyMeta, error) {
	m, err := r.getMeta(ctx, key)
	if err != nil {
		return KeyMeta{}, err
	}
	if m.Type != want {
		return KeyMeta{}, ErrKeyType
	}
	return m, nil
}

// insertKey 插入新 key 元数据行（version=1）。initialLen 仅集合类型有意义。
func (r *KeyRepo) insertKey(ctx context.Context, key string, typ TypeID, etime *int64, initialLen *int64) error {
	_, err := r.t.tx.ExecContext(ctx,
		`INSERT INTO __sb_kv_keys ("key", "type", version, etime, mtime, len) VALUES (?, ?, 1, ?, ?, ?)`,
		key, int16(typ), etime, r.t.nowMs(), initialLen)
	if err != nil {
		return fmt.Errorf("kv: insert key: %w", err)
	}
	return nil
}

// touchAfterWrite 元素写后维护元数据（触发器的应用层替代）：
// version+1、mtime 更新、len += lenDelta（lenDelta 可为 0/负）。
func (r *KeyRepo) touchAfterWrite(ctx context.Context, key string, lenDelta int64) error {
	_, err := r.t.tx.ExecContext(ctx,
		`UPDATE __sb_kv_keys SET version = version + 1, mtime = ?, len = COALESCE(len, 0) + ?
		 WHERE "key" = ?`,
		r.t.nowMs(), lenDelta, key)
	if err != nil {
		return fmt.Errorf("kv: touch key meta: %w", err)
	}
	return nil
}

func (r *KeyRepo) writeCollectionMeta(ctx context.Context, key string, typ TypeID, exists bool, lenDelta int64) error {
	if exists {
		return r.touchAfterWrite(ctx, key, lenDelta)
	}
	return r.insertKey(ctx, key, typ, nil, &lenDelta)
}

// deleteCascade 删除 key 及其数据表所有行（外键 ON DELETE CASCADE 的应用层替代）。
func (r *KeyRepo) deleteCascade(ctx context.Context, key string, typ TypeID) error {
	table, err := dataTableFor(typ)
	if err != nil {
		return err
	}
	if _, err := r.t.tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM %s WHERE "key" = ?`, table), key); err != nil {
		return fmt.Errorf("kv: delete key data: %w", err)
	}
	if _, err := r.t.tx.ExecContext(ctx,
		`DELETE FROM __sb_kv_keys WHERE "key" = ?`, key); err != nil {
		return fmt.Errorf("kv: delete key meta: %w", err)
	}
	return nil
}

// deleteIfEmpty 集合类型元素删空后删除 key 行（Redis 语义：空结构不存在）。
func (r *KeyRepo) deleteIfEmpty(ctx context.Context, key string) (bool, error) {
	m, err := r.getMeta(ctx, key)
	if err != nil {
		return false, err
	}
	if m.Len == nil || *m.Len > 0 {
		return false, nil
	}
	if _, err := r.t.tx.ExecContext(ctx,
		`DELETE FROM __sb_kv_keys WHERE "key" = ?`, key); err != nil {
		return false, fmt.Errorf("kv: delete empty key: %w", err)
	}
	return true, nil
}

// afterCollectionDelete 是集合成员删除已发生后的元数据收尾：len 减 delta、
// version/mtime 推进，并在删空后移除 key（Redis 语义）。调用方须已确认
// 实际删除发生（RowsAffected > 0），零删除不得调用。
func (r *KeyRepo) afterCollectionDelete(ctx context.Context, key string, delta int64) error {
	if err := r.touchAfterWrite(ctx, key, delta); err != nil {
		return err
	}
	_, err := r.deleteIfEmpty(ctx, key)
	return err
}

// deleteCollectionMembers 执行 hash/set/zset 成员的批量 DELETE 并完成收尾：
// 元数据缺失/过期返回 0；实际删除大于零时推进 version/mtime 并在删空后
// 移除 key。table/col 由各仓库以固定表名与列名传入，opName 仅用于错误前缀。
func (r *KeyRepo) deleteCollectionMembers(ctx context.Context, key string, typ TypeID, table, col, opName string, members []any) (int, error) {
	if _, err := r.getMetaOf(ctx, key, typ); errors.Is(err, ErrNotFound) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	args := make([]any, 0, len(members)+1)
	args = append(args, key)
	args = append(args, members...)
	res, err := r.t.tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM %s WHERE "key" = ? AND %s IN (%s)`, table, col, placeholders(len(members))),
		args...)
	if err != nil {
		return 0, fmt.Errorf("kv: %s: %w", opName, err)
	}
	aff, _ := res.RowsAffected()
	if aff > 0 {
		if err := r.afterCollectionDelete(ctx, key, -aff); err != nil {
			return 0, err
		}
	}
	return int(aff), nil
}

// scanParams 是 Scan 参数归一化的唯一实现（K2）：空 pattern 视为 "*"，
// 非正 count 取默认 100；查询 count+1 以探测后续页，结果截到 count。
func scanParams(pattern string, count int) (string, int) {
	if pattern == "" {
		pattern = "*"
	}
	if count <= 0 {
		count = 100
	}
	return pattern, count
}

// parseInt64 把原始值按十进制解析为 int64，失败返回 ErrValueType
// （对齐 Redis INCR/HINCRBY 语义）。
func parseInt64(raw []byte) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0, ErrValueType
	}
	return v, nil
}

// addInt64 返回 cur+delta，溢出返回 ErrValueType。
func addInt64(cur, delta int64) (int64, error) {
	if (delta > 0 && cur > math.MaxInt64-delta) || (delta < 0 && cur < math.MinInt64-delta) {
		return 0, ErrValueType
	}
	return cur + delta, nil
}

// —— 对外方法 ——

// Get 返回 key 元数据；不存在或已过期返回 ErrNotFound。
func (r *KeyRepo) Get(ctx context.Context, key string) (KeyMeta, error) {
	return r.getMeta(ctx, key)
}

// Count 返回未过期 key 总数（可选 glob pattern 过滤）。
func (r *KeyRepo) Count(ctx context.Context, pattern string) (int64, error) {
	if pattern == "" {
		pattern = "*"
	}
	var n int64
	err := r.t.tx.QueryRowContext(ctx,
		`SELECT count(*) FROM __sb_kv_keys
		 WHERE "key" GLOB ? AND (etime IS NULL OR etime > ?)`,
		pattern, r.t.nowMs()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("kv: count keys: %w", err)
	}
	return n, nil
}

// Exists 返回给出的 key 中实际存在（且未过期）的个数，最多为 len(keys)。
// Redis EXISTS 语义：重复的 key 各计一次（重复入参保留在列表中逐一比对）。
func (r *KeyRepo) Exists(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	// K3：单条 IN 查询取回存在集合（去重后比对），替代逐 key 探测。
	uniq := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		uniq[k] = struct{}{}
	}
	args := make([]any, 0, len(uniq)+1)
	for k := range uniq {
		args = append(args, k)
	}
	args = append(args, r.t.nowMs())
	rows, err := r.t.tx.QueryContext(ctx,
		fmt.Sprintf(`SELECT "key" FROM __sb_kv_keys
		 WHERE "key" IN (%s) AND (etime IS NULL OR etime > ?)`, placeholders(len(uniq))),
		args...)
	if err != nil {
		return 0, fmt.Errorf("kv: exists key: %w", err)
	}
	defer rows.Close()
	found := make(map[string]struct{}, len(uniq))
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return 0, fmt.Errorf("kv: exists key row: %w", err)
		}
		found[k] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var n int64
	for _, k := range keys {
		if _, ok := found[k]; ok {
			n++
		}
	}
	return n, nil
}

// Delete 删除多个 key，返回实际删除数（不存在/已过期的 key 不计）。
func (r *KeyRepo) Delete(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	// K3：一条 IN 查询取回全部候选 meta（含已过期），替代逐 key getMetaAny。
	args := anyValues(keys)
	rows, err := r.t.tx.QueryContext(ctx,
		fmt.Sprintf(`SELECT "key", "type", etime FROM __sb_kv_keys WHERE "key" IN (%s)`,
			placeholders(len(keys))), args...)
	if err != nil {
		return 0, fmt.Errorf("kv: delete key scan: %w", err)
	}
	type victim struct {
		key     string
		typ     TypeID
		expired bool
	}
	now := r.t.nowMs()
	var victims []victim
	for rows.Next() {
		var v victim
		var typ int16
		var etime *int64
		if err := rows.Scan(&v.key, &typ, &etime); err != nil {
			rows.Close()
			return 0, fmt.Errorf("kv: delete key row: %w", err)
		}
		v.typ = TypeID(typ)
		v.expired = etime != nil && *etime <= now
		victims = append(victims, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	var n int64
	for _, v := range victims {
		if err := r.deleteCascade(ctx, v.key, v.typ); err != nil {
			return n, err
		}
		// 已过期的物理清除但不计入删除数（Redis 语义）。
		if v.expired {
			continue
		}
		n++
	}
	return n, nil
}

// Expire 设置相对过期时间（毫秒）。key 不存在/已过期返回 false。
// ttlMs <= 0 立即过期（Redis EXPIRE 非正数语义：等价删除）。
func (r *KeyRepo) Expire(ctx context.Context, key string, ttlMs int64) (bool, error) {
	return r.ExpireAt(ctx, key, r.t.nowMs()+ttlMs)
}

// ExpireAt 设置绝对过期时间（unix 毫秒）。
func (r *KeyRepo) ExpireAt(ctx context.Context, key string, atMs int64) (bool, error) {
	if _, err := r.getMeta(ctx, key); err != nil {
		return false, err
	}
	if atMs <= r.t.nowMs() {
		m, err := r.getMetaAny(ctx, key)
		if err != nil {
			return false, err
		}
		if err := r.deleteCascade(ctx, key, m.Type); err != nil {
			return false, err
		}
		return true, nil
	}
	res, err := r.t.tx.ExecContext(ctx,
		`UPDATE __sb_kv_keys SET etime = ?, version = version + 1, mtime = ? WHERE "key" = ?`,
		atMs, r.t.nowMs(), key)
	if err != nil {
		return false, fmt.Errorf("kv: expire key: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// Persist 移除过期时间。key 不存在或无 TTL 返回 false。
func (r *KeyRepo) Persist(ctx context.Context, key string) (bool, error) {
	if _, err := r.getMeta(ctx, key); err != nil {
		return false, err
	}
	res, err := r.t.tx.ExecContext(ctx,
		`UPDATE __sb_kv_keys SET etime = NULL, version = version + 1, mtime = ?
		 WHERE "key" = ? AND etime IS NOT NULL`,
		r.t.nowMs(), key)
	if err != nil {
		return false, fmt.Errorf("kv: persist key: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// Rename 重命名 key（目标已存在则覆盖）。源不存在返回 ErrNotFound。
func (r *KeyRepo) Rename(ctx context.Context, oldKey, newKey string) error {
	return r.rename(ctx, oldKey, newKey, false)
}

// RenameNX 仅当目标不存在时重命名；目标已存在返回 ErrKeyExists。
func (r *KeyRepo) RenameNX(ctx context.Context, oldKey, newKey string) error {
	return r.rename(ctx, oldKey, newKey, true)
}

func (r *KeyRepo) rename(ctx context.Context, oldKey, newKey string, notExists bool) error {
	if oldKey == newKey {
		if _, err := r.getMeta(ctx, oldKey); err != nil {
			return err
		}
		if notExists {
			return ErrKeyExists
		}
		return nil
	}
	src, err := r.getMeta(ctx, oldKey)
	if err != nil {
		return err
	}
	dst, err := r.getMetaAny(ctx, newKey)
	if err == nil {
		dstExpired := dst.Etime != nil && *dst.Etime <= r.t.nowMs()
		if notExists && !dstExpired {
			return ErrKeyExists
		}
		if err := r.deleteCascade(ctx, newKey, dst.Type); err != nil {
			return err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	table, err := dataTableFor(src.Type)
	if err != nil {
		return err
	}
	if _, err := r.t.tx.ExecContext(ctx,
		fmt.Sprintf(`UPDATE %s SET "key" = ? WHERE "key" = ?`, table), newKey, oldKey); err != nil {
		return fmt.Errorf("kv: rename key data: %w", err)
	}
	if _, err := r.t.tx.ExecContext(ctx,
		`UPDATE __sb_kv_keys SET "key" = ?, version = version + 1, mtime = ? WHERE "key" = ?`,
		newKey, r.t.nowMs(), oldKey); err != nil {
		return fmt.Errorf("kv: rename key meta: %w", err)
	}
	return nil
}

// Scan 游标式扫描 key（字典序；cursor 为上一页最后一个 key，空串从头开始）。
// pattern 为 glob 模式（空串 = "*"）；typeFilter 传 TypeAll 表示不过滤。
// 返回一页元数据与下一游标（空串表示扫完）。count<=0 时取默认 100。
func (r *KeyRepo) Scan(ctx context.Context, cursor, pattern string, typeFilter TypeID, count int) ([]KeyMeta, string, error) {
	pattern, count = scanParams(pattern, count)
	rows, err := r.t.tx.QueryContext(ctx,
		`SELECT "key", "type", version, etime, mtime, len FROM __sb_kv_keys
		 WHERE "key" > ? AND "key" GLOB ?
		   AND (? <= 0 OR "type" = ?)
		   AND (etime IS NULL OR etime > ?)
		 ORDER BY "key" LIMIT ?`,
		cursor, pattern, int16(typeFilter), int16(typeFilter), r.t.nowMs(), count+1)
	if err != nil {
		return nil, "", fmt.Errorf("kv: scan keys: %w", err)
	}
	defer rows.Close()

	out := make([]KeyMeta, 0, count)
	for rows.Next() {
		var m KeyMeta
		var typ int16
		if err := rows.Scan(&m.Key, &typ, &m.Version, &m.Etime, &m.Mtime, &m.Len); err != nil {
			return nil, "", fmt.Errorf("kv: scan keys row: %w", err)
		}
		m.Type = TypeID(typ)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > count {
		out = out[:count]
		next = out[len(out)-1].Key
	}
	return out, next, nil
}
