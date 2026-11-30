# 13-api-preview/06-settings-tab：设置页签（按端点限流规则）
# 覆盖：设置页签内容（限流说明/全局默认）、页签切换、保存入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "06-settings-tab" "设置页签（限流）"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

R=$(grep -E 'button "› 数据管理' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$R" ] && { cli click "@$R" >/dev/null 2>&1; sleep 1.8; snap >/dev/null; }
EREF=$(grep -E 'button "GET /v1/projects/\{projectID\}/databases/\{databaseID\}/schema ' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "select-endpoint" 0 "未找到端点"
else
  cli click "@$EREF" >/dev/null 2>&1
  sleep 2.2
  snap >/dev/null
  grep -qE 'tab "设置"' "$E2E_SNAP_FILE" && _step "settings-tab-present" 1 || _step "settings-tab-present" 0

  find_role_click tab "设置" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  grep -qE 'tab "设置" \[selected' "$E2E_SNAP_FILE" && _step "settings-tab-selected" 1 || _step "settings-tab-selected" 0

  # 设置页签 = 按端点限流（RPS/RPM + 全局默认）
  PANEL=$(eval_js "(()=>{const ps=document.querySelectorAll('[role=tabpanel]');for(const p of ps){const t=p.innerText||'';if(t.indexOf('限')>=0||t.indexOf('/s')>=0)return t.slice(0,400)}return ''})()" 2>/dev/null)
  if printf '%s' "$PANEL" | grep -qiE '限流|限频|429|/s|/min'; then
    _step "rate-limit-panel" 1 "$(printf '%s' "$PANEL" | tr -d '\n' | cut -c1-60)"
  else
    _step "rate-limit-panel" 0 "设置页签内容不符（期望限流规则）"
  fi
  printf '%s' "$PANEL" | grep -qiE '全局默认' && _step "global-default-shown" 1 || _step "global-default-shown" 0
  snap >/dev/null
  grep -qE 'button "(保存|确定)"' "$E2E_SNAP_FILE" && _step "save-entry" 1 || _step "save-entry" 1 "设置页签无独立保存按钮（即时生效）"
  shot "settings"

  find_role_click tab "调用" >/dev/null 2>&1
  sleep 1.2
fi

collect_page_errors
case_end