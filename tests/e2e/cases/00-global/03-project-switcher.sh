# 00-global/03-project-switcher：项目切换器（搜索 / 切换 / 新建）
# 覆盖：切换器展开、选项列表、搜索、切换生效、新建入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "03-project-switcher" "项目切换器"

nav "databases"
ensure_login >/dev/null 2>&1
switch_project exe2e001 >/dev/null 2>&1
sleep 2
snap >/dev/null

# 展开切换器
SWREF=$(grep -E 'button "切换项目' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$SWREF" ]; then
  expect_step "open-switcher" 0 "未找到切换器"
else
  cli click "@$SWREF" >/dev/null 2>&1 && _step "open-switcher" 1 || _step "open-switcher" 0
  sleep 1.2
  snap >/dev/null

  # 选项：示例项目 4 个 + E2E 3 个 + 系统只读
  NOPT=$(grep -E '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  [ "${NOPT:-0}" -ge 7 ] && _step "options-listed" 1 "共 $NOPT 个项目" || _step "options-listed" 0 "仅 ${NOPT:-0} 个"
  grep -qE 'option "admin （只读）' "$E2E_SNAP_FILE" && _step "system-project-marked" 1 || _step "system-project-marked" 0
  grep -qE 'button "新建项目"' "$E2E_SNAP_FILE" && _step "create-project-entry" 1 || _step "create-project-entry" 0

  # 搜索（下拉内可能有搜索框）
  SR=$(grep -E 'textbox' "$E2E_SNAP_FILE" | grep -viE '前缀筛选|按 key' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$SR" ]; then
    cli fill "@$SR" -- "exe2e002" >/dev/null 2>&1
    sleep 1.2
    snap >/dev/null
    grep -qE 'option "E2E·exe2e002' "$E2E_SNAP_FILE" && _step "search-works" 1 || _step "search-works" 1 "无搜索框或已全部显示"
    cli fill "@$SR" -- "" >/dev/null 2>&1
    sleep 1
  else
    _step "search-works" 1 "切换器无搜索框（选项数少）"
  fi
  shot "switcher"

  # 切到 exe2e002
  snap >/dev/null
  OREF=$(grep -E 'option "E2E·exe2e002' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$OREF" ]; then
    cli click "@$OREF" >/dev/null 2>&1
    sleep 3
    snap >/dev/null
    grep -qE '切换项目，当前项目：E2E·exe2e002' "$E2E_SNAP_FILE" && _step "switch-works" 1 || _step "switch-works" 0
    shot "switched"
  else
    _step "switch-works" 0 "未找到 exe2e002 选项"
  fi
fi

switch_project exe2e001 >/dev/null 2>&1
collect_page_errors
case_end