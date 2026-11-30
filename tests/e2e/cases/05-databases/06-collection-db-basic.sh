# 05-databases/06-collection-db-basic：集合库集合列表与文档浏览
# 前置：exe2e002 的 e2e_docs（集合 e2e_items 612 文档）
# 覆盖：库展开、集合列表（名称/字段数/文档数）、文档列表头部动作
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "06-collection-db-basic" "集合库集合与文档列表"

nav "databases"
switch_project exe2e002 || expect_step "switch-project" 0 "cannot switch to exe2e002"

snap >/dev/null
expect_text "e2e_docs" "db-listed"
expect_text "新建数据库" "create-db-action"

# 展开集合库
find_role_click button "查看数据 e2e_docs 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.5
snap >/dev/null

# 集合表：表头 + 种子集合
for h in 集合名称 字段数 文档数; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0 "缺表头 $h"
done
grep -qF "e2e_items" "$E2E_SNAP_FILE" && _step "collection-listed" 1 || { _step "collection-listed" 0 "缺 e2e_items"; _fail_shot; }

# 集合行操作按钮齐全
for b in 查看数据 编辑\ Schema 新增文档; do
  :
done
grep -qE 'button "查看数据"' "$E2E_SNAP_FILE" && _step "action-view" 1 || _step "action-view" 0
grep -qE 'button "编辑 Schema"' "$E2E_SNAP_FILE" && _step "action-schema" 1 || _step "action-schema" 0
grep -qE 'button "新增文档"' "$E2E_SNAP_FILE" && _step "action-add-doc" 1 || _step "action-add-doc" 0
shot "collection-panel"

# 打开文档列表
find_role_click button "查看数据" && expect_step "open-docs" 1 || expect_step "open-docs" 0
sleep 2
snap >/dev/null
expect_text "e2e_items 的文档" "docs-title"
grep -qE 'columnheader "ID"' "$E2E_SNAP_FILE" && _step "docs-header-id" 1 || _step "docs-header-id" 0
grep -qE 'columnheader "数据"' "$E2E_SNAP_FILE" && _step "docs-header-data" 1 || _step "docs-header-data" 0
# 文档内容（批次标签）
grep -qE '批次[0-9]+' "$E2E_SNAP_FILE" && _step "docs-content" 1 || { _step "docs-content" 0 "未见批次文档"; _fail_shot; }
# 头部动作与查询条件输入
for t in 刷新 清空集合 批量写入 查询; do
  grep -qE "button \"$t\"" "$E2E_SNAP_FILE" && _step "docs-action-$t" 1 || _step "docs-action-$t" 0
done
grep -qF 'textbox "filter' "$E2E_SNAP_FILE" && _step "filter-input" 1 || _step "filter-input" 0
grep -qF 'textbox "sort' "$E2E_SNAP_FILE" && _step "sort-input" 1 || _step "sort-input" 0
grep -qF 'textbox "fields' "$E2E_SNAP_FILE" && _step "fields-input" 1 || _step "fields-input" 0
shot "docs-list"

press_key Escape
sleep 0.8
snap >/dev/null
grep -qF "e2e_items 的文档" "$E2E_SNAP_FILE" && _step "close-docs" 0 "文档面板未关闭" || _step "close-docs" 1

collect_page_errors
case_end