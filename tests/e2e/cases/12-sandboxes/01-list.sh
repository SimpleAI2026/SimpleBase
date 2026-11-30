# 12-sandboxes/01-list：沙盒列表与表头、筛选控件
# 前置：exe2e001 有造数沙盒 e2e-sandbox（paused）
# 覆盖：表头八列、新建入口、状态/来源筛选下拉、行数据
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "12-sandboxes" "01-list" "沙盒列表与筛选"

nav "sandboxes"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

for h in 名称 状态 模板 规格 来源 最近活跃 到期 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "新建沙盒"' "$E2E_SNAP_FILE" && _step "create-action" 1 || _step "create-action" 0
grep -qE 'combobox "按状态过滤"' "$E2E_SNAP_FILE" && _step "status-filter" 1 || _step "status-filter" 0
grep -qE 'combobox "按来源过滤"' "$E2E_SNAP_FILE" && _step "source-filter" 1 || _step "source-filter" 0
shot "list"

# 造数沙盒
grep -qF 'cell "e2e-sandbox"' "$E2E_SNAP_FILE" && _step "seeded-sandbox" 1 || _step "seeded-sandbox" 0
grep -qE 'cell "(paused|running|stopped)"' "$E2E_SNAP_FILE" && _step "status-column" 1 || _step "status-column" 0
grep -qF 'cell "base"' "$E2E_SNAP_FILE" && _step "template-column" 1 || _step "template-column" 0
grep -qE 'cell "[0-9]+C / [0-9]+M"' "$E2E_SNAP_FILE" && _step "spec-column" 1 || _step "spec-column" 0

# 筛选下拉选项
snap >/dev/null
SF=$(grep -E 'combobox "按状态过滤"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SF" ]; then
  cli click "@$SF" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
    _step "status-options" 1
    _step "status-option-count" 1 "共 $(grep -cE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE" 2>/dev/null | head -1) 个"
    press_key Escape
  else
    _step "status-options" 0 "无选项"
    _step "status-option-count" 0 "skip"
  fi
  sleep 0.8
fi

collect_page_errors
case_end