# 09-gofunctions/04-edit-and-unpublished：编辑保存后出现「未发布」角标
# 前置：exe2e001 的 e2e_math（生效版 = 最新版）
# 覆盖：编辑器打开、Monaco 注入新代码、保存后版本列出现未发布标记
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "04-edit-and-unpublished" "编辑保存与未发布角标"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# 记录编辑前生效版/最新版
LINE=$(grep -nF 'cell "e2e_math.go"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
BEFORE_VERS=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -oE 'cell "v[0-9]+"' | tr '\n' ' ')

EREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "编辑"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "open-editor" 0 "未找到编辑按钮"
else
  cli click "@$EREF" >/dev/null 2>&1 && expect_step "open-editor" 1 || expect_step "open-editor" 0
  sleep 2.5
  snap >/dev/null
  grep -qE 'textbox "Editor content"|monaco' "$E2E_SNAP_FILE" && _step "editor-present" 1 || _step "editor-present" 0
  shot "editor"

  # 注入带注释的修改版代码并保存
  monaco_set "package functions

// e2e 修改于 $$ 用于验证未发布角标
func Add(a, b int) (int, error) {
	return a + b + 0, nil
}

func Sub(a, b int) (int, error) {
	return a - b, nil
}" >/dev/null 2>&1
  sleep 1
  snap >/dev/null
  saved=0
  for b in 保存 发布 提交; do
    if find_role_click button "$b" >/dev/null 2>&1; then saved=1; break; fi
  done
  _step "save-clicked" "$saved" "未找到保存按钮"
  sleep 3
  snap >/dev/null
  # 保存后应出现「未发布」或最新版 > 生效版
  if grep -qiE '未发布|draft|待发布' "$E2E_SNAP_FILE"; then
    _step "unpublished-badge" 1
  else
    LINE2=$(grep -nF 'cell "e2e_math.go"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    AFTER_VERS=$(awk -v s="$LINE2" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -oE 'cell "v[0-9]+"' | tr '\n' ' ')
    [ "$BEFORE_VERS" != "$AFTER_VERS" ] && _step "unpublished-badge" 1 "版本变化：$BEFORE_VERS → $AFTER_VERS" || _step "unpublished-badge" 0 "无未发布标记（$AFTER_VERS）"
  fi
  shot "after-save"
fi

collect_page_errors
case_end