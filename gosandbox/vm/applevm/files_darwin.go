//go:build darwin

// 文件说明：files_darwin.go — applevm 的 guest 文件操作适配
//
// 用法
//
//	ReadFile / WriteFile / RemoveFile / ListDir 经 box.Session 调用 agent/fs.go 的帧处理器。

package applevm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/gosandbox/proto"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

func (d *Driver) ReadFile(ctx context.Context, t vm.Target, p string) ([]byte, error) {
	p, err := vm.CleanPath(d.workdir(t), p, false)
	if err != nil {
		return nil, err
	}
	s, err := d.ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	limit := d.opts.MaxFileBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	data, err := s.ReadFile(p, limit+1)
	if err != nil {
		if isNotExist(err) {
			return nil, vm.ErrFileNotFound
		}
		return nil, fmt.Errorf("%w: read: %v", vm.ErrBackend, err)
	}
	return data, nil
}

func (d *Driver) WriteFile(ctx context.Context, t vm.Target, p string, data []byte) error {
	p, err := vm.CleanPath(d.workdir(t), p, false)
	if err != nil {
		return err
	}
	s, err := d.ensure(ctx, t)
	if err != nil {
		return err
	}
	if err := s.WriteFile(p, data, 0o644); err != nil {
		return fmt.Errorf("%w: write: %v", vm.ErrBackend, err)
	}
	return nil
}

func (d *Driver) RemoveFile(ctx context.Context, t vm.Target, p string) error {
	p, err := vm.CleanPath(d.workdir(t), p, false)
	if err != nil {
		return err
	}
	s, err := d.ensure(ctx, t)
	if err != nil {
		return err
	}
	if err := s.Remove(p); err != nil && !isNotExist(err) {
		return fmt.Errorf("%w: remove: %v", vm.ErrBackend, err)
	}
	return nil
}

func (d *Driver) ListDir(ctx context.Context, t vm.Target, p string) ([]vm.FileEntry, error) {
	if p == "" {
		p = d.workdir(t)
	}
	p, err := vm.CleanPath(d.workdir(t), p, true)
	if err != nil {
		return nil, err
	}
	s, err := d.ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	entries, err := s.ListDir(p)
	if err != nil {
		return nil, fmt.Errorf("%w: list: %v", vm.ErrBackend, err)
	}
	base := strings.TrimSuffix(p, "/")
	out := make([]vm.FileEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, vm.FileEntry{Name: e.Name, Path: base + "/" + e.Name, Kind: kindOf(e.Kind), Size: e.Size, Mode: e.Mode, ModTime: time.Unix(0, e.ModNS)})
	}
	return out, nil
}

func kindOf(k proto.FileKind) string {
	switch k {
	case proto.FileRegular:
		return "file"
	case proto.FileDir:
		return "directory"
	case proto.FileSymlink:
		return "symlink"
	}
	return "other"
}
