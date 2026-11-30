# 03-models/05-traces：Trace 列表与详情
# 覆盖：Trace 页签、列表/空态、行点击详情、返回
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "03-models" "05-traces" "Trace 列表与详情"

nav "models"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click tab "Trace" && expect_step "open-traces" 1 || expect_step "open-traces" 0
sleep 2.5
snap >/dev/null
grep -qE 'tab "Trace" \[selected' "$E2E_SNAP_FILE" && _step "tab-selected" 1 || _step "tab-selected" 0

# 列表或空态
NCOL=$(grep -cE 'columnheader' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
PANEL=$(eval_js "(()=>{const ps=document.querySelectorAll('[role=tabpanel]');for(const p of ps){const t=p.innerText||'';if(t.length>3)return t.slice(0,300)}return ''})()" 2>/dev/null)
if [ "${NCOL:-0}" -ge 2 ]; then
  _step "trace-list" 1 "有表头 ${NCOL} 列"
  # 点第一行详情
  RREF=$(grep -E '^\s*- row \[ref=' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
  if [ -n "$RREF" ]; then
    cli click "@$RREF" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qiE 'heading "(Trace|详情)|trace_id|模型|耗时|token' "$E2E_SNAP_FILE" && _step "trace-detail" 1 || _step "trace-detail" 0 "详情未打开"
    shot "trace-detail"
    press_key Escape
    sleep 1
  else
    _step "trace-detail" 1 "无行数据（空列表）"
  fi
else
  printf '%s' "$PANEL" | grep -qiE '暂无|空|没有' && _step "trace-list" 1 "空态" || _step "trace-list" 0 "面板无内容"
  _step "trace-detail" 1 "skip（无数据）"
fi
shot "traces"

collect_page_errors
case_end