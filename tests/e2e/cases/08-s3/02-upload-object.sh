# 08-s3/02-upload-object：上传对象（隐藏 file input）
# 覆盖：上传按钮触发文件选择、上传后对象出现在列表、清理

source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "02-upload-object" "上传对象"

FNAME="e2e-upload-$$.txt"
TMPF="${TMPDIR:-/tmp}/$FNAME"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

printf 'e2e upload content %s\n' "$$" > "$TMPF"
[ -s "$TMPF" ] && _step "prepare-file" 1 || _step "prepare-file" 0 "临时文件创建失败"

# 上传：page 上有两个隐藏 file input（对象 / 目录），取第一个
cli upload 'input[type=file]' "$TMPF" >/dev/null 2>&1 && _step "upload-triggered" 1 || _step "upload-triggered" 0 "upload 命令失败"

# 等待列表出现新对象
FOUND=0
for i in 1 2 3 4 5 6 7 8; do
  sleep 1.2
  snap >/dev/null
  grep -qF "$FNAME" "$E2E_SNAP_FILE" && { FOUND=1; break; }
  [ $i -eq 4 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "uploaded-visible" "$FOUND" "上传后未在列表出现"
shot "uploaded"

# 校验大小列非空
if [ "$FOUND" = "1" ]; then
  LINE=$(grep -nF "$FNAME" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  ROWTXT=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE")
  printf '%s' "$ROWTXT" | grep -qE 'cell "[0-9]+(\.[0-9]+)? (B|KB|MB)"' && _step "size-column" 1 || _step "size-column" 0 "大小列未显示"
  shot "row-detail"

  # 清理：删除刚上传的对象
  DELREF=$(printf '%s' "$ROWTXT" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DELREF" ]; then
    cli click "@$DELREF" >/dev/null 2>&1
    sleep 1.5
    snap >/dev/null
    if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    fi
    GONE=0
    for i in 1 2 3 4; do
      snap >/dev/null
      grep -qF "$FNAME" "$E2E_SNAP_FILE" || { GONE=1; break; }
      sleep 1
    done
    expect_step "cleanup-deleted" "$GONE" "清理删除失败"
  else
    _step "cleanup-deleted" 0 "未找到删除按钮"
  fi
fi
rm -f "$TMPF"

collect_page_errors
case_end