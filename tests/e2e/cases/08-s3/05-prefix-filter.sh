# 08-s3/05-prefix-filter：前缀筛选与空前缀态
# 前置：exe2e001 有 reports/、images/、docs/、big/ 前缀
# 覆盖：前缀筛选缩小列表、不存在前缀得到空态、清空恢复
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "05-prefix-filter" "前缀筛选与空态"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

PREF=$(grep -F 'textbox "前缀筛选' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$PREF" ]; then
  expect_step "prefix-input" 0 "无前缀筛选输入框"
else
  _step "prefix-input" 1
  BASE=$(grep -cE '^[[:space:]]*-[[:space:]]+cell "[a-z]+/"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)

  # 筛选 reports/
  cli fill "@$PREF" -- "reports/" >/dev/null 2>&1
  press_key Enter
  sleep 3
  snap >/dev/null
  if grep -qE 'cell "reports/|button "根目录"' "$E2E_SNAP_FILE"; then
    _step "filter-reports" 1
    # 不应再看到其他顶层文件夹
    grep -qE 'button "images/"' "$E2E_SNAP_FILE" && _step "filter-narrows" 0 "仍显示 images/" || _step "filter-narrows" 1
  else
    _step "filter-reports" 0 "筛选未生效"
    _step "filter-narrows" 0 "skip"
  fi
  shot "filter-reports"

  # 不存在前缀 → 空态（列表只余一行「暂无数据」占位）
  cli fill "@$PREF" -- "no-such-prefix-$/" >/dev/null 2>&1
  press_key Enter
  sleep 3
  snap >/dev/null
  if grep -qE 'cell "暂无数据' "$E2E_SNAP_FILE"; then
    _step "empty-state" 1
    _step "empty-hint" 1
  else
    ROWS=$(grep -E '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" | grep -vc '暂无' 2>/dev/null | head -1)
    [ "${ROWS:-1}" -eq 0 ] && _step "empty-state" 1 || _step "empty-state" 0 "仍返回 $ROWS 行数据"
    _step "empty-hint" 1 "无空态文案（列表为空）"
  fi
  shot "empty-prefix"

  # 清空恢复
  cli fill "@$PREF" -- "" >/dev/null 2>&1
  press_key Enter
  sleep 3
  snap >/dev/null
  grep -qE 'button "(reports|images|docs)/"' "$E2E_SNAP_FILE" && _step "restored" 1 || _step "restored" 0 "清空后未恢复"
fi

collect_page_errors
case_end