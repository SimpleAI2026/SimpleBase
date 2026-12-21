# 03-models/01-tabs：四个页签切换
# 覆盖：模型/MCP/审批队列/Trace 页签、各自内容渲染
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "03-models" "01-tabs" "模型页四页签"

nav "models"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

grep -qE 'tablist "协作群助手审批队列模型MCPTrace 日志"' "$E2E_SNAP_FILE" && _step "tablist" 1 || _step "tablist" 0
for t in 协作群 助手 审批队列 模型 MCP "Trace 日志"; do
  grep -qE "tab \"$t\"" "$E2E_SNAP_FILE" && _step "tab-$t" 1 || _step "tab-$t" 0
done
grep -qE 'tab "模型" \[selected' "$E2E_SNAP_FILE" && _step "default-model-tab" 1 || _step "default-model-tab" 0
shot "models-tab"

# 逐个切换（跳过协作群整屏页，避免离开 /console/agents 后需再切回）
for t in 助手 MCP 审批队列 "Trace 日志" 模型; do
  if find_role_click tab "$t"; then
    sleep 2
    snap >/dev/null
    grep -qE "tab \"$t\" \[selected" "$E2E_SNAP_FILE" && _step "switch-$t" 1 || _step "switch-$t" 0
    shot "tab-$t"
  else
    _step "switch-$t" 0 "点击失败"
  fi
done

collect_page_errors
case_end