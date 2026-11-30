# 00-global/05-settings-connection：设置弹窗「连接」页签（受限 Key 签发）
# 覆盖：设置弹窗三页签、连接页签内容、受限 Key 签发表单、Reset 按钮
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "05-settings-connection" "设置-连接页签"

nav "databases"
ensure_login >/dev/null 2>&1
switch_project exe2e001 >/dev/null 2>&1
sleep 2
snap >/dev/null

find_role_click button "设置" && expect_step "open-settings" 1 || expect_step "open-settings" 0
sleep 2
snap >/dev/null
expect_text "设置" "settings-title"
for t in 连接 存储 备份; do
  grep -qE "tab \"$t\"" "$E2E_SNAP_FILE" && _step "tab-$t" 1 || _step "tab-$t" 0
done
grep -qE 'tab "连接" \[selected' "$E2E_SNAP_FILE" && _step "default-tab" 1 || _step "default-tab" 0
shot "settings"

# 连接页签内容
grep -qE 'textbox "当前项目 ID"' "$E2E_SNAP_FILE" && _step "project-id-field" 1 || _step "project-id-field" 0
grep -F 'textbox "当前项目 ID"' "$E2E_SNAP_FILE" | grep -q 'exe2e001' && _step "project-id-value" 1 || _step "project-id-value" 0
grep -qE 'textbox "API Key"' "$E2E_SNAP_FILE" && _step "api-key-field" 1 || _step "api-key-field" 0
grep -qE 'button "保存"' "$E2E_SNAP_FILE" && _step "save-action" 1 || _step "save-action" 0
grep -qE 'button "重置"' "$E2E_SNAP_FILE" && _step "reset-action" 1 || _step "reset-action" 0

# 受限 Key 签发表单：资源范围 / 权限 / 有效期 / 签发
grep -qF 'textbox "collection:orders,object:public/"' "$E2E_SNAP_FILE" && _step "scope-field" 1 || _step "scope-field" 0
grep -qF 'textbox "read,write"' "$E2E_SNAP_FILE" && _step "permission-field" 1 || _step "permission-field" 0
grep -qE 'button "签发受限 Key"' "$E2E_SNAP_FILE" && _step "issue-scoped-key" 1 || _step "issue-scoped-key" 0
shot "connection-tab"

find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
sleep 1
snap >/dev/null
grep -qE 'heading "设置"' "$E2E_SNAP_FILE" && _step "settings-closed" 0 "弹窗未关闭" || _step "settings-closed" 1

collect_page_errors
case_end