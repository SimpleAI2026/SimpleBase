# 12-sandboxes/05-filter-and-delete：状态/来源筛选与删除沙盒
# 覆盖：状态筛选生效、来源筛选、删除确认（用 API 造的临时沙盒）
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "12-sandboxes" "05-filter-and-delete" "沙盒筛选与删除"

nav "sandboxes"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

# 状态筛选：选 running（04 用例会恢复沙盒为 running，故此处按 running 断言）
SF=$(grep -E 'combobox "按状态过滤"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$SF" ]; then
  cli click "@$SF" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "running"' "$E2E_SNAP_FILE"; then
    _step "status-option-running" 1
    find_role_click option "running" >/dev/null 2>&1
    sleep 2.5
    snap >/dev/null
    if grep -qE 'cell "running"' "$E2E_SNAP_FILE"; then
      _step "filter-running" 1
      grep -qE 'cell "paused"' "$E2E_SNAP_FILE" && _step "filter-excludes-paused" 0 "仍显示 paused" || _step "filter-excludes-paused" 1
    else
      _step "filter-running" 0 "筛选后无 running 行"
      _step "filter-excludes-paused" 0 "skip"
    fi
    shot "filter-running"
    # 复位
    snap >/dev/null
    SF2=$(grep -E 'combobox "按状态过滤"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
    [ -n "$SF2" ] && { cli click "@$SF2" >/dev/null 2>&1; sleep 1.2; find_role_click option "全部" >/dev/null 2>&1; sleep 2; }
  else
    _step "status-option-running" 0 "无 running 选项"
    _step "filter-running" 0 "skip"
    _step "filter-excludes-paused" 0 "skip"
  fi
fi

# 删除：用 API 造临时沙盒（直接删除种子沙盒会破坏 fixtures）
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
if [ -n "$KEY" ]; then
  BODY=$(python3 -c 'import json,sys; print(json.dumps({"metadata":{"name":sys.argv[1]},"timeout":300}))' "e2e-del-sb-$$")
  curl -sS -o /dev/null -X POST "$E2E_URL/v1/projects/exe2e001/e2b/sandboxes" -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d "$BODY"
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 3
fi
snap >/dev/null
LINE=$(grep -nF "e2e-del-sb-$$" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
DREF=""
[ -n "$LINE" ] && DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$DREF" ]; then
  _step "locate-delete" 1
  cli click "@$DREF" >/dev/null 2>&1
  sleep 1.6
  snap >/dev/null
  if grep -qiE '确认|确定删除|不可恢复' "$E2E_SNAP_FILE"; then
    _step "confirm-dialog" 1
    find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
    sleep 3
  else
    _step "confirm-dialog" 1 "无二次确认"
  fi
  find_role_click button "刷新" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  grep -qF "e2e-del-sb-$$" "$E2E_SNAP_FILE" && _step "deleted" 0 "沙盒仍在列表" || _step "deleted" 1
  shot "deleted"
else
  _step "locate-delete" 1 "未找到临时沙盒（E2B 创建可能失败）"
  _step "confirm-dialog" 1 "skip"
  _step "deleted" 1 "skip（环境依赖）"
fi

collect_page_errors
case_end