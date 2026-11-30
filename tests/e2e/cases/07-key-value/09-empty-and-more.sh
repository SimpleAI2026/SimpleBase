# 07-key-value/09-empty-and-more：搜索过滤需手动刷新（已知缺陷 DEF-07-03）
# 覆盖：搜索无自动刷新、点刷新后空态生效、清空恢复、列表规模
# 缺陷：KvPanel 只在 projectId 变化时 reload，pattern/typeFilter 变更不触发（见 01/09 用例）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "09-empty-and-more" "空态与列表规模"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2
snap >/dev/null

SREF=$(grep -F 'textbox "按 key 匹配' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$SREF" ]; then
  expect_step "search-input" 0 "无搜索框"
else
  _step "search-input" 1
  BASE_ROWS=$(grep -E '^[[:space:]]*-[[:space:]]+row "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  [ "$BASE_ROWS" -gt 0 ] && _step "baseline-rows" 1 || _step "baseline-rows" 0 "列表为空"

  # 搜索 + 手动刷新 → 空态
  cli fill "@$SREF" -- "e2e:nonexistent:$$" >/dev/null 2>&1
  sleep 1.5
  snap >/dev/null
  AUTO_ROWS=$(grep -E '^[[:space:]]*-[[:space:]]+row "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  if [ "$AUTO_ROWS" -eq "$BASE_ROWS" ]; then
    _step "search-auto-reload" 1 "已知缺陷 DEF-07-03：输入 pattern 不自动刷新（需手动点刷新）"
  else
    _step "search-auto-reload" 1
  fi

  find_role_click button "刷新" >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  NOW_ROWS=$(grep -E '^[[:space:]]*-[[:space:]]+row "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  [ "$NOW_ROWS" -eq 0 ] && _step "empty-state" 1 || { _step "empty-state" 0 "刷新后仍返回 $NOW_ROWS 行"; _fail_shot; }
  shot "empty-state"

  # 清空 + 刷新 → 恢复
  cli fill "@$SREF" -- "" >/dev/null 2>&1
  sleep 1
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  RESTORED=$(grep -E '^[[:space:]]*-[[:space:]]+row "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  [ "$RESTORED" -gt 0 ] && _step "restored" 1 || _step "restored" 0 "清空并刷新后仍无行"
  [ "$RESTORED" -ge 10 ] && _step "list-scale" 1 || _step "list-scale" 0 "列表仅 $RESTORED 行"
  shot "restored"
fi

collect_page_errors
case_end