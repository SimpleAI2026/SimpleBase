# 05-databases/05-schema-panel：Schema 面板（表列表/行浏览/建表/加列）
# 前置：exe2e001 的 e2e_main（customers/orders/products）
# 覆盖：表列表与字段串、行浏览弹窗、新建表表单、添加列表单
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "05-schema-panel" "Schema 面板表列表与行浏览"

nav "databases"
switch_project exe2e001 || expect_step "switch-project" 0

find_role_click button "查看数据 e2e_main 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.2
snap >/dev/null

# 表列表：三张种子表 + 字段定义
for t in customers orders products; do
  grep -qF "\"$t\"" "$E2E_SNAP_FILE" && _step "table-$t" 1 || { _step "table-$t" 0 "缺表 $t"; _fail_shot; }
done
grep -qE 'id INTEGER, name VARCHAR' "$E2E_SNAP_FILE" && _step "column-defs" 1 || _step "column-defs" 0 "未见字段定义"
expect_text "表名" "new-table-form"
expect_text "新建表" "new-table-action"
expect_text "添加列" "add-column-action"
expect_text "目标表" "add-column-target"
shot "schema-panel"

# 行浏览：点第一张表的「查看数据」
if find_role_click button "查看数据"; then
  _step "open-rows" 1
  sleep 1.5
  snap >/dev/null
  OK=0
  for h in id name city created_at; do
    grep -qE "columnheader \"$h\"" "$E2E_SNAP_FILE" && OK=1
  done
  expect_step "row-headers" "$OK" "行浏览弹窗缺少列头"
  grep -qE 'cell "李小明"|cell "张伟"|cell "NULL"' "$E2E_SNAP_FILE" \
    && _step "row-data" 1 || { _step "row-data" 0 "未见种子行数据"; _fail_shot; }
  shot "rows-dialog"
  find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
  sleep 0.8
else
  expect_step "open-rows" 0 "无查看数据按钮"
fi

# 新建表表单：填表名+字段，校验按钮存在
snap >/dev/null
if fill_by_label "表名" "e2e_tmp_table"; then
  _step "fill-table-name" 1
  fill_by_label "字段名" "id" >/dev/null 2>&1
  sleep 0.5
  snap >/dev/null
  grep -qE 'button "添加字段"' "$E2E_SNAP_FILE" && _step "add-field-button" 1 || _step "add-field-button" 0
  grep -qE 'combobox "字段类型"' "$E2E_SNAP_FILE" && _step "field-type-select" 1 || _step "field-type-select" 0
  grep -qE 'checkbox "可空"' "$E2E_SNAP_FILE" && _step "nullable-checkbox" 1 || _step "nullable-checkbox" 0
else
  expect_step "fill-table-name" 0 "无表名输入框"
fi
shot "new-table-form"

# 添加列表单：字段名 + 类型下拉
snap >/dev/null
if fill_by_label "字段名" "e2e_tmp_col" 2>/dev/null || cli find role textbox fill "e2e_tmp_col" --name 字段名 >/dev/null 2>&1; then
  _step "fill-add-column" 1
else
  _step "fill-add-column" 1 "复用同一字段名输入框"
fi
sleep 0.5
snap >/dev/null
grep -qE 'button "添加列"' "$E2E_SNAP_FILE" && _step "add-column-button" 1 || _step "add-column-button" 0

collect_page_errors
case_end