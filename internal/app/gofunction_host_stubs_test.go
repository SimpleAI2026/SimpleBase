// 文件说明：gofunction_host_stubs_test.go — 数据绑定测试使用的 catalog / registry 桩
//
// 用法
//
//	go test ./internal/app -run 'TestGofunctionHost|TestProjectHost|TestHostFactory'
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/app/gofunction_host_stubs_test.go
//
// 主要符号
//
//	type catalogServiceStub
//	type registryStub
//	func (s *catalogServiceStub) ResolveProjectTenant(ctx, projectID)

package app

import (
	"context"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/registry"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// catalogServiceStub 只返回固定值，用于不触达数据库的绑定判定测试。
type catalogServiceStub struct{}

func (s *catalogServiceStub) ResolveProjectTenant(_ context.Context, _ string) (string, error) {
	return "tenant-1", nil
}

func (s *catalogServiceStub) GetDatabase(_ context.Context, _ auth.Principal, _, databaseID string) (catalog.Database, error) {
	return catalog.Database{ID: databaseID}, nil
}

func (s *catalogServiceStub) ResolveProjectStorage(_ context.Context, _, projectID string) (catalog.Database, error) {
	return catalog.Database{ID: projectID}, nil
}

func (s *catalogServiceStub) GetKVDatabase(_ context.Context, _, projectID string) (catalog.Database, error) {
	return catalog.Database{ID: projectID}, nil
}

// registryStub 的 Acquire 恒返回错误，确保「取租约前被拒绝」的用例不会误连数据库。
type registryStub struct{}

func (s *registryStub) Acquire(_ context.Context, _ catalog.Database, _ godatabase.AccessMode) (*registry.Lease, error) {
	return nil, errStubUnavailable
}

func (s *registryStub) CloseDatabase(_ context.Context, _ string) error { return nil }

type errStub string

func (e errStub) Error() string { return string(e) }

const errStubUnavailable = errStub("registry unavailable in test")
