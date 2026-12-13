#!/usr/bin/env bash
# smoke/jd.sh — 仿京东 BFF 业务冒烟
#
# 断言：/api/home 返回分类、秒杀与品牌墙；/api/products 按价格区间与评分筛选生效；
#       同一 Idempotency-Key 下单两次只出一单；库存扣减 1；经营看板返回分类 GMV 占比。
#
# 前置（verify.sh 会 source .env.runtime 后调用）：
#   SIMPLEBASE_URL / SIMPLEBASE_API_KEY / SIMPLEBASE_PROJECT_ID / SIMPLEBASE_DATABASE_ID
# 用法：
#   SMOKE_STEP=S8 SMOKE_ENV=A SMOKE_BFF_URL=http://127.0.0.1:28113 bash smoke/jd.sh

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
  echo "smoke/jd.sh: 需要 BFF URL（参数或 SMOKE_BFF_URL）" >&2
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

# ── 2. 首页：分类、秒杀、推荐与品牌墙 ─────────────────────
code="$(sb_request GET "$BFF/api/home")"
cats="$(sb_body | jq '.categories | length' 2>/dev/null || echo 0)"
flash="$(sb_body | jq '.flash | length' 2>/dev/null || echo 0)"
brands="$(sb_body | jq '.brands | length' 2>/dev/null || echo 0)"
[ "$code" = "200" ] && [ "$cats" -ge 1 ] && [ "$flash" -ge 1 ] && [ "$brands" -ge 1 ]
smoke_check "home-categories-flash-brands" $? "code=$code categories=$cats flash=$flash brands=$brands"

# ── 3. 价格区间筛选 ───────────────────────────────────────
code="$(sb_request GET "$BFF/api/products?min_price=0&max_price=100&size=24")"
total="$(sb_body | jq '.total' 2>/dev/null || echo 0)"
maxprice="$(sb_body | jq '[.items[].price_minor] | max // 0' 2>/dev/null || echo -1)"
[ "$code" = "200" ] && [ "$total" -ge 1 ] && [ "$maxprice" -le 10000 ]
smoke_check "filter-price-range" $? "code=$code total=$total max_price_minor=$maxprice"

# ── 4. 评分筛选 ───────────────────────────────────────────
code="$(sb_request GET "$BFF/api/products?rating=4.8&size=24")"
minrating="$(sb_body | jq '[.items[].rating] | min // 0' 2>/dev/null || echo -1)"
[ "$code" = "200" ] && [ "$minrating" != "-1" ] && [ "$(python3 -c "print(1 if float('${minrating:-0}') >= 4.8 else 0)")" = "1" ]
smoke_check "filter-rating" $? "code=$code min_rating=$minrating"

# ── 5. 同一 Idempotency-Key 下单两次只出一单 ────────────
# 下单按购物车勾选项结算：先把一个库存充足的商品加入购物车并勾选。
sku="$(sql_scalar "$SQL_DB" "SELECT sku FROM products WHERE stock > 5 ORDER BY sales DESC LIMIT 1")"
stock_before="$(sql_scalar "$SQL_DB" "SELECT stock FROM products WHERE sku = '$sku'")"
cart_payload="$(jq -cn --arg sku "$sku" '{sku:$sku,qty:1}')"
code_cart="$(sb_request POST "$BFF/api/cart" "$cart_payload")"
cart_id="$(sb_body | jq -r '.id // empty' 2>/dev/null)"
[ "$code_cart" = "201" ] && [ -n "$cart_id" ]
smoke_check "cart-add" $? "code=$code_cart sku=$sku cart_id=${cart_id:0:12}"

idem="$(python3 -c 'import uuid; print(uuid.uuid4())')"
payload="$(jq -cn --arg cid "$cart_id" '{cart_ids:[$cid],address_id:"addr-demo-0001"}')"

code1="$(sb_request POST "$BFF/api/orders" "$payload" "$SIMPLEBASE_API_KEY" -H "Idempotency-Key: $idem")"
order1="$(sb_body | jq -r '.id // empty' 2>/dev/null)"
code2="$(sb_request POST "$BFF/api/orders" "$payload" "$SIMPLEBASE_API_KEY" -H "Idempotency-Key: $idem")"
order2="$(sb_body | jq -r '.id // .order.id // empty' 2>/dev/null)"
orders="$(sql_scalar "$SQL_DB" "SELECT COUNT(*) FROM orders WHERE idem_key = '$idem'")"
[ "$code1" = "201" ] && [ "$code2" = "201" ] && [ -n "$order1" ] && [ "$order1" = "$order2" ] && [ "$orders" = "1" ]
smoke_check "idempotent-order" $? "first=$code1 second=$code2 same_id=$([ "$order1" = "$order2" ] && echo yes || echo no) orders=$orders"

# ── 6. 库存扣减 1 ───────────────────────────────────────
stock_after="$(sql_scalar "$SQL_DB" "SELECT stock FROM products WHERE sku = '$sku'")"
[ -n "$stock_before" ] && [ -n "$stock_after" ] && [ "$((stock_before - stock_after))" = "1" ]
smoke_check "stock-decrement-1" $? "before=$stock_before after=$stock_after"

# ── 7. 经营看板：分类 GMV 占比 ───────────────────────────
code="$(sb_request GET "$BFF/api/stats")"
cats_gmv="$(sb_body | jq '.by_category | length' 2>/dev/null || echo 0)"
[ "$code" = "200" ] && [ "$cats_gmv" -ge 1 ]
smoke_check "stats-by-category" $? "code=$code by_category=$cats_gmv"

SMOKE_MS=$(( $(now_ms) - SMOKE_STARTED ))
extra="order ${order1:0:8} sku=${sku} stock ${stock_before}→${stock_after}"
smoke_finish "$extra"
