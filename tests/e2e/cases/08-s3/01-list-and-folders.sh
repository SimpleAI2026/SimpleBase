# 08-s3/01-list-and-folders：对象列表、文件夹分组与面包屑
# 前置：exe2e001 已造 reports/、images/、docs/、big/ 前缀与若干对象
# 覆盖：根目录文件夹列表、进入文件夹、面包屑返回根目录
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "01-list-and-folders" "对象列表与文件夹导航"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 表头
for h in 文件 大小 修改时间 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qF 'columnheader "外部访问"' "$E2E_SNAP_FILE" && _step "header-visibility" 1 || _step "header-visibility" 0
grep -qF 'columnheader "访问 URL"' "$E2E_SNAP_FILE" && _step "header-access-url" 1 || _step "header-access-url" 0
grep -qE 'button "上传对象"' "$E2E_SNAP_FILE" && _step "upload-object" 1 || _step "upload-object" 0
grep -qE 'button "上传目录"' "$E2E_SNAP_FILE" && _step "upload-folder" 1 || _step "upload-folder" 0
grep -qF 'textbox "前缀筛选' "$E2E_SNAP_FILE" && _step "prefix-filter" 1 || _step "prefix-filter" 0
shot "root"

# 文件夹分组（reports/images/docs/big）
for d in reports images docs big; do
  grep -qE "button \"$d/\"" "$E2E_SNAP_FILE" && _step "folder-$d" 1 || _step "folder-$d" 0
done

# 进入 images/ → 面包屑出现根目录按钮，对象可见
IREf=$(grep -E 'button "images/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$IREf" ]; then
  cli click "@$IREf" >/dev/null 2>&1 && _step "enter-folder" 1 || _step "enter-folder" 0
  sleep 2.5
  snap >/dev/null
  grep -qE 'navigation "当前目录路径"' "$E2E_SNAP_FILE" && _step "breadcrumb-nav" 1 || _step "breadcrumb-nav" 0
  grep -qE 'button "根目录"' "$E2E_SNAP_FILE" && _step "breadcrumb-root" 1 || _step "breadcrumb-root" 0
  grep -qE 'cell "images/' "$E2E_SNAP_FILE" && _step "folder-contents" 1 || _step "folder-contents" 0
  grep -F 'textbox "前缀筛选' "$E2E_SNAP_FILE" | grep -q 'images/' && _step "prefix-synced" 1 || _step "prefix-synced" 0
  shot "images-folder"

  # 返回根目录
  find_role_click button "根目录" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  grep -qE 'button "reports/"' "$E2E_SNAP_FILE" && _step "back-to-root" 1 || _step "back-to-root" 0
else
  _step "enter-folder" 0 "未找到 images/ 文件夹"
  for s in breadcrumb-nav breadcrumb-root folder-contents prefix-synced back-to-root; do _step "$s" 0 "skip"; done
fi

collect_page_errors
case_end