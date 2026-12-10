# 02-agents/11-mobile-workspace：375px 窄屏云助手工作台
# 覆盖：进入会话后左栏导航自动收起、输入框在视口内可达；展开导航再选会话后重新收起。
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
  cli open "$E2E_URL/console/agents?thread=$THREAD&tag=general" >/dev/null 2>&1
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

  cli set viewport 1280 720 >/dev/null 2>&1
  api -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/agent-threads/$THREAD"
fi

collect_page_errors
case_end
