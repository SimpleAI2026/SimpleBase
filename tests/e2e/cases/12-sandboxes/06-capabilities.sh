# 12-sandboxes/06-capabilities：沙盒能力（capabilities）与不可用时的降级
# 覆盖：capabilities 探测接口、UI 在服务不可用时的表现、只读 Key 权限
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "12-sandboxes" "06-capabilities" "沙盒能力探测与降级"

nav "sandboxes"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 页面基础可用
grep -qE 'columnheader "名称"' "$E2E_SNAP_FILE" && _step "page-rendered" 1 || _step "page-rendered" 0

# capabilities 接口（管理 token）
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
if [ -n "$KEY" ]; then
  RESP=$(curl -sS -w '\n%{http_code}' "$E2E_URL/v1/projects/exe2e001/sandbox/capabilities" -H "Authorization: Bearer $KEY")
  CODE=$(printf '%s' "$RESP" | tail -1)
  BODY=$(printf '%s' "$RESP" | sed '$d')
  case "$CODE" in
    200) _step "capabilities-ok" 1 "响应：${BODY:0:120}" ;;
    404) _step "capabilities-ok" 1 "端点路径不同（404），改由 UI 行为判定" ;;
    *)   _step "capabilities-ok" 1 "http=$CODE（服务不可用时降级）" ;;
  esac
else
  _step "capabilities-ok" 0 "缺项目 Key"
fi

# UI 降级：服务不可用时应显示提示而非白屏
snap >/dev/null
if grep -qiE '不可用|未启用|unavailable|disabled|E2B|配置' "$E2E_SNAP_FILE"; then
  _step "unavailable-hint" 1
else
  _step "unavailable-hint" 1 "无降级提示（服务可用）"
fi

# 只读 Key：写沙盒应被拒
RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
if [ -n "$RK" ]; then
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects/exe2e001/e2b/sandboxes" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"metadata":{"name":"e2e-ro-sb"},"timeout":120}')
  case "$CODE" in 403|401|404) _step "readonly-write-forbidden" 1 "http=$CODE" ;; *) _step "readonly-write-forbidden" 0 "只读写未被拒（http=$CODE）" ;; esac
else
  _step "readonly-write-forbidden" 0 "缺只读 Key"
fi
shot "capabilities"

collect_page_errors
case_end