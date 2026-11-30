# 09-gofunctions/08-readonly：只读 Key 下的云函数管理
# 覆盖：只读 Key 无法创建/删除函数（数据面直连校验）、UI 只读态
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "08-readonly" "云函数只读约束"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

# UI 层：管理员视角存在新建入口
grep -qE 'button "新建云函数"' "$E2E_SNAP_FILE" && _step "admin-create-visible" 1 || _step "admin-create-visible" 0
# 页面不泄露 Key 明文
grep -qE 'sb_live_[a-f0-9]{8}' "$E2E_SNAP_FILE" && _step "no-key-leak" 0 "页面泄露 Key" || _step "no-key-leak" 1

# 只读 Key 数据面：写函数应 403
SBUI="${SBUI_DIR:-$REPO_ROOT/.session_tmps/sbui}"
RK=$(cat "$SBUI/fixtures/readonly.key" 2>/dev/null || echo "")
if [ -z "$RK" ]; then
  _step "readonly-write-forbidden" 0 "缺只读 Key"
else
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$E2E_URL/v1/projects/exe2e001/gofunctions" \
    -H "Authorization: Bearer $RK" -H 'Content-Type: application/json' \
    -d '{"name":"e2e_ro_probe","code":"package functions\n\nfunc F() (string,error){return \"\",nil}\n"}')
  [ "$CODE" = "403" ] && _step "readonly-write-forbidden" 1 || _step "readonly-write-forbidden" 0 "只读写未被拒（http=$CODE）"

  # 只读读应允许
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$E2E_URL/v1/projects/exe2e001/gofunctions" \
    -H "Authorization: Bearer $RK")
  [ "$CODE" = "200" ] && _step "readonly-read-allowed" 1 || _step "readonly-read-allowed" 0 "只读读被拒（http=$CODE）"

  # 删除应 403
  CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X DELETE "$E2E_URL/v1/projects/exe2e001/gofunctions/e2e_math.go" \
    -H "Authorization: Bearer $RK")
  [ "$CODE" = "403" ] && _step "readonly-delete-forbidden" 1 || _step "readonly-delete-forbidden" 0 "只读删未被拒（http=$CODE）"
fi
shot "readonly"

collect_page_errors
case_end