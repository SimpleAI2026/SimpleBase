// 文件说明：local_state_mode_test.go — AfterWrite 水位文件按存储模式落盘的回归测试
//
// 用法
//
//	go test ./godatabase/ducklake -run 'TestAfterWrite(LocalModeSkipsCacheState|RemoteModePersistsCacheState)'

package ducklake

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/linkxzhou/SimpleBase/godatabase"
)

// newSpec 返回一个随机库标识（只用于定位水位文件路径）。
func newSpec() godatabase.Spec {
	return godatabase.Spec{ID: uuid.NewString(), ProjectID: "testprj1"}
}

// 本地模式：catalog 落在 data_dir，水位没有读方，不得在 cache_dir 下创建任何文件。
func TestAfterWriteLocalModeSkipsCacheState(t *testing.T) {
	db, _ := openTestLake(t)
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE lw (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	meta := newSpec()
	f := &Factory{CacheDir: cache, Syncer: NewLocalSyncer(), Options: DefaultOptions()}
	if err := f.AfterWrite(context.Background(), meta, db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, meta.ID)); !os.IsNotExist(err) {
		t.Fatalf("local mode must not create cache state dir, stat err=%v", err)
	}
}

// 远端模式：水位仍需持久化（重启时用于判断本地是否领先远端）。
func TestAfterWriteRemoteModePersistsCacheState(t *testing.T) {
	db, _ := openTestLake(t)
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE rw (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	meta := newSpec()
	f := &Factory{CacheDir: cache, Syncer: NewLocalSyncer(), Options: DefaultOptions(), Remote: RemoteStorage{Enabled: true}}
	if err := f.AfterWrite(context.Background(), meta, db); err != nil {
		t.Fatal(err)
	}
	st, ok := ReadLocalState(cache, meta.ID)
	if !ok || st.SnapshotID <= 0 {
		t.Fatalf("remote mode must persist local state: ok=%v st=%+v", ok, st)
	}
}
