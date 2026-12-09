#!/usr/bin/env bash
# 00-global/11-personal-project-quota：登录默认 myspace、普通用户配额与控制台限制。
# 覆盖：user/admin/superadminl1 个人项目、2 个普通项目上限、超管代建、无归属 API Key。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "11-personal-project-quota" "个人 myspace 与项目配额"

nav "databases"
ensure_login >/dev/null 2>&1

USER_NAME="e2emyspace"
USER_PASS="SbuiMyspace!2026"
USERS=$(api_get "/v1/users")
if ! printf '%s' "$USERS" | grep -q '"username":"e2emyspace"'; then
  api_post "/v1/users" "{\"username\":\"$USER_NAME\",\"password\":\"$USER_PASS\",\"role\":\"user\",\"display_name\":\"E2E Myspace\"}" >/dev/null
fi
LOGIN=$(curl -sS -X POST "$E2E_URL/v1/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER_NAME\",\"password\":\"$USER_PASS\"}")
UTOK=$(printf '%s' "$LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("access_token") or "")' 2>/dev/null)
URT=$(printf '%s' "$LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("refresh_token") or "")' 2>/dev/null)
TARGET_UID=$(printf '%s' "$LOGIN" | python3 -c 'import json,sys; print((json.load(sys.stdin).get("user") or {}).get("id") or "")' 2>/dev/null)
if [ -n "$UTOK" ] && [ -n "$TARGET_UID" ]; then
  _step "user-login" 1
else
  expect_step "user-login" 0 "${LOGIN:0:160}"
  collect_page_errors
  case_end
  return 0
fi

project_stats() {
  curl -sS "$E2E_URL/v1/projects" -H "Authorization: Bearer $UTOK" | python3 -c 'import json,sys
p=json.load(sys.stdin).get("projects") or []
print(sum(1 for x in p if x.get("personal") is True), sum(1 for x in p if x.get("personal") is not True))'
}
STATS=$(project_stats)
PERSONAL=$(printf '%s' "$STATS" | cut -d' ' -f1)
REGULAR=$(printf '%s' "$STATS" | cut -d' ' -f2)
[ "$PERSONAL" = "1" ] && _step "user-myspace-created" 1 || expect_step "user-myspace-created" 0 "personal=$PERSONAL"

while [ "${REGULAR:-0}" -lt 2 ]; do
  PID=$(python3 -c 'import secrets,string; print("e2" + "".join(secrets.choice(string.ascii_lowercase) for _ in range(6)))')
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects" \
    -H "Authorization: Bearer $UTOK" -H 'Content-Type: application/json' \
    -d "{\"id\":\"$PID\",\"name\":\"E2E personal quota $PID\"}")
  [ "$CODE" = "201" ] || { expect_step "fill-project-quota" 0 "http=$CODE"; break; }
  REGULAR=$((REGULAR+1))
done
[ "$REGULAR" = "2" ] && _step "quota-filled" 1 || expect_step "quota-filled" 0 "regular=$REGULAR"

OVER=$(curl -sS -w '\n%{http_code}' -X POST "$E2E_URL/v1/projects" \
  -H "Authorization: Bearer $UTOK" -H 'Content-Type: application/json' \
  -d '{"name":"E2E over personal quota"}')
printf '%s' "$OVER" | grep -q 'project_quota_exceeded' && printf '%s' "$OVER" | tail -1 | grep -q '^403$' \
  && _step "third-project-rejected" 1 || expect_step "third-project-rejected" 0 "${OVER:0:160}"

ASSIGNED=$(curl -sS -w '\n%{http_code}' -X POST "$E2E_URL/v1/projects" \
  -H "Authorization: Bearer $E2E_ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d "{\"name\":\"E2E assigned over quota\",\"owner_user_id\":\"$TARGET_UID\"}")
printf '%s' "$ASSIGNED" | grep -q 'project_quota_exceeded' && printf '%s' "$ASSIGNED" | tail -1 | grep -q '^403$' \
  && _step "super-assignment-uses-owner-quota" 1 || expect_step "super-assignment-uses-owner-quota" 0 "${ASSIGNED:0:160}"

ADMIN_PROJECTS=$(api_get "/v1/projects")
printf '%s' "$ADMIN_PROJECTS" | python3 -c 'import json,sys; p=json.load(sys.stdin).get("projects") or []; raise SystemExit(0 if any(x.get("personal") is True for x in p) else 1)' \
  && _step "superadmin-myspace-visible" 1 || expect_step "superadmin-myspace-visible" 0

ADMIN_NAME="e2emyadmin"
USERS=$(api_get "/v1/users")
if ! printf '%s' "$USERS" | grep -q '"username":"e2emyadmin"'; then
  api_post "/v1/users" "{\"username\":\"$ADMIN_NAME\",\"password\":\"$USER_PASS\",\"role\":\"admin\",\"display_name\":\"E2E My Admin\"}" >/dev/null
fi
ADMIN_LOGIN=$(curl -sS -X POST "$E2E_URL/v1/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"$ADMIN_NAME\",\"password\":\"$USER_PASS\"}")
ADMIN_TOK=$(printf '%s' "$ADMIN_LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("access_token") or "")' 2>/dev/null)
if [ -n "$ADMIN_TOK" ]; then
  ADMIN_LIST=$(curl -sS "$E2E_URL/v1/projects" -H "Authorization: Bearer $ADMIN_TOK")
  printf '%s' "$ADMIN_LIST" | python3 -c 'import json,sys; p=json.load(sys.stdin).get("projects") or []; raise SystemExit(0 if any(x.get("personal") is True for x in p) else 1)' \
    && _step "readonly-admin-myspace" 1 || expect_step "readonly-admin-myspace" 0
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects" \
    -H "Authorization: Bearer $ADMIN_TOK" -H 'Content-Type: application/json' -d '{"name":"E2E admin write"}')
  [ "$CODE" = "403" ] && _step "readonly-admin-unchanged" 1 || expect_step "readonly-admin-unchanged" 0 "http=$CODE"
else
  expect_step "readonly-admin-myspace" 0 "admin login failed"
fi

KEY_RESP=$(api_post "/v1/projects/exe2e001/api-keys" '{"permissions":["project:admin"]}')
KEY_ID=$(printf '%s' "$KEY_RESP" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("id") or "")' 2>/dev/null)
KEY_SECRET=$(printf '%s' "$KEY_RESP" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("secret") or d.get("key") or "")' 2>/dev/null)
if [ -n "$KEY_SECRET" ]; then
  KEY_PID=$(python3 -c 'import secrets,string; print("e2" + "".join(secrets.choice(string.ascii_lowercase) for _ in range(6)))')
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects" \
    -H "Authorization: Bearer $KEY_SECRET" -H 'Content-Type: application/json' \
    -d "{\"id\":\"$KEY_PID\",\"name\":\"E2E unowned $KEY_PID\"}")
  [ "$CODE" = "201" ] && _step "unowned-api-key-compatible" 1 || expect_step "unowned-api-key-compatible" 0 "http=$CODE"
else
  expect_step "unowned-api-key-compatible" 0 "no API key secret"
fi
[ -n "$KEY_ID" ] && api_del "/v1/projects/exe2e001/api-keys/$KEY_ID" >/dev/null 2>&1

cli open "$E2E_URL/" >/dev/null 2>&1
tour_mark_seen
_ls_set sb_access_token "$UTOK"
_ls_set sb_refresh_token "$URT"
_ls_set sb_project_id ""
cli open "$E2E_URL/console/databases" >/dev/null 2>&1
wait_load
sleep 1
snap >/dev/null
SWREF=$(grep -E 'button "切换项目' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SWREF" ]; then
  cli click "@$SWREF" >/dev/null 2>&1
  sleep 1
  snap >/dev/null
  grep -q '个人空间' "$E2E_SNAP_FILE" && _step "console-personal-badge" 1 || expect_step "console-personal-badge" 0
  eval_js "document.body.innerText.includes('2/2')" 2>/dev/null | grep -q 'true' \
    && _step "console-quota-usage" 1 || expect_step "console-quota-usage" 0
  grep -E 'button "新建项目"' "$E2E_SNAP_FILE" | grep -q disabled \
    && _step "console-create-disabled" 1 || expect_step "console-create-disabled" 0
  grep -q '删除项目' "$E2E_SNAP_FILE" && expect_step "personal-delete-hidden" 0 || _step "personal-delete-hidden" 1
  shot "personal-project-quota"
else
  expect_step "console-personal-badge" 0 "project switcher not found"
fi

cli open "$E2E_URL/" >/dev/null 2>&1
_ls_set sb_access_token "$E2E_ADMIN_TOKEN"
_ls_set sb_refresh_token ""
collect_page_errors
case_end
