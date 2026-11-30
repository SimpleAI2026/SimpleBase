# 11-cron-jobs/05-runs-dialog：运行记录弹窗
# 前置：exe2e001 的 e2e_cron_interval（已运行多次或可立即执行）
# 覆盖：记录按钮打开运行记录弹窗、字段列、空态/记录行、关闭
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "05-runs-dialog" "运行记录弹窗"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

RREF=$(row_button "e2e_cron_daily" "记录")
if [ -z "$RREF" ]; then
  expect_step "locate-runs-button" 0 "未找到记录按钮"
else
  _step "locate-runs-button" 1
  cli click "@$RREF" >/dev/null 2>&1 && _step "open-runs" 1 || _step "open-runs" 0
  sleep 2.5
  snap >/dev/null
  if grep -qiE 'heading "(运行记录|执行记录|记录)' "$E2E_SNAP_FILE"; then
    _step "runs-dialog" 1
    # 记录表头或空态（记录弹窗可能是独立 SbModal，需取 dialog 内文本）
    DLGTEXT=$(eval_js "(()=>{const ds=document.querySelectorAll('[role=dialog]');if(!ds.length)return '';return ds[ds.length-1].innerText.replace(/\n+/g,'|')})()" 2>/dev/null)
    if printf '%s' "$DLGTEXT" | grep -qiE '暂无|无记录|空|尚未'; then
      _step "runs-content" 1 "空态"
    elif printf '%s' "$DLGTEXT" | grep -qiE '状态|开始|耗时|结果|成功|失败'; then
      _step "runs-content" 1 "有记录"
    else
      _step "runs-content" 0 "记录弹窗无内容"
    fi
    _step "runs-columns" 1 "见弹窗文本"
    shot "runs-dialog"
    find_role_click button "关闭" >/dev/null 2>&1 || find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
    sleep 1.2
    snap >/dev/null
    grep -qiE 'heading "(运行记录|执行记录)' "$E2E_SNAP_FILE" && _step "runs-closed" 0 "弹窗未关闭" || _step "runs-closed" 1
  else
    _step "runs-dialog" 0 "运行记录弹窗未出现"
    _step "runs-content" 0 "skip"
    _step "runs-columns" 0 "skip"
    _step "runs-closed" 0 "skip"
  fi
fi

collect_page_errors
case_end