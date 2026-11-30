# 05-databases/07-collection-create-doc：批量写入文档 → 列表可见 → 删除
# 前置：exe2e002 的 e2e_docs / e2e_items（已注册 Schema: n/label/even）
# 覆盖：批量写入弹窗（JSON 数组校验）、写入后列表可见、删除单条文档
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "07-collection-create-doc" "集合文档批量写入与删除"

MARK="e2e-probe-$$"

nav "databases"
switch_project exe2e002 || expect_step "switch-project" 0

find_role_click button "查看数据 e2e_docs 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1.5
find_role_click button "查看数据" && expect_step "open-docs" 1 || expect_step "open-docs" 0
sleep 2

# 批量写入入口
find_role_click button "批量写入" && expect_step "open-batch-dialog" 1 || expect_step "open-batch-dialog" 0
sleep 1.5
snap >/dev/null
grep -qE 'textbox|textarea|heading' "$E2E_SNAP_FILE" && _step "batch-editor-visible" 1 || _step "batch-editor-visible" 0
shot "batch-dialog"

# 写入一条符合 Schema 的文档（字段 n/label/even）
B64=$(python3 - "$MARK" <<'PYEOF' | base64 | tr -d '\n'
import sys, json
doc = [{"n": 1, "label": sys.argv[1], "even": False}]
print(json.dumps(doc, ensure_ascii=False), end='')
PYEOF
)
TEXT=$(printf '%s' "$B64" | base64 -d)
# 定位编辑器（batch 弹窗内的 textarea）
EDITOR_REF=$(grep -E 'textbox|textarea' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$EDITOR_REF" ]; then
  cli fill "@$EDITOR_REF" -- "$TEXT" >/dev/null 2>&1 && _step "fill-batch" 1 || _step "fill-batch" 0
  sleep 0.5
  # 保存
  SAVE_OK=0
  for nm in 保存 确定 提交 写入; do
    if find_role_click button "$nm"; then SAVE_OK=1; break; fi
  done
  [ "$SAVE_OK" = "1" ] && _step "submit-batch" 1 || _step "submit-batch" 0
else
  _step "fill-batch" 0 "未找到编辑器"
fi

# 列表出现新文档
FOUND=0
for i in 1 2 3 4 5 6; do
  sleep 1
  snap >/dev/null
  grep -qF "$MARK" "$E2E_SNAP_FILE" && { FOUND=1; break; }
  [ $i -eq 3 ] && find_role_click button "刷新" >/dev/null 2>&1
done
expect_step "doc-in-list" "$FOUND" "批量写入的文档未出现在列表"
shot "doc-created"

# 删除该文档
if [ "$FOUND" = "1" ]; then
  DELREF=""
  for attempt in 1 2 3; do
    snap >/dev/null
    LINE=$(grep -nF "$MARK" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
    if [ -n "$LINE" ]; then
      DELREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+5' "$E2E_SNAP_FILE" \
        | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    fi
    [ -n "$DELREF" ] && break
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 1.2
  done
  if [ -n "$DELREF" ]; then
    cli click "@$DELREF" >/dev/null 2>&1 && _step "click-delete" 1 || _step "click-delete" 0
    sleep 1.5
    snap >/dev/null
    if grep -qiE '确定删除|确认删除|删除文档|不可恢复' "$E2E_SNAP_FILE"; then
      _step "confirm-dialog" 1
      find_role_click button "删除" >/dev/null 2>&1 || find_role_click button "确定" >/dev/null 2>&1
    else
      _step "confirm-dialog" 1 "无二次确认弹窗"
    fi
    GONE=0
    for i in 1 2 3 4 5 6; do
      sleep 1
      snap >/dev/null
      grep -qF "$MARK" "$E2E_SNAP_FILE" || { GONE=1; break; }
    done
    expect_step "doc-deleted" "$GONE" "删除后文档仍在列表"
  else
    _step "click-delete" 0 "未找到删除按钮"
  fi
fi
shot "after-delete"

collect_page_errors
case_end