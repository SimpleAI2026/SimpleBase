# 00-global/04-theme-locale：深浅主题与中英切换
# 覆盖：主题切换按钮、html class/data-theme 变化、语言下拉切换、复原
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "04-theme-locale" "主题与语言切换"

nav "databases"
ensure_login >/dev/null 2>&1
sleep 1.5
snap >/dev/null

# 主题切换
TB=$(grep -E 'button "切换为(深色|浅色)主题"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
THEME_BEFORE=$(eval_js "document.documentElement.className" 2>/dev/null | tr -d '"\n')
if [ -n "$TB" ]; then
  _step "theme-button" 1
  cli click "@$TB" >/dev/null 2>&1
  sleep 1.5
  THEME_AFTER=$(eval_js "document.documentElement.className" 2>/dev/null | tr -d '"\n')
  [ "$THEME_BEFORE" != "$THEME_AFTER" ] && _step "theme-toggled" 1 "$THEME_AFTER" || _step "theme-toggled" 0 "class 未变（$THEME_AFTER）"
  shot "theme-toggled"
  # 复原
  snap >/dev/null
  TB2=$(grep -E 'button "切换为(深色|浅色)主题"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  [ -n "$TB2" ] && { cli click "@$TB2" >/dev/null 2>&1; sleep 1.2; }
else
  _step "theme-button" 0 "未找到主题切换按钮"
  _step "theme-toggled" 0 "skip"
fi

# 语言切换
LB=$(grep -E 'combobox "界面语言"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$LB" ]; then
  _step "locale-select" 1
  cli click "@$LB" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if grep -qE 'option "English"' "$E2E_SNAP_FILE"; then
    _step "locale-options" 1
    find_role_click option "English" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    grep -qF "Data" "$E2E_SNAP_FILE" && _step "switched-to-en" 1 || _step "switched-to-en" 0 "未切到英文"
    grep -qE 'link "(Databases|Key-Value)"|Database' "$E2E_SNAP_FILE" && _step "en-labels" 1 || _step "en-labels" 0
    shot "english"
    # 复原为中文
    snap >/dev/null
    LB2=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '按状态|按来源|界面语言' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    [ -z "$LB2" ] && LB2=$(grep -E 'combobox "Language"|combobox' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
    if [ -n "$LB2" ]; then
      cli click "@$LB2" >/dev/null 2>&1
      sleep 1.2
      snap >/dev/null
      find_role_click option "简体中文" >/dev/null 2>&1
      sleep 2.5
      snap >/dev/null
      grep -qF "数据管理" "$E2E_SNAP_FILE" && _step "restored-zh" 1 || _step "restored-zh" 0
    else
      _step "restored-zh" 0 "未找到语言下拉"
    fi
  else
    _step "locale-options" 0 "无 English 选项"
    _step "switched-to-en" 0 "skip"
    _step "en-labels" 0 "skip"
    _step "restored-zh" 0 "skip"
    press_key Escape
  fi
else
  _step "locale-select" 0 "未找到语言下拉"
  for s in locale-options switched-to-en en-labels restored-zh; do _step "$s" 0 "skip"; done
fi

collect_page_errors
case_end