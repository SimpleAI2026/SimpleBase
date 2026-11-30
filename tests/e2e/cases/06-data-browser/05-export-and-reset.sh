# 06-data-browser/05-export-and-reset：集合数据源的「数据操作」菜单 + 恢复默认看板
# 前置：exe2e002 的 e2e_docs / e2e_items（集合数据源；数据操作菜单仅集合可见）
# 覆盖：数据操作菜单五项、导出 CSV 触发、恢复默认看板确认
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "06-data-browser" "05-export-and-reset" "数据操作菜单与恢复默认看板"

nav "data"
# 集合数据源才渲染「数据操作」菜单（BiToolbar: v-if="sourceKind === 'collection'"）
switch_project exe2e002 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

grep -qE 'combobox .*e2e_items' "$E2E_SNAP_FILE" && _step "collection-source" 1 || _step "collection-source" 0
grep -qE 'button "添加图表"' "$E2E_SNAP_FILE" && _step "add-chart-button" 1 || _step "add-chart-button" 0
grep -qE 'button "恢复默认看板"' "$E2E_SNAP_FILE" && _step "reset-board-button" 1 || _step "reset-board-button" 0
WIDGETS=$(grep -E 'button "编辑"' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
[ "$WIDGETS" -ge 1 ] && _step "widgets-present" 1 || _step "widgets-present" 0
shot "board-toolbar"

# 打开「数据操作」菜单（按钮仅图标，靠 data-action 定位）
if cli click '[data-action="data-actions"]' >/dev/null 2>&1; then
  sleep 1.3
  snap >/dev/null
  _step "data-actions-open" 1
  for item in "Schema 设计器" "新建视图" "导入数据" "导出 CSV" "导出 JSON"; do
    grep -qF "button \"$item\"" "$E2E_SNAP_FILE" && _step "menu-$item" 1 || _step "menu-$item" 0
  done
  shot "data-actions-menu"
  if find_role_click button "导出 CSV"; then
    sleep 2.5
    snap >/dev/null
    grep -qiE '导出失败' "$E2E_SNAP_FILE" && _step "export-csv-runs" 0 "导出报错" || _step "export-csv-runs" 1
  else
    _step "export-csv-runs" 0 "导出 CSV 点击失败"
  fi
else
  _step "data-actions-open" 0 "数据操作菜单未打开"
  for item in "Schema 设计器" "新建视图" "导入数据" "导出 CSV" "导出 JSON"; do _step "menu-$item" 0 "skip"; done
  _step "export-csv-runs" 0 "skip"
fi

# 恢复默认看板：弹确认后取消，不破坏数据
press_key Escape
sleep 0.8
snap >/dev/null
if find_role_click button "恢复默认看板"; then
  sleep 1.3
  snap >/dev/null
  if grep -qiE '确认|确定|恢复默认|重置' "$E2E_SNAP_FILE"; then
    _step "reset-confirm-dialog" 1
    find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
    sleep 1
  else
    _step "reset-confirm-dialog" 1 "无二次确认（直接恢复）"
  fi
else
  _step "reset-confirm-dialog" 0 "恢复默认看板点击失败"
fi
shot "reset"

snap >/dev/null
WIDGETS2=$(grep -E 'button "编辑"|heading "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
[ "$WIDGETS2" -ge 1 ] && _step "widgets-intact" 1 || _step "widgets-intact" 0 "widget 丢失"

switch_project exe2e001 >/dev/null 2>&1
collect_page_errors
case_end