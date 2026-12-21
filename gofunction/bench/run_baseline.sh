#!/usr/bin/env bash
# 文件说明：run_baseline.sh — 按固定口径跑 gofunction 性能门禁所需的全部基准，并记录环境
#
# 用法（在任意目录执行均可）
#
#   gofunction/bench/run_baseline.sh <输出目录>
#   python3 gofunction/bench/compare.py --base <基线目录>/*.txt --new <新目录>/*.txt --gate stage2
#
# 输出（<输出目录>/）
#   interp-exec.txt    Tier A/B/C 的 12 个 Exec 基准（各编译一次、只测执行），-count=5 -benchtime=2s
#   interp-build.txt   BuildProgram，-count=8 -benchtime=15000x
#   bench-run.txt      bench/ 包的 Script*/RunJSON*/Native*，-count=5 -benchtime=2s
#   bench-miss.txt     RunJSONCacheMiss，-count=8 -benchtime=10000x
#   env.txt            日期、系统、CPU、Go 版本、提交号（含是否有未提交改动）
#
# 为什么拆成独立进程：BuildProgram 与 RunJSONCacheMiss 每次迭代都重新编译，每次编译都会产生大量
# 一次性分配；其中 programRegistry 的永久持有已在 accelerate-gofunction-interpreter 任务 2.1 修复，
# 但 type.go 的 typeCache 仍是以 go/types 类型对象为键、只增不删的进程级表（见该变更的 baseline.md
# §4.1 与 report.md），同进程里先跑它们仍会拖慢并污染后面的基准。它们改用固定迭代次数（Nx）以限制内存。
#
# 兼容 macOS 与 Linux；不依赖 GNU 专有选项。

set -euo pipefail

OUT="${1:-}"
if [ -z "$OUT" ]; then
	echo "用法: $0 <输出目录>" >&2
	exit 2
fi
mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"
cd "$(dirname "$0")/.."

EXEC_SET='ExecArithLoop|ExecCall100|ExecGcdLoop|ExecNestedLoop|ExecFloatLoop|ExecFib18|ExecMethod100|ExecClosure100|ExecSlice100|ExecMap100|ExecString100|ExecExternal100'
BENCH_SET='NativeFib22|ScriptFib22|RunJSONFib22|NativeJSON|ScriptJSON|NativeText|ScriptText|RunJSONCacheHit'

{
	echo "date: $(date '+%Y-%m-%d %H:%M:%S %z')"
	echo "uname: $(uname -srm)"
	if [ "$(uname -s)" = "Darwin" ]; then
		echo "cpu: $(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)"
		echo "ncpu: $(sysctl -n hw.ncpu 2>/dev/null || echo unknown)"
	else
		echo "cpu: $(grep -m1 'model name' /proc/cpuinfo 2>/dev/null | cut -d: -f2- | sed 's/^ *//' || echo unknown)"
		echo "ncpu: $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo unknown)"
	fi
	echo "go: $(go version)"
	echo "commit: $(git rev-parse HEAD 2>/dev/null || echo unknown)"
	if [ -n "$(git status --porcelain -- . 2>/dev/null)" ]; then
		echo "worktree: dirty（gofunction/ 下有未提交改动）"
	else
		echo "worktree: clean"
	fi
	echo "load: $(uptime | sed 's/.*load averages*: *//')"
} >"$OUT/env.txt"

echo "[1/4] interp Exec 组" >&2
go test -run='^$' -bench="^Benchmark($EXEC_SET)\$" -benchmem -count=5 -benchtime=2s ./internal/interp/ >"$OUT/interp-exec.txt"
echo "[2/4] interp BuildProgram" >&2
go test -run='^$' -bench='^BenchmarkBuildProgram$' -benchmem -count=8 -benchtime=15000x ./internal/interp/ >"$OUT/interp-build.txt"
echo "[3/4] bench/ 包" >&2
go test -run='^$' -bench="^Benchmark($BENCH_SET)\$" -benchmem -count=5 -benchtime=2s ./bench/ >"$OUT/bench-run.txt"
echo "[4/4] RunJSONCacheMiss" >&2
go test -run='^$' -bench='^BenchmarkRunJSONCacheMiss$' -benchmem -count=8 -benchtime=10000x ./bench/ >"$OUT/bench-miss.txt"
echo "完成：$OUT" >&2
