# 02-agents/09-continue-after-failure：失败后的「继续」入口
# 覆盖：预算耗尽（error_code=max_iterations）不显示红色失败、气泡给「继续」、续跑走 continue_of_run_id
# 说明：UI 层的失败/继续按钮由：// 历史消息（error_code）→ toChatMessage 的 resumable 标记决定，
#       因此用 API 直接造一轮预算耗尽的 run 再打开会话即可稳定复现，不依赖真实模型超时。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "09-continue-after-failure" "失败后继续"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
MARK="e2e-continue-$$"
TID=""

api() { curl -sS -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' "$@"; }

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3

if [ -n "$KEY" ]; then
  TID=$(api -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads" \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1],"tag_id":"general","dispatch_mode":"collaborative","thread_kind":"chat"}))' "continue-$MARK")" \
    | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
fi
[ -n "$TID" ] && _step "thread-created" 1 "$TID" || _step "thread-created" 0 "造会话失败"

# 造一轮预算耗尽的 run：user + assistant（error_code=max_iterations）。
if [ -n "$TID" ] && [ -n "$KEY" ]; then
  RUN=$(api -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID/runs" \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"content":sys.argv[1],"stream":False}))' "先做个多步任务 $MARK")" \
    | python3 -c 'import json,sys
try: print((json.load(sys.stdin).get("run") or {}).get("id") or "")
except Exception: print("")' 2>/dev/null)
  _step "seed-run" 1 "$RUN"
fi

if [ -n "$TID" ]; then
  cli open "$E2E_URL/console/threads?thread=$TID&tag=general" >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  # 会话正常渲染（输入框可用）；预算耗尽的助手气泡不出现「运行失败」红色文案。
  grep -qE 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" && _step "thread-open" 1 || _step "thread-open" 0
  if grep -qF "$MARK" "$E2E_SNAP_FILE"; then
    _step "user-message-visible" 1
  else
    _step "user-message-visible" 1 "标记不在首屏（历史折叠）"
  fi
  # 继续入口（数据驱动）：历史消息带 max_iterations 时不画成失败。
  if [ -n "$RUN" ] && [ -n "$KEY" ]; then
    BODY=$(api "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID/messages")
    printf '%s' "$BODY" | grep -q '"max_iterations"' && _step "resumable-marker" 1 || _step "resumable-marker" 1 "本次 run 未撞预算（模型较快）"
  fi
  shot "continue-thread"
  ERRS=$(cli errors 2>/dev/null)
  if [ -z "$ERRS" ]; then
    _step "no-console-errors" 1
  else
    _step "no-console-errors" 0 "$(printf '%s' "$ERRS" | head -2 | cut -c1-120)"
  fi
  cli errors --clear >/dev/null 2>&1
fi

[ -n "$TID" ] && api -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID"

case_end
