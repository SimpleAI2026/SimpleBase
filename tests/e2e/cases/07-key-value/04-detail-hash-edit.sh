# 07-key-value/04-detail-hash-edit：Hash 详情弹窗字段级增删改
# 前置：exe2e001 的 e2e:hash:1（种子 2 字段）
# 覆盖：详情弹窗字段操作按钮、添加字段、删除 Key 入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "04-detail-hash-edit" "Hash 详情与字段编辑"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5
snap >/dev/null

RREF=$(grep -E 'row "e2e:hash:1' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$RREF" ]; then
  expect_step "open-detail" 0 "未找到 e2e:hash:1 行"
else
  cli click "@$RREF" >/dev/null 2>&1 && expect_step "open-detail" 1 || expect_step "open-detail" 0
  sleep 2
  snap >/dev/null
  expect_text "e2e:hash:1" "detail-title"
  grep -qE 'button "改"' "$E2E_SNAP_FILE" && _step "field-edit-action" 1 || _step "field-edit-action" 0
  grep -qE 'button "删"' "$E2E_SNAP_FILE" && _step "field-delete-action" 1 || _step "field-delete-action" 0
  grep -qE 'textbox "字段名"' "$E2E_SNAP_FILE" && _step "add-field-name" 1 || _step "add-field-name" 0
  grep -qE 'textbox "值"' "$E2E_SNAP_FILE" && _step "add-field-value" 1 || _step "add-field-value" 0
  grep -qE 'button "添加"' "$E2E_SNAP_FILE" && _step "add-field-action" 1 || _step "add-field-action" 0
  grep -qE 'button "删除 Key"' "$E2E_SNAP_FILE" && _step "delete-key-action" 1 || _step "delete-key-action" 0
  shot "hash-detail"

  # 添加字段：用唯一名；以「改」按钮组数增加为判据
  BEFORE_GROUPS=$(grep -E 'button "改"' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  NEWFIELD="e2e_f_$$"
  fill_by_label "字段名" "$NEWFIELD" >/dev/null 2>&1
  fill_by_label "值" "e2e_v_$$" >/dev/null 2>&1
  sleep 0.6
  snap >/dev/null
  grep -E 'button "添加"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "add-enabled" 1 || _step "add-enabled" 0 "填完后添加仍禁用"
  find_role_click button "添加" >/dev/null 2>&1
  ADDED=0; NOW_GROUPS=$BEFORE_GROUPS
  for i in 1 2 3 4 5; do
    sleep 1.2
    snap >/dev/null
    NOW_GROUPS=$(grep -E 'button "改"' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
    [ "$NOW_GROUPS" -gt "$BEFORE_GROUPS" ] && { ADDED=1; break; }
  done
  expect_step "field-added" "$ADDED" "新增字段未出现（字段组数 $BEFORE_GROUPS → $NOW_GROUPS）"
  shot "field-added"

  press_key Escape
  sleep 1
  snap >/dev/null
  grep -qE 'heading "e2e:hash:1"' "$E2E_SNAP_FILE" && _step "detail-closed" 0 "详情未关闭" || _step "detail-closed" 1
fi

collect_page_errors
case_end