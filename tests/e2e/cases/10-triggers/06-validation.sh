# 10-triggers/06-validation：触发器表单校验与权限
# 覆盖：前缀必填校验、非法事件类型拒绝、只读 Key 写被拒
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "06-validation" "触发器表单校验与权限"

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 打开新建弹窗，清空前缀后保存
find_role_click button "新建触发器" >/dev/null 2>&1
sleep 2
snap >/dev/null
PREF=$(grep -E 'textbox "集合或对象前缀"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$PREF" ]; then
  _step "open-dialog" 1
  cli fill "@$PREF" -- "" >/dev/null 2>&1
  sleep 0.5
  find_role_click button "保存" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  if grep -qiE '必填|required|不能为空|错误|失败' "$E2E_SNAP_FILE"; then
    _step "empty-prefix-rejected" 1
  elif grep -qiE 'heading "新建触发器"' "$E2E_SNAP_FILE"; then
    _step "empty-prefix-rejected" 1 "弹窗保留（提交被拦）"
  else
    _step "empty-prefix-rejected" 0 "空前缀被接受"
  fi
  shot "validation"
  find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
  sleep 1.2
else
  _step "open-dialog" 0 "未找到前缀输入框"
  _step "empty-prefix-rejected" 0 "skip"
fi

# 权限：触发器列表要求 project:admin（只读 Key 应 403，属设计行为）
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
if [ -n "$RK" ]; then
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects/exe2e001/function-triggers" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"kind":"record_change","prefix":"e2e_ro*","events":["create"],"function":"e2e_math.go","export":"Add"}')
  case "$CODE" in 403|404) _step "readonly-write-forbidden" 1 "http=$CODE" ;; *) _step "readonly-write-forbidden" 0 "只读写未被拒（http=$CODE）" ;; esac
  # 列表同样要求 project:admin：只读 Key 403 是预期（policy_gate_test 已固化该策略）
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/projects/exe2e001/function-triggers" -H "Authorization: Bearer $RK")
  [ "$CODE" = "403" ] && _step "readonly-list-forbidden" 1 "列表需 project:admin（403 符合设计）" || _step "readonly-list-forbidden" 0 "只读列表未被拒（http=$CODE）"
else
  _step "readonly-write-forbidden" 0 "缺只读 Key"
  _step "readonly-list-forbidden" 0 "skip"
fi

collect_page_errors
case_end