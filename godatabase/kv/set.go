// 文件说明：set.go — godatabase/kv 中 SetRepo 等符号的实现
//
// 用法
//
//	type SetRepo struct{…}  // SetRepo 是 set 类型仓库（事务版，由 Tx.Set() 返回）
//	同包调用：placeholders() → hash.go, key.go
//
// 调用架构
//
//	[上游] tools/godb-cli, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/kv/set.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] bugfix_test.go, collections_test.go, conn_schema_test.go, core.go, executor.go 等 20 个
//	[关键引用] SetRepo ← executor.go；placeholders ← hash.go, key.go
//
// 主要符号
//
//	type SetRepo struct{…}
//	(r *SetRepo) Add(ctx context.Context, key string, elems ...[]byte) (int, error)
//	(r *SetRepo) Delete(ctx context.Context, key string, elems ...[]byte) (int, error)
//	(r *SetRepo) IsMember(ctx context.Context, key string, elem []byte) (bool, error)
//	(r *SetRepo) Members(ctx context.Context, key string) ([][]byte, error)
//	(r *SetRepo) membersOf(ctx context.Context, key string) ([][]byte, error)
//	(r *SetRepo) Pop(ctx context.Context, key string) ([]byte, error)
//	(r *SetRepo) validSetKeys(ctx context.Context, keys []string) ([]string, error)
//	... 另有 10 个顶层符号

package kv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// SetRepo 是 set 类型仓库（事务版，由 Tx.Set() 返回）。
type SetRepo struct{ t *Tx }

// Add 添加成员（SADD），返回实际新增数（去重）。
func (r *SetRepo) Add(ctx context.Context, key string, elems ...[]byte) (int, error) {
	if len(elems) == 0 {
		return 0, ErrArgument
	}
	kr := r.t.Key()
	exists, _, err := kr.guardWrite(ctx, key, TypeSet)
	if err != nil {
		return 0, err
	}
	// 入参去重
	uniq := make(map[string][]byte, len(elems))
	for _, e := range elems {
		uniq[string(e)] = e
	}
	added := 0
	for _, e := range uniq {
		if exists {
			var n int64
			if err := r.t.tx.QueryRowContext(ctx,
				`SELECT count(*) FROM __sb_kv_sets WHERE "key" = ? AND elem = ?`, key, e).Scan(&n); err != nil {
				return 0, fmt.Errorf("kv: set add check: %w", err)
			}
			if n > 0 {
				continue
			}
		}
		if _, err := r.t.tx.ExecContext(ctx,
			`INSERT INTO __sb_kv_sets ("key", elem) VALUES (?, ?)`, key, e); err != nil {
			return 0, fmt.Errorf("kv: set add insert: %w", err)
		}
		added++
	}
	if !exists || added > 0 {
		if err := kr.writeCollectionMeta(ctx, key, TypeSet, exists, int64(added)); err != nil {
			return 0, err
		}
	}
	return added, nil
}

// Delete 移除成员（SREM），返回实际删除数。删空后自动删除 key。
func (r *SetRepo) Delete(ctx context.Context, key string, elems ...[]byte) (int, error) {
	if len(elems) == 0 {
		return 0, ErrArgument
	}
	members := anyValues(elems)
	return r.t.Key().deleteCollectionMembers(ctx, key, TypeSet, "__sb_kv_sets", "elem", "set delete", members)
}

// IsMember 判断成员存在性（SISMEMBER）。key 不存在返回 false。
func (r *SetRepo) IsMember(ctx context.Context, key string, elem []byte) (bool, error) {
	if _, err := r.t.Key().getMetaOf(ctx, key, TypeSet); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var n int64
	err := r.t.tx.QueryRowContext(ctx,
		`SELECT count(*) FROM __sb_kv_sets WHERE "key" = ? AND elem = ?`, key, elem).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("kv: set ismember: %w", err)
	}
	return n > 0, nil
}

// Members 返回全部成员（SMEMBERS；按 elem 字典序）。key 不存在返回空。
func (r *SetRepo) Members(ctx context.Context, key string) ([][]byte, error) {
	if _, err := r.t.Key().getMetaOf(ctx, key, TypeSet); errors.Is(err, ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return r.membersOf(ctx, key)
}

func (r *SetRepo) membersOf(ctx context.Context, key string) ([][]byte, error) {
	return queryRows(ctx, r.t.tx, `SELECT elem FROM __sb_kv_sets WHERE "key" = ? ORDER BY elem`,
		"set members", 16, []any{key}, func(rows *sql.Rows) ([]byte, error) {
			var elem []byte
			if err := rows.Scan(&elem); err != nil {
				return nil, fmt.Errorf("kv: set members row: %w", err)
			}
			return elem, nil
		})
}

// Pop 随机弹出一个成员（SPOP）；空/不存在返回 ErrNotFound。
func (r *SetRepo) Pop(ctx context.Context, key string) ([]byte, error) {
	kr := r.t.Key()
	if _, err := kr.getMetaOf(ctx, key, TypeSet); err != nil {
		return nil, err
	}
	elem, err := queryScalar(ctx, r.t.tx, "set pop pick",
		`SELECT elem FROM __sb_kv_sets WHERE "key" = ? ORDER BY random() LIMIT 1`,
		scanOne[[]byte], key)
	if err != nil {
		return nil, err
	}
	if _, err := execCheckAffected(ctx, r.t.tx, "set pop delete",
		`DELETE FROM __sb_kv_sets WHERE "key" = ? AND elem = ?`, key, elem); err != nil {
		return nil, err
	}
	if err := kr.afterCollectionDelete(ctx, key, -1); err != nil {
		return nil, err
	}
	return elem, nil
}

// validSetKeys 校验集合运算的输入 keys：存在且未过期的 key 必须是 set 类型；
// 返回参与运算的有效 key 列表（去重）。不存在/已过期的 key 按空集处理。
func (r *SetRepo) validSetKeys(ctx context.Context, keys []string) ([]string, error) {
	kr := r.t.Key()
	valid := make([]string, 0, len(keys))
	for _, k := range dedupeStrings(keys) {
		m, err := kr.getMeta(ctx, k)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.Type != TypeSet {
			return nil, ErrKeyType
		}
		valid = append(valid, k)
	}
	return valid, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	if n == 1 {
		return "?"
	}
	return strings.Repeat("?,", n-1) + "?"
}

// setOp 是集合运算类型（SUNION / SINTER / SDIFF）。
type setOp int

const (
	setUnion setOp = iota
	setInter
	setDiff
)

// Union 并集（SUNION）。
func (r *SetRepo) Union(ctx context.Context, keys ...string) ([][]byte, error) {
	return r.combine(ctx, setUnion, keys)
}

// Inter 交集（SINTER）。
func (r *SetRepo) Inter(ctx context.Context, keys ...string) ([][]byte, error) {
	return r.combine(ctx, setInter, keys)
}

// Diff 差集（SDIFF：第一个 key 减去其余并集）。
func (r *SetRepo) Diff(ctx context.Context, keys ...string) ([][]byte, error) {
	return r.combine(ctx, setDiff, keys)
}

// combine 是 SUNION / SINTER / SDIFF 的共用核心：校验输入 key 类型，
// 按运算类型构造并执行对应的集合查询。
func (r *SetRepo) combine(ctx context.Context, op setOp, keys []string) ([][]byte, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// B19：SDIFF a a = ∅（第一个 key 也出现在减数中时差集为空）。
	// validSetKeys 会去重导致减数中的 first 被折叠，旧实现误返回整个 first。
	if op == setDiff {
		first := keys[0]
		for _, k := range keys[1:] {
			if k == first {
				return nil, nil
			}
		}
	}
	uniq := dedupeStrings(keys)
	valid, err := r.validSetKeys(ctx, uniq)
	if err != nil {
		return nil, err
	}
	switch op {
	case setUnion:
		if len(valid) == 0 {
			return nil, nil
		}
		args := anyValues(valid)
		query := fmt.Sprintf(`SELECT DISTINCT elem FROM __sb_kv_sets WHERE "key" IN (%s) ORDER BY elem`,
			placeholders(len(valid)))
		return queryRows(ctx, r.t.tx, query, "set union", 16, args, scanElem)
	case setInter:
		// 任一输入 key 不存在/已过期（空集）→ 交集为空
		if len(valid) < len(uniq) {
			return nil, nil
		}
		args := append(anyValues(valid), len(valid))
		query := fmt.Sprintf(`SELECT elem FROM __sb_kv_sets WHERE "key" IN (%s)
		 GROUP BY elem HAVING count(DISTINCT "key") = ? ORDER BY elem`,
			placeholders(len(valid)))
		return queryRows(ctx, r.t.tx, query, "set inter", 16, args, scanElem)
	default:
		// 第一个 key 必须在有效集合里（否则结果为空）
		first := keys[0]
		inValid := false
		for _, k := range valid {
			if k == first {
				inValid = true
				break
			}
		}
		if !inValid {
			return nil, nil
		}
		if len(valid) == 1 {
			return r.membersOf(ctx, first)
		}
		rest := make([]string, 0, len(valid)-1)
		for _, k := range valid {
			if k != first {
				rest = append(rest, k)
			}
		}
		args := append([]any{first}, anyValues(rest)...)
		query := fmt.Sprintf(`SELECT elem FROM __sb_kv_sets WHERE "key" = ?
		 AND elem NOT IN (SELECT elem FROM __sb_kv_sets WHERE "key" IN (%s))
		 ORDER BY elem`, placeholders(len(rest)))
		return queryRows(ctx, r.t.tx, query, "set diff", 16, args, scanElem)
	}
}

// UnionStore / InterStore / DiffStore：运算结果写入 dest（覆盖写），返回元素数。
func (r *SetRepo) UnionStore(ctx context.Context, dest string, keys ...string) (int, error) {
	return r.storeResult(ctx, dest, setUnion, keys)
}

func (r *SetRepo) InterStore(ctx context.Context, dest string, keys ...string) (int, error) {
	return r.storeResult(ctx, dest, setInter, keys)
}

func (r *SetRepo) DiffStore(ctx context.Context, dest string, keys ...string) (int, error) {
	return r.storeResult(ctx, dest, setDiff, keys)
}

func (r *SetRepo) storeResult(ctx context.Context, dest string, op setOp, keys []string) (int, error) {
	elems, err := r.combine(ctx, op, keys)
	if err != nil {
		return 0, err
	}
	kr := r.t.Key()
	// 覆盖写：dest 已存在先级联删除（无论类型）
	if m, err := kr.getMetaAny(ctx, dest); err == nil {
		if err := kr.deleteCascade(ctx, dest, m.Type); err != nil {
			return 0, err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	if len(elems) == 0 {
		return 0, nil // 空结果不落 key（Redis 语义：STORE 空结果删除 dest）
	}
	for _, e := range elems {
		if _, err := execCheckAffected(ctx, r.t.tx, "set store insert",
			`INSERT INTO __sb_kv_sets ("key", elem) VALUES (?, ?)`, dest, e); err != nil {
			return 0, err
		}
	}
	l := int64(len(elems))
	if err := kr.insertKey(ctx, dest, TypeSet, nil, &l); err != nil {
		return 0, err
	}
	return len(elems), nil
}

func scanElem(rows *sql.Rows) ([]byte, error) {
	var elem []byte
	err := rows.Scan(&elem)
	return elem, err
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
