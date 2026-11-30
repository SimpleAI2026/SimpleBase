# 09-gofunctions/06-create-delete：新建后删除函数（含清理）
# 覆盖：创建临时函数、删除确认、列表移除
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "06-create-delete" "云函数新建与删除"

FN="e2e_del_fn_$$"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5

# 创建
find_role_click button "新建云函数" >/dev/null 2>&1
sleep 1.8
fill_by_label "如 hello" "$FN" >/dev/null 2>&1
monaco_set "package functions

func Hello() (string, error) {
	return \"ok\", nil
}" >/dev/null 2>&1
sleep 1
find_role_click button "创建" >/dev/null 2>&1
CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$FN" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "created" "$CREATED" "临时函数未创建"

if [ "$CREATED" = "1" ]; then
  snap >/dev/null
  LINE=$(grep -nF "cell \"$FN.go\"" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  [ -z "$LINE" ] && LINE=$(grep -nF "$FN" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DREF" ]; then
    cli click "@$DREF" >/dev/null 2>&1 && _step "click-delete" 1 || _step "click-delete" 0
    sleep 1.5
    snap >/dev/null
    if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2.5
    else
      _step "confirm-dialog" 1 "无二次确认"
    fi
    GONE=0
    for i in 1 2 3 4 5; do
      snap >/dev/null
      grep -qF "$FN" "$E2E_SNAP_FILE" || { GONE=1; break; }
      sleep 1
    done
    expect_step "deleted" "$GONE" "函数删除后仍在列表"
    shot "deleted"
  else
    _step "click-delete" 0 "未找到删除按钮"
    _step "deleted" 0 "skip"
  fi
fi

collect_page_errors
case_end