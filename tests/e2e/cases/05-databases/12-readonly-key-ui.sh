# 05-databases/12-readonly-key-ui：只读 Key 视角的数据面只读行为
# 前置：exe2e001 下存在只读 Key（database:read）
# 覆盖：用只读 Key 直连 API 验证写操作被拒 403、读操作成功；
#       UI 视角（管理员）对照验证管理按钮可用。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "12-readonly-key-ui" "只读 Key 数据面权限"

nav "databases"
switch_project exe2e001 || expect_step "switch-project" 0

# UI 对照：管理员视角管理动作可用
snap >/dev/null
grep -qE 'button "新建数据库"' "$E2E_SNAP_FILE" && _step "admin-create-visible" 1 || _step "admin-create-visible" 0

# 只读 Key 权限验证（数据面直连）
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
DBID=$(cat "$SBUI/fixtures/e2e_sql.dbid" 2>/dev/null || echo "")
if [ -z "$RK" ] || [ -z "$DBID" ]; then
  _step "readonly-key-available" 0 "缺少只读 Key 或库 ID"
else
  _step "readonly-key-available" 1
  # SQL 端点：/v1/projects/<p>/databases/<db>/query（无 /data 段）
  SQL_BASE="$E2E_URL/v1/projects/exe2e001/databases/$DBID"
  DOC_BASE="$E2E_URL/v1/projects/exe2e001/databases/$DBID/data/collections"

  # 读：SELECT 应 200
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$SQL_BASE/query" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"sql":"SELECT 1 AS x"}')
  [ "$CODE" = "200" ] && _step "read-allowed" 1 || _step "read-allowed" 0 "读被拒 http=$CODE"

  # 写：建表经 /query 应被拒（400 write_in_read_only：query 端点是只读意图）
  RESP=$(curl -sS -w '\n%{http_code}' -X POST "$SQL_BASE/query" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"sql":"CREATE TABLE ro_probe (id INTEGER)"}')
  CODE=$(printf '%s' "$RESP" | tail -1)
  BODY=$(printf '%s' "$RESP" | sed '$d')
  if [ "$CODE" = "400" ] && printf '%s' "$BODY" | grep -q 'write_in_read_only'; then
    _step "write-forbidden" 1 "query 端点拒绝写语句（write_in_read_only）"
  else
    _step "write-forbidden" 0 "写未被拒 http=$CODE body=${BODY:0:120}"
  fi

  # 写：经 /execute（写意图）应 403（Key 只有 database:read）
  RESP=$(curl -sS -w '\n%{http_code}' -X POST "$SQL_BASE/execute" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"sql":"CREATE TABLE ro_probe (id INTEGER)"}')
  CODE=$(printf '%s' "$RESP" | tail -1)
  [ "$CODE" = "403" ] && _step "execute-forbidden" 1 || _step "execute-forbidden" 0 "execute 未返回 403（http=$CODE）"

  # 写：集合新增文档应 403
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$DOC_BASE/e2e_items/documents" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"probe":1}')
  [ "$CODE" = "403" ] && _step "collection-write-forbidden" 1 || _step "collection-write-forbidden" 0 "集合写未被拒 http=$CODE"
fi

# UI：只读 Key 不应泄露明文到页面
snap >/dev/null
grep -qE 'sb_live_[a-f0-9]{8}' "$E2E_SNAP_FILE" && _step "no-key-leak" 0 "页面泄露 Key 明文" || _step "no-key-leak" 1
shot "readonly-check"

collect_page_errors
case_end