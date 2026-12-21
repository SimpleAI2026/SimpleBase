# 15-users/06-validation：用户表单校验与重复用户名
# 覆盖：空表单禁用、重复用户名被拒、非法用户名被前端拦下（格式错误 + 创建禁用）、
#       后端对非法用户名同样 400 invalid_username 且不落库、清理
# 断言口径：非法用户名必须被拒绝；不再把「含空格用户名被接受」当作当前实现约定放行。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "06-validation" "用户表单校验"

nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click button "新建用户" >/dev/null 2>&1
sleep 2
snap >/dev/null
grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -q disabled && _step "create-disabled-empty" 1 || _step "create-disabled-empty" 0

# 重复用户名（e2euser 已存在）
fill_by_label "用户名" "e2euser" >/dev/null 2>&1
fill_by_label "显示名" "重复测试" >/dev/null 2>&1
fill_by_label "初始密码" "Dup!2026abc" >/dev/null 2>&1
snap >/dev/null
RREF=$(grep -E 'combobox "角色"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$RREF" ] && { cli click "@$RREF" >/dev/null 2>&1; sleep 1.1; find_role_click option "普通用户" >/dev/null 2>&1; sleep 1; }
find_role_click button "创建" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qiE '已存在|重复|exists|冲突|失败' "$E2E_SNAP_FILE"; then
  _step "duplicate-rejected" 1
elif grep -qE 'heading "新建用户"' "$E2E_SNAP_FILE"; then
  _step "duplicate-rejected" 1 "弹窗保留（创建被拦）"
else
  _step "duplicate-rejected" 0 "重复用户名创建成功"
fi
shot "duplicate"
find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
sleep 1.5

# 非法用户名（含空格/特殊字符）：表单应给出格式错误，且「创建」不可点
BAD_USER="bad user $$"
find_role_click button "新建用户" >/dev/null 2>&1
sleep 2
fill_by_label "用户名" "$BAD_USER" >/dev/null 2>&1
fill_by_label "显示名" "非法名测试" >/dev/null 2>&1
fill_by_label "初始密码" "Bad!2026abc" >/dev/null 2>&1
snap >/dev/null
RREF=$(grep -E 'combobox "角色"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$RREF" ] && { cli click "@$RREF" >/dev/null 2>&1; sleep 1.1; find_role_click option "普通用户" >/dev/null 2>&1; sleep 1; }
# 提示是静态文字，不在 snapshot -i（仅含可交互元素）里，直接搜页面文本
if wait_text "用户名格式不正确" 4000; then
  _step "invalid-username-message" 1
else
  expect_step "invalid-username-message" 0 "含空格的用户名没有给出格式错误提示"
fi
snap >/dev/null
if grep -E 'button "创建"' "$E2E_SNAP_FILE" | grep -q disabled; then
  _step "invalid-username-blocked" 1
else
  expect_step "invalid-username-blocked" 0 "用户名非法时「创建」仍可点击"
fi
# 即便强行点击也不应创建成功：弹窗保留
find_role_click button "创建" >/dev/null 2>&1
sleep 2
snap >/dev/null
if grep -qE 'heading "新建用户"' "$E2E_SNAP_FILE"; then
  _step "invalid-username-rejected" 1
else
  expect_step "invalid-username-rejected" 0 "非法用户名创建后弹窗已关闭（疑似创建成功）"
fi
shot "invalid"
find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
sleep 1

# 后端同样拒绝（不依赖前端校验）：400 invalid_username，且没有落库
refresh_admin_token >/dev/null 2>&1
API_BODY=$(python3 -c 'import json,sys;print(json.dumps({"username":sys.argv[1],"password":"Bad!2026abc","role":"user"}))' "$BAD_USER")
API_RESP=$(curl -sS -w '\n%{http_code}' -X POST "$E2E_URL/v1/users" -H "Authorization: Bearer ${E2E_ADMIN_TOKEN:-}" -H 'Content-Type: application/json' -d "$API_BODY")
API_CODE=$(printf '%s' "$API_RESP" | tail -1)
if [ "$API_CODE" = "400" ] && printf '%s' "$API_RESP" | grep -q '"invalid_username"'; then
  _step "api-invalid-username-400" 1
else
  expect_step "api-invalid-username-400" 0 "http=$API_CODE body=$(printf '%s' "$API_RESP" | head -1 | cut -c1-160)"
fi
USERS_JSON=$(curl -sS "$E2E_URL/v1/users?q=bad" -H "Authorization: Bearer ${E2E_ADMIN_TOKEN:-}")
if printf '%s' "$USERS_JSON" | grep -qF "bad user"; then
  expect_step "api-invalid-username-not-stored" 0 "非法用户名被写入了用户表"
else
  _step "api-invalid-username-not-stored" 1
fi

collect_page_errors
case_end