// 文件说明：lease_fencing_test.go — filedb 的 INV-2 租约 Fencing 与默认纪元回归测试
//
// 用法：GOWORK=off go test ./filedb -run TestLeaseFencing
//
// 调用架构：本文件 → internal/testutil.CheckLeaseFencing + FileSyncer。
package filedb

import (
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase/blob"
	"github.com/linkxzhou/SimpleBase/godatabase/internal/testutil"
)

func TestLeaseFencing(t *testing.T) {
	testutil.CheckLeaseFencing(t)
	first := NewFileSyncer(nil, blob.KeyBuilder{}, t.TempDir(), 0, 0, nil)
	second := NewFileSyncer(nil, blob.KeyBuilder{}, t.TempDir(), 0, 0, nil)
	if first.writerEpoch <= 0 || second.writerEpoch <= 0 {
		t.Fatalf("默认 WriterEpoch 必须为正: %d / %d", first.writerEpoch, second.writerEpoch)
	}
	if first.writerEpoch == second.writerEpoch {
		t.Fatalf("两个无租约写者共用纪元: %d", first.writerEpoch)
	}
	first.SetWriterEpoch("project", 0)
	first.SetWriterEpoch("project", 7)
	first.mu.Lock()
	epoch := first.projects["project"].epoch
	first.mu.Unlock()
	if epoch != 7 {
		t.Fatalf("租约纪元 = %d，want 7", epoch)
	}
}
