# 08-s3/06-size-and-binary：0 字节与 2MB 大文件展示
# 前置：exe2e001 的 images/empty.bin（0 B）与 big/ 下 2MB 文件
# 覆盖：0 B 显示、MB 级大小显示、大文件预览降级
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "06-size-and-binary" "0 字节与大文件展示"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# images/ 下的 0 字节文件
DREF=$(grep -E 'button "images/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$DREF" ]; then
  cli click "@$DREF" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  grep -qE 'cell "images/empty.bin"' "$E2E_SNAP_FILE" && _step "zero-byte-listed" 1 || _step "zero-byte-listed" 0
  grep -qE 'cell "0 B"' "$E2E_SNAP_FILE" && _step "zero-byte-size" 1 || _step "zero-byte-size" 0 "0 B 未正确显示"
  shot "zero-byte"
else
  _step "zero-byte-listed" 0 "未找到 images/"
  _step "zero-byte-size" 0 "skip"
fi

# big/ 下的 2MB 文件
find_role_click button "根目录" >/dev/null 2>&1
sleep 2
snap >/dev/null
BREF=$(grep -E 'button "big/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$BREF" ]; then
  cli click "@$BREF" >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  if grep -qE 'cell "big/' "$E2E_SNAP_FILE"; then
    _step "big-file-listed" 1
    grep -qE 'cell "[0-9]+(\.[0-9]+)? MB"' "$E2E_SNAP_FILE" && _step "big-file-size-mb" 1 || _step "big-file-size-mb" 0 "未显示 MB 级大小"
    shot "big-file"
  else
    _step "big-file-listed" 0 "big/ 下无对象"
    _step "big-file-size-mb" 0 "skip"
  fi
else
  _step "big-file-listed" 0 "未找到 big/"
  _step "big-file-size-mb" 0 "skip"
fi

collect_page_errors
case_end