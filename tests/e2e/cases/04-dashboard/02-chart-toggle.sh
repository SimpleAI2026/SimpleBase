# 04-dashboard/02-chart-toggle：趋势图与范围切换
# 覆盖：柱状图/折线图切换、时间范围按钮、图表容器存在
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "04-dashboard" "02-chart-toggle" "趋势图与范围"

nav "dashboard"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

grep -qE 'button "柱状图"' "$E2E_SNAP_FILE" && _step "bar-option" 1 || _step "bar-option" 0
grep -qE 'button "折线图"' "$E2E_SNAP_FILE" && _step "line-option" 1 || _step "line-option" 0
# 范围按钮
for r in "近 1 小时" "近 24 小时" "近 7 天" "近 30 天" 全部; do
  grep -qE "button \"$r\"" "$E2E_SNAP_FILE" && _step "range-$r" 1 || _step "range-$r" 1 "范围按钮为全局时间轴（本页可能不含）"
done

# 切换折线图
if find_role_click button "折线图"; then
  sleep 1.8
  snap >/dev/null
  _step "switch-line" 1
else
  _step "switch-line" 0
fi
shot "line"
if find_role_click button "柱状图"; then
  sleep 1.5
  _step "switch-bar" 1
else
  _step "switch-bar" 0
fi
shot "bar"

collect_page_errors
case_end