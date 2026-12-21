# 02-agents/11-mobile-workspace：375px 窄屏云助手工作台
# 覆盖：进入会话后左栏导航自动收起、输入框在视口内可达；展开导航再选会话后重新收起；
#       375/1280 下 ready/unknown/blocked 三态仍保持输入区在视口内；页签切换位置稳定。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "11-mobile-workspace" "窄屏云助手工作台"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
MARK="e2e-mobile-$$"

api() { curl -sS -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' "$@"; }

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3

THREAD=$(api -X POST "$E2E_URL/v1/projects/exe2e001/agent-threads" \
  -d "$(python3 -c 'import json,sys;print(json.dumps({"title":sys.argv[1],"tag_id":"general","dispatch_mode":"collaborative","thread_kind":"chat"}))' "mobile-ws-$MARK")" \
  | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
[ -n "$THREAD" ] && _step "thread-created" 1 || _step "thread-created" 0 "造会话失败"

eval_js() {
  local b64
  b64=$(printf '%s' "$1" | base64 | tr -d '\n')
  cli eval -b "$b64" 2>/dev/null | tr -d '"\n'
}

if [ -n "$THREAD" ]; then
  cli set viewport 375 812 >/dev/null 2>&1
  cli open "$E2E_URL/console/threads?thread=$THREAD&tag=general" >/dev/null 2>&1
  sleep 4

  # 深链进入会话：导航收起为摘要条；输入框完整落在视口内（无需先滚过导航列表）
  JS='(() => {
    const expand = document.querySelector("[data-nav-expand]");
    const nav = document.querySelector("[data-workspace-nav]");
    const ta = document.querySelector("textarea");
    if (!expand || !nav || !ta) return "missing:expand=" + !!expand + ",nav=" + !!nav + ",textarea=" + !!ta;
    const navHidden = getComputedStyle(nav).display === "none";
    const r = ta.getBoundingClientRect();
    const inViewport = r.top >= 0 && r.bottom <= window.innerHeight;
    return navHidden && inViewport ? "ok" : "navHidden=" + navHidden + ",inViewport=" + inViewport + ",bottom=" + Math.round(r.bottom) + ",vh=" + window.innerHeight;
  })()'
  RES=$(eval_js "$JS")
  [ "$RES" = "ok" ] && _step "collapsed-and-composer-visible" 1 || _step "collapsed-and-composer-visible" 0 "$RES"

  # 展开摘要条 → 导航恢复
  eval_js '(() => { const b = document.querySelector("[data-nav-expand]"); if (b) b.click(); return "clicked"; })()' >/dev/null
  sleep 1
  RES=$(eval_js '(() => { const nav = document.querySelector("[data-workspace-nav]"); return nav && getComputedStyle(nav).display !== "none" ? "visible" : "hidden"; })()')
  [ "$RES" = "visible" ] && _step "nav-expanded-on-demand" 1 || _step "nav-expanded-on-demand" 0 "$RES"

  # 再选会话（含当前已选中项）→ 重新收起
  CLICK_THREAD="(() => { const b = document.querySelector('[data-sidebar-thread=\"$THREAD\"]'); if (!b) return 'missing'; b.click(); return 'clicked'; })()"
  RES=$(eval_js "$CLICK_THREAD")
  if [ "$RES" = "clicked" ]; then
    sleep 1.5
    RES=$(eval_js '(() => { const nav = document.querySelector("[data-workspace-nav]"); return nav && getComputedStyle(nav).display === "none" ? "collapsed" : "visible"; })()')
    [ "$RES" = "collapsed" ] && _step "nav-collapses-after-reselect" 1 || _step "nav-collapses-after-reselect" 0 "$RES"
  else
    _step "nav-collapses-after-reselect" 0 "会话行未找到"
  fi
  shot "mobile-workspace"

  # 无提示 / unknown / blocked 三种能力状态 × 手机与桌面宽度：
  # 固定可视角高度的 flex 壳必须给能力提示留位，输入框仍完整落在视口内。
  CAP_URL="**/agent-workspace-capabilities"
  READY_BODY='{"protocol_version":4,"acp_enabled":true,"acp_ready":true,"acp_detail":"executor_injected","llm_configured":true,"runtime":"codex-acp","max_instruction":0,"confirm_policy":[],"thread_kinds":["chat"]}'
  BLOCKED_BODY='{"protocol_version":4,"acp_enabled":false,"acp_ready":false,"acp_detail":"disabled","llm_configured":true,"runtime":"codex-acp","max_instruction":0,"confirm_policy":[],"thread_kinds":["chat"]}'
  check_composer_fit() {
    local label="$1" res
    res=$(eval_js '(() => {
      const ta = document.querySelector("textarea");
      if (!ta) return "missing-textarea";
      const r = ta.getBoundingClientRect();
      const visible = r.top >= 0 && r.bottom <= window.innerHeight && r.width > 0 && r.height > 0;
      const noOverflow = document.documentElement.scrollWidth <= window.innerWidth + 1;
      return visible && noOverflow ? "ok" : "visible=" + visible + ",overflow=" + !noOverflow + ",bottom=" + Math.round(r.bottom) + ",vh=" + window.innerHeight;
    })()')
    [ "$res" = "ok" ] && _step "$label" 1 || _step "$label" 0 "$res"
  }
  for VIEW in "375 812" "1280 720"; do
    set -- $VIEW
    VPW="$1"; VPH="$2"
    cli set viewport "$VPW" "$VPH" >/dev/null 2>&1
    for STATE in ready unknown blocked; do
      case "$STATE" in
        ready) cli_ok network route "$CAP_URL" --body "$READY_BODY" ;;
        unknown) cli_ok network route "$CAP_URL" --abort ;;
        blocked) cli_ok network route "$CAP_URL" --body "$BLOCKED_BODY" ;;
      esac
      cli open "$E2E_URL/console/threads?thread=$THREAD&tag=general" >/dev/null 2>&1
      sleep 2.5
      case "$STATE" in
        ready) NOTICE_SEL='[data-agent-engine-unknown],[data-agent-engine-unavailable],[data-agent-version-mismatch]' ;;
        unknown) NOTICE_SEL='[data-agent-engine-unknown]' ;;
        blocked) NOTICE_SEL='[data-agent-engine-unavailable]' ;;
      esac
      RES=$(eval_js "(() => document.querySelector('$NOTICE_SEL') ? 'present' : 'missing')()")
      if [ "$STATE" = "ready" ]; then
        [ "$RES" = "missing" ] && _step "layout-${VPW}-${STATE}-notice" 1 || _step "layout-${VPW}-${STATE}-notice" 0 "无提示状态下仍出现能力提示"
      else
        [ "$RES" = "present" ] && _step "layout-${VPW}-${STATE}-notice" 1 || _step "layout-${VPW}-${STATE}-notice" 0 "未出现 $STATE 提示"
      fi
      check_composer_fit "layout-${VPW}-${STATE}-composer"
      if [ "$STATE" = "unknown" ]; then
        # 恢复能力端点后点提示里的重试，unknown 必须消失且工作台继续可用。
        cli_ok network unroute "$CAP_URL"
        cli_ok network route "$CAP_URL" --body "$READY_BODY"
        eval_js '(() => { const b = document.querySelector("[data-agent-engine-retry]"); if (b) b.click(); return "clicked"; })()' >/dev/null
        sleep 1.5
        RES=$(eval_js '(() => document.querySelector("[data-agent-engine-unknown]") ? "present" : "missing")()')
        [ "$RES" = "missing" ] && _step "layout-${VPW}-unknown-retry" 1 || _step "layout-${VPW}-unknown-retry" 0 "重试后仍显示 unknown"
      fi
      cli_ok network unroute "$CAP_URL"
    done
  done
  # 上面的 abort/网络 mock 会制造浏览器层网络错误，不代表页面缺陷；清掉后继续用真实端点收尾。
  cli errors --clear >/dev/null 2>&1 || true

  # 页签切换布局：集群与工作台共用的页签行必须保持同一垂直位置。
  tabs_top() {
    eval_js '(() => {
      const el = document.querySelector("[data-agent-console-tabs]");
      return el ? Math.round(el.getBoundingClientRect().top) : "missing";
    })()'
  }
  for VIEW in "375 812" "1280 720"; do
    set -- $VIEW
    VPW="$1"; VPH="$2"
    cli set viewport "$VPW" "$VPH" >/dev/null 2>&1
    cli open "$E2E_URL/console/threads?thread=$THREAD&tag=general" >/dev/null 2>&1
    sleep 2.5
    Y_WORK=$(tabs_top)
    eval_js '(() => { const b = document.querySelector("[data-agent-tab=\"fleet\"]"); if (b) b.click(); return "ok"; })()' >/dev/null
    sleep 2
    Y_FLEET=$(tabs_top)
    eval_js '(() => { const b = document.querySelector("[data-agent-tab=\"workspace\"]"); if (b) b.click(); return "ok"; })()' >/dev/null
    sleep 2
    Y_BACK=$(tabs_top)
    if [ "$Y_WORK" = "$Y_FLEET" ] && [ "$Y_FLEET" = "$Y_BACK" ] && [ "$Y_WORK" != "missing" ]; then
      _step "tabs-stable-${VPW}" 1 "top=$Y_WORK"
    else
      _step "tabs-stable-${VPW}" 0 "workspace=$Y_WORK fleet=$Y_FLEET back=$Y_BACK"
    fi
  done

  # 会话深链与旧入口兼容：path 深链归一化到 query；旧 /console/agents?thread= 重定向到工作台并保留参数。
  cli set viewport 1280 720 >/dev/null 2>&1
  cli open "$E2E_URL/console/threads/$THREAD" >/dev/null 2>&1
  sleep 2.5
  URL=$(cli get url 2>/dev/null)
  case "$URL" in
    *"/console/threads"*"thread=$THREAD"*) _step "thread-path-deep-link" 1 "$URL" ;;
    *) _step "thread-path-deep-link" 0 "URL=$URL" ;;
  esac

  cli open "$E2E_URL/console/agents?thread=$THREAD&tag=general" >/dev/null 2>&1
  sleep 2.5
  URL=$(cli get url 2>/dev/null)
  case "$URL" in
    *"/console/threads"*"thread=$THREAD"*) _step "legacy-thread-redirect" 1 "$URL" ;;
    *) _step "legacy-thread-redirect" 0 "URL=$URL" ;;
  esac

  cli open "$E2E_URL/console/agents?starter=jd" >/dev/null 2>&1
  sleep 2.5
  URL=$(cli get url 2>/dev/null)
  case "$URL" in
    *"/console/threads"*) _step "legacy-starter-redirect" 1 "$URL" ;;
    *) _step "legacy-starter-redirect" 0 "URL=$URL" ;;
  esac

  cli set viewport 1280 720 >/dev/null 2>&1
  api -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$THREAD"
fi

collect_page_errors
case_end
