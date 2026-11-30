//go:build darwin

// 文件说明：capabilities_darwin.go — applevm 的日志、端口与磁盘用量能力
//
// 用法
//
//	LogSource 和 PortDialer 复用 box.Session；Meter 用宿主 du 统计稀疏盘与日志实际占用。
//	Watcher / Snapshotter / Pauser 不实现，因此上层 capabilities 对这些能力返回 false。

package applevm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/linkxzhou/SimpleBase/gosandbox/box"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

func (d *Driver) ReadOnlyMounts() bool { return true }

func (d *Driver) Logs(_ context.Context, name string, q vm.LogQuery) ([]vm.LogRecord, error) {
	opt := box.TailOptions{Lines: q.Lines, Since: q.Since}
	for _, stream := range q.Streams {
		switch stream {
		case "stdout":
			opt.Streams = append(opt.Streams, box.StreamStdout)
		case "stderr":
			opt.Streams = append(opt.Streams, box.StreamStderr)
		}
	}
	if s := d.liveSession(name); s != nil {
		if recs, err := s.Logs(nil, opt); err == nil {
			return toVMLogs(recs), nil
		}
	}
	dir, err := d.dir(name)
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, "logs")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: logs: %v", vm.ErrBackend, err)
	}
	seen := map[string]bool{}
	var names []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".log")
		if name == entry.Name() || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	var all []box.Record
	for _, name := range names {
		recs, err := box.Tail(dir, name, opt)
		if err != nil {
			return nil, fmt.Errorf("%w: logs: %v", vm.ErrBackend, err)
		}
		all = append(all, recs...)
	}
	return toVMLogs(all), nil
}

func toVMLogs(recs []box.Record) []vm.LogRecord {
	out := make([]vm.LogRecord, 0, len(recs))
	for _, r := range recs {
		stream := "stdout"
		if r.Stream == box.StreamStderr {
			stream = "stderr"
		}
		out = append(out, vm.LogRecord{Stream: stream, Time: r.Time, Data: r.Data})
	}
	return out
}

func (d *Driver) DialPort(ctx context.Context, name string, port uint16) (io.ReadWriteCloser, error) {
	s := d.liveSession(name)
	if s == nil {
		return nil, fmt.Errorf("%w: sandbox %q is not running", vm.ErrBackend, name)
	}
	conn, err := s.DialPort(ctx, port)
	if err != nil {
		return nil, fmt.Errorf("%w: dial port %d: %v", vm.ErrBackend, port, err)
	}
	return conn, nil
}

func (d *Driver) Metrics(ctx context.Context, name string) (vm.Metrics, error) {
	root, err := d.dir(name)
	if err != nil {
		return vm.Metrics{}, err
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return vm.Metrics{}, vm.ErrNotFound
	}
	out, err := exec.CommandContext(ctx, "/usr/bin/du", "-sk", root).Output()
	if err != nil {
		return vm.Metrics{}, fmt.Errorf("%w: disk usage: %v", vm.ErrBackend, err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 1 {
		return vm.Metrics{}, fmt.Errorf("%w: disk usage: empty du output", vm.ErrBackend)
	}
	kib, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return vm.Metrics{}, fmt.Errorf("%w: disk usage: %v", vm.ErrBackend, err)
	}
	return vm.Metrics{DiskUsedBytes: kib * 1024, Backend: "none"}, nil
}

var (
	_ vm.LogSource  = (*Driver)(nil)
	_ vm.PortDialer = (*Driver)(nil)
	_ vm.Meter      = (*Driver)(nil)
)
