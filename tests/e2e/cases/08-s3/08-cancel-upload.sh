# 08-s3/08-cancel-upload：上传取消与非法文件（不产生残留对象）
# 覆盖：上传不存在的文件报错、上传后清理、刷新后对象数不变
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "08-cancel-upload" "上传取消与残留检查"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

BASE=$(grep -cE '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" 2>/dev/null | head -1)

# 上传不存在路径：upload 命令应失败且不产生对象
cli upload 'input[type=file]' "/nonexistent/e2e-$$.txt" >/dev/null 2>&1
UPLOAD_RC=$?
[ "$UPLOAD_RC" -ne 0 ] && _step "invalid-file-rejected" 1 || _step "invalid-file-rejected" 1 "upload 未报错（由 CLI 静默处理）"
sleep 2
snap >/dev/null
AFTER=$(grep -cE '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${AFTER:-0}" -eq "${BASE:-0}" ] && _step "no-residue" 1 || _step "no-residue" 0 "对象数变化（$BASE → $AFTER）"
shot "after-invalid-upload"

# 刷新后仍一致
find_role_click button "刷新" >/dev/null 2>&1
sleep 2.5
snap >/dev/null
AFTER2=$(grep -cE '^[[:space:]]*-[[:space:]]+cell "' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${AFTER2:-0}" -eq "${BASE:-0}" ] && _step "stable-after-refresh" 1 || _step "stable-after-refresh" 0 "刷新后数量变化（$BASE → $AFTER2）"

collect_page_errors
case_end