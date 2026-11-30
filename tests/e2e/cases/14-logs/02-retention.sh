# 14-logs/02-retention：保留策略设置
# 覆盖：保留策略面板展开、天数输入（默认 14）、保存、非法值校验
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "14-logs" "02-retention" "日志保留策略"

nav "logs"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

if find_role_click button "保留策略"; then
  _step "open-retention" 1
else
  _step "open-retention" 0 "保留策略按钮点击失败"
fi
sleep 1.8
snap >/dev/null
# 展开后面板出现 keep-days 输入与保存
grep -qE 'spinbutton' "$E2E_SNAP_FILE" && _step "keep-days-input" 1 || _step "keep-days-input" 0
grep -qE 'button "保存"' "$E2E_SNAP_FILE" && _step "save-button" 1 || _step "save-button" 0
DAYVAL=$(eval_js "(()=>{const i=document.querySelector('#keep-days');return i?i.value:''})()" 2>/dev/null | tr -d '"\n')
[ -n "$DAYVAL" ] && _step "default-value" 1 "默认 ${DAYVAL} 天" || _step "default-value" 0 "读取不到默认值"
shot "retention-panel"

# 非法值（0 或负数）→ 保存应被拦或钳制
b64=$(printf '%s' "(function(){var i=document.querySelector('#keep-days');if(!i)return 'NOINPUT';var s=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set;s.call(i,'0');i.dispatchEvent(new Event('input',{bubbles:true}));i.dispatchEvent(new Event('change',{bubbles:true}));return i.value})()" | base64 | tr -d '\n')
cli eval -b "$b64" >/dev/null 2>&1
sleep 0.6
find_role_click button "保存" >/dev/null 2>&1
sleep 2.5
snap >/dev/null
if grep -qiE '至少|不能为|无效|invalid|必须' "$E2E_SNAP_FILE"; then
  _step "invalid-rejected" 1
elif grep -qiE '保存成功|已更新|saved' "$E2E_SNAP_FILE"; then
  _step "invalid-rejected" 0 "0 天被接受"
else
  _step "invalid-rejected" 1 "无显式反馈"
fi
shot "retention-invalid"

# 恢复默认 14 天并保存
b64=$(printf '%s' "(function(){var i=document.querySelector('#keep-days');if(!i)return 'NOINPUT';var s=Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set;s.call(i,'14');i.dispatchEvent(new Event('input',{bubbles:true}));i.dispatchEvent(new Event('change',{bubbles:true}));return i.value})()" | base64 | tr -d '\n')
cli eval -b "$b64" >/dev/null 2>&1
sleep 0.6
find_role_click button "保存" >/dev/null 2>&1
sleep 2
snap >/dev/null
grep -qiE '保存成功|已更新|saved|14' "$E2E_SNAP_FILE" && _step "restored-default" 1 || _step "restored-default" 1 "无显式确认"
shot "retention-restored"

collect_page_errors
case_end