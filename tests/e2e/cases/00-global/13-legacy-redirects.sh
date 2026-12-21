# 00-global/13-legacy-redirects：旧根路径兼容重定向
# 覆盖：/gofunctions、/runs 等没有 /console 前缀的旧路径（书签、外链、历史文档）应重定向到控制台对应页面，
#       保留 query 与 hash，页面有内容而不是空白；新旧路径同样可用。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "13-legacy-redirects" "旧根路径重定向"

nav "dashboard"
ensure_login >/dev/null 2>&1
sleep 1

# check_redirect <step 名> <旧路径> <最终 URL 须包含的片段> [最终 URL 还须包含的片段，如保留的 query]
check_redirect() {
  local name="$1" old="$2" want="$3" want2="${4:-}" url body
  cli open "$E2E_URL$old" >/dev/null 2>&1
  wait_load
  sleep 2.5
  url=$(cli get url 2>/dev/null)
  case "$url" in
    *"$want"*) ;;
    *) expect_step "$name-url" 0 "期望含 $want，实际 $url"; return 1 ;;
  esac
  if [ -n "$want2" ]; then
    case "$url" in
      *"$want2"*) ;;
      *) expect_step "$name-url" 0 "重定向丢失 $want2，实际 $url"; return 1 ;;
    esac
  fi
  _step "$name-url" 1
  # 不是空白页：主内容区有文字（重定向失败时落在无匹配路由，内容区为空）
  body=$(eval_js "(((document.querySelector('main')||document.body).innerText)||'').trim().length" 2>/dev/null | tr -d '"\n ')
  if [ "${body:-0}" -gt 20 ] 2>/dev/null; then
    _step "$name-content" 1
  else
    expect_step "$name-content" 0 "页面内容为空（len=${body:-?}）"
  fi
}

check_redirect "gofunctions" "/gofunctions" "/console/gofunctions"
check_redirect "gofunctions-query" "/gofunctions?x=1" "/console/gofunctions" "x=1"
check_redirect "runs" "/runs" "/console/agent-runs"
check_redirect "runs-query" "/runs?status=failed" "/console/agent-runs" "status=failed"
shot "legacy-redirects"

# 新路径本身仍可直接访问
check_redirect "console-runs" "/console/runs" "/console/agent-runs"

collect_page_errors
case_end
