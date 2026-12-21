// 文件说明：runner.go — 串起环境装配 → 用例执行 → 报告落盘（cmd/perfbench 的内核）
//
// 用法
//
//	Run(ctx context.Context, opt RunOptions) error  // Run 执行选定套件并输出报告
//	type RunOptions（导出类型，同包与上层均可使用）
//
// 调用架构
//
//	[上游] cmd/perfbench
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] bench/perfbench/runner.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] cases.go, harness.go, helpers.go, loadgen.go, stage_report.go
//
// 主要符号
//
//	type RunOptions struct {…}
//	Run(ctx context.Context, opt RunOptions) error
//	... 另有 1 个顶层符号
//	runner.go 串起环境装配 → 用例执行 → 报告落盘（cmd/perfbench 的内核）。

package perfbench

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// RunOptions 是一次 perfbench 运行的全部参数（对应 build.sh perf 参数）。
type RunOptions struct {
	Suite       string        // http | db | kv | all
	Concurrency int           // 并发 worker 数
	Samples     int           // 每用例总请求数
	Duration    time.Duration // 最短持续时间（0 = 只看样本数）
	Warmup      int           // 预热请求数
	OutputRoot  string        // 原始数据目录（默认 output/perf）
	Stdout      io.Writer
	// CacheRoot 覆盖缓存目录（默认临时目录；传入时压测后不清理，便于排查）。
	CacheRoot  string
	Baseline   string  // 基线汇总 JSON；空则只生成报告
	MaxRegress float64 // RPS 下降或延迟上升的最大允许百分比
}

// Run 执行选定套件并输出报告。返回非零 exit code 语义的错误。
func Run(ctx context.Context, opt RunOptions) error {
	if opt.Stdout == nil {
		opt.Stdout = os.Stdout
	}
	suite := opt.Suite
	if suite == "" {
		suite = "all"
	}
	if opt.Concurrency < 1 {
		return fmt.Errorf("perfbench: concurrency must be positive")
	}
	if opt.Samples < 1 {
		return fmt.Errorf("perfbench: samples must be positive")
	}
	if opt.Warmup < 0 {
		return fmt.Errorf("perfbench: warmup must be non-negative")
	}

	cacheRoot := opt.CacheRoot
	cleanup := true
	if cacheRoot == "" {
		dir, err := os.MkdirTemp("", "simplebase-perfbench-")
		if err != nil {
			return fmt.Errorf("perfbench: temp dir: %w", err)
		}
		cacheRoot = dir
	} else {
		cleanup = false
	}
	if cleanup {
		defer os.RemoveAll(cacheRoot)
	}

	env, err := newEnv(ctx, cacheRoot)
	if err != nil {
		return err
	}
	defer env.Close()

	outDir, err := ensureOutputDir(opt.OutputRoot)
	if err != nil {
		return fmt.Errorf("perfbench: output dir: %w", err)
	}
	rc := &reportCtx{OutDir: outDir, Stdout: opt.Stdout}

	// 报告头部：环境信息（plan §2.4.3）。
	fmt.Fprintf(opt.Stdout, "perfbench suite=%s concurrency=%d samples=%d duration=%s warmup=%d\n",
		suite, opt.Concurrency, opt.Samples, opt.Duration, opt.Warmup)
	fmt.Fprintf(opt.Stdout, "env: go=%s os=%s arch=%s cpu=%d cache=%s\n",
		runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), cacheRoot)
	fmt.Fprintf(opt.Stdout, "output: %s\n", outDir)
	fmt.Fprintln(opt.Stdout, "")

	cases, err := selectCases(suite)
	if err != nil {
		return err
	}
	label := fmt.Sprintf("c%d_n%d", opt.Concurrency, opt.Samples)

	results := make([]benchResult, 0, len(cases))
	setupFailures := make([]setupFailure, 0)
	for _, bc := range cases {
		// 每条用例独立计时；失败不中断整体（错误率即结果的一部分）。
		res, err := runCase(env, bc, benchOptions{
			Concurrency: opt.Concurrency,
			Samples:     opt.Samples,
			Warmup:      opt.Warmup,
			MinDur:      opt.Duration,
			Label:       label,
		})
		if err != nil {
			fmt.Fprintf(opt.Stdout, "[%-14s] SETUP-FAIL: %v\n", bc.ID, err)
			setupFailures = append(setupFailures, setupFailure{CaseID: bc.ID, Error: err.Error()})
			continue
		}
		res.RunEnv = map[string]string{
			"go":         runtime.Version(),
			"os":         runtime.GOOS + "/" + runtime.GOARCH,
			"cpus":       fmt.Sprintf("%d", runtime.NumCPU()),
			"gomaxprocs": fmt.Sprintf("%d", runtime.GOMAXPROCS(0)),
		}
		if err := rc.writeResult(res); err != nil {
			return fmt.Errorf("perfbench: write result %s: %w", bc.ID, err)
		}
		results = append(results, *res)
	}

	reportPath := filepath.Join(outDir, fmt.Sprintf("report_%s_%s.json", sanitize(suite), sanitize(label)))
	report := runReport{
		SchemaVersion: runReportSchemaVersion,
		Suite:         suite,
		Concurrency:   opt.Concurrency,
		Samples:       opt.Samples,
		MinDuration:   opt.Duration.String(),
		Warmup:        opt.Warmup,
		Environment:   currentRunEnvironment(),
		Cases:         results,
		SetupFailures: setupFailures,
	}
	if err := writeRunReport(reportPath, report); err != nil {
		return fmt.Errorf("perfbench: write summary: %w", err)
	}

	fmt.Fprintln(opt.Stdout, "")
	fmt.Fprintf(opt.Stdout, "done: %d case(s) run, %d setup-failed; raw data: %s\n",
		len(results), len(setupFailures), outDir)
	fmt.Fprintf(opt.Stdout, "report: %s\n", reportPath)
	if len(setupFailures) > 0 {
		return fmt.Errorf("perfbench: %d case(s) failed during setup or warmup", len(setupFailures))
	}
	if opt.Baseline != "" {
		if err := compareBaseline(opt.Baseline, report, opt.MaxRegress); err != nil {
			return err
		}
		fmt.Fprintf(opt.Stdout, "baseline: %s max-regress=%.2f%% PASS\n", opt.Baseline, opt.MaxRegress)
	}
	return nil
}

// selectCases 按套件名聚合用例。
func selectCases(suite string) ([]benchCase, error) {
	var cases []benchCase
	add := func(cs []benchCase) { cases = append(cases, cs...) }
	switch suite {
	case "http":
		add(httpCases())
	case "db":
		add(dbCases())
	case "kv":
		add(kvCases())
	case "all":
		add(httpCases())
		add(dbCases())
		add(kvCases())
	default:
		return nil, fmt.Errorf("perfbench: unknown suite %q (want http|db|kv|all)", suite)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("perfbench: suite %q has no cases", suite)
	}
	return cases, nil
}
