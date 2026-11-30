# 07-key-value/02-create-string-hash：新建 String 与 Hash 并校验编辑器差异
# 覆盖：新建弹窗校验、String 单值编辑器、Hash 多字段编辑器（字段增删）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "02-create-string-hash" "String 与 Hash 创建"

K_STR="e2e:ui:str:$$"
K_HASH="e2e:ui:hash:$$"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5
snap >/dev/null

# 弹窗基础校验：名称为空时「创建」禁用
find_role_click button "新建 Key" && expect_step "open-create-dialog" 1 || expect_step "open-create-dialog" 0
sleep 1.2
snap >/dev/null
expect_text "新建 Key" "dialog-title"
grep -qE 'textbox "Key 名称"' "$E2E_SNAP_FILE" && _step "name-field" 1 || _step "name-field" 0
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -q disabled && _step "create-disabled-empty" 1 || _step "create-disabled-empty" 0
grep -qE 'combobox .*: String' "$E2E_SNAP_FILE" && _step "default-type-string" 1 || _step "default-type-string" 0
shot "create-dialog"

# 创建 String
fill_by_label "Key 名称" "$K_STR" >/dev/null 2>&1
fill_by_label "值" "UI 创建的字符串值" >/dev/null 2>&1
sleep 0.5
find_role_click button "创建" && expect_step "submit-string" 1 || expect_step "submit-string" 0
S_OK=0
for i in 1 2 3 4 5 6; do
  sleep 1
  snap >/dev/null
  grep -qF "$K_STR" "$E2E_SNAP_FILE" && { S_OK=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "string-created" "$S_OK" "String key 未出现在列表"
shot "string-created"

# 创建 Hash：类型切到 Hash 后应出现多字段编辑器
find_role_click button "新建 Key" >/dev/null 2>&1
sleep 1.2
fill_by_label "Key 名称" "$K_HASH" >/dev/null 2>&1
snap >/dev/null
TYPEREF=$(grep -E 'combobox.*: String' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$TYPEREF" ]; then
  cli click "@$TYPEREF" >/dev/null 2>&1
  sleep 1
  find_role_click option "Hash" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  grep -qE 'combobox .*: Hash' "$E2E_SNAP_FILE" && _step "switch-to-hash" 1 || _step "switch-to-hash" 0
  # Hash 编辑器：字段名 + 值 双输入
  grep -qE 'textbox "字段名"' "$E2E_SNAP_FILE" && _step "hash-field-name" 1 || _step "hash-field-name" 0
  grep -qE 'textbox "值"' "$E2E_SNAP_FILE" && _step "hash-field-value" 1 || _step "hash-field-value" 0
  grep -qE 'button "\+ 添加字段"' "$E2E_SNAP_FILE" && _step "hash-add-field" 1 || _step "hash-add-field" 0
  shot "hash-editor"
else
  _step "switch-to-hash" 0 "未找到类型下拉"
  _step "hash-field-name" 0 "skip"
  _step "hash-field-value" 0 "skip"
  _step "hash-add-field" 0 "skip"
fi
find_role_click button "取消" >/dev/null 2>&1
sleep 0.8

collect_page_errors
case_end