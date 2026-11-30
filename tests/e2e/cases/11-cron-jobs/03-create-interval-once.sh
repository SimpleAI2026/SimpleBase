# 11-cron-jobs/03-create-interval-once：固定间隔与一次性执行
# 覆盖：切到固定间隔（数值+单位）、切到一次性（datetime 注入）、创建成功
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "11-cron-jobs" "03-create-interval-once" "固定间隔与一次性任务"

nav "cron-jobs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5

# 固定间隔
find_role_click button "新建定时任务" >/dev/null 2>&1
sleep 2
fill_by_label "任务名" "e2e_interval_$$" >/dev/null 2>&1
if find_role_click radio "固定间隔"; then
  _step "switch-interval" 1
  sleep 1.5
  snap >/dev/null
  # 间隔数值 + 单位下拉
  grep -qiE 'spinbutton|textbox.*(间隔|每)' "$E2E_SNAP_FILE" && _step "interval-value" 1 || _step "interval-value" 0
  grep -qE 'combobox.*(小时|分钟|天|秒)' "$E2E_SNAP_FILE" && _step "interval-unit" 1 || _step "interval-unit" 0
  shot "interval-form"
  # 填目标函数
  FREF=$(grep -E 'combobox "云函数文件"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$FREF" ]; then
    cli click "@$FREF" >/dev/null 2>&1; sleep 1.1
    find_role_click option "e2e_math" >/dev/null 2>&1 || find_role_click option "e2e_math.go" >/dev/null 2>&1
    sleep 1.1
    snap >/dev/null
    EREF=$(grep -E 'combobox "导出函数"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    [ -n "$EREF" ] && { cli click "@$EREF" >/dev/null 2>&1; sleep 1.1; find_role_click option "Add" >/dev/null 2>&1; sleep 1; }
  fi
  find_role_click button "确定" >/dev/null 2>&1
  I_OK=0
  for i in 1 2 3 4 5; do
    sleep 1.2
    snap >/dev/null
    grep -qE 'heading "新建定时任务"' "$E2E_SNAP_FILE" || { I_OK=1; break; }
  done
  expect_step "interval-created" "$I_OK" "固定间隔任务未创建"
else
  _step "switch-interval" 0 "无法切到固定间隔"
  _step "interval-value" 0 "skip"
  _step "interval-unit" 0 "skip"
  _step "interval-created" 0 "skip"
fi

# 一次性执行
find_role_click button "新建定时任务" >/dev/null 2>&1
sleep 2
fill_by_label "任务名" "e2e_once_$$" >/dev/null 2>&1
if find_role_click radio "一次性执行"; then
  _step "switch-once" 1
  sleep 1.8
  snap >/dev/null
  # 日期时间选择器（年/月/日/小时/分钟 spinbutton，默认全 0 → 必须先填）
  grep -qE 'spinbutton "年' "$E2E_SNAP_FILE" && _step "once-datetime" 1 || _step "once-datetime" 0
  # 填未来时间（明天 10:30）
  # 注：分段 spinbutton 被原生 input#cron-run-at 覆盖，直接对该 input 用原生 setter 注入本地时间
  RUNAT=$(date -v+1d '+%Y-%m-%dT10:30')
  b64=$(python3 - "$RUNAT" <<'PY' | base64 | tr -d '\n'
import sys
val = sys.argv[1]
js = ("(function(){var i=document.querySelector('input#cron-run-at');if(!i)return 'NOINPUT';"
      "var s=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set;"
      "s.call(i,'%s');"
      "i.dispatchEvent(new Event('input',{bubbles:true}));"
      "i.dispatchEvent(new Event('change',{bubbles:true}));"
      "return i.value})()" % val)
print(js, end='')
PY
)
  RES=$(cli eval -b "$b64" 2>/dev/null)
  _step "datetime-filled" 1 "运行时间=$RES"
  # 目标函数
  snap >/dev/null
  FREF=$(grep -E 'combobox "云函数文件"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$FREF" ]; then
    cli click "@$FREF" >/dev/null 2>&1; sleep 1.1
    find_role_click option "e2e_math" >/dev/null 2>&1 || find_role_click option "e2e_math.go" >/dev/null 2>&1
    sleep 1.1
    snap >/dev/null
    EREF=$(grep -E 'combobox "导出函数"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    [ -n "$EREF" ] && { cli click "@$EREF" >/dev/null 2>&1; sleep 1.1; find_role_click option "Add" >/dev/null 2>&1; sleep 1; }
  fi
  shot "once-form"
  snap >/dev/null
  grep -E 'button "确定"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "once-submit-enabled" 1 || _step "once-submit-enabled" 0 "确定仍禁用"
  find_role_click button "确定" >/dev/null 2>&1
  O_OK=0
  for i in 1 2 3 4 5 6; do
    sleep 1.2
    snap >/dev/null
    grep -qE 'heading "新建定时任务"' "$E2E_SNAP_FILE" || { O_OK=1; break; }
  done
  expect_step "once-created" "$O_OK" "一次性任务未创建"
  shot "once-created"
else
  _step "switch-once" 0 "无法切到一次性执行"
  _step "once-datetime" 0 "skip"
  _step "once-created" 0 "skip"
fi

# 关闭残留弹窗
press_key Escape
sleep 1

# 清理：删除本轮创建的 interval / once 任务
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
if [ -n "$KEY" ]; then
  curl -sS "$E2E_URL/v1/projects/exe2e001/cron-jobs" -H "Authorization: Bearer $KEY" \
    | python3 -c 'import json,sys
d=json.load(sys.stdin); items=d.get("jobs") or d.get("items") or []
for j in items:
    if (j.get("name") or "").startswith("e2e_interval_") or (j.get("name") or "").startswith("e2e_once_"):
        print(j["id"])' 2>/dev/null > /tmp/e2e_cron_clean.txt
  while read -r id; do
    [ -n "$id" ] && curl -sS -o /dev/null -X DELETE "$E2E_URL/v1/projects/exe2e001/cron-jobs/$id" -H "Authorization: Bearer $KEY"
  done < /tmp/e2e_cron_clean.txt
  _step "cleanup" 1
fi

collect_page_errors
case_end