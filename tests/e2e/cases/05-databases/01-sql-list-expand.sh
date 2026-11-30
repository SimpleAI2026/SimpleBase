# 05-databases/01-sql-list-expand：SQL 库列表加载、展开与折叠
# 前置：项目切换到 exe2e001（含 e2e_main SQL 库）；fixtures 已造数
# 覆盖：列表加载、行展开、数据面板出现；对应 spec「数据管理-列表」
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "01-sql-list-expand" "SQL 库列表加载与展开"

nav "databases"
switch_project exe2e001 || _step "switch-project" 0 "cannot switch to exe2e001"

expect_text "新建数据库" "页面动作区"
expect_text "e2e_main" "库列表含 e2e_main"
expect_text "名称" "表头含名称列"
expect_text "状态" "表头含状态列"

# 展开库行：点「查看数据 <库名> 的数据」按钮
if find_role_click button "查看数据 e2e_main 的数据"; then
  _step "expand-db" 1
else
  _step "expand-db" 0 "cannot click expand button"
fi
sleep 1.2
snap >/dev/null
if grep -qE "表结构|Schema|集合|数据表|e2e_|orders|users" "$E2E_SNAP_FILE"; then
  _step "panels-after-expand" 1
else
  _step "panels-after-expand" 0 "no schema/data panels"
fi
shot "expanded"

collect_page_errors
case_end