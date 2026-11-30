# 05-databases/08-collection-schema-edit：集合 Schema 与访问规则编辑
# 前置：exe2e002 的 e2e_docs / e2e_items
# 覆盖：Schema 面板字段列表、添加字段、访问规则下拉（关闭/owner_read/owner_write）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "08-collection-schema-edit" "集合 Schema 编辑与访问规则"

nav "databases"
switch_project exe2e002 || expect_step "switch-project" 0

find_role_click button "查看数据 e2e_docs 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.5
find_role_click button "编辑 Schema" && expect_step "open-schema" 1 || expect_step "open-schema" 0
sleep 1.8
snap >/dev/null

expect_text "e2e_items 的 Schema" "schema-title"
grep -qE 'button "添加字段"' "$E2E_SNAP_FILE" && _step "add-field-action" 1 || _step "add-field-action" 0
grep -qE 'button "保存"' "$E2E_SNAP_FILE" && _step "save-action" 1 || _step "save-action" 0
grep -qE 'button "取消"' "$E2E_SNAP_FILE" && _step "cancel-action" 1 || _step "cancel-action" 0
grep -qE 'textbox "owner_id"' "$E2E_SNAP_FILE" && _step "builtin-field" 1 || _step "builtin-field" 0 "无内置 owner_id 字段"
grep -qE 'combobox .*(关闭|仅限制读|限制读写)' "$E2E_SNAP_FILE" && _step "access-rule-select" 1 || _step "access-rule-select" 0
shot "schema-panel"

# 点添加字段 → 字段行数增加（会展开一行完整字段编辑器）
BEFORE=$(grep -cE 'textbox' "$E2E_SNAP_FILE" || true)
find_role_click button "添加字段" >/dev/null 2>&1
sleep 1.5
snap >/dev/null
AFTER=$(grep -cE 'textbox' "$E2E_SNAP_FILE" || true)
[ "$AFTER" -gt "$BEFORE" ] && _step "add-field-worked" 1 || _step "add-field-worked" 0 "字段数未增加 ($BEFORE→$AFTER)"
grep -qE 'textbox "最小值"' "$E2E_SNAP_FILE" && _step "field-editor-expanded" 1 || _step "field-editor-expanded" 0
shot "field-added"

# 访问规则下拉：最后测（弹层打开可能关掉抽屉，不影响前面的断言）
snap >/dev/null
RULE_REF=$(grep -E 'combobox .*: (关闭|仅限制读|限制读写)' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$RULE_REF" ]; then
  cli click "@$RULE_REF" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
    _step "access-rules-open" 1
    for o in 关闭 仅限制读 限制读写; do
      grep -qF "option \"$o" "$E2E_SNAP_FILE" && _step "rule-$o" 1 || _step "rule-$o" 0
    done
  else
    _step "access-rules-open" 0 "下拉未展开 (ref=$RULE_REF)"
  fi
else
  _step "access-rules-open" 0 "未找到规则下拉"
fi
shot "access-rules"

collect_page_errors
case_end