// 文件说明：metrics.go — internal/observability 中 Metrics、ObserveCacheBytes 等符号的实现
//
// 用法
//
//	NewMetrics(reg prometheus.Registerer) *Metrics
//	(m *Metrics) ObserveCacheBytes(bytes int64)  // ObserveCacheBytes 更新当前缓存字节用量
//	(m *Metrics) IncCacheEvictions()  // IncCacheEvictions 增加缓存淘汰计数
//	同包调用：Metrics → stage_timing_metrics.go
//
// 调用架构
//
//	[上游] internal/api, internal/app, internal/audit 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/observability/metrics.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] logger.go, stage_timing_metrics.go, zaplog.go
//	[关键引用] Metrics ← stage_timing_metrics.go
//
// 主要符号
//
//	type Metrics struct {…}
//	(m *Metrics) ObserveCacheBytes(bytes int64)
//	(m *Metrics) IncCacheEvictions()
//	NewMetrics(reg prometheus.Registerer) *Metrics

package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics 汇总 SimpleBase 各模块的低基数 Prometheus 指标。
// 禁止把 databaseID/tenantID/projectID/requestID/SQL 文本作为 label。
type Metrics struct {
	HTTPRequests         *prometheus.CounterVec
	HTTPRequestDuration  *prometheus.HistogramVec
	DBOpenHandles        prometheus.Gauge
	DBOpenSeconds        *prometheus.HistogramVec
	DBQuerySeconds       *prometheus.HistogramVec
	S3Operations         *prometheus.CounterVec
	S3OperationSeconds   *prometheus.HistogramVec
	CacheBytes           prometheus.Gauge
	CacheEvictions       prometheus.Counter
	LLMRequests          *prometheus.CounterVec
	LLMFirstTokenSeconds *prometheus.HistogramVec
	LLMTokens            *prometheus.CounterVec
	CatalogSyncTotal     *prometheus.CounterVec
	CatalogSyncFailures  prometheus.Counter
	CatalogSyncDuration  prometheus.Histogram
	CatalogSyncLag       *prometheus.GaugeVec

	// 多实例一致性（multi-instance-consistency-plan §4.9）。
	LeaseState            *prometheus.GaugeVec   // 1=持租 / 0=未持租
	LeaseRenewFailures    *prometheus.CounterVec // 续约失败
	LeaseLost             *prometheus.CounterVec // 失租（释放句柄）
	LeaseEpoch            *prometheus.GaugeVec   // 当前租约 epoch
	LeaseHeldRejected     *prometheus.CounterVec // 他人持租时被拒的 Acquire
	CatalogSyncConflicts  *prometheus.CounterVec // PutIfAbsent 冲突（split-brain 确证）
	CatalogLocalAhead     prometheus.Counter     // 本地领先远端（§3.8 路径被拦截）
	CatalogInlinedRows    *prometheus.GaugeVec   // catalog 内联行数（P0-0 后应恒为 0）
	CatalogSizeBytes      *prometheus.GaugeVec   // catalog 文件体积（P4 决策前置信号）
	CASSupported          prometheus.Gauge       // 启动探针结果：1=条件写可用
	CatalogEngineMismatch prometheus.Gauge       // catalog 引擎与已有数据不一致：1=拒绝启动
	MaintenanceSkipped    *prometheus.CounterVec // 维护任务跳过（no_lease / sync_lag）

	// 分段计时（api-db-perf-validation-plan §2.1）。route/stage 均为低基数。
	APIStageSeconds *prometheus.HistogramVec
	APIRateLimited  *prometheus.CounterVec

	// production-readiness-plan §8.3.4/§8.3.5 运维观测。
	DiskFreeRatio     prometheus.Gauge       // data_dir 所在卷可用比例
	AlertsTotal       *prometheus.CounterVec // 告警信号计数 {kind,severity}
	QuotaExceeded     *prometheus.CounterVec // 配额拒绝计数 {kind}
	RateLimitOverflow prometheus.Counter     // max_buckets 触顶 fail-open 计数
}

// ObserveCacheBytes 更新当前缓存字节用量。
// 满足 godatabase/cache.CacheMetrics 接口。
func (m *Metrics) ObserveCacheBytes(bytes int64) {
	m.CacheBytes.Set(float64(bytes))
}

// IncCacheEvictions 增加缓存淘汰计数。
// 满足 godatabase/cache.CacheMetrics 接口。
func (m *Metrics) IncCacheEvictions() {
	m.CacheEvictions.Inc()
}

func metricCounter(f promauto.Factory, name, help string) prometheus.Counter {
	return f.NewCounter(prometheus.CounterOpts{Name: name, Help: help})
}

func metricGauge(f promauto.Factory, name, help string) prometheus.Gauge {
	return f.NewGauge(prometheus.GaugeOpts{Name: name, Help: help})
}

func metricHistogram(f promauto.Factory, name, help string) prometheus.Histogram {
	return f.NewHistogram(prometheus.HistogramOpts{Name: name, Help: help, Buckets: prometheus.DefBuckets})
}

func metricCounterVec(f promauto.Factory, name, help string, labels ...string) *prometheus.CounterVec {
	return f.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
}

func metricGaugeVec(f promauto.Factory, name, help string, labels ...string) *prometheus.GaugeVec {
	return f.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, labels)
}

func metricHistogramVec(f promauto.Factory, name, help string, buckets []float64, labels ...string) *prometheus.HistogramVec {
	return f.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: buckets}, labels)
}

// NewMetrics 在给定 Registerer 上注册指标。若 registerer 为 nil，使用默认 registry。
func NewMetrics(reg prometheus.Registerer) *Metrics {
	if reg == nil {
		reg = prometheus.DefaultRegisterer
	}
	f := promauto.With(reg)
	m := &Metrics{}
	m.initAccessMetrics(f)
	m.initLLMMetrics(f)
	m.initCatalogMetrics(f)
	m.initLeaseMetrics(f)
	m.initAPIMetrics(f)
	m.initOpsMetrics(f)
	return m
}

func (m *Metrics) initAccessMetrics(f promauto.Factory) {
	m.HTTPRequests = metricCounterVec(f,
		"simplebase_http_requests_total", "Number of HTTP requests by route, method and status.", "route", "method", "status")
	m.HTTPRequestDuration = metricHistogramVec(f,
		"simplebase_http_request_seconds", "HTTP request latency.", prometheus.DefBuckets, "route", "method")
	m.DBOpenHandles = metricGauge(f, "simplebase_database_open_handles", "Current number of open database handles.")
	m.DBOpenSeconds = metricHistogramVec(f,
		"simplebase_database_open_seconds", "Time to open a database handle.", prometheus.DefBuckets, "outcome")
	m.DBQuerySeconds = metricHistogramVec(f,
		"simplebase_database_query_seconds", "Database query/execute latency.", prometheus.DefBuckets, "kind", "outcome")
	m.S3Operations = metricCounterVec(f,
		"simplebase_s3_operations_total", "S3 operations by type and outcome.", "operation", "outcome")
	m.S3OperationSeconds = metricHistogramVec(f,
		"simplebase_s3_operation_seconds", "S3 operation latency.", prometheus.DefBuckets, "operation")
	m.CacheBytes = metricGauge(f, "simplebase_cache_bytes", "Current local cache usage in bytes.")
	m.CacheEvictions = metricCounter(f, "simplebase_cache_evictions_total", "Number of cache directory evictions.")
}

func (m *Metrics) initLLMMetrics(f promauto.Factory) {
	m.LLMRequests = metricCounterVec(f,
		"simplebase_llm_requests_total", "LLM requests by provider, model and outcome.", "provider", "model", "outcome")
	m.LLMFirstTokenSeconds = metricHistogramVec(f,
		"simplebase_llm_first_token_seconds", "Time to first LLM stream token.", prometheus.DefBuckets, "provider", "model")
	m.LLMTokens = metricCounterVec(f,
		"simplebase_llm_tokens_total", "LLM token usage.", "provider", "model", "direction")
}

func (m *Metrics) initCatalogMetrics(f promauto.Factory) {
	m.CatalogSyncTotal = metricCounterVec(f,
		"simplebase_catalog_sync_total", "DuckLake catalog sync attempts by outcome", "outcome")
	m.CatalogSyncFailures = metricCounter(f,
		"simplebase_catalog_sync_failures_total", "DuckLake catalog sync failures")
	m.CatalogSyncDuration = metricHistogram(f,
		"simplebase_catalog_sync_duration_seconds", "DuckLake catalog sync duration")
	m.CatalogSyncLag = metricGaugeVec(f,
		"simplebase_catalog_sync_lag_snapshots", "DuckLake catalog sync lag in snapshot ids", "database_id")
	m.CatalogSyncConflicts = metricCounterVec(f,
		"simplebase_catalog_sync_conflicts_total", "PutIfAbsent conflicts on manifest/snapshot writes (split-brain confirmation).", "database_id")
	m.CatalogLocalAhead = metricCounter(f,
		"simplebase_catalog_local_ahead_total", "Local catalog snapshot ahead of remote at cold start (rollback-overwrite blocked).")
	m.CatalogInlinedRows = metricGaugeVec(f,
		"simplebase_catalog_inlined_rows", "Rows inlined into catalog SQLite (must be 0 after P0-0 disables remote inlining).", "database_id")
	m.CatalogSizeBytes = metricGaugeVec(f,
		"simplebase_catalog_size_bytes", "DuckLake catalog file size in bytes (early signal for shared-catalog decision).", "database_id")
	m.CASSupported = metricGauge(f,
		"simplebase_objectstore_cas_supported", "Startup probe result for create-if-absent conditional writes: 1=supported, 0=unsupported.")
	m.CatalogEngineMismatch = metricGauge(f,
		"simplebase_catalog_engine_mismatch", "1 when configured catalog engine does not match existing data (startup refused; reset required).")
	m.MaintenanceSkipped = metricCounterVec(f,
		"simplebase_maintenance_skipped_total", "Maintenance runs skipped by reason (no_lease, sync_lag).", "reason")
}

func (m *Metrics) initLeaseMetrics(f promauto.Factory) {
	m.LeaseState = metricGaugeVec(f,
		"simplebase_instance_lease_state", "Per-database write lease state: 1=held, 0=not held.", "database_id")
	m.LeaseRenewFailures = metricCounterVec(f,
		"simplebase_instance_lease_renew_failures_total", "Write lease renewal failures by database.", "database_id")
	m.LeaseLost = metricCounterVec(f,
		"simplebase_instance_lease_lost_total", "Write leases lost (handle released) by database.", "database_id")
	m.LeaseEpoch = metricGaugeVec(f,
		"simplebase_instance_lease_epoch", "Current write lease epoch by database.", "database_id")
	m.LeaseHeldRejected = metricCounterVec(f,
		"simplebase_instance_lease_held_rejected_total", "Acquire attempts rejected because another instance holds the lease.", "database_id")
}

func (m *Metrics) initAPIMetrics(f promauto.Factory) {
	m.APIStageSeconds = metricHistogramVec(f,
		"simplebase_api_stage_seconds", "Per-stage request timing (perf validation); buckets span 1ms to 40s.", PerfStageBuckets, "route", "stage")
	m.APIRateLimited = metricCounterVec(f,
		"simplebase_api_rate_limited_total", "Number of requests rejected by API rate limits.", "rule")
}

func (m *Metrics) initOpsMetrics(f promauto.Factory) {
	m.DiskFreeRatio = metricGauge(f,
		"simplebase_disk_free_ratio", "Free space ratio of the data_dir volume (§8.3.4).")
	m.AlertsTotal = metricCounterVec(f,
		"simplebase_alerts_total", "Alert signals emitted via the in-process bus (§8.3.5).", "kind", "severity")
	m.QuotaExceeded = metricCounterVec(f,
		"simplebase_quota_exceeded_total", "Quota rejections from usage.CheckQuota (§8.3.4).", "kind")
	m.RateLimitOverflow = metricCounter(f,
		"simplebase_rate_limit_overflow_total", "Rate limit buckets fail-opened after max_buckets cap (§8.1.6).")
}
