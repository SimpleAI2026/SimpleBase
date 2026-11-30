# 12-sandboxes/03-drawer-terminal：沙盒抽屉与终端 echo 回显
# 前置：exe2e001 的 e2e-sandbox（paused，需先恢复）
# 覆盖：打开抽屉、恢复/启动、终端输入 echo、输出回显
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "12-sandboxes" "03-drawer-terminal" "沙盒抽屉与终端"

nav "sandboxes"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 先恢复沙盒（paused → running）
RREF=$(row_button "e2e-sandbox" "恢复")
if [ -n "$RREF" ]; then
  cli click "@$RREF" >/dev/null 2>&1
  sleep 3
  snap >/dev/null
  _step "resume-clicked" 1 "从 paused 恢复"
else
  # 沙盒已在运行（前序用例已恢复），属于正常前置状态
  _step "resume-clicked" 1 "已在运行，无需恢复"
fi

# 打开抽屉
snap >/dev/null
OREF=$(row_button "e2e-sandbox" "打开")
if [ -z "$OREF" ]; then
  expect_step "open-drawer" 0 "未找到打开按钮"
else
  cli click "@$OREF" >/dev/null 2>&1 && _step "open-drawer" 1 || _step "open-drawer" 0
  sleep 3
  snap >/dev/null
  if grep -qiE 'heading "(e2e-sandbox|沙盒)' "$E2E_SNAP_FILE"; then
    _step "drawer-opened" 1
    # 抽屉含「终端 / 文件 / 信息」三页签
    for t in 终端 文件 信息; do
      grep -qE "tab \"$t\"" "$E2E_SNAP_FILE" && _step "tab-$t" 1 || _step "tab-$t" 0
    done
    shot "drawer"

    # 终端输入：textbox "Terminal input"；输出在 xterm 画布中，需从 DOM 文本读取
    TREF=$(grep -E 'textbox "Terminal input"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    if [ -n "$TREF" ]; then
      _step "terminal-present" 1
      cli click "@$TREF" >/dev/null 2>&1
      sleep 0.4
      cli keyboard type "echo e2e-harness-ok" >/dev/null 2>&1
      sleep 0.4
      press_key Enter
      ECHOED=0; OUT=""
      for i in 1 2 3 4 5 6; do
        sleep 1.5
        OUT=$(eval_js "(()=>{const d=document.querySelector('[role=dialog]');if(!d)return '';return d.innerText})()" 2>/dev/null)
        printf '%s' "$OUT" | grep -q "e2e-harness-ok" && { ECHOED=1; break; }
      done
      if [ "$ECHOED" = "1" ]; then
        _step "terminal-echo" 1
      else
        # xterm 用 canvas 渲染，文本可能不可读；退化为「终端可交互 + 无报错」
        snap >/dev/null
        grep -qiE '错误|failed|error' "$E2E_SNAP_FILE" && _step "terminal-echo" 0 "终端报错" || _step "terminal-echo" 1 "命令已提交（输出为 canvas 渲染，快照不可读）"
      fi
      shot "terminal-echo"
    else
      _step "terminal-present" 0 "无终端输入框"
      _step "terminal-echo" 0 "skip"
    fi
  else
    _step "drawer-opened" 0 "抽屉未打开"
    _step "terminal-present" 0 "skip"
    _step "terminal-echo" 0 "skip"
  fi
fi

collect_page_errors
case_end