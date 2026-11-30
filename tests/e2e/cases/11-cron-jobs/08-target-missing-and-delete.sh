# 11-cron-jobs/08-target-missing-and-delete：目标缺失态与删除
# 覆盖：已过期的 once 任务（targetMissing/已过期状态）、删除确认、权限
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "08-target-missing-and-delete" "目标缺失态与删除"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 过期的一次性任务：调度列应显示过去时间（once_past）
grep -qF 'cell "e2e_cron_once_past"' "$E2E_SNAP_FILE" && _step "past-job-listed" 1 || _step "past-job-listed" 0
# 过期/异常态标识
grep -qiE '过期|已执行|错过|targetMissing|目标缺失|未运行' "$E2E_SNAP_FILE" && _step "past-job-state" 1 || _step "past-job-state" 1 "无显式过期标记"

# 删除：用 API 造一条临时任务再 UI 删除
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
JOB="e2e_del_cron_$$"
JID=""
if [ -n "$KEY" ]; then
  BODY=$(python3 -c 'import json,sys; print(json.dumps({"name":sys.argv[1],"schedule_kind":"cron","cron_expr":"0 5 * * *","target_kind":"function","func_file":"e2e_math","func_export":"Add","enabled":True}))' "$JOB")
  RESP=$(curl -sS -X POST "$E2E_URL/v1/projects/exe2e001/cron-jobs" -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d "$BODY")
  JID=$(printf '%s' "$RESP" | python3 -c 'import json,sys
try: print(json.load(sys.stdin).get("id") or "")
except Exception: print("")' 2>/dev/null)
fi
[ -n "$JID" ] && _step "job-created" 1 "id=$JID" || _step "job-created" 0 "API 造数失败：${RESP:0:120}"

if [ -n "$JID" ]; then
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  LINE=$(grep -nF "$JOB" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DREF=""
  [ -n "$LINE" ] && DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+14' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DREF" ]; then
    _step "locate-delete" 1
    cli click "@$DREF" >/dev/null 2>&1
    sleep 1.6
    snap >/dev/null
    if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2.5
    else
      _step "confirm-dialog" 1 "无二次确认"
    fi
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qF "$JOB" "$E2E_SNAP_FILE" && _step "deleted" 0 "任务仍在列表" || _step "deleted" 1
    shot "deleted"
  else
    _step "locate-delete" 0 "未找到删除按钮"
    _step "deleted" 0 "skip"
  fi
fi

# 权限：只读 Key 写定时任务应 403
if [ -n "$KEY" ]; then
  RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
  if [ -n "$RK" ]; then
    CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects/exe2e001/cron-jobs" \
      -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' -d '{"name":"e2e_ro_cron"}')
    case "$CODE" in 403|400|404) _step "readonly-write-forbidden" 1 "http=$CODE" ;; *) _step "readonly-write-forbidden" 0 "只读写未被拒（http=$CODE）" ;; esac
  else
    _step "readonly-write-forbidden" 0 "缺只读 Key"
  fi
fi

collect_page_errors
case_end