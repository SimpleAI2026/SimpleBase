// 文件说明：process.go — ACP Agent 子进程托管：进程组派发、整组回收、stderr 有界扫描与脱敏
//
// 用法
//
//	proc, err := spawnProc(ctx, procSpec{Binary: "codex-acp", Args: nil, Dir: work, Env: env})
//	defer proc.kill()
//	proc.stdout() / proc.stderr() / proc.stdin() / proc.pid()
//	proc.wait()
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/process.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore（RedactSecrets）
//	[同包] conn.go, linefilter.go, runner.go
//
// 主要符号
//
//	type procSpec struct{…}
//	type proc struct{…}
//	func spawnProc(ctx context.Context, spec procSpec) (*proc, error)
//	func (p *proc) stdin() io.Writer
//	func (p *proc) stdout() io.Reader
//	func (p *proc) stderr() io.Reader
//	func (p *proc) pid() int
//	func (p *proc) kill()
//	func (p *proc) wait() error
//	func LiveAgents() int
//	func LiveAgentPIDs() []int
//
// 进程组语义：Setpgid 派发后用 Kill(-pid) 整组回收，避免 codex-acp 派生的
// 子代理 / shell 残留成孤儿。stderr 只做有界扫描（单行上限）并脱敏，绝不原样落库。

package acp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"sync"
	"syscall"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// stderrLineCap 是 stderr 单行扫描上限（1 MiB）。
const stderrLineCap = 1 << 20

// liveProcs 记录已派发但尚未回收（未 Wait）的 Agent 子进程 pid。
// 只用于停机时的残留告警，不参与任何执行逻辑。
var (
	liveMu    sync.Mutex
	liveProcs = map[int]struct{}{}
)

// trackProc 登记 / 注销一个子进程 pid。
func trackProc(pid int, live bool) {
	liveMu.Lock()
	defer liveMu.Unlock()
	if live {
		liveProcs[pid] = struct{}{}
		return
	}
	delete(liveProcs, pid)
}

// LiveAgents 返回尚未回收的 Agent 子进程数。
//
// 停机时若 run 收尾超时，会留下未 Close 的 Runner；宿主据此打残留告警。
// 子进程是独立进程组（Setpgid），不会随宿主退出自动消失，需要运维按 pid 排查。
func LiveAgents() int {
	liveMu.Lock()
	defer liveMu.Unlock()
	return len(liveProcs)
}

// LiveAgentPIDs 返回尚未回收的 Agent 子进程 pid（升序）。
func LiveAgentPIDs() []int {
	liveMu.Lock()
	defer liveMu.Unlock()
	out := make([]int, 0, len(liveProcs))
	for pid := range liveProcs {
		out = append(out, pid)
	}
	sort.Ints(out)
	return out
}

// procSpec 描述一次子进程派发。
type procSpec struct {
	Binary string
	Args   []string
	Dir    string
	Env    []string
	// OnStderr 接收脱敏后的每一行 stderr；nil 时只丢弃。
	OnStderr func(line string)
}

// proc 是一个已派发的 Agent 子进程。
//
// 生命周期约束：os/exec 的 Wait 会关闭三路管道，因此必须在 stdout 读完（连接关闭）
// 之后才调用 finish；spawnProc 本身不启动 Wait。
type proc struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	stderr     io.ReadCloser
	waited     chan error
	waitDone   chan struct{}
	once       sync.Once
	finishOnce sync.Once
}

// spawnProc 派发子进程并接管三路管道。
func spawnProc(spec procSpec) (*proc, error) {
	if spec.Binary == "" {
		return nil, errors.New("acp: empty agent binary")
	}
	cmd := exec.Command(spec.Binary, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	// 独立进程组：取消时能一次回收 codex-acp 及其派生的所有后代。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acp: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("acp: stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("acp: stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("acp: start agent: %w", err)
	}
	trackProc(cmd.Process.Pid, true)
	p := &proc{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, waited: make(chan error, 1), waitDone: make(chan struct{})}
	if spec.OnStderr != nil {
		go p.scanStderr(spec.OnStderr)
	}
	return p, nil
}

// scanStderr 有界扫描 stderr，逐行脱敏后交给回调。
func (p *proc) scanStderr(onLine func(string)) {
	sc := bufio.NewScanner(p.stderr)
	sc.Buffer(nil, stderrLineCap)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		onLine(agentcore.RedactSecrets(line))
	}
	if err := sc.Err(); err != nil && !errors.Is(err, os.ErrClosed) {
		// 继续排空，否则 Agent 写满管道后会阻塞。
		_, _ = io.Copy(io.Discard, p.stderr)
	}
}

func (p *proc) stdinWriter() io.Writer  { return p.stdin }
func (p *proc) stdoutReader() io.Reader { return p.stdout }
func (p *proc) pid() int                { return p.cmd.Process.Pid }

// kill 整组回收（SIGKILL 发送给 -pid）。
func (p *proc) kill() {
	p.once.Do(func() {
		if p.cmd.Process == nil {
			return
		}
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		_ = p.cmd.Process.Kill()
		_ = p.stdin.Close()
	})
}

// signal 给整组发送信号（优雅取消）。
func (p *proc) signal(sig syscall.Signal) error {
	if p.cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-p.cmd.Process.Pid, sig)
}

// finish 在 stdout 读完后回收子进程（唯一允许调用 Wait 的入口）。
func (p *proc) finish() {
	p.finishOnce.Do(func() {
		_ = p.stdin.Close()
		err := p.cmd.Wait()
		if p.cmd.Process != nil {
			trackProc(p.cmd.Process.Pid, false)
		}
		close(p.waitDone)
		p.waited <- err
	})
}

// exited 报告进程是否已退出（受 waitDone 保护）。
func (p *proc) exited() bool {
	select {
	case <-p.waitDone:
		return true
	default:
		return false
	}
}

// wait 等待进程退出。调用方必须先读完 stdout，或先 kill。
func (p *proc) wait() error {
	return <-p.waited
}
