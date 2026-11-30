#!/usr/bin/env bash
# 文件说明：sandbox-run.sh — 在 macOS applevm 沙盒内运行并归档控制台 UI E2E
#
# 用法：
#   tests/e2e/sandbox-run.sh [--report <dir>] [--only <module>[,<module2>...]] [--fresh]
#                            [--headed] [--shards <1-4>]
#
# 需要签名宿主二进制、applevm 引导产物，以及 Linux arm64 的 SIMPLEBASE / tester / Chromium。
# 仓库与额外工具目录均以 virtiofs 只读共享；浏览器经 --no-sandbox 包装器运行。

set -uo pipefail

E2E_ROOT="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$E2E_ROOT/../.." && pwd)"
CLIENT="$E2E_ROOT/lib/sandbox_client.py"
MERGER="$E2E_ROOT/lib/merge_results.py"

ONLY=""; FRESH=0; HEADED=0; SHARDS=4
REPORT="${REPORT:-$REPO_ROOT/.session_tmps/sbui-applevm-report}"
while [ $# -gt 0 ]; do
  case "$1" in
    --report) REPORT="$2"; shift 2 ;;
    --only) ONLY="$2"; shift 2 ;;
    --fresh) FRESH=1; shift ;;
    --headed) HEADED=1; shift ;;
    --shards) SHARDS="$2"; shift 2 ;;
    *) echo "unknown arg: $1" >&2; exit 2 ;;
  esac
done
case "$SHARDS" in 1|2|3|4) ;; *) echo "--shards must be 1-4" >&2; exit 2 ;; esac
[ -n "$ONLY" ] && SHARDS=1

HOST_URL="${SANDBOX_HOST_URL:-http://127.0.0.1:18088}"
HOST_PORT="${SANDBOX_HOST_PORT:-18088}"
HOST_DIR="${SANDBOX_HOST_DIR:-$REPO_ROOT/.session_tmps/sbui-applevm-host-$$}"
HOST_BIN="${SIMPLEBASE_HOST_BIN:-$REPO_ROOT/simplebase}"
GUEST_REPO="${SANDBOX_GUEST_REPO:-/mnt/repo}"
GUEST_SIMPLEBASE="${SANDBOX_SIMPLEBASE_BIN:-$REPO_ROOT/simplebase-linux-arm64}"
GUEST_TESTER="${SANDBOX_AIBOXTESTER_CLI:-${AIBOX_SKILL_DIR:-$HOME/Library/Application Support/Box/engine/skills/user/aiboxtester-cli}/scripts/aiboxtester-cli-linux-aarch64}"
MAX_DURATION="${SIMPLEBASE_SANDBOX_MAX_DURATION:-90m}"
IDLE_TIMEOUT="${SIMPLEBASE_SANDBOX_IDLE_TIMEOUT:-60m}"
T_START=$(python3 -c 'import time; print(int(time.time()))')
RUN_NAME="ui-e2e-$T_START-$$"
HOST_PID=""; SANDBOX_ID=""; HOST_KEY=""
mkdir -p "$REPORT" "$HOST_DIR/data" "$HOST_DIR/cache" "$HOST_DIR/logs"
REPORT="$(cd "$REPORT" && pwd)"
HOST_DIR="$(cd "$HOST_DIR" && pwd)"

fail() { echo "[sandbox-run ERROR] $*" >&2; exit 1; }
[ -x "$HOST_BIN" ] || fail "missing signed host binary: $HOST_BIN"
[ -x "$GUEST_SIMPLEBASE" ] || fail "missing Linux arm64 SimpleBase binary: $GUEST_SIMPLEBASE"
[ -x "$GUEST_TESTER" ] || fail "missing Linux arm64 aiboxtester-cli: $GUEST_TESTER"
file -b "$GUEST_SIMPLEBASE" | grep -qi 'ELF.*aarch64' || fail "SANDBOX_SIMPLEBASE_BIN must be Linux arm64 ELF: $GUEST_SIMPLEBASE"
file -b "$GUEST_TESTER" | grep -qi 'ELF.*aarch64' || fail "SANDBOX_AIBOXTESTER_CLI must be Linux arm64 ELF: $GUEST_TESTER"

cleanup() {
  if [ -n "$SANDBOX_ID" ] && [ -n "$HOST_KEY" ]; then
    python3 "$CLIENT" --url "$HOST_URL" --api-key "$HOST_KEY" --project exe2e001 \
      --sandbox "$SANDBOX_ID" delete >/dev/null 2>&1 || true
  fi
  if [ -n "$HOST_PID" ]; then
    kill "$HOST_PID" 2>/dev/null || true
    wait "$HOST_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

cat > "$HOST_DIR/config.yaml" <<EOF
instance:
  id: "sbui-applevm-host"
storage:
  database: local
  files: local
  data_dir: "$HOST_DIR/data"
database:
  cache_dir: "$HOST_DIR/cache"
http:
  address: ":$HOST_PORT"
sandbox:
  enabled: true
  backend: applevm
  root: "$HOST_DIR/data/sandboxes"
  image: host
  workdir: /workspace
EOF

SIMPLEBASE_CONFIG_PATH="$HOST_DIR/config.yaml" \
SIMPLEBASE_AUTH_APIKEY_SECRET="sbui-applevm-apikey-secret-0123456789" \
SIMPLEBASE_AUTH_SESSION_SECRET="sbui-applevm-session-secret-0123456789" \
SIMPLEBASE_SANDBOX_BACKEND=applevm \
SIMPLEBASE_SANDBOX_MAX_DURATION="$MAX_DURATION" \
SIMPLEBASE_SANDBOX_IDLE_TIMEOUT="$IDLE_TIMEOUT" \
  "$HOST_BIN" > "$HOST_DIR/logs/server.log" 2>&1 &
HOST_PID=$!

ready=0
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30; do
  if curl -sf "$HOST_URL/health/ready" >/dev/null 2>&1; then ready=1; break; fi
  kill -0 "$HOST_PID" 2>/dev/null || break
  sleep 1
done
[ "$ready" = 1 ] || { tail -40 "$HOST_DIR/logs/server.log" >&2; fail "applevm host did not become ready"; }

json_field() { python3 -c 'import json,sys; print(json.load(sys.stdin).get(sys.argv[1], ""))' "$1" 2>/dev/null; }
HOST_TOKEN=$(curl -sS -X POST "$HOST_URL/v1/auth/password/initial" -H 'Content-Type: application/json' \
  -d '{"username":"simplebase2026","old_password":"simplebase2026","new_password":"SbuiAdmin!2026"}' | json_field access_token)
if [ -z "$HOST_TOKEN" ]; then
  HOST_TOKEN=$(curl -sS -X POST "$HOST_URL/v1/auth/login" -H 'Content-Type: application/json' \
    -d '{"username":"simplebase2026","password":"SbuiAdmin!2026"}' | json_field access_token)
fi
[ -n "$HOST_TOKEN" ] || fail "host bootstrap login failed"
curl -sf -X POST "$HOST_URL/v1/projects" -H "Authorization: Bearer $HOST_TOKEN" -H 'Content-Type: application/json' \
  -d '{"id":"exe2e001","name":"E2E applevm runner"}' >/dev/null 2>&1 || true
HOST_KEY=$(curl -sS -X POST "$HOST_URL/v1/projects/exe2e001/api-keys" -H "Authorization: Bearer $HOST_TOKEN" \
  -H 'Content-Type: application/json' -d '{"permissions":["database:read","database:write","database:admin","project:admin","llm:invoke"]}' | json_field secret)
[ -n "$HOST_KEY" ] || fail "cannot issue host API key"

GUEST_BIN_MOUNT="/mnt/simplebase-bin"
GUEST_TESTER_MOUNT="/mnt/aibox"
GUEST_BIN="$GUEST_BIN_MOUNT/$(basename "$GUEST_SIMPLEBASE")"
GUEST_CLI="$GUEST_TESTER_MOUNT/$(basename "$GUEST_TESTER")"
SANDBOX_ID=$(python3 "$CLIENT" --url "$HOST_URL" --api-key "$HOST_KEY" --project exe2e001 create \
  --host "$REPO_ROOT" --guest "$GUEST_REPO" --name "$RUN_NAME" --timeout 5400 \
  --extra-mount "$(dirname "$GUEST_SIMPLEBASE")=$GUEST_BIN_MOUNT" \
  --extra-mount "$(dirname "$GUEST_TESTER")=$GUEST_TESTER_MOUNT") || fail "create applevm sandbox failed"
[ -n "$SANDBOX_ID" ] || fail "empty sandbox id"
echo "[sandbox-run] sandbox=$SANDBOX_ID report=$REPORT" >&2

guest_exec() {
  local command="$1" log="$2"
  python3 "$CLIENT" --url "$HOST_URL" --api-key "$HOST_KEY" --project exe2e001 --sandbox "$SANDBOX_ID" \
    exec --shell "$command" --cwd /workspace --log "$log"
}

guest_exec "mkdir -p /workspace/sbui /workspace/shards /workspace/sandbox-report && command -v python3 && command -v go && command -v curl && command -v tar" \
  "$HOST_DIR/logs/guest-preflight.log" || { cat "$HOST_DIR/logs/guest-preflight.log" >&2; fail "guest preflight failed"; }

FRESH_ARG=""
[ "$FRESH" = 1 ] && FRESH_ARG="--fresh"
FIXTURES_CMD="export SIMPLEBASE_BIN='$GUEST_BIN' SBUI_DIR=/workspace/sbui SBUI_PORT=18088 FAKELLM_PORT=8788; bash '$GUEST_REPO/tests/e2e/lib/fixtures.sh' up $FRESH_ARG"
guest_exec "$FIXTURES_CMD" "$HOST_DIR/logs/fixtures.log" || { tail -60 "$HOST_DIR/logs/fixtures.log" >&2; fail "guest fixtures failed"; }

CHROMIUM_CMD='set -e; browser=$(command -v chromium || command -v chromium-browser || command -v google-chrome); test -n "$browser"; printf "%s\n" "#!/bin/sh" "exec \"$browser\" --no-sandbox \"\$@\"" > /workspace/chromium-no-sandbox; chmod 755 /workspace/chromium-no-sandbox'
guest_exec "$CHROMIUM_CMD" "$HOST_DIR/logs/browser-wrapper.log" || { cat "$HOST_DIR/logs/browser-wrapper.log" >&2; fail "Chromium is missing in guest"; }

SHARD_GROUPS=(
  "00-global,01-home,02-agents,03-models"
  "04-dashboard,05-databases"
  "06-data-browser,07-key-value,08-s3,09-gofunctions"
  "10-triggers,11-cron-jobs,12-sandboxes,13-api-preview,14-logs,15-users"
)
PIDS=()
for i in 1 2 3 4; do
  [ "$i" -le "$SHARDS" ] || continue
  modules="${SHARD_GROUPS[$((i-1))]}"
  [ -n "$ONLY" ] && modules="$ONLY"
  log="$HOST_DIR/logs/shard-$i.log"
  command="export SIMPLEBASE_BIN='$GUEST_BIN' AIBOXTESTER_CLI_BIN='$GUEST_CLI' E2E_BROWSER_BIN=/workspace/chromium-no-sandbox SBUI_DIR=/workspace/sbui SBUI_PORT=18088 FAKELLM_PORT=8788 E2E_RUN_ID=shard-$i E2E_SESSION_NAME=sbui-shard-$i; bash '$GUEST_REPO/tests/e2e/run.sh' --skip-build --only '$modules' --report '/workspace/shards/shard-$i'"
  [ "$HEADED" = 1 ] && command="$command --headed"
  guest_exec "$command" "$log" &
  PIDS+=("$!")
done
FAILED=0
for pid in "${PIDS[@]}"; do
  wait "$pid" || FAILED=$((FAILED+1))
done

SHARD_PATHS=""
for i in 1 2 3 4; do
  [ "$i" -le "$SHARDS" ] || continue
  SHARD_PATHS="$SHARD_PATHS /workspace/shards/shard-$i"
done
MERGE_CMD="python3 '$GUEST_REPO/tests/e2e/lib/merge_results.py' --output /workspace/sandbox-report --started '$T_START' --max-duration '$MAX_DURATION' --idle-timeout '$IDLE_TIMEOUT' $SHARD_PATHS"
guest_exec "$MERGE_CMD" "$HOST_DIR/logs/merge.log" || FAILED=$((FAILED+1))
guest_exec "rm -f /workspace/report.tar && tar -cf /workspace/report.tar -C /workspace/sandbox-report results.jsonl summary.md screenshots && stat -c %s /workspace/report.tar > /workspace/report.size" \
  "$HOST_DIR/logs/archive.log" || FAILED=$((FAILED+1))

fetch_report() {
  local size chunks i chunk="$HOST_DIR/report.chunk"
  python3 "$CLIENT" --url "$HOST_URL" --api-key "$HOST_KEY" --project exe2e001 --sandbox "$SANDBOX_ID" \
    read --path /workspace/report.size --output "$HOST_DIR/report.size" || return 1
  size=$(tr -dc '0-9' < "$HOST_DIR/report.size")
  case "$size" in ''|*[!0-9]*) return 1 ;; esac
  chunks=$(( (size + 524287) / 524288 ))
  : > "$HOST_DIR/report.tar"
  i=0
  while [ "$i" -lt "$chunks" ]; do
    guest_exec "dd if=/workspace/report.tar of=/workspace/report.chunk bs=524288 skip=$i count=1 status=none" "$HOST_DIR/logs/read-chunk.log" || return 1
    python3 "$CLIENT" --url "$HOST_URL" --api-key "$HOST_KEY" --project exe2e001 --sandbox "$SANDBOX_ID" \
      read --path /workspace/report.chunk --output "$chunk" || return 1
    cat "$chunk" >> "$HOST_DIR/report.tar"
    i=$((i+1))
  done
  actual=$(wc -c < "$HOST_DIR/report.tar" | tr -d ' ')
  [ "$actual" = "$size" ] || return 1
  tar -xf "$HOST_DIR/report.tar" -C "$REPORT" || return 1
  rm -f "$chunk"
  return 0
}
if ! fetch_report; then
  echo "[sandbox-run ERROR] report retrieval failed; guest logs remain in $HOST_DIR/logs" >&2
  FAILED=$((FAILED+1))
fi

echo "[sandbox-run] shards_failed=$FAILED report=$REPORT" >&2
[ "$FAILED" = 0 ]
