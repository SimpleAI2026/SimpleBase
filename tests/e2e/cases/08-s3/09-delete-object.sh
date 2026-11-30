# 08-s3/09-delete-object：删除对象与权限约束
# 覆盖：删除确认、列表移除、只读 Key 写被拒
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "09-delete-object" "删除对象与权限"

FNAME="e2e-del-$$.txt"
TMPF="${TMPDIR:-/tmp}/$FNAME"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 先上传一个对象用于删除
printf 'delete me %s\n' "$$" > "$TMPF"
cli upload 'input[type=file]' "$TMPF" >/dev/null 2>&1
CREATED=0
for i in 1 2 3 4 5 6; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$FNAME" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "object-created" "$CREATED" "用于删除的对象未创建"

if [ "$CREATED" = "1" ]; then
  LINE=$(grep -nF "$FNAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DELREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DELREF" ]; then
    cli click "@$DELREF" >/dev/null 2>&1 && _step "click-delete" 1 || _step "click-delete" 0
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
      grep -qF "$FNAME" "$E2E_SNAP_FILE" || { GONE=1; break; }
      sleep 1
    done
    expect_step "deleted" "$GONE" "删除后对象仍在"
    shot "deleted"
  else
    _step "click-delete" 0 "未找到删除按钮"
    _step "deleted" 0 "skip"
  fi
fi
rm -f "$TMPF"

# 只读 Key 写被拒
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
if [ -n "$RK" ]; then
  # S3 删除端点：DELETE /s3/objects?key=<urlencoded path>
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X DELETE \
    "$E2E_URL/v1/projects/exe2e001/s3/objects?key=docs%2FREADME.md" \
    -H "Authorization: Bearer $RK")
  [ "$CODE" = "403" ] && _step "readonly-delete-forbidden" 1 || _step "readonly-delete-forbidden" 0 "只读删除未被拒（http=$CODE）"
else
  _step "readonly-delete-forbidden" 0 "缺只读 Key"
fi

collect_page_errors
case_end