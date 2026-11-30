# 06-data-browser/03-table-collection-view：SQL 表视图与集合视图切换
# 前置：exe2e001 的 e2e_main（表）；exe2e002 的 e2e_docs（集合）
# 覆盖：表数据源下的列与明细、切项目到集合库后的集合数据源
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "06-data-browser" "03-table-collection-view" "表格与集合视图"

nav "data"
switch_project exe2e001 || expect_step "switch-project" 0
snap >/dev/null

# 表视图：数据源为「customers 4 列」，明细表有列头与行
grep -qE 'combobox .*customers' "$E2E_SNAP_FILE" && _step "table-source" 1 || _step "table-source" 0
grep -qE 'columnheader "name"' "$E2E_SNAP_FILE" && _step "table-columns" 1 || _step "table-columns" 0
grep -qE 'heading "明细"' "$E2E_SNAP_FILE" && _step "detail-section" 1 || _step "detail-section" 0
grep -cE '^- cell|^  - cell' "$E2E_SNAP_FILE" | grep -qv '^0$' && _step "table-rows" 1 || _step "table-rows" 0
# BI 卡片
grep -qE 'heading "(记录趋势|city 占比|name Top 10)"' "$E2E_SNAP_FILE" && _step "bi-widgets" 1 || _step "bi-widgets" 0
shot "table-view"

# 切到集合库项目：数据源应变为集合
switch_project exe2e002 >/dev/null 2>&1
sleep 2.5
snap >/dev/null
if grep -qE 'combobox .*e2e_items' "$E2E_SNAP_FILE"; then
  _step "collection-source" 1
  # 集合视图的列来自 Schema
  grep -qE 'columnheader "(n|label|even)"' "$E2E_SNAP_FILE" && _step "collection-columns" 1 || _step "collection-columns" 0
  grep -qE 'batch|批次' "$E2E_SNAP_FILE" && _step "collection-rows" 1 || _step "collection-rows" 0
else
  _step "collection-source" 0 "集合数据源未出现"
  _step "collection-columns" 0 "skip"
  _step "collection-rows" 0 "skip"
fi
shot "collection-view"

switch_project exe2e001 >/dev/null 2>&1
collect_page_errors
case_end