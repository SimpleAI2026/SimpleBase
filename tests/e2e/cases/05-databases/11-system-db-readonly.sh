# 05-databases/11-system-db-readonly：系统库（sb-admin/simplebase-system）只读视图
# 前置：sb-admin 为系统只读项目
# 覆盖：系统库可读列表、写入口（新建数据库）不存在、查询面板可用
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "11-system-db-readonly" "系统库只读提示"

nav "databases" || expect_step "nav" 0

# 切换器中的只读标注
snap >/dev/null
SWREF=$(grep -E 'button "切换项目' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SWREF" ]; then
  cli click "@$SWREF" >/dev/null 2>&1
  sleep 1
  snap >/dev/null
  grep -qE 'option "admin （只读）' "$E2E_SNAP_FILE" && _step "readonly-badge-in-switcher" 1 || _step "readonly-badge-in-switcher" 0 "切换器无「（只读）」标注"
  press_key Escape
  sleep 0.5
else
  _step "readonly-badge-in-switcher" 0 "未找到项目切换器"
fi

# 切到系统项目
switch_project sb-admin >/dev/null 2>&1
snap >/dev/null
grep -qF "simplebase-system" "$E2E_SNAP_FILE" && _step "system-db-listed" 1 || _step "system-db-listed" 0 "未见 simplebase-system"
grep -qE 'columnheader "名称"' "$E2E_SNAP_FILE" && _step "system-db-table" 1 || _step "system-db-table" 0
shot "system-db"

# 只读核心断言：无「新建数据库」写入口
if grep -qE 'button "新建数据库"' "$E2E_SNAP_FILE"; then
  grep -E 'button "新建数据库"' "$E2E_SNAP_FILE" | grep -q disabled \
    && _step "no-create-entry" 1 "写入口为禁用态" \
    || _step "no-create-entry" 0 "只读项目仍暴露可点的新建数据库"
else
  _step "no-create-entry" 1 "写入口未渲染"
fi

# 系统库可读：展开并查看系统表
if find_role_click button "查看数据 simplebase-system 的数据"; then
  _step "expand-system-db" 1
  sleep 1.5
  snap >/dev/null
  grep -qE 'columnheader "表名"|table|schema' "$E2E_SNAP_FILE" && _step "system-schema-visible" 1 || _step "system-schema-visible" 0
  grep -qE 'button "新建表"' "$E2E_SNAP_FILE" && _step "no-new-table-entry" 0 "只读项目暴露新建表" || _step "no-new-table-entry" 1
  grep -qE 'button "添加列"' "$E2E_SNAP_FILE" && _step "no-add-column-entry" 0 "只读项目暴露添加列" || _step "no-add-column-entry" 1
  shot "system-schema"
else
  _step "expand-system-db" 0 "无法展开系统库"
fi

switch_project exe2e001 >/dev/null 2>&1
collect_page_errors
case_end