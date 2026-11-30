# 05-databases/04-sql-workbench：SQL 工作台 查询/执行/批量/错误提示
# 前置：exe2e001 的 e2e_main 库（customers 4 行、orders ≥1000 行）
# 覆盖：三种模式切换、SELECT 查询结果、错误 SQL 提示、行数上限
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "05-databases" "04-sql-workbench" "SQL 工作台查询与执行"

nav "databases"
switch_project exe2e001 || expect_step "switch-project" 0

# 展开库 → 打开 SQL 工作台
find_role_click button "查看数据 e2e_main 的数据" && expect_step "expand-db" 1 || expect_step "expand-db" 0
sleep 1
find_role_click button "SQL" && expect_step "open-workbench" 1 || expect_step "open-workbench" 0
sleep 1.5
snap >/dev/null
expect_text "SQL 工作台 · e2e_main" "workbench-title"
expect_text "查询" "mode-query"
expect_text "执行" "mode-exec"
expect_text "批量" "mode-batch"
expect_text "行数上限" "row-limit-field"

# 注入 SELECT 查询（普通 textarea）
find_role_click textbox "SELECT" >/dev/null 2>&1
fill_by_label 'SELECT id, data FROM "users" WHERE id = ?' "SELECT COUNT(*) AS n FROM orders" \
  && expect_step "fill-query" 1 || expect_step "fill-query" 0
sleep 0.5
snap >/dev/null
grep -qE 'button "执行查询"' "$E2E_SNAP_FILE" && _step "run-enabled" 1 || _step "run-enabled" 0 "执行查询按钮缺失"

find_role_click button "执行查询" && expect_step "run-query" 1 || expect_step "run-query" 0
sleep 2.5
snap >/dev/null
grep -qE '1009|100[0-9]' "$E2E_SNAP_FILE" && _step "query-result-count" 1 || _step "query-result-count" 0 "结果未见 1009"
shot "query-ok"

# 错误 SQL：先用 CSS textarea 精确填充（textarea 在弹窗内唯一）
cli fill 'textarea' -- "SELECT * FROM not_exist_table" >/dev/null 2>&1
sleep 0.5
snap >/dev/null
grep -qF "not_exist_table" "$E2E_SNAP_FILE" && _step "fill-bad-sql" 1 || _step "fill-bad-sql" 0 "SQL 未写入编辑器"

find_role_click button "执行查询" >/dev/null 2>&1
# 错误 toast / 重试按钮可能短暂出现，立即抓一次再补抓
ERR=0
for i in 1 2 3 4; do
  sleep 0.6
  snap >/dev/null
  if grep -qiE 'button "重试"|internal error|not exist|no such|错误|失败|不存在' "$E2E_SNAP_FILE"; then
    ERR=1; break
  fi
done
expect_step "bad-sql-error-shown" "$ERR" "无错误反馈（既无重试也无错误文案）"
shot "query-error"

# 模式切换：执行 / 批量
find_role_click button "执行" >/dev/null 2>&1
sleep 0.8
snap >/dev/null
grep -qiE '执行|参数|JSON' "$E2E_SNAP_FILE" && _step "mode-exec-ui" 1 || _step "mode-exec-ui" 0
find_role_click button "批量" >/dev/null 2>&1
sleep 0.8
snap >/dev/null
grep -qiE '语句|批量|statements' "$E2E_SNAP_FILE" && _step "mode-batch-ui" 1 || _step "mode-batch-ui" 0
shot "mode-batch"

find_role_click button "关闭" >/dev/null 2>&1
sleep 0.8
snap >/dev/null
grep -qF "SQL 工作台 · e2e_main" "$E2E_SNAP_FILE" && _step "close-workbench" 0 "工作台未关闭" || _step "close-workbench" 1

collect_page_errors
case_end