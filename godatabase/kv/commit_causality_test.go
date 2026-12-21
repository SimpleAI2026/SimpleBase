// 文件说明：commit_causality_test.go — INV-5 KV 提交后事件、回滚与主副表一致性测试
//
// 用法：GOWORK=off go test ./kv -run 'TestCommitEventCausality|TestUpdatePanicRollsBackTx'
//
// 调用架构：本文件 → Store.Update / View；复用同包测试数据库夹具。
package kv

import (
	"context"
	"errors"
	"testing"
)

func TestCommitEventCausality(t *testing.T) {
	ctx := context.Background()
	t.Run("回滚不产生事件", func(t *testing.T) {
		store := New(openTestStoreRaw(t))
		events := 0
		store.onWrite = func(context.Context) { events++ }
		err := store.Update(ctx, func(tx *Tx) error {
			if err := tx.Str().Set(ctx, "uncommitted", []byte("x")); err != nil {
				return err
			}
			return errors.New("rollback")
		})
		if err == nil || events != 0 {
			t.Fatalf("err=%v events=%d", err, events)
		}
		if err := store.View(ctx, func(tx *Tx) error {
			_, err := tx.Str().Get(ctx, "uncommitted")
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("回滚写入残留: %v", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("提交后事件 panic 不回放已提交数据", func(t *testing.T) {
		store := New(openTestStoreRaw(t), WithOnWrite(func(context.Context) { panic("publish") }))
		var panicValue any
		func() {
			defer func() { panicValue = recover() }()
			_ = store.Update(ctx, func(tx *Tx) error {
				return tx.Str().Set(ctx, "committed", []byte("v"))
			})
		}()
		if panicValue == nil {
			t.Fatal("提交后 panic 必须传播")
		}
		if err := store.View(ctx, func(tx *Tx) error {
			value, err := tx.Str().Get(ctx, "committed")
			if err != nil || string(value) != "v" {
				t.Fatalf("已提交数据丢失: %q %v", value, err)
			}
			for _, table := range []string{"__sb_kv_keys", "__sb_kv_strings"} {
				var rows int
				if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&rows); err != nil {
					return err
				}
				if rows != 1 {
					t.Fatalf("%s 行数 = %d，want 1", table, rows)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}
