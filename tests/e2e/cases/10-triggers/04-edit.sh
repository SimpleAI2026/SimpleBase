# 10-triggers/04-edit：编辑触发器（过滤条件）
# 前置：exe2e001 的触发器（造数含 record_change / e2e_items / e2e_math.Add，过滤条件为空）
# 覆盖：行内「编辑」入口、弹窗标题与预填、触发器类型不可改、修改过滤条件后保存、
#       保存提示、列表与刷新后均为新值、复原
# 断言口径：入口缺失 / 保存无效都算失败（不再以「当前版本无编辑入口」放行）；结束前复原过滤条件。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "04-edit" "编辑触发器"

# 过滤条件语法是「字段=JSON 值」（见 trigger.ValidateFilter），不是表达式；用不合法的值保存会被后端 400 拒绝
FILTER='status="open"'

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 有写权限的账号，每条触发器行内都应有「编辑」
if grep -qE 'button "编辑"' "$E2E_SNAP_FILE"; then
  _step "edit-entry" 1
else
  expect_step "edit-entry" 0 "列表行内没有「编辑」按钮"
  shot "no-edit"
  collect_page_errors
  case_end
  exit $?
fi

# page_has <文本>：页面真实文本（innerText）是否包含。过滤条件含双引号，在无障碍快照里会被转义成 \"，
# 用 grep 快照匹配不上，所以这里直接查页面文本。
page_has() {
  local js
  js="(document.body.innerText||'').includes($(python3 -c 'import json,sys;print(json.dumps(sys.argv[1]))' "$1")) ? 'yes' : 'no'"
  [ "$(eval_js "$js" 2>/dev/null | tr -d '"\n ')" = "yes" ]
}

# 点指定行的「编辑」（row-key 是行内固定文本）；找不到该行按钮时回退到页面上第一个「编辑」
click_row_edit() {
  local ref
  ref=$(row_button "$1" "编辑")
  if [ -n "$ref" ]; then cli click "@$ref" >/dev/null 2>&1; else find_role_click button "编辑" >/dev/null 2>&1; fi
  sleep 2
  snap >/dev/null
}

click_row_edit "e2e_items"
if grep -qE 'heading "编辑触发器"' "$E2E_SNAP_FILE"; then
  _step "edit-dialog" 1
else
  expect_step "edit-dialog" 0 "点击「编辑」后没有出现「编辑触发器」弹窗"
fi
if grep -qE 'heading "新建触发器"' "$E2E_SNAP_FILE"; then expect_step "not-create-mode" 0 "编辑入口打开了新建弹窗"; else _step "not-create-mode" 1; fi

# 预填：被编辑触发器的目标与函数应已填好；类型选择器保留标签但不可改
grep -qF 'combobox "事件类型"' "$E2E_SNAP_FILE" && _step "kind-label" 1 || expect_step "kind-label" 0 "缺少「事件类型」"
if grep -E 'combobox "事件类型"' "$E2E_SNAP_FILE" | grep -q disabled; then _step "kind-locked" 1; else expect_step "kind-locked" 0 "编辑时事件类型仍可修改"; fi
grep -qF 'textbox "过滤条件（可选）"' "$E2E_SNAP_FILE" && _step "filter-field" 1 || expect_step "filter-field" 0 "缺少过滤条件输入框"
TARGET_VAL=$(eval_js "(document.querySelector('#trigger-target')||{}).value||''" 2>/dev/null | tr -d '"\n')
[ "$TARGET_VAL" = "e2e_items" ] && _step "form-prefilled" 1 "target=$TARGET_VAL" || expect_step "form-prefilled" 0 "目标未预填：${TARGET_VAL:-空}"
shot "edit-dialog"

# 改过滤条件并保存：提示「触发器已更新」、弹窗关闭、列表立即显示新值
fill_by_label "过滤条件（可选）" "$FILTER" >/dev/null 2>&1
sleep 0.5
find_role_click button "保存" >/dev/null 2>&1
if wait_text "触发器已更新" 6000; then _step "edit-saved" 1; else expect_step "edit-saved" 0 "未见「触发器已更新」提示"; fi
sleep 1
snap >/dev/null
if grep -qE 'heading "编辑触发器"' "$E2E_SNAP_FILE"; then
  expect_step "dialog-closed" 0 "保存后弹窗仍打开"
else
  _step "dialog-closed" 1
fi
if page_has "$FILTER"; then _step "list-updated" 1; else expect_step "list-updated" 0 "列表未显示新过滤条件"; fi
shot "edit-saved"

# 刷新后保持
cli reload >/dev/null 2>&1
sleep 3.5
snap >/dev/null
if page_has "$FILTER"; then _step "persisted-after-reload" 1; else expect_step "persisted-after-reload" 0 "刷新后过滤条件丢失"; fi

# 复原：再次编辑同一行（行键与第一次相同），清空过滤条件
click_row_edit "e2e_items"
if grep -qE 'heading "编辑触发器"' "$E2E_SNAP_FILE"; then
  fill_by_label "过滤条件（可选）" '' >/dev/null 2>&1
  sleep 0.5
  find_role_click button "保存" >/dev/null 2>&1
  wait_text "触发器已更新" 6000 >/dev/null 2>&1
  sleep 1
  cli reload >/dev/null 2>&1
  sleep 3
  if page_has "$FILTER"; then expect_step "restored" 0 "过滤条件未能复原"; else _step "restored" 1; fi
else
  expect_step "restored" 0 "无法再次打开编辑弹窗以复原"
fi

collect_page_errors
case_end
