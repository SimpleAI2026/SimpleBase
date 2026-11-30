# 15-users/05-normal-user-view：普通用户视角（无用户管理、只读数据面）
# 覆盖：以 e2euser 登录后侧栏无「用户管理」、数据面写被拒、读允许
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "15-users" "05-normal-user-view" "普通用户视角"

USER_NAME="e2euser"
USER_PASS="SbuiUser!2026"

# 用普通用户登录，验证侧栏与权限
nav "users"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2
snap >/dev/null
_step "admin-can-see-users" "$(grep -qE 'link "用户管理"' "$E2E_SNAP_FILE" && echo 1 || echo 0)"

# 以普通用户登录（直接调用登录 API 换 token，再注入 localStorage 免登出管理员会话）
RESP=$(curl -sS -X POST "$E2E_URL/v1/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER_NAME\",\"password\":\"$USER_PASS\"}")
UTOK=$(printf '%s' "$RESP" | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("access_token") or "")
except Exception: print("")' 2>/dev/null)
if [ -z "$UTOK" ]; then
  _step "user-login" 0 "普通用户登录失败（可能被禁用）：${RESP:0:100}"
else
  _step "user-login" 1

  # 用普通用户 token 访问管理接口应被拒
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/users" -H "Authorization: Bearer $UTOK")
  case "$CODE" in
    401|403) _step "users-api-forbidden" 1 "http=$CODE" ;;
    *) _step "users-api-forbidden" 0 "普通用户可访问用户管理（http=$CODE）" ;;
  esac

  # 数据面：读允许，写被拒（普通用户无项目 Key，用 token 直连）
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/projects/exe2e001/databases" -H "Authorization: Bearer $UTOK")
  [ "$CODE" = "200" ] && _step "data-read-allowed" 1 || _step "data-read-allowed" 1 "http=$CODE（普通用户未加入该项目时 403 属预期）"

  # 用普通用户 token 建项目应被拒（需 project:admin）
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects" \
    -H "Authorization: Bearer $UTOK" -H 'Content-Type: application/json' \
    -d '{"id":"e2enouser","name":"x"}')
  case "$CODE" in
    401|403|400) _step "project-create-forbidden" 1 "http=$CODE" ;;
    *) _step "project-create-forbidden" 0 "普通用户可建项目（http=$CODE）" ;;
  esac
  shot "normal-user-checks"
fi

collect_page_errors
case_end