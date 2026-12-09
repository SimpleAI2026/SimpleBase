// 文件说明：runner.go — internal/functionrun 中 ErrTooManyRuns、Store 等符号的实现
//
// 用法
//
//	NewRunner(store Store, maxConcurrent int) *Runner
//	(r *Runner) Acquire() bool
//	(r *Runner) Release()
//
// 调用架构
//
//	[上游] internal/api, internal/app, internal/trigger
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/functionrun/runner.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction, internal/systemdb
//
// 主要符号
//
//	var ErrTooManyRuns
//	type Store interface {…}
//	type Request struct {…}
//	type Result struct {…}
//	type Runner struct {…}
//	NewRunner(store Store, maxConcurrent int) *Runner
//	... 另有 4 个顶层符号

package functionrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction"
	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

var ErrTooManyRuns = errors.New("too_many_go_runs")

type Store interface {
	ResolveActiveSource(ctx context.Context, projectID, name string) (systemdb.GoFuncVersion, error)
	RecordGoFuncInvoke(ctx context.Context, projectID, funcName, functionName string, version int64, channel string, statusCode int, durationMs int64, requestID, actor string)
}

type Request struct {
	ProjectID  string
	FuncFile   string
	FuncExport string
	Input      json.RawMessage
	Channel    string
	RequestID  string
	Actor      string
	// Permissions 是本次调用的项目权限集合；为空表示不注入数据绑定。
	Permissions []auth.Permission
	// DatabaseID 是数据绑定的目标库；为空时由绑定实现按项目解析。
	DatabaseID string
}

type Result struct {
	Output     json.RawMessage
	Version    int64
	StatusCode int
	Duration   time.Duration
}

type Runner struct {
	store Store
	sem   chan struct{}
	// hostFactory 为每次调用构造数据绑定；nil 表示不注入（脚本调用
	// simplebase/sdk 会得到 ErrHostUnavailable）。
	hostFactory func(Request) host.Host
}

// NewRunner 创建执行器。hostFactory 可为 nil。
func NewRunner(store Store, maxConcurrent int) *Runner {
	return NewRunnerWithHost(store, maxConcurrent, nil)
}

// NewRunnerWithHost 创建带数据绑定工厂的执行器。
func NewRunnerWithHost(store Store, maxConcurrent int, hostFactory func(Request) host.Host) *Runner {
	r := &Runner{store: store, hostFactory: hostFactory}
	if maxConcurrent > 0 {
		r.sem = make(chan struct{}, maxConcurrent)
	}
	return r
}

func (r *Runner) Acquire() bool {
	if r == nil || r.sem == nil {
		return true
	}
	select {
	case r.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (r *Runner) Release() {
	if r != nil && r.sem != nil {
		<-r.sem
	}
}

func (r *Runner) Run(ctx context.Context, request Request) (Result, error) {
	result := Result{StatusCode: http.StatusOK}
	if r == nil || r.store == nil {
		return result, systemdb.ErrUnavailable
	}
	start := time.Now()
	version, err := r.store.ResolveActiveSource(ctx, request.ProjectID, request.FuncFile)
	if err != nil {
		result.StatusCode = http.StatusInternalServerError
		if errors.Is(err, sql.ErrNoRows) {
			result.StatusCode = http.StatusNotFound
		}
		if errors.Is(err, systemdb.ErrNoActiveVersion) {
			result.StatusCode = http.StatusConflict
		}
		return result, err
	}
	result.Version = version.Version
	if r.sem != nil {
		select {
		case r.sem <- struct{}{}:
			defer func() { <-r.sem }()
		default:
			result.StatusCode = http.StatusServiceUnavailable
			return result, ErrTooManyRuns
		}
	}
	input := request.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	opts := gofunction.Options{Host: r.HostFor(request)}
	output, runErr := gofunction.RunJSONWithOptions(ctx, request.RequestID, request.FuncFile, version.Source, request.FuncExport, input, opts)
	result.Output = output
	result.Duration = time.Since(start)
	if runErr != nil {
		result.StatusCode = statusCode(runErr)
	}
	channel := request.Channel
	if channel == "" {
		channel = "go"
	}
	r.store.RecordGoFuncInvoke(ctx, request.ProjectID, request.FuncFile, request.FuncExport, version.Version, channel, result.StatusCode, result.Duration.Milliseconds(), request.RequestID, request.Actor)
	return result, runErr
}

// HostFor 为单次执行构造宿主数据绑定；未配置工厂时返回 nil。
func (r *Runner) HostFor(request Request) host.Host {
	if r == nil || r.hostFactory == nil {
		return nil
	}
	return r.hostFactory(request)
}

func statusCode(err error) int {
	switch {
	case errors.Is(err, gofunction.ErrFunctionNotFound):
		return http.StatusNotFound
	case errors.Is(err, gofunction.ErrTimeout):
		return http.StatusGatewayTimeout
	case errors.Is(err, gofunction.ErrBind):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
