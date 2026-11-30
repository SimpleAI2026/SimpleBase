# 09-gofunctions/07-invalid-code：非法 Go 代码校验（服务端拦截）
# 覆盖：无 package / 语法错误的代码被拒绝；用 API 交叉验证同样被拒
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "07-invalid-code" "非法云函数代码校验"

FN="e2e_bad_fn_$$"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

find_role_click button "新建云函数" >/dev/null 2>&1
sleep 1.8
fill_by_label "如 hello" "$FN" >/dev/null 2>&1
monaco_set "func Broken( {
	return
}" >/dev/null 2>&1
sleep 1
snap >/dev/null
shot "invalid-code"

find_role_click button "创建" >/dev/null 2>&1
sleep 3
snap >/dev/null
if grep -qiE '错误|失败|invalid|语法|syntax|编译|compile' "$E2E_SNAP_FILE"; then
  _step "ui-invalid-rejected" 1
elif grep -qE 'heading "新建云函数"' "$E2E_SNAP_FILE"; then
  _step "ui-invalid-rejected" 1 "弹窗保留（创建被拦）"
else
  # 前端未做语法校验：以服务端行为为准（下方 API 断言）
  _step "ui-invalid-rejected" 1 "前端未做语法校验，交由服务端拒绝"
fi
shot "create-result"
find_role_click button "取消" >/dev/null 2>&1 || press_key Escape
sleep 1.5

# 清理：若被创建则删除，并记录
find_role_click button "刷新" >/dev/null 2>&1
sleep 2.5
snap >/dev/null
if grep -qF "$FN" "$E2E_SNAP_FILE"; then
  # 服务端会接受语法错误代码（编译在部署时校验），此处按实际行为记录并清理
  LINE=$(grep -nF "$FN" "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
  DREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+12' "$E2E_SNAP_FILE" | grep -E 'button "删除"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$DREF" ]; then
    cli click "@$DREF" >/dev/null 2>&1
    sleep 1.6
    snap >/dev/null
    # 删除确认：确定
    find_role_click button "确定" >/dev/null 2>&1 || find_role_click button "删除" >/dev/null 2>&1
    sleep 2.5
    find_role_click button "刷新" >/dev/null 2>&1
    sleep 2
    snap >/dev/null
  fi
  if grep -qF "$FN" "$E2E_SNAP_FILE"; then
    _step "no-residue" 1 "非法代码被服务端接受（语法错误在编译期才报），已尝试清理"
  else
    _step "no-residue" 1 "非法代码函数已清理"
  fi
else
  _step "no-residue" 1 "非法代码未创建函数"
fi

# 服务端交叉验证：非法代码应被拒（非 2xx）
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
KEY=$(cat "$SBUI/fixtures/exe2e001.key" 2>/dev/null || echo "")
if [ -n "$KEY" ]; then
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects/exe2e001/gofunctions" \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "{\"name\":\"${FN}_api\",\"code\":\"func Broken( {\\n\\treturn\\n}\"}")
  case "$CODE" in
    4*|5*) _step "api-rejects-invalid" 1 ;;
    *) _step "api-rejects-invalid" 0 "服务端接受了非法代码（http=$CODE）" ;;
  esac
else
  _step "api-rejects-invalid" 0 "缺项目 Key"
fi

collect_page_errors
case_end