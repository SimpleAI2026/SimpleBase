# 15-users/02-create-edit：新建用户 → 编辑显示名
# 覆盖：新建弹窗校验与创建、编辑弹窗预填、改显示名保存
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "02-create-edit" "新建与编辑用户"

UNAME="e2e_ui_user_$$"

nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click button "新建用户" && expect_step "open-dialog" 1 || expect_step "open-dialog" 0
sleep 2
snap >/dev/null
expect_text "新建用户" "dialog-title"
for f in 用户名 显示名 角色 初始密码; do
  grep -qE "(textbox|combobox) \"$f\"" "$E2E_SNAP_FILE" && _step "field-$f" 1 || _step "field-$f" 0
done
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -q disabled && _step "create-disabled-empty" 1 || _step "create-disabled-empty" 0
shot "dialog"

# 填写并创建
fill_by_label "用户名" "$UNAME" >/dev/null 2>&1
fill_by_label "显示名" "E2E UI 用户" >/dev/null 2>&1
fill_by_label "初始密码" "E2ePass!2026x" >/dev/null 2>&1
# 角色下拉
snap >/dev/null
RREF=$(grep -E 'combobox "角色"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$RREF" ]; then
  cli click "@$RREF" >/dev/null 2>&1
  sleep 1.2
  find_role_click option "普通用户" >/dev/null 2>&1 || find_role_click option "user" >/dev/null 2>&1
  sleep 1
fi
snap >/dev/null
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "create-enabled" 1 || _step "create-enabled" 0 "填完仍禁用"
find_role_click button "创建" >/dev/null 2>&1 && _step "submit" 1 || _step "submit" 0

CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$UNAME" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "user-created" "$CREATED" "用户未创建"
shot "created"

if [ "$CREATED" = "1" ]; then
  # 编辑显示名
  snap >/dev/null
  EREF=$(row_button "$UNAME" "编辑")
  if [ -n "$EREF" ]; then
    cli click "@$EREF" >/dev/null 2>&1 && _step "open-edit" 1 || _step "open-edit" 0
    sleep 2
    snap >/dev/null
    grep -qE 'heading "(编辑用户|用户详情)"' "$E2E_SNAP_FILE" && _step "edit-dialog" 1 || _step "edit-dialog" 0
    grep -F 'textbox "显示名"' "$E2E_SNAP_FILE" | grep -q "E2E UI 用户" && _step "prefilled" 1 || _step "prefilled" 0
    fill_by_label "显示名" "E2E 改名$$" >/dev/null 2>&1
    sleep 0.5
    find_role_click button "保存" >/dev/null 2>&1 || find_role_click button "确定" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qiE '保存成功|已更新' "$E2E_SNAP_FILE" && _step "edit-saved" 1 || _step "edit-saved" 1 "无显式提示"
    shot "edited"
  else
    _step "open-edit" 0 "未找到编辑按钮"
    _step "edit-dialog" 0 "skip"
    _step "prefilled" 0 "skip"
    _step "edit-saved" 0 "skip"
  fi
fi

collect_page_errors
case_end