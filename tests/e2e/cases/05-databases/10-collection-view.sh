# 05-databases/10-collection-view：集合文档查询（sort/fields/分页/未注册 Schema 过滤报错）
# 前置：exe2e002 的 e2e_docs / e2e_items（612 文档，未注册 Schema）
# 覆盖：sort 排序、fields 投影、filter 在未注册 Schema 下的明确报错、分页
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "10-collection-view" "集合视图查询与保存"

nav "databases"
switch_project exe2e002 || expect_step "switch-project" 0

find_role_click button "查看数据 e2e_docs 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.5
find_role_click button "查看数据" && expect_step "open-docs" 1 || expect_step "open-docs" 0
sleep 2
snap >/dev/null

# 查询条件输入框齐备
for f in filter sort fields; do
  grep -qF "textbox \"$f" "$E2E_SNAP_FILE" && _step "input-$f" 1 || _step "input-$f" 0
done
grep -qE 'button "查询"' "$E2E_SNAP_FILE" && _step "query-button" 1 || _step "query-button" 0
grep -qE 'button "批量写入"|button "清空集合"|button "刷新"' "$E2E_SNAP_FILE" && _step "docs-toolbar" 1 || _step "docs-toolbar" 0
shot "docs-panel"

# 通过一次快照精确取三个查询输入框的 ref（placeholder 过长，按 name 匹配易误命中）
snap >/dev/null
F_FILTER=$(grep -F 'textbox "filter，例如' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
F_SORT=$(grep -F 'textbox "sort，例如' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
F_FIELDS=$(grep -F 'textbox "fields，例如' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -n "$F_SORT" ] && [ -n "$F_FILTER" ] && [ -n "$F_FIELDS" ]; then
  _step "locate-inputs" 1
else
  _step "locate-inputs" 0 "查询输入框未定位 (filter=$F_FILTER sort=$F_SORT fields=$F_FIELDS)"
fi

# 注意：快照里文档 JSON 的引号是转义的（\"n\": 199），断言须按转义形式匹配
# sort: -n → 首行 n 应为最大
cli fill "@$F_SORT" -- "-n" >/dev/null 2>&1
sleep 0.5
find_role_click button "查询" >/dev/null 2>&1
sleep 3
snap >/dev/null
FIRST_N=$(grep -oE '\\"n\\": [0-9]+' "$E2E_SNAP_FILE" | head -1 | grep -oE '[0-9]+')
if [ -n "$FIRST_N" ] && [ "$FIRST_N" -ge 150 ]; then
  _step "sort-desc" 1
else
  _step "sort-desc" 0 "首行 n=$FIRST_N（期望 ≥150）"
fi
shot "sorted"

# fields: label → 仅返回 label（服务端投影）
cli fill "@$F_SORT" -- "" >/dev/null 2>&1
cli fill "@$F_FIELDS" -- "label" >/dev/null 2>&1
sleep 0.5
find_role_click button "查询" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qE '\\"label\\": \\"批次[0-9]+\\"' "$E2E_SNAP_FILE"; then
  _step "fields-projection" 1
  grep -qE '\\"even\\":' "$E2E_SNAP_FILE" && _step "fields-excludes-other" 0 "仍返回 even 字段" || _step "fields-excludes-other" 1
else
  _step "fields-projection" 0 "投影后未见 label"
fi
shot "fields"

# filter: n>=100 → 结果应只含 100+ 的批次
cli fill "@$F_FIELDS" -- "" >/dev/null 2>&1
cli fill "@$F_FILTER" -- "n>=100" >/dev/null 2>&1
sleep 0.5
find_role_click button "查询" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qE '\\"n\\": 1[0-9][0-9]' "$E2E_SNAP_FILE"; then
  _step "filter-applied" 1
  grep -qE '\\"n\\": ([0-9]|[0-9][0-9]),' "$E2E_SNAP_FILE" && _step "filter-excludes-small" 0 "仍含 n<100 文档" || _step "filter-excludes-small" 1
else
  _step "filter-applied" 0 "过滤后未见 n>=100 文档"
fi
shot "filtered"

# 清空 filter 后恢复列表
cli fill "@$F_FILTER" -- "" >/dev/null 2>&1
sleep 0.4
find_role_click button "查询" >/dev/null 2>&1
sleep 3
snap >/dev/null
grep -qE '批次[0-9]+' "$E2E_SNAP_FILE" && _step "list-restored" 1 || _step "list-restored" 0 "清空后列表未恢复"

collect_page_errors
case_end