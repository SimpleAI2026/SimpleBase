# 15-users/01-list：用户列表（用户名/角色/状态/项目数/最后登录）
# 前置：exe2e001 下有 e2euser（启用）、e2edisabled（禁用）、simplebase2026（超管）
# 覆盖：表头、三类用户行、状态标识、筛选下拉
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "01-list" "用户列表"

nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

for h in 用户名 角色 状态 项目数 最后登录 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "新建用户"' "$E2E_SNAP_FILE" && _step "create-action" 1 || _step "create-action" 0
grep -qE 'textbox "搜索用户名"' "$E2E_SNAP_FILE" && _step "search-input" 1 || _step "search-input" 0
grep -qE 'button "刷新"' "$E2E_SNAP_FILE" && _step "refresh-action" 1 || _step "refresh-action" 0
shot "list"

# 三类用户
grep -qF "e2euser" "$E2E_SNAP_FILE" && _step "user-e2euser" 1 || { _step "user-e2euser" 0 "缺 e2euser"; _fail_shot; }
grep -qF "e2edisabled" "$E2E_SNAP_FILE" && _step "user-e2edisabled" 1 || _step "user-e2edisabled" 0
grep -qF "simplebase2026" "$E2E_SNAP_FILE" && _step "user-admin" 1 || _step "user-admin" 0

# 角色与状态
grep -qE 'cell "(普通用户|超管|管理员)"' "$E2E_SNAP_FILE" && _step "role-column" 1 || _step "role-column" 0
grep -qE 'cell "(● 启用|○ 禁用)"' "$E2E_SNAP_FILE" && _step "status-column" 1 || _step "status-column" 0

# 筛选下拉（角色 / 状态）
NCOMBO=$(grep -cE 'combobox' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NCOMBO:-0}" -ge 3 ] && _step "filter-combos" 1 "共 ${NCOMBO} 个下拉（含语言）" || _step "filter-combos" 0

# 搜索用户名
SREF=$(grep -E 'textbox "搜索用户名"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SREF" ]; then
  cli fill "@$SREF" -- "e2edisabled" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qF "e2edisabled" "$E2E_SNAP_FILE" && _step "search-works" 1 || _step "search-works" 0
  grep -qF "simplebase2026" "$E2E_SNAP_FILE" && _step "search-filters" 0 "仍显示其他用户" || _step "search-filters" 1
  shot "search"
  cli fill "@$SREF" -- "" >/dev/null 2>&1
  sleep 1.5
fi

collect_page_errors
case_end