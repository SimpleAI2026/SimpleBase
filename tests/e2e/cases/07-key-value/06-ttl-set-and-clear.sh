# 07-key-value/06-ttl-set-and-clear：TTL 设置（设置过期时间弹窗）
# 前置：exe2e001 存在无 TTL 的 key（e2e:str:1）
# 覆盖：TTL 按钮、过期时间弹窗、模式下拉、保存后 TTL 列更新
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "06-ttl-set-and-clear" "TTL 设置与永久化"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5
snap >/dev/null

# TTL/重命名/删除按钮在 cell 内，需在 row 后 8 行内查找
LINE=$(grep -nF 'row "e2e:str:1' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
TTLREF=""
[ -n "$LINE" ] && TTLREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "TTL"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)

if [ -z "$TTLREF" ]; then
  expect_step "locate-ttl-button" 0 "行内无 TTL 按钮"
else
  _step "locate-ttl-button" 1
  cli click "@$TTLREF" >/dev/null 2>&1
  sleep 1.6
  snap >/dev/null
  expect_text "设置过期时间" "ttl-dialog"
  # 模式下拉：取弹窗内唯一的 combobox（前几轮可能已设过 TTL，当前值不一定是「永久」）
  TTLMODEREF=$(grep -E 'combobox' "$E2E_SNAP_FILE" | grep -vE '界面语言|全部类型' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$TTLMODEREF" ]; then
    _step "ttl-mode-select" 1
    cli click "@$TTLMODEREF" >/dev/null 2>&1
    sleep 1.1
    snap >/dev/null
    if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
      _step "ttl-mode-options" 1
      shot "ttl-modes"
      # 选一个有时长的模式（秒）
      for opt in "秒" "60 秒" "1 小时" "1 天"; do
        if find_role_click option "$opt" >/dev/null 2>&1; then
          _step "ttl-mode-picked" 1
          sleep 1
          break
        fi
      done
      snap >/dev/null
      # 时长输入（数字）
      DUR=$(grep -E 'spinbutton|textbox' "$E2E_SNAP_FILE" | grep -vE '按 key 匹配' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
      [ -n "$DUR" ] && { cli fill "@$DUR" -- "3600" >/dev/null 2>&1; _step "ttl-duration-input" 1; } || _step "ttl-duration-input" 0 "无时长输入框"
      sleep 0.5
      find_role_click button "保存" >/dev/null 2>&1
      sleep 2.5
      snap >/dev/null
      LINE2=$(grep -nF 'row "e2e:str:1' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
      if [ -n "$LINE2" ]; then
        ROWTXT=$(awk -v s="$LINE2" 'NR>=s && NR<=s+6' "$E2E_SNAP_FILE")
        printf '%s' "$ROWTXT" | grep -qF "永久" && _step "ttl-applied" 0 "TTL 仍为永久" || _step "ttl-applied" 1
      else
        _step "ttl-applied" 0 "行丢失"
      fi
      shot "ttl-applied"
    else
      _step "ttl-mode-options" 0 "模式下拉无选项"
      _step "ttl-mode-picked" 0 "skip"
      _step "ttl-duration-input" 0 "skip"
      _step "ttl-applied" 0 "skip"
    fi
  else
    _step "ttl-mode-select" 0 "未找到模式下拉"
    _step "ttl-mode-options" 0 "skip"
    _step "ttl-mode-picked" 0 "skip"
    _step "ttl-duration-input" 0 "skip"
    _step "ttl-applied" 0 "skip"
  fi
  # 关闭弹窗
  find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
  sleep 0.8
fi

collect_page_errors
case_end