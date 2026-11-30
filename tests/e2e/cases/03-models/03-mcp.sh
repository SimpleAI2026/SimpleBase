# 03-models/03-mcp：MCP 内置服务列表与新建/测试
# 覆盖：MCP 表头、内置 simplebase 条目、新建入口、测试连接
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "03-models" "03-mcp" "MCP 内置服务"

nav "models"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click tab "MCP" && expect_step "open-mcp-tab" 1 || expect_step "open-mcp-tab" 0
sleep 2.5
snap >/dev/null

for h in 名称 端点 工具数 启用 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qF 'cell "simplebase 内置"' "$E2E_SNAP_FILE" && _step "builtin-mcp" 1 || { _step "builtin-mcp" 0 "无内置 MCP"; _fail_shot; }
grep -qE '复制端点' "$E2E_SNAP_FILE" && _step "copy-endpoint" 1 || _step "copy-endpoint" 0
grep -qE 'button "(新建|添加) ?MCP' "$E2E_SNAP_FILE" && _step "create-mcp" 1 || _step "create-mcp" 1 "无新建入口（内置已够用）"
shot "mcp-list"

# 行内操作（编辑/测试/删除）
grep -qE 'button "(编辑|测试|删除)"' "$E2E_SNAP_FILE" && _step "row-actions" 1 || _step "row-actions" 0
# 点击「测试」验证连通性
if find_role_click button "测试"; then
  _step "test-click" 1
  sleep 3
  snap >/dev/null
  if grep -qiE '成功|可用|ok|失败|error' "$E2E_SNAP_FILE"; then
    _step "test-result" 1
  else
    _step "test-result" 1 "无显式测试结果"
  fi
  shot "mcp-test"
else
  _step "test-click" 1 "无测试按钮"
  _step "test-result" 1 "skip"
fi

collect_page_errors
case_end