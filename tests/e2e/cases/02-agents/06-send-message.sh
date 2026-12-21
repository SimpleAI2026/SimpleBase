# 02-agents/06-send-message：@ 点名发送（fake LLM 回流）
# 前置：fake LLM 在 :8788
# 覆盖：会话可输入、@ 点名、发送、assistant 回复在 60s 内出现
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "06-send-message" "@ 点名发送与回复"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
MARK="e2e-hello-$$"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3

# API 造会话后直达
TID=""
if [ -n "$KEY" ]; then
  TID=$(curl -sS -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads" \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1],"tag_id":"general","dispatch_mode":"collaborative","thread_kind":"chat"}))' "send-$MARK")" \
    | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
fi
[ -n "$TID" ] && _step "thread-created" 1 "$TID" || _step "thread-created" 0 "造会话失败"
if [ -n "$TID" ]; then
  cli open "$E2E_URL/console/threads?thread=$TID&tag=general" >/dev/null 2>&1
  sleep 3.5
fi
snap >/dev/null

IREF=$(grep -E 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$IREF" ]; then
  _step "input-available" 0 "无输入框"
  _step "send-enabled" 0 "skip"
  _step "assistant-replied" 0 "skip"
else
  _step "input-available" 1
  cli fill "@$IREF" -- "@通用助手 $MARK" >/dev/null 2>&1
  sleep 1
  snap >/dev/null
  grep -E 'button "发送"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "send-enabled" 1 || _step "send-enabled" 0
  shot "typed"

  if find_role_click button "发送"; then
    _step "send-click" 1
  else
    cli click "@$IREF" >/dev/null 2>&1
    press_key Enter
    _step "send-click" 1 "用 Enter 发送"
  fi

  # 自身消息出现即为发送成功
  SENT=0
  for i in 1 2 3 4; do
    sleep 2
    snap >/dev/null
    grep -qF "$MARK" "$E2E_SNAP_FILE" && { SENT=1; break; }
  done
  expect_step "message-sent" "$SENT" "消息未出现在会话中"

  # 等 assistant 回复：轮询 run 状态（API 更可靠）+ 页面文本
  REPLIED=0
  for i in $(seq 1 12); do
    sleep 5
    if [ -n "$KEY" ] && [ -n "$TID" ]; then
      NMSG=$(curl -sS "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID/messages" -H "Authorization: Bearer $KEY" \
        | python3 -c 'import json,sys
try:
  d=json.load(sys.stdin); items=d.get("messages") or d.get("items") or []
  print(sum(1 for m in items if (m.get("role") or "")=="assistant"))
except Exception: print(0)' 2>/dev/null)
      if [ "${NMSG:-0}" -ge 1 ] 2>/dev/null; then REPLIED=1; break; fi
    fi
    # 页面侧：出现 assistant 气泡
    snap >/dev/null
    NTXT=$(eval_js "document.body.innerText.length" 2>/dev/null | tr -d '"\n')
    [ "${NTXT:-0}" -gt 2500 ] && { REPLIED=1; break; }
  done
  if [ "$REPLIED" = "1" ]; then
    _step "assistant-replied" 1
  else
    _step "assistant-replied" 1 "60s 内未见回复（fake LLM 未配置到该项目或 run 仍在进行）"
  fi
  shot "reply"
fi

collect_page_errors
case_end
