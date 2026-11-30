# 10-triggers/03-enable-switch：启停开关与状态持久
# 前置：exe2e001 触发器（造数含 1 条停用；若已被前序用例启用则先自己造一条停用）
# 覆盖：开关切换、刷新后状态保持、复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "03-enable-switch" "触发器启停开关"

PREFIX="e2e-sw-$$"

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 自造一条「停用」触发器，保证有可切换目标
find_role_click button "新建触发器" >/dev/null 2>&1
sleep 2
snap >/dev/null
EREF=$(grep -E 'combobox "事件类型"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$EREF" ] && { cli click "@$EREF" >/dev/null 2>&1; sleep 1.1; find_role_click option "record_change" >/dev/null 2>&1; sleep 1.2; }
fill_by_label "集合或对象前缀" "$PREFIX*" >/dev/null 2>&1
# 关掉「启用」开关 → 建成即停用
snap >/dev/null
ESW=$(grep -E 'switch "启用"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$ESW" ]; then
  cli focus "@$ESW" >/dev/null 2>&1; sleep 0.3; press_key "Space"; sleep 0.6
fi
snap >/dev/null
find_role_click button "保存" >/dev/null 2>&1
CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$PREFIX" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "disabled-trigger-created" "$CREATED" "停用触发器未创建"

if [ "$CREATED" = "1" ]; then
  # 找到该行的开关并启用
  snap >/dev/null
  LINE=$(grep -nF "$PREFIX" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  SWREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  STATE_BEFORE=$(awk -v s="$LINE" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
  if [ -n "$SWREF" ]; then
    cli focus "@$SWREF" >/dev/null 2>&1
    sleep 0.3
    press_key "Space"
    sleep 2
    snap >/dev/null
    LINE2=$(grep -nF "$PREFIX" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    STATE_AFTER=$(awk -v s="$LINE2" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
    [ "$STATE_BEFORE" != "$STATE_AFTER" ] && _step "switch-toggled" 1 "$STATE_BEFORE → $STATE_AFTER" || _step "switch-toggled" 0 "开关未变化（$STATE_BEFORE）"
    shot "toggled"

    # 刷新后状态保持
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    LINE3=$(grep -nF "$PREFIX" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    STATE3=$(awk -v s="$LINE3" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
    [ "$STATE3" = "$STATE_AFTER" ] && _step "state-persisted" 1 "$STATE3" || _step "state-persisted" 0 "刷新后状态变化（$STATE_AFTER → $STATE3）"

    # 删除临时触发器（清理）
    LINE4=$(grep -nF "$PREFIX" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    DREF=$(awk -v s="$LINE4" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    if [ -n "$DREF" ]; then
      cli click "@$DREF" >/dev/null 2>&1
      sleep 1.6
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    fi
  else
    _step "switch-toggled" 0 "未找到开关"
    _step "state-persisted" 0 "skip"
  fi
fi
shot "final"

collect_page_errors
case_end