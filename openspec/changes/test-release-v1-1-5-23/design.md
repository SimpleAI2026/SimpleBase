# Design

## 1. 测试对象与版本标识

| 项 | 值 |
| --- | --- |
| 仓库 | `/Volumes/my/github/SimpleBase` |
| 基线 tag | `v1.1.5` |
| HEAD | `14d2283`（`git describe` → `v1.1.5-23-g14d2283`） |
| 工作区 | 252 个未提交改动（以 `git status --short | wc -l` 计） |
| 报告目录 | `docs/testreport/v1.1.5-23-g14d2283/` |

测试对象是**工作区当前状态**（含未提交改动），不是纯 tag 快照；报告首页明确标注，避免与 `v1.1.5` 发布件混淆。

## 2. 环境

- macOS darwin arm64，Go 1.26.1，Node 22+ / Yarn 4.17（`ui/`），Python 3（Box venv），`jq`、`curl`
- Google Chrome（`/Applications/Google Chrome.app`）
- `aiboxtester-cli 0.1.0`：`~/Library/Application Support/Box/engine/skills/user/aiboxtester-cli/scripts/aiboxtester-cli-darwin-aarch64`
- 端口：后端 **18087**（`run_all.sh` 文档推荐端口，避开 8080）

## 3. 隔离策略

| 对象 | 做法 |
| --- | --- |
| 配置 | 复制 `config.yaml` 到 `.session_tmps/<session>/sbtest/config.yaml`，改 `cache_dir` 及日志路径指向 `.session_tmps/<session>/sbtest/data` |
| 数据 | 全部落在 `.session_tmps/<session>/sbtest/`，仓库 `data/` 不读写 |
| 项目 ID 缓存 | 运行前清空 `/tmp/simplebase-examples/project_id`（`--fresh`） |
| 浏览器 | `aiboxtester-cli --session sbtest-<runid>`，不复用默认会话 |
| 账号 | 新实例使用引导账号 `simplebase2026 / simplebase2026`，首次登录改密只影响隔离数据目录 |

不修改任何 git 跟踪文件；`./build.sh` 覆盖的 `simplebase` 与 `internal/web/dist/` 均为 gitignore 产物。

## 4. 阶段设计

### 阶段 A：静态门禁与单元测试

按 `AGENTS.md` §5 原命令逐条执行，每条记录：命令、退出码、耗时、失败用例。命令之间相互独立，失败不中断（除构建失败会阻塞后续阶段）。

| 组 | 命令 | 超时 |
| --- | --- | --- |
| A1 gofmt | `git ls-files '*.go' \| grep -v '^examples/' \| xargs gofmt -l` | 快 |
| A2 build + vet | `CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...` | 10 min |
| A3 架构门禁 | `go test -count=1 -run TestArchitectureGate ./internal/app` | 5 min |
| A4 根模块 | `CGO_ENABLED=1 go test ./... -timeout 900s` | 30 min |
| A5 gocloudagent | `GOWORK=off go test ./... -timeout 300s` | 15 min |
| A6 gosandbox | `GOWORK=off go test ./... -timeout 300s` | 10 min |
| A7 godatabase | `GOWORK=off go test ./... -timeout 900s` | 20 min |
| A8 gofunction | `go test ./... -short` | 10 min |
| A9 Go SDK | `go test ./packages/...` | 10 min |
| A10 前端 | `yarn typecheck && yarn test && yarn build` | 20 min |
| A11 sbdev | `python3 -m unittest discover -s scripts -p 'test_sbdev.py'` | 5 min |
| A12 四站点校验 | `sbdev.py validate -C examples/<site>` × 4 | 5 min |

### 阶段 B：构建与启动

1. `./build.sh`（含前端，确保 embed 产物与源码一致）
2. 以隔离配置启动 `./simplebase`，`SIMPLEBASE_HTTP_ADDRESS=:18087`、`SIMPLEBASE_BACKUP_ENABLED=true`
3. 轮询 `/health/live`、`/health/ready`；`GET /` 200 且含 `<div id="app">`

### 阶段 C：API 能力用例 + 安全负向用例

- `./examples/run_all.sh --url http://127.0.0.1:18087 --skip-build --skip-agent --fresh`，`RESULT_FILE` 指向 `attachments/results.jsonl`
- 统计 ok / fail / skip；SKIP 需写明原因（备份、沙盒、LLM）
- 安全用例通过 `simplebase` CLI 与 `curl` 手工执行：

| 用例 | 期望 |
| --- | --- |
| 无 Authorization 访问业务路由 | 401 |
| 只读 Key 写入 | 403 |
| 系统库写 SQL | 拒绝 `system_protected` |
| 跨项目访问 | 403 |
| SQL 多语句 / 拒绝清单关键字 | 400 |

### 阶段 D：控制台 E2E（aiboxtester-cli）

核心循环：`open` → `snapshot -i` → 对 `@eN` 执行动作 → 页面变化后重新 `snapshot`。用 `wait --text` / `wait --url` 等待，不用固定 sleep，不用截图判断元素是否存在；截图只用于关键页面留档与 FAIL 现场。

| 步骤 | 操作 | 期望 |
| --- | --- | --- |
| D1 | `open http://127.0.0.1:18087/` | 跳转登录页 |
| D2 | 引导账号登录 | 进入控制台或强制改密 |
| D3 | 完成首次改密并重登 | 进入工作台 |
| D4 | 工作台首页 | 导航四分组可见 |
| D5 | 创建项目 | 项目出现并可切换 |
| D6 | 设置 → 连接：签发 API Key | Key 弹窗 |
| D7 | 数据管理：建库 → 建表 → 插入 → 查询 | 数据一致 |
| D8 | Key-Value：String / Hash 读写 | 值一致 |
| D9 | 对象存储：上传 → 列表 → 删除 | 一致 |
| D10 | 云函数：新建 → 试跑 → 激活 → 调用 | 返回预期 |
| D11 | 定时任务：创建 `once` → 运行记录 | 有记录 |
| D12 | 监控大盘 | 卡片与图表渲染 |
| D13 | API 预览 | 模块分组与搜索可用 |
| D14 | 用户管理：创建用户 | 列表出现 |
| D15 | 日志管理 | 列表加载且脱敏 |
| D16 | 主题亮 ↔ 暗 | 切换生效 |
| D17 | 语言中 ↔ 英 | 文案切换、无缺失 key |
| D18 | 刷新保持登录态 | 不回登录页 |
| D19 | 采集 console error 与失败请求 | 记录数量与样本 |

### 阶段 E：报告与收尾

1. `"$CLI" close`；停止后端进程
2. 生成 `report.md`：结论 → 环境与版本 → 统计总表 → 各阶段明细 → 缺陷清单（严重级别、复现步骤、期望 / 实际）→ NOT RUN 项与原因 → 附录
3. `attachments/` 归档 `results.jsonl`、截图、`server.log`、`unit-tests.log`
4. `docs/testreport/README.md` 登记索引

## 5. 判定口径

| 结果 | 条件 |
| --- | --- |
| PASS | 实际与期望一致 |
| FAIL | 功能不可用、报错、数据不一致 |
| SKIP | 前置不满足（备份未开、沙盒不可用、无 LLM Key），记录原因，不计 FAIL |
| BLOCKED | 被前序 FAIL 阻塞 |
| NOT RUN | 本轮明确不执行的项（见 proposal 范围外） |

整体结论：

- **通过**：无 FAIL，且单元测试 / 构建全部通过
- **有条件通过**：仅非核心路径 FAIL，或存在已知基线失败（`openspec/README.md` 记录的 `TestNewLocalStorageAppUsesSystemDatabase`）且与本轮无关
- **不通过**：启动、登录、项目、数据库、权限任一核心路径 FAIL，或构建失败

## 6. 风险与应对

| 风险 | 应对 |
| --- | --- |
| `go test ./...` 含 DuckDB，耗时长 | 后台执行，`-timeout 900s`，轮询日志 |
| 已知基线失败 `TestNewLocalStorageAppUsesSystemDatabase` | 报告中标注「既有基线失败」，不计入本轮新缺陷，但列入观察项 |
| 首次登录强制改密导致 `run_all.sh` 登录失败 | 启动顺序：先跑 E2E 改密，再把新口令通过 `SIMPLEBASE_ADMIN_PASSWORD` 传给 `run_all.sh`；或两者使用不同隔离实例 |
| `11-backup` 需 `backup.enabled` | 启动时 `SIMPLEBASE_BACKUP_ENABLED=true` |
| 14 / 15 前置不满足 | SKIP 并注明 |
| `./build.sh` 耗时 | `block_until_ms` 300000，必要时后台 |
| 浏览器 console 噪音（SSE / 轮询） | 不用 `wait --load networkidle`；console error 只统计真实 error 级别 |

## 7. 不做的事

- 不修任何产品代码；发现缺陷只记录
- 不跑 `scripts/examples-verify/verify.sh` 双实例全流程、`run_agent.sh`、`llm-integration.sh`、`perfbench`、Docker（报告标 NOT RUN）
- 不提交、不改 `.gitignore` / `package.json` / `go.mod`
