# 07-key-value/03-create-list-set-zset：List/Set/ZSet 编辑器差异与创建
# 覆盖：List 初始元素（每行一个）、Set 初始成员、ZSet 成员+分数、创建后列表可见
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "03-create-list-set-zset" "List/Set/ZSet 创建编辑器"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5

for pair in "List:e2e:ui:list" "Set:e2e:ui:set" "ZSet:e2e:ui:zset"; do
  TYPE="${pair%%:*}"; PREFIX="${pair#*:}"
  KEY="${PREFIX}:$$"
  find_role_click button "新建 Key" >/dev/null 2>&1
  sleep 1.3
  fill_by_label "Key 名称" "$KEY" >/dev/null 2>&1
  snap >/dev/null
  TYPEREF=$(grep -E 'combobox.*: String' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$TYPEREF" ]; then
    cli click "@$TYPEREF" >/dev/null 2>&1
    sleep 1.1
    find_role_click option "$TYPE" >/dev/null 2>&1
    sleep 1.3
    snap >/dev/null
    grep -qE "combobox .*: $TYPE" "$E2E_SNAP_FILE" && _step "switch-$TYPE" 1 || _step "switch-$TYPE" 0
    case "$TYPE" in
      List)
        grep -qF 'textbox "初始元素' "$E2E_SNAP_FILE" && _step "editor-$TYPE" 1 || _step "editor-$TYPE" 0 "缺初始元素输入"
        # 两行元素 → 创建后长度应为 2
        LREF=$(grep -F 'textbox "初始元素' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
        [ -n "$LREF" ] && cli fill "@$LREF" -- "$(printf '元素A\n元素B')" >/dev/null 2>&1
        ;;
      Set)
        grep -qF 'textbox "初始成员' "$E2E_SNAP_FILE" && _step "editor-$TYPE" 1 || _step "editor-$TYPE" 0 "缺初始成员输入"
        SREF2=$(grep -F 'textbox "初始成员' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
        [ -n "$SREF2" ] && cli fill "@$SREF2" -- "$(printf '成员甲\n成员乙')" >/dev/null 2>&1
        ;;
      ZSet)
        grep -qE 'spinbutton "分数"' "$E2E_SNAP_FILE" && _step "editor-$TYPE" 1 || _step "editor-$TYPE" 0 "缺分数字段"
        grep -qE 'button "\+ 添加成员"' "$E2E_SNAP_FILE" && _step "zset-add-member" 1 || _step "zset-add-member" 0
        ZM=$(grep -E 'textbox "成员"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
        ZS=$(grep -E 'spinbutton "分数"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
        [ -n "$ZM" ] && cli fill "@$ZM" -- "apple" >/dev/null 2>&1
        [ -n "$ZS" ] && cli fill "@$ZS" -- "100" >/dev/null 2>&1
        ;;
    esac
    sleep 0.5
    find_role_click button "创建" >/dev/null 2>&1
    FOUND=0
    for i in 1 2 3 4 5 6; do
      sleep 1
      snap >/dev/null
      grep -qF "$KEY" "$E2E_SNAP_FILE" && { FOUND=1; break; }
      [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
    done
    expect_step "created-$TYPE" "$FOUND" "$TYPE key 未创建"
    shot "created-$TYPE"
  else
    _step "switch-$TYPE" 0 "未找到类型下拉"
    _step "editor-$TYPE" 0 "skip"
    _step "created-$TYPE" 0 "skip"
    find_role_click button "取消" >/dev/null 2>&1
  fi
  sleep 0.8
done

collect_page_errors
case_end