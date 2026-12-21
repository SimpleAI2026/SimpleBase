package functionhttp

// helpers_test.go：子包内测试的最小 HTTP 夹具（与 api 同包测试的 doRequest 同形）。

import (
	"context"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// fakeAudit 是审计服务的最小假实现（与 api 同包测试同形）。
type fakeAudit struct {
	ops    []catalog.Operation
	err    error
	last   httpkit.AuditEvent
	recErr error
}

func (f *fakeAudit) Record(_ context.Context, e httpkit.AuditEvent) error {
	f.last = e
	return f.recErr
}

func (f *fakeAudit) ListOperations(context.Context, string, string, int) ([]catalog.Operation, error) {
	return f.ops, f.err
}
