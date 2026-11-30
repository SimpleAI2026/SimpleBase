# 13-api-preview/02-params-autofill：参数自动填充（projectID / databaseID）
# 覆盖：路径参数自动带出当前项目与库、查询字符串编辑、切换端点后重填
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "02-params-autofill" "参数自动填充"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 展开数据管理并选一个带 databaseID 的端点
R=$(grep -E 'button "› 数据管理' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$R" ] && { cli click "@$R" >/dev/null 2>&1; sleep 1.8; snap >/dev/null; }

EREF=$(grep -E 'button "(GET|POST) /v1/projects/\{projectID\}/databases/\{databaseID\}/data/collections ' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "select-endpoint" 0 "未找到带 databaseID 的端点"
else
  cli click "@$EREF" >/dev/null 2>&1 && _step "select-endpoint" 1 || _step "select-endpoint" 0
  sleep 2.2
  snap >/dev/null
  # 路径参数自动填充：projectID=exe2e001，databaseID 为 UUID
  grep -E 'combobox "projectID"\]: exe2e001' "$E2E_SNAP_FILE" && _step "autofill-project" 1 || {
    grep -E 'combobox "projectID"' "$E2E_SNAP_FILE" | grep -q 'exe2e001' && _step "autofill-project" 1 || _step "autofill-project" 0 "projectID 未自动填充"
  }
  grep -E 'combobox "databaseID"' "$E2E_SNAP_FILE" | grep -qE '[0-9a-f]{8}-[0-9a-f]{4}' && _step "autofill-database" 1 || _step "autofill-database" 0 "databaseID 未自动填充"
  grep -F 'textbox "limit=' "$E2E_SNAP_FILE" && _step "query-string-edit" 1 || _step "query-string-edit" 0
  shot "params"

  # 页签：调用 / 设置
  grep -qE 'tab "调用"' "$E2E_SNAP_FILE" && _step "tab-invoke" 1 || _step "tab-invoke" 0
  grep -qE 'tab "设置"' "$E2E_SNAP_FILE" && _step "tab-settings" 1 || _step "tab-settings" 0

  # 点「设置」页签
  find_role_click tab "设置" >/dev/null 2>&1
  sleep 1.8
  snap >/dev/null
  grep -qE 'tab "设置" \[selected' "$E2E_SNAP_FILE" && _step "tab-switch" 1 || _step "tab-switch" 0
  shot "settings-tab"
  find_role_click tab "调用" >/dev/null 2>&1
  sleep 1.5
fi

collect_page_errors
case_end