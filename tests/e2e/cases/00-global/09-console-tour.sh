# 00-global/09-console-tour：控制台首次使用引导（driver.js）
# 覆盖：首次进入出现引导、走完后写入已读、刷新不再出现、账号菜单重放、Esc 关闭
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "09-console-tour" "控制台使用引导"

ensure_login >/dev/null 2>&1

# popover_count：当前页面上的引导气泡数量
popover_count() {
  eval_js "document.querySelectorAll('.driver-popover.sb-tour').length" 2>/dev/null | tr -d '"\n '
}
# next_label：气泡里「下一步 / 完成」按钮文案
next_label() {
  eval_js "(document.querySelector('.driver-popover.sb-tour .driver-popover-next-btn')||{}).textContent||''" 2>/dev/null | tr -d '"\n '
}
# wait_popover <期望数量> [次数]
wait_popover() {
  local want="$1" tries="${2:-10}" i=0
  while [ $i -lt "$tries" ]; do
    [ "$(popover_count)" = "$want" ] && return 0
    sleep 0.5; i=$((i+1))
  done
  return 1
}

# 清空已读，进入控制台 → 自动出现引导
cli storage local remove sb_tour_v1 >/dev/null 2>&1 || eval_js "localStorage.removeItem('sb_tour_v1')" >/dev/null 2>&1
cli open "$E2E_URL/console/databases" >/dev/null 2>&1
wait_load >/dev/null 2>&1
if wait_popover 1 12; then _step "tour-auto-start" 1; else _step "tour-auto-start" 0 "首次进入未出现引导"; fi
# 标题直接读 DOM：气泡在无障碍快照里不一定可见
TITLE=$(eval_js "(document.querySelector('.driver-popover.sb-tour .driver-popover-title')||{}).textContent||''" 2>/dev/null | tr -d '"\n ')
[ "$TITLE" = "功能导航" ] && _step "tour-step1-title" 1 || _step "tour-step1-title" 0 "标题=$TITLE"
shot "tour-step1"

# 连续「下一步」直到最后一步（窄屏会跳过顶栏步骤，所以按按钮文案判断而不是固定次数）
N=0
while [ "$(next_label)" = "下一步" ] && [ $N -lt 8 ]; do
  find_role_click button "下一步" >/dev/null 2>&1
  sleep 0.7
  N=$((N+1))
done
[ "$(next_label)" = "完成" ] && _step "tour-reach-last-step" 1 "共点击 ${N} 次下一步" || _step "tour-reach-last-step" 0 "未到达最后一步"
shot "tour-last-step"

# 完成 → 气泡消失，已读写入
find_role_click button "完成" >/dev/null 2>&1
sleep 0.8
wait_popover 0 6 && _step "tour-finish-closes" 1 || _step "tour-finish-closes" 0 "点击完成后气泡仍在"
SEEN=$(eval_js "localStorage.getItem('sb_tour_v1')||''" 2>/dev/null)
printf '%s' "$SEEN" | grep -q 'completed' && _step "tour-seen-persisted" 1 || _step "tour-seen-persisted" 0 "未写入 completed: $SEEN"

# 全局引导看完后，数据库页的页面引导会在刷新后自动弹出（见 10-page-tours）；本用例只验证全局引导，先关闭页面引导自动播放
eval_js "(()=>{const o=JSON.parse(localStorage.getItem('sb_tour_v1')||'{}');o.autoPage=false;localStorage.setItem('sb_tour_v1',JSON.stringify(o));return 1})()" >/dev/null 2>&1

# 刷新后不再自动出现
cli reload >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 2.5
[ "$(popover_count)" = "0" ] && _step "tour-no-repeat" 1 || _step "tour-no-repeat" 0 "刷新后引导再次出现"

# 账号菜单重放：当前页没有页面引导（监控大盘）时重放全局引导
cli open "$E2E_URL/console/dashboard" >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 1.5
snap >/dev/null
find_role_click button "账号菜单" >/dev/null 2>&1
sleep 1
find_role_click button "重新查看引导" >/dev/null 2>&1
if wait_popover 1 12; then _step "tour-replay" 1; else _step "tour-replay" 0 "重放未出现引导"; fi
shot "tour-replay"

# 引导期间锁定页面：点遮罩不关闭、滚轮不滚动页面
eval_js "document.querySelector('.driver-overlay path').dispatchEvent(new MouseEvent('click',{bubbles:true}));1" >/dev/null 2>&1
sleep 0.6
wait_popover 1 4 && _step "tour-overlay-click-keeps" 1 || _step "tour-overlay-click-keeps" 0 "点击遮罩关闭了引导"
BEFORE_SCROLL=$(eval_js "window.scrollY" 2>/dev/null | tr -d '"\n ')
eval_js "document.querySelector('[data-tour=\"main-view\"]').dispatchEvent(new WheelEvent('wheel',{deltaY:400,bubbles:true,cancelable:true}));1" >/dev/null 2>&1
sleep 0.5
AFTER_SCROLL=$(eval_js "window.scrollY" 2>/dev/null | tr -d '"\n ')
[ "$BEFORE_SCROLL" = "$AFTER_SCROLL" ] && _step "tour-scroll-locked" 1 || _step "tour-scroll-locked" 0 "引导期间页面滚动了 $BEFORE_SCROLL→$AFTER_SCROLL"

# Esc 关闭
press_key Escape
sleep 0.8
wait_popover 0 6 && _step "tour-esc-closes" 1 || _step "tour-esc-closes" 0 "Esc 未关闭引导"

# 复位：后续用例依赖已读状态
tour_mark_seen
collect_page_errors
case_end
