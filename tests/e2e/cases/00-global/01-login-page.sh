# 00-global/01-login-page：登录页渲染与错误密码
# 覆盖：登录页元素、空表单按钮禁用、错误密码提示、正确登录成功
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "01-login-page" "登录页与错误密码"

# 清空登录态，直达登录页
cli open "$E2E_URL/" >/dev/null 2>&1
sleep 1.5
cli storage local clear >/dev/null 2>&1
cli open "$E2E_URL/console/databases" >/dev/null 2>&1
sleep 2.5
snap >/dev/null

expect_text "登录 SimpleBase" "login-title"
grep -qE 'textbox "用户名"' "$E2E_SNAP_FILE" && _step "username-field" 1 || _step "username-field" 0
grep -qE 'textbox "密码"' "$E2E_SNAP_FILE" && _step "password-field" 1 || _step "password-field" 0
grep -E 'button "登录"' "$E2E_SNAP_FILE" | grep -q disabled && _step "submit-disabled-empty" 1 || _step "submit-disabled-empty" 0
shot "login-page"

# 错误密码
fill_by_label "用户名" "$E2E_ADMIN_USER" >/dev/null 2>&1
fill_by_label "密码" "wrong-password-$$" >/dev/null 2>&1
sleep 0.5
find_role_click button "登录" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qiE '密码错误|用户名或密码|登录失败|invalid|错误' "$E2E_SNAP_FILE"; then
  _step "wrong-password-rejected" 1
else
  grep -qE 'heading "登录 SimpleBase"' "$E2E_SNAP_FILE" && _step "wrong-password-rejected" 1 "仍停留登录页（已拦截）" || _step "wrong-password-rejected" 0 "错误密码登录成功"
fi
shot "wrong-password"

# 正确密码
fill_by_label "密码" "$E2E_ADMIN_PASS" >/dev/null 2>&1
sleep 0.5
find_role_click button "登录" >/dev/null 2>&1
OK=0
for i in 1 2 3 4 5 6; do
  sleep 1.5
  snap >/dev/null
  grep -qF "数据管理" "$E2E_SNAP_FILE" && { OK=1; break; }
done
expect_step "login-success" "$OK" "正确密码登录失败"
shot "logged-in"

collect_page_errors
case_end