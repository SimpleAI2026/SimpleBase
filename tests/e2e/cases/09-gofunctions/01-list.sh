# 09-gofunctions/01-list：云函数列表与版本列
# 前置：exe2e001 的 e2e_math（Add/Sub，v4）
# 覆盖：列表表头、函数行、版本列、调用路径复制按钮
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "09-gofunctions" "01-list" "云函数列表与版本"

nav "gofunctions"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

for h in 文件 导出函数 生效版 最新版本 更新时间 操作; do
  grep -qF "columnheader \"$h\"" "$E2E_SNAP_FILE" && _step "header-$h" 1 || _step "header-$h" 0
done
grep -qE 'button "新建云函数"' "$E2E_SNAP_FILE" && _step "create-action" 1 || _step "create-action" 0
grep -qF 'cell "e2e_math.go"' "$E2E_SNAP_FILE" && _step "function-listed" 1 || { _step "function-listed" 0 "缺 e2e_math.go"; _fail_shot; }
shot "list"

# 导出函数（Add / Sub）与复制调用路径按钮
grep -qE '复制 e2e_math.go 的 Add 完整调用路径' "$E2E_SNAP_FILE" && _step "export-add" 1 || _step "export-add" 0
grep -qE '复制 e2e_math.go 的 Sub 完整调用路径' "$E2E_SNAP_FILE" && _step "export-sub" 1 || _step "export-sub" 0

# 版本列（生效版 / 最新版都是 v4，说明已发布）
grep -qE 'cell "v[0-9]+"' "$E2E_SNAP_FILE" && _step "version-columns" 1 || _step "version-columns" 0 "版本列无值"

# 复制调用路径：点击后无报错
snap >/dev/null
CPREF=$(grep -E '复制 e2e_math.go 的 Add 完整调用路径' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$CPREF" ]; then
  cli click "@$CPREF" >/dev/null 2>&1
  sleep 1.5
  snap >/dev/null
  grep -qiE '复制失败' "$E2E_SNAP_FILE" && _step "copy-path-works" 0 "复制报错" || _step "copy-path-works" 1
else
  _step "copy-path-works" 0 "未找到复制按钮"
fi

collect_page_errors
case_end