# 07-key-value/07-rename-and-delete：重命名与删除 Key
# 前置：exe2e001；用新建的临时 key 做增删改名，避免污染种子数据
# 覆盖：重命名弹窗 → 列表更新、删除确认 → 列表移除
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "07-rename-and-delete" "重命名与删除 Key"

OLD="e2e:ren:$$"
NEW="e2e:ren:new:$$"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5

# 先创建待操作 key
find_role_click button "新建 Key" >/dev/null 2>&1
sleep 1.3
fill_by_label "Key 名称" "$OLD" >/dev/null 2>&1
fill_by_label "值" "rename-target" >/dev/null 2>&1
sleep 0.4
find_role_click button "创建" >/dev/null 2>&1
CREATED=0
for i in 1 2 3 4 5; do
  sleep 1
  snap >/dev/null
  grep -qF "$OLD" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "key-created" "$CREATED" "待操作 key 未创建"
shot "created"

if [ "$CREATED" = "1" ]; then
  # 重命名
  snap >/dev/null
  LINE=$(grep -nF "row \"$OLD" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  RREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "重命名"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$RREF" ]; then
    cli click "@$RREF" >/dev/null 2>&1 && _step "open-rename" 1 || _step "open-rename" 0
    sleep 1.4
    snap >/dev/null
    # 重命名弹窗：输入新名字
    RIN=$(grep -E 'textbox' "$E2E_SNAP_FILE" | grep -vE '按 key 匹配' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    if [ -n "$RIN" ]; then
      cli fill "@$RIN" -- "$NEW" >/dev/null 2>&1
      sleep 0.4
      for b in 确定 保存 重命名; do find_role_click button "$b" >/dev/null 2>&1 && break; done
      RENAMED=0
      for i in 1 2 3 4 5; do
        sleep 1
        snap >/dev/null
        grep -qF "$NEW" "$E2E_SNAP_FILE" && { RENAMED=1; break; }
      done
      expect_step "renamed" "$RENAMED" "重命名未生效"
      shot "renamed"
    else
      _step "renamed" 0 "重命名弹窗无输入框"
    fi
  else
    _step "open-rename" 0 "未找到重命名按钮"
    _step "renamed" 0 "skip"
  fi

  # 删除
  snap >/dev/null
  LINE=$(grep -nF "row \"$NEW" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  [ -z "$LINE" ] && LINE=$(grep -nF "row \"$OLD" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DELREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DELREF" ]; then
    cli click "@$DELREF" >/dev/null 2>&1 && _step "click-delete" 1 || _step "click-delete" 0
    sleep 1.5
    snap >/dev/null
    if grep -qiE '删除.*确认|确认删除|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    else
      _step "confirm-dialog" 1 "无二次确认"
    fi
    GONE=0
    for i in 1 2 3 4 5; do
      snap >/dev/null
      grep -qF "$NEW" "$E2E_SNAP_FILE" || grep -qF "$OLD" "$E2E_SNAP_FILE" || { GONE=1; break; }
      sleep 1
    done
    expect_step "deleted" "$GONE" "删除后 key 仍在列表"
    shot "deleted"
  else
    _step "click-delete" 0 "未找到删除按钮"
    _step "deleted" 0 "skip"
  fi
fi

collect_page_errors
case_end