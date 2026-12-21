# Tasks

## 1. 云助手胶囊页签

- [x] 1.1 新增 `ui/src/components/agent/AgentConsoleTabs.vue`（导航型 `Tabs` + `TabsList` + `TabsTrigger`，胶囊变体，按当前路由名推导选中态，切换走 `router.push`）
- [x] 1.2 `pages/AgentFleet.vue` 与 `pages/AgentWorkspace.vue` 顶部接入页签；工作台对话卡高度扣除页签行（3.25rem），窄屏摘要条分支同步叠加
- [x] 1.3 i18n：`pages.agents.tabFleet` / `tabWorkspace` 中英同步；`ui/AGENTS.md` 补「导航型页签」与高度常量约定
- [x] 1.4 单测：页签渲染与选中态、点击切换路由、深链直达；确认详情页与单 run 页不渲染页签

## 2. 监控大盘 Agent 运行监控卡

- [x] 2.1 从 `AgentStatTiles.vue` 抽出 `AgentRunStatusBar.vue`（props：`stats`、`period`），原组件改为引用，视觉与现有测试不变
- [x] 2.2 新增 `components/dashboard/AgentRuntimeCard.vue`：窗口选择 + 状态分段条 + `AgentsSpendCard` + 空态；数据取 `api.agents.insights`
- [x] 2.3 `pages/Dashboard.vue` 插入该卡（请求趋势之后、资源汇总之前）；`pages/AgentFleet.vue` 移除状态分段条与消耗分布
- [x] 2.4 单测：大盘渲染卡片与空态、窗口切换重拉、集群页不再出现这两块

## 3. 运行引擎可用性

- [x] 3.1 `agentrun.Config` 增加 `ACPEnabled`；`Capabilities()` 组合出 `ACPEnabled` / `ACPDetail`，并在注入执行器时视为可用；`internal/app/assemble_agent.go` 传入配置值
- [x] 3.2 `agenthttp` 能力 DTO 增加 `acp_enabled` / `acp_detail`，`acp_ready` 语义改为「可发起运行」；补 handler 用例覆盖未启用、内核缺失、执行器注入三种组合
- [x] 3.3 前端 `agent-view.ts` 的 `CapabilityFlags` 增加 `acpEnabled` / `acpDetail`；新增 `useAgentCapabilities`（`unknown` / `ready` / `blocked` + `reload`）
- [x] 3.4 四页接入：`AgentFleet`、`AgentWorkspace`、`AgentDetail`、`AgentRunView`；`useAgentDetail` 改为委托；`unknown` 显示可重试提示且不禁用发送
- [x] 3.5 i18n：`components.agentRun.engineStatusUnknown` / `engineStatusRetry` 与按 `acp_detail` 区分的提示句中英同步

## 4. 下拉哨兵与回归

- [x] 4.1 确认 `AgentRuns.vue`、`AgentRunsTab.vue` 的 `__all__` 映射与 `AgentDetail.vue` 的 `state` 透传；补「状态筛选全部」「来源筛选全部」两条回归用例
- [x] 4.2 `ui/AGENTS.md` 补筛选下拉哨兵约定（禁止空串 `SelectItem`）

## 5. 验证

- [x] 5.1 `openspec validate refine-agent-console-tabs-and-runtime-monitor --strict`
- [x] 5.2 `CGO_ENABLED=1 go build ./internal/... ./cmd/... && go vet ./internal/...`；`go test ./internal/agentrun ./internal/api/agenthttp ./internal/app -run 'Capabilit|ArchitectureGate|KernelResidue'`
- [x] 5.3 `cd ui && yarn typecheck && yarn test`；必要时 `yarn build`
- [x] 5.4 手动回归：两张页签切换与深链、375px 工作台输入框可见、大盘卡片空态与有数据态、断网后能力提示可重试
  > 该手工回归已由 `fix-cloud-agent-console-integration` 任务 7.9 接管。
  > 2026-12-15 接管完成：用浏览器 E2E（含 375/1280 视口、能力三态、unknown 重试、深链与旧入口重定向、大盘卡片）与 `AgentRuntimeCard` 组件测试完成等价回归，见 `fix-cloud-agent-console-integration` 的 tasks.md 实施记录。

## 实施记录

- 3.1–3.5、1.1–1.4、2.1–2.4、4.1–4.2 已实施；`ace-enabled` 语义按 design D2 落地为 `acp_enabled` / `acp_ready` / `acp_detail`。
- 5.2 已运行：`go build` + `go vet` 全量；`go test ./internal/agentrun ./internal/api/agenthttp ./internal/app`（含架构门禁与内核文件锁）通过。
- 5.3 已运行：`yarn typecheck`、`yarn test`（1878 项，覆盖率 statements 96.74% / functions 90.29%）、`yarn build` 通过。
- 5.4 已由 `fix-cloud-agent-console-integration` 的 E2E 与组件测试等价覆盖；本机浏览器可用性、独立 headless Chrome 与临时 HOME 的详细执行记录见该变更。
