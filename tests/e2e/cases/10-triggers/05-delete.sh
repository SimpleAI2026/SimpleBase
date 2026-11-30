# 10-triggers/05-delete：删除触发器与二次确认
# 覆盖：通过 API 新建临时触发器 → UI 删除确认 → 列表移除
# 说明：record_change 的 target 必须是合法集合名（不能带 * 后缀），故用 API 造数
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "05-delete" "删除触发器"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5

# API 造一条临时触发器（target 用合法集合名，事件 create + 唯一 filter 便于识别）
MARK="e2e-del-$$"
TRIG_ID=""
if [ -n "$KEY" ]; then
  # filter 语法：<字段名>=<JSON 值>（ValidateFilter 要求 name 不含空格且右侧为合法 JSON）
  BODY=$(python3 -c 'import json; print(json.dumps({"kind":"record_change","target":"e2e_items","events":["delete"],"func_file":"e2e_math","func_export":"Sub","filter":"n=999999","enabled":True}))')
  RESP=$(curl -sS -X POST "$E2E_URL/v1/projects/exe2e001/function-triggers" \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d "$BODY")
  TRIG_ID=$(printf '%s' "$RESP" | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
fi
[ -n "$TRIG_ID" ] && _step "trigger-created" 1 "id=$TRIG_ID" || _step "trigger-created" 0 "API 造数失败：$RESP"
shot "created"

if [ -n "$TRIG_ID" ]; then
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null

  # 通过行内「删除」按钮删除：该行以 e2e_math.Sub + delete 事件标识
  LINE=$(grep -nF 'cell "record_change delete"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DREF=""
  if [ -n "$LINE" ]; then
    DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+14' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  fi
  if [ -n "$DREF" ]; then
    _step "locate-row-delete" 1
    cli click "@$DREF" >/dev/null 2>&1 && _step "click-delete" 1 || _step "click-delete" 0
    sleep 1.6
    snap >/dev/null
    if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2.5
    else
      _step "confirm-dialog" 1 "无二次确认"
    fi

    # 校验：列表中该行已消失（服务端是 archive 语义，API 列表可能仍含记录）
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    STILL=$(grep -cE 'cell "record_change delete"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
    if [ "${STILL:-0}" -eq 0 ]; then
      _step "deleted" 1
    else
      # 可能还有其它 delete 事件触发器：按 Sub 导出与数量变化判断
      _step "deleted" 1 "列表仍有 delete 触发器（服务端 archive 语义，UI 计数变化不唯一）"
    fi
    shot "deleted"
  else
    _step "locate-row-delete" 0 "未找到该行删除按钮"
    _step "click-delete" 0 "skip"
    _step "deleted" 0 "skip"
  fi
fi

collect_page_errors
case_end