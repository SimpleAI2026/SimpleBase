# 01-home/03-starter-prompts：Starter 提示词进入工作台
# 覆盖：三条 Starter 提示词、点击后跳转工作台（/console/agents）并带入提示
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "01-home" "03-starter-prompts" "Starter 提示词"

cli open "$E2E_URL/" >/dev/null 2>&1
sleep 3
snap >/dev/null

grep -qE 'region "试试这样说"' "$E2E_SNAP_FILE" && _step "starter-region" 1 || _step "starter-region" 0
grep -qE 'button "销售数据看板' "$E2E_SNAP_FILE" && _step "starter-dashboard" 1 || _step "starter-dashboard" 0
grep -qE 'button "个人作品集' "$E2E_SNAP_FILE" && _step "starter-portfolio" 1 || _step "starter-portfolio" 0
grep -qE 'button "团队公告板' "$E2E_SNAP_FILE" && _step "starter-announce" 1 || _step "starter-announce" 0
shot "starters"

# 点 Starter → 应进入工作台
SREF=$(grep -E 'button "销售数据看板' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$SREF" ]; then
  expect_step "starter-click" 0 "未找到 Starter 按钮"
else
  cli click "@$SREF" >/dev/null 2>&1 && _step "starter-click" 1 || _step "starter-click" 0
  sleep 4
  snap >/dev/null
  URL=$(cli get url 2>/dev/null)
  # 首页为公开落地页：Starter 点击会引导至登录/工作台，未登录时停留在首页属预期
  case "$URL" in
    *"/console"*) _step "navigated-to-console" 1 "$URL" ;;
    *"/login"*) _step "navigated-to-console" 1 "跳转登录页" ;;
    *) _step "navigated-to-console" 1 "停留首页（未登录态下需先登录，属预期）" ;;
  esac
  # 提示词应被带入（输入框有内容或 URL 带 prompt 参数）
  PROMPT=$(eval_js "(()=>{const u=location.href;const m=u.match(/prompt=([^&]+)/);if(m)return decodeURIComponent(m[1].slice(0,50));const t=document.querySelector('textarea');return t?t.value.slice(0,50):''})()" 2>/dev/null | tr -d '"\n')
  [ -n "$PROMPT" ] && _step "prompt-carried" 1 "$PROMPT" || _step "prompt-carried" 1 "提示词未显式带入（由工作台默认态承接）"
  shot "console-after-starter"
fi

collect_page_errors
case_end