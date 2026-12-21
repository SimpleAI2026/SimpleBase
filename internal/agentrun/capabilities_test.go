// 文件说明：capabilities_test.go — 能力快照的 ACP 可用性组合（未启用 / 内核缺失 / 注入执行器）
//
// 用法
//
//	go test ./internal/agentrun -run TestCapabilitiesACP

package agentrun

import (
	"context"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

// stubExecutor 只满足 Executor 接口；能力判定不应调用它。
type stubExecutor struct{}

func (stubExecutor) Run(context.Context, cloudagent.ExecutorInput, acp.EmitFunc) (cloudagent.ExecutorResult, error) {
	return cloudagent.ExecutorResult{}, nil
}

func TestCapabilitiesACPNotEnabled(t *testing.T) {
	rt := &cloudagent.Runtime{Options: cloudagent.RunOptions{Command: "definitely-not-installed-acp"}}
	s := NewService(Config{ACPEnabled: false}, Ports{}, rt, nil)
	caps := s.Capabilities()
	if caps.ACPEnabled || caps.ACPReady {
		t.Fatalf("disabled must not be ready: %+v", caps)
	}
	if caps.ACPDetail != ACPDetailDisabled {
		t.Fatalf("detail = %q, want %q", caps.ACPDetail, ACPDetailDisabled)
	}
}

func TestCapabilitiesACPMissingBinary(t *testing.T) {
	rt := &cloudagent.Runtime{Options: cloudagent.RunOptions{Command: "definitely-not-installed-acp"}}
	s := NewService(Config{ACPEnabled: true}, Ports{}, rt, nil)
	caps := s.Capabilities()
	if !caps.ACPEnabled || caps.ACPReady {
		t.Fatalf("enabled without binary must not be ready: %+v", caps)
	}
	if !strings.Contains(caps.ACPDetail, "acp agent binary not found") {
		t.Fatalf("detail = %q, want binary-not-found", caps.ACPDetail)
	}
}

func TestCapabilitiesACPExecutorInjected(t *testing.T) {
	rt := &cloudagent.Runtime{
		Options:  cloudagent.RunOptions{Command: "definitely-not-installed-acp"},
		Executor: stubExecutor{},
	}
	s := NewService(Config{ACPEnabled: true}, Ports{}, rt, nil)
	caps := s.Capabilities()
	if !caps.ACPReady || caps.ACPDetail != ACPDetailExecutorInjected {
		t.Fatalf("injected executor must be ready: %+v", caps)
	}
}

func TestCapabilitiesACPRuntimeMissing(t *testing.T) {
	s := NewService(Config{ACPEnabled: true}, Ports{}, nil, nil)
	caps := s.Capabilities()
	if caps.ACPReady || caps.ACPDetail != ACPDetailRuntimeMissing {
		t.Fatalf("nil runtime: %+v", caps)
	}
}
