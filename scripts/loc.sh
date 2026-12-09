#!/usr/bin/env bash
# loc.sh：简化计划的唯一行数口径（openspec/changes/simplify-backend-modules）。
#
# 口径：各区域生产 .go（排除 _test.go）总行数，含注释与空行。
# 注释与空行不作为削减手段（见 design.md「注释保留规则」），所以同时打印：
#   固定部分 = 注释行 + 空行；目标下允许的代码行 = 目标 - 固定部分；还需削减的代码行及其占比。
# 用法：
#   ./scripts/loc.sh          # 打印现状、目标与差额
#   ./scripts/loc.sh --check  # 未达标时退出码 1（供批次检查点使用）
set -euo pipefail
cd "$(dirname "$0")/.."

target_of() {
  case "$1" in
    internal) echo 50000 ;;
    gosandbox) echo 15000 ;;
    gocloudagent) echo 10000 ;;
    godatabase) echo 10000 ;;
    *) echo 0 ;;
  esac
}

check=0
if [[ "${1:-}" == "--check" ]]; then
  check=1
fi

fail=0
printf '%-13s %6s %7s %6s %5s %7s | %6s %8s %8s %6s\n' 区域 文件 总行 注释 空行 代码 目标 允许代码 需减代码 占比
for dir in internal gosandbox gocloudagent godatabase; do
  if [[ ! -d "$dir" ]]; then
    continue
  fi
  stats=$(find "$dir" -name '*.go' -not -name '*_test.go' -print0 |
    xargs -0 cat |
    awk '{ total++; line=$0; sub(/^[ \t]+/, "", line)
           if (line == "") blank++
           else if (line ~ /^\/\//) comment++ } END { printf "%d %d %d", total, comment+0, blank+0 }')
  files=$(find "$dir" -name '*.go' -not -name '*_test.go' | wc -l | tr -d ' ')
  read -r total comment blank <<<"$stats"
  code=$((total - comment - blank))
  target=$(target_of "$dir")
  allowed=$((target - comment - blank))
  need=$((code - allowed))
  pct=0
  if (( need > 0 && code > 0 )); then
    pct=$((need * 100 / code))
  else
    need=0
  fi
  printf '%-13s %6s %7s %6s %5s %7s | %6s %8s %8s %5s%%\n' "$dir" "$files" "$total" "$comment" "$blank" "$code" "$target" "$allowed" "$need" "$pct"
  if (( total > target )); then
    fail=1
  fi
done

if (( check == 1 && fail == 1 )); then
  exit 1
fi
