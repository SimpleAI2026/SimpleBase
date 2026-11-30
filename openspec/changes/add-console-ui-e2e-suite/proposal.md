# Proposal

## Why

`test-release-v1-1-5-23` 的控制台 E2E（D1–D19）只对 14 个侧边栏入口各做了一条「打开页面 → 做一个动作」的冒烟，用例没有落库、数据靠临时手造，大量页面级功能（集合文档、KV 五类型、BI 看板、触发器、沙盒、云助手群会话、设置页签、MCP、备份……）从未在真实浏览器里被验证。需要把 UI 测试沉淀为**可重复执行、按模块组织、有真实数据**的 `aiboxtester-cli` 用例套件，作为后续每次发版前的回归资产。

## What Changes

- 新增 `tests/e2e/`（仓库根，与 `ui/tests` 的 vitest 组件测试区分）作为控制台黑盒 E2E 套件目录：
  - `lib/`：bash 公共库——`harness.sh`（会话、断言、结果记录 JSONL、截图、`console`/`errors` 采集、重试与 `--headed`/`--cdp` 透传）、`fixtures.sh`（隔离实例启停、登录态复用、`sbdev apply` 导入 examples、补充造数 curl）。
  - `cases/<module>/*.sh`：按侧边栏 14 个模块 + 首页/登录/全局各一目录，每条用例一个脚本，命名 `NN-<slug>.sh`，只依赖 `harness.sh` 暴露的 `step/assert/snapshot_ref` 等函数。
  - `run.sh`：入口，支持 `--only <module[,case]>`、`--fresh`（reset + 重建）、`--headed`、`--report <dir>`，退出码 = 失败用例数。
  - `README.md`：用例编写约定（选择器策略、等待策略、断言写法、i18n 双语注意、数据隔离）。
- 用例数据分三层：① `examples/{shop,community,iot-telemetry,ops-assistant}` 经 `sbdev.py apply --seed` 各导入为一个独立项目（集合库 + KV + 对象 + 函数 + 触发器 + 定时任务 + 受限 Key + 自定义 Agent）；② `fixtures.sh` 内用管理 API 补造 SQL 库（含中文 / NULL / 大小写数据）、KV 五类型、多前缀对象、第二版云函数等 examples 没覆盖的形态；③ 用例内自建自删。
- 用例覆盖矩阵（详见 design.md）：每个模块至少覆盖「列表加载 / 空态 / 创建 / 编辑 / 删除 / 校验失败 / 权限差异（只读 Key、普通用户）/ 刷新持久 / i18n 切换后文案」中适用的项，并包含 `console errors` 与 `4xx/5xx fetch` 零容忍断言。
- 报告输出到 `docs/testreport/<version>/ui-e2e/`（`results.jsonl` + `screenshots/` + `summary.md`），与版本测试报告同级，`docs/testreport/README.md` 增加索引。
- 本变更**不修改任何产品代码**；执行中发现的 UI 缺陷记录到 `summary.md` 的缺陷清单，修复另开 `fix-*` 变更。

## Capabilities

### New Capabilities

无。本变更为测试资产建设，不引入新的产品可观察行为。

### Modified Capabilities

无。`.openspec.yaml` 设 `skip_specs: true`。

## Impact

- 新增目录：`tests/e2e/`（约 1 个 `run.sh` + 2 个 lib + 14 个模块目录 ≈ 90–110 条用例脚本 + README）。
- 新增文档：`docs/testreport/README.md` 增加一列说明 `ui-e2e/` 子目录；`AGENTS.md` §5「常用命令」追加一行 `tests/e2e/run.sh` 用法（属文档改动，不改配置与锁文件）。
- 运行依赖：`aiboxtester-cli`（Box 技能目录）、系统 Chrome、`bash 4+`（macOS 需 `brew install bash` 或用 `/bin/bash` 3.2 兼容写法——design.md 决定）、`python3`、`curl`、`jq` 可选。
- 临时产物：`.session_tmps/<session>/sbui/`（隔离数据目录、配置、日志），端口 `18088`，不触碰 `data/` 与 8080/18087。
- 不影响：任何已跟踪源码、`package.json`、`go.mod`、锁文件、`internal/web/dist`（由 `./build.sh` 重新生成属既有 gitignore 行为）。
