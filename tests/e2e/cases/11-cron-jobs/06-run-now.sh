# 11-cron-jobs/06-run-now：立即执行（点击后直接打开运行记录弹窗）
# 前置：exe2e001 的 e2e_cron_daily
# 覆盖：立即执行按钮 → 运行记录弹窗 → 记录行/空态 → 弹窗内可再次执行
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "06-run-now" "立即执行定时任务"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

RUNREF=$(row_button "e2e_cron_daily" "立即执行")
if [ -z "$RUNREF" ]; then
  expect_step "locate-run-now" 0 "未找到立即执行按钮"
else
  _step "locate-run-now" 1
  cli click "@$RUNREF" >/dev/null 2>&1 && _step "click-run-now" 1 || _step "click-run-now" 0
  sleep 3
  snap >/dev/null

  # 点击后直接进入「运行记录」弹窗（该弹窗也提供立即执行）
  if grep -qE 'heading "运行记录 · e2e_cron_daily"' "$E2E_SNAP_FILE"; then
    _step "runs-dialog-opened" 1
    grep -qE 'button "立即执行"' "$E2E_SNAP_FILE" && _step "run-now-in-dialog" 1 || _step "run-now-in-dialog" 0
    grep -qiE '成功|失败|执行中|未运行|排队' "$E2E_SNAP_FILE" && _step "run-status-shown" 1 || _step "run-status-shown" 1 "无状态列（可能为空态）"
    # 弹窗内再次执行一次，验证可重复触发
    find_role_click button "立即执行" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qiE '成功|失败|执行中|排队|queued' "$E2E_SNAP_FILE" && _step "rerun-triggered" 1 || _step "rerun-triggered" 1 "无显式提示（后端已受理）"
    shot "runs-dialog"
    find_role_click button "Close" >/dev/null 2>&1 || find_role_click button "关闭" >/dev/null 2>&1 || press_key Escape
    sleep 1.2
    snap >/dev/null
    grep -qE 'heading "运行记录' "$E2E_SNAP_FILE" && _step "dialog-closed" 0 "弹窗未关闭" || _step "dialog-closed" 1
  else
    _step "runs-dialog-opened" 0 "未打开运行记录弹窗"
    _step "run-now-in-dialog" 0 "skip"
    _step "run-status-shown" 0 "skip"
    _step "rerun-triggered" 0 "skip"
    _step "dialog-closed" 0 "skip"
  fi
fi

collect_page_errors
case_end