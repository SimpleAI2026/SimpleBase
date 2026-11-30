# 05-databases/09-collection-import-csv：新建集合 + 批量写入/CSV 导入入口
# 前置：exe2e002 的 e2e_docs
# 覆盖：新建集合弹窗校验与创建、集合出现在列表、文档面板批量写入入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "09-collection-import-csv" "新建集合与批量导入入口"

COL="e2e_tmpcol_$$"

nav "databases"
switch_project exe2e002 || expect_step "switch-project" 0

find_role_click button "查看数据 e2e_docs 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.5
find_role_click button "新建集合" && expect_step "open-new-collection" 1 || expect_step "open-new-collection" 0
sleep 1
snap >/dev/null
expect_text "新建集合" "dialog-title"
grep -qE 'textbox "集合名称"' "$E2E_SNAP_FILE" && _step "name-field" 1 || _step "name-field" 0
grep -E 'button "确定"' "$E2E_SNAP_FILE" | grep -q disabled && _step "submit-disabled-empty" 1 || _step "submit-disabled-empty" 0
shot "new-collection-dialog"

# 填名称并创建
fill_by_label "集合名称" "$COL" && expect_step "fill-name" 1 || expect_step "fill-name" 0
sleep 0.5
snap >/dev/null
grep -E 'button "确定"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "submit-enabled" 1 || _step "submit-enabled" 0
find_role_click button "确定" && expect_step "submit" 1 || expect_step "submit" 0

# 集合出现在列表
FOUND=0
for i in 1 2 3 4 5 6; do
  sleep 1
  snap >/dev/null
  grep -qF "$COL" "$E2E_SNAP_FILE" && { FOUND=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "collection-created" "$FOUND" "新集合未出现在列表"
shot "collection-created"

# 打开该集合的文档面板，验证批量写入入口（CSV/JSON 导入）
if [ "$FOUND" = "1" ]; then
  snap >/dev/null
  LINE=$(grep -nF "$COL" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  VIEWREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+6' "$E2E_SNAP_FILE" | grep -E 'button "查看数据"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$VIEWREF" ]; then
    cli click "@$VIEWREF" >/dev/null 2>&1 && expect_step "open-docs" 1 || expect_step "open-docs" 0
    sleep 2
    snap >/dev/null
    grep -qF "$COL 的文档" "$E2E_SNAP_FILE" && _step "docs-title" 1 || _step "docs-title" 0
    grep -qE 'button "批量写入"' "$E2E_SNAP_FILE" && _step "batch-import-action" 1 || _step "batch-import-action" 0
    grep -qE 'button "新增文档"' "$E2E_SNAP_FILE" && _step "single-add-action" 1 || _step "single-add-action" 0
    # 批量写入弹窗（JSON 数组导入）
    if find_role_click button "批量写入"; then
      sleep 1
      snap >/dev/null
      grep -qiE '批量|JSON|文档' "$E2E_SNAP_FILE" && _step "batch-dialog" 1 || _step "batch-dialog" 0
      shot "batch-dialog"
      press_key Escape
      sleep 0.6
    else
      _step "batch-dialog" 0 "批量写入按钮点击失败"
    fi
  else
    expect_step "open-docs" 0 "未找到查看数据按钮"
  fi
fi

collect_page_errors
case_end