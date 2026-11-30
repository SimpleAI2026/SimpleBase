# 12-sandboxes/04-pause-resume：暂停与恢复
# 前置：exe2e001 的 e2e-sandbox（运行中）
# 覆盖：暂停 → 状态变为 paused、恢复 → 状态回到 running，复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "12-sandboxes" "04-pause-resume" "沙盒暂停与恢复"

nav "sandboxes"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 确保先运行（若 paused）
RREF=$(row_button "e2e-sandbox" "恢复")
if [ -n "$RREF" ]; then
  cli click "@$RREF" >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  _step "resumed-first" 1
else
  _step "resumed-first" 1 "已在运行或无恢复按钮"
fi

# 暂停（运行中时才有「暂停」）
snap >/dev/null
PREF=$(row_button "e2e-sandbox" "暂停")
if [ -z "$PREF" ]; then
  _step "pause-action" 0 "无暂停按钮（当前状态可能非 running）"
  _step "paused-state" 0 "skip"
  _step "resume-action" 0 "skip"
  _step "running-state" 0 "skip"
else
  _step "pause-action" 1
  cli click "@$PREF" >/dev/null 2>&1
  sleep 3.5
  snap >/dev/null
  LINE=$(grep -nF "e2e-sandbox" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  ST=$(awk -v s="$LINE" 'NR>=s && NR<=s+4' "$E2E_SNAP_FILE" | grep -oE 'cell "(paused|running|stopped)"' | head -1 | grep -oE '(paused|running|stopped)')
  [ "$ST" = "paused" ] && _step "paused-state" 1 || _step "paused-state" 0 "状态=$ST"
  shot "paused"

  # 恢复
  snap >/dev/null
  R2=$(row_button "e2e-sandbox" "恢复")
  if [ -n "$R2" ]; then
    _step "resume-action" 1
    cli click "@$R2" >/dev/null 2>&1
    sleep 3.5
    snap >/dev/null
    LINE2=$(grep -nF "e2e-sandbox" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    ST2=$(awk -v s="$LINE2" 'NR>=s && NR<=s+4' "$E2E_SNAP_FILE" | grep -oE 'cell "(paused|running|stopped)"' | head -1 | grep -oE '(paused|running|stopped)')
    [ "$ST2" = "running" ] && _step "running-state" 1 || _step "running-state" 0 "状态=$ST2"
    shot "resumed"
  else
    _step "resume-action" 0 "暂停后无恢复按钮"
    _step "running-state" 0 "skip"
  fi
fi

collect_page_errors
case_end