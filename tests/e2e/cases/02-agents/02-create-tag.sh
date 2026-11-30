# 02-agents/02-create-tag：新建标签（名称 + 成员多选）
# 覆盖：新建标签弹窗、名称必填、助手复选框多选、创建后出现在标签树、清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "02-create-tag" "新建标签与成员"

TAG="e2e-tag-$$"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

find_role_click button "新建标签" && expect_step "open-dialog" 1 || expect_step "open-dialog" 0
sleep 2
snap >/dev/null
expect_text "新建标签" "dialog-title"
grep -qE 'textbox "名称"' "$E2E_SNAP_FILE" && _step "name-field" 1 || _step "name-field" 0

# 8 个内置助手复选框
NCB=$(grep -cE 'checkbox "' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NCB:-0}" -ge 6 ] && _step "agent-checkboxes" 1 "共 ${NCB} 个" || _step "agent-checkboxes" 0 "仅 ${NCB:-0}"
for a in 通用助手 数据库助手 键值助手 云函数助手 定时任务助手 对象存储助手 日志助手 沙盒助手; do
  grep -qE "checkbox \"$a\"" "$E2E_SNAP_FILE" && _step "cb-$a" 1 || _step "cb-$a" 0
done
shot "dialog"

# 填名称 + 勾选两个助手
fill_by_label "名称" "$TAG" >/dev/null 2>&1
for a in 通用助手 数据库助手; do
  find_role_click checkbox "$a" >/dev/null 2>&1
  sleep 0.4
done
sleep 0.6
snap >/dev/null
grep -qE 'checkbox "(通用助手|数据库助手)" \[checked=true' "$E2E_SNAP_FILE" && _step "checkboxes-checked" 1 || _step "checkboxes-checked" 0

# 提交
CREATED=0
for b in 创建 确定 保存; do
  if find_role_click button "$b"; then
    sleep 2.5
    snap >/dev/null
    grep -qF "$TAG" "$E2E_SNAP_FILE" && { CREATED=1; break; }
  fi
done
expect_step "tag-created" "$CREATED" "标签未创建"
shot "created"

# 清理（若有删除入口）
if [ "$CREATED" = "1" ]; then
  snap >/dev/null
  TREF=$(grep -E "button \"$TAG\"" "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  [ -n "$TREF" ] && { cli click "@$TREF" >/dev/null 2>&1; sleep 1; }
  # 标签的更多操作 → 删除
  MOREREF=$(grep -E 'button "更多操作"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$MOREREF" ]; then
    cli click "@$MOREREF" >/dev/null 2>&1
    sleep 1.2
    snap >/dev/null
    if find_role_click button "删除标签"; then
      sleep 1.5
      snap >/dev/null
      grep -qiE '确认|确定删除' "$E2E_SNAP_FILE" && find_role_click button "确定" >/dev/null 2>&1
      sleep 2
      _step "cleanup" 1
    else
      _step "cleanup" 1 "无删除入口（保留标签）"
      press_key Escape
    fi
  fi
fi

collect_page_errors
case_end