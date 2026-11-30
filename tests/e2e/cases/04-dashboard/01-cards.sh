# 04-dashboard/01-cards：大盘四卡与刷新
# 覆盖：资源统计卡片（数据库/对象存储/云函数/定时任务/云助手）、刷新数据
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "04-dashboard" "01-cards" "大盘卡片与刷新"

nav "dashboard"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

for h in 资源类型 数量 说明; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "刷新数据"' "$E2E_SNAP_FILE" && _step "refresh-action" 1 || _step "refresh-action" 0
shot "dashboard"

# 资源行（种子数据：1 数据库 / 对象 / 1 云函数 / 4 定时任务 / 8 云助手）
for r in 数据库 对象存储 云函数 定时任务 云助手; do
  grep -qF "cell \"$r\"" "$E2E_SNAP_FILE" && _step "card-$r" 1 || _step "card-$r" 0
done
# 数量列应为数字
grep -cE 'cell "[0-9]+"' "$E2E_SNAP_FILE" | grep -qE '^[1-9]' && _step "counts-shown" 1 || _step "counts-shown" 0

# 刷新数据
if find_role_click button "刷新数据"; then
  sleep 2.5
  snap >/dev/null
  _step "refresh-works" 1
else
  _step "refresh-works" 0 "刷新失败"
fi
shot "refreshed"

collect_page_errors
case_end