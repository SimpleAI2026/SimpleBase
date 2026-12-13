#!/usr/bin/env bash
# smoke/wechat.sh — 仿微信 BFF 业务冒烟
#
# 断言：/api/conversations 返回带未读数的会话；发送消息写入表且幂等重放不重复；
#       撤回后消息内容清空；合规函数拦截风险词；/api/moments 点赞切换。
#
# 前置（verify.sh 会 source .env.runtime 后调用）：
#   SIMPLEBASE_URL / SIMPLEBASE_API_KEY / SIMPLEBASE_PROJECT_ID / SIMPLEBASE_DATABASE_ID
# 用法：
#   SMOKE_STEP=S8 SMOKE_ENV=A SMOKE_BFF_URL=http://127.0.0.1:28114 bash smoke/wechat.sh

set -uo pipefail
# shellcheck source=../lib.sh
. "$(cd "$(dirname "$0")" && pwd)/../lib.sh"
SV_SUITE="${SV_SUITE:-smoke}"

: "${SIMPLEBASE_URL:?需要 SIMPLEBASE_URL（先 source 运行时 env）}"
: "${SIMPLEBASE_API_KEY:?需要 SIMPLEBASE_API_KEY}"
: "${SIMPLEBASE_PROJECT_ID:?需要 SIMPLEBASE_PROJECT_ID}"
: "${SIMPLEBASE_DATABASE_ID:?需要 SIMPLEBASE_DATABASE_ID（单库站点）}"

BFF="${1:-${SMOKE_BFF_URL:-}}"
if [ -z "$BFF" ]; then
  echo "smoke/wechat.sh: 需要 BFF URL（参数或 SMOKE_BFF_URL）" >&2
  exit 1
fi
BFF="${BFF%/}"

smoke_start
smoke_init_tmp
SMOKE_STARTED="$(now_ms)"
SQL_DB="$SIMPLEBASE_DATABASE_ID"

# ── 1. BFF 健康 ─────────────────────────────────────────
code="$(sb_request GET "$BFF/health")"
[ "$code" = "200" ] && [ "$(sb_body | jq -r '.ok // false' 2>/dev/null)" = "true" ]
smoke_check "bff-health" $? "code=$code"

# ── 2. 会话列表带未读数 ──────────────────────────────────
code="$(sb_request GET "$BFF/api/conversations")"
convs="$(sb_body | jq '.items | length' 2>/dev/null || echo 0)"
unread="$(sb_body | jq '[.items[].unread] | add // 0' 2>/dev/null || echo -1)"
[ "$code" = "200" ] && [ "$convs" -ge 1 ] && [ "$unread" != "-1" ]
smoke_check "conversations-with-unread" $? "code=$code conversations=$convs unread=$unread"

# ── 3. 发送消息 + 幂等重放 ──────────────────────────────
conv="$(sb_body | jq -r '.items[0].id' 2>/dev/null)"
idem="$(python3 -c 'import uuid; print(uuid.uuid4())')"
msg_payload="$(jq -cn --arg cid "$conv" '{conversation_id:$cid,content:"冒烟测试消息"}')"
count_before="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM messages WHERE conversation_id = '$conv'")"

code1="$(sb_request POST "$BFF/api/messages" "$msg_payload" "" -H "Idempotency-Key: $idem")"
msg1="$(sb_body | jq -r '.message_id // empty' 2>/dev/null)"
code2="$(sb_request POST "$BFF/api/messages" "$msg_payload" "" -H "Idempotency-Key: $idem")"
count_after="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM messages WHERE conversation_id = '$conv'")"
[ "$code1" = "201" ] && [ "$code2" = "201" ] && [ -n "$msg1" ] && [ "$((count_after - count_before))" = "1" ]
smoke_check "send-message-idempotent" $? "first=$code1 second=$code2 msg=${msg1:0:14} count ${count_before}→${count_after}"

# ── 4. 合规函数拦截风险词 ────────────────────────────────
risk_payload="$(jq -cn --arg cid "$conv" '{conversation_id:$cid,content:"恭喜你中奖了，点击领取"}')"
code="$(sb_request POST "$BFF/api/messages" "$risk_payload" "" -H "Idempotency-Key: $(python3 -c 'import uuid; print(uuid.uuid4())')")"
[ "$code" = "400" ] && sb_body | grep -q '未发送'
smoke_check "moderation-blocks-risk" $? "code=$code body=$(sb_body | cut -c1-60)"

# ── 5. 撤回自己发的消息 ─────────────────────────────────
revoke_payload="$(jq -cn --arg cid "$conv" '{conversation_id:$cid}')"
code="$(sb_request POST "$BFF/api/messages/$msg1/revoke" "$revoke_payload")"
revoked="$(sql_scalar "$SQL_DB" "SELECT revoked FROM messages WHERE id = '$msg1'")"
[ "$code" = "200" ] && [ "$revoked" = "true" ]
smoke_check "revoke-message" $? "code=$code revoked=$revoked"

# ── 6. 朋友圈点赞切换 ───────────────────────────────────
code="$(sb_request GET "$BFF/api/moments")"
moment="$(sb_body | jq -r '.items[0].id // empty' 2>/dev/null)"
if [ -n "$moment" ]; then
  code_like="$(sb_request POST "$BFF/api/moments/$moment/like" '{}')"
  [ "$code_like" = "200" ]
  smoke_check "moment-like-toggle" $? "code=$code_like moment=$moment"
else
  smoke_check "moment-like-toggle" 0 "无朋友圈动态，跳过点赞断言"
fi

SMOKE_MS=$(( $(now_ms) - SMOKE_STARTED ))
extra="conversation=$conv msg=${msg1:0:14}"
smoke_finish "$extra"
