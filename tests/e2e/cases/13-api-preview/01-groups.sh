# 13-api-preview/01-groups：端点分组折叠与搜索
# 覆盖：分组列表、展开/折叠、搜索过滤
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "01-groups" "端点分组与搜索"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 分组按钮（带数量）
NGROUP=$(grep -cE 'button "› ' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NGROUP:-0}" -ge 5 ] && _step "groups-listed" 1 "共 ${NGROUP} 个分组" || { _step "groups-listed" 0 "分组不足（${NGROUP:-0}）"; _fail_shot; }
grep -qE 'button "› Key-Value [0-9]+"' "$E2E_SNAP_FILE" && _step "group-kv" 1 || _step "group-kv" 0
grep -qE 'button "› 数据管理 [0-9]+"' "$E2E_SNAP_FILE" && _step "group-data" 1 || _step "group-data" 0
grep -qE 'button "› 云函数与自动化 [0-9]+"' "$E2E_SNAP_FILE" && _step "group-functions" 1 || _step "group-functions" 0
grep -qE 'textbox "搜索端点"' "$E2E_SNAP_FILE" && _step "search-input" 1 || _step "search-input" 0
shot "groups"

# 折叠态 → 展开 Key-Value 分组
KVREF=$(grep -E 'button "› Key-Value' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$KVREF" ]; then
  cli click "@$KVREF" >/dev/null 2>&1
  sleep 1.5
  snap >/dev/null
  # 展开后出现端点条目（含 GET/POST 等）
  grep -qE 'button "(GET|POST|PUT|DELETE|PATCH) ' "$E2E_SNAP_FILE" && _step "group-expanded" 1 || _step "group-expanded" 0 "展开后无端点条目"
  shot "expanded"
else
  _step "group-expanded" 0 "未找到 Key-Value 分组"
fi

# 搜索过滤
SREF=$(grep -E 'textbox "搜索端点"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SREF" ]; then
  cli fill "@$SREF" -- "cron-jobs" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qF "cron-jobs" "$E2E_SNAP_FILE" && _step "search-filters" 1 || _step "search-filters" 0 "搜索未生效"
  grep -qE 'button "› 云助手与 MCP' "$E2E_SNAP_FILE" && _step "search-hides-others" 0 "搜索后仍显示无关分组" || _step "search-hides-others" 1
  shot "search"
  cli fill "@$SREF" -- "" >/dev/null 2>&1
  sleep 1.5
else
  _step "search-filters" 0 "skip"
  _step "search-hides-others" 0 "skip"
fi

collect_page_errors
case_end