#!/usr/bin/env bash
# smoke/x-feeds.sh — 仿 X 信息流 BFF 业务冒烟
#
# 断言：/api/timeline 返回关注时间线；发帖写入表且幂等重放不重复；
#       点赞切换两次回到初始状态；话题页返回带该话题的帖子；/api/discover 有话题。
#
# 前置（verify.sh 会 source .env.runtime 后调用）：
#   SIMPLEBASE_URL / SIMPLEBASE_API_KEY / SIMPLEBASE_PROJECT_ID / SIMPLEBASE_DATABASE_ID
# 用法：
#   SMOKE_STEP=S8 SMOKE_ENV=A SMOKE_BFF_URL=http://127.0.0.1:28115 bash smoke/x-feeds.sh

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
  echo "smoke/x-feeds.sh: 需要 BFF URL（参数或 SMOKE_BFF_URL）" >&2
  exit 1
fi
BFF="${BFF%/}"

smoke_start
smoke_init_tmp
SMOKE_STARTED="$(now_ms)"
SQL_DB="$SIMPLEBASE_DATABASE_ID"

# ── 1. BFF 健康 ─────────────────────────────────────────
code="$(sb_request GET "$BFF/health")"
ok="$(sb_body | jq -r '.ok // false' 2>/dev/null)"
[ "$code" = "200" ] && [ "$ok" = "true" ]
smoke_check "bff-health" $? "code=$code"

# ── 2. 关注时间线 ────────────────────────────────────────
code="$(sb_request GET "$BFF/api/timeline?mode=following")"
items="$(sb_body | jq '.items | length' 2>/dev/null || echo 0)"
[ "$code" = "200" ] && [ "$items" -ge 1 ]
smoke_check "timeline-following" $? "code=$code items=$items"

# ── 3. 发帖 + 幂等重放 ──────────────────────────────────
idem="$(python3 -c 'import uuid; print(uuid.uuid4())')"
post_payload="$(jq -cn '{text:"冒烟测试帖子 #SimpleBase"}')"
count_before="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM posts")"

code1="$(sb_request POST "$BFF/api/posts" "$post_payload" "" -H "Idempotency-Key: $idem")"
post_id="$(sb_body | jq -r '.post.id // empty' 2>/dev/null)"
code2="$(sb_request POST "$BFF/api/posts" "$post_payload" "" -H "Idempotency-Key: $idem")"
count_after="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM posts")"
post_ok=0
[ "$code1" = "201" ] && [ "$code2" = "400" ] && [ -n "$post_id" ] && [ "$((count_after - count_before))" = "1" ] && post_ok=1
smoke_check "create-post-idempotent" "$((1 - post_ok))" "first=$code1 second=$code2 post=${post_id:0:10} count ${count_before}→${count_after}"

# ── 4. 点赞切换两次回到初始状态 ──────────────────────────
# 用数据库断言点赞状态，避免在同一个 shell 里反复读临时 body 文件。
code_on="$(sb_request POST "$BFF/api/posts/$post_id/like" '{}')"
likes_on="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM likes WHERE post_id = '$post_id'")"
code_off="$(sb_request POST "$BFF/api/posts/$post_id/like" '{}')"
likes_off="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM likes WHERE post_id = '$post_id'")"
like_ok=0
[ "$code_on" = "200" ] && [ "$likes_on" = "1" ] && [ "$code_off" = "200" ] && [ "$likes_off" = "0" ] && like_ok=1
smoke_check "like-toggle" "$((1 - like_ok))" "on=$likes_on off=$likes_off"

# ── 5. 话题页 ───────────────────────────────────────────
code="$(sb_request GET "$BFF/api/hashtag?name=SimpleBase")"
tag_items="$(sb_body | jq '.items | length' 2>/dev/null || echo 0)"
[ "$code" = "200" ] && [ "$tag_items" -ge 1 ]
smoke_check "hashtag-feed" $? "code=$code items=$tag_items"

# ── 6. 探索页话题与热榜 ─────────────────────────────────
code="$(sb_request GET "$BFF/api/discover")"
topics="$(sb_body | jq '.topics | length' 2>/dev/null || echo 0)"
[ "$code" = "200" ] && [ "$topics" -ge 1 ]
smoke_check "discover-topics" $? "code=$code topics=$topics"

SMOKE_MS=$(( $(now_ms) - SMOKE_STARTED ))
extra="post=${post_id:0:10}"
smoke_finish "$extra"
