# 07-key-value/05-detail-list-set-zset：List/Set/ZSet 详情弹窗结构
# 覆盖：List 元素列表、Set 成员去重展示、ZSet 成员与分数列
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "07-key-value" "05-detail-list-set-zset" "List/Set/ZSet 详情"

nav "key-value"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 1.5

for pair in "e2e:list:1:元素|左端|右端" "e2e:set:1:成员|共享" "e2e:zset:1:分数|apple"; do
  KEY=$(printf '%s' "$pair" | cut -d: -f1-3)
  KW=$(printf '%s' "$pair" | cut -d: -f4)
  snap >/dev/null
  RREF=$(grep -E "row \"$KEY" "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -z "$RREF" ]; then
    _step "open-$(printf '%s' "$KEY" | tr ':' '-')" 0 "未找到 $KEY 行"
    continue
  fi
  cli click "@$RREF" >/dev/null 2>&1
  sleep 2
  snap >/dev/null
  if grep -qF "heading \"$KEY\"" "$E2E_SNAP_FILE"; then
    _step "open-$KEY" 1
    # 内容关键词（元素/成员/分数）
    if printf '%s' "$KW" | grep -q .; then
      ANY=0
      for w in $(printf '%s' "$KW" | tr '|' ' '); do
        grep -qF "$w" "$E2E_SNAP_FILE" && ANY=1
      done
      [ "$ANY" = "1" ] && _step "content-$KEY" 1 || { _step "content-$KEY" 0 "未见到内容关键词"; _fail_shot; }
    fi
    # 编辑/删除入口
    grep -qE 'button "(改|删|删除 Key|添加)"' "$E2E_SNAP_FILE" && _step "actions-$KEY" 1 || _step "actions-$KEY" 0
    shot "$(printf '%s' "$KEY" | tr ':' '-')-detail"
  else
    _step "open-$KEY" 0 "详情未打开"
    _step "content-$KEY" 0 "skip"
    _step "actions-$KEY" 0 "skip"
  fi
  press_key Escape
  sleep 1
done

collect_page_errors
case_end