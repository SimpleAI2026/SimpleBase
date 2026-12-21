#!/usr/bin/env bash
# loc.sh：optimize-perf-halve-codebase-and-verify-invariants 的代码规模门禁。
#
# 口径：生产 Go 排除 _test.go；前端统计 ui/src 下 .ts/.vue。
# 只按代码行验收，注释与空行只随所属实现变化，不计入削减成果。
#
# 用法：
#   ./scripts/loc.sh          # 打印现状、T1 目标与差额
#   ./scripts/loc.sh --check  # 任一区域或合计未达 T1 目标时退出 1
#   LOC_TARGETS='internal=53006,gosandbox=11738,gocloudagent=10330,godatabase=7693,gofunction=7113,ui/src=32843' \
#     ./scripts/loc.sh --check
set -euo pipefail
cd "$(dirname "$0")/.."

DEFAULT_TARGETS='internal=53006 gosandbox=11738 gocloudagent=10330 godatabase=7693 gofunction=7113 ui/src=32843'
TARGETS=${LOC_TARGETS:-$DEFAULT_TARGETS}
TARGETS=${TARGETS//,/ }

target_of() {
  local wanted=$1 entry
  for entry in $TARGETS; do
    if [[ ${entry%%=*} == "$wanted" ]]; then
      printf '%s\n' "${entry#*=}"
      return
    fi
  done
  printf '0\n'
}

baseline_of() {
  case "$1" in
    internal) printf '62556\n' ;;
    gosandbox) printf '13488\n' ;;
    gocloudagent) printf '10830\n' ;;
    godatabase) printf '9893\n' ;;
    gofunction) printf '7113\n' ;;
    ui/src) printf '46843\n' ;;
  esac
}

check=0
case "${1:-}" in
  "") ;;
  --check) check=1 ;;
  *)
    printf '用法：%s [--check]\n' "$0" >&2
    exit 2
    ;;
esac

fail=0
backend_code=0
backend_baseline=0
backend_target=0
frontend_code=0
frontend_baseline=0
frontend_target=0

printf '%-13s %6s %7s %6s %5s %7s | %9s %8s %8s %6s\n' 区域 文件 总行 注释 空行 代码 基线代码 目标代码 需减代码 占比
for dir in internal gosandbox gocloudagent godatabase gofunction ui/src; do
  if [[ $dir == ui/src ]]; then
    stats=$(find "$dir" -type f \( -name '*.ts' -o -name '*.vue' \) -exec cat {} + |
      awk '{ total++; line=$0; sub(/^[ \t]+/, "", line)
             if (line == "") blank++
             else if (line ~ /^\/\// || line ~ /^\/\*/ || line ~ /^\*/) comment++ } END { printf "%d %d %d", total, comment+0, blank+0 }')
    files=$(find "$dir" -type f \( -name '*.ts' -o -name '*.vue' \) | wc -l | tr -d ' ')
  else
    stats=$(find "$dir" -type f -name '*.go' -not -name '*_test.go' -exec cat {} + |
      awk '{ total++; line=$0; sub(/^[ \t]+/, "", line)
             if (line == "") blank++
             else if (line ~ /^\/\//) comment++ } END { printf "%d %d %d", total, comment+0, blank+0 }')
    files=$(find "$dir" -type f -name '*.go' -not -name '*_test.go' | wc -l | tr -d ' ')
  fi
  read -r total comment blank <<<"$stats"
  code=$((total - comment - blank))
  baseline=$(baseline_of "$dir")
  target=$(target_of "$dir")
  if [[ ! $target =~ ^[0-9]+$ ]]; then
    printf 'LOC_TARGETS 中 %s 的目标不是非负整数：%s\n' "$dir" "$target" >&2
    exit 2
  fi
  need=$((code - target))
  pct=0
  if (( need > 0 && code > 0 )); then
    pct=$((need * 100 / code))
  else
    need=0
  fi
  printf '%-13s %6s %7s %6s %5s %7s | %9s %8s %8s %5s%%\n' \
    "$dir" "$files" "$total" "$comment" "$blank" "$code" "$baseline" "$target" "$need" "$pct"
  if (( code > target )); then
    fail=1
  fi
  if [[ $dir == ui/src ]]; then
    frontend_code=$code
    frontend_baseline=$baseline
    frontend_target=$target
  else
    backend_code=$((backend_code + code))
    backend_baseline=$((backend_baseline + baseline))
    backend_target=$((backend_target + target))
  fi
done

printf '%-13s %6s %7s %6s %5s %7s | %9s %8s %8s\n' 后端合计 - - - - "$backend_code" "$backend_baseline" "$backend_target" "$((backend_code - backend_target))"
printf '%-13s %6s %7s %6s %5s %7s | %9s %8s %8s\n' 前端合计 - - - - "$frontend_code" "$frontend_baseline" "$frontend_target" "$((frontend_code - frontend_target))"
printf 'T1 削减：后端 %d / 目标 %d；前端 %d / 目标 14000；合计 %d / 目标 28000\n' \
  "$((backend_baseline - backend_code))" "$((backend_baseline - backend_target))" \
  "$((frontend_baseline - frontend_code))" "$((backend_baseline + frontend_baseline - backend_code - frontend_code))"

if (( check == 1 && fail == 1 )); then
  exit 1
fi
