// 文件说明：retry_conflict_test.go — 用户库乐观并发冲突的有限重放与耗尽后的 ErrWriteConflict
//
// 用法
//
//	cd godatabase && GOWORK=off go test ./registry -run 'TestRetryConflict'
//
// 主要符号
//
//	TestRetryConflictReplaysThenSucceeds
//	TestRetryConflictExhaustedWrapsSentinel
//	TestRetryConflictLeavesOtherErrorsAlone
//	TestRunBatchNeverReplaysIndependentBatch
//	TestRunBatchReplaysTransactionalBatch

package registry

import (
	"context"
	"errors"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase"
)

var errDuckConflict = errors.New("TransactionContext Error: Conflict on update! with transaction 42")

func TestRetryConflictReplaysThenSucceeds(t *testing.T) {
	calls := 0
	err := retryConflict(context.Background(), func() error {
		calls++
		if calls < 3 {
			return errDuckConflict
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d, want nil/3", err, calls)
	}
}

func TestRetryConflictExhaustedWrapsSentinel(t *testing.T) {
	calls := 0
	err := retryConflict(context.Background(), func() error { calls++; return errDuckConflict })
	if !errors.Is(err, godatabase.ErrWriteConflict) {
		t.Fatalf("err=%v, want ErrWriteConflict", err)
	}
	if calls != conflictRetries+1 {
		t.Fatalf("calls=%d, want %d", calls, conflictRetries+1)
	}
}

func TestRetryConflictLeavesOtherErrorsAlone(t *testing.T) {
	boom := errors.New("boom")
	calls := 0
	if err := retryConflict(context.Background(), func() error { calls++; return boom }); !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("err=%v calls=%d, want boom/1", err, calls)
	}
}

func TestIsTransactionConflictMatchesBothEngines(t *testing.T) {
	for _, msg := range []string{"Transaction conflict: x", "TransactionContext Error: Conflict on update!", "TransactionContext Error: Conflict on tuple deletion!"} {
		if !godatabase.IsTransactionConflict(errors.New(msg)) {
			t.Errorf("not recognised as conflict: %q", msg)
		}
	}
	if godatabase.IsTransactionConflict(errors.New("syntax error")) {
		t.Error("unrelated error classified as conflict")
	}
}

// 非事务批处理的前几条已各自提交：冲突时不得整批重放（否则前几条被执行两次）。
func TestRunBatchNeverReplaysIndependentBatch(t *testing.T) {
	calls := 0
	err := runBatch(context.Background(), false, func() error { calls++; return errDuckConflict })
	if calls != 1 {
		t.Fatalf("independent batch executed %d times, want exactly 1", calls)
	}
	if !errors.Is(err, godatabase.ErrWriteConflict) {
		t.Fatalf("err=%v, want ErrWriteConflict", err)
	}
}

func TestRunBatchReplaysTransactionalBatch(t *testing.T) {
	calls := 0
	err := runBatch(context.Background(), true, func() error {
		calls++
		if calls == 1 {
			return errDuckConflict
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d, want nil/2", err, calls)
	}
}
