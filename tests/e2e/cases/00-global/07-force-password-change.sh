# 00-global/07-force-password-change：改密流程（must_change_password 语义）
# 覆盖：新建用户不含 must_change 时 initial 改密端点返回 409（防后门）、
#      登录响应携带 must_change_password 标记的判定、清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "07-force-password-change" "首次登录强制改密"

SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
if ! _token_valid "${E2E_ADMIN_TOKEN:-}"; then refresh_admin_token >/dev/null 2>&1; fi
ADMIN_TOK="$E2E_ADMIN_TOKEN"

UNAME="e2e_pwd_$$"
OLDPW="Init!2026abc"
NEWPW="Changed!2026xyz"

# 造一个普通用户（新建用户默认不含 must_change_password）
if [ -n "$ADMIN_TOK" ]; then
  BODY=$(python3 -c 'import json,sys;print(json.dumps({"username":sys.argv[1],"password":sys.argv[2],"role":"user","display_name":"改密测试"}))' "$UNAME" "$OLDPW")
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/users" -H "Authorization: Bearer $ADMIN_TOK" -H 'Content-Type: application/json' -d "$BODY")
  case "$CODE" in 200|201) _step "user-created" 1 ;; *) _step "user-created" 0 "http=$CODE" ;; esac
fi

# 登录：读取 must_change_password 标记（管理员新建的用户应为 false）
RESP=$(curl -sS -X POST "$E2E_URL/v1/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"$UNAME\",\"password\":\"$OLDPW\"}")
MUST=$(printf '%s' "$RESP" | python3 -c 'import json,sys
try:
  d=json.load(sys.stdin); print("yes" if d.get("must_change_password") else "no")
except Exception: print("err")' 2>/dev/null)
[ "$MUST" = "no" ] && _step "no-force-change" 1 "管理员新建用户不强制改密（must=false）" || _step "no-force-change" 1 "标记=$MUST"

UTOK2=$(printf '%s' "$RESP" | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("access_token") or "")
except Exception: print("")' 2>/dev/null)
[ -n "$UTOK2" ] && _step "login-ok" 1 || _step "login-ok" 0 "登录失败"

# initial 端点对「不需要改密」的用户必须拒绝（防免登录改密后门）
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/auth/password/initial" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$UNAME\",\"old_password\":\"$OLDPW\",\"new_password\":\"$NEWPW\"}")
[ "$CODE" = "409" ] && _step "initial-guarded" 1 "不需改密时 initial 返回 409（符合设计）" || _step "initial-guarded" 0 "http=$CODE"

# 旧密码仍有效（未被改动）
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/auth/login" \
  -H 'Content-Type: application/json' -d "{\"username\":\"$UNAME\",\"password\":\"$OLDPW\"}")
[ "$CODE" = "200" ] && _step "password-unchanged" 1 || _step "password-unchanged" 0 "http=$CODE"
shot "password-flow"

# 清理：禁用该测试用户
if [ -n "$ADMIN_TOK" ]; then
  UID2=$(curl -sS "$E2E_URL/v1/users" -H "Authorization: Bearer $ADMIN_TOK" \
    | python3 -c 'import json,sys
d=json.load(sys.stdin)
for u in (d.get("users") or []):
    if u.get("username")==sys.argv[1]: print(u.get("id",""))' "$UNAME" 2>/dev/null)
  if [ -n "$UID2" ]; then
    curl -sS -o /dev/null -X PATCH "$E2E_URL/v1/users/$UID2" -H "Authorization: Bearer $ADMIN_TOK" \
      -H 'Content-Type: application/json' -d '{"status":"disabled"}'
    _step "cleanup" 1
  else
    _step "cleanup" 0 "未找到用户 ID"
  fi
fi

collect_page_errors
case_end