// 文件说明：lease_fencing_test.go — ducklake 的 INV-2 租约 Fencing 与纪元覆盖回归测试
//
// 用法：GOWORK=off go test ./ducklake -run TestLeaseFencing
//
// 调用架构：本文件 → internal/testutil.CheckLeaseFencing + CatalogSyncer。
package ducklake

import (
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase/internal/testutil"
)

func TestLeaseFencing(t *testing.T) {
	testutil.CheckLeaseFencing(t)
	first := NewCatalogSyncer(nil, RemoteStorage{}, t.TempDir(), CatalogSyncOptions{}, "", nil, nil)
	second := NewCatalogSyncer(nil, RemoteStorage{}, t.TempDir(), CatalogSyncOptions{}, "", nil, nil)
	if first.WriterEpoch <= 0 || second.WriterEpoch <= 0 || first.WriterEpoch == second.WriterEpoch {
		t.Fatalf("无租约默认纪元无效: %d / %d", first.WriterEpoch, second.WriterEpoch)
	}
	first.SetWriterEpoch("db", 0)
	if got := first.writerEpochFor("db"); got != first.WriterEpoch {
		t.Fatalf("非正纪元覆盖默认值: got=%d want=%d", got, first.WriterEpoch)
	}
	first.SetWriterEpoch("db", 7)
	if got := first.writerEpochFor("db"); got != 7 {
		t.Fatalf("租约纪元 = %d，want 7", got)
	}
}
