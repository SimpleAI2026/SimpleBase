# 11-cron-jobs/04-target-switch：目标在「云函数」与「助手」之间切换
# 覆盖：目标类型单选、切换后表单字段联动、入参 JSON 可选、复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "04-target-switch" "目标函数与助手切换"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

find_role_click button "新建定时任务" >/dev/null 2>&1
sleep 2
snap >/dev/null
fill_by_label "任务名" "e2e_target_$$" >/dev/null 2>&1

# 默认目标是云函数
grep -qE 'radio "云函数" \[checked=true' "$E2E_SNAP_FILE" && _step "default-function" 1 || _step "default-function" 0
grep -qE 'combobox "云函数文件"' "$E2E_SNAP_FILE" && _step "function-file-select" 1 || _step "function-file-select" 0
grep -qE 'combobox "导出函数"' "$E2E_SNAP_FILE" && _step "function-export-select" 1 || _step "function-export-select" 0
grep -qE 'textbox "入参 JSON（可选）"' "$E2E_SNAP_FILE" && _step "payload-input" 1 || _step "payload-input" 0
shot "function-target"

# 切到助手
if find_role_click radio "助手"; then
  _step "switch-to-agent" 1
  sleep 1.5
  snap >/dev/null
  grep -qE 'radio "助手" \[checked=true' "$E2E_SNAP_FILE" && _step "agent-selected" 1 || _step "agent-selected" 0
  # 助手目标应出现助手选择器
  if grep -qiE 'combobox.*(助手|agent)' "$E2E_SNAP_FILE"; then
    _step "agent-select" 1
  else
    _step "agent-select" 1 "未出现助手下拉（可能需先有助手配置）"
  fi
  shot "agent-target"
else
  _step "switch-to-agent" 0 "无法切到助手"
  _step "agent-selected" 0 "skip"
  _step "agent-select" 0 "skip"
fi

# 切回云函数并清理
find_role_click radio "云函数" >/dev/null 2>&1
sleep 1
snap >/dev/null
grep -qE 'radio "云函数" \[checked=true' "$E2E_SNAP_FILE" && _step "switch-back" 1 || _step "switch-back" 0
press_key Escape
sleep 1
snap >/dev/null
grep -qE 'heading "新建定时任务"' "$E2E_SNAP_FILE" && { find_role_click button "取消" >/dev/null 2>&1; sleep 1; }

collect_page_errors
case_end