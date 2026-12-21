#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$HERE/../lib/common.sh"

# 本地→云端重放：把内置最小工作区（1 迁移 + 1 集合种子 + 1 函数 + 1 定时任务）重放到当前实例。
# 依次执行 validate → plan --seed → apply --seed --yes → 再 apply 一次，
# 断言第二次全部 skip；随后用 CLI 核对资源，最后删除本次创建的资源并清理临时工作区。
#
# 工作区是仓库内 workspace/ 的临时副本（mktemp），.simplebase/lock.json 与 env 提示文件
# 只落在副本里，跑完删除，不污染仓库。

SUF="$(python3 -c 'import secrets; print(secrets.token_hex(3))')"
DBNAME="devmain-${SUF}"
FNAME="devfn${SUF}"
CNAME="devcron-${SUF}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/sb-dev-replay.XXXXXX")"
DBID=""
CRONID=""
CLEANED_DB=0
CLEANED_FN=0
CLEANED_CRON=0

SKILL="$(cd "$HERE/../../.." && pwd)/skills/simplebase/scripts/sbdev.py"
if [[ ! -f "$SKILL" ]]; then
  echo "13-dev-replay: 缺少 $SKILL" >&2
  exit 1
fi

sb_json() {
  SIMPLEBASE_URL="$SIMPLEBASE_URL" SIMPLEBASE_TOKEN="$SIMPLEBASE_TOKEN" \
    SIMPLEBASE_PROJECT_ID="$SIMPLEBASE_PROJECT_ID" SIMPLEBASE_OUTPUT=json \
    "$SIMPLEBASE_BIN" "$@" 2>&1 || true
}

SBDEV_CODE=0
sbdev_raw() {
  local errf outf start end
  errf="$(mktemp)"
  outf="$(mktemp)"
  start=$(now_ms)
  set +e
  SIMPLEBASE_URL="$SIMPLEBASE_URL" \
    SIMPLEBASE_TOKEN="$SIMPLEBASE_TOKEN" \
    SIMPLEBASE_PROJECT_ID="$SIMPLEBASE_PROJECT_ID" \
    python3 "$SKILL" "$@" -C "$WORK" --bin "$SIMPLEBASE_BIN" >"$outf" 2>"$errf"
  SBDEV_CODE=$?
  set -e
  end=$(now_ms)
  STEP_MS=$((end - start))
  SB_OUT="$(cat "$outf")"
  SB_ERR="$(cat "$errf")"
  rm -f "$outf" "$errf"
}

# sbdev_step <name> <sbdev.py args...>：成功条件是退出码 0；文本断言用 sbdev_fail 追加。
sbdev_step() {
  STEP_NAME="$1"
  shift
  STEP_CMD="sbdev.py $*"
  STEP_WHY=""
  sbdev_raw "$@"
  STEP_OK=0
  if [[ "$SBDEV_CODE" -eq 0 ]]; then
    STEP_OK=1
  else
    STEP_WHY="exit=$SBDEV_CODE $(printf '%s\n%s' "$SB_OUT" "$SB_ERR" | redact)"
  fi
}

sbdev_fail() {
  STEP_OK=0
  STEP_WHY="$1"
}

# step_count <changes|skips>：从 sbdev.py 的 完成/计划 摘要行提取计数。
step_count() {
  case "$1" in
    changes) printf '%s' "$SB_OUT" | sed -E -n 's/^(完成|计划)：([0-9]+) 项变更.*/\2/p' | tail -n 1 ;;
    skips) printf '%s' "$SB_OUT" | sed -E -n 's/^(完成|计划)：.*，([0-9]+) 项无变化.*/\2/p' | tail -n 1 ;;
  esac
}

cleanup() {
  if [[ "$CLEANED_DB" != "1" && -n "$DBID" ]]; then
    sb_json database delete --id "$DBID" >/dev/null 2>&1 || true
  fi
  if [[ "$CLEANED_FN" != "1" ]]; then
    sb_json function delete --name "$FNAME" >/dev/null 2>&1 || true
  fi
  if [[ "$CLEANED_CRON" != "1" && -n "$CRONID" ]]; then
    sb_json cron delete --id "$CRONID" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

# ── 0. 准备临时工作区（替换占位符）────────────────────────
mkdir -p "$WORK"
cp -R "$HERE/workspace/." "$WORK/"
python3 - "$WORK" "$SIMPLEBASE_PROJECT_ID" "$SUF" <<'PY'
import sys

root, project_id, suffix = sys.argv[1], sys.argv[2], sys.argv[3]
for rel in ("simplebase.json", "migrations/001_init.sql"):
    path = root + "/" + rel
    with open(path, encoding="utf-8") as f:
        text = f.read()
    text = text.replace("__PROJECT_ID__", project_id).replace("__SUFFIX__", suffix)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)
PY

# 同一项目重复跑本用例时，清掉上次留下、名字为 devmain-* 的用户库（项目只允许一个用户库）。
for id in $(sb_json database list | jq -r '.data.databases[]? | select(.name | startswith("devmain-")) | .id'); do
  sb_json database delete --id "$id" >/dev/null 2>&1 || true
done

# ── 1. 离线校验 ───────────────────────────────────────────
sbdev_step "validate" validate
if [[ "$STEP_OK" -eq 1 ]] && ! printf '%s' "$SB_OUT" | grep -qE '^ok: 1 个库 / 1 个迁移 / 1 个集合 / 1 个函数 / 1 个定时任务$'; then
  sbdev_fail "validate 计数不符合预期：$(printf '%s' "$SB_OUT" | tail -n 1 | cut -c1-200)"
fi
record "$STEP_OK" "$STEP_WHY"

# ── 2. plan：只读列出动作 ─────────────────────────────────
sbdev_step "plan" plan --seed
if [[ "$STEP_OK" -eq 1 ]]; then
  for kind in database migration collection document function cron; do
    if ! printf '%s' "$SB_OUT" | grep -qE "^  (create|update|apply) +${kind} "; then
      sbdev_fail "plan 缺少 ${kind} 动作"
      break
    fi
  done
  if [[ "$STEP_OK" -eq 1 ]] && ! printf '%s' "$SB_OUT" | grep -q '含种子'; then
    sbdev_fail "plan 未体现 --seed"
  fi
fi
record "$STEP_OK" "$STEP_WHY"

# ── 3. 第一次 apply：创建资源 ─────────────────────────────
sbdev_step "apply" apply --seed --yes
if [[ "$STEP_OK" -eq 1 ]]; then
  changes="$(step_count changes)"
  if [[ -z "$changes" || "$changes" -lt 1 ]]; then
    sbdev_fail "apply 变更数不符合预期（changes=${changes:-空}）：$(printf '%s' "$SB_OUT" | tail -n 1)"
  fi
fi
record "$STEP_OK" "$STEP_WHY"
DBID="$(sb_json database list | jq -r --arg n "$DBNAME" '.data.databases[]? | select(.name == $n) | .id' | head -1)"
CRONID="$(sb_json cron list | jq -r --arg n "$CNAME" '.data.jobs[]? | select(.name == $n) | .id' | head -1)"

# ── 4. 第二次 apply：全部 skip（幂等）────────────────────
sbdev_step "apply-idempotent" apply --seed --yes
if [[ "$STEP_OK" -eq 1 ]]; then
  local_actions="$(printf '%s' "$SB_OUT" | grep -cE '^  (create|update|apply) ' || true)"
  skips="$(step_count skips)"
  total="$(printf '%s' "$SB_OUT" | grep -cE '^  (create|skip|update|apply) ' || true)"
  if [[ "$(step_count changes)" != "0" || "$local_actions" != "0" || -z "$skips" || "$skips" -lt 1 || "$skips" != "$total" ]]; then
    sbdev_fail "第二次 apply 非全 skip（changes=$(step_count changes) skips=${skips:-空} total=${total:-空}）"
  fi
fi
record "$STEP_OK" "$STEP_WHY"

# ── 5. lock 状态 ──────────────────────────────────────────
sbdev_step "status" status
if [[ "$STEP_OK" -eq 1 ]]; then
  if ! printf '%s' "$SB_OUT" | grep -q '^local#' || ! printf '%s' "$SB_OUT" | grep -q 'applied_at:' || ! printf '%s' "$SB_OUT" | grep -q '^  database '; then
    sbdev_fail "status 输出缺少 local 目标记录：$(printf '%s' "$SB_OUT" | tr '\n' '|' | cut -c1-200)"
  fi
fi
record "$STEP_OK" "$STEP_WHY"

# ── 6. 资源核对（CLI 读回）────────────────────────────────
step "resource-db" database list
expect '(.data.databases | map(select(.name == $n)) | length) == 1' --arg n "$DBNAME"
step "resource-function" function list
expect '(.data.functions | map(select(.name == $n)) | length) == 1' --arg n "$FNAME"
step "resource-cron" cron list
expect '(.data.jobs | map(select(.name == $n)) | length) == 1' --arg n "$CNAME"

# ── 7. 清理本次创建的资源 ─────────────────────────────────
if [[ -n "$DBID" ]]; then
  step "delete-db" database delete --id "$DBID"
  done_step
  CLEANED_DB=1
fi
step "delete-function" function delete --name "$FNAME"
done_step
CLEANED_FN=1
if [[ -n "$CRONID" ]]; then
  step "delete-cron" cron delete --id "$CRONID"
  done_step
  CLEANED_CRON=1
fi

finish_case
