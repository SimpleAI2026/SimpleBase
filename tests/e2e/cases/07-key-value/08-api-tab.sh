# 07-key-value/08-api-tab：API 页签 — 各类型 curl 片段与复制
# 覆盖：API 页签、六种类型子页签、curl 片段与复制按钮、调用示例
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "08-api-tab" "API 页签 curl 片段"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5
snap >/dev/null

# 切到 API 页签
if find_role_click tab "API"; then
  _step "open-api-tab" 1
else
  _step "open-api-tab" 0 "API 页签点击失败"
fi
sleep 2
snap >/dev/null
grep -qE 'tab "API" \[selected' "$E2E_SNAP_FILE" && _step "api-tab-selected" 1 || _step "api-tab-selected" 0

# 六个类型子页签
for t in Key String Hash List Set ZSet; do
  grep -qE "tab \"$t\"" "$E2E_SNAP_FILE" && _step "subtab-$t" 1 || _step "subtab-$t" 0
done
grep -qE 'button "复制"' "$E2E_SNAP_FILE" && _step "copy-button" 1 || _step "copy-button" 0
shot "api-tab"

# 逐类型检查 curl 片段（tabpanel 内应出现 curl 或请求示意）
for t in Key String Hash List Set ZSet; do
  find_role_click tab "$t" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if grep -qiE 'curl|POST|GET|DELETE|/v1/projects' "$E2E_SNAP_FILE"; then
    _step "snippet-$t" 1
  else
    _step "snippet-$t" 0 "未见到请求片段"
  fi
done
shot "api-snippet"

# 复制按钮可用（不校验剪贴板内容，只看点击无报错）
snap >/dev/null
if find_role_click button "复制"; then
  sleep 1
  snap >/dev/null
  grep -qiE '复制失败|失败' "$E2E_SNAP_FILE" && _step "copy-works" 0 "复制报错" || _step "copy-works" 1
else
  _step "copy-works" 0 "复制按钮点击失败"
fi

# 回到数据页签
find_role_click tab "数据" >/dev/null 2>&1
sleep 1.5
snap >/dev/null
grep -qE 'tab "数据" \[selected' "$E2E_SNAP_FILE" && _step "back-to-data" 1 || _step "back-to-data" 0

collect_page_errors
case_end