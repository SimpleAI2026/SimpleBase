// 文件说明：compare_test.go — 验证 perfbench 汇总报告与基线回归门禁
//
// 用法：go test ./bench/perfbench -run TestPerfbenchCompare
//
// 调用架构：本文件 → compare.go 的 writeRunReport / compareBaseline。
//
// 主要符号：TestPerfbenchCompare(t *testing.T)
package perfbench

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestPerfbenchCompare(t *testing.T) {
	baseline := runReport{
		SchemaVersion: runReportSchemaVersion,
		SetupFailures: []setupFailure{},
		Cases: []benchResult{{
			CaseID: "HTTP-SELECT1", Concurrency: 8, RPS: 1000,
			ErrorCodes: map[string]int{}, StageShare: map[string]float64{"db_exec": 25},
			LatencyMS: latencySummary{P50: 10, P95: 20, P99: 30},
		}},
	}
	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := writeRunReport(path, baseline); err != nil {
		t.Fatalf("write baseline: %v", err)
	}

	within := baseline
	within.Cases = append([]benchResult(nil), baseline.Cases...)
	within.Cases[0].RPS = 900
	within.Cases[0].LatencyMS = latencySummary{P50: 11, P95: 22, P99: 33}
	if err := compareBaseline(path, within, 10); err != nil {
		t.Fatalf("容差边界内应通过: %v", err)
	}

	regressed := within
	regressed.Cases = append([]benchResult(nil), within.Cases...)
	regressed.Cases[0].RPS = 800
	regressed.Cases[0].LatencyMS.P95 = 25
	err := compareBaseline(path, regressed, 10)
	if err == nil {
		t.Fatal("超容差退化必须返回错误，使 CLI 非零退出")
	}
	var regressErr *regressionError
	if !errors.As(err, &regressErr) {
		t.Fatalf("错误类型 = %T，want *regressionError", err)
	}
	if len(regressErr.Items) != 2 {
		t.Fatalf("退化项 = %d，want 2: %v", len(regressErr.Items), err)
	}
	if !strings.Contains(err.Error(), "rps") || !strings.Contains(err.Error(), "latency_ms.p95") {
		t.Fatalf("错误未列出退化用例与分位: %v", err)
	}

	missing := within
	missing.Cases[0].Concurrency = 32
	if err := compareBaseline(path, missing, 10); err == nil {
		t.Fatal("缺少同并发基线用例时必须失败")
	}
}
