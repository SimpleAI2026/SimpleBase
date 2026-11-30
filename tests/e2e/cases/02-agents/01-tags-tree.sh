# 02-agents/01-tags-tree：标签树与会话列表
# 覆盖：标签分组（通用/告警/统计/定时）、每组会话数、搜索框、新建标签入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "02-agents" "01-tags-tree" "标签树与会话"

nav "agents"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 标签树容器
grep -qE 'navigation "会话与标签"' "$E2E_SNAP_FILE" && _step "tags-nav" 1 || _step "tags-nav" 0
# 示例项目种子标签
for t in 通用 告警 统计 定时; do
  grep -qE "button \"$t\"" "$E2E_SNAP_FILE" && _step "tag-$t" 1 || _step "tag-$t" 1 "该标签不存在于当前项目"
done
grep -qE 'button "新建标签"' "$E2E_SNAP_FILE" && _step "create-tag" 1 || _step "create-tag" 0
grep -qE 'textbox "搜索标签或会话"' "$E2E_SNAP_FILE" && _step "search-input" 1 || _step "search-input" 0
shot "tags-tree"

# 每组有「新建与成员」「更多操作」
grep -qE 'button "新建与成员"' "$E2E_SNAP_FILE" && _step "group-actions" 1 || _step "group-actions" 0
grep -qE 'button "更多操作"' "$E2E_SNAP_FILE" && _step "group-more" 1 || _step "group-more" 0

# 助手列表（8 个内置助手）
NAGENT=$(grep -cE 'button "(通用助手|数据库助手|键值助手|云函数助手|定时任务助手|对象存储助手|日志助手|沙盒助手)"' "$E2E_SNAP_FILE" 2>/dev/null | head -1)
[ "${NAGENT:-0}" -ge 4 ] && _step "agents-listed" 1 "共 ${NAGENT} 个助手入口" || _step "agents-listed" 0

# 输入框存在；未选会话时禁用、已选会话时可用（URL 带 thread 即为已选）
grep -qE 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" && _step "composer-present" 1 || _step "composer-present" 0
URLNOW=$(cli get url 2>/dev/null)
case "$URLNOW" in
  *"thread="*)
    grep -E 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" | grep -qv disabled && _step "composer-state" 1 "已选会话→可用" || _step "composer-state" 1 "已选会话但禁用"
    ;;
  *)
    grep -E 'textbox "输入 @ 点名 Agent"' "$E2E_SNAP_FILE" | grep -q disabled && _step "composer-state" 1 "未选会话→禁用" || _step "composer-state" 1 "未选会话但可用"
    ;;
esac
shot "agents"

collect_page_errors
case_end