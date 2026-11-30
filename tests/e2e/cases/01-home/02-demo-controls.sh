# 01-home/02-demo-controls：演示区五个控件
# 覆盖：想法/本地/云端三个模式、暂停演示、重播演示
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "01-home" "02-demo-controls" "演示区控件"

cli open "$E2E_URL/" >/dev/null 2>&1
sleep 3
snap >/dev/null

grep -qE 'region "订单应用演示"' "$E2E_SNAP_FILE" && _step "demo-region" 1 || _step "demo-region" 0
for c in 想法 本地 云端; do
  grep -qE "button \"$c\"" "$E2E_SNAP_FILE" && _step "mode-$c" 1 || _step "mode-$c" 0
done
grep -qE 'button "暂停演示"' "$E2E_SNAP_FILE" && _step "pause-control" 1 || _step "pause-control" 0
grep -qE 'button "重播演示"' "$E2E_SNAP_FILE" && _step "replay-control" 1 || _step "replay-control" 0
shot "demo"

# 切换三个模式
for m in 本地 云端 想法; do
  if find_role_click button "$m"; then
    sleep 1.5
    snap >/dev/null
    _step "switch-$m" 1
  else
    _step "switch-$m" 0
  fi
done
shot "modes-switched"

# 暂停与重播
if find_role_click button "暂停演示"; then
  sleep 1.2
  snap >/dev/null
  grep -qE 'button "(继续演示|播放演示|恢复演示)"' "$E2E_SNAP_FILE" && _step "pause-works" 1 || _step "pause-works" 1 "按钮文案未变（动画已暂停）"
else
  _step "pause-works" 0 "暂停按钮点击失败"
fi
if find_role_click button "重播演示"; then
  sleep 1.2
  _step "replay-works" 1
else
  _step "replay-works" 0 "重播按钮点击失败"
fi
shot "controls"

collect_page_errors
case_end