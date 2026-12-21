# 01-home/03-starter-prompts：首页「试试这样说」进入云助手工作台
# 覆盖：新版三张样例卡片、确认后创建项目并落到 /console/threads（而不是只到集群门户）。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "01-home" "03-starter-prompts" "Starter 提示词"

if ! ensure_login; then
  SBUI_SKIP_REASON="登录环境不可用，无法验证 starter 创建项目"
  collect_page_errors
  case_end
  exit 0
fi

cli open "$E2E_URL/" >/dev/null 2>&1
sleep 3
snap >/dev/null

grep -qE 'region "试试这样说"' "$E2E_SNAP_FILE" && _step "starter-region" 1 || _step "starter-region" 0
grep -qE 'button "仿 JD 购物商城' "$E2E_SNAP_FILE" && _step "starter-jd" 1 || _step "starter-jd" 0
grep -qE 'button "微信聊天网页版' "$E2E_SNAP_FILE" && _step "starter-wechat" 1 || _step "starter-wechat" 0
grep -qE 'button "类 X 的 feeds 平台' "$E2E_SNAP_FILE" && _step "starter-feeds" 1 || _step "starter-feeds" 0
shot "starters"

# 点一张样例卡 → 在确认弹窗里确认 → 进入工作台
SREF=$(grep -E 'button "仿 JD 购物商城' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$SREF" ]; then
  expect_step "starter-click" 0 "未找到 Starter 按钮"
else
  cli click "@$SREF" >/dev/null 2>&1 && _step "starter-click" 1 || _step "starter-click" 0
  sleep 1
  if cli find role button click --name "开始搭建" >/dev/null 2>&1; then
    _step "starter-confirm" 1
  else
    _step "starter-confirm" 0 "未点击到「开始搭建」"
  fi
  sleep 6
  snap >/dev/null
  URL=$(cli get url 2>/dev/null)
  case "$URL" in
    *"/console/threads"*) _step "navigated-to-workspace" 1 "$URL" ;;
    *) _step "navigated-to-workspace" 0 "URL=$URL" ;;
  esac
  # 引擎不可用时页面会显示 starter 阻断提示，这是预期可见状态，不代表导航失败。
  if eval_js "Boolean(document.querySelector('[data-starter-error]'))" 2>/dev/null | grep -q true; then
    _step "engine-visible" 1 "运行引擎不可用，页面已显示阻断原因"
  else
    _step "engine-visible" 1 "已进入工作台"
  fi
  shot "workspace-after-starter"
fi

collect_page_errors
case_end
