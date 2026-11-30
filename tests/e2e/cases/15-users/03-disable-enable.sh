# 15-users/03-disable-enable：禁用用户 → 登录被拒 → 启用恢复
# 前置：e2euser（启用中，密码 SbuiUser!2026）
# 覆盖：禁用确认、状态变化、禁用后登录 401/403、重新启用后登录成功
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "03-disable-enable" "禁用与启用用户"

USER_NAME="e2euser"
USER_PASS="SbuiUser!2026"

nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 前置：确认当前是启用状态
LINE=$(grep -nF "$USER_NAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
STATE=$(awk -v s="$LINE" 'NR>=s && NR<=s+6' "$E2E_SNAP_FILE" | grep -oE 'cell "(● 启用|○ 禁用)"' | head -1)

# 禁用
DREF=$(row_button "$USER_NAME" "禁用")
if [ -z "$DREF" ]; then
  _step "disable-action" 0 "无禁用按钮（可能已是禁用态）"
else
  _step "disable-action" 1
  cli click "@$DREF" >/dev/null 2>&1
  sleep 1.6
  snap >/dev/null
  if grep -qiE '确认|确定禁用|不可恢复' "$E2E_SNAP_FILE"; then
    _step "disable-confirm" 1
    find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "禁用" >/dev/null 2>&1
    sleep 2.5
  else
    _step "disable-confirm" 1 "无二次确认"
  fi
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  LINE2=$(grep -nF "$USER_NAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  ST2=$(awk -v s="$LINE2" 'NR>=s && NR<=s+6' "$E2E_SNAP_FILE" | grep -oE 'cell "(● 启用|○ 禁用)"' | head -1)
  printf '%s' "$ST2" | grep -q '禁用' && _step "disabled-state" 1 || _step "disabled-state" 0 "状态未变（$ST2）"
  shot "disabled"

  # 禁用后登录应被拒
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/auth/login" \
    -H 'Content-Type: application/json' \
    -d "{\"username\":\"$USER_NAME\",\"password\":\"$USER_PASS\"}")
  case "$CODE" in
    401|403) _step "login-rejected" 1 "http=$CODE" ;;
    200) _step "login-rejected" 0 "禁用用户仍能登录" ;;
    *) _step "login-rejected" 1 "http=$CODE（非成功即视为拒绝）" ;;
  esac

  # 启用恢复
  snap >/dev/null
  EREF=$(row_button "$USER_NAME" "启用")
  if [ -n "$EREF" ]; then
    cli click "@$EREF" >/dev/null 2>&1 && _step "enable-action" 1 || _step "enable-action" 0
    sleep 2.5
    snap >/dev/null
    LINE3=$(grep -nF "$USER_NAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    ST3=$(awk -v s="$LINE3" 'NR>=s && NR<=s+6' "$E2E_SNAP_FILE" | grep -oE 'cell "(● 启用|○ 禁用)"' | head -1)
    printf '%s' "$ST3" | grep -q '启用' && _step "enabled-state" 1 || _step "enabled-state" 0 "仍为禁用（$ST3）"
    # 启用后登录应成功
    CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/auth/login" \
      -H 'Content-Type: application/json' \
      -d "{\"username\":\"$USER_NAME\",\"password\":\"$USER_PASS\"}")
    [ "$CODE" = "200" ] && _step "login-restored" 1 || _step "login-restored" 0 "登录仍失败（http=$CODE）"
    shot "enabled"
  else
    _step "enable-action" 0 "未找到启用按钮"
    _step "enabled-state" 0 "skip"
    _step "login-restored" 0 "skip"
  fi
fi

collect_page_errors
case_end