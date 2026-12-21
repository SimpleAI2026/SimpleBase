// 文件说明：commit_causality_test.go — INV-5 SystemDB 提交、通知与缓冲的因果序测试
//
// 用法：go test -race ./internal/systemdb -run TestCommitEventCausality
//
// 调用架构：本文件 → Store.flushAllAsync 的提交前故障与提交后通知注入点。
package systemdb

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestCommitEventCausality(t *testing.T) {
	for _, test := range []struct {
		name         string
		commitErr    bool
		commitPanic  bool
		notifyPanic  bool
		wantRows     int
		wantBuffered int
		wantNotify   int
	}{
		{name: "提交前错误", commitErr: true, wantBuffered: 1},
		{name: "提交前 panic", commitPanic: true, wantBuffered: 1},
		{name: "提交成功", wantRows: 1, wantNotify: 1},
		{name: "提交后通知 panic", notifyPanic: true, wantRows: 1, wantNotify: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, db := newFlushTestStore(t)
			notifies := 0
			store.notifyWriteHook = func(context.Context) {
				notifies++
				if test.notifyPanic {
					panic("notify")
				}
			}
			if test.commitErr || test.commitPanic {
				store.flushCommitHook = func(context.Context) error {
					if test.commitPanic {
						panic("commit")
					}
					return errors.New("injected commit failure")
				}
			}
			store.RecordLog(LogEvent{ProjectID: "p1", Logger: "test", Message: "event"})

			var err error
			var panicValue any
			func() {
				defer func() { panicValue = recover() }()
				err = store.flushAllAsync(context.Background())
			}()
			if test.commitPanic || test.notifyPanic {
				if panicValue == nil {
					t.Fatal("注入的 panic 必须继续传播")
				}
			} else if panicValue != nil {
				t.Fatalf("意外 panic: %v", panicValue)
			}
			if test.commitErr && err == nil {
				t.Fatal("提交错误必须返回")
			}
			if !test.commitErr && err != nil {
				t.Fatalf("flush: %v", err)
			}
			if notifies != test.wantNotify {
				t.Fatalf("通知次数 = %d，want %d", notifies, test.wantNotify)
			}
			if got := len(store.logBuf); got != test.wantBuffered {
				t.Fatalf("缓冲行数 = %d，want %d", got, test.wantBuffered)
			}
			var rows int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sys_log_events`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if rows != test.wantRows {
				t.Fatalf("已提交行数 = %d，want %d", rows, test.wantRows)
			}
		})
	}
}

func TestExecTxPanicRollback(t *testing.T) {
	store, db := newFlushTestStore(t)
	notifies := 0
	store.notifyWriteHook = func(context.Context) { notifies++ }
	var panicValue any
	func() {
		defer func() { panicValue = recover() }()
		_, _ = execTx(context.Background(), store, func(ctx context.Context, tx *sql.Tx) (struct{}, error) {
			if _, err := tx.ExecContext(ctx, `CREATE TABLE tx_panic(id INTEGER)`); err != nil {
				return struct{}{}, err
			}
			panic("tx")
		})
	}()
	if panicValue == nil {
		t.Fatal("事务 panic 必须传播")
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='tx_panic'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || notifies != 0 {
		t.Fatalf("panic 后表数=%d 通知=%d", rows, notifies)
	}
	if _, err := execTx(context.Background(), store, func(ctx context.Context, tx *sql.Tx) (struct{}, error) {
		_, err := tx.ExecContext(ctx, `CREATE TABLE tx_committed(id INTEGER)`)
		return struct{}{}, err
	}); err != nil {
		t.Fatal(err)
	}
	if notifies != 1 {
		t.Fatalf("提交后通知 = %d，want 1", notifies)
	}
}
