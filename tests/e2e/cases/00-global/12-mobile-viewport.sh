# 00-global/12-mobile-viewport：375px 窄屏巡检与移动抽屉行为
# 覆盖：核心控制台路由在 375px 视口下页面根节点不横向溢出；
#       窄屏 Sheet 抽屉点击菜单（含当前已选中项）后自动关闭并露出目标页面。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "12-mobile-viewport" "375px 窄屏巡检与移动抽屉"

nav "dashboard"
ensure_login >/dev/null 2>&1
sleep 1.5
cli set viewport 375 812 >/dev/null 2>&1

# eval_js <js>：在页面内执行并取字符串结果（与 02-agents/10-plan-collapsed 同一原语）
eval_js() {
  local b64
  b64=$(printf '%s' "$1" | base64 | tr -d '\n')
  cli eval -b "$b64" 2>/dev/null | tr -d '"\n'
}

# 抽屉开关检测：移动侧栏 SheetContent 带 data-mobile="true"，关闭时从 DOM 卸载
DRAWER_STATE='(() => document.querySelector("[data-mobile=\"true\"]") ? "open" : "closed")()'

ROUTES="dashboard databases data key-value s3 gofunctions function-triggers cron-jobs sandboxes agents models api-preview logs users"
for r in $ROUTES; do
  nav "$r"
  sleep 1.5
  RES=$(eval_js '(() => document.documentElement.scrollWidth <= 376 ? "ok" : "overflow:" + document.documentElement.scrollWidth)()')
  if [ "$RES" = "ok" ]; then _step "no-overflow-$r" 1; else _step "no-overflow-$r" 0 "${RES:-eval 失败}"; fi
done

# 抽屉点击菜单跳转后自动关闭
nav "dashboard"
sleep 1
if find_role_click button "打开导航"; then
  sleep 1
  RES=$(eval_js "$DRAWER_STATE")
  [ "$RES" = "open" ] && _step "drawer-open" 1 || _step "drawer-open" 0 "$RES"
  if find_role_click link "数据管理"; then
    sleep 2
    URL=$(cli get url 2>/dev/null)
    RES=$(eval_js "$DRAWER_STATE")
    case "$URL" in
      *"/console/databases"*)
        [ "$RES" = "closed" ] && _step "drawer-closed-after-nav" 1 || _step "drawer-closed-after-nav" 0 "state=$RES" ;;
      *) _step "drawer-closed-after-nav" 0 "URL=$URL" ;;
    esac
  else
    _step "drawer-closed-after-nav" 0 "点击菜单失败"
  fi
  # 点击当前已选中项（路由不变）也必须关闭
  if find_role_click button "打开导航"; then
    sleep 1
    if find_role_click link "数据管理"; then
      sleep 1.5
      RES=$(eval_js "$DRAWER_STATE")
      [ "$RES" = "closed" ] && _step "drawer-closed-current-item" 1 || _step "drawer-closed-current-item" 0 "state=$RES"
    else
      _step "drawer-closed-current-item" 0 "点击当前项失败"
    fi
  else
    _step "drawer-closed-current-item" 0 "再次打开抽屉失败"
  fi
else
  _step "drawer-open" 0 "顶栏打开导航按钮不可用"
  _step "drawer-closed-after-nav" 0 "skip"
  _step "drawer-closed-current-item" 0 "skip"
fi
shot "mobile-viewport"

# 恢复桌面视口，避免污染后续用例
cli set viewport 1280 720 >/dev/null 2>&1
collect_page_errors
case_end
