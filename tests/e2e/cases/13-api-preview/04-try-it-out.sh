# 13-api-preview/04-try-it-out：发送请求（try-it-out）
# 覆盖：GET 端点直接发送得到响应、响应区展示、状态码
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "04-try-it-out" "发送请求 try-it-out"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

R=$(grep -E 'button "› 数据管理' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$R" ] && { cli click "@$R" >/dev/null 2>&1; sleep 1.8; snap >/dev/null; }

# 选一个无必填路径参数的 GET 端点：/v1/projects/{projectID}/databases/{databaseID}/schema（两参数已自动填）
EREF=$(grep -E 'button "GET /v1/projects/\{projectID\}/databases/\{databaseID\}/schema ' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "select-endpoint" 0 "未找到 schema 端点"
else
  cli click "@$EREF" >/dev/null 2>&1 && _step "select-endpoint" 1 || _step "select-endpoint" 0
  sleep 2.2
  snap >/dev/null
  grep -qE 'button "发送请求"' "$E2E_SNAP_FILE" && _step "try-it-out-button" 1 || _step "try-it-out-button" 0

  find_role_click button "发送请求" >/dev/null 2>&1
  RESULT=0; BODY=""
  for i in 1 2 3 4 5 6; do
    sleep 1.5
    BODY=$(eval_js "(()=>{const ps=Array.from(document.querySelectorAll('pre'));for(const p of ps){const t=p.innerText||'';if(t.length>10)return t.slice(0,200)}return ''})()" 2>/dev/null)
    [ -n "$BODY" ] && { RESULT=1; break; }
    snap >/dev/null
    grep -qiE '状态|status|[0-9]{3}' "$E2E_SNAP_FILE" && { RESULT=1; break; }
  done
  if [ "$RESULT" = "1" ]; then
    _step "response-shown" 1 "$(printf '%s' "$BODY" | tr -d '\n' | cut -c1-50)"
  else
    _step "response-shown" 0 "无响应内容"
  fi
  shot "try-it-out"
fi

collect_page_errors
case_end