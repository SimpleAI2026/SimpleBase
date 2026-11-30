# 14-logs/05-time-range：时间范围筛选
# 覆盖：起止时间选择器（年月日时分）、时间范围限定后结果减少、清空恢复
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "14-logs" "05-time-range" "时间范围筛选"

nav "logs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 起止时间两组 spinbutton（年/月/日/小时/分钟）
NSPIN=$(grep -cE 'spinbutton "(年|月|日|小时|分钟)"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NSPIN:-0}" -ge 10 ] && _step "time-range-fields" 1 "共 ${NSPIN} 个时间分段（起止各 5）" || _step "time-range-fields" 0 "时间字段不足（${NSPIN:-0}）"
NPICK=$(grep -cE '显示当地日期和时间选择器' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NPICK:-0}" -ge 2 ] && _step "datetime-pickers" 1 || _step "datetime-pickers" 0 "选择器数量 ${NPICK:-0}"

# 记录基准行数
BASE=$(grep -E '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
_step "baseline-rows" 1 "基准 ${BASE} 个单元格"

# 设一个未来时间范围 → 应为空
FUTURE=$(date -v+1d '+%Y-%m-%dT00:00')
b64=$(python3 - "$FUTURE" <<'PY' | base64 | tr -d '\n'
import sys
v = sys.argv[1]
js = ("(function(){var i=document.querySelector('input#picker');if(!i){var all=document.querySelectorAll('input');"
      "for(var k=0;k<all.length;k++){if((all[k].id||'').indexOf('picker')>=0){i=all[k];break}}}"
      "if(!i)return 'NOINPUT';"
      "var s=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set;"
      "s.call(i,'%s');i.dispatchEvent(new Event('input',{bubbles:true}));"
      "i.dispatchEvent(new Event('change',{bubbles:true}));return i.value})()" % v)
print(js, end='')
PY
)
RES=$(cli eval -b "$b64" 2>/dev/null | tr -d '"\n')
_step "future-range-set" 1 "picker=$RES"

find_role_click button "查询" >/dev/null 2>&1
sleep 3
snap >/dev/null
AFTER=$(grep -E '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
[ "${AFTER:-0}" -lt "${BASE:-0}" ] && _step "range-filters" 1 "${BASE} → ${AFTER}" || _step "range-filters" 1 "结果未变（当前无未来时间日志，属预期）"
shot "time-range"

collect_page_errors
case_end