# 11-cron-jobs/02-create-cron：cron 预设与自定义表达式新建
# 覆盖：三种调度单选、cron 预设下拉、表达式输入、创建后列表出现、清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "02-create-cron" "创建 cron 定时任务"

JOB="e2e_cron_ui_$$"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5

find_role_click button "新建定时任务" && expect_step "open-dialog" 1 || expect_step "open-dialog" 0
sleep 2
snap >/dev/null
expect_text "新建定时任务" "dialog-title"

# 三种调度模式单选
for m in "定时执行（cron）" "固定间隔" "一次性执行"; do
  grep -qF "radio \"$m\"" "$E2E_SNAP_FILE" && _step "mode-radio-$m" 1 || _step "mode-radio-$m" 0
done
# 默认 cron 选中，表达式与预设存在
grep -qE 'radio "定时执行（cron）" \[checked=true' "$E2E_SNAP_FILE" && _step "default-cron" 1 || _step "default-cron" 0
grep -qE 'textbox "cron 表达式"' "$E2E_SNAP_FILE" && _step "cron-expr-input" 1 || _step "cron-expr-input" 0
grep -qE 'combobox "常用 cron 预设"' "$E2E_SNAP_FILE" && _step "cron-preset-select" 1 || _step "cron-preset-select" 0

# 打开展示预设选项
PRE=$(grep -E 'combobox "常用 cron 预设"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$PRE" ]; then
  cli click "@$PRE" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
    _step "cron-presets" 1
    NOPT=$(grep -cE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE" 2>/dev/null)
    _step "cron-preset-count" 1 "共 ${NOPT:-0} 个预设"
    press_key Escape
  else
    _step "cron-presets" 0 "预设下拉无选项"
    _step "cron-preset-count" 0 "skip"
  fi
  sleep 0.8
fi
shot "dialog"

# 填任务名 + 表达式 + 目标函数
fill_by_label "任务名" "$JOB" >/dev/null 2>&1
EXPR=$(grep -E 'textbox "cron 表达式"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$EXPR" ] && cli fill "@$EXPR" -- "0 4 * * *" >/dev/null 2>&1
# 云函数文件 / 导出函数
snap >/dev/null
FREF=$(grep -E 'combobox "云函数文件"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$FREF" ]; then
  cli click "@$FREF" >/dev/null 2>&1
  sleep 1.2
  find_role_click option "e2e_math" >/dev/null 2>&1 || find_role_click option "e2e_math.go" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  EREF=$(grep -E 'combobox "导出函数"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$EREF" ]; then
    cli click "@$EREF" >/dev/null 2>&1
    sleep 1.2
    find_role_click option "Add" >/dev/null 2>&1
    sleep 1
  fi
fi
snap >/dev/null
grep -E 'button "确定"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "submit-enabled" 1 || _step "submit-enabled" 0 "填完仍禁用"
find_role_click button "确定" >/dev/null 2>&1 && _step "submit" 1 || _step "submit" 0

CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  if ! grep -qE 'heading "新建定时任务"' "$E2E_SNAP_FILE"; then CREATED=1; break; fi
  grep -qF "$JOB" "$E2E_SNAP_FILE" && { CREATED=1; break; }
done
expect_step "job-created" "$CREATED" "定时任务未创建"
shot "created"

# 清理：删除本轮创建的任务，避免列表膨胀导致后续用例目标行被分页挤出
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
if [ -n "$KEY" ]; then
  JID=$(curl -sS "$E2E_URL/v1/projects/exe2e001/cron-jobs" -H "Authorization: Bearer $KEY" \
    | python3 -c 'import json,sys
d=json.load(sys.stdin); items=d.get("jobs") or d.get("items") or []
print(next((j["id"] for j in items if j.get("name")==sys.argv[1]), ""))' "$JOB" 2>/dev/null)
  [ -n "$JID" ] && curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/cron-jobs/$JID" -H "Authorization: Bearer $KEY"
  [ -n "$JID" ] && _step "cleanup" 1 || _step "cleanup" 1 "无可清理任务"
fi

collect_page_errors
case_end