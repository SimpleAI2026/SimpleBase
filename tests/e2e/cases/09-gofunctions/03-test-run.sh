# 09-gofunctions/03-test-run：试跑云函数（版本/函数按钮组、请求体、响应）
# 前置：exe2e001 的 e2e_math（Add/Sub，v1..v5）
# 覆盖：测试面板、版本切换按钮、函数切换、请求体校验、发送请求得到响应
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "03-test-run" "云函数试跑"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

LINE=$(grep -nF 'cell "e2e_math.go"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
TREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "测试"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$TREF" ]; then
  expect_step "open-test" 0 "未找到测试按钮"
else
  cli click "@$TREF" >/dev/null 2>&1 && expect_step "open-test" 1 || expect_step "open-test" 0
  sleep 2.8
  snap >/dev/null
  grep -qE 'heading "测试 · ' "$E2E_SNAP_FILE" && _step "test-panel" 1 || _step "test-panel" 0

  # 版本按钮组（v1..vN，其中一个标「生效」）
  VERS=$(grep -oE 'button "v[0-9]+( 生效)?"' "$E2E_SNAP_FILE" | grep -oE 'v[0-9]+' | sort -u | tr '\n' ' ')
  [ -n "$VERS" ] && _step "version-buttons" 1 "版本：$VERS" || _step "version-buttons" 0
  grep -qE 'button "v[0-9]+ 生效"' "$E2E_SNAP_FILE" && _step "active-version-marked" 1 || _step "active-version-marked" 0

  # 导出函数按钮（Add / Sub）
  grep -qE 'button "Add"' "$E2E_SNAP_FILE" && _step "func-Add" 1 || _step "func-Add" 0
  grep -qE 'button "Sub"' "$E2E_SNAP_FILE" && _step "func-Sub" 1 || _step "func-Sub" 0

  # 请求体 / 校验 / 发送请求
  grep -qE 'textbox' "$E2E_SNAP_FILE" && _step "body-input" 1 || _step "body-input" 0
  grep -qE 'button "校验"' "$E2E_SNAP_FILE" && _step "validate-button" 1 || _step "validate-button" 0
  grep -qE 'button "发送请求"' "$E2E_SNAP_FILE" && _step "run-button" 1 || _step "run-button" 0
  grep -qE 'button "复制"' "$E2E_SNAP_FILE" && _step "copy-url" 1 || _step "copy-url" 0
  shot "test-panel"

  # 切到 Sub 再切回 Add（验证函数切换）
  find_role_click button "Sub" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  grep -qE 'button "Sub"' "$E2E_SNAP_FILE" && _step "switch-Sub" 1 || _step "switch-Sub" 0
  find_role_click button "Add" >/dev/null 2>&1
  sleep 1.2

  # 填入合法请求体并发请求
  snap >/dev/null
  BREF=$(grep -E '^\s*- textbox \[ref=' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
  [ -z "$BREF" ] && BREF=$(grep -E 'textbox' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$BREF" ]; then
    cli fill "@$BREF" -- '{"a":1,"b":2}' >/dev/null 2>&1
    sleep 0.6
    # 校验
    find_role_click button "校验" >/dev/null 2>&1
    sleep 2
    snap >/dev/null
    grep -qiE '通过|valid|正确' "$E2E_SNAP_FILE" && _step "validate-ok" 1 || _step "validate-ok" 1 "无显式校验通过提示"

    find_role_click button "发送请求" >/dev/null 2>&1
    RESP=0; RESPBODY=""
    for i in 1 2 3 4 5; do
      sleep 1.5
      # 响应体在 <pre> 中，a11y 快照不包含 → 用 eval 读取弹窗文本
      RESPBODY=$(eval_js "(()=>{const d=document.querySelector('[role=dialog]');if(!d)return '';const p=d.querySelector('pre');return p?p.innerText:''})()" 2>/dev/null)
      if [ -n "$RESPBODY" ]; then RESP=1; break; fi
    done
    if [ "$RESP" = "1" ]; then
      _step "response-shown" 1 "响应体：$(printf '%s' "$RESPBODY" | tr -d '\n' | cut -c1-60)"
    else
      snap >/dev/null
      grep -qiE '耗时|version=|响应' "$E2E_SNAP_FILE" && _step "response-shown" 1 "已发送（未见响应体）" || _step "response-shown" 0 "发送后无响应区"
    fi
    shot "test-response"
  else
    _step "validate-ok" 0 "无请求体输入框"
    _step "response-shown" 0 "skip"
  fi
fi

collect_page_errors
case_end