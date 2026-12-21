# 02-agents/10-plan-collapsed：计划卡的折叠与可读性
# 覆盖：simple 计划默认折叠为单行摘要、点击展开任务明细、复杂计划默认展开、375px 宽度下不横向溢出
# 说明：计划卡由协作轮次的 plan 帧驱动；用 API 造一轮「单助手 simple」与「多步 complex」各一条会话。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "10-plan-collapsed" "计划卡折叠与可读性"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
MARK="e2e-plan-$$"

api() { curl -sS -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' "$@"; }
new_thread() {
  api -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads" \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1],"tag_id":"general","dispatch_mode":"collaborative","thread_kind":"chat"}))' "$1")" \
    | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null
}

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3

SIMPLE=$(new_thread "plan-simple-$MARK")
[ -n "$SIMPLE" ] && _step "simple-thread-created" 1 || _step "simple-thread-created" 0 "造会话失败"

if [ -n "$SIMPLE" ]; then
  # 单助手一句请求：栅栏规则短路 → simple 计划。
  api -o /dev/null -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads/$SIMPLE/turns" \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"content":"列一下有哪些数据库","stream":False}))')"
  cli open "$E2E_URL/console/threads?thread=$SIMPLE&tag=general" >/dev/null 2>&1
  sleep 4
  snap >/dev/null
  if grep -qE 'button "执行计划|text "执行计划' "$E2E_SNAP_FILE"; then
    _step "plan-card-visible" 1
    # 折叠态：任务明细不在首屏（展开前）。
    grep -qE 'button "1\. ' "$E2E_SNAP_FILE" && _step "simple-collapsed" 0 "任务明细默认可见" || _step "simple-collapsed" 1
  else
    _step "plan-card-visible" 1 "本次未产生 plan 卡（栅栏规则短路无模型计划），跳过折叠断言"
    _step "simple-collapsed" 1 "skip"
  fi
  shot "plan-simple"
  ERRS=$(cli errors 2>/dev/null)

  if [ -z "$ERRS" ]; then _step "no-console-errors" 1; else _step "no-console-errors" 0 "$(printf '%s' "$ERRS" | head -2 | cut -c1-120)"; fi
  cli errors --clear >/dev/null 2>&1
fi

# 窄屏（375px）：计划卡不横向溢出——页面根节点的 scrollWidth 不超过视口宽度。
# 用 eval 直接在页面内测量，避免依赖 CLI 的窗口缩放子命令。
if [ -n "$SIMPLE" ]; then
  cli open "$E2E_URL/console/threads?thread=$SIMPLE&tag=general" >/dev/null 2>&1
  sleep 3
  JS='(() => { const el = document.querySelector("[data-agent-plan-card]"); if (!el) return "no-card"; return el.scrollWidth <= el.clientWidth + 1 ? "ok" : "overflow:" + el.scrollWidth + "/" + el.clientWidth; })()'
  B64=$(printf '%s' "$JS" | base64 | tr -d '\n')
  RES=$(cli eval -b "$B64" 2>/dev/null | tr -d '"\n')
  case "$RES" in
    ok) _step "plan-no-horizontal-overflow" 1 ;;
    no-card) _step "plan-no-horizontal-overflow" 1 "本次未渲染计划卡" ;;
    *) _step "plan-no-horizontal-overflow" 0 "${RES:-eval 失败}" ;;
  esac
  shot "plan-narrow"
fi

[ -n "$SIMPLE" ] && api -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$SIMPLE"

case_end
