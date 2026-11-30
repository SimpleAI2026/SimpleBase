# 06-data-browser/01-datasource-switch：数据源切换与列结构联动
# 前置：exe2e001 的 e2e_main（customers/orders/products）
# 覆盖：默认数据源、切换到 orders、列头随数据源变化
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "06-data-browser" "01-datasource-switch" "数据源切换"

nav "data"
switch_project exe2e001 || expect_step "switch-project" 0

snap >/dev/null
# 默认数据源应为 customers（4 列）
grep -qE 'combobox .*customers' "$E2E_SNAP_FILE" && _step "default-datasource" 1 || _step "default-datasource" 0 "默认数据源非 customers"
grep -qE 'columnheader "id"' "$E2E_SNAP_FILE" && _step "customers-columns" 1 || _step "customers-columns" 0
shot "default-source"

# 打开数据源下拉
cli find role combobox click >/dev/null 2>&1 && _step "open-datasource" 1 || _step "open-datasource" 0
sleep 1
snap >/dev/null
for t in customers orders products; do
  grep -qE "option \"$t" "$E2E_SNAP_FILE" && _step "option-$t" 1 || _step "option-$t" 0
done
shot "datasource-options"

# 切到 orders：列头应变为 amount/status 等
find_role_click option "orders" >/dev/null 2>&1 || find_role_click text "orders" >/dev/null 2>&1
sleep 2.5
snap >/dev/null
if grep -qE 'combobox .*orders' "$E2E_SNAP_FILE"; then
  _step "switched-to-orders" 1
  grep -qE 'columnheader "amount"' "$E2E_SNAP_FILE" && _step "orders-columns" 1 || _step "orders-columns" 0 "orders 列头未出现"
  grep -qE 'columnheader "id"' "$E2E_SNAP_FILE" && _step "orders-col-id" 1 || _step "orders-col-id" 0
else
  _step "switched-to-orders" 0 "数据源未切换"
  _step "orders-columns" 0 "skip"
  _step "orders-col-id" 0 "skip"
fi
shot "orders-selected"

# 切回 customers
cli find role combobox click >/dev/null 2>&1
sleep 1
find_role_click option "customers" >/dev/null 2>&1 || find_role_click text "customers" >/dev/null 2>&1
sleep 2.5
snap >/dev/null
grep -qE 'combobox .*customers' "$E2E_SNAP_FILE" && _step "switch-back" 1 || _step "switch-back" 0

collect_page_errors
case_end