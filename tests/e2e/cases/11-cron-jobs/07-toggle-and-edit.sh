# 11-cron-jobs/07-toggle-and-edit：启停开关与编辑任务
# 前置：exe2e001 的 e2e_cron_daily
# 覆盖：开关切换与状态持久、编辑弹窗预填、改名保存、复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "07-toggle-and-edit" "启停与编辑定时任务"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 开关切换
SW=$(row_switch "e2e_cron_daily")
BEFORE=""
LINE=$(grep -nF "e2e_cron_daily" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
[ -n "$LINE" ] && BEFORE=$(awk -v s="$LINE" 'NR>=s && NR<=s+16' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
if [ -z "$SW" ]; then
  _step "locate-switch" 0 "未找到启停开关"
else
  _step "locate-switch" 1
  cli focus "@$SW" >/dev/null 2>&1
  sleep 0.3
  press_key "Space"
  sleep 2
  snap >/dev/null
  LINE2=$(grep -nF "e2e_cron_daily" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  AFTER=$(awk -v s="$LINE2" 'NR>=s && NR<=s+16' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
  [ "$BEFORE" != "$AFTER" ] && _step "toggle-works" 1 "$BEFORE → $AFTER" || _step "toggle-works" 0 "开关未变（$BEFORE）"
  shot "toggled"

  # 刷新保持
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  LINE3=$(grep -nF "e2e_cron_daily" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  S3=$(awk -v s="$LINE3" 'NR>=s && NR<=s+16' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
  [ "$S3" = "$AFTER" ] && _step "state-persisted" 1 "$S3" || _step "state-persisted" 0 "$AFTER → $S3"

  # 复原
  SW2=$(row_switch "e2e_cron_daily")
  [ -n "$SW2" ] && { cli focus "@$SW2" >/dev/null 2>&1; sleep 0.3; press_key "Space"; sleep 1.5; }
fi

# 编辑
snap >/dev/null
EREF=$(row_button "e2e_cron_daily" "编辑")
if [ -z "$EREF" ]; then
  _step "open-edit" 0 "未找到编辑按钮"
else
  cli click "@$EREF" >/dev/null 2>&1 && _step "open-edit" 1 || _step "open-edit" 0
  sleep 2.5
  snap >/dev/null
  if grep -qiE 'heading "(编辑定时任务|编辑任务)"' "$E2E_SNAP_FILE"; then
    _step "edit-dialog" 1
    # 表单应预填任务名
    grep -F 'textbox "任务名"' "$E2E_SNAP_FILE" | grep -q 'e2e_cron_daily' && _step "prefilled-name" 1 || _step "prefilled-name" 0
    # 改描述后保存
    fill_by_label "描述" "e2e 编辑于 $$" >/dev/null 2>&1
    sleep 0.5
    find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "保存" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qE 'heading "(编辑定时任务|编辑任务)"' "$E2E_SNAP_FILE" && _step "edit-saved" 0 "弹窗未关闭（保存失败）" || _step "edit-saved" 1
    shot "edited"
  else
    _step "edit-dialog" 0 "编辑弹窗未出现"
    _step "prefilled-name" 0 "skip"
    _step "edit-saved" 0 "skip"
  fi
fi

collect_page_errors
case_end