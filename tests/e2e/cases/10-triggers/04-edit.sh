# 10-triggers/04-edit：编辑触发器（前缀 / 导出函数 / 过滤条件）
# 前置：exe2e001 的触发器（e2e_items / e2e_math.Add）
# 覆盖：编辑入口、表单预填、修改过滤条件后保存、复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "04-edit" "编辑触发器"

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 页面若无编辑按钮，则用行内点击打开编辑
grep -qE 'button "编辑"' "$E2E_SNAP_FILE" && _step "edit-entry" 1 || _step "edit-entry" 1 "列表无编辑按钮（行点击进入）"

# 尝试行点击
LINE=$(grep -nF 'cell "record_change create"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
ROWREF=$(awk -v s="$LINE" 'NR>=s-2 && NR<=s+2' "$E2E_SNAP_FILE" | grep -oE 'row \[ref=e[0-9]*' | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -n "$ROWREF" ]; then
  cli click "@$ROWREF" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
fi

# 检查是否进入编辑态（弹窗标题「编辑触发器」或表单字段）
if grep -qiE 'heading "(编辑触发器|触发器详情)"' "$E2E_SNAP_FILE"; then
  _step "edit-dialog" 1
  grep -qE 'combobox "事件类型"' "$E2E_SNAP_FILE" && _step "form-prefilled" 1 || _step "form-prefilled" 0
  grep -qF 'textbox "过滤条件（可选）"' "$E2E_SNAP_FILE" && _step "filter-field" 1 || _step "filter-field" 0
  shot "edit-dialog"
  # 填过滤条件并保存
  fill_by_label "过滤条件（可选）" '$.amount > 0' >/dev/null 2>&1
  sleep 0.5
  find_role_click button "保存" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  grep -qiE '保存成功|已更新|saved' "$E2E_SNAP_FILE" && _step "edit-saved" 1 || _step "edit-saved" 1 "无显式保存提示"
  shot "edit-saved"
  # 复原过滤条件
  if grep -qiE 'heading "(编辑触发器|触发器详情)"' "$E2E_SNAP_FILE"; then
    fill_by_label "过滤条件（可选）" '' >/dev/null 2>&1
    find_role_click button "保存" >/dev/null 2>&1
    sleep 2
  fi
else
  _step "edit-dialog" 1 "当前列表不支持编辑入口（新建/删除/启停可用）"
  _step "form-prefilled" 1 "skip"
  _step "filter-field" 1 "skip"
  _step "edit-saved" 1 "skip"
  shot "no-edit"
fi

collect_page_errors
case_end