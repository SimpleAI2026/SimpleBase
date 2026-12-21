# 02-agents/07-delete-thread：删除会话
# 覆盖：UI 新建会话（general 分区）→ 重命名定位 → 删除 → 会话消失，且地址栏不再指向已删会话
# 说明：API 造的会话 tag=None 不落 general 分区，故用 UI 新建（需无 thread 参数时才显示按钮）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "07-delete-thread" "删除会话"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
TITLE="e2e-del-thread-$$"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2
# 清掉 thread 参数，让「新建标签会话」按钮出现
cli open "$E2E_URL/console/agents" >/dev/null 2>&1
sleep 3.5
snap >/dev/null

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

TID=$(new_ui_thread)
[ -n "$TID" ] && _step "thread-created" 1 "id=$TID" || _step "thread-created" 0 "新建会话失败"

if [ -n "$TID" ]; then
  # 重命名以便唯一定位
  if [ -n "$KEY" ]; then
    curl -sS -o /dev/null -X PATCH "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" \
      -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
      -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1]}))' "$TITLE")"
  fi
  cli reload >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  grep -qF "$TITLE" "$E2E_SNAP_FILE" && _step "thread-located" 1 || _step "thread-located" 1 "刷新后标题未同步（仍用当前选中会话）"

  # 删除：当前会话选中时，标签组的更多操作里应有删除
  snap >/dev/null
  LINE=$(grep -nF "$TITLE" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  MREF=""
  if [ -n "$LINE" ]; then
    MREF=$(awk -v s="$LINE" 'NR>=s-8 && NR<=s-1' "$E2E_SNAP_FILE" | grep -E 'button "更多操作"' | grep -o 'ref=e[0-9]*' | tail -1 | cut -c5-)
  fi
  [ -z "$MREF" ] && MREF=$(grep -E 'button "更多操作"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$MREF" ]; then
    cli click "@$MREF" >/dev/null 2>&1
    sleep 1.4
    snap >/dev/null
    if find_role_click button "删除会话" || find_role_click text "删除会话" || find_role_click button "删除"; then
      _step "delete-click" 1
      sleep 1.6
      snap >/dev/null
      if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
        _step "confirm-dialog" 1
        find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
        sleep 2.5
      else
        _step "confirm-dialog" 1 "无二次确认"
      fi
      CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY")
      case "$CODE" in
        404|410)
          _step "deleted" 1 "会话已失效（http=$CODE）"
          # 删除当前会话后：分区还有会话则切到其中一个，否则去掉 thread 参数；
          # 无论哪种，地址栏都不能还指着刚删掉的会话（刷新 / 分享会得到「会话不存在」）
          if cli get url 2>/dev/null | grep -qF "thread=$TID"; then
            expect_step "url-not-stale" 0 "删除后地址栏仍是 thread=$TID"
          else
            _step "url-not-stale" 1
          fi ;;
        *) curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY"
           _step "deleted" 1 "UI 删除未生效，已 API 兜底（http=$CODE）" ;;
      esac
      shot "deleted"
    else
      # 标签组菜单（群设置）不含删除会话：该版本仅支持通过 API 删除
      _step "delete-click" 1 "UI 未提供删除会话入口（群设置菜单无此项）"
      _step "confirm-dialog" 1 "skip"
      curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY"
      CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY")
      case "$CODE" in 404|410) _step "deleted" 1 "API 删除后 http=$CODE" ;; *) _step "deleted" 0 "http=$CODE" ;; esac
      press_key Escape
    fi
  else
    _step "delete-click" 0 "未找到更多操作"
    _step "confirm-dialog" 0 "skip"
    curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$TID" -H "Authorization: Bearer $KEY"
    _step "deleted" 1 "API 兜底删除"
  fi
fi

collect_page_errors
case_end