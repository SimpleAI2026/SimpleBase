# 05-databases/03-sql-create-delete：新建 SQL 库 → 列表出现 → 删除
# 前置：exe2e003 为空项目（架构约束：每项目仅一个用户库）
# 覆盖：空态、建库、列表出现、删除（无二次确认直接删）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "03-sql-create-delete" "新建 SQL 库并删除"

DB_NAME="e2e_crud$$"

nav "databases"
switch_project exe2e003 || expect_step "switch-project" 0 "cannot switch to exe2e003"

# 前置清理：上轮残留库会让新建返回 409，先删干净
snap >/dev/null
if grep -qE 'button "查看数据 [^"]* 的数据"' "$E2E_SNAP_FILE"; then
  for round in 1 2; do
    snap >/dev/null
    ROW=$(grep -nE 'button "查看数据 [^"]* 的数据"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    [ -n "$ROW" ] || break
    DREF=$(awk -v s="$ROW" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    [ -n "$DREF" ] || break
    cli click "@$DREF" >/dev/null 2>&1
    sleep 1.5
    snap >/dev/null
    # 确认弹窗标题为「删除为异步操作，确认继续？」，按钮是「确定」
    if grep -qiE '删除.*确认|确认继续|异步操作' "$E2E_SNAP_FILE"; then
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    fi
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 1
  done
fi

# 空项目初始态
snap >/dev/null
if grep -qE 'button "查看数据 [^"]* 的数据"' "$E2E_SNAP_FILE"; then
  _step "empty-state" 0 "项目非空（残留库未清理）"
else
  _step "empty-state" 1
fi

# 新建 SQL 库
find_role_click button "新建数据库" && expect_step "open-dialog" 1 || expect_step "open-dialog" 0
sleep 0.8
find_role_click button "SQL 数据" >/dev/null 2>&1
fill_by_label "名称" "$DB_NAME" && expect_step "fill-name" 1 || expect_step "fill-name" 0
sleep 0.5
shot "dialog-filled"
find_role_click button "确定" && expect_step "submit" 1 || expect_step "submit" 0

# 创建成功判据：弹窗关闭（失败时弹窗保留）
CLOSED=0
for i in 1 2 3 4 5 6; do
  sleep 1
  snap >/dev/null
  grep -qE 'heading "新建数据库"' "$E2E_SNAP_FILE" || { CLOSED=1; break; }
done
expect_step "dialog-closed" "$CLOSED" "弹窗未关闭（创建可能失败）"

# 列表出现新库（仅在弹窗关闭后判断，避免误用输入框文本）
CREATED=0
if [ "$CLOSED" = "1" ]; then
  for i in 1 2 3 4; do
    snap >/dev/null
    grep -qF "$DB_NAME" "$E2E_SNAP_FILE" && { CREATED=1; break; }
    sleep 1
  done
fi
expect_step "created-in-list" "$CREATED" "列表未出现 $DB_NAME"
shot "created"

if [ "$CREATED" = "1" ]; then
  # 删除：同一份快照内定位「该行 + 该行删除按钮」，失败则刷新重试
  DELREF=""
  for attempt in 1 2 3; do
    snap >/dev/null
    ROWLINE=$(grep -nF "$DB_NAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    if [ -n "$ROWLINE" ]; then
      DELREF=$(awk -v start="$ROWLINE" 'NR>=start && NR<=start+14' "$E2E_SNAP_FILE" \
        | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    fi
    [ -n "$DELREF" ] && break
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 1.2
  done
  if [ -n "$DELREF" ]; then
    cli click "@$DELREF" >/dev/null 2>&1 && expect_step "click-delete" 1 || expect_step "click-delete" 0
    sleep 1.5
    snap >/dev/null
    if grep -qiE '删除.*确认|确认继续|异步操作|确定删除|确认删除|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    else
      _step "confirm-dialog" 1 "无独立确认弹窗（直接删除）"
    fi
    GONE=0
    for i in 1 2 3 4 5 6; do
      snap >/dev/null
      grep -qF "$DB_NAME" "$E2E_SNAP_FILE" || { GONE=1; break; }
      sleep 1
    done
    expect_step "deleted-from-list" "$GONE" "删除后仍在列表"
  else
    expect_step "click-delete" 0 "未找到该行删除按钮"
  fi
fi
shot "final"

collect_page_errors
case_end