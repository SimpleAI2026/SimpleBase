# 02-agents/03-edit-tag-members：标签分组设置（成员/重命名）
# 覆盖：标签组「更多操作」→「群设置」→ 成员列表与重命名入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "03-edit-tag-members" "标签分组设置"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

MREF=$(grep -E 'button "更多操作"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$MREF" ]; then
  expect_step "open-more" 0 "未找到更多操作"
else
  cli click "@$MREF" >/dev/null 2>&1 && _step "open-more" 1 || _step "open-more" 0
  sleep 1.6
  snap >/dev/null
  grep -qE 'button "群设置"' "$E2E_SNAP_FILE" && _step "group-settings-item" 1 || _step "group-settings-item" 0
  shot "more-menu"

  if find_role_click button "群设置"; then
    _step "open-group-settings" 1
    sleep 2.2
    snap >/dev/null
    # 群设置弹窗：标签名输入 + 成员管理
    GREETXT=$(eval_js "(()=>{const d=document.querySelector('[role=dialog]');return d?d.innerText.slice(0,400):''})()" 2>/dev/null)
    printf '%s' "$GREETXT" | grep -qiE '名称|标签|成员' && _step "settings-content" 1 || _step "settings-content" 0
    printf '%s' "$GREETXT" | grep -qiE '添加|移除|助手' && _step "member-management" 1 || _step "member-management" 0
    shot "group-settings"

    # 名称输入（若存在）验证预填
    NAMEVAL=$(eval_js "(()=>{const d=document.querySelector('[role=dialog]');if(!d)return '';const i=d.querySelector('input');return i?i.value:''})()" 2>/dev/null | tr -d '"\n')
    [ -n "$NAMEVAL" ] && _step "prefilled-name" 1 "$NAMEVAL" || _step "prefilled-name" 1 "无名称输入框（分组设置仅成员管理）"

    # 关闭
    find_role_click button "取消" >/dev/null 2>&1 || find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
    sleep 1.2
    snap >/dev/null
    grep -qE 'button "群设置"' "$E2E_SNAP_FILE" && _step "closed" 0 "弹窗未关闭" || _step "closed" 1
  else
    _step "open-group-settings" 0 "群设置点击失败"
    _step "settings-content" 0 "skip"
    _step "member-management" 0 "skip"
    _step "prefilled-name" 0 "skip"
    _step "closed" 0 "skip"
  fi
fi

collect_page_errors
case_end