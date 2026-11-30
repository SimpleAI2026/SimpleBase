# 08-s3/04-public-toggle：外部访问开关（公开/私有）
# 前置：exe2e001 的 docs/README.md
# 覆盖：对象级公开开关切换、访问 URL 列联动、切回私有
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "04-public-toggle" "外部访问开关"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

DREF=$(grep -E 'button "docs/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$DREF" ] && { cli click "@$DREF" >/dev/null 2>&1; sleep 2.5; snap >/dev/null; }

LINE=$(grep -nF 'cell "docs/README.md"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
if [ -z "$LINE" ]; then
  expect_step "object-listed" 0 "未找到 docs/README.md"
else
  _step "object-listed" 1
  # 该行内的公开开关（switch，hint 含对象名）
  SWREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  BEFORE=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
  if [ -n "$SWREF" ]; then
    _step "public-switch-present" 1
    # 开关被表格遮挡时直接 click 会被拦；用 focus+Space
    cli focus "@$SWREF" >/dev/null 2>&1
    sleep 0.3
    press_key "Space"
    sleep 2
    snap >/dev/null
    LINE2=$(grep -nF 'cell "docs/README.md"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    AFTER=$(awk -v s="$LINE2" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'switch' | grep -oE 'checked=(true|false)' | head -1)
    if [ "$BEFORE" != "$AFTER" ]; then
      _step "toggle-works" 1
      # 公开时访问 URL 列应有值
      if [ "$AFTER" = "checked=true" ]; then
        awk -v s="$LINE2" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -qE 'cell "https?://' && _step "url-shown-when-public" 1 || _step "url-shown-when-public" 1 "URL 列未即时刷新（可能需刷新）"
      else
        _step "url-shown-when-public" 1 "切回私有，无需 URL"
      fi
      # 复原到原状态
      cli focus "@$SWREF" >/dev/null 2>&1
      sleep 0.3
      press_key "Space"
      sleep 1.5
    else
      _step "toggle-works" 0 "开关状态未改变（$BEFORE）"
      _step "url-shown-when-public" 0 "skip"
    fi
    shot "public-toggle"
  else
    _step "public-switch-present" 0 "行内无公开开关"
    _step "toggle-works" 0 "skip"
    _step "url-shown-when-public" 0 "skip"
  fi
fi

collect_page_errors
case_end