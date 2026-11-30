# 15-users/04-filter：角色与状态筛选组合
# 覆盖：状态筛选（禁用）、角色筛选（普通用户）、组合后结果一致性
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "04-filter" "用户筛选组合"

nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 两个筛选下拉：状态 / 角色（顺序需按快照位置）
COMBO_REFS=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言' | grep -o 'ref=e[0-9]*' | cut -c5-)
RF=$(printf '%s\n' "$COMBO_REFS" | sed -n '1p')   # 第一个下拉是角色
SF=$(printf '%s\n' "$COMBO_REFS" | sed -n '2p')   # 第二个下拉是状态
[ -n "$SF" ] && _step "status-filter-found" 1 || _step "status-filter-found" 0
[ -n "$RF" ] && _step "role-filter-found" 1 || _step "role-filter-found" 0

if [ -n "$SF" ]; then
  cli click "@$SF" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "禁用"' "$E2E_SNAP_FILE"; then
    _step "status-option-disabled" 1
    find_role_click option "禁用" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qF "e2edisabled" "$E2E_SNAP_FILE" && _step "filter-disabled" 1 || _step "filter-disabled" 0
    grep -qF "simplebase2026" "$E2E_SNAP_FILE" && _step "filter-excludes-admin" 0 "仍显示超管" || _step "filter-excludes-admin" 1
    shot "filter-disabled"
    # 复位
    snap >/dev/null
    SF2=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言' | grep -o 'ref=e[0-9]*' | sed -n '2p' | cut -c5-)
    [ -n "$SF2" ] && { cli click "@$SF2" >/dev/null 2>&1; sleep 1.2; find_role_click option "全部" >/dev/null 2>&1; sleep 2; }
  else
    _step "status-option-disabled" 0 "无「禁用」选项"
    _step "filter-disabled" 0 "skip"
    _step "filter-excludes-admin" 0 "skip"
  fi
fi

if [ -n "$RF" ]; then
  snap >/dev/null
  RFNOW=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言' | grep -o 'ref=e[0-9]*' | sed -n '1p' | cut -c5-)
  cli click "@$RFNOW" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "(普通用户|user)"' "$E2E_SNAP_FILE"; then
    _step "role-option-user" 1
    find_role_click option "普通用户" >/dev/null 2>&1 || find_role_click option "user" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qF "e2euser" "$E2E_SNAP_FILE" && _step "filter-role" 1 || _step "filter-role" 0
    grep -qF "simplebase2026" "$E2E_SNAP_FILE" && _step "role-excludes-admin" 0 "仍显示超管" || _step "role-excludes-admin" 1
    shot "filter-role"
    # 复位
    snap >/dev/null
    RF2=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言' | grep -o 'ref=e[0-9]*' | sed -n '1p' | cut -c5-)
    [ -n "$RF2" ] && { cli click "@$RF2" >/dev/null 2>&1; sleep 1.2; find_role_click option "全部" >/dev/null 2>&1; sleep 2; }
  else
    _step "role-option-user" 0 "无普通用户选项"
    _step "filter-role" 0 "skip"
    _step "role-excludes-admin" 0 "skip"
  fi
fi

collect_page_errors
case_end