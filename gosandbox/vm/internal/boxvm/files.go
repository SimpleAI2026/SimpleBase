// 文件说明：files.go — vm/box 与 vm/applevm 共用的 guest 文件操作适配
//
// 用法
//
//	ReadFile / WriteFile / RemoveFile / ListDir 在调用方完成 ensure 后经 box.Session
//	调用 agent/fs.go 的帧处理器；ErrorWrapper 保留各后端既有错误文本。
//
// 调用架构
//
//	[上游] gosandbox/vm/box, gosandbox/vm/applevm
//	[下游] gosandbox/box, gosandbox/vm
//
// 主要符号
//
//	ReadFile、WriteFile、RemoveFile、ListDir

package boxvm

import (
	"context"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

// ReadFile 读沙盒内的文件。
func ReadFile(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir, p string, maxFileBytes int, wrap ErrorWrapper) ([]byte, error) {
	p, err := vm.CleanPath(workdir, p, false)
	if err != nil {
		return nil, err
	}
	s, err := ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	limit := maxFileBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	data, err := s.ReadFile(p, limit+1)
	if err != nil {
		if vm.IsNotExist(err) {
			return nil, vm.ErrFileNotFound
		}
		return nil, wrap("read", err)
	}
	return data, nil
}

// WriteFile 写沙盒内的文件。
func WriteFile(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir, p string, data []byte, wrap ErrorWrapper) error {
	p, err := vm.CleanPath(workdir, p, false)
	if err != nil {
		return err
	}
	s, err := ensure(ctx, t)
	if err != nil {
		return err
	}
	if err := s.WriteFile(p, data, 0o644); err != nil {
		return wrap("write", err)
	}
	return nil
}

// RemoveFile 删除文件；不存在视为成功。
func RemoveFile(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir, p string, wrap ErrorWrapper) error {
	p, err := vm.CleanPath(workdir, p, false)
	if err != nil {
		return err
	}
	s, err := ensure(ctx, t)
	if err != nil {
		return err
	}
	if err := s.Remove(p); err != nil && !vm.IsNotExist(err) {
		return wrap("remove", err)
	}
	return nil
}

// ListDir 列一层目录。
func ListDir(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir, p string, wrap ErrorWrapper) ([]vm.FileEntry, error) {
	if p == "" {
		p = workdir
	}
	p, err := vm.CleanPath(workdir, p, true)
	if err != nil {
		return nil, err
	}
	s, err := ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	entries, err := s.ListDir(p)
	if err != nil {
		return nil, wrap("list", err)
	}
	base := strings.TrimSuffix(p, "/")
	out := make([]vm.FileEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, vm.FileEntry{
			Name: e.Name, Path: base + "/" + e.Name, Kind: e.Kind.KindName(),
			Size: e.Size, Mode: e.Mode, ModTime: time.Unix(0, e.ModNS),
		})
	}
	return out, nil
}
