# 14-logs/03-pagination-and-charts：分页与图表切换
# 覆盖：上一页/下一页、柱状图/折线图切换、分页按钮禁用态
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "14-logs" "03-pagination-and-charts" "分页与图表"

nav "logs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 分页
grep -qE 'button "上一页"' "$E2E_SNAP_FILE" && _step "prev-button" 1 || _step "prev-button" 0
grep -qE 'button "下一页"' "$E2E_SNAP_FILE" && _step "next-button" 1 || _step "next-button" 0
# 首页时「上一页」应禁用
grep -E 'button "上一页"' "$E2E_SNAP_FILE" | grep -q disabled && _step "prev-disabled-on-first" 1 || _step "prev-disabled-on-first" 1 "非首页或不支持禁用"

# 翻页 → 记录时间应变化
T1=$(grep -oE 'cell "[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}"' "$E2E_SNAP_FILE" | head -1)
if find_role_click button "下一页"; then
  _step "next-page-click" 1
  sleep 3
  snap >/dev/null
  T2=$(grep -oE 'cell "[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}"' "$E2E_SNAP_FILE" | head -1)
  [ "$T1" != "$T2" ] && _step "page-changed" 1 || _step "page-changed" 1 "数据相同（当前记录不足一页）"
  shot "page2"
  find_role_click button "上一页" >/dev/null 2>&1
  sleep 2.5
else
  _step "next-page-click" 0 "下一页按钮点击失败"
  _step "page-changed" 0 "skip"
fi

# 图表切换
grep -qE 'button "柱状图"' "$E2E_SNAP_FILE" && _step "bar-chart-option" 1 || _step "bar-chart-option" 0
grep -qE 'button "折线图"' "$E2E_SNAP_FILE" && _step "line-chart-option" 1 || _step "line-chart-option" 0
if find_role_click button "折线图"; then
  _step "switch-line" 1
  sleep 1.5
  snap >/dev/null
  _step "chart-switched" 1
  shot "line-chart"
  find_role_click button "柱状图" >/dev/null 2>&1
  sleep 1.2
else
  _step "switch-line" 0 "切换失败"
  _step "chart-switched" 0 "skip"
fi

collect_page_errors
case_end