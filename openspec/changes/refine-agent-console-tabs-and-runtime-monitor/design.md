# Design

## 0. 现状与根因

### 0.1 页面结构

| 入口 | 路由 | 现状 |
| --- | --- | --- |
| 云助手集群 | `/console/agents`（`pages/AgentFleet.vue`） | 4 个指标卡 + 运行状态分段条 + 消耗分布 + 助手卡片/列表（实时队列随后由 `fix-cloud-agent-console-integration` 移除） |
| 协作群工作台 | `/console/threads`（`pages/AgentWorkspace.vue`） | 左栏群/会话 + 右栏对话，卡片高度用 `100svh - header - page-pad*2` 计算 |
| 监控大盘 | `/console`（`pages/Dashboard.vue`） | 4 张概览卡 + 请求趋势 + 资源汇总 |

两页并列，只能经侧栏或页内按钮跳转；`SbTabsPanel` 默认变体已是胶囊样式（`/console/models` 在用）。

### 0.2 「运行引擎不可用」的三处误报来源

| 位置 | 现状 | 问题 |
| --- | --- | --- |
| `internal/agentrun/service.go` `Capabilities()` | `ACPReady` 只取 `runtime.Capabilities()`，而后者只做 `exec.LookPath(command)` | 忽略 `agent.acp.enabled`，也忽略 `Runtime.Executor`（宿主注入执行器）。`enabled=false` 但装了 `codex-acp` → 报可用，发 run 却 `llm_not_configured`；注入了测试/进程内执行器但没装二进制 → 报不可用，实际能跑 |
| `internal/agenthttp/collab_handler.go` | `acp_ready` 单一布尔 | 把「未启用」「内核缺失」「执行器注入」压成一个值，前端无法区分，文案只能统一说「运行引擎不可用」 |
| 前端四页 `loadCapabilities` | `catch` 里写死 `{ acpReady: false }` | 401 / 404 / 网络抖动都被判成「引擎不可用」，`AgentWorkspace` 与 `AgentDetail` 因此禁用发送、`AgentFleet`/`AgentRunView` 因此弹阻断提示，且没有重试入口 |

结论：`acp_ready` 的语义需要「已确认可用 / 已确认不可用 / 未知」三态，后端要给出可用性的构成项，前端要停止在失败时臆断。

### 0.3 下拉崩溃

`SelectItem` 的 `value` 不能是空串（reka-ui 断言）。`pages/AgentRuns.vue` 的来源筛选与 `components/agent/detail/AgentRunsTab.vue` 的状态筛选此前用 `''` 表示「全部」，触发 `A SelectItem must have a value prop that is not an empty string`，整页组件更新中断。仓库既有约定是 `__all__` 哨兵（`pages/Logs.vue`、`pages/Sandboxes.vue`）。

## Goals / Non-Goals

**Goals**

- 两个云助手入口在同页胶囊页签下切换，且保留可分享深链与既有布局（工作台整屏高度不被破坏）。
- 监控大盘以一张独立卡片承载运行状态分布与消耗分布，数据口径与集群页一致。
- 能力探测语义可区分、失败可恢复；「运行引擎不可用」只在确证时出现。
- 下拉筛选统一哨兵约定，补回归用例。

**Non-Goals**

- 不合并路由、不改 `/console/agents`、`/console/threads`、`/console/agent-runs` 的路径与重定向。
- 不新增后端接口、不改 SSE 帧格式与既有错误码；能力接口只增字段。
- 不引入新的图表库或引导库；不把 `AgentStatTiles` 的 4 张指标卡搬去大盘。

## Decisions

### D1 页签用「导航型胶囊」而不是把两页塞进一个 Tabs 容器

方案 A（选）：新增 `components/agent/AgentConsoleTabs.vue`，只渲染 `Tabs` + `TabsList` + `TabsTrigger`（`variant` 沿用默认胶囊），不渲染 `TabsContent`；两页各自在 `PageContainer` 顶部放置它，选中变化时 `router.push` 到对应路由。选中态由当前路由名推导。

理由：工作台的高度计算依赖页面自身是整屏容器，套进 `TabsContent` 会多一层高度上下文且两页内容会同时挂载（reka 的 `TabsContent` 在切换时并存），既破坏布局也增加状态泄漏风险。导航型页签没有内容槽，天然规避。

方案 B（弃）：`SbTabsPanel` 的默认 slot 放 `<router-view>`。两个 `TabsContent` 会各渲染一个 `router-view`，切换期出现两份页面实例。
方案 C（弃）：`/console/threads` 重定向到 `/console/agents?tab=collab`。工作台是独立整屏页，查询参数无法承载它自己的 `thread` 深链语义，且侧栏高亮规则要重写。

高度：`AgentWorkspace` 的对话卡高度改为 `calc(100svh - var(--header-height) - var(--page-pad) - var(--page-pad) - 3.25rem)`（页签行 `h-8` = 2rem 加页面 `gap-4` / `sm:gap-5` 的间距上限），窄屏摘要条分支再在此基础上扣 `3.75rem`。该常量写在 `ui/AGENTS.md`，避免后续只改一边。

### D2 后端能力快照拆分「启用」「内核」「执行器」

`agentrun.Capabilities` 增加：

- `ACPEnabled bool`：配置里 `agent.acp.enabled`（装配时传入 `agentrun.Config`，不新增对 config 包的依赖——`agentrun` 仍只吃已归一的值）。
- `ACPDetail string`：不可用原因（`disabled` / `binary_not_found:<cmd>` / `executor_injected` / 空）。
- `ACPReady` 语义收紧为「现在能否发起 run」：`ACPEnabled || Executor 注入` 且（执行器注入或二进制可解析）。

`Runtime.Capabilities()` 保持「内核二进制是否可用」的原始语义不变（它只回答 LookPath），由 `agentrun.Service` 组合出最终判定；这样 `gocloudagent` 不感知宿主配置开关，也不新增导出。

能力响应新增字段（只增不改）：

```json
{ "acp_enabled": false, "acp_ready": false, "acp_detail": "disabled" }
```

`acp_ready` 的定义对外写明为「可发起运行」，`acp_detail` 只用于提示文案选择，不参与判定。

### D3 前端能力状态三态化

新增 `components/agent/capability.ts`（或扩展 `agent-view.ts`）：

```ts
type CapabilityState =
  | { kind: 'unknown'; error?: string }     // 尚未成功探测
  | { kind: 'ready'; caps: CapabilityFlags }
  | { kind: 'blocked'; caps: CapabilityFlags }
```

`capabilityFlags` 增加 `acpEnabled` / `acpDetail`；`engineUnavailable` 只在 `kind === 'blocked'` 时为真。`unknown` 时显示「运行状态未知」提示 + 重试按钮，不 `disabled` 发送（服务端仍会以 `acp_unavailable` / `llm_not_configured` 兜底）。

四页（`AgentFleet`、`AgentWorkspace`、`AgentDetail`、`AgentRunView`）共享一个 `useAgentCapabilities({ projectId })` composable：`state`、`reload()`、`blockedReason`。`AgentDetail` 现有的 `useAgentDetail.loadCapabilities` 改为委托它，避免再抄一份 catch。

### D4 监控大盘的 Agent 运行监控卡

- 从 `AgentStatTiles.vue` 抽出「运行状态分段条 + 图例 + 窗口脚注」为 `components/agent/fleet/AgentRunStatusBar.vue`（纯展示，props 为 `stats` 与 `period`）；`AgentStatTiles` 改为引用它，视觉不变。
- 新增 `components/dashboard/AgentRuntimeCard.vue`：`Card` + 标题/描述 + 窗口选择（7d/30d/90d，复用 `pages.agentFleet.period*` 文案）+ `AgentRunStatusBar` + `AgentsSpendCard`，数据来自 `api.agents.insights(projectId, period)`。
- `Dashboard.vue` 在请求趋势与资源汇总之间插入该卡；`AgentFleet.vue` 移除 `AgentStatTiles` 的分段条与 `AgentsSpendCard`，保留 4 张指标卡（`RunningNowCard` 随后由 `fix-cloud-agent-console-integration` 移除）。
- 空数据：`stats.total === 0` 时卡片内用 `SbEmptyState`，不显示全零分段条。

### D5 下拉哨兵

沿用 `__all__`：`AgentRuns` 的来源、`AgentRunsTab` 的状态已按此修复（本变更内确认并补测），`AgentDetail` 把 `state` 由 `state.value` 改为对象透传（`useLoadState` 返回普通对象）。新增 `ui/AGENTS.md` 条目：筛选下拉的「全部」一律哨兵 + 映射回空查询参数。

## Risks / Trade-offs

- [能力接口新增字段被旧前端忽略] → 字段只增不改，旧前端行为与现在一致；`acp_ready` 语义收紧后旧前端更少误报。
- [`ACPReady` 语义变化影响后端门禁] → 现有门禁只用 `LLMConfigured`（`StartDirectRun` / 群事件），本次不动门禁；只改快照字段，补 `Capabilities()` 单测覆盖四种组合。
- [工作台高度再扣一行导致窄屏输入框被挤出] → 高度常量与页签行同源，375px 回归由既有 `02-agents/11-mobile-workspace.sh` 覆盖；实现时同步跑该用例。
- [两页同时挂载页签行导致侧栏高亮抖动] → `NavMenu` 的 `PARENT_ROUTE` 已有 `agent-threads → agents`，页签不新增路由，高亮规则不变。
- [大盘多一次 insights 请求] → 只在监控大盘挂载时请求，窗口切换才重拉；不做轮询，避免与集群页的 10s 轮询叠加。
