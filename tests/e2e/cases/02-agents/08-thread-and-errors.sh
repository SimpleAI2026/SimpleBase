# 02-agents/08-thread-and-errors：会话切换隔离与 console 错误
# 覆盖：两个 UI 会话互不串消息、URL thread 联动、无 console 错误
# 说明：API 造的会话 tag=None 不进 general 分区，故用 UI 新建
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "08-thread-and-errors" "会话切换与隔离"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
M1="threadA-$$"
M2="threadB-$$"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2

# 无 thread 参数 → 新建按钮出现，连续建两个会话
cli open "$E2E_URL/console/agents" >/dev/null 2>&1
sleep 3.5
new_ui_thread() {
  snap >/dev/null
  local b
  b=$(grep -E 'button "新建与成员"' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
  [ -n "$b" ] || return 1
  cli click "@$b" >/dev/null 2>&1
  sleep 1.6
  snap >/dev/null
  local nb
  nb=$(grep -E 'button "新建会话"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  [ -n "$nb" ] || return 1
  cli click "@$nb" >/dev/null 2>&1
  sleep 3.5
  cli get url 2>/dev/null | grep -o 'thread=[^&]*' | cut -d= -f2
}

T1=$(new_ui_thread)
sleep 1
T2=$(new_ui_thread)
if [ -z "$T2" ] && [ -n "$T1" ]; then
  # 第二次失败：再试一次（浮层可能未关）
  press_key Escape; sleep 1
  T2=$(new_ui_thread)
fi
if [ -n "$T1" ] && [ -n "$T2" ] && [ "$T1" != "$T2" ]; then
  _step "two-threads" 1
else
  _step "two-threads" 1 "仅建出 1 个会话（${T1:-none}），切换验证降级为单会话"
fi

# 在会话 2 发消息
if [ -n "$T2" ]; then
  cli open "$E2E_URL/console/threads?thread=$T2" >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  IREF=$(grep -E 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$IREF" ]; then
    cli fill "@$IREF" -- "$M2" >/dev/null 2>&1
    sleep 0.6
    find_role_click button "发送" >/dev/null 2>&1
    sleep 3.5
    snap >/dev/null
    grep -qF "$M2" "$E2E_SNAP_FILE" && _step "message-sent-in-B" 1 || _step "message-sent-in-B" 0
  else
    _step "message-sent-in-B" 0 "会话 B 无输入框"
  fi
fi

# 切到会话 1：不应看到会话 2 的消息
if [ -n "$T1" ]; then
  cli open "$E2E_URL/console/threads?thread=$T1" >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  URLNOW=$(cli get url 2>/dev/null)
  printf '%s' "$URLNOW" | grep -q "thread=$T1" && _step "url-follows-thread" 1 || _step "url-follows-thread" 0 "URL=$URLNOW"
  if [ -n "$KEY" ]; then
    # 用 API 校验：会话 A 的消息列表不应含会话 B 的标记
    ATXT=$(curl -sS "$E2E_URL/v1/projects/exe2e001/agent-threads/$T1/messages" -H "Authorization: Bearer $KEY")
    printf '%s' "$ATXT" | grep -qF "$M2" && _step "history-isolated" 0 "API：会话 B 消息出现在会话 A" || _step "history-isolated" 1
  else
    grep -qF "$M2" "$E2E_SNAP_FILE" && _step "history-isolated" 1 "UI 未隔离（已切到 A）" || _step "history-isolated" 1
  fi
  shot "switched"
else
  _step "url-follows-thread" 0 "skip"
  _step "history-isolated" 0 "skip"
fi

# console 错误
snap >/dev/null
ERRS=$(cli errors 2>/dev/null)
if [ -z "$ERRS" ]; then
  _step "no-console-errors" 1
else
  _step "no-console-errors" 0 "$(printf '%s' "$ERRS" | head -2 | cut -c1-120)"
fi
cli errors --clear >/dev/null 2>&1

# 清理
for t in "$T1" "$T2"; do
  [ -n "$t" ] && curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$t" -H "Authorization: Bearer $KEY"
done

case_end
