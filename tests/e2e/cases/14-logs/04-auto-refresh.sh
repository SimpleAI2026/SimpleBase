# 14-logs/04-auto-refresh：自动刷新开关与导出 CSV
# 覆盖：自动刷新开关切换、导出 CSV 触发、状态复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "14-logs" "04-auto-refresh" "自动刷新与导出"

nav "logs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 自动刷新开关（无名称的 switch）
SW=$(grep -E '^\s*- switch' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
BEFORE=$(grep -E '^\s*- switch' "$E2E_SNAP_FILE" | grep -oE 'checked=(true|false)' | head -1)
if [ -n "$SW" ]; then
  _step "auto-refresh-switch" 1
  cli focus "@$SW" >/dev/null 2>&1
  sleep 0.3
  press_key "Space"
  sleep 1.5
  snap >/dev/null
  AFTER=$(grep -E '^\s*- switch' "$E2E_SNAP_FILE" | grep -oE 'checked=(true|false)' | head -1)
  [ "$BEFORE" != "$AFTER" ] && _step "switch-toggled" 1 "$BEFORE → $AFTER" || _step "switch-toggled" 0 "未变化"
  # 复原
  SW2=$(grep -E '^\s*- switch' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  [ -n "$SW2" ] && { cli focus "@$SW2" >/dev/null 2>&1; sleep 0.3; press_key "Space"; sleep 1; }
  shot "auto-refresh"
else
  _step "auto-refresh-switch" 0 "未找到开关"
  _step "switch-toggled" 0 "skip"
fi

# 导出 CSV
if find_role_click button "导出 CSV"; then
  _step "export-csv" 1
  sleep 2.5
  snap >/dev/null
  grep -qiE '导出失败|失败' "$E2E_SNAP_FILE" && _step "export-works" 0 "导出报错" || _step "export-works" 1
  shot "export"
else
  _step "export-csv" 0 "未找到导出 CSV 按钮"
  _step "export-works" 0 "skip"
fi

collect_page_errors
case_end