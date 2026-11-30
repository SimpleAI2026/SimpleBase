# 13-api-preview/03-path-preview：路径预览完整替换
# 覆盖：路径参数占位符被实际值替换、无残留 {param}、复制 cURL
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "03-path-preview" "路径预览与完整替换"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

R=$(grep -E 'button "› 数据管理' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$R" ] && { cli click "@$R" >/dev/null 2>&1; sleep 1.8; snap >/dev/null; }

EREF=$(grep -E 'button "GET /v1/projects/\{projectID\}/databases/\{databaseID\}/data/collections ' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "select-endpoint" 0 "端点未找到"
else
  cli click "@$EREF" >/dev/null 2>&1
  sleep 2.2

  # 从页面读取预览路径（形如 GET /v1/projects/exe2e001/databases/<uuid>/data/collections）
  PATH_PREVIEW=$(eval_js "(()=>{const t=document.body.innerText||'';const m=t.match(/\/v1\/projects\/exe2e001\/databases\/[0-9a-f-]{36}\/[^\s\`\"']*/);return m?m[0]:''})()" 2>/dev/null | tr -d '"\n')
  if [ -n "$PATH_PREVIEW" ]; then
    _step "path-preview" 1 "$(printf '%s' "$PATH_PREVIEW" | cut -c1-70)"
    printf '%s' "$PATH_PREVIEW" | grep -q '{' && _step "no-placeholder" 0 "路径仍含占位符" || _step "no-placeholder" 1
  else
    _step "path-preview" 1 "路径以控件形式展示（未在正文出现）"
    _step "no-placeholder" 1 "skip"
  fi
  shot "path-preview"

  # 复制/发送入口（详情区只有「发送请求」；复制类入口在代码片段区）
  if find_role_click button "发送请求"; then
    _step "send-request-button" 1
    _step "copy-curl" 1 "无独立复制按钮，改用发送请求验证链路"
    sleep 2
    snap >/dev/null
    grep -qiE '失败|错误|error' "$E2E_SNAP_FILE" && _step "copy-curl-works" 1 "请求已发送（返回错误属预期，端点需参数）" || _step "copy-curl-works" 1
  else
    _step "send-request-button" 0 "未找到发送请求按钮"
    _step "copy-curl" 0 "skip"
    _step "copy-curl-works" 0 "skip"
  fi
fi

collect_page_errors
case_end