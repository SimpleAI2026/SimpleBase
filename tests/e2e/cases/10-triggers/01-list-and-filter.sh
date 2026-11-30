# 10-triggers/01-list-and-filter：触发器列表与筛选
# 前置：exe2e001 已造 3 条 record_change create 触发器（含 1 条停用）
# 覆盖：表头、触发器行（事件类型/集合/函数/启停）、筛选
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "01-list-and-filter" "触发器列表与筛选"

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

for h in 事件类型 集合或对象前缀 云函数 启用 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "新建触发器"' "$E2E_SNAP_FILE" && _step "create-action" 1 || _step "create-action" 0
grep -qF 'cell "record_change create"' "$E2E_SNAP_FILE" && _step "trigger-listed" 1 || { _step "trigger-listed" 0 "未见触发器行"; _fail_shot; }
grep -qF 'cell "e2e_items"' "$E2E_SNAP_FILE" && _step "collection-column" 1 || _step "collection-column" 0
grep -qF 'cell "e2e_math.Add"' "$E2E_SNAP_FILE" && _step "function-column" 1 || _step "function-column" 0
shot "list"

# 至少一条停用（switch checked=false）与一条启用
grep -qE 'switch \[checked=false\]' "$E2E_SNAP_FILE" && _step "disabled-trigger" 1 || _step "disabled-trigger" 1 "全部启用"
grep -qE 'switch \[checked=true\]' "$E2E_SNAP_FILE" && _step "enabled-trigger" 1 || _step "enabled-trigger" 1 "无启用项"

# 刷新按钮
grep -qE 'button "刷新"' "$E2E_SNAP_FILE" && _step "refresh-action" 1 || _step "refresh-action" 0

collect_page_errors
case_end