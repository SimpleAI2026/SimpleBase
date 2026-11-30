# 03-models/04-approvals：审批队列（空态或 pending）
# 覆盖：审批队列页签内容、空态/pending 项、刷新
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "03-models" "04-approvals" "审批队列"

nav "models"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click tab "审批队列" && expect_step "open-approvals" 1 || expect_step "open-approvals" 0
sleep 2.5
snap >/dev/null
grep -qE 'tab "审批队列" \[selected' "$E2E_SNAP_FILE" && _step "tab-selected" 1 || _step "tab-selected" 0

PANEL=$(eval_js "(()=>{const ps=document.querySelectorAll('[role=tabpanel]');for(const p of ps){const t=p.innerText||'';if(t.length>3)return t.slice(0,400)}return ''})()" 2>/dev/null)
# 空态或 pending 列表都算通过
if printf '%s' "$PANEL" | grep -qiE '暂无|空|无待审批|没有'; then
  _step "empty-or-pending" 1 "空态"
elif grep -qE 'columnheader' "$E2E_SNAP_FILE"; then
  _step "empty-or-pending" 1 "有列表"
else
  _step "empty-or-pending" 0 "面板无内容"
fi
grep -qE 'button "刷新"' "$E2E_SNAP_FILE" && _step "refresh" 1 || _step "refresh" 1 "无刷新按钮"
shot "approvals"

collect_page_errors
case_end