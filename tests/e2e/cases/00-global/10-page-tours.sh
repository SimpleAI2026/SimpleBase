# 00-global/10-page-tours：页面级使用引导（driver.js）
# 覆盖：全局看过后进入云函数页自动出现页面引导、走完写入该页已读、刷新不再出现、
#      顶栏「本页引导」重放、无引导页面无入口、账号菜单关闭「显示页面引导」后不自动弹
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "10-page-tours" "页面级使用引导"

ensure_login >/dev/null 2>&1

popover_count() { eval_js "document.querySelectorAll('.driver-popover.sb-tour').length" 2>/dev/null | tr -d '"\n '; }
title_text() { eval_js "(document.querySelector('.driver-popover.sb-tour .driver-popover-title')||{}).textContent||''" 2>/dev/null | tr -d '"\n '; }
next_label() { eval_js "(document.querySelector('.driver-popover.sb-tour .driver-popover-next-btn')||{}).textContent||''" 2>/dev/null | tr -d '"\n '; }
wait_popover() {
  local want="$1" tries="${2:-10}" i=0
  while [ $i -lt "$tries" ]; do
    [ "$(popover_count)" = "$want" ] && return 0
    sleep 0.5; i=$((i+1))
  done
  return 1
}
popover_position_ok() {
  eval_js "(()=>{const t=document.querySelector('.driver-active-element'),p=document.querySelector('.driver-popover.sb-tour');if(!t||!p)return 0;const a=t.getBoundingClientRect(),b=p.getBoundingClientRect();const gap=Math.max(a.left-b.right,b.left-a.right,a.top-b.bottom,b.top-a.bottom,0);return gap>=4&&gap<=48?1:0})()" 2>/dev/null | tr -d '"\n '
}
assert_popover_position() {
  local name="$1" ok
  ok=$(popover_position_ok)
  [ "$ok" = "1" ] && _step "$name" 1 || _step "$name" 0 "气泡未贴近当前锚点: $(title_text)"
}
# seed_tour <autoPage:true|false>：全局已看过、页面全部未看过
seed_tour() {
  _ls_set sb_tour_v1 "{\"console\":{\"version\":999,\"seenAt\":1,\"mode\":\"skipped\"},\"pages\":{},\"autoPage\":$1}"
}

# 使用非平滑滚动，保证异步滚动结束后气泡仍按最终锚点坐标定位（800×500 可触发行操作横向滚动）。
cli set viewport 800 500 >/dev/null 2>&1

# 1) 全局已看过 → 进入云函数页自动出现页面引导
seed_tour true
cli open "$E2E_URL/console/gofunctions" >/dev/null 2>&1
wait_load >/dev/null 2>&1
if wait_popover 1 14; then _step "page-tour-auto-start" 1; else _step "page-tour-auto-start" 0 "进入云函数页未出现页面引导"; fi
T=$(title_text)
[ "$T" = "调用方式" ] && _step "page-tour-first-step" 1 || _step "page-tour-first-step" 0 "首步标题=$T"
assert_popover_position "page-tour-first-step-position"
shot "page-tour-gofunctions"

# 2) 连续「下一步」走到最后一步并完成（空列表时首行锚点缺失会被跳过，按按钮文案判断）
N=0
while [ "$(next_label)" = "下一步" ] && [ $N -lt 6 ]; do
  find_role_click button "下一步" >/dev/null 2>&1
  sleep 0.7
  N=$((N+1))
  assert_popover_position "page-tour-step-$((N+1))-position"
done
find_role_click button "完成" >/dev/null 2>&1
sleep 0.8
wait_popover 0 6 && _step "page-tour-finish-closes" 1 || _step "page-tour-finish-closes" 0 "完成后气泡仍在"
cli set viewport 1280 720 >/dev/null 2>&1
# eval 返回的是 JSON 字符串（引号带反斜杠），先去掉反斜杠再匹配
SEEN=$(eval_js "localStorage.getItem('sb_tour_v1')||''" 2>/dev/null | tr -d '\\')
printf '%s' "$SEEN" | grep -q '"gofunctions":{"version":2' && _step "page-tour-seen-persisted" 1 || _step "page-tour-seen-persisted" 0 "未写入页面已读: $SEEN"
printf '%s' "$SEEN" | grep -q '"console":{"version":999,"seenAt":1,"mode":"skipped"}' && _step "page-tour-console-untouched" 1 || _step "page-tour-console-untouched" 0 "全局记录被改写: $SEEN"

# 3) 刷新后该页不再自动弹
cli reload >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 2.5
[ "$(popover_count)" = "0" ] && _step "page-tour-no-repeat" 1 || _step "page-tour-no-repeat" 0 "刷新后页面引导再次出现"

# 4) 顶栏「本页引导」重放
snap >/dev/null
find_role_click button "本页引导" >/dev/null 2>&1
if wait_popover 1 12; then _step "page-tour-header-replay" 1; else _step "page-tour-header-replay" 0 "顶栏入口未能重放"; fi
press_key Escape
sleep 0.8
wait_popover 0 6 && _step "page-tour-esc-closes" 1 || _step "page-tour-esc-closes" 0 "Esc 未关闭"

# 5) 没有页面引导的页面：不弹、无入口；账号菜单「重新查看引导」按当前页落到全局引导
cli open "$E2E_URL/console/dashboard" >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 2.5
HAS=$(eval_js "document.querySelector('button[aria-label=\"本页引导\"]')?1:0" 2>/dev/null | tr -d '"\n ')
[ "$(popover_count)" = "0" ] && [ "$HAS" = "0" ] && _step "page-tour-none-on-dashboard" 1 || _step "page-tour-none-on-dashboard" 0 "pop=$(popover_count) trigger=$HAS"
snap >/dev/null
find_role_click button "账号菜单" >/dev/null 2>&1
sleep 1
find_role_click button "重新查看引导" >/dev/null 2>&1
if wait_popover 1 12; then _step "tour-replay-falls-back-to-console" 1; else _step "tour-replay-falls-back-to-console" 0 "无页面引导时未重放全局引导"; fi
T=$(title_text)
[ "$T" = "功能导航" ] && _step "tour-replay-global-first-step" 1 || _step "tour-replay-global-first-step" 0 "重放首步标题=$T"
press_key Escape
sleep 0.8
wait_popover 0 6 >/dev/null 2>&1

# 5.1) 有页面引导的页面：账号菜单重放该页引导而不是全局引导
cli open "$E2E_URL/console/gofunctions" >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 2
snap >/dev/null
find_role_click button "账号菜单" >/dev/null 2>&1
sleep 1
find_role_click button "重新查看引导" >/dev/null 2>&1
if wait_popover 1 12; then _step "tour-replay-uses-page-tour" 1; else _step "tour-replay-uses-page-tour" 0 "在当前页重放未出现引导"; fi
T=$(title_text)
[ "$T" = "调用方式" ] && _step "tour-replay-page-first-step" 1 || _step "tour-replay-page-first-step" 0 "重放首步标题=$T（应为页面引导）"
assert_popover_position "tour-replay-page-position"
press_key Escape
sleep 0.8
wait_popover 0 6 >/dev/null 2>&1

# 6) 账号菜单关闭「显示页面引导」后，进入沙盒页不自动弹；顶栏入口仍可用
seed_tour true
cli open "$E2E_URL/console/dashboard" >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 1.5
snap >/dev/null
find_role_click button "账号菜单" >/dev/null 2>&1
sleep 1
# 开关是 reka Switch（button[role=switch]），直接点它
eval_js "(document.querySelector('[role=switch][aria-label=\"显示页面引导\"]')||{click(){}}).click();1" >/dev/null 2>&1
sleep 0.6
AUTO=$(eval_js "JSON.parse(localStorage.getItem('sb_tour_v1')||'{}').autoPage" 2>/dev/null | tr -d '"\n ')
[ "$AUTO" = "false" ] && _step "page-tour-switch-off" 1 || _step "page-tour-switch-off" 0 "autoPage=$AUTO"
press_key Escape
cli open "$E2E_URL/console/sandboxes" >/dev/null 2>&1
wait_load >/dev/null 2>&1
sleep 2.5
[ "$(popover_count)" = "0" ] && _step "page-tour-switch-off-no-auto" 1 || _step "page-tour-switch-off-no-auto" 0 "关闭开关后仍自动弹出"
snap >/dev/null
find_role_click button "本页引导" >/dev/null 2>&1
if wait_popover 1 12; then _step "page-tour-manual-when-off" 1; else _step "page-tour-manual-when-off" 0 "开关关闭时手动入口不可用"; fi
press_key Escape
sleep 0.5
wait_popover 0 6 >/dev/null 2>&1

# 7) 重新开启：清空全部页面已读、保留全局记录，并重新展示当前页引导
snap >/dev/null
find_role_click button "账号菜单" >/dev/null 2>&1
sleep 0.5
eval_js "(document.querySelector('[role=switch][aria-label=\"显示页面引导\"]')||{click(){}}).click();1" >/dev/null 2>&1
if wait_popover 1 14; then
  _step "page-tour-switch-on-replays" 1
else
  DEBUG_STATE=$(eval_js "JSON.stringify({url:location.href,store:localStorage.getItem('sb_tour_v1'),triggerDisabled:document.querySelector('button[aria-label=\"本页引导\"]')?.disabled,active:document.querySelectorAll('.driver-active-element').length,switches:document.querySelectorAll('[role=switch]').length})" 2>/dev/null)
  _step "page-tour-switch-on-replays" 0 "重开开关后当前页未重新出现引导: $DEBUG_STATE"
  shot "page-tour-switch-on-replays-fail"
fi
RESET=$(eval_js "localStorage.getItem('sb_tour_v1')||''" 2>/dev/null | tr -d '\\')
printf '%s' "$RESET" | grep -q '"pages":{}' && _step "page-tour-switch-on-clears-pages" 1 || _step "page-tour-switch-on-clears-pages" 0 "页面记录未清空: $RESET"
printf '%s' "$RESET" | grep -q '"console":{"version":999,"seenAt":1,"mode":"skipped"}' && _step "page-tour-switch-on-keeps-console" 1 || _step "page-tour-switch-on-keeps-console" 0 "全局记录被清除: $RESET"
press_key Escape
sleep 0.5

# 复位：后续用例依赖已读状态
tour_mark_seen
collect_page_errors
case_end
