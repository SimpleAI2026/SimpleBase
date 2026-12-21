// 文件说明：syncx.go — filedb 与 ducklake 共用的远端同步基础辅助（纪元生成、原子状态 JSON、周期循环）。
package syncx

import (
	"context"
	crand "crypto/rand"
	"encoding/json"
	"os"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase/atomicfile"
)

// RandomWriterEpoch 生成进程级默认写纪元（UnixNano 低 8 位混入随机数，降低双实例同毫秒碰撞）。
func RandomWriterEpoch() int64 {
	var b [4]byte
	if _, err := crand.Read(b[:]); err != nil {
		return time.Now().UnixNano()
	}
	return time.Now().UnixNano()&^0xFF | int64(b[0])
}

// ReadJSONFile 读取本地 JSON 状态文件；文件不存在或为空返回 (false, nil)。
func ReadJSONFile(path string, dst any) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if len(data) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return false, err
	}
	return true, nil
}

// WriteJSONAtomic 确保父目录存在并以 0644 原子写入 JSON。
func WriteJSONAtomic(path string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return atomicfile.WriteEnsureDir(path, body, 0o644)
}

// RunPeriodic 运行周期性同步循环，直到 ctx 取消或 stopCh 关闭，并在退出时关闭 doneCh。
func RunPeriodic(ctx context.Context, interval time.Duration, stopCh <-chan struct{}, doneCh chan<- struct{}, tick func(context.Context)) {
	defer close(doneCh)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stopCh:
			return
		case <-ticker.C:
			tick(ctx)
		}
	}
}
