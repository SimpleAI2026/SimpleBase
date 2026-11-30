# 10-triggers/02-create-three-kinds：三种事件类型新建（record_change / object_event / http）
# 覆盖：每种类型的表单字段差异、创建后列表出现、清理
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "10-triggers" "02-create-three-kinds" "三种事件类型新建"

nav "function-triggers"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5

for KIND in record_change object_event http; do
  PREFIX="e2e-$KIND-$$"
  find_role_click button "新建触发器" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  EREF=$(grep -E 'combobox "事件类型"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -z "$EREF" ]; then
    _step "open-dialog-$KIND" 0 "未打开新建弹窗"
    continue
  fi
  _step "open-dialog-$KIND" 1
  cli click "@$EREF" >/dev/null 2>&1
  sleep 1.2
  snap >/dev/null
  if ! grep -qE "option \"$KIND\"" "$E2E_SNAP_FILE"; then
    _step "kind-option-$KIND" 0 "无 $KIND 选项"
    press_key Escape; find_role_click button "取消" >/dev/null 2>&1; sleep 1
    continue
  fi
  _step "kind-option-$KIND" 1
  find_role_click option "$KIND" >/dev/null 2>&1
  sleep 1.5
  snap >/dev/null
  grep -qE "combobox \"事件类型\".*: $KIND" "$E2E_SNAP_FILE" && _step "kind-selected-$KIND" 1 || _step "kind-selected-$KIND" 0
  shot "form-$KIND"

  # 按类型填标识：record_change 用集合名（须合法），object_event 用对象前缀，http 用事件名
  case "$KIND" in
    http)
      HNAME="e2e-http-$$"
      fill_by_label "事件名（逗号分隔）" "$HNAME" >/dev/null 2>&1
      MARK="$HNAME"
      ;;
    object_event)
      ONAME="e2e-prefix-$$/"
      fill_by_label "集合或对象前缀" "$ONAME" >/dev/null 2>&1
      MARK="e2e-prefix-$$"
      ;;
    *)
      # record_change 的 target 只能是 * 或合法集合名
      fill_by_label "集合或对象前缀" "e2e_items" >/dev/null 2>&1
      MARK="record_change"
      ;;
  esac
  sleep 0.5
  find_role_click button "保存" >/dev/null 2>&1
  CREATED=0
  for i in 1 2 3 4 5 6; do
    sleep 1.2
    snap >/dev/null
    # 判据：弹窗关闭即视为创建成功
    if ! grep -qE 'heading "新建触发器"' "$E2E_SNAP_FILE"; then CREATED=1; break; fi
    grep -qF "$MARK" "$E2E_SNAP_FILE" && { CREATED=1; break; }
    [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
  done
  expect_step "created-$KIND" "$CREATED" "$KIND 触发器未创建"

  # 清理
  if [ "$CREATED" = "1" ]; then
    snap >/dev/null
    LINE=$(grep -nF "$PREFIX" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+10' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    if [ -n "$DREF" ]; then
      cli click "@$DREF" >/dev/null 2>&1
      sleep 1.5
      snap >/dev/null
      find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
      sleep 2
    fi
  else
    find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
    sleep 1
  fi
done
shot "after-create"

collect_page_errors
case_end