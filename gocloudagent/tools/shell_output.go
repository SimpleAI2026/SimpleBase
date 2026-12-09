// 文件说明：shell_output.go — 本机 shell 的有界输出缓冲与统一工具结果封装。
//
// 用法
//
//	runShell → shellResult → formatShell；boundedBuffer 限制 stdout/stderr 内存。
//
// 调用架构
//
//	Workspace shell 工具 → gosandbox/host.Result → 工具统一错误信封。
//
// 主要符号
//
//	boundedBuffer / shellResult / formatShell
package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gosandbox/host"
)

// boundedBuffer 最多保留 limit 字节，其余丢弃；总是报告写入了全部输入（io.Writer 契约，
// 否则 os/exec 的复制协程会因短写停止排空管道）。多个 Writer（stdout/stderr 指向同一个
// 实例时 os/exec 只会起一个复制协程；这里仍加锁以便独立使用时安全）。
type boundedBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if remain := b.limit - len(b.buf); remain > 0 {
		keep := p
		if len(keep) > remain {
			keep = keep[:remain]
		}
		b.buf = append(b.buf, keep...)
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// shellResult 把隔离执行的结果转成工具返回值。
func shellResult(res host.Result, timeout time.Duration) string {
	if res.TimedOut {
		return ErrEnvelope("timeout", fmt.Sprintf("命令超过 %s 未结束", timeout))
	}
	var cmdErr error
	if res.ExitCode != 0 {
		cmdErr = fmt.Errorf("exit status %d", res.ExitCode)
	}
	return formatShell(truncateText(string(res.Output), ShellOutputLimit), res.ExitCode, cmdErr, res.Limits, res.Warnings...)
}

// formatShell 生成统一信封。配置了资源限额却没有生效时，如实写 limits=unenforced；
// 隔离层给出的安全提示（如强制 deny 表被关闭）原样放进 warnings，不吞掉。
func formatShell(text string, code int, cmdErr error, limits host.Limits, warnings ...string) string {
	body := map[string]any{"ok": cmdErr == nil, "output": text}
	if limits.Configured && !limits.Enforced {
		body["limits"] = "unenforced"
	}
	if len(warnings) > 0 {
		body["warnings"] = warnings
	}
	if cmdErr != nil {
		name := "command_failed"
		var exitErr *exec.ExitError
		if errors.As(cmdErr, &exitErr) || code > 0 {
			name = fmt.Sprintf("exit_%d", code)
		}
		body["exit_code"] = code
		body["error"] = map[string]any{"code": name, "message": truncateText(cmdErr.Error(), 300)}
	}
	b, _ := json.Marshal(body)
	return string(b)
}
