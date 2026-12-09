// 文件说明：remote_manifest.go — FileSyncer 的远端 manifest 定位、读取与分页遍历。
//
// 用法
//
//	latestManifest 先按本地锚点探测，不能确认链尾时回退全量 List。
//
// 调用架构
//
//	FileSyncer.Restore / Flush → latestManifest → blob.Store
//
// 主要符号
//
//	latestManifest / manifestByAnchor / readManifest / forEachPage / manifestSeq
package filedb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/linkxzhou/SimpleBase/godatabase/blob"
)

// latestManifest 优先从本地序号向后探测；未确认链尾或锚点失效时通过
// 列表定位最新序号（B5：探测上限 32 不得当作链尾证明）。
func (s *FileSyncer) latestManifest(ctx context.Context, projectID string) (*Manifest, error) {
	prefix, err := s.keys.ProjectDatabasePrefix(projectID)
	if err != nil {
		return nil, err
	}
	manifestPrefix := prefix + "/manifest/"
	if local, localErr := s.readLocalState(projectID); localErr == nil && local != nil && local.Seq > 0 {
		best, confirmed, err := s.manifestByAnchor(ctx, projectID, local.Seq)
		if err == nil && confirmed {
			return best, nil
		}
	}
	return s.latestManifestByList(ctx, manifestPrefix)
}

// manifestByAnchor 从 base 向后探测至多 32 个 manifest。confirmed=true 表示
// 已确认链尾（best 为最新）；false 表示探测达上限未确认链尾、或锚点紧邻
// 即缺失（锚点失效，后方仍可能有版本）——两种情况都应回退全量 List。
func (s *FileSyncer) manifestByAnchor(ctx context.Context, projectID string, base int64) (*Manifest, bool, error) {
	var best *Manifest
	for i := int64(1); i <= 32; i++ {
		key, err := s.keys.ProjectDatabaseManifestKey(projectID, base+i)
		if err != nil {
			return nil, false, err
		}
		manifest, err := s.readManifest(ctx, key)
		if err != nil {
			return nil, false, err
		}
		if manifest == nil {
			// 遇到缺失：best 非零即确认链尾；best 为空说明锚点紧邻缺失，
			// 交由调用方回退 List（不据此断定远端无数据）。
			return best, best != nil, nil
		}
		best = manifest
	}
	return best, false, nil
}

func (s *FileSyncer) readManifest(ctx context.Context, key string) (*Manifest, error) {
	data, _, err := s.blobs.GetBytes(ctx, key)
	if err != nil {
		if errors.Is(err, blob.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("filedb: decode manifest: %w", err)
	}
	return &manifest, nil
}

func (s *FileSyncer) latestManifestByList(ctx context.Context, manifestPrefix string) (*Manifest, error) {
	var latestKey string
	var latestSeq int64
	if err := s.forEachPage(ctx, manifestPrefix, func(keys []string) error {
		for _, key := range keys {
			seq, err := manifestSeq(key)
			if err == nil && (latestKey == "" || seq > latestSeq) {
				latestKey, latestSeq = key, seq
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("filedb: list manifest: %w", err)
	}
	if latestKey == "" {
		return nil, nil
	}
	manifest, err := s.readManifest(ctx, latestKey)
	if err != nil {
		return nil, fmt.Errorf("filedb: read manifest: %w", err)
	}
	if manifest == nil {
		return nil, fmt.Errorf("filedb: read manifest: %w", blob.ErrNotFound)
	}
	if manifest.Seq != latestSeq {
		return nil, fmt.Errorf("filedb: manifest seq mismatch")
	}
	return manifest, nil
}

// forEachPage 逐页遍历前缀下对象，不透明 cursor 原样传递（F4：分页遍历
// 的唯一实现；B9：不得只用首页）。fn 返回错误立即中止；不把所有 key
// 装入内存。List 错误以裸形式返回，由调用方包装。
func (s *FileSyncer) forEachPage(ctx context.Context, prefix string, fn func(keys []string) error) error {
	cursor := ""
	for {
		keys, next, err := s.blobs.List(ctx, prefix, cursor, 1000)
		if err != nil {
			return err
		}
		if err := fn(keys); err != nil {
			return err
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}

func manifestSeq(key string) (int64, error) {
	base := path.Base(key)
	if !strings.HasSuffix(base, ".json") {
		return 0, fmt.Errorf("filedb: not a manifest key")
	}
	return strconv.ParseInt(strings.TrimSuffix(base, ".json"), 10, 64)
}
