#!/usr/bin/env bash
# 文件说明：fixtures.sh — 隔离实例启停、登录态、examples 导入与补充造数（design.md §3–4）
#
# 用法（run.sh 调用；也可独立执行）：
#   tests/e2e/lib/fixtures.sh up [--fresh]     # 启动 server+fakellm → bootstrap → 导入 examples → 补充造数 → verify
#   tests/e2e/lib/fixtures.sh verify           # 只校验前置数据
#   tests/e2e/lib/fixtures.sh down             # 停 server/fakellm、关浏览器会话
#
# 隔离：$SBUI_DIR = .session_tmps/<session>/sbui（数据/缓存/备份/日志），端口 18088 + fakellm 8788，
# 不触碰仓库 data/ 与 8080/18087。

set -uo pipefail

# 路径解析：$0 不可靠（source 时为 shell 名），优先用 BASH_SOURCE，退回相对定位
_fixtures_self="${BASH_SOURCE[0]:-$0}"
case "$_fixtures_self" in
  /*) ;;
  *) _fixtures_self="$PWD/$_fixtures_self" ;;
esac
FIXTURES_SELF="$(cd "$(dirname "$_fixtures_self")" && pwd)"
E2E_ROOT="$(cd "$FIXTURES_SELF/../.." && pwd)"
REPO_ROOT="$E2E_ROOT/.."
# E2E_ROOT 已是 tests/e2e；REPO_ROOT 再上一层
REPO_ROOT="$(cd "$REPO_ROOT" && pwd)"
unset _fixtures_self

SBUI_DIR="${SBUI_DIR:-}"
if [ -z "$SBUI_DIR" ]; then
  case "$REPO_ROOT" in
    /*) SBUI_DIR="$REPO_ROOT/.session_tmps/sbui" ;;
    *)  SBUI_DIR="$PWD/$REPO_ROOT/.session_tmps/sbui" ;;
  esac
else
  case "$SBUI_DIR" in
    /*) ;;
    *)  SBUI_DIR="$(cd "$REPO_ROOT" && pwd)/$SBUI_DIR" ;;
  esac
fi
SBUI_PORT="${SBUI_PORT:-18088}"
FAKELLM_PORT="${FAKELLM_PORT:-8788}"
SIMPLEBASE_BIN="${SIMPLEBASE_BIN:-$REPO_ROOT/simplebase}"
SBUI_URL="http://127.0.0.1:$SBUI_PORT"

# 固定测试账号（仅隔离实例内使用）
BOOT_USER="simplebase2026"
BOOT_PASS="simplebase2026"
ADMIN_PASS="SbuiAdmin!2026"
E2E_USER="e2euser"
E2E_USER_PASS="SbuiUser!2026"
E2E_USER_DISABLED="e2edisabled"

SB_SERVER_PID=""; FAKELLM_PID=""
mkdir -p "$SBUI_DIR"/{data,.cache,backups,logs,examples,fixtures}

_log() { echo "[fixtures $(date +%H:%M:%S)] $*" >&2; }
_die() { echo "[fixtures ERROR] $*" >&2; exit 1; }

# ── 配置生成：全部路径指到 $SBUI_DIR ─────────────────────────────────
gen_config() {
  cat > "$SBUI_DIR/config.yaml" <<EOF
instance:
  id: "sbui-e2e"
storage:
  database: local
  files: local
  data_dir: "$SBUI_DIR/data"
database:
  cache_dir: "$SBUI_DIR/.cache"
backup:
  enabled: true
  dir: "$SBUI_DIR/backups"
sandbox:
  enabled: true
http:
  address: ":$SBUI_PORT"
llm:
  enabled: true
agent:
  mcp:
    builtin: true
EOF
}

# ── server / fakellm 启停 ───────────────────────────────────────────
wait_ready() {
  local i=0
  while [ $i -lt 90 ]; do
    if curl -sf "$SBUI_URL/health/ready" >/dev/null 2>&1; then return 0; fi
    sleep 1; i=$((i+1))
  done
  return 1
}

start_services() {
  gen_config
  # 二进制可由调用方指定；默认沿用仓库根 ./simplebase。
  local bin="$SIMPLEBASE_BIN"
  [ -x "$bin" ] || _die "missing $bin (run ./build.sh --skip-ui first)"
  cd "$REPO_ROOT"
  SIMPLEBASE_CONFIG_PATH="$SBUI_DIR/config.yaml" \
  SIMPLEBASE_DATA_DIR="$SBUI_DIR/data" \
  SIMPLEBASE_AUTH_APIKEY_SECRET="sbui-e2e-apikey-secret-0123456789" \
  SIMPLEBASE_AUTH_SESSION_SECRET="sbui-e2e-session-secret-0123456789" \
  SIMPLEBASE_BACKUP_ENABLED=true \
  SIMPLEBASE_SANDBOX_ENABLED=true \
  SIMPLEBASE_LLM_PROVIDERS=openai \
  SIMPLEBASE_LLM_PROVIDER_OPENAI_BASE_URL="http://127.0.0.1:$FAKELLM_PORT/v1" \
  SIMPLEBASE_LLM_PROVIDER_OPENAI_DEFAULT_MODEL="fake-model" \
  SIMPLEBASE_LLM_PROVIDER_OPENAI_API_KEY="fake-key" \
  SIMPLEBASE_LLM_PROVIDER_OPENAI_TIMEOUT=90s \
    "$bin" > "$SBUI_DIR/logs/server.log" 2>&1 &
  SB_SERVER_PID=$!
  _log "server pid=$SB_SERVER_PID port=$SBUI_PORT"

  ( cd "$REPO_ROOT" && go run ./scripts/fakellm-server -addr "127.0.0.1:$FAKELLM_PORT" \
      > "$SBUI_DIR/logs/fakellm.log" 2>&1 &
    echo $! > "$SBUI_DIR/.fakellm.pid" )
  FAKELLM_PID=$(cat "$SBUI_DIR/.fakellm.pid")

  _log "waiting health/ready..."
  wait_ready || { tail -30 "$SBUI_DIR/logs/server.log" >&2; _die "server not ready"; }
  _log "ready ✓"
}

stop_services() {
  if [ -n "$SB_SERVER_PID" ]; then kill "$SB_SERVER_PID" 2>/dev/null; wait "$SB_SERVER_PID" 2>/dev/null; fi
  if [ -f "$SBUI_DIR/.fakellm.pid" ]; then
    local fp; fp=$(cat "$SBUI_DIR/.fakellm.pid")
    # fakellm 是 go run 派生的子进程：按组杀
    kill "$fp" 2>/dev/null
    pkill -P "$fp" 2>/dev/null
  fi
  # 兜底：按端口清残留
  local p
  p=$(lsof -ti :$SBUI_PORT -sTCP:LISTEN 2>/dev/null || true)
  [ -n "$p" ] && kill $p 2>/dev/null
  p=$(lsof -ti :$FAKELLM_PORT -sTCP:LISTEN 2>/dev/null || true)
  [ -n "$p" ] && kill $p 2>/dev/null
  _log "stopped"
}

# ── HTTP 辅助（bootstrap 阶段无 token）────────────────────────────────
_h() { # _h <method> <path> [token] [body]
  local m="$1" p="$2" tok="${3:-}" body="${4:-}"
  local args=(-sS -X "$m" "$SBUI_URL$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && args+=(-H "Authorization: Bearer $tok")
  [ -n "$body" ] && args+=(-d "$body")
  curl "${args[@]}"
}
_jq() { python3 -c "import json,sys
d=json.load(sys.stdin)
print($1)" 2>/dev/null || echo ""; }

# ── bootstrap：改密 → token → 项目与全权 Key ──────────────────────────
bootstrap() {
  local tok
  # 首次改密（bootstrap 引导账号）；已改过则直接登录
  tok=$(_h POST /v1/auth/password/initial "" "{\"username\":\"$BOOT_USER\",\"old_password\":\"$BOOT_PASS\",\"new_password\":\"$ADMIN_PASS\"}" | _jq 'd.get("access_token","")')
  [ -n "$tok" ] || tok=$(_h POST /v1/auth/login "" "{\"username\":\"$BOOT_USER\",\"password\":\"$ADMIN_PASS\"}" | _jq 'd.get("access_token","")')
  [ -n "$tok" ] || _die "bootstrap login failed"
  echo -n "$tok" > "$SBUI_DIR/admin.token"
  chmod 600 "$SBUI_DIR/admin.token"
  ADMIN_TOKEN="$tok"
  _log "admin token saved"

  # 4 个 example 项目 + 全权限 Key
  for ex in shop:ex-shop1 community:ex-cmty1 iot-telemetry:ex-iot01 ops-assistant:ex-ops01; do
    local name="${ex%%:*}" pid="${ex##*:}"
    if ! _h GET "/v1/projects" "$ADMIN_TOKEN" | grep -q "\"id\":\"$pid\""; then
      _h POST /v1/projects "$ADMIN_TOKEN" "{\"id\":\"$pid\",\"name\":\"示例·$name\"}" >/dev/null
    fi
    if [ ! -f "$SBUI_DIR/fixtures/$pid.key" ]; then
      local key
      key=$(_h POST "/v1/projects/$pid/api-keys" "$ADMIN_TOKEN" \
        '{"permissions":["database:read","database:write","database:admin","project:admin","llm:invoke"]}' | _jq 'd.get("secret","")')
      [ -n "$key" ] || _die "issue key for $pid failed"
      echo -n "$key" > "$SBUI_DIR/fixtures/$pid.key"
      chmod 600 "$SBUI_DIR/fixtures/$pid.key"
    fi
  done
  # 补充造数项目（每项目仅一个用户库 → exe2e001 放 SQL、exe2e002 放集合）
  # exe2e003 为「空项目」：无任何数据库，供 05 模块的建库/建集合/空态用例使用。
  for xpid in exe2e001 exe2e002 exe2e003; do
    if ! _h GET "/v1/projects" "$ADMIN_TOKEN" | grep -q "\"id\":\"$xpid\""; then
      _h POST /v1/projects "$ADMIN_TOKEN" "{\"id\":\"$xpid\",\"name\":\"E2E·$xpid\"}" >/dev/null
    fi
    if [ ! -f "$SBUI_DIR/fixtures/$xpid.key" ]; then
      local xkey
      xkey=$(_h POST "/v1/projects/$xpid/api-keys" "$ADMIN_TOKEN" \
        '{"permissions":["database:read","database:write","database:admin","project:admin","llm:invoke"]}' | _jq 'd.get("secret","")')
      [ -n "$xkey" ] || _die "issue key for $xpid failed"
      echo -n "$xkey" > "$SBUI_DIR/fixtures/$xpid.key"
      chmod 600 "$SBUI_DIR/fixtures/$xpid.key"
    fi
  done
  _log "projects + keys ready"

  # 测试用户：普通用户 + 禁用用户
  local users
  users=$(_h GET /v1/users "$ADMIN_TOKEN")
  printf '%s' "$users" | grep -q "\"username\":\"$E2E_USER\"" || \
    _h POST /v1/users "$ADMIN_TOKEN" "{\"username\":\"$E2E_USER\",\"password\":\"$E2E_USER_PASS\",\"role\":\"user\",\"display_name\":\"E2E 普通用户\"}" >/dev/null
  printf '%s' "$users" | grep -q "\"username\":\"$E2E_USER_DISABLED\"" || \
    _h POST /v1/users "$ADMIN_TOKEN" "{\"username\":\"$E2E_USER_DISABLED\",\"password\":\"$E2E_USER_PASS\",\"role\":\"user\",\"display_name\":\"E2E 禁用用户\"}" >/dev/null
  # 禁用用户置为 disabled 状态：必须重新拉取列表（首次创建时上面的 $users 还是旧快照，查不到 id）
  local uid
  users=$(_h GET /v1/users "$ADMIN_TOKEN")
  uid=$(printf '%s' "$users" | _jq '[x["id"] for x in (d.get("users") or []) if x.get("username")=="'"$E2E_USER_DISABLED"'"][0]')
  [ -n "$uid" ] || _die "disabled user id not found"
  _h PATCH "/v1/users/$uid" "$ADMIN_TOKEN" '{"status":"disabled"}' >/dev/null
  # 只读 Key（挂在 exe2e001）：database:read
  if [ ! -f "$SBUI_DIR/fixtures/readonly.key" ]; then
    local rk
    rk=$(_h POST "/v1/projects/exe2e001/api-keys" "$ADMIN_TOKEN" '{"permissions":["database:read"]}' | _jq 'd.get("secret","")')
    [ -n "$rk" ] || _die "readonly key issue failed"
    echo -n "$rk" > "$SBUI_DIR/fixtures/readonly.key"
    chmod 600 "$SBUI_DIR/fixtures/readonly.key"
  fi
  _log "users + readonly key ready"
}

# ── examples 导入（复制到隔离目录，避免写回仓库 .simplebase/）──────────
import_examples() {
  local ex pid key
  for ex in shop:ex-shop1 community:ex-cmty1 iot-telemetry:ex-iot01 ops-assistant:ex-ops01; do
    local name="${ex%%:*}"; pid="${ex##*:}"
    key=$(cat "$SBUI_DIR/fixtures/$pid.key")
    if [ ! -d "$SBUI_DIR/examples/$name" ]; then
      cp -R "$REPO_ROOT/examples/$name" "$SBUI_DIR/examples/$name"
    fi
    ( cd "$SBUI_DIR/examples/$name" && \
      SIMPLEBASE_URL="$SBUI_URL" SIMPLEBASE_API_KEY="$key" SIMPLEBASE_PROJECT_ID="$pid" \
      SIMPLEBASE_BIN="$SIMPLEBASE_BIN" \
      python3 "$REPO_ROOT/skills/simplebase/scripts/sbdev.py" apply --seed --yes \
        > "$SBUI_DIR/logs/apply-$name.log" 2>&1 ) || { tail -20 "$SBUI_DIR/logs/apply-$name.log" >&2; _die "apply $name failed"; }
    _log "example $name applied"
  done
}

# ── 补充造数（examples 未覆盖的形态，design.md §4.2；独立项目 exe2e001）──
seed_extra() {
  local pid=exe2e001 key
  key=$(cat "$SBUI_DIR/fixtures/$pid.key")
  local AUTH="Authorization: Bearer $key"
  local dbid

  # exe2e001 用户库（每项目单库）：已存在则复用，否则创建 SQL 库
  dbid=$(curl -sS "$SBUI_URL/v1/projects/$pid/databases" -H "$AUTH" | _jq '(d.get("databases") or [])[0]["id"]')
  if [ -z "$dbid" ]; then
    dbid=$(curl -sS -X POST "$SBUI_URL/v1/projects/$pid/databases" -H "$AUTH" -H 'Content-Type: application/json' \
      -d '{"name":"e2e_main","data_model":"sql"}' | _jq 'd.get("id","")')
    sleep 1
  fi
  [ -n "$dbid" ] || _die "cannot resolve exe2e001 database id"

  # 该库承担 SQL 数据（e2e_sql）与集合数据（e2e_docs）双角色（每项目单库）
  local sql_id="$dbid"
  echo -n "$sql_id" > "$SBUI_DIR/fixtures/e2e_sql.dbid"
  echo -n "$dbid" > "$SBUI_DIR/fixtures/e2e_docs.dbid"
  local IFS=';'
  for stmt in \
    'CREATE TABLE IF NOT EXISTS customers (id INTEGER, name VARCHAR, city VARCHAR, created_at TIMESTAMP)' \
    'CREATE TABLE IF NOT EXISTS orders (id INTEGER, customer_id INTEGER, amount DECIMAL(12,2), status VARCHAR, note VARCHAR)' \
    'CREATE TABLE IF NOT EXISTS products (id INTEGER, "Name" VARCHAR, price DECIMAL(10,2), stock INTEGER)'
  do
    curl -sS -X POST "$SBUI_URL/v1/projects/$pid/databases/$sql_id/execute" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"sql\": $(python3 -c "import json,sys;print(json.dumps(sys.argv[1]))" "$stmt")}" >/dev/null || _die "exec: $stmt"
  done
  unset IFS
  # customers：含 NULL 与大小写混排（statements 为对象数组：[{sql, args}]）
  python3 - "$SBUI_URL" "$pid" "$sql_id" "$key" <<'PYEOF' || _die "seed sql rows failed"
import json, sys, urllib.request
url, pid, dbid, key = sys.argv[1:5]
stmts = [
    "INSERT INTO customers VALUES (1,'张伟','北京','2026-01-01 09:00:00')",
    "INSERT INTO customers VALUES (2,'Alice Smith','上海',NULL)",
    "INSERT INTO customers VALUES (3,'李小明',NULL,'2026-02-14 12:30:00')",
    "INSERT INTO customers VALUES (4,'Bob',NULL,NULL)",
    "INSERT INTO products VALUES (1,'iPhone Case',49.9,100)",
    "INSERT INTO products VALUES (2,'USB-C Cable',19.9,NULL)",
    "INSERT INTO orders VALUES (1,1,129.50,'paid','加急')",
    "INSERT INTO orders VALUES (2,2,89.00,'pending',NULL)",
    "INSERT INTO orders VALUES (3,1,230.00,'shipped','备注：二次下单')",
]
for i in range(1000):
    cid = (i % 4) + 1
    amt = round(10 + (i * 7 % 990) / 10, 2)
    st = "paid" if i % 3 == 0 else ("pending" if i % 3 == 1 else "shipped")
    note = "'批量第%d行'" % i if i % 5 == 0 else "NULL"
    stmts.append(f"INSERT INTO orders VALUES ({1000+i},{cid},{amt},'{st}',{note})")
import urllib.error
def post_batch(chunk):
    req = urllib.request.Request(f"{url}/v1/projects/{pid}/databases/{dbid}/batch",
        data=json.dumps({"statements": [{"sql": s, "args": []} for s in chunk], "transactional": True}).encode(),
        headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=120) as r:
        body = r.read().decode()
        if '"error"' in body:
            print(body[:500]); raise SystemExit(1)
# 服务端单批上限 100 条，分批提交
for i in range(0, len(stmts), 100):
    post_batch(stmts[i:i+100])
print(f"sql seeded ({len(stmts)} rows)")
PYEOF
  _log "e2e_sql seeded"

  # 集合数据放独立项目 exe2e002（SQL 库不支持 collections，需单独集合库）
  local cpid=exe2e002 ckey cdbid
  ckey=$(cat "$SBUI_DIR/fixtures/exe2e002.key")
  local CAUTH="Authorization: Bearer $ckey"
  cdbid=$(curl -sS "$SBUI_URL/v1/projects/$cpid/databases" -H "$CAUTH" | _jq '(d.get("databases") or [])[0]["id"]')
  if [ -z "$cdbid" ]; then
    cdbid=$(curl -sS -X POST "$SBUI_URL/v1/projects/$cpid/databases" -H "$CAUTH" -H 'Content-Type: application/json' \
      -d '{"name":"e2e_docs","data_model":"collection"}' | _jq 'd.get("id","")')
    sleep 1
  fi
  [ -n "$cdbid" ] || _die "cannot resolve exe2e002 database id"
  echo -n "$cdbid" > "$SBUI_DIR/fixtures/e2e_docs.dbid"
  local docs_id="$cdbid" docs_pid="$cpid"
  curl -sS -X POST "$SBUI_URL/v1/projects/$docs_pid/databases/$docs_id/data/collections" -H "$CAUTH" -H 'Content-Type: application/json' \
    -d '{"name":"e2e_items"}' >/dev/null
  # 嵌套对象 / 数组 / 空文档
  for doc in '{"id":"doc-nested","meta":{"owner":"张三","tags":["a","b"],"nested":{"deep":true}},"score":42}' \
              '{"id":"doc-empty"}' \
              '{"id":"doc-array","items":[1,2,3],"names":["甲","乙"],"active":false}' \
              '{"id":"doc-cn","名称":"中文键","值":123,"列表":["一","二","三"]}'; do
    curl -sS -X POST "$SBUI_URL/v1/projects/$docs_pid/databases/$docs_id/data/collections/e2e_items/documents" \
      -H "$CAUTH" -H 'Content-Type: application/json' -d "$doc" >/dev/null
  done
  python3 - "$SBUI_URL" "$docs_pid" "$docs_id" "$ckey" <<'PYEOF'
import json, sys, urllib.request
url, pid, dbid, key = sys.argv[1:5]
docs = [{"n": i, "label": f"批次{i}", "even": i % 2 == 0} for i in range(200)]
# 服务端 batch 上限 100 条，分批提交；id 为保留字段由服务端生成
for i in range(0, len(docs), 100):
    req = urllib.request.Request(f"{url}/v1/projects/{pid}/databases/{dbid}/data/collections/e2e_items/documents/batch",
        data=json.dumps({"documents": docs[i:i+100]}).encode(),
        headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"})
    urllib.request.urlopen(req, timeout=60).read()
print("e2e_items 200 docs")

# 注册 e2e_items 的 Schema：未注册时 filter 会返回 schema_not_registered，
# 注册后 filter/sort 才能走服务端查询（05-databases/10 用例依赖）。
meta = {"name": "e2e_items", "schema_mode": "json", "fields": [
    {"name": "n", "type": "number", "required": False},
    {"name": "label", "type": "text", "required": False},
    {"name": "even", "type": "bool", "required": False},
]}
req = urllib.request.Request(f"{url}/v1/projects/{pid}/databases/{dbid}/data/collections/e2e_items/meta",
    data=json.dumps(meta).encode(), method="PUT",
    headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"})
urllib.request.urlopen(req, timeout=60).read()
print("e2e_items schema registered")
PYEOF
  _log "e2e_docs seeded"

  # KV 五类型（各 ≥3 个 + 一个 TTL=3600s；参数名对齐 kvTypedArgs：value/fields/elems/items）
  local KVV="$SBUI_URL/v1/projects/$pid/kv"
  for i in 1 2 3; do
    curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"type\":\"String\",\"args\":{\"key\":\"e2e:str:$i\",\"value\":\"字符串值$i 中文\"}}" >/dev/null
    curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"type\":\"Hash\",\"args\":{\"key\":\"e2e:hash:$i\",\"fields\":{\"字段$i\":\"值$i\",\"nested\":\"嵌套\"}}}" >/dev/null
    curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"type\":\"List\",\"args\":{\"key\":\"e2e:list:$i\",\"elems\":[\"左端\",\"元素$i\",\"右端\"]}}" >/dev/null
    curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"type\":\"Set\",\"args\":{\"key\":\"e2e:set:$i\",\"elems\":[\"成员甲$i\",\"成员乙$i\",\"共享\"]}}" >/dev/null
    curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
      -d "{\"type\":\"ZSet\",\"args\":{\"key\":\"e2e:zset:$i\",\"items\":[{\"elem\":\"apple\",\"score\":10$i},{\"elem\":\"banana$i\",\"score\":50$i}]}}" >/dev/null
  done
  # TTL key：3600s
  curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"type":"String","args":{"key":"e2e:str:ttl","value":"我会过期"},"ttl_ms":3600000}' >/dev/null
  # 水果 List / 编辑器用例素材
  curl -sS -X POST "$KVV" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"type":"List","args":{"key":"e2e:list:fruits","elems":["苹果","香蕉","橙子"]}}' >/dev/null
  _log "kv seeded"

  # 对象存储多前缀
  python3 - "$SBUI_DIR" "$SBUI_URL" "$pid" "$key" <<'PYEOF'
import json, os, sys, urllib.request, uuid
sbdir, url, pid, key = sys.argv[1:5]
def up(keypath, data, ctype="application/octet-stream"):
    boundary = uuid.uuid4().hex
    parts = []
    parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="key"\r\n\r\n{keypath}\r\n'.encode())
    parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{os.path.basename(keypath)}"\r\nContent-Type: {ctype}\r\n\r\n'.encode() + (data if isinstance(data, bytes) else data.encode()) + b'\r\n')
    parts.append(f'--{boundary}--\r\n'.encode())
    req = urllib.request.Request(f"{url}/v1/projects/{pid}/s3/objects", data=b"".join(parts),
        headers={"Authorization": f"Bearer {key}", "Content-Type": f"multipart/form-data; boundary={boundary}"})
    urllib.request.urlopen(req, timeout=60).read()

up("reports/2026/11/report-a.csv", "date,revenue\n2026-11-01,1000\n2026-11-02,1200\n", "text/csv")
up("reports/2026/11/report-b.csv", "id,kind\n1,order\n", "text/csv")
up("docs/README.md", "# E2E 对象文档\n用于预览测试。\n", "text/markdown")
up("images/note.txt", "这是一个文本占位（非图片）。", "text/plain")
up("images/empty.bin", b"", "application/octet-stream")
up("big/big-2mb.bin", b"x" * (2 * 1024 * 1024), "application/octet-stream")
print("objects uploaded")
PYEOF
  _log "objects seeded"

  # 云函数 e2e_math：v1 保存 → 更新出 v2（未发布状态）
  local GFN="$SBUI_URL/v1/projects/$pid/gofunctions"
  cat > "$SBUI_DIR/fixtures/e2e_math_v1.go" <<'EOF'
package main

// MathInput 数学函数入参。
type MathInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

// MathResult 数学函数返回。
type MathResult struct {
	Sum int `json:"sum"`
}

// Add 两数相加。
func Add(in MathInput) MathResult { return MathResult{Sum: in.A + in.B} }
EOF
  cat > "$SBUI_DIR/fixtures/e2e_math_v2.go" <<'EOF'
package main

// MathInput 数学函数入参。
type MathInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

// MathResult 数学函数返回。
type MathResult struct {
	Sum int `json:"sum"`
	Dif int `json:"dif"`
}

// Add 两数相加（v2：带注释版本）。
func Add(in MathInput) MathResult { return MathResult{Sum: in.A + in.B} }

// Sub 两数相减。
func Sub(in MathInput) MathResult { return MathResult{Dif: in.A - in.B} }
EOF
  local fn_body
  fn_body=$(python3 -c 'import json,sys;print(json.dumps(open(sys.argv[1]).read()))' "$SBUI_DIR/fixtures/e2e_math_v1.go")
  curl -sS -X POST "$GFN" -H "$AUTH" -H 'Content-Type: application/json' \
    -d "{\"name\":\"e2e_math\",\"description\":\"E2E 数学函数\",\"source\":$fn_body}" >/dev/null
  fn_body=$(python3 -c 'import json,sys;print(json.dumps(open(sys.argv[1]).read()))' "$SBUI_DIR/fixtures/e2e_math_v2.go")
  curl -sS -X POST "$GFN/e2e_math/versions" -H "$AUTH" -H 'Content-Type: application/json' \
    -d "{\"source\":$fn_body}" >/dev/null
  _log "gofunction e2e_math v1+v2"

  # 停用触发器一条（record_change；目标集合用 e2e_sql 库内的 e2e_items）
  local trg_body
  trg_body=$(python3 -c 'import json;print(json.dumps({"kind":"record_change","target":"e2e_items","events":["create"],"func_file":"e2e_math","func_export":"Add","export_source":"record_change","enabled":False}))')
  curl -sS -X POST "$SBUI_URL/v1/projects/$pid/function-triggers" -H "$AUTH" -H 'Content-Type: application/json' \
    -d "$trg_body" >/dev/null
  _log "disabled trigger"

  # 定时任务：cron / interval / once(过去时间) / 禁用（目标函数 e2e_math）
  local CRON="$SBUI_URL/v1/projects/$pid/cron-jobs"
  local past
  past=$(python3 -c 'import datetime;print((datetime.datetime.now(datetime.timezone.utc)-datetime.timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%SZ"))')
  curl -sS -X POST "$CRON" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"name":"e2e_cron_daily","schedule_kind":"cron","cron_expr":"0 3 * * *","func_file":"e2e_math","func_export":"Add","input_json":"{}","enabled":true}' >/dev/null
  curl -sS -X POST "$CRON" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"name":"e2e_cron_interval","schedule_kind":"interval","interval_seconds":3600,"func_file":"e2e_math","func_export":"Add","input_json":"{}","enabled":true}' >/dev/null
  curl -sS -X POST "$CRON" -H "$AUTH" -H 'Content-Type: application/json' \
    -d "{\"name\":\"e2e_cron_once_past\",\"schedule_kind\":\"once\",\"run_at\":\"$past\",\"func_file\":\"e2e_math\",\"func_export\":\"Add\",\"input_json\":\"{}\",\"enabled\":true}" >/dev/null
  curl -sS -X POST "$CRON" -H "$AUTH" -H 'Content-Type: application/json' \
    -d '{"name":"e2e_cron_disabled","schedule_kind":"cron","cron_expr":"0 5 * * *","func_file":"e2e_math","func_export":"Add","input_json":"{}","enabled":false}' >/dev/null
  _log "cron jobs seeded"

  # 沙盒 1 个（本机 gosandbox）。沙盒 API 已迁移至 E2B 兼容路由 POST /e2b/sandboxes
  # （旧路径 /v1/projects/:id/sandboxes 已 404）。请求体为 E2B 形状：
  # 名称放 metadata.name，超时用顶层 timeout（秒）；鉴权 X-API-Key 会归一为 Bearer。
  local SBX_KEY
  SBX_KEY=$(cat "$SBUI_DIR/fixtures/$pid.key")
  curl -sS -X POST "$SBUI_URL/e2b/sandboxes" \
    -H "X-API-Key: $SBX_KEY" -H "X-SimpleBase-Project: $pid" -H 'Content-Type: application/json' \
    -d '{"metadata":{"name":"e2e-sandbox"},"timeout":300}' >/dev/null 2>&1 || true
  _log "sandbox requested (best-effort)"
}

# ── verify：逐项断言前置数据 ──────────────────────────────────────────
verify() {
  local fail=0
  local tok; tok=$(cat "$SBUI_DIR/admin.token" 2>/dev/null || echo "")
  if [ -z "$tok" ] || ! _h GET /v1/projects "$tok" | grep -q '"id":"sb-admin"'; then
    # admin JWT 有时效，过期则用账密重登并落盘
    tok=$(_h POST /v1/auth/login "" "{\"username\":\"$BOOT_USER\",\"password\":\"$ADMIN_PASS\"}" | _jq 'd.get("access_token","")')
    [ -n "$tok" ] || { echo "verify: relogin failed"; return 1; }
    echo -n "$tok" > "$SBUI_DIR/admin.token"; chmod 600 "$SBUI_DIR/admin.token"
  fi

  # 6 项目（4 examples + exe2e001 SQL 造数 + exe2e002 集合造数）
  local projects; projects=$(_h GET /v1/projects "$tok")
  for pid in ex-shop1 ex-cmty1 ex-iot01 ex-ops01 exe2e001 exe2e002; do
    printf '%s' "$projects" | grep -q "\"id\":\"$pid\"" || { echo "verify: project $pid missing"; fail=1; }
  done

  # ex-shop1：example 导入后的库
  local key; key=$(cat "$SBUI_DIR/fixtures/ex-shop1.key" 2>/dev/null || echo "")
  [ -n "$key" ] || { echo "verify: ex-shop1 key missing"; fail=1; }
  local AUTH="Authorization: Bearer $key"
  local dbs; dbs=$(curl -sS "$SBUI_URL/v1/projects/ex-shop1/databases" -H "$AUTH")
  printf '%s' "$dbs" | grep -q '"name":"shop"' || { echo "verify: database shop missing"; fail=1; }

  # exe2e001：SQL 造数
  local xkey; xkey=$(cat "$SBUI_DIR/fixtures/exe2e001.key" 2>/dev/null || echo "")
  [ -n "$xkey" ] || { echo "verify: exe2e001 key missing"; fail=1; }
  local XAUTH="Authorization: Bearer $xkey"
  local xdbid; xdbid=$(cat "$SBUI_DIR/fixtures/e2e_sql.dbid" 2>/dev/null || echo "")

  # SQL 数据：customers 4 行 + orders ≥1000 行（rows 是二维数组 [[n]]）
  local rows
  rows=$(curl -sS -X POST "$SBUI_URL/v1/projects/exe2e001/databases/$xdbid/query" -H "$XAUTH" -H 'Content-Type: application/json' \
    -d '{"sql":"SELECT COUNT(*) AS n FROM orders"}' | _jq '(d.get("rows") or [[0]])[0][0]')
  [ "${rows:-0}" -ge 1000 ] 2>/dev/null || { echo "verify: orders rows=$rows (<1000)"; fail=1; }

  # exe2e002：集合造数
  local ckey; ckey=$(cat "$SBUI_DIR/fixtures/exe2e002.key" 2>/dev/null || echo "")
  [ -n "$ckey" ] || { echo "verify: exe2e002 key missing"; fail=1; }
  local CAUTH="Authorization: Bearer $ckey"
  local cdbid; cdbid=$(cat "$SBUI_DIR/fixtures/e2e_docs.dbid" 2>/dev/null || echo "")

  # 集合文档 ≥204 条（ListDocuments 路由 + count=1 返回 total）
  local docs
  docs=$(curl -sS "$SBUI_URL/v1/projects/exe2e002/databases/$cdbid/data/collections/e2e_items?limit=1&count=1" -H "$CAUTH" \
    | _jq 'd.get("total", 0)')
  [ "${docs:-0}" -ge 204 ] 2>/dev/null || { echo "verify: e2e_items docs=$docs (<204)"; fail=1; }

  # KV（SCAN 0 MATCH e2e:*，返回 [cursor, keys]）
  local kvc; kvc=$(curl -sS -X POST "$SBUI_URL/v1/projects/exe2e001/kv" -H "$XAUTH" -H 'Content-Type: application/json' \
    -d '{"type":"cmd","argvs":["SCAN","0","MATCH","e2e:*"]}' | _jq 'len((d if isinstance(d,list) else [])[1] if isinstance(d,list) else d.get("keys",[]))')
  [ "${kvc:-0}" -ge 16 ] 2>/dev/null || { echo "verify: kv keys=$kvc (<16)"; fail=1; }

  # 对象
  local objs; objs=$(curl -sS "$SBUI_URL/v1/projects/exe2e001/s3/objects?prefix=reports/" -H "$XAUTH")
  printf '%s' "$objs" | grep -q "report-a.csv" || { echo "verify: reports/report-a.csv missing"; fail=1; }

  # 函数 e2e_math v1/v2（versions 数组元素为 {"version":N,...}）
  local vers; vers=$(curl -sS "$SBUI_URL/v1/projects/exe2e001/gofunctions/e2e_math/versions" -H "$XAUTH")
  printf '%s' "$vers" | grep -q '"version":2' || { echo "verify: e2e_math v2 missing"; fail=1; }
  printf '%s' "$vers" | grep -q '"version":1' || { echo "verify: e2e_math v1 missing"; fail=1; }

  # 定时任务 4 条
  local crons; crons=$(curl -sS "$SBUI_URL/v1/projects/exe2e001/cron-jobs" -H "$XAUTH")
  for j in e2e_cron_daily e2e_cron_interval e2e_cron_once_past e2e_cron_disabled; do
    printf '%s' "$crons" | grep -q "\"name\":\"$j\"" || { echo "verify: cron $j missing"; fail=1; }
  done

  # 停用触发器一条（响应字段 enabled 为布尔）
  local trgs; trgs=$(curl -sS "$SBUI_URL/v1/projects/exe2e001/function-triggers" -H "$XAUTH")
  printf '%s' "$trgs" | grep -q '"enabled":false' || { echo "verify: disabled trigger missing"; fail=1; }

  # 测试用户：e2euser 启用、e2edisabled 禁用
  local ulist; ulist=$(_h GET /v1/users "$tok")
  printf '%s' "$ulist" | grep -q "\"username\":\"$E2E_USER\"" || { echo "verify: user $E2E_USER missing"; fail=1; }
  [ "$(printf '%s' "$ulist" | _jq 'any(x.get("username")=="'"$E2E_USER_DISABLED"'" and x.get("status")=="disabled" for x in (d.get("users") or []))')" = "True" ] \
    || { echo "verify: user $E2E_USER_DISABLED not disabled"; fail=1; }

  # 只读 Key 403 断言（写接口）
  local rk; rk=$(cat "$SBUI_DIR/fixtures/readonly.key" 2>/dev/null || echo "")
  if [ -n "$rk" ]; then
    local code
    code=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$SBUI_URL/v1/projects/exe2e001/kv" \
      -H "Authorization: Bearer $rk" -H 'Content-Type: application/json' \
      -d '{"type":"String","args":{"key":"e2e:readonly:test","value":"x"}}')
    [ "$code" = "403" ] || { echo "verify: readonly key write expected 403 got $code"; fail=1; }
  fi

  [ $fail = 0 ] && _log "verify ✓" || _die "verify failed"
  return $fail
}

# ── 命令分发 ─────────────────────────────────────────────────────────
cmd="${1:-up}"; shift || true
case "$cmd" in
  up)
    if [ "${1:-}" = "--fresh" ]; then
      _log "fresh: clearing $SBUI_DIR"
      rm -rf "$SBUI_DIR/data" "$SBUI_DIR/.cache" "$SBUI_DIR/backups" "$SBUI_DIR/examples" "$SBUI_DIR/fixtures" "$SBUI_DIR/admin.token"
      mkdir -p "$SBUI_DIR"/{data,.cache,backups,logs,examples,fixtures}
    fi
    start_services
    bootstrap
    import_examples
    seed_extra
    verify
    _log "up complete"
    # bash 3.2 非交互模式退出前会隐式等待所有后台 job（server/fakellm 为常驻进程），
    # 导致管道调用方（如 `... | tail`）永远收不到 EOF —— 显式 disown 脱离后再退出。
    disown -a 2>/dev/null || true
    exit 0
    ;;
  verify)
    verify
    ;;
  down)
    stop_services
    ;;
  *)
    echo "usage: fixtures.sh up [--fresh] | verify | down" >&2
    exit 2
    ;;
esac
