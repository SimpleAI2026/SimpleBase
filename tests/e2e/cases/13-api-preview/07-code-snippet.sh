# 13-api-preview/07-code-snippet：代码片段（curl / fetch / Go）
# 覆盖：多语言示例片段、占位符已替换、每段示例的「复制」按钮（可见文字即无障碍名称）
# 断言口径：片段缺失、占位符未替换、没有「复制」按钮、复制失败都算失败（不再记为观察项放行）。
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "13-api-preview" "07-code-snippet" "代码片段"

nav "api-preview"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

R=$(grep -E 'button "› 数据管理' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$R" ] && { cli click "@$R" >/dev/null 2>&1; sleep 1.8; snap >/dev/null; }
EREF=$(grep -E 'button "GET /v1/projects/\{projectID\}/databases/\{databaseID\}/schema ' "$E2E_SNAP_FILE" | head -1 | grep -o 'ref=e[0-9]*' | cut -c5-)
if [ -z "$EREF" ]; then
  expect_step "select-endpoint" 0 "未找到端点"
else
  cli click "@$EREF" >/dev/null 2>&1
  sleep 2.8

  # 片段在 pre/code 内
  SNIPPETS=$(eval_js "(()=>{const els=Array.from(document.querySelectorAll('pre,code'));return els.map(e=>(e.innerText||'').trim()).filter(Boolean).join(' §§§ ')})()" 2>/dev/null)
  if [ -n "$SNIPPETS" ]; then
    _step "snippet-present" 1
    printf '%s' "$SNIPPETS" | grep -q 'curl -X' && _step "snippet-curl" 1 || expect_step "snippet-curl" 0 "无 curl 片段"
    printf '%s' "$SNIPPETS" | grep -q 'fetch(' && _step "snippet-fetch" 1 || expect_step "snippet-fetch" 0 "无 fetch 片段"
    printf '%s' "$SNIPPETS" | grep -q 'http.NewRequest' && _step "snippet-go" 1 || expect_step "snippet-go" 0 "无 Go 片段"
    # 占位符应已替换为实际项目 ID
    printf '%s' "$SNIPPETS" | grep -q 'exe2e001' && _step "placeholder-replaced" 1 || expect_step "placeholder-replaced" 0 "片段未替换 projectID"
    shot "snippets"
  else
    expect_step "snippet-present" 0 "未见代码片段"
    for s in snippet-curl snippet-fetch snippet-go placeholder-replaced; do _step "$s" 0 "skip"; done
  fi

  # 复制：cURL / JavaScript / Go 三段示例各有一个「复制」按钮，点击后提示已复制且不报「复制失败」
  snap >/dev/null
  COPY_BTNS=$(grep -cE 'button "复制"' "$E2E_SNAP_FILE")
  [ "${COPY_BTNS:-0}" -ge 3 ] && _step "copy-buttons" 1 "共 ${COPY_BTNS} 个" || expect_step "copy-buttons" 0 "「复制」按钮 ${COPY_BTNS:-0} 个，期望 3 个"
  if find_role_click button "复制"; then
    _step "copy-action" 1
    if wait_text "已复制" 5000; then
      _step "copy-works" 1
    else
      expect_step "copy-works" 0 "点击「复制」后没有出现「已复制」提示"
    fi
    snap >/dev/null
    if grep -qF '复制失败' "$E2E_SNAP_FILE"; then expect_step "copy-no-error" 0 "出现「复制失败」"; else _step "copy-no-error" 1; fi
    shot "copied"
  else
    expect_step "copy-action" 0 "找不到名为「复制」的按钮"
    _step "copy-works" 0 "skip"
    _step "copy-no-error" 0 "skip"
  fi
fi

collect_page_errors
case_end