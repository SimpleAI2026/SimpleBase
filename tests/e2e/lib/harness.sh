#!/usr/bin/env bash
# 文件说明：harness.sh — aiboxtester-cli 的 bash 3.2 兼容封装（design.md §5）
#
# 用例脚本开头必须：
#   source "$(dirname "$0")/../../lib/harness.sh"
#
# 环境变量（run.sh 注入）：
#   E2E_ROOT       tests/e2e 根
#   E2E_URL        控制台地址（http://127.0.0.1:18088）
#   E2E_SESSION    aiboxtester-cli 会话名
#   E2E_RESULT_FILE results.jsonl 路径
#   E2E_SHOT_DIR   截图目录
#   E2E_ADMIN_TOKEN fixtures 保存的管理员 token（造数用）
#
# 约定：所有函数失败不中断脚本（除 case_end 汇总），失败写 JSONL。

# ── 路径解析（source 场景 BASH_SOURCE 优先）────────────────────────────
_harness_self="${BASH_SOURCE[0]:-$0}"
case "$_harness_self" in
  /*) ;;
  *) _harness_self="$PWD/$_harness_self" ;;
esac
# harness.sh 位于 tests/e2e/lib/，因此 E2E_ROOT = tests/e2e（上一级）
E2E_ROOT="$(cd "$(dirname "$_harness_self")/.." && pwd)"
REPO_ROOT="$(cd "$E2E_ROOT/../.." && pwd)"
export E2E_ROOT REPO_ROOT
unset _harness_self

# ── CLI 解析（每次 source 时重新解析，外层 shell 不继承导出变量）────────
_AIBOX_RESOLVE() {
  if [ -n "${AIBOXTESTER_CLI_BIN:-}" ] && [ -x "${AIBOXTESTER_CLI_BIN}" ]; then
    AIBOX_CLI="$AIBOXTESTER_CLI_BIN"
    return 0
  fi
  local dir os arch
  dir="${AIBOX_SKILL_DIR:-$HOME/Library/Application Support/Box/engine/skills/user/aiboxtester-cli}"
  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux)  os=linux ;;
    *)      os=unknown ;;
  esac
  case "$(uname -m)" in
    arm64|aarch64) arch=aarch64 ;;
    x86_64|amd64)  arch=x86_64 ;;
    *)             arch="$(uname -m)" ;;
  esac
  AIBOX_CLI="$dir/scripts/aiboxtester-cli-$os-$arch"
  if [ ! -x "$AIBOX_CLI" ]; then
    AIBOX_CLI="$(command -v aiboxtester-cli || true)"
  fi
  [ -n "$AIBOX_CLI" ] && [ -x "$AIBOX_CLI" ] || { echo "harness: no aiboxtester-cli binary" >&2; return 1; }
}
_AIBOX_RESOLVE || exit 1

E2E_SESSION="${E2E_SESSION:-sbui-default}"
E2E_URL="${E2E_URL:-http://127.0.0.1:${SBUI_PORT:-18088}}"
E2E_TIMEOUT_MS="${E2E_TIMEOUT_MS:-25000}"
E2E_ADMIN_USER="${E2E_ADMIN_USER:-simplebase2026}"
E2E_ADMIN_PASS="${E2E_ADMIN_PASS:-SbuiAdmin!2026}"
# CLI 0.1.0 无全局 --timeout 旗标；用环境变量设置默认超时（wait 等子命令自身的 --timeout 仍可用）
export AIBOXTESTER_DEFAULT_TIMEOUT="$E2E_TIMEOUT_MS"

# CLI 全局参数（--headed 由 run.sh 经 E2E_HEADED=1 透传）
_cli_flags() {
  local f="--session $E2E_SESSION"
  [ "${E2E_HEADED:-0}" = "1" ] && f="$f --headed"
  [ -n "${E2E_CDP:-}" ] && f="$f --cdp $E2E_CDP"
  [ -n "${E2E_BROWSER_BIN:-}" ] && f="$f --executable-path $E2E_BROWSER_BIN"
  printf '%s' "$f"
}

# cli <args...>：裸调用（输出原样）
cli() {
  "$AIBOX_CLI" $(_cli_flags) "$@"
}

# cli_ok <args...>：静默调用，成功返回 0
cli_ok() {
  "$AIBOX_CLI" $(_cli_flags) --quiet "$@" >/dev/null 2>&1
}

# cli_q <args...>：调用并只保留 stdout
cli_q() {
  "$AIBOX_CLI" $(_cli_flags) --quiet "$@" 2>/dev/null
}

# ── 登录态（真实 UI 登录，登录后 token 落 localStorage 自动复用）──────
_ensure_login_done=""
# _token_valid <token>：JWT 未过期则返回 0
_token_valid() {
  [ -n "$1" ] || return 1
  python3 - "$1" <<'PYEOF' 2>/dev/null
import base64, json, sys, time
tok = sys.argv[1]
try:
    p = tok.split('.')[1]
    p += '=' * (-len(p) % 4)
    exp = json.loads(base64.urlsafe_b64decode(p)).get('exp', 0)
except Exception:
    sys.exit(1)
sys.exit(0 if exp > time.time() + 30 else 1)
PYEOF
}

# refresh_admin_token：用账号密码重新登录，刷新 admin.token 与 E2E_ADMIN_TOKEN
refresh_admin_token() {
  local resp tok
  resp=$(curl -sS -X POST "$E2E_URL/v1/auth/login" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$E2E_ADMIN_USER\",\"password\":\"$E2E_ADMIN_PASS\"}" 2>/dev/null)
  tok=$(printf '%s' "$resp" | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("access_token") or "")
except Exception: print("")' 2>/dev/null)
  [ -n "$tok" ] || return 1
  E2E_ADMIN_TOKEN="$tok"
  export E2E_ADMIN_TOKEN
  if [ -n "${SBUI_DIR:-}" ]; then
    printf '%s' "$tok" > "$SBUI_DIR/admin.token" && chmod 600 "$SBUI_DIR/admin.token"
  fi
  return 0
}

# tour_mark_seen：预置控制台使用引导为「已看过」（sb_tour_v1，版本取大值避免随 TOUR_VERSION 失效），
# 否则首次进入 /console 会弹出 driver.js 遮罩，挡住其他用例的点击。需先加载同源页面。
tour_mark_seen() {
  # 全局 + 8 个页面引导全部已读，并关闭页面引导自动播放（页面引导专用用例自行改写该 key）
  _ls_set sb_tour_v1 '{"console":{"version":999,"seenAt":1,"mode":"completed"},"pages":{"databases":{"version":999,"seenAt":1,"mode":"completed"},"data-browser":{"version":999,"seenAt":1,"mode":"completed"},"gofunctions":{"version":999,"seenAt":1,"mode":"completed"},"sandboxes":{"version":999,"seenAt":1,"mode":"completed"},"s3":{"version":999,"seenAt":1,"mode":"completed"},"cron-jobs":{"version":999,"seenAt":1,"mode":"completed"},"function-triggers":{"version":999,"seenAt":1,"mode":"completed"},"key-value":{"version":999,"seenAt":1,"mode":"completed"}},"autoPage":false}'
}

ensure_login() {
  # 已登录（本进程内标记）：直接返回
  if [ -n "$_ensure_login_done" ]; then return 0; fi
  # 引导遮罩会拦截点击：先在同源首页预置已读，再进入控制台
  cli open "$E2E_URL/" >/dev/null 2>&1; sleep 0.8
  tour_mark_seen
  # 1) 已有登录态则直接进
  cli open "$E2E_URL/console/databases" >/dev/null 2>&1
  sleep 1.5
  if snap >/dev/null 2>&1 && grep -q '数据管理' "$E2E_SNAP_FILE"; then
    _ensure_login_done=1; return 0
  fi
  # 2) 注入 admin.token 到 localStorage（token 过期则先刷新，否则注入了也立刻被踢）
  _token_valid "${E2E_ADMIN_TOKEN:-}" || refresh_admin_token >/dev/null 2>&1
  local tok="${E2E_ADMIN_TOKEN:-}"
  if [ -n "$tok" ]; then
    cli open "$E2E_URL/" >/dev/null 2>&1; sleep 1
    _ls_set sb_access_token "$tok"
    cli open "$E2E_URL/console/databases" >/dev/null 2>&1; sleep 2
    if snap >/dev/null 2>&1 && grep -q '数据管理' "$E2E_SNAP_FILE"; then
      _ensure_login_done=1; return 0
    fi
  fi
  # 3) 登录页表单语义定位（find role textbox fill <text> --name <n>）
  local tries=0
  while [ $tries -lt 2 ]; do
    if cli_ok find role textbox fill "$E2E_ADMIN_USER" --name 用户名 \
       && cli_ok find role textbox fill "$E2E_ADMIN_PASS" --name 密码; then
      sleep 0.4
      if cli_ok find role button click --name 登录; then
        sleep 2
        snap >/dev/null 2>&1
        if grep -q '数据管理' "$E2E_SNAP_FILE"; then
          _ensure_login_done=1; return 0
        fi
      fi
    fi
    tries=$((tries+1)); sleep 1
  done
  echo "ensure_login: login failed" >&2
  return 1
}

# _ls_set <key> <value>：在当前同源页面写 localStorage（同步 eval，值用 JSON 转义）
_ls_set() {
  local b64
  b64=$(python3 - "$1" "$2" <<'PYEOF' | base64 | tr -d '\n'
import sys, json
k, v = sys.argv[1], sys.argv[2]
print('localStorage.setItem(%s, %s); localStorage.getItem(%s)' % (json.dumps(k), json.dumps(v), json.dumps(k)), end='')
PYEOF
)
  cli eval -b "$b64" >/dev/null 2>&1
}

# _ls_get <key>：读 localStorage 值
_ls_get() {
  local b64
  b64=$(python3 - "$1" <<'PYEOF' | base64 | tr -d '\n'
import sys, json
print('localStorage.getItem(%s)||""' % json.dumps(sys.argv[1]), end='')
PYEOF
)
  cli eval -b "$b64" 2>/dev/null | sed 's/^"//; s/"$//'
}

# login_state：探测当前页面是否已登录（供用例判断，不产生副作用）
login_state() {
  cli open "$E2E_URL/console/databases" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null 2>&1 || return 1
  grep -q '数据管理' "$E2E_SNAP_FILE"
}

# ── 毫秒计时（BSD date 兼容：python3）────────────────────────────────
_now_ms() { python3 -c 'import time; print(int(time.time()*1000))'; }

# ── 用例生命周期 ────────────────────────────────────────────────────
_CASE_MOD=""; _CASE_NAME=""; _CASE_DESC=""
_CASE_OK=1; _CASE_T0=0; _CASE_SHOTS=""; _CASE_STEPS_FILE=""

# case_begin <module> <case> <desc>
case_begin() {
  _CASE_MOD="$1"; _CASE_NAME="$2"; _CASE_DESC="$3"
  _CASE_OK=1; _CASE_T0=$(_now_ms); _CASE_SHOTS=""
  _CASE_STEPS_FILE="$(mktemp "${TMPDIR:-/tmp}/sbui-steps.XXXXXX")"
  echo "=== CASE $_CASE_MOD/$_CASE_NAME : $_CASE_DESC" >&2
}

# _step <name> <ok 0|1> [detail]
_step() {
  [ "$2" = "0" ] && _CASE_OK=0
  printf '{"name":"%s","ok":%s,"detail":"%s"}\n' \
    "$(printf '%s' "$1" | python3 -c 'import sys,json; print(json.dumps(sys.stdin.read().strip())[1:-1])')" \
    "$([ "$2" = "1" ] && echo true || echo false)" \
    "$(printf '%s' "${3:-}" | python3 -c 'import sys,json; print(json.dumps(sys.stdin.read().strip())[1:-1])')" \
    >> "$_CASE_STEPS_FILE"
}

# case_end：汇总写 JSONL；返回 0=通过 1=失败
case_end() {
  local ms steps_json skip="${SBUI_SKIP_REASON:-}"
  ms=$(( $(_now_ms) - _CASE_T0 ))
  [ -n "$_CASE_SHOTS" ] && _CASE_SHOTS="$_CASE_SHOTS"
  if [ -n "$skip" ]; then
    _CASE_OK="skip"
  fi
  steps_json="["
  if [ -s "$_CASE_STEPS_FILE" ]; then
    steps_json="$steps_json$(cat "$_CASE_STEPS_FILE" | tr -d '\n' | sed 's/}$}/}/g')"
    # 合并多行 JSON 为逗号分隔
    steps_json="$(python3 - "$_CASE_STEPS_FILE" <<'PYEOF'
import sys, json
lines = [l for l in open(sys.argv[1]).read().splitlines() if l.strip()]
print(",".join(lines))
PYEOF
)"
    steps_json="[$steps_json]"
  else
    steps_json="[]"
  fi
  rm -f "$_CASE_STEPS_FILE"
  local ok_json
  case "$_CASE_OK" in
    1) ok_json=true ;;
    0) ok_json=false ;;
    *) ok_json='"skip"' ;;
  esac
  printf '{"suite":"ui-e2e","module":"%s","case":"%s","desc":"%s","ok":%s,"ms":%s,"steps":%s,"shots":"%s"}\n' \
    "$_CASE_MOD" "$_CASE_NAME" \
    "$(printf '%s' "$_CASE_DESC" | python3 -c 'import sys,json; print(json.dumps(sys.stdin.read())[1:-1])')" \
    "$ok_json" "$ms" "$steps_json" "$_CASE_SHOTS" >> "$E2E_RESULT_FILE"
  if [ "$_CASE_OK" = "1" ]; then
    echo "    PASS $_CASE_MOD/$_CASE_NAME (${ms}ms)" >&2
    return 0
  fi
  if [ "$_CASE_OK" = "skip" ]; then
    echo "    SKIP $_CASE_MOD/$_CASE_NAME ($skip)" >&2
    return 0
  fi
  echo "    FAIL $_CASE_MOD/$_CASE_NAME (${ms}ms)" >&2
  return 1
}

# 失败时截图兜底
_fail_shot() {
  local p="$E2E_SHOT_DIR/${_CASE_MOD}-${_CASE_NAME}-fail.png"
  cli screenshot "$p" >/dev/null 2>&1 && _CASE_SHOTS="$_CASE_SHOTS${_CASE_SHOTS:+ }$(basename "$p")"
}

# ── 快照与 ref ──────────────────────────────────────────────────────
E2E_SNAP=""; E2E_SNAP_FILE="$(mktemp -t sbui-snap)"
trap 'rm -f "$E2E_SNAP_FILE"' EXIT

# snap：interactive+compact 快照，缓存到 $E2E_SNAP；输出快照文本
# 格式说明：每行形如 `- button "切换项目，当前项目：示例·shop" [expanded=false, ref=e80]`
snap() {
  local tries=0 out
  while : ; do
    out=$(cli snapshot -i -c 2>&1) && break
    tries=$((tries+1))
    [ $tries -ge 3 ] && { echo "$out" >&2; return 1; }
    sleep 0.4
  done
  E2E_SNAP="$out"
  printf '%s\n' "$out" > "$E2E_SNAP_FILE"
  printf '%s\n' "$out"
}

# _find_cli <locator> <value> [extra-flags...]：语义定位（find 子命令），输出首个匹配的文本或空
# 定位器：role/text/label/placeholder/testid/first；CLI 0.1.0 find 已含 --name/--exact
_find_cli() {
  local loc="$1" val="$2"; shift 2
  cli find "$loc" "$val" "$@" 2>/dev/null
}

# ref_by_role <role> [--name <name>] [--exact]：语义定位按钮等元素
# 返回可直接用于 click/fill 的定位串："role=<role>" 形式交 find 处理由调用方完成；
# 这里返回 find 命令的参数串（role:name），交互函数内部再调 find。
ref_by_role() {
  local role="$1"; shift
  local name="" exact=0
  while [ $# -gt 0 ]; do
    case "$1" in
      --name) name="$2"; shift 2 ;;
      --exact) exact=1; shift ;;
      *) shift ;;
    esac
  done
  # 探测：find 是否能命中（--json 输出 count 或首行文本）
  if [ -n "$name" ]; then
    if [ "$exact" = "1" ]; then
      cli_ok find role "$role" "$name" --exact --name "$name" && { printf 'role:%s:%s:exact' "$role" "$name"; return 0; }
    else
      cli_ok find role "$role" "$name" --name "$name" && { printf 'role:%s:%s' "$role" "$name"; return 0; }
    fi
  else
    cli_ok find role "$role" && { printf 'role:%s' "$role"; return 0; }
  fi
  return 1
}

# ref_by_text <text> [--role <role>]：按可见文本定位
ref_by_text() {
  local text="$1"; shift
  local role=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --role) role="$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  if [ -n "$role" ]; then
    cli_ok find role "$role" "$text" && { printf 'role:%s:%s' "$role" "$text"; return 0; }
    cli_ok find text "$text" && { printf 'text:%s' "$text"; return 0; }
  fi
  cli_ok find text "$text" && { printf 'text:%s' "$text"; return 0; }
}

# ref_by_label <label>：按表单 label 定位（textbox/combobox/spinbutton/searchbox 常用）
ref_by_label() {
  local label="$1"
  cli_ok find label "$label" && { printf 'label:%s' "$label"; return 0; }
  return 1
}

# _resolve_ref <token>：把上面的 token 解析回 find 参数并执行 find action
# token 格式：role:<role>[:<name>[:exact]] | text:<t> | label:<l> | @eN（快照 ref 直用）
# 输出 find 命令参数（不含 action）
_ref_to_args() {
  local t="$1"
  case "$t" in
    @e*) return 1 ;;  # 快照 ref：不走 find
    role:*)
      local rest role name exact=""
      rest="${t#role:}"; role="${rest%%:*}"
      [ "$role" = "$rest" ] && { printf 'role %s' "$role"; return 0; }
      rest="${rest#*:}"; name="${rest%%:*}"
      [ "$name" = "$rest" ] || { printf 'role %s --name %s' "$role" "$name"; return 0; }
      if [ "${rest#*:}" != "$rest" ]; then exact="1"; fi
      printf 'role %s --name %s' "$role" "$name"
      [ -n "$exact" ] && printf ' --exact'
      ;;
    text:*) printf 'text %s' "${t#text:}" ;;
    label:*) printf 'label %s' "${t#label:}" ;;
    *) return 1 ;;
  esac
}

# ── 交互（语义定位走 find 子命令；@eN 快照 ref 直用；带一次失效重试）──
_act_retry() {
  # $1=动作函数名 其余透传
  local fn="$1"; shift
  if "$fn" "$@"; then return 0; fi
  sleep 0.4
  "$fn" "$@"
}

# _find_act <locator> <value> [--name n] [--exact] <action> [action-text]
# CLI 语法：find <locator> <value> <action> [text] [--name/--exact]
# 关键：--name/--exact 必须紧跟 action 之后，放在前面会被当作 action 解析而报错。
_find_act() {
  local loc="$1" val="$2"; shift 2
  local flags=() action="click" act_args=()
  while [ $# -gt 0 ]; do
    case "$1" in
      --act) action="$2"; shift 2 ;;
      --arg) act_args+=("$2"); shift 2 ;;
      --name) flags+=(--name "$2"); shift 2 ;;
      --exact) flags+=(--exact); shift ;;
      *) act_args+=("$1"); shift ;;
    esac
  done
  cli find "$loc" "$val" "$action" ${act_args[@]+"${act_args[@]}"} ${flags[@]+"${flags[@]}"} >/dev/null 2>&1
}

# click <按钮名>：role=button + accessible name 子串；退 text
click()  { _act_retry _click_raw  "$@"; }
_click_raw() {
  _find_act role button click --name "$1" || _find_act text "$1" click \
    || { echo "click: no button '$1'" >&2; return 1; }
}

click_text() { _act_retry _click_text_raw "$@"; }
_click_text_raw() {
  _find_act text "$1" click || { echo "click_text: no text '$1'" >&2; return 1; }
}

click_ref() { _act_retry _click_ref_raw "$@"; }
_click_ref_raw() {
  # click_ref <token|@eN>：token=role:/text:/label:/@eN
  local t="$1"
  case "$t" in
    @e*) cli click "$t" >/dev/null 2>&1 ;;
    role:*) local a; a=$(_ref_to_args "$t") || return 1
            # shellcheck disable=SC2086
            cli find $a click >/dev/null 2>&1 ;;
    text:*) cli find text "${t#text:}" click >/dev/null 2>&1 ;;
    label:*) cli find label "${t#label:}" click >/dev/null 2>&1 ;;
    *) return 1 ;;
  esac
}

# fill_by_label <label> <value>：按表单 label / textbox 名填充
fill_by_label() {
  _act_retry _fill_by_label_raw "$@"
}
_fill_by_label_raw() {
  # find label <l> fill <value>
  cli find label "$1" fill "$2" >/dev/null 2>&1 && return 0
  cli find role textbox fill "$2" --name "$1" >/dev/null 2>&1 && return 0
  echo "fill_by_label: no input '$1'" >&2; return 1
}

fill_ref() {
  # fill_ref <token|@eN> <value>
  local t="$1"
  case "$t" in
    @e*) cli fill "$t" -- "$2" >/dev/null 2>&1 ;;
    role:*) local a; a=$(_ref_to_args "$t") || return 1
            cli find $a fill "$2" >/dev/null 2>&1 ;;
    text:*) cli find text "${t#text:}" fill "$2" >/dev/null 2>&1 ;;
    label:*) cli find label "${t#label:}" fill "$2" >/dev/null 2>&1 ;;
    *) return 1 ;;
  esac
}

fill_id() {
  # fill_id <input-id> <value>：CSS id 定位（表单稳定锚点白名单）
  cli fill "#$1" -- "$2" >/dev/null
}

select_by_label() {
  # select_by_label <触发器名> <选项>：先点开 reka Select，再点 option
  local trig="$1" opt="$2"
  _find_act role combobox click --name "$trig" || _find_act text "$trig" click || {
    echo "select_by_label: no combobox '$trig'" >&2; return 1; }
  sleep 0.4
  _find_act role option click --name "$opt" || _find_act text "$opt" click || {
    echo "select_by_label: no option '$opt'" >&2; return 1; }
}

# find_role_click <role> <name>：任意 role 语义点击（link/tab/menuitem 等）
find_role_click() {
  _act_retry _find_role_click_raw "$@"
}
_find_role_click_raw() {
  cli find role "$1" click --name "$2" >/dev/null 2>&1
}

select_ref() { cli select "$1" "$2" >/dev/null; }

# press_key <key>：Enter/Escape/Tab 等
press_key() { cli press "$1" >/dev/null 2>&1; }

# close_dialog：Esc 关闭当前弹窗/抽屉（幂等）
close_dialog() { press_key Escape; sleep 0.5; }

# snap_has <text>：当前快照是否含文本（会刷新快照）
snap_has() {
  snap >/dev/null 2>&1
  grep -qF "$1" "$E2E_SNAP_FILE" 2>/dev/null
}

# snap_grep <regex>：当前快照是否匹配正则
snap_grep() {
  snap >/dev/null 2>&1
  grep -qE "$1" "$E2E_SNAP_FILE" 2>/dev/null
}

# expect_step <name> <0|1> [detail]：直接记录一步（失败自动截图）
expect_step() {
  _step "$1" "$2" "${3:-}"
  [ "$2" = "1" ] && return 0
  _fail_shot
  return 1
}

# expect_true <name> <cmd...>：命令成功即通过
expect_true() {
  local name="$1"; shift
  if "$@" >/dev/null 2>&1; then _step "$name" 1; return 0; fi
  _step "$name" 0 "$*"; _fail_shot; return 1
}

# tab_click <标签名>：点页签
tab_click() { find_role_click tab "$1"; }

# dialog_fill <label> <value>：弹窗内按 label 填充
dialog_fill() { fill_by_label "$1" "$2"; }

# snap_line_of <pattern>：在最新快照中找匹配正则的首行号（调用前建议先 snap）
snap_line_of() {
  grep -nE "$1" "$E2E_SNAP_FILE" 2>/dev/null | head -1 | cut -d: -f1
}

# row_button <row-key> <button-name> [window]：在含 row-key 的行附近找按钮的 ref
# row-key 用固定串（不要用会随编辑变化的后缀）；window 默认 16 行
row_button() {
  local key="$1" bname="$2" win="${3:-16}"
  local line
  line=$(grep -nF "$key" "$E2E_SNAP_FILE" 2>/dev/null | grep -E 'row "|cell "' | head -1 | cut -d: -f1)
  [ -n "$line" ] || line=$(grep -nF "$key" "$E2E_SNAP_FILE" 2>/dev/null | head -1 | cut -d: -f1)
  [ -n "$line" ] || return 1
  awk -v s="$line" -v w="$win" 'NR>=s && NR<=s+w' "$E2E_SNAP_FILE" \
    | grep -E "button \"$bname\"" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-
}

# row_switch <row-key> [window]：取该行附近第一个 switch 的 ref
row_switch() {
  local key="$1" win="${2:-16}" line
  line=$(grep -nF "$key" "$E2E_SNAP_FILE" 2>/dev/null | grep -E 'row "|cell "' | head -1 | cut -d: -f1)
  [ -n "$line" ] || line=$(grep -nF "$key" "$E2E_SNAP_FILE" 2>/dev/null | head -1 | cut -d: -f1)
  [ -n "$line" ] || return 1
  awk -v s="$line" -v w="$win" 'NR>=s && NR<=s+w' "$E2E_SNAP_FILE" \
    | grep -E 'switch' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-
}

hover_ref() { cli hover "$1" >/dev/null; }

# ── 等待 ────────────────────────────────────────────────────────────
wait_text() {
  # wait_text <text> [timeout_ms]
  local t="${2:-15000}"
  if cli_ok wait --text "$1" --timeout "$t"; then return 0; fi
  return 1
}

wait_gone() {
  local t="${2:-15000}"
  local i=0 max
  max=$(( t / 500 )); [ $max -lt 2 ] && max=2
  while [ $i -lt $max ]; do
    grep -qF "$1" "$E2E_SNAP_FILE" 2>/dev/null || { snap >/dev/null 2>&1; grep -qF "$1" "$E2E_SNAP_FILE" 2>/dev/null || return 0; }
    sleep 0.5; i=$((i+1))
  done
  return 1
}

wait_load() { cli_ok wait --load domcontentloaded; }
wait_css()  { local t="${2:-15000}"; cli_ok wait "$1" --timeout "$t"; }
wait_url()  { local t="${2:-15000}"; cli_ok wait --url "$1" --timeout "$t"; }

# ── 导航 ────────────────────────────────────────────────────────────
# nav <route-name>：SPA 导航到 /console/<route>（直接 open URL，登录态复用）
# 侧栏点击版本见 nav_click（i18n 断言用例用）
nav() {
  ensure_login || return 1
  cli open "$E2E_URL/console/$1" >/dev/null || return 1
  wait_load
  sleep 0.8
  snap >/dev/null
}

# nav_click <nav-title>：点侧栏（标题来自 locales nav.*，双语自适应）
nav_click() {
  click_text "$1" || return 1
  wait_load
  sleep 0.5
  snap >/dev/null
}

# ── 断言（失败记 step，不中断）────────────────────────────────────────
expect_text() {
  # expect_text <text> [step-name]
  local n="${2:-text:$1}"
  snap >/dev/null 2>&1
  if grep -qF "$1" "$E2E_SNAP_FILE" 2>/dev/null; then
    _step "$n" 1
  else
    _step "$n" 0 "text not found: $1"
    _fail_shot
    return 1
  fi
}

expect_absent() {
  local n="${2:-absent:$1}"
  snap >/dev/null 2>&1
  if grep -qF "$1" "$E2E_SNAP_FILE" 2>/dev/null; then
    _step "$n" 0 "text should be absent: $1"
    _fail_shot
    return 1
  fi
  _step "$n" 1
}

expect_toast() {
  # vue-sonner toast：文本出现在页面
  expect_text "$1" "toast:$1"
}

expect_url() {
  if cli get url 2>/dev/null | grep -qF "$1"; then
    _step "url:$1" 1
  else
    _step "url:$1" 0 "$(cli get url 2>/dev/null)"
    _fail_shot
    return 1
  fi
}

expect_count() {
  # expect_count <css> <n> [name]
  local cnt n="${2:-}" name="${3:-count:$1}"
  cnt=$(cli get count "$1" 2>/dev/null | tr -dc '0-9')
  [ -z "$cnt" ] && cnt=0
  if [ "$cnt" = "$n" ]; then _step "$name" 1
  else _step "$name" 0 "count=$cnt expect=$n"; _fail_shot; return 1; fi
}

expect_disabled() {
  # expect_disabled <按钮名>
  if ! cli_ok find role button "$1" --name "$1"; then
    _step "disabled:$1" 0 "not found"; _fail_shot; return 1
  fi
  # find 定到的首个元素做 enabled 检查：用 --json 取 ref 再 is enabled
  local ref
  ref=$(cli --json find role button "$1" --name "$1" 2>/dev/null | python3 -c 'import json,sys
try:
  d=json.load(sys.stdin)
  r=d.get("ref") or (d.get("result") or {}).get("ref") or ""
  print(r)
except Exception: print("")')
  if [ -z "$ref" ]; then
    _step "disabled:$1" 0 "no ref"; _fail_shot; return 1
  fi
  if cli is enabled "$ref" >/dev/null 2>&1; then
    _step "disabled:$1" 0 "button enabled"
    _fail_shot; return 1
  fi
  _step "disabled:$1" 1
}

expect_enabled() {
  if ! cli_ok find role button "$1" --name "$1"; then
    _step "enabled:$1" 0 "not found"; _fail_shot; return 1
  fi
  local ref
  ref=$(cli --json find role button "$1" --name "$1" 2>/dev/null | python3 -c 'import json,sys
try:
  d=json.load(sys.stdin)
  r=d.get("ref") or (d.get("result") or {}).get("ref") or ""
  print(r)
except Exception: print("")')
  if [ -z "$ref" ]; then
    _step "enabled:$1" 0 "no ref"; _fail_shot; return 1
  fi
  if cli is enabled "$ref" >/dev/null 2>&1; then
    _step "enabled:$1" 1
  else
    _step "enabled:$1" 0 "button disabled"
    _fail_shot; return 1
  fi
}

# ── 截图 ────────────────────────────────────────────────────────────
shot() {
  # shot <name>：存到 $E2E_SHOT_DIR/<module>-<case>-<name>.png
  local p="$E2E_SHOT_DIR/${_CASE_MOD}-${_CASE_NAME}-$1.png"
  if cli screenshot "$p" >/dev/null 2>&1; then
    _CASE_SHOTS="$_CASE_SHOTS${_CASE_SHOTS:+ }$(basename "$p")"
  fi
}

# ── Monaco / 特殊注入 ────────────────────────────────────────────────
monaco_set() {
  # monaco_set <code>：优先 Monaco API，退回 ime textarea
  local b64
  b64=$(printf '%s' "$1" | base64 | tr -d '\n')
  if cli_ok eval -b "$(printf '%s' "(function(){var e=window.monaco&&window.monaco.editor&&window.monaco.editor.getEditors&&window.monaco.editor.getEditors()[0];if(e){e.setValue(decodeURIComponent(escape(atob('$b64'))));return 'monaco'}var t=document.querySelector('textarea.ime-text-area');if(t){var s=Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype,'value').set;s.call(t,decodeURIComponent(escape(atob('$b64'))));t.dispatchEvent(new Event('input',{bubbles:true}));return 'ime'}return 'none'})()" | base64 | tr -d '\n')"; then
    return 0
  fi
  return 1
}

upload_hidden() {
  # upload_hidden <css> <file>
  cli upload "$1" "$2" >/dev/null
}

inject_datetime() {
  # inject_datetime <inputId> <ISO or value>：原生 setter + input/change 事件
  local js
  js="(function(){var i=document.getElementById('$1');if(!i)return false;var s=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set;s.call(i,'$2');i.dispatchEvent(new Event('input',{bubbles:true}));i.dispatchEvent(new Event('change',{bubbles:true}));return true})()"
  cli eval -b "$(printf '%s' "$js" | base64 | tr -d '\n')" >/dev/null
}

eval_js() {
  # eval_js <js>：执行并输出结果
  cli eval -b "$(printf '%s' "$1" | base64 | tr -d '\n')"
}

# ── 页面错误采集（case_end 前手动调用）────────────────────────────────
collect_page_errors() {
  local errs n
  errs=$(cli errors 2>/dev/null || echo "")
  n=$(printf '%s' "$errs" | grep -c . || true)
  [ -z "$errs" ] && n=0
  if [ "$n" = "0" ]; then
    _step "console-errors" 1
  else
    _step "console-errors" 0 "$errs"
    _fail_shot
  fi
  cli errors --clear >/dev/null 2>&1
  return 0
}

# ── 语言复位（case_end 钩子内用）─────────────────────────────────────
reset_locale() {
  local lang
  lang=$(eval_js "document.documentElement.lang" 2>/dev/null | tr -d '"\n ')
  if [ "$lang" != "zh-CN" ]; then
    # 从 localStorage 复位并刷新（settings store 持久化 locale）
    cli_ok storage local set sb.settings.locale '"zh-CN"' 2>/dev/null
    cli_ok reload
    wait_load >/dev/null 2>&1
    sleep 0.5
  fi
  return 0
}

# ── 项目上下文（多项目用例）──────────────────────────────────────────
# current_project：读 localStorage（控制台以 sb_project_id 为准）
current_project() {
  _ls_get sb_project_id | tr -d '"\n '
}

# switch_project <project-id>：写 localStorage sb_project_id 后 reload（最稳，绕开下拉异步渲染）
switch_project() {
  local target="$1"
  local cur
  cur=$(current_project)
  [ "$cur" = "$target" ] && return 0
  _ls_set sb_project_id "$target"
  cli reload >/dev/null 2>&1 || return 1
  sleep 2.5
  wait_load >/dev/null 2>&1
  sleep 0.5
  cur=$(current_project)
  [ "$cur" = "$target" ] && return 0
  # 兜底：UI 下拉点击
  snap >/dev/null 2>&1
  local sw opts opt tries
  for tries in 1 2 3; do
    sw=$(grep -E 'button "切换项目' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5- || true)
    [ -n "$sw" ] || { echo "switch_project: no switcher button" >&2; return 1; }
    cli click "@$sw" >/dev/null 2>&1 || return 1
    opts=$(cli snapshot -i -c 2>/dev/null || true)
    opt=$(printf '%s\n' "$opts" | grep -E '\[option\]' | grep -F "$target" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5- || true)
    [ -n "$opt" ] && break
    sleep 0.6
    snap >/dev/null 2>&1
  done
  [ -n "$opt" ] || { echo "switch_project: no option $target" >&2; return 1; }
  cli click "@$opt" >/dev/null || return 1
  sleep 1.5
  snap >/dev/null 2>&1
  cur=$(current_project)
  [ "$cur" = "$target" ] && return 0
  grep -qF "$target" "$E2E_SNAP_FILE" && return 0
  echo "switch_project: still not on $target (cur=$cur)" >&2
  return 1
}

# api_get/api_post：服务端管理 API 直调（管理 token）
_api() {
  local m="$1" path="$2" body="${3:-}"
  if [ -n "$body" ]; then
    curl -sS -X "$m" "$E2E_URL$path" -H "Authorization: Bearer ${E2E_ADMIN_TOKEN:-}" -H 'Content-Type: application/json' -d "$body"
  else
    curl -sS -X "$m" "$E2E_URL$path" -H "Authorization: Bearer ${E2E_ADMIN_TOKEN:-}"
  fi
}
api_get()  { _api GET "$1"; }
api_post() { _api POST "$1" "${2:-}"; }
api_put()  { _api PUT "$1" "${2:-}"; }
api_patch(){ _api PATCH "$1" "${2:-}"; }
api_del()  { _api DELETE "$1"; }
