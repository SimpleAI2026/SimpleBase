# 11-cron-jobs/01-list：定时任务列表（名称/调度/目标/状态/启用）
# 前置：exe2e001 已造 4 条定时任务（cron/interval/once/禁用）
# 覆盖：表头、三种调度文案、启停状态、行内动作按钮
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "01-list" "定时任务列表"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

for h in 名称 调度 目标 状态 启用 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "新建定时任务"' "$E2E_SNAP_FILE" && _step "create-action" 1 || _step "create-action" 0
shot "list"

# 种子任务
grep -qF 'e2e_cron_daily' "$E2E_SNAP_FILE" && _step "cron-daily" 1 || _step "cron-daily" 0
grep -qF 'e2e_cron_interval' "$E2E_SNAP_FILE" && _step "cron-interval" 1 || _step "cron-interval" 0
grep -qF 'e2e_cron_once_past' "$E2E_SNAP_FILE" && _step "cron-once" 1 || _step "cron-once" 0

# 调度文案：定时执行 / 固定间隔 / 一次性
grep -qF "定时执行" "$E2E_SNAP_FILE" && _step "schedule-cron-label" 1 || _step "schedule-cron-label" 0
grep -qF "固定间隔" "$E2E_SNAP_FILE" && _step "schedule-interval-label" 1 || _step "schedule-interval-label" 0
grep -qF "一次性" "$E2E_SNAP_FILE" && _step "schedule-once-label" 1 || _step "schedule-once-label" 0

# 目标与状态
grep -qF 'cell "e2e_math.Add"' "$E2E_SNAP_FILE" && _step "target-function" 1 || _step "target-function" 0
grep -qF "未运行" "$E2E_SNAP_FILE" && _step "status-column" 1 || _step "status-column" 0

# 行内动作：立即执行 / 记录 / 编辑 / 删除
for b in 立即执行 记录 编辑 删除; do
  grep -qE "button \"$b\"" "$E2E_SNAP_FILE" && _step "action-$b" 1 || _step "action-$b" 0
done

collect_page_errors
case_end