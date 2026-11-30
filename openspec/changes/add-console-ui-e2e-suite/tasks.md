# Tasks

## 1. 骨架与公共库

- [x] 1.1 新建 `tests/e2e/{run.sh,lib/harness.sh,lib/fixtures.sh,README.md}` 与 `cases/<16 个模块目录>/.gitkeep`；验证 `bash -n tests/e2e/run.sh tests/e2e/lib/*.sh` 语法通过且 `/bin/bash`（3.2）可 source。
- [x] 1.2 实现 `lib/fixtures.sh` 的隔离实例启停：生成 `$SBUI_DIR/config.yaml`（data/cache/backup 指向 `$SBUI_DIR`）、启动 `./simplebase` 于 `:18088`（`SIMPLEBASE_BACKUP_ENABLED=true`、`SIMPLEBASE_SANDBOX_ENABLED=true`、LLM 指向 `:8788`）、启动 `go run ./scripts/fakellm-server -addr 127.0.0.1:8788`、等待 `/health/live` 与 `/health/ready` 200；验证 `tests/e2e/lib/fixtures.sh up` 后 `curl :18088/health/ready` 为 200 且仓库 `data/` 不存在或 mtime 不变。
- [x] 1.3 实现 `lib/fixtures.sh down`（杀 server 与 fakellm、`aiboxtester-cli --session <s> close`）与 `--fresh` 清理；验证 `down` 后端口 18088/8788 释放、进程不存在。
- [x] 1.4 实现 `lib/harness.sh`：`cli / nav / snap / ref_by_role / ref_by_text / ref_by_label / click / fill / select / fill_by_label / wait_text / wait_gone / expect_text / expect_absent / expect_toast / expect_url / expect_count / expect_disabled / shot / monaco_set / upload_hidden / inject_datetime / case_begin / case_end`，JSONL 行与 `examples/results.jsonl` 字段风格对齐（`suite:"ui-e2e"`）；验证 `tests/e2e/run.sh --only 00-global/01-login` 产出一条 ok 记录与截图。
- [x] 1.5 实现 `run.sh` 参数 `--only <module[,case]> / --fresh / --headed / --cdp / --report <dir> / --keep`，退出码 = 失败用例数，结尾打印 `summary ok/fail/skip`；验证 `--only 00-global` 通过时退出 0，人为改坏一条用例后退出码为 1。
- [x] 1.6 写 `README.md`：目录说明、选择器策略（role/label 优先、CSS 白名单）、等待策略、i18n 双语约定与 `nav` 文案映射表同步要求、数据命名前缀 `e2e:`、如何新增用例、如何 `--headed` 调试；验证 README 中每条命令可直接复制执行。

## 2. 数据准备（fixtures 数据层）

- [x] 2.1 在 `fixtures.sh` 实现 bootstrap：登录引导账号 → 若需改密则改为固定测试密码 → 保存 admin token（0600）→ 用 `simplebase project create` 建 `ex-shop1 / ex-cmty1 / ex-iot01 / ex-ops01` 并各签一个全权限 Key；验证 `simplebase project list` 含 4 个 `ex-*` 项目。
- [x] 2.2 实现 examples 导入：复制 `examples/<name>` 到 `$SBUI_DIR/examples/<name>`，执行 `sbdev.py apply --seed --yes --url … --project <id>`；验证 4 个项目各含集合库、KV、对象、2 个函数、≥3 个触发器、≥1 个定时任务，且仓库 `examples/*/.simplebase/lock.json` 未被改动（`git status` 干净）。
- [x] 2.3 补充造数 SQL 库 `e2e_sql`（3 表、中文/NULL/大小写、1000 行）与集合库 `e2e_docs`（嵌套/数组/空文档/200 条）；验证 `simplebase sql query` 返回行数正确、`document list` 分页 20 条。（架构修正：单项目单库 → 拆 `exe2e001` SQL / `exe2e002` 集合两项目）
- [x] 2.4 补充造数 KV 五类型各 ≥3 个 key（含一个 TTL=3600）、对象 `reports/2026/11/*.csv`、`images/*`、`docs/README.md`、0 字节与 2 MB 文件；验证 `kv exec KEYS e2e:*` 与 `object list` 前缀过滤结果与预期一致。
- [x] 2.5 补充造数云函数 `e2e_math.go`（v1 → 更新为 v2）、停用触发器 1 条、定时任务 cron/interval/once（过去时间）/禁用各 1、沙盒 1 个、普通用户 `e2euser`、禁用用户 `e2edisabled`、只读 Key `e2e-readonly`；验证 `function versions` 显示 v1/v2、`cron list` 4 条、`user list` 含两用户、只读 Key 调用写接口返回 403。
- [x] 2.6 实现 `fixtures.sh verify`（逐项断言上面所有前置，缺一即非零退出）并接入 `run.sh` 的 `up` 末尾；验证故意删掉一个项目后 `verify` 报错并指出缺失项。

## 3. 批 A：数据面用例（05–08）

- [x] 3.1 `cases/05-databases/` 12 条：列表加载、空态（新建空项目）、SQL 库新建与校验、展开详情、删除确认、SQL 工作台查询/执行/批量/行数上限/错误 SQL、Schema 面板（建表/加列/行浏览/聚合）、集合库新建与集合面板、创建集合 + 编辑 Schema + 访问规则、文档列表查询/批量/导入 CSV、查看集合（视图 dry-run + 保存）、只读 Key 禁用态；验证 `run.sh --only 05-databases` 全过且每条有截图。
- [x] 3.2 `cases/06-data-browser/` 5 条：数据源切换、过滤与最近过滤、表格/集合视图、添加 widget → 保存 → 刷新持久、重置看板 + 导出 CSV/JSON；验证 `--only 06-data-browser` 全过，刷新后 widget 仍在（`state` 或页面断言）。
- [x] 3.3 `cases/07-key-value/` 10 条：五类型创建与各自编辑器（Hash 字段增删、List 两端 push/pop、Set、ZSet score）、通配搜索 + 类型筛选 + 加载更多、详情弹窗、TTL 设置/永久、重命名、删除、API 页签 curl 复制 + try 调用；验证 `--only 07-key-value` 全过。
- [x] 3.4 `cases/08-s3/` 9 条：上传文件/多文件/目录、取消上传、文件夹与面包屑、前缀筛选、公开开关继承态、预览三类、复制 URL、删除、空前缀态；验证 `--only 08-s3` 全过且上传用例清理了自建对象。
- [x] 3.5 批 A 收口：全模块连跑 2 次无 flaky；`results.jsonl` 中 05–08 共 36 条 ok，console error 为 0。

## 4. 批 B：自动化用例（09–12）

- [x] 4.1 `cases/09-gofunctions/` 8 条：新建（Monaco 注入 + 校验）、试跑（版本/函数切换、Body 校验、复制 URL、响应）、编辑保存出「未发布」角标、版本弹窗（源码/激活）、删除、复制调用路径、只读态；验证 `--only 09-gofunctions` 全过。
- [x] 4.2 `cases/10-triggers/` 6 条：三种 kind 新建、Switch 启停 toast、invoke 二次确认、编辑、删除、筛选；验证 `--only 10-triggers` 全过。
- [x] 4.3 `cases/11-cron-jobs/` 8 条：cron 预设/interval/once（datetime 注入）三种新建、目标函数/助手切换、运行记录弹窗、立即运行、启停、编辑、`targetMissing` 态；验证 `--only 11-cron-jobs` 全过。
- [x] 4.4 `cases/12-sandboxes/` 6 条：capabilities 表单与超时校验、创建→列表、抽屉、终端 `echo` 回显、暂停/恢复、筛选、删除；`00-capabilities.sh` 失败时整模块 SKIP；验证 `--only 12-sandboxes` 全过或 SKIP 且 summary 标注原因。
- [x] 4.5 批 B 收口：连跑 2 次无 flaky；`results.jsonl` 中 09–12 共 28 条 ok/skip，console error 为 0。

## 5. 批 C：工作台与运维用例（00–04、13–15）

- [x] 5.1 `cases/00-global/` 8 条：登录页渲染、错误密码、登录 + 强制改密、14 个侧栏项可见与高亮、项目切换器（搜索/切换/新建）、深浅主题、中英切换、设置弹窗三页签（连接：受限 Key 签发与重置；存储：模式展示；备份：立即备份→列表→下载→恢复→删除）；验证 `--only 00-global` 全过。
- [x] 5.2 `cases/01-home/` 3 条 + `cases/04-dashboard/` 3 条：首页营销区、演示区五个控制、Starter 提示词进入工作台；大盘四卡、趋势图与范围切换、延迟分布/资源表/刷新；验证 `--only 01-home,04-dashboard` 全过。
- [x] 5.3 `cases/02-agents/` 8 条：标签树、新建/编辑标签、群成员增删、新建会话、重命名、搜索、@ 点名发送（fake LLM 回流）、删除；验证 `--only 02-agents` 全过，发送用例 60s 内出现 assistant 回复。
- [x] 5.4 `cases/03-models/` 5 条：四页签、模型默认值保存、MCP 内置 + 新建/编辑/测试、审批面板（空态或 pending）、Trace 列表 + 详情；验证 `--only 03-models` 全过。
- [x] 5.5 `cases/13-api-preview/` 7 条：分组折叠、搜索、参数自动填充（含 dependsOn）、路径预览完整替换、try-it-out、非 tryable 提示、设置页签、代码片段复制；验证 `--only 13-api-preview` 全过。
- [x] 5.6 `cases/14-logs/` 5 条 + `cases/15-users/` 6 条：日志三级筛选/清除/自动刷新/导出/保留天数；用户新建/编辑/禁用→登录拒绝→启用/筛选/普通用户视角（无用户管理、Key 只读）；验证 `--only 14-logs,15-users` 全过。
- [x] 5.7 批 C 收口：连跑 2 次无 flaky；`results.jsonl` 中 00–04、13–15 共 45 条 ok，console error 为 0。

## 6. 全量验证与文档

- [x] 6.1 `tests/e2e/run.sh --fresh` 全量跑一次；验证退出码 0、`summary.md` 显示 109 条 ok/明确 SKIP 原因、总耗时 ≤ 30 分钟。
- [x] 6.2 `tests/e2e/run.sh --fresh --report docs/testreport/v1.1.5-23-g14d2283/ui-e2e` 归档一次；验证目录含 `results.jsonl / summary.md / screenshots/`，截图与日志不含明文 Key / 口令（`grep -rE 'sb_live_[a-f0-9]{8}'` 为空）。
- [x] 6.3 更新 `docs/testreport/README.md` 增加「UI E2E」列与 `ui-e2e/` 子目录说明；`AGENTS.md` §5「常用命令」追加 `tests/e2e/run.sh [--only m[/c]] [--fresh] [--headed]` 一行；验证文档命令可直接复制执行。
- [x] 6.4 `openspec validate add-console-ui-e2e-suite --strict` 通过；`git status` 只新增 `tests/e2e/**`、`openspec/changes/add-console-ui-e2e-suite/**`、`docs/testreport/**`，以及 `AGENTS.md` / `docs/testreport/README.md` 两处文档改动，无源码 / 配置 / 锁文件改动。

## Workflow follow-up

- 执行中发现的 UI 缺陷按 `summary.md` 缺陷清单格式记录，另开 `fix-*` 变更处理，不在本变更内修产品代码。
- 全部任务完成后 `openspec archive add-console-ui-e2e-suite`（`skip_specs: true`，无 delta 合入）。
