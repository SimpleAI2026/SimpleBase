# 09-gofunctions/02-create：新建云函数（Monaco 注入 + 校验）
# 覆盖：弹窗校验、Monaco 代码注入、创建后列表出现、清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "02-create" "新建云函数"

FN="e2e_ui_fn_$$"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

find_role_click button "新建云函数" && expect_step "open-dialog" 1 || expect_step "open-dialog" 0
sleep 1.8
snap >/dev/null
expect_text "新建云函数" "dialog-title"
grep -qE 'textbox "如 hello"' "$E2E_SNAP_FILE" && _step "name-field" 1 || _step "name-field" 0
grep -qE 'textbox "Editor content"|monaco|代码' "$E2E_SNAP_FILE" && _step "editor-present" 1 || _step "editor-present" 0
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -q disabled && _step "create-disabled-empty" 1 || _step "create-disabled-empty" 0
shot "dialog"

# 名称 + 合法 Go 代码
fill_by_label "如 hello" "$FN" >/dev/null 2>&1
monaco_set "package functions

import \"strings\"

func Echo(s string) (string, error) {
	return strings.ToUpper(s), nil
}" >/dev/null 2>&1
sleep 1.2
snap >/dev/null
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "create-enabled" 1 || _step "create-enabled" 0 "填完仍禁用"
shot "filled"

find_role_click button "创建" >/dev/null 2>&1 && _step "submit" 1 || _step "submit" 0
CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$FN" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "created-in-list" "$CREATED" "新建函数未出现在列表"
shot "created"

collect_page_errors
case_end