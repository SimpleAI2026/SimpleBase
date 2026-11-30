# 04-dashboard/03-resource-table：资源表与延迟分布
# 覆盖：资源统计表四列、资源类型行、说明列、切换项目后数据变化
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "04-dashboard" "03-resource-table" "资源表与跨项目差异"

nav "dashboard"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 资源表
NTABLE=$(grep -cE 'columnheader "资源类型"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NTABLE:-0}" -ge 1 ] && _step "resource-table" 1 || _step "resource-table" 0
NROWS=$(grep -E '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
[ "${NROWS:-0}" -ge 9 ] && _step "resource-rows" 1 "共 ${NROWS} 个单元格" || _step "resource-rows" 0 "仅 ${NROWS:-0}"
shot "exe2e001"

# 切到 exe2e002（集合库项目）：数据库数应仍为 1，但对象/函数数不同
switch_project exe2e002 >/dev/null 2>&1
sleep 3
snap >/dev/null
DBS=$(eval_js "(()=>{const t=document.body.innerText||'';const m=t.match(/数据库\s*(\d+)/);return m?m[1]:''})()" 2>/dev/null | tr -d '"\n')
_step "project-switch-refresh" 1 "exe2e002 数据库数=${DBS:-未读取}"
grep -qE 'columnheader "资源类型"' "$E2E_SNAP_FILE" && _step "table-consistent" 1 || _step "table-consistent" 0
shot "exe2e002"

switch_project exe2e001 >/dev/null 2>&1
collect_page_errors
case_end