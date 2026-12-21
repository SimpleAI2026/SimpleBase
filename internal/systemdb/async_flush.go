// 文件说明：async_flush.go — §7.2 P3：请求路径永不 flush、后台批量写、指标预聚合
//
// 用法
//
//	type asyncFlusher（包内使用）
//	type execer（包内使用）
//	同包调用：start() → agents.go, logs.go 等；notify() → logs.go, store.go；flushQueueCap → logs.go
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/async_flush.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/ducklake
//	[同包] agents.go, bootstrap.go, cron_jobs.go, function_triggers.go 等 22 个
//	[关键引用] start() ← agents.go, logs.go, maintenance.go
//
// 主要符号
//
//	const flushQueueCap
//	type asyncFlusher struct {…}
//	newAsyncFlusher(flushAll func(ctx context.Context) error) *asyncFlusher
//	(f *asyncFlusher) start() (stop func(ctx context.Context))
//	(f *asyncFlusher) notify()
//	(s *Store) drainLogs() []LogEvent
//	... 另有 11 个顶层符号

package systemdb

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/linkxzhou/SimpleBase/godatabase/ducklake"
)

// flushQueueCap 是日志/指标缓冲的硬上限；超出即丢弃并计数（请求路径 O(1)）。
const flushQueueCap = 10000

// asyncFlusher 是日志/指标共用的后台刷写器。
// 信号通道容量 1：入队方非阻塞通知；flusher 空闲时立即处理，忙碌时合并。
type asyncFlusher struct {
	signal   chan struct{}
	flushAll func(ctx context.Context) error
}

func newAsyncFlusher(flushAll func(ctx context.Context) error) *asyncFlusher {
	return &asyncFlusher{
		signal:   make(chan struct{}, 1),
		flushAll: flushAll,
	}
}

// start 启动后台循环；返回 stop 函数（排空后退出）。
func (f *asyncFlusher) start() (stop func(ctx context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				// 收尾：停止接收后再排空一次，尽量不丢尾部数据。
				_ = f.flushAll(context.Background())
				return
			case <-f.signal:
				_ = f.flushAll(context.Background())
			}
		}
	}()
	return func(stopCtx context.Context) {
		cancel()
		select {
		case <-done:
		case <-stopCtx.Done():
		}
	}
}

// notify 非阻塞通知 flusher（忙碌时信号合并，不阻塞调用方）。
func (f *asyncFlusher) notify() {
	select {
	case f.signal <- struct{}{}:
	default:
	}
}

// drainBuffer 批量取空缓冲（由 Store.mu 保护调用约定）。
// 返回 nil 切片表示无待写数据。
func drainBuffer[T any](s *Store, buf *[]T) []T {
	s.mu.Lock()
	batch := *buf
	*buf = nil
	s.mu.Unlock()
	return batch
}

func (s *Store) drainLogs() []LogEvent { return drainBuffer(s, &s.logBuf) }

func (s *Store) drainMetrics() []MetricSample { return drainBuffer(s, &s.metricsBuf) }

// execer 抽象 *sql.DB 与 *sql.Tx 的执行能力（单事务合批用）。
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertLogs 向 ex 批量插入日志行；失败由调用方负责退回缓冲。
func insertLogs(ctx context.Context, ex execer, batch []LogEvent) error {
	return insertBatch(ctx, ex,
		`INSERT INTO sys_log_events(id, project_id, level, logger, message, fields_json, request_id, occurred_at) VALUES `,
		8, batch, func(args []any, e LogEvent) []any {
			var project any
			if e.ProjectID != "" {
				project = e.ProjectID
			}
			return append(args, e.ID, project, e.Level, e.Logger, e.Message, e.FieldsJSON, e.RequestID, e.OccurredAt.UTC())
		})
}

// insertMetrics 向 ex 批量插入指标样本行；失败由调用方负责退回缓冲。
func insertMetrics(ctx context.Context, ex execer, batch []MetricSample) error {
	return insertBatch(ctx, ex,
		`INSERT INTO sys_metric_samples(id, project_id, name, value_double, labels_json, occurred_at) VALUES `,
		6, batch, func(args []any, m MetricSample) []any {
			return append(args, m.ID, m.ProjectID, m.Name, m.Value, m.LabelsJSON, m.OccurredAt.UTC())
		})
}

// flushLogsBatch 单事务批量写日志（P3.2）；空批 no-op。
func (s *Store) flushLogsBatch(ctx context.Context, batch []LogEvent) error {
	return flushBatch(ctx, s, batch, insertLogs, func(b []LogEvent) { s.logBuf = append(b, s.logBuf...) })
}

// flushMetricsBatch 单事务批量写指标样本（P3.2）。
func (s *Store) flushMetricsBatch(ctx context.Context, batch []MetricSample) error {
	return flushBatch(ctx, s, batch, insertMetrics, func(b []MetricSample) { s.metricsBuf = append(b, s.metricsBuf...) })
}

// —— 指标预聚合（P3.3）——
//
// http_requests / http_errors 的 value 恒为 1，http_latency_ms 每请求一条。
// 聚合后每 (project, name) 每周期落一行：requests/errors 落 SUM，
// latency 落 (count, sum) 两行（name 加后缀区分），写入量 ~100×↓。
// Summary/Trend 的 SUM 口径对 count 行不敏感（count 行独立 name，不参与聚合）。

type metricAggregate struct {
	Count      float64
	Sum        float64
	OccurredAt time.Time
}

// recordMetricAggregated 按 (projectID, name) 聚合；超过容量直接透传原始样本。
func (s *Store) recordMetricAggregated(sample MetricSample) {
	switch sample.Name {
	case "http_requests", "http_errors", "http_latency_ms":
	default:
		// 非热指标：维持原逐条缓冲。
		s.mu.Lock()
		s.metricsBuf = append(s.metricsBuf, sample)
		n := len(s.metricsBuf)
		s.mu.Unlock()
		if n >= 64 {
			s.asyncNotifyLocked()
		}
		return
	}
	s.mu.Lock()
	if s.metricAgg == nil {
		s.metricAgg = map[string]metricAggregate{}
	}
	key := sample.ProjectID + "\x00" + sample.Name
	agg := s.metricAgg[key]
	agg.Count++
	agg.Sum += sample.Value
	if agg.OccurredAt.IsZero() {
		agg.OccurredAt = sample.OccurredAt
	}
	s.metricAgg[key] = agg
	if sample.Name == "http_latency_ms" {
		if s.latencyHist == nil {
			s.latencyHist = map[string]latencyHistogram{}
		}
		h, ok := s.latencyHist[sample.ProjectID]
		if !ok {
			h = newLatencyHistogram()
			s.latencyHist[sample.ProjectID] = h
		}
		h.observe(sample.Value)
	}
	s.mu.Unlock()
}

// drainMetricAggregates 把聚合桶折算为落盘样本行：
//   - http_requests/http_errors → 一行 value=Sum（即请求数）
//   - http_latency_ms → 一行 value=Sum（总毫秒）+ 一行 name 加 _count 后缀（请求数）
func (s *Store) drainMetricAggregates() []MetricSample {
	s.mu.Lock()
	aggs := s.metricAgg
	s.metricAgg = nil
	hists := s.latencyHist
	s.latencyHist = nil
	s.mu.Unlock()
	if len(aggs) == 0 && len(hists) == 0 {
		return nil
	}
	out := make([]MetricSample, 0, len(aggs)*2+len(hists))
	now := time.Now().UTC()
	// 直方图：每项目一行；失败时随 metricsBuf 原样重入队，查询侧逐桶相加，不会覆盖。
	for projectID, h := range hists {
		out = append(out, MetricSample{
			ID: uuid.NewString(), ProjectID: projectID, Name: metricLatencyHistogram,
			Value: float64(h.total()), LabelsJSON: h.encode(), OccurredAt: now,
		})
	}
	for key, agg := range aggs {
		idx := strings.IndexByte(key, 0)
		if idx < 0 {
			continue
		}
		projectID, name := key[:idx], key[idx+1:]
		out = append(out, MetricSample{
			ProjectID: projectID, Name: name, Value: agg.Sum, OccurredAt: now,
		})
		if name == "http_latency_ms" {
			out = append(out, MetricSample{
				ProjectID: projectID, Name: name + "_count", Value: agg.Count, OccurredAt: now,
			})
		}
	}
	return out
}

// flushAllAsync 后台 flusher 的统一入口：日志批 + 指标批 + 聚合批 + 审计批（§8.3.3）。
// perf §1 P1-B：多类数据合入同一事务提交，末尾仅 notifyWrite 一次，
// 避免一轮刷写产生多个 DuckLake snapshot / 多次 catalog 同步触发。
func (s *Store) flushAllAsync(ctx context.Context) error {
	logs := s.drainLogs()
	metrics := append(s.drainMetrics(), s.drainMetricAggregates()...)
	audits := s.drainAudits()
	traces := s.drainTraces()
	if len(logs) == 0 && len(metrics) == 0 && len(audits) == 0 && len(traces) == 0 {
		return nil
	}
	committed := false
	defer func() {
		if p := recover(); p != nil {
			if !committed {
				s.requeue(logs, metrics)
				s.requeueAudits(audits)
				s.requeueTraces(traces)
			}
			panic(p)
		}
	}()
	sqlDB, connErr := s.conn()
	if connErr != nil {
		// 连接不可用：退回缓冲等待下轮。
		s.requeue(logs, metrics)
		s.requeueAudits(audits)
		s.requeueTraces(traces)
		return nil
	}

	// 整批未提交即可重放。冲突时不要先退回缓冲，否则重试会再插一遍已入队的行。
	err := ducklake.RetryOnConflict(ctx, func() error {
		tx, err := sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if len(logs) > 0 {
			if err := insertLogs(ctx, tx, logs); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		if len(metrics) > 0 {
			if err := insertMetrics(ctx, tx, metrics); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		if len(audits) > 0 {
			if err := insertAudits(ctx, tx, audits); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		if len(traces) > 0 {
			if err := insertLLMTraces(ctx, tx, traces); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		if s.flushCommitHook != nil {
			if err := s.flushCommitHook(ctx); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		return tx.Commit()
	})
	if err != nil {
		s.requeue(logs, metrics)
		s.requeueAudits(audits)
		s.requeueTraces(traces)
		return err
	}
	committed = true
	s.notifyWrite(ctx)
	return nil
}

// requeue 把未落盘的批次退回缓冲头部（下轮重试，避免整批丢失）。
func (s *Store) requeue(logs []LogEvent, metrics []MetricSample) {
	s.mu.Lock()
	if len(logs) > 0 {
		s.logBuf = append(logs, s.logBuf...)
	}
	if len(metrics) > 0 {
		s.metricsBuf = append(metrics, s.metricsBuf...)
	}
	s.mu.Unlock()
}

// requeueTraces 把未落盘的 trace 批次退回缓冲头部（下轮重试）。
func (s *Store) requeueTraces(traces []LLMTrace) {
	if len(traces) == 0 {
		return
	}
	s.mu.Lock()
	s.traceBuf = append(traces, s.traceBuf...)
	s.mu.Unlock()
}
