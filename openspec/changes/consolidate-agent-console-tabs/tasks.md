# Tasks

## 1. 云助手六页签与路由收敛

- [x] 1.1 `ui/src/components/agent/AgentConsoleTabs.vue` 扩展为六个页签，顺序固定：协作群（`workspace`）、助手（`fleet`）、审批队列（`approvals`）、模型（`models`）、MCP（`mcp`）、Trace 日志（`traces`）；选中态按路由名 + `query.tab` 推导，切换走 `router.push`；单测断言顺序、选中态与跳转
- [x] 1.2 `ui/src/pages/AgentFleet.vue` 按 `route.query.tab` 渲染助手 / 审批队列 / 模型 / MCP / Trace 日志面板（复用 `ApprovalsPanel` / `ModelDefaultsPanel` / `McpServersPanel` / `ModelTraceList` + `TraceDetailModal`），`tab` 缺省为助手；补单测覆盖每个页签渲染对应面板
- [x] 1.3 `ui/src/router/index.ts`：删除 `models` 路由记录与 `pages/ModelSettings.vue`；`/console/models`、`/console/approvals`、`/console/traces` 与 `?settings=models` 重定向到 `agents?tab=models|approvals|traces`；同步 `ui/tests/router.test.ts` 与删除 `ModelSettings.test.ts`
- [x] 1.4 侧栏去除模型入口：`NavMenu.vue` 的 `GROUP_DEFS.workspace` 去掉 `models`，清理 `nav-icons.ts`、`locales` 中不再使用的 `nav.models`；更新 `NavMenu` 相关测试与 E2E 导航/模型页签用例
- [x] 1.5 i18n：新增 / 调整页签文案（协作群、助手、审批队列、模型、MCP、Trace 日志）中英同步；`AgentConsolePage` / 整屏高度与 `11-mobile-workspace.sh` 选择器确认兼容
- [x] 1.6 文档与注释同步：`docs/ops/acp-runtime.md`、`docs/workbench/agent-e2e.md`、`DefaultLayout.vue` / `SettingsModal.vue` / `stores/auth.ts` 里指向 `/console/models` 的注释改为云助手页签

## 2. 助手页签头部单行排布

- [x] 2.1 `AgentFleet.vue` 顶部改为一行 `flex flex-wrap items-center gap-3`：副标题说明文字、统计窗口 `Select`、新建助手按钮紧邻排列，去掉 `ms-auto` 与撑开间距；`AgentConsolePage` 在助手页签不再传入 `subtitle`
- [x] 2.2 单测断言说明文字 / 窗口下拉 / 新建按钮同属一行容器且无 `ms-auto`；375px 下自然折行；`agent-fleet-page.test.ts` 回归通过

## 3. 助手名称通用映射表

- [x] 3.1 `ui/src/utils/agent-names.ts` 统一导出 `AGENT_NAME_MAPPING`、`BUILTIN_SEED_NAMES`、`isSeedName`、`displayAgentName`、`agentDisplayName` 与 `defaultAgentName(module, locale)`；单测锁定映射与后端 `internal/systemdb/agent_seed.go` 种子名逐字一致
- [x] 3.2 替换所有消费方：`useAgentDirectory`、`useAgentFleet.rows`、`AgentRuns.vue`、`AgentRunView.vue`、`AgentDetail.vue`、`CronJobs.vue`、`AgentRuntimeCard.vue`、`AgentFleet.vue` 卡片 / 列表；`AgentBuilderModal` 与 `AgentGroupMembersModal` 的默认名改走 `defaultAgentName`
- [x] 3.3 补单测：同一助手在协作群成员、助手卡片、新建向导、运行监控中显示同一本地化名称；改名后保留用户名称；切换语言同步变化

## 4. 助手卡片精简与前后端清理

- [x] 4.1 `AgentCard.vue` 只保留身份 / 执行内核 / 就绪停用标签、描述与运行 / 设置按钮；删除占比进度条、活跃 / 运行计数、`toPercent` 引用；`AgentFleet.vue` 列表视图删除占比展示；更新 `agent-acp-view.test.ts`、`agent-fleet-page.test.ts`
- [x] 4.2 `useAgentFleet.ts` 精简 `FleetAgentRow`，删除轮询与 insights 合并中无消费字段的逻辑；`AgentStatTiles.vue` 同步移除不再消费的明细字段；更新 `agent-fleet-contract.test.ts`、`agent-acp-composables.test.ts`
- [x] 4.3 `AgentRuntimeCard.vue` 与 `AgentsSpendCard.vue` 改用轻量 `SpendAgentRow`（`agentId` / `name` / `totalTokens` / `share`），不再依赖 `FleetAgentRow` 与 `queue`；更新 `agent-capabilities-tabs.test.ts`
- [x] 4.4 前端契约同步：`services/types/agent.ts` 精简 `AgentInsight` / `AgentInsights`，`converters/agent.ts` 与 `ui/src/test/api-mock/agent.ts`、`agent-acp-contract.test.ts` 同步；清理不再引用的 `pages.agentFleet.*` 文案（中英两树）
- [x] 4.5 后端精简：`internal/agentrun/ports.go` 的 `AgentInsight` 只留标识 / 名称 / 模块 / 身份 / 内核 / `TotalTokens`，`FleetInsights` 去掉 `Queue`，`RunStore` 去掉 `ListActiveAgentRuns`；`fleet.go` 去掉 `ListActiveAgentRuns` 与 `activeCountByAgent`；`agent_dto.go` 与 `fleet_handler.go` 同步精简；更新 `route_docs.json` 描述并新增 `TestAgentInsightsPrunedSchema`
- [x] 4.6 `ui/AGENTS.md` 更新页签顺序、单行页头、名称映射表与助手卡片展示约定

## 5. 验证

- [x] 5.1 `cd ui && yarn lint && yarn typecheck && yarn test && yarn build` 全通过（192 文件 / 1943 用例，Branches 90.25%）
- [x] 5.2 `CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... && CGO_ENABLED=1 go test -race ./internal/agentrun/ ./internal/api/ ./internal/api/agenthttp/ ./internal/app/`（含 `TestArchitectureGate`、`TestKernelResidueFiles`、`route_docs_test.go`、`TestAgentInsightsPrunedSchema`）通过
- [x] 5.3 `openspec validate consolidate-agent-console-tabs --strict` 通过
- [ ] 5.4 手工/浏览器回归：六页签顺序与深链、旧路径重定向、侧栏无模型项、助手页签头部单行与窄屏折行、名称跨页一致、卡片无进度条 / 计数（需启动服务后运行 E2E）
