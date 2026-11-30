# 00-global/08-account-menu：账号菜单与登出
# 覆盖：账号菜单展开、菜单项、登出后回到登录页、重新登录
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "08-account-menu" "账号菜单与登出"

nav "databases"
ensure_login >/dev/null 2>&1
sleep 1.5
snap >/dev/null

AM=$(grep -E 'button "账号菜单"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$AM" ]; then
  expect_step "account-menu" 0 "未找到账号菜单"
else
  _step "account-menu" 1
  cli click "@$AM" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  MENU_TEXT=$(eval_js "(()=>{const t=document.body.innerText||'';return t.slice(-400)})()" 2>/dev/null)
  printf '%s' "$MENU_TEXT" | grep -qiE '退出|登出|logout' && _step "logout-item" 1 || _step "logout-item" 0
  printf '%s' "$MENU_TEXT" | grep -qiE 'simplebase2026|超管' && _step "user-info-shown" 1 || _step "user-info-shown" 0
  shot "account-menu"

  # 登出
  if find_role_click button "退出登录" || find_role_click button "退出" || find_role_click menuitem "退出登录"; then
    _step "logout-click" 1
    sleep 3
    snap >/dev/null
    if grep -qE 'heading "登录 SimpleBase"' "$E2E_SNAP_FILE"; then
      _step "logged-out" 1
      # 重新登录，恢复后续用例可用状态
      fill_by_label "用户名" "$E2E_ADMIN_USER" >/dev/null 2>&1
      fill_by_label "密码" "$E2E_ADMIN_PASS" >/dev/null 2>&1
      sleep 0.5
      find_role_click button "登录" >/dev/null 2>&1
      BACK=0
      for i in 1 2 3 4 5; do
        sleep 1.5
        snap >/dev/null
        grep -qF "数据管理" "$E2E_SNAP_FILE" && { BACK=1; break; }
      done
      _step "relogin" "$BACK" "重新登录$([ "$BACK" = "1" ] && echo 成功 || echo 失败)"
    else
      _step "logged-out" 0 "未回到登录页"
      _step "relogin" 0 "skip"
    fi
    shot "logout"
  else
    _step "logout-click" 0 "未找到退出按钮"
    _step "logged-out" 0 "skip"
    _step "relogin" 0 "skip"
    press_key Escape
  fi
fi

collect_page_errors
case_end