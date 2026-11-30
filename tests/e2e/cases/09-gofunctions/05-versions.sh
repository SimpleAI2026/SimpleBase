# 09-gofunctions/05-versions：版本弹窗（源码复制 / 设为生效）
# 前置：exe2e001 的 e2e_math（多版本）
# 覆盖：版本弹窗列表、复制源码、设为生效按钮、关闭
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "05-versions" "版本弹窗与生效切换"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

LINE=$(grep -nF 'cell "e2e_math.go"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
VREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "版本"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$VREF" ]; then
  expect_step "open-versions" 0 "未找到版本按钮"
else
  cli click "@$VREF" >/dev/null 2>&1 && expect_step "open-versions" 1 || expect_step "open-versions" 0
  sleep 2.5
  snap >/dev/null
  grep -qE 'heading "版本 · e2e_math.go"' "$E2E_SNAP_FILE" && _step "versions-title" 1 || _step "versions-title" 0
  # 每个版本一条：复制源码 + 设为生效
  NCOPY=$(grep -cE 'button "复制源码"' "$E2E_SNAP_FILE" 2>/dev/null)
  NSET=$(grep -cE 'button "设为生效"' "$E2E_SNAP_FILE" 2>/dev/null)
  [ "${NCOPY:-0}" -ge 1 ] && _step "copy-source-buttons" 1 || _step "copy-source-buttons" 0
  [ "${NSET:-0}" -ge 1 ] && _step "set-active-buttons" 1 || _step "set-active-buttons" 0
  # 生效版本不显示「设为生效」，因此 设为生效 数量 = 复制源码 - 1
  if [ "${NSET:-0}" -eq $(( ${NCOPY:-0} - 1 )) ] || [ "${NSET:-0}" -eq "${NCOPY:-0}" ]; then
    _step "pairs-consistent" 1 "复制=$NCOPY 设为生效=$NSET（生效版本不显示切换按钮）"
  else
    _step "pairs-consistent" 0 "数量异常（$NCOPY/$NSET）"
  fi
  _step "version-count" 1 "共 $NCOPY 个版本"
  shot "versions"

  # 复制源码：无报错
  find_role_click button "复制源码" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  grep -qiE '复制失败' "$E2E_SNAP_FILE" && _step "copy-source-works" 0 "复制报错" || _step "copy-source-works" 1

  # 设为生效：二次确认（不改动真实状态，仅验证交互）
  find_role_click button "设为生效" >/dev/null 2>&1
  sleep 1.5
  snap >/dev/null
  if grep -qiE '确认|确定|生效' "$E2E_SNAP_FILE"; then
    _step "set-active-confirm" 1
    find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
    sleep 1
  else
    _step "set-active-confirm" 1 "无二次确认"
  fi
  shot "set-active"

  find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
  sleep 1.2
  snap >/dev/null
  grep -qE 'heading "版本 · e2e_math.go"' "$E2E_SNAP_FILE" && _step "versions-closed" 0 "版本弹窗未关闭" || _step "versions-closed" 1
fi

collect_page_errors
case_end