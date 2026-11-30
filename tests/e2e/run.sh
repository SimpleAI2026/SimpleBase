#!/usr/bin/env bash
# 文件说明：run.sh — 控制台 UI E2E 套件入口（design.md §3）
#
# 用法：
#   tests/e2e/run.sh [--only <module>[,<module2>...|<module>/<case>]] [--fresh]
#                    [--headed] [--cdp <port>] [--report <dir>] [--keep] [--skip-build]
#
#   --only    只跑指定模块（00-global）或模块内单条用例（07-key-value/01-...）
#   --fresh   清空隔离数据目录重建（不碰仓库 data/）
#   --report  归档目录（拷贝 results.jsonl + screenshots + summary.md）
#   --keep    结束后保留 server 与浏览器（调试用）
# 退出码 = 失败用例数。
#
# 隔离：.session_tmps/sbui/（数据）、:18088（server）、:8788（fakellm）、sbui-* 浏览器会话。

set -uo pipefail

E2E_ROOT="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$E2E_ROOT/../.." && pwd)"
SBUI_DIR="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
SBUI_PORT="${SBUI_PORT}"
FAKELLM_PORT="${FAKELLM_PORT:-8788}"
SIMPLEBASE_BIN="${SIMPLEBASE_BIN:-$REPO_ROOT/simplebase}"
export SBUI_DIR SBUI_PORT FAKELLM_PORT SIMPLEBASE_BIN

ONLY=""; FRESH=0; HEADED=0; CDP=""; REPORT=""; KEEP=0; SKIP_BUILD=0
while [ $# -gt 0 ]; do
  case "$1" in
    --only)       ONLY="$2"; shift 2 ;;
    --fresh)      FRESH=1; shift ;;
    --headed)     HEADED=1; shift ;;
    --cdp)        CDP="$2"; shift 2 ;;
    --report)     REPORT="$2"; shift 2 ;;
    --keep)       KEEP=1; shift ;;
    --skip-build) SKIP_BUILD=1; shift ;;
    *) echo "unknown arg: $1" >&2; exit 2 ;;
  esac
done

T_START=$(python3 -c 'import time;print(int(time.time()))')

# ── 前置：构建产物 ────────────────────────────────────────────────────
# 仓库无 build.sh 时（该脚本可能被移除）直接复用现有 ./simplebase；
# 产物过期检测仅在 build.sh 存在时进行。
if [ $SKIP_BUILD = 0 ] && [ "$SIMPLEBASE_BIN" = "$REPO_ROOT/simplebase" ] && [ -f "$REPO_ROOT/build.sh" ] && { [ ! -x "$SIMPLEBASE_BIN" ] || [ "$REPO_ROOT/internal/web/dist" -nt "$SIMPLEBASE_BIN" ]; }; then
  echo "[run] building (skip-ui)..." >&2
  ( cd "$REPO_ROOT" && ./build.sh --skip-ui >/dev/null ) || { echo "[run] build failed" >&2; exit 99; }
fi
if [ ! -x "$SIMPLEBASE_BIN" ]; then
  echo "[run] no executable SIMPLEBASE_BIN=$SIMPLEBASE_BIN; cannot continue" >&2
  exit 99
fi

# ── fixtures up（幂等：已在跑则直接复用）────────────────────────────────
if ! curl -sf "http://127.0.0.1:${SBUI_PORT}/health/ready" >/dev/null 2>&1; then
  FRESH_ARG=""
  [ $FRESH = 1 ] && FRESH_ARG="--fresh"
  bash "$E2E_ROOT/lib/fixtures.sh" up $FRESH_ARG || exit 99
else
  echo "[run] server already up, reuse (use --fresh after stopping)" >&2
fi

# ── 会话与产物目录 ────────────────────────────────────────────────────
export AIBOX_SKILL_DIR="${AIBOX_SKILL_DIR:-$HOME/Library/Application Support/Box/engine/skills/user/aiboxtester-cli}"
E2E_CLI="${AIBOXTESTER_CLI_BIN:-}"
if [ -z "$E2E_CLI" ]; then
  cli_os=$(uname -s | tr '[:upper:]' '[:lower:]')
  case "$(uname -m)" in arm64|aarch64) cli_arch=aarch64 ;; x86_64|amd64) cli_arch=x86_64 ;; *) cli_arch=$(uname -m) ;; esac
  E2E_CLI="$AIBOX_SKILL_DIR/scripts/aiboxtester-cli-$cli_os-$cli_arch"
fi
SESSION="${E2E_SESSION_NAME:-}"
if [ -z "$SESSION" ]; then
  SESSION=$("$E2E_CLI" session id --scope worktree --prefix sbui 2>/dev/null || echo "sbui-$T_START")
fi

RUN_ID="${E2E_RUN_ID:-run-$(date +%Y%m%d-%H%M%S)}"
OUT_BASE="$SBUI_DIR/report/$RUN_ID"
mkdir -p "$OUT_BASE/screenshots"
RESULTS="$OUT_BASE/results.jsonl"; : > "$RESULTS"

export E2E_ROOT E2E_SESSION="$SESSION" E2E_URL="http://127.0.0.1:${SBUI_PORT}"
export E2E_RESULT_FILE="$RESULTS" E2E_SHOT_DIR="$OUT_BASE/screenshots"
export E2E_HEADED="$HEADED" E2E_CDP="$CDP"
export E2E_ADMIN_TOKEN="$(cat "$SBUI_DIR/admin.token" 2>/dev/null || echo "")"
export E2E_PASS_ADMIN="SbuiAdmin!2026" E2E_PASS_USER="SbuiUser!2026"
export E2E_USER_LOGIN="e2euser"

FAILS=0; TOTAL=0; SKIP_COUNT=0

# ── 用例发现与执行 ────────────────────────────────────────────────────
run_case() {
  local script="$1" mod="$2" case_name="$3"
  TOTAL=$((TOTAL+1))
  if bash "$script"; then :; else FAILS=$((FAILS+1)); fi
}

want_module() {
  # want_module <module-dir-name>：--only 过滤
  [ -z "$ONLY" ] && return 0
  local o
  for o in ${ONLY//,/ }; do
    case "$o" in
      "$1") return 0 ;;
      "$1"/*) return 0 ;;
    esac
  done
  return 1
}

want_case() {
  # want_case <module> <case-file>：--only module/case 精确匹配
  [ -z "$ONLY" ] && return 0
  local o
  for o in ${ONLY//,/ }; do
    case "$o" in
      "$1") return 0 ;;
      "$1/$2") return 0 ;;
    esac
  done
  return 1
}

for mod_dir in "$E2E_ROOT"/cases/*/; do
  mod=$(basename "$mod_dir")
  want_module "$mod" || continue
  for script in "$mod_dir"[0-9]*.sh; do
    [ -f "$script" ] || continue
    case_name=$(basename "$script" .sh)
    want_case "$mod" "$case_name" || continue
    run_case "$script" "$mod" "$case_name"
  done
done

# ── 汇总 summary.md ──────────────────────────────────────────────────
python3 - "$OUT_BASE" "$RESULTS" "$T_START" <<'PYEOF'
import json, sys, time, os
out_base, results, t0 = sys.argv[1:4]
lines = [json.loads(l) for l in open(results) if l.strip()]
mods = {}
for r in lines:
    m = mods.setdefault(r["module"], {"total":0,"ok":0,"fail":0,"skip":0,"ms":0,"fails":[]})
    m["total"] += 1; m["ms"] += r.get("ms", 0)
    if r["ok"] is True: m["ok"] += 1
    elif r["ok"] == "skip": m["skip"] += 1
    else:
        m["fail"] += 1
        bad = [s for s in r.get("steps", []) if not s.get("ok")]
        m["fails"].append((r["case"], r["desc"], [f"{s['name']}: {s.get('detail','')}" for s in bad]))

total = len(lines); ok = sum(1 for r in lines if r["ok"] is True)
fail = sum(1 for r in lines if r["ok"] is False)
skip = sum(1 for r in lines if r["ok"] == "skip")
mins = round((time.time() - int(t0)) / 60, 1)
err_steps = [ (r["module"], r["case"], s) for r in lines for s in r.get("steps", []) if s.get("name") == "console-errors" and not s.get("ok") ]

with open(os.path.join(out_base, "summary.md"), "w") as f:
    f.write(f"# UI E2E 测试汇总\n\n- 用例：{total}（通过 {ok} / 失败 {fail} / 跳过 {skip}）\n- 总耗时：约 {mins} 分钟\n- 生成时间：{time.strftime('%Y-%m-%d %H:%M:%S')}\n\n")
    f.write("## 按模块\n\n| 模块 | 用例 | 通过 | 失败 | 跳过 | 耗时 |\n| --- | --- | --- | --- | --- | --- |\n")
    for m in sorted(mods):
        d = mods[m]
        f.write(f"| {m} | {d['total']} | {d['ok']} | {d['fail']} | {d['skip']} | {d['ms']/1000:.1f}s |\n")
    if fail:
        f.write("\n## 失败明细\n\n")
        for m in sorted(mods):
            for case, desc, details in mods[m]["fails"]:
                f.write(f"### {m}/{case} — {desc}\n\n")
                for d in details: f.write(f"- {d}\n")
                f.write("\n")
    if err_steps:
        f.write("\n## console error 汇总\n\n")
        for mod, case, s in err_steps:
            f.write(f"- {mod}/{case}: {s.get('detail','')[:300]}\n")
    f.write("\n## 缺陷清单\n\n| # | 级别 | 描述 | 复现 | 截图 |\n| --- | --- | --- | --- | --- |\n| 1 |  | （执行中发现的 UI 缺陷记录于此） |  |  |\n")

print(f"[summary] total={total} ok={ok} fail={fail} skip={skip} ({mins} min)")
PYEOF

# ── 归档 --report ────────────────────────────────────────────────────
if [ -n "$REPORT" ]; then
  mkdir -p "$REPORT"
  cp "$RESULTS" "$REPORT/results.jsonl"
  cp "$OUT_BASE/summary.md" "$REPORT/summary.md"
  mkdir -p "$REPORT/screenshots"
  cp "$OUT_BASE/screenshots/"*.png "$REPORT/screenshots/" 2>/dev/null || true
  echo "[report] archived to $REPORT" >&2
fi

# ── 收尾 ─────────────────────────────────────────────────────────────
if [ $KEEP = 0 ]; then
  "$E2E_CLI" --session "$SESSION" close >/dev/null 2>&1 || true
  # server 由 fixtures.sh 托管常驻；仅 --keep 场景外不主动杀（下轮 run 复用）。
  # 如需彻底停止：bash tests/e2e/lib/fixtures.sh down
else
  echo "[run] --keep: server+browser left running (session=$SESSION dir=$SBUI_DIR)" >&2
fi

echo "[run] OK=$TOTAL FAIL=$FAILS SKIP=$SKIP_COUNT → $OUT_BASE" >&2
exit $FAILS
