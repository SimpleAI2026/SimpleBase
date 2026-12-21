package agenthttp

// helpers_test.go：子包内测试的最小 HTTP 夹具（与 api 同包测试的 doRequest 同形）。

import (
	"context"
)

// fakeUsage 是配额服务的最小假实现（与 api 同包测试同形）。
type fakeUsage struct {
	errLLM error
	errDB  error
	calls  []string
}

func (f *fakeUsage) CheckQuota(_ context.Context, _ string, kind string) error {
	f.calls = append(f.calls, kind)
	if kind == "llm" {
		return f.errLLM
	}
	return f.errDB
}
