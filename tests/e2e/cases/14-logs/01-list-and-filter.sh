# 14-logs/01-list-and-filter：日志列表与三级筛选
# 覆盖：日志表、级别筛选、关键字搜索、来源列、查询按钮
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "14-logs" "01-list-and-filter" "日志列表与筛选"

nav "logs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

for h in 时间 级别 来源 消息; do
  grep -qE "columnheader \"?$h" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'columnheader "Request ID"|columnheader "RequestID"' "$E2E_SNAP_FILE" && _step "header-request-id" 1 || _step "header-request-id" 0
grep -qE 'textbox "关键字"' "$E2E_SNAP_FILE" && _step "keyword-input" 1 || _step "keyword-input" 0
grep -qE 'button "查询"' "$E2E_SNAP_FILE" && _step "query-button" 1 || _step "query-button" 0
grep -qE 'combobox' "$E2E_SNAP_FILE" && _step "level-filter" 1 || _step "level-filter" 0

# 有日志行（造数/请求会产生 http 日志）
grep -qE 'cell "http"' "$E2E_SNAP_FILE" && _step "logs-present" 1 || { _step "logs-present" 0 "无日志行"; _fail_shot; }
grep -qE 'cell "(信息|错误|警告|info|error|warn)"' "$E2E_SNAP_FILE" && _step "level-column" 1 || _step "level-column" 0
shot "logs"

# 级别筛选选项
LF=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言|自动刷新' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$LF" ]; then
  cli click "@$LF" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
    _step "level-options" 1
    NOPT=$(grep -E '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
    _step "level-option-count" 1 "共 $NOPT 个级别"
    press_key Escape
  else
    _step "level-options" 0 "无选项"
    _step "level-option-count" 0 "skip"
  fi
  sleep 0.8
fi

# 关键字搜索
KREF=$(grep -E 'textbox "关键字"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$KREF" ]; then
  cli fill "@$KREF" -- "nonexistent-keyword-$$" >/dev/null 2>&1
  sleep 0.5
  find_role_click button "查询" >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  ROWS=$(grep -E '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
  [ "${ROWS:-1}" -le 3 ] && _step "keyword-filters" 1 "结果行=${ROWS}" || _step "keyword-filters" 0 "仍有 $ROWS 个单元格"
  shot "keyword-search"
  cli fill "@$KREF" -- "" >/dev/null 2>&1
  sleep 0.5
  find_role_click button "查询" >/dev/null 2>&1
  sleep 2.5
fi

collect_page_errors
case_end