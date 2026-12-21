#!/usr/bin/env bash
# apply-patches.sh：对仓库工作树检查 / 应用 / 回退本变更的补丁。
#
# 用法（在仓库根执行）：
#   openspec/changes/simplify-codebase-round5/evidence/scripts/apply-patches.sh --check            # 全部只检查
#   openspec/changes/simplify-codebase-round5/evidence/scripts/apply-patches.sh --apply 04 06      # 只应用 04、06 号
#   openspec/changes/simplify-codebase-round5/evidence/scripts/apply-patches.sh --reverse 02       # 回退 02 号
#
# 补丁文件集互不相交，可任意顺序、任意子集应用。--check 失败说明目标文件已与取证时不同：
# 不要手改补丁，按 tasks.md 的「补丁失败」分支处理。
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
patches="$here/../patches"
mode="${1:---check}"; shift || true
sel=("$@")
rc=0
for p in "$patches"/*.patch; do
  base="$(basename "$p")"; num="${base%%-*}"
  if [ "${#sel[@]}" -gt 0 ]; then
    hit=0; for s in "${sel[@]}"; do [ "$s" = "$num" ] && hit=1; done
    [ "$hit" = 1 ] || continue
  fi
  case "$mode" in
    --check)   if git apply --check "$p"; then echo "ok    $base"; else echo "FAIL  $base"; rc=1; fi ;;
    --apply)   git apply --check "$p" && git apply "$p" && echo "applied $base" || { echo "FAIL  $base"; rc=1; } ;;
    --reverse) git apply -R --check "$p" && git apply -R "$p" && echo "reverted $base" || { echo "FAIL  $base"; rc=1; } ;;
    *) echo "unknown mode $mode" >&2; exit 2 ;;
  esac
done
exit $rc
