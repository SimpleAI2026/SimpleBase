# 08-s3/03-open-preview：对象预览弹窗（文本 / 链接 / 下载）
# 前置：exe2e001 的 docs/README.md（文本对象）
# 覆盖：打开对象、预览弹窗动作（复制内容/复制链接/在站点中打开/下载）、关闭
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "03-open-preview" "对象预览弹窗"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 进入 docs/
DREF=$(grep -E 'button "docs/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$DREF" ] && { cli click "@$DREF" >/dev/null 2>&1; sleep 2.5; snap >/dev/null; }
grep -qE 'cell "docs/README.md"' "$E2E_SNAP_FILE" && _step "object-listed" 1 || _step "object-listed" 0

# 点「打开」
LINE=$(grep -nF 'cell "docs/README.md"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
OREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "打开"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$OREF" ]; then
  cli click "@$OREF" >/dev/null 2>&1 && _step "open-object" 1 || _step "open-object" 0
  sleep 2.5
  snap >/dev/null
  expect_text "README.md" "preview-title"
  for b in 复制链接 在站点中打开 下载 关闭; do
    grep -qE "button \"$b\"" "$E2E_SNAP_FILE" && _step "action-$b" 1 || _step "action-$b" 0
  done
  # 复制内容按钮存在（文本对象可复制；二进制时为禁用）
  grep -qE 'button "复制内容"' "$E2E_SNAP_FILE" && _step "action-copy-content" 1 || _step "action-copy-content" 0
  shot "preview"

  # 关掉预览
  find_role_click button "关闭" >/dev/null 2>&1 || press_key Escape
  sleep 1.2
  snap >/dev/null
  grep -qE 'heading "README.md"' "$E2E_SNAP_FILE" && _step "preview-closed" 0 "预览未关闭" || _step "preview-closed" 1
else
  _step "open-object" 0 "未找到打开按钮"
  for b in preview-title action-复制链接 action-在站点中打开 action-下载 action-关闭 action-copy-content; do _step "$b" 0 "skip"; done
  _step "preview-closed" 0 "skip"
fi

collect_page_errors
case_end