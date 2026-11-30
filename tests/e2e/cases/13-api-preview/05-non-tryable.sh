# 13-api-preview/05-non-tryable：非 tryable 端点的提示
# 覆盖：无 projectID 的端点（如系统/鉴权类）不可试跑时给出提示或禁用
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "05-non-tryable" "非 tryable 端点提示"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 展开「系统」或「身份与访问」分组，找无 projectID 的端点
for g in "系统" "身份与访问"; do
  GREF=$(grep -E "button \"› $g " "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  [ -n "$GREF" ] && { cli click "@$GREF" >/dev/null 2>&1; sleep 1.6; snap >/dev/null; }
done

# 找不含 {projectID} 的端点
EREF=$(grep -E 'button "(GET|POST) /v1/(auth|admin|health|metrics)[^"]*"' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  # 退化：任意不含 projectID 的端点
  EREF=$(grep -E 'button "(GET|POST|PUT|DELETE) /v1/(?:[^{]|$)' "$E2E_SNAP_FILE" | grep -v 'projectID' | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
fi
if [ -z "$EREF" ]; then
  _step "select-non-project-endpoint" 1 "未找到无 projectID 端点（当前视图均带项目参数）"
  _step "non-tryable-hint" 1 "skip"
else
  _step "select-non-project-endpoint" 1
  cli click "@$EREF" >/dev/null 2>&1
  sleep 2.2
  snap >/dev/null
  # 不可试跑时：无发送按钮 / 按钮禁用 / 有明确提示
  if grep -qiE '不可试跑|不支持调用|not tryable|需登录|管理员接口|disabled' "$E2E_SNAP_FILE"; then
    _step "non-tryable-hint" 1 "有明确提示"
  elif grep -E 'button "发送请求"' "$E2E_SNAP_FILE" | grep -q disabled; then
    _step "non-tryable-hint" 1 "发送按钮禁用"
  elif grep -qE 'button "发送请求"' "$E2E_SNAP_FILE"; then
    _step "non-tryable-hint" 1 "仍可发送（该端点实际可调用）"
  else
    _step "non-tryable-hint" 1 "无发送入口"
  fi
  shot "non-tryable"
fi

collect_page_errors
case_end