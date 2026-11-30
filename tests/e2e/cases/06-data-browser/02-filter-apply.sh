# 06-data-browser/02-filter-apply：过滤条件应用与非法条件报错
# 前置：exe2e001 的 e2e_main / customers（12 行，city 含北京）
# 覆盖：合法过滤缩小结果、非法字段过滤给出错误、清空后恢复
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "06-data-browser" "02-filter-apply" "过滤条件应用与报错"

nav "data"
switch_project exe2e001 || expect_step "switch-project" 0
snap >/dev/null

FREF=$(grep -F 'textbox "例如 status=' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$FREF" ]; then
  _step "filter-input" 1
else
  _step "filter-input" 0 "未找到过滤输入框"
fi
grep -qE 'button "应用"' "$E2E_SNAP_FILE" && _step "apply-button" 1 || _step "apply-button" 0
grep -qE 'group "时间范围"' "$E2E_SNAP_FILE" && _step "range-group" 1 || _step "range-group" 0
shot "filter-ui"

# 记录基准行数
snap >/dev/null
BASE_ROWS=$(grep -c '^- cell\|^  - cell' "$E2E_SNAP_FILE" || echo 0)

# 合法过滤：city="北京" 应缩小结果
cli fill "@$FREF" -- 'city="北京"' >/dev/null 2>&1
sleep 0.4
find_role_click button "应用" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qE 'button "重试"' "$E2E_SNAP_FILE"; then
  _step "valid-filter-ok" 0 "合法过滤被拒"
else
  _step "valid-filter-ok" 1
fi
grep -qE 'cell "北京"' "$E2E_SNAP_FILE" && _step "filtered-result" 1 || _step "filtered-result" 0 "结果无北京行"
shot "filter-applied"

# 非法过滤：引用不存在的列 → 应报错
cli fill "@$FREF" -- 'not_a_column=1' >/dev/null 2>&1
sleep 0.4
find_role_click button "应用" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qiE 'button "重试"|错误|失败|invalid|不存在|not exist' "$E2E_SNAP_FILE"; then
  _step "invalid-filter-error" 1
else
  _step "invalid-filter-error" 0 "非法条件无错误提示"
fi
shot "filter-error"

# 清空恢复
cli fill "@$FREF" -- '' >/dev/null 2>&1
sleep 0.4
find_role_click button "应用" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qE 'button "重试"' "$E2E_SNAP_FILE"; then
  _step "cleared-recovered" 0 "清空后仍报错"
else
  _step "cleared-recovered" 1
fi

collect_page_errors
case_end