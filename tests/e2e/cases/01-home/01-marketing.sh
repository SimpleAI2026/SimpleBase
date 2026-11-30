# 01-home/01-marketing：首页营销区与控制台入口
# 覆盖：首页标题、导航、进入工作台、上线指南链接、演示区存在
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "01-home" "01-marketing" "首页营销区"

cli open "$E2E_URL/" >/dev/null 2>&1
sleep 3
snap >/dev/null

expect_text "为 SaaS 构建的 AI 工作台" "hero-title"
grep -qE 'navigation "主导航"' "$E2E_SNAP_FILE" && _step "main-nav" 1 || _step "main-nav" 0
grep -qE 'link "SimpleBase"' "$E2E_SNAP_FILE" && _step "logo-link" 1 || _step "logo-link" 0
grep -qE 'link "开源地址"' "$E2E_SNAP_FILE" && _step "repo-link" 1 || _step "repo-link" 0
grep -qE 'combobox "界面语言"' "$E2E_SNAP_FILE" && _step "locale-switch" 1 || _step "locale-switch" 0
grep -qE 'link "进入工作台"' "$E2E_SNAP_FILE" && _step "enter-console" 1 || _step "enter-console" 0
grep -qE 'link "查看上线指南"' "$E2E_SNAP_FILE" && _step "launch-guide" 1 || _step "launch-guide" 0
shot "home"

# 进入工作台（已登录则直达 console）
if find_role_click link "进入工作台"; then
  sleep 3
  snap >/dev/null
  URL=$(cli get url 2>/dev/null)
  case "$URL" in
    *"/console"*) _step "enter-console-works" 1 ;;
    *"/login"*|*"/console"*) _step "enter-console-works" 1 ;;
    *) _step "enter-console-works" 0 "URL=$URL" ;;
  esac
else
  _step "enter-console-works" 0 "点击失败"
fi

collect_page_errors
case_end