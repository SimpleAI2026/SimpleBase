// 文件说明：state_property_test.go — KV 有状态参考模型与故障注入属性测试
//
// 用法：GOWORK=off go test -race ./kv；深套件加 -tags=proptest-deep。
//
// 调用架构：本文件 → internal/testutil/proptest → Store.Update/View → SQLite 内存库。
package kv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase/internal/testutil/proptest"
	_ "github.com/uglyer/go-sqlite3"
)

type propertyEntry struct {
	typ     TypeID
	text    string
	hash    map[string]string
	set     map[string]bool
	expires int64
}

type propertyModel map[string]propertyEntry

func (m propertyModel) active(key string, now int64) (propertyEntry, bool) {
	entry, ok := m[key]
	return entry, ok && (entry.expires == 0 || entry.expires > now)
}

func TestKVStateModel(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	now := int64(1000000)
	store := New(db, WithNowFunc(func() time.Time { return time.UnixMilli(now) }))
	if err := store.Update(context.Background(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}

	proptest.Check(t, 0, 0, func(t *testing.T, r *proptest.Rand) bool {
		for _, table := range []string{"__sb_kv_keys", "__sb_kv_strings", "__sb_kv_hashes", "__sb_kv_sets"} {
			if _, err := db.Exec(`DELETE FROM ` + table); err != nil {
				t.Fatal(err)
			}
		}
		now = 1000000
		model := propertyModel{}
		var trace []string
		keys := []string{"s0", "s1", "h0", "set0", "missing"}
		ctx := context.Background()
		for step := 0; step < 24; step++ {
			op := r.Intn(14)
			key := keys[r.Intn(len(keys))]
			value := fmt.Sprintf("v%d", step)
			fail := func(err error) bool {
				t.Logf("step=%d op=%d key=%q now=%d: %v\ntrace=%v", step, op, key, now, err, trace)
				return false
			}
			trace = append(trace, fmt.Sprintf("step=%d op=%d key=%s value=%s now=%d model=%v", step, op, key, value, now, model))
			switch op {
			case 0:
				if key != "s0" && key != "s1" {
					key = "s0"
				}
				err := store.Update(ctx, func(tx *Tx) error { return tx.Str().Set(ctx, key, []byte(value)) })
				if err != nil {
					return fail(err)
				}
				model[key] = propertyEntry{typ: TypeString, text: value}
			case 1:
				key = "s0"
				ttl := int64(r.Intn(3) + 1)
				err := store.Update(ctx, func(tx *Tx) error {
					_, err := tx.Str().SetWith(ctx, key, []byte(value), SetOptions{TTLms: &ttl})
					return err
				})
				if err != nil {
					return fail(err)
				}
				model[key] = propertyEntry{typ: TypeString, text: value, expires: now + ttl}
			case 2:
				if key != "s0" && key != "s1" {
					key = "s1"
				}
				err := store.View(ctx, func(tx *Tx) error {
					got, err := tx.Str().Get(ctx, key)
					entry, exists := model.active(key, now)
					if !exists {
						if !errors.Is(err, ErrNotFound) {
							return fmt.Errorf("missing get: %v", err)
						}
						return nil
					}
					if err != nil || string(got) != entry.text {
						return fmt.Errorf("get=%q err=%v want=%q", got, err, entry.text)
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 3:
				err := store.View(ctx, func(tx *Tx) error {
					names := []string{"s0", "s1", "s0", "missing"}
					values, found, err := tx.Str().GetMany(ctx, names...)
					if err != nil {
						return err
					}
					for i, name := range names {
						entry, exists := model.active(name, now)
						if exists && (entry.typ != TypeString || !found[i] || string(values[i]) != entry.text) {
							return fmt.Errorf("MGET[%d]=%q/%v want=%q", i, values[i], found[i], entry.text)
						}
						if !exists && found[i] {
							return fmt.Errorf("MGET[%d] 重复未命中位置错误", i)
						}
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 4:
				err := store.Update(ctx, func(tx *Tx) error {
					got, err := tx.Key().Delete(ctx, key, key)
					_, exists := model.active(key, now)
					if exists && got != 1 || !exists && got != 0 {
						return fmt.Errorf("DEL=%d exists=%v", got, exists)
					}
					return err
				})
				if err != nil {
					return fail(err)
				}
				delete(model, key)
			case 5:
				err := store.View(ctx, func(tx *Tx) error {
					names := []string{key, key, "missing"}
					got, err := tx.Key().Exists(ctx, names...)
					var want int64
					for _, name := range names {
						if _, exists := model.active(name, now); exists {
							want++
						}
					}
					if err != nil || got != want {
						return fmt.Errorf("EXISTS=%d/%v want=%d", got, err, want)
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 6:
				key = "h0"
				err := store.Update(ctx, func(tx *Tx) error {
					_, err := tx.Hash().Set(ctx, key, map[string][]byte{"f": []byte(value), "g": []byte("g")})
					return err
				})
				if err != nil {
					return fail(err)
				}
				model[key] = propertyEntry{typ: TypeHash, hash: map[string]string{"f": value, "g": "g"}}
			case 7:
				key = "h0"
				err := store.Update(ctx, func(tx *Tx) error {
					got, err := tx.Hash().Delete(ctx, key, "f", "f")
					entry, exists := model.active(key, now)
					want := 0
					if exists && entry.hash["f"] != "" {
						want = 1
					}
					if err != nil || got != want {
						return fmt.Errorf("HDEL=%d/%v want=%d", got, err, want)
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
				if entry, exists := model.active(key, now); exists {
					delete(entry.hash, "f")
					if len(entry.hash) == 0 {
						delete(model, key)
					} else {
						model[key] = entry
					}
				}
			case 8:
				key = "set0"
				err := store.Update(ctx, func(tx *Tx) error {
					_, err := tx.Set().Add(ctx, key, []byte("a"), []byte(value))
					return err
				})
				if err != nil {
					return fail(err)
				}
				entry, exists := model.active(key, now)
				if !exists || entry.set == nil {
					entry = propertyEntry{typ: TypeSet, set: map[string]bool{}}
				}
				entry.set["a"] = true
				entry.set[value] = true
				model[key] = entry
			case 9:
				err := store.View(ctx, func(tx *Tx) error {
					got, err := tx.Set().Diff(ctx, "set0", "set0")
					if err != nil || len(got) != 0 {
						return fmt.Errorf("SDIFF same=%v/%v", got, err)
					}
					got, err = tx.Set().Diff(ctx, "set0")
					entry, exists := model.active("set0", now)
					want := map[string]bool{}
					if exists {
						want = entry.set
					}
					if err != nil || len(got) != len(want) {
						return fmt.Errorf("SDIFF=%v/%v want=%v", got, err, want)
					}
					for _, item := range got {
						if !want[string(item)] {
							return fmt.Errorf("SDIFF 多余成员 %q", item)
						}
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 10:
				ttl := int64(r.Intn(3) - 1)
				err := store.Update(ctx, func(tx *Tx) error {
					changed, err := tx.Key().Expire(ctx, key, ttl)
					entry, exists := model.active(key, now)
					if !exists {
						if !errors.Is(err, ErrNotFound) || changed {
							return fmt.Errorf("Expire missing=%v/%v", changed, err)
						}
						return nil
					}
					if err != nil || !changed {
						return fmt.Errorf("Expire=%v/%v", changed, err)
					}
					if ttl <= 0 {
						delete(model, key)
					} else {
						entry.expires = now + ttl
						model[key] = entry
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 11:
				err := store.View(ctx, func(tx *Tx) error {
					var got []string
					cursor := ""
					for pages := 0; ; pages++ {
						items, next, err := tx.Key().Scan(ctx, cursor, "*", TypeAll, 1)
						if err != nil {
							return err
						}
						if pages > len(model) || len(items) > 1 {
							return fmt.Errorf("Scan 游标不收敛: pages=%d items=%v", pages, items)
						}
						for _, item := range items {
							got = append(got, item.Key)
						}
						if next == "" {
							break
						}
						if next == cursor {
							return errors.New("Scan 游标重复")
						}
						cursor = next
					}
					var want []string
					for name := range model {
						if _, exists := model.active(name, now); exists {
							want = append(want, name)
						}
					}
					sort.Strings(want)
					if fmt.Sprint(got) != fmt.Sprint(want) {
						return fmt.Errorf("Scan=%v want=%v", got, want)
					}
					return nil
				})
				if err != nil {
					return fail(err)
				}
			case 12:
				now += int64(r.Intn(3))
			case 13:
				panicValue := func() (value any) {
					defer func() { value = recover() }()
					_ = store.Update(ctx, func(tx *Tx) error {
						if err := tx.Str().Set(ctx, "panic", []byte("dirty")); err != nil {
							return err
						}
						panic("injected")
					})
					return nil
				}()
				if panicValue == nil {
					return fail(errors.New("PanicTx 未传播"))
				}
				delete(model, "panic")
				if err := store.View(ctx, func(tx *Tx) error {
					_, err := tx.Str().Get(ctx, "panic")
					if !errors.Is(err, ErrNotFound) {
						return fmt.Errorf("PanicTx 残留: %v", err)
					}
					return nil
				}); err != nil {
					return fail(err)
				}
			}
		}
		if err := checkPropertyPhysical(ctx, store, model); err != nil {
			t.Logf("物理一致性: %v\ntrace=%v", err, trace)
			return false
		}
		return true
	})
}

func checkPropertyPhysical(ctx context.Context, store *Store, model propertyModel) error {
	return store.View(ctx, func(tx *Tx) error {
		expected := map[TypeID]int{}
		for _, entry := range model {
			if entry.typ == TypeHash {
				expected[entry.typ] += len(entry.hash)
			} else if entry.typ == TypeSet {
				expected[entry.typ] += len(entry.set)
			} else {
				expected[entry.typ]++
			}
		}
		for _, item := range []struct {
			typ   TypeID
			table string
		}{{TypeString, "__sb_kv_strings"}, {TypeHash, "__sb_kv_hashes"}, {TypeSet, "__sb_kv_sets"}} {
			var rows int
			if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+item.table).Scan(&rows); err != nil {
				return err
			}
			if rows != expected[item.typ] {
				return fmt.Errorf("%s 行数=%d want=%d", item.table, rows, expected[item.typ])
			}
		}
		var keys int
		if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM __sb_kv_keys`).Scan(&keys); err != nil {
			return err
		}
		if keys != len(model) {
			return fmt.Errorf("主表行数=%d want=%d", keys, len(model))
		}
		return nil
	})
}
