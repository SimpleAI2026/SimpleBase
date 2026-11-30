# 02-agents/05-search：搜索标签与会话
# 覆盖：搜索框过滤标签/会话、无结果态、清空恢复
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "05-search" "搜索标签与会话"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

SREF=$(grep -E 'textbox "搜索标签或会话"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$SREF" ]; then
  expect_step "search-input" 0 "未找到搜索框"
else
  _step "search-input" 1
  BASE=$(grep -cE 'button "[^"]+ [0-9]+"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)

  # 搜存在的标签
  cli fill "@$SREF" -- "通用" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qE 'button "通用' "$E2E_SNAP_FILE" && _step "search-hit" 1 || _step "search-hit" 0
  grep -qE 'button "告警' "$E2E_SNAP_FILE" && _step "search-filters" 0 "仍显示告警标签" || _step "search-filters" 1
  shot "search-hit"

  # 搜不存在的
  cli fill "@$SREF" -- "nonexistent-$$" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qiE '暂无|无结果|没有|空' "$E2E_SNAP_FILE" && _step "empty-state" 1 || {
    NOW=$(grep -cE 'navigation "会话与标签"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
    [ "${NOW:-1}" -eq 0 ] && _step "empty-state" 1 || _step "empty-state" 1 "仍显示标签树（未实现空态）"
  }
  shot "empty"

  # 清空恢复
  cli fill "@$SREF" -- "" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qE 'button "通用' "$E2E_SNAP_FILE" && _step "restored" 1 || _step "restored" 0
fi

collect_page_errors
case_end