// 文件说明：compare.go — perfbench 稳定汇总报告与基线回归比较
//
// 用法
//
//	Run 写入 report_<suite>_c<n>_n<n>.json；compareBaseline 在超容差时返回错误。
//
// 调用架构
//
//	cmd/perfbench → runner.go → 本文件；仅使用标准库。
//
// 主要符号
//
//	type runReport struct {…}
//	compareBaseline(path string, current runReport, maxRegress float64) error
//	writeRunReport(path string, report runReport) error
package perfbench

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
)

const runReportSchemaVersion = 1

type runReport struct {
	SchemaVersion int            `json:"schema_version"`
	Suite         string         `json:"suite"`
	Concurrency   int            `json:"concurrency"`
	Samples       int            `json:"samples"`
	MinDuration   string         `json:"min_duration"`
	Warmup        int            `json:"warmup"`
	Environment   runEnvironment `json:"environment"`
	Cases         []benchResult  `json:"cases"`
	SetupFailures []setupFailure `json:"setup_failures"`
}

type runEnvironment struct {
	Go         string `json:"go"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	NumCPU     int    `json:"num_cpu"`
	GOMAXPROCS int    `json:"gomaxprocs"`
}

type setupFailure struct {
	CaseID string `json:"case"`
	Error  string `json:"error"`
}

type regression struct {
	CaseID        string
	Metric        string
	Baseline      float64
	Current       float64
	RegressionPct float64
}

type regressionError struct {
	MaxRegress float64
	Items      []regression
}

func (e *regressionError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "performance regression exceeds %.2f%%", e.MaxRegress)
	for _, item := range e.Items {
		fmt.Fprintf(&b, "; %s %s regression=%.2f%% baseline=%.6f current=%.6f",
			item.CaseID, item.Metric, item.RegressionPct, item.Baseline, item.Current)
	}
	return b.String()
}

func currentRunEnvironment() runEnvironment {
	return runEnvironment{
		Go:         runtime.Version(),
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		NumCPU:     runtime.NumCPU(),
		GOMAXPROCS: runtime.GOMAXPROCS(0),
	}
}

func writeRunReport(path string, report runReport) error {
	bs, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(bs, '\n'), 0o644)
}

func compareBaseline(path string, current runReport, maxRegress float64) error {
	if math.IsNaN(maxRegress) || math.IsInf(maxRegress, 0) || maxRegress < 0 {
		return fmt.Errorf("perfbench: max-regress must be a finite non-negative percentage")
	}
	bs, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("perfbench: read baseline: %w", err)
	}
	var baseline runReport
	if err := json.Unmarshal(bs, &baseline); err != nil {
		return fmt.Errorf("perfbench: decode baseline: %w", err)
	}
	if baseline.SchemaVersion != runReportSchemaVersion {
		return fmt.Errorf("perfbench: baseline schema_version=%d, want %d", baseline.SchemaVersion, runReportSchemaVersion)
	}
	type caseKey struct {
		id          string
		concurrency int
	}
	baselineCases := make(map[caseKey]benchResult, len(baseline.Cases))
	for _, bc := range baseline.Cases {
		key := caseKey{id: bc.CaseID, concurrency: bc.Concurrency}
		if _, exists := baselineCases[key]; exists {
			return fmt.Errorf("perfbench: baseline has duplicate case %s c=%d", bc.CaseID, bc.Concurrency)
		}
		baselineCases[key] = bc
	}

	var regressions []regression
	for _, cc := range current.Cases {
		bc, ok := baselineCases[caseKey{id: cc.CaseID, concurrency: cc.Concurrency}]
		if !ok {
			return fmt.Errorf("perfbench: baseline missing case %s c=%d", cc.CaseID, cc.Concurrency)
		}
		metrics := []struct {
			name         string
			baseline     float64
			current      float64
			higherBetter bool
		}{
			{name: "rps", baseline: bc.RPS, current: cc.RPS, higherBetter: true},
			{name: "latency_ms.p50", baseline: bc.LatencyMS.P50, current: cc.LatencyMS.P50},
			{name: "latency_ms.p95", baseline: bc.LatencyMS.P95, current: cc.LatencyMS.P95},
			{name: "latency_ms.p99", baseline: bc.LatencyMS.P99, current: cc.LatencyMS.P99},
		}
		for _, metric := range metrics {
			pct, ok := regressionPercent(metric.baseline, metric.current, metric.higherBetter)
			if ok && pct > maxRegress {
				regressions = append(regressions, regression{
					CaseID: cc.CaseID, Metric: metric.name, Baseline: metric.baseline,
					Current: metric.current, RegressionPct: pct,
				})
			}
		}
	}
	if len(regressions) > 0 {
		return &regressionError{MaxRegress: maxRegress, Items: regressions}
	}
	return nil
}

func regressionPercent(baseline, current float64, higherBetter bool) (float64, bool) {
	if higherBetter {
		if current >= baseline {
			return 0, false
		}
		if baseline <= 0 {
			return math.Inf(1), true
		}
		return (baseline - current) / baseline * 100, true
	}
	if current <= baseline {
		return 0, false
	}
	if baseline <= 0 {
		return math.Inf(1), true
	}
	return (current - baseline) / baseline * 100, true
}
