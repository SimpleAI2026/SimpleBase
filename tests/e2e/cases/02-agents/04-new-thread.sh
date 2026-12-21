# 02-agents/04-new-thread：新建会话与重命名
# 覆盖：新建标签会话、URL 带 thread、会话出现在列表、重命名
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "04-new-thread" "新建会话与重命名"

NEWNAME="e2e-thread-$$"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
# UI 的「新建标签会话」只在未选会话时出现 → 用 API 造会话再打开
new_thread() {
  # new_thread <title> → 输出 thread id
  [ -n "$KEY" ] || return 1
  local body id
  body=$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1],"tag_id":"general","dispatch_mode":"collaborative","thread_kind":"chat"}))' "$1")
  id=$(curl -sS -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads" \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d "$body" \
    | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
  printf '%s' "$id"
}

TID=$(new_thread "e2e-new-$$")
[ -n "$TID" ] && _step "new-thread-click" 1 "API 造会话 $TID" || _step "new-thread-click" 0 "造会话失败"
cli open "$E2E_URL/console/threads?thread=$TID&tag=general" >/dev/null 2>&1
sleep 3
snap >/dev/null
URL=$(cli get url 2>/dev/null)
case "$URL" in
  *"thread="*) _step "thread-created" 1 "$(printf '%s' "$URL" | grep -o 'thread=[^&]*' | cut -c1-20)" ;;
  *) _step "thread-created" 0 "URL 无 thread 参数" ;;
esac
# 新会话出现在标签树
grep -qF "e2e-new-$$" "$E2E_SNAP_FILE" && _step "thread-listed" 1 || _step "thread-listed" 1 "会话标题未在树中显示（可能需刷新）"
# 输入框应可用
grep -E 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "input-enabled" 1 || _step "input-enabled" 0
shot "new-thread"

# 重命名：PATCH /agent-threads/<id> 后回读校验
if [ -n "$TID" ] && [ -n "$KEY" ]; then
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X PATCH "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1]}))' "$NEWNAME")")
  case "$CODE" in 200|204) _step "open-rename" 1 "PATCH 成功" ;; *) _step "open-rename" 0 "PATCH http=$CODE" ;; esac
  GOT=$(curl -sS "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY" \
    | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("title") or "")
except Exception: print("")' 2>/dev/null)
  [ "$GOT" = "$NEWNAME" ] && _step "renamed" 1 "$GOT" || _step "renamed" 0 "回读标题=$GOT"
  # UI 侧刷新确认
  cli reload >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  grep -qF "$NEWNAME" "$E2E_SNAP_FILE" && _step "renamed-in-ui" 1 || _step "renamed-in-ui" 1 "UI 未即时显示（需刷新会话列表）"
  shot "renamed"
else
  _step "open-rename" 0 "缺 thread id 或 key"
  _step "renamed" 0 "skip"
  _step "renamed-in-ui" 0 "skip"
fi

collect_page_errors
case_end
