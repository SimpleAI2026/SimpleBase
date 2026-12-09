// 文件说明：observability_test.go — internal/observability 的单元测试（TestParseLevel、TestNewLoggerLevelsAndFormats 等）
//
// 用法
//
//	go test ./internal/observability -run 'TestParseLevel|TestNewLoggerLevelsAndFormats|TestConsoleFormatIsNotJSON|TestSyncNil'
//
// 调用架构
//
//	[上游] internal/alerts, internal/api, internal/app, internal/audit 等 10 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/observability/observability_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] logger.go, logger_edge_test.go, metrics.go, stage_timing_metrics.go, zaplog.go 等 6 个
//
// 主要符号
//
//	TestParseLevel(t *testing.T)
//	TestNewLoggerLevelsAndFormats(t *testing.T)
//	TestConsoleFormatIsNotJSON(t *testing.T)
//	TestSyncNil(t *testing.T)
//	TestNewMetricsAndCacheHelpers(t *testing.T)
//	TestNewMetricsRegistersCompleteSet(t *testing.T)

package observability

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.uber.org/zap/zapcore"
)

func TestParseLevel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want zapcore.Level
	}{
		{"debug", zapcore.DebugLevel},
		{"info", zapcore.InfoLevel},
		{"warn", zapcore.WarnLevel},
		{"error", zapcore.ErrorLevel},
		{"", zapcore.InfoLevel},
		{"unknown", zapcore.InfoLevel},
	}
	for _, tc := range cases {
		if got := parseLevel(tc.in); got != tc.want {
			t.Errorf("parseLevel(%q)=%v want %v", tc.in, got, tc.want)
		}
	}
}

func TestNewLoggerLevelsAndFormats(t *testing.T) {
	var buf bytes.Buffer
	for _, level := range []string{"debug", "info", "warn", "error", "other"} {
		for _, format := range []string{"json", "console"} {
			l := NewLogger(level, format, &buf)
			if l == nil {
				t.Fatalf("logger nil for %s/%s", level, format)
			}
			l.Info("hello")
		}
	}
	if Sync(NewLogger("info", "json", io.Discard)) != nil {
		t.Fatal("Sync should ignore writer errors")
	}
	if NewLogger("info", "json", nil) == nil {
		t.Fatal("nil writer should default to stderr")
	}
}

func TestConsoleFormatIsNotJSON(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger("info", "console", &buf)
	l.Info("hello-console")
	out := buf.String()
	if out == "" {
		t.Fatal("empty console log")
	}
	if len(out) > 0 && out[0] == '{' {
		t.Fatalf("console format still JSON: %q", out)
	}
	if !bytes.Contains(buf.Bytes(), []byte("hello-console")) {
		t.Fatalf("missing message: %q", out)
	}
	if WriterFor("stdout") != os.Stdout || WriterFor("STDERR") != os.Stderr {
		t.Fatal("WriterFor")
	}
}

func TestSyncNil(t *testing.T) {
	if err := Sync(nil); err != nil {
		t.Fatalf("Sync(nil)=%v", err)
	}
}

func TestNewMetricsAndCacheHelpers(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	if m == nil || m.CacheBytes == nil {
		t.Fatal("metrics")
	}
	m.ObserveCacheBytes(42)
	m.IncCacheEvictions()
	var g dto.Metric
	if err := m.CacheBytes.Write(&g); err != nil || g.GetGauge().GetValue() != 42 {
		t.Fatalf("cache bytes %v %v", g.GetGauge().GetValue(), err)
	}
	g = dto.Metric{}
	if err := m.CacheEvictions.Write(&g); err != nil || g.GetCounter().GetValue() != 1 {
		t.Fatalf("evictions %v %v", g.GetCounter().GetValue(), err)
	}

	// nil registerer uses DefaultRegisterer. Isolate via recover in case
	// another test already registered the same names there.
	func() {
		defer func() { _ = recover() }()
		if NewMetrics(nil) == nil {
			t.Fatal("default registry")
		}
	}()
}

type metricNameRegisterer struct{ names []string }

func (r *metricNameRegisterer) Register(c prometheus.Collector) error {
	described := make(chan *prometheus.Desc, 1)
	c.Describe(described)
	close(described)
	for desc := range described {
		_, rest, ok := strings.Cut(desc.String(), `fqName: "`)
		if !ok {
			continue
		}
		name, _, ok := strings.Cut(rest, `"`)
		if ok {
			r.names = append(r.names, name)
		}
	}
	return nil
}

func (r *metricNameRegisterer) MustRegister(collectors ...prometheus.Collector) {
	for _, c := range collectors {
		if err := r.Register(c); err != nil {
			panic(err)
		}
	}
}

func (r *metricNameRegisterer) Unregister(prometheus.Collector) bool { return false }

func TestNewMetricsRegistersCompleteSet(t *testing.T) {
	reg := &metricNameRegisterer{}
	NewMetrics(reg)
	want := []string{
		"simplebase_http_requests_total",
		"simplebase_http_request_seconds",
		"simplebase_database_open_handles",
		"simplebase_database_open_seconds",
		"simplebase_database_query_seconds",
		"simplebase_s3_operations_total",
		"simplebase_s3_operation_seconds",
		"simplebase_cache_bytes",
		"simplebase_cache_evictions_total",
		"simplebase_llm_requests_total",
		"simplebase_llm_first_token_seconds",
		"simplebase_llm_tokens_total",
		"simplebase_catalog_sync_total",
		"simplebase_catalog_sync_failures_total",
		"simplebase_catalog_sync_duration_seconds",
		"simplebase_catalog_sync_lag_snapshots",
		"simplebase_instance_lease_state",
		"simplebase_instance_lease_renew_failures_total",
		"simplebase_instance_lease_lost_total",
		"simplebase_instance_lease_epoch",
		"simplebase_instance_lease_held_rejected_total",
		"simplebase_catalog_sync_conflicts_total",
		"simplebase_catalog_local_ahead_total",
		"simplebase_catalog_inlined_rows",
		"simplebase_catalog_size_bytes",
		"simplebase_objectstore_cas_supported",
		"simplebase_catalog_engine_mismatch",
		"simplebase_maintenance_skipped_total",
		"simplebase_api_stage_seconds",
		"simplebase_api_rate_limited_total",
		"simplebase_disk_free_ratio",
		"simplebase_alerts_total",
		"simplebase_quota_exceeded_total",
		"simplebase_rate_limit_overflow_total",
	}
	slices.Sort(reg.names)
	slices.Sort(want)
	if !slices.Equal(reg.names, want) {
		t.Fatalf("registered metrics mismatch:\n got: %v\nwant: %v", reg.names, want)
	}
}
