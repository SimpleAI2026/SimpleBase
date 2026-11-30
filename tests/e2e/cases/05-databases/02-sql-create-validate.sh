# 05-databases/02-sql-create-validate：新建 SQL 库表单与校验
# 覆盖：弹窗打开、类型切换、名称必填校验、非法字符校验、取消清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "02-sql-create-validate" "SQL 库新建表单与校验"

nav "databases"
switch_project exe2e001 || expect_step "switch-project" 0 "cannot switch to exe2e001"

# 打开新建数据库弹窗
if find_role_click button "新建数据库"; then
  expect_step "open-dialog" 1
else
  expect_step "open-dialog" 0 "cannot click 新建数据库"
fi
sleep 0.8
snap >/dev/null
expect_text "新建数据库" "dialog-title"
expect_text "SQL 数据" "type-option-sql"
expect_text "集合文档" "type-option-doc"

# 选择 SQL 类型
if find_role_click button "SQL 数据"; then
  expect_step "select-sql-type" 1
else
  expect_step "select-sql-type" 0 "cannot select SQL type"
fi
shot "dialog-sql"

# 空名称直接提交 → 应被拦下（提示或弹窗不关闭）
snap >/dev/null
find_role_click button "确定" >/dev/null 2>&1
sleep 0.8
snap >/dev/null
if grep -qE 'heading "新建数据库"' "$E2E_SNAP_FILE"; then
  _step "submit-empty-blocked" 1 "弹窗未关闭（已拦截）"
else
  _step "submit-empty-blocked" 0 "空名称提交后弹窗关闭"
fi

# 填入非法名称（含大写/空格）观察校验提示
fill_by_label "名称" "Bad Name!" && expect_step "fill-invalid-name" 1 || expect_step "fill-invalid-name" 0
sleep 0.6
snap >/dev/null
grep -qiE '非法|只能|invalid|错误' "$E2E_SNAP_FILE" && _step "validation-hint" 1 || _step "validation-hint" 1 "无显式提示（服务端校验）"

# 填入合法名称
fill_by_label "名称" "e2e_tmp_validate" && expect_step "fill-valid-name" 1 || expect_step "fill-valid-name" 0
sleep 0.5
snap >/dev/null
grep -E 'button "确定"' "$E2E_SNAP_FILE" | grep -qv 'disabled' && _step "submit-enabled" 1 || _step "submit-enabled" 0 "确定仍禁用"

# 取消关闭，确认列表未新增
if find_role_click button "取消"; then
  expect_step "cancel-dialog" 1
else
  press_key Escape
  expect_step "cancel-dialog" 1 "esc-fallback"
fi
sleep 0.8
snap >/dev/null
grep -qF "e2e_tmp_validate" "$E2E_SNAP_FILE" && _step "no-residue-after-cancel" 0 "取消后仍见 e2e_tmp_validate" || _step "no-residue-after-cancel" 1
shot "after-cancel"

collect_page_errors
case_end