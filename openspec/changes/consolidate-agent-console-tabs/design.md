# Design

## Context

现状（2026-12-17）：

| 入口 | 路由 | 现状 |
| --- | --- | --- |
| 云助手集群 / 协作群 | `/console/agents`、`/console/threads` | 导航型胶囊页签只有 2 个：云助手、协作群；共用 `AgentConsolePage` 外壳，页签行高度合并进 `--agent-tabs-offset` |
| 模型设置 | `/console/models`（`pages/ModelSettings.vue`） | 侧栏独立项 `models`；页内 `SbTabsPanel` 四个页签：模型 / MCP / 审批队列 / Trace；`/console/approvals`、`/console/traces` 重定向到 `?tab=` |
| 助手卡片 | `components/agent/fleet/AgentCard.vue` | 4 个 Badge + 描述 + token 占比进度条 + 活跃 / 运行计数 + 运行 / 设置按钮 |
| 群体数据 | `composables/useAgentFleet.ts` | 合并 `GET /agents/insights` 与 `GET /agents`，含 10s 轮询与 share 计算 |
| 命名 | `utils/agent-names.ts` | `displayAgentName` 只处理「等于种子名的内置助手」；`AgentFleet` / `useAgentFleet` / 后端 insights 直接使用原始 `name`，与协作群使用的本地化显示名不一致 |
| 概览接口 | `internal/agentrun/fleet.go` `FleetInsights` | 同时服务集群页与大盘 `AgentRuntimeCard`：包含按助手的 runs / active / token 明细 / 均耗时与冗余 `queue` |

用户明确本次不做兼容：旧入口、旧组件与不再被消费的字段一律移除，不保留转发层与兼容字段。

## Goals / Non-Goals

**Goals**

- 六个胶囊页签收敛到云助手外壳：协作群、助手、审批队列、模型、MCP、Trace 日志；侧栏不再有「模型」。
- 助手页签头部说明 / 统计窗口 / 新建助手单行紧邻排布。
- 一份跨页面统一的助手名称解析，新建助手默认名也从同一映射表取。
- 助手卡片只保留标签、描述与运行 / 设置按钮；占比 / 活跃 / 运行的前后端逻辑清理干净。
- 旧路由文档、i18n、测试与 `route_docs.json` 与新契约一致。

**Non-Goals**

- 不改任何公开 API 路径、鉴权、错误形状、SSE 帧格式与系统库表结构。
- 不改协作群内部的群 / 会话 / 消息数据结构与工作台三栏布局。
- 不改监控大盘 `AgentRuntimeCard` 的展示内容（仍使用同一概览接口）；不删 `AgentStatTiles` 顶部指标卡与身份筛选。
- 不改全局设置弹窗（`connection` / `storage` / `backups`）与 `SettingsTab` 类型。

## Decisions

### D1 页签 = 路由驱动的导航型胶囊（扩展现有 `AgentConsoleTabs`）

- `AgentConsoleTabs` 扩展为 6 项，value 依次为 `workspace`、`fleet`、`approvals`、`models`、`mcp`、`traces`。
- 选中态推导：路由名属于协作群（`agent-threads` / `agent-thread`）→ `workspace`；路由名 `agents` 且 `query.tab` 命中四设置页签 → 对应项；否则 → `fleet`。
- 切换：`workspace` → `router.push('/console/threads')`；其余 → `router.push({ name: 'agents', query: tab === 'fleet' ? {} : { tab } })`。删除 `pages/ModelSettings.vue` 与 `models` 路由记录。
- 内容：新建 `components/agent/AgentConsoleAssistant.vue` 或直接由 `AgentFleet.vue` 按 `route.query.tab` 分支渲染：`fleet` 渲染助手网格 / 列表，`approvals` / `models` / `mcp` / `traces` 渲染既有 `ApprovalsPanel` / `ModelDefaultsPanel` / `McpServersPanel` / `ModelTraceList` + `TraceDetailModal`。`AgentWorkspace` 保持整屏布局，仅页签行变成 6 项（可折行，`--agent-tabs-offset` 按实际高度核对）。
- 旧路径 redirect：`/console/models` → `{ name: 'agents', query: { tab: 'models' } }`；`/console/approvals` → `tab=approvals`；`/console/traces` → `tab=traces`；`/?settings=models` 与 `/console/settings?settings=models` 同样落到 `agents?tab=models`。`legacyConsolePaths` 的去留：删除 `'models'`，保留 `approvals` / `traces` 作为兼容重定向（不需要兼容可同时删除，实施时统一删除，仅保留 `/console/agents?tab=` 深链）。
- 理由：沿用既有导航型页签与整屏高度约定，不把工作台塞进 `TabsContent`（reka 会同时挂载两份）。备选（弃）：`SbTabsPanel` 承载全部 6 个页签——协作群是整屏路由，两页同时挂载会破坏 `100svh` 高度与状态。

### D2 助手页签头部单行

`AgentFleet.vue` 顶部由 `flex flex-wrap items-center gap-3` 一行组成：左侧副标题段落（`text-sm text-muted-foreground`），紧跟统计窗口 `Select`，再跟 `新建助手` 按钮；去掉 `ms-auto` 与「继续上次会话」单独一行的外层撑开。`AgentConsolePage` 的 `subtitle` prop 在助手页签下不再传入（副标题移到页头行内），协作群页保持现状。窄屏 `flex-wrap` 自然折行。

### D3 通用助手名称映射表

- 在 `ui/src/utils/agent-names.ts` 维护唯一映射：`AGENT_BUILTIN_NAME_KEY`（builtin_key / module → i18n key）与 `displayAgentName`、`isSeedName` 共用同一份种子名表 `BUILTIN_SEED_NAMES`（与后端 `internal/systemdb/agent_seed.go` 逐字对齐）。
- 新增 `agentDisplayName(agent: { name; builtin_key?; module? }, locale)`：有 `builtin_key` 且名称为种子名或空 → 取映射表本地化名；否则保留 `name`。新增 `defaultAgentName(module, locale)`：新建助手未填名称时按模块取映射表默认名。
- 消费方统一替换：`useAgentDirectory`（协作群）、`useAgentFleet.rows`、`AgentRuns.vue` 的 `agentName()`、`AgentRunView.vue`、`ModelTraceList` 若展示 agent 名、`AgentBuilderModal` 与 `AgentGroupMembersModal`（`pickModule` 默认名改走 `defaultAgentName`）。`useAgentDirectory` 改为调用 `agentDisplayName`，删除各自重复逻辑。
- 后端 `FleetInsights` 的 `AgentInsight.Name` 保留原始名称（与 `/agents` 一致），前端展示一律经映射表，不在后端做本地化。备选（弃）：在 hooks 层后处理—`AgentFleet` 若仍直接用原始 `name` 就会再次分叉。

### D4 助手卡片精简与前后端清理

- `AgentCard.vue`：Badge 只保留身份（自主 / 委托）、执行内核（`codex-acp`）、就绪 / 停用；正文只留描述（`line-clamp-2`，无描述不渲染占位）；Footer 只留「运行」「设置」。删除占比进度条、`active` / `runs` 文案与 `toPercent` 引用。
- 列表视图（`AgentFleet.vue`）同步删除占比展示。
- `useAgentFleet.ts`：`FleetAgentRow` 删除 `runs` / `active` / `promptTokens` / `completionTokens` / `cachedTokens` / `totalTokens` / `avgDurationMs` / `share`，`rows` 直接由 `api.agents.list` 映射（经 `agentDisplayName`）；删除 `startPolling` / `stopPolling` / `refresh` / `FLEET_POLL_MS`、`insights` 合并逻辑；`insights` 仅保留给 `AgentStatTiles` 所需聚合（`stats` / `tokens` / `agentCount` / `successRate`），`A` 切项目 / 切窗口的 seq 防串保留。
- `components/dashboard/AgentRuntimeCard.vue`：自行定义轻量行形状（`agentId` / `name`（经 `agentDisplayName`）/ `totalTokens` / `share`），不再复用 `FleetAgentRow`；不再读 `queue`。
- 后端 `internal/agentrun/ports.go`：`AgentInsight` 删 `Runs` / `Active` / `PromptTokens` / `CompletionTokens` / `CachedTokens` / `ReasoningTokens` / `AvgDurationMS`，新增 `TotalTokens`；`FleetInsights` 删 `Queue`。
- `internal/agentrun/fleet.go` `FleetInsights`：去掉 `ListActiveAgentRuns` 与 `activeCountByAgent`；`usageRows := AgentRunUsageByAgent` 仍用于汇总 `out.Tokens` 与每助手 `TotalTokens = PromptTokens + CompletionTokens`（大盘消耗分布需要）。`AgentOverview` 复用 `AgentRunUsageByAgent` 的明细不变。
- `internal/api/agenthttp/agent_dto.go`：`agentInsightDTO` 只留 `agent_id`、`name`、`module`、`identity_mode`、`framework`、`total_tokens`；`fleet_handler.go` `AgentInsights` 去掉 `queue` 组装与响应键。同步 `route_docs.json` 描述。
- 前端 `services/types/agent.ts`：`AgentInsight` / `AgentInsights` 同步精简（删 `queue` 与明细字段，保留 `totalTokens`）；`converters/agent.ts` `toAgentInsight` / `toAgentInsights` 同步；`api-mock` 里的 insights 桩同步。
- i18n 清理：删除 `pages.agentFleet.share` / `active` / `runs` / `spend*` 中不再被引用的 key（`spendTitle` 等被 `AgentsSpendCard` 使用则保留），中英两树同步；`nav.models` 与 `pages.models.subtitle` / `tab*` 若仍被新页签使用则保留，未用到的删除。

### D5 不做兼容

不在旧路由保留 `pages/ModelSettings.vue` 组件；`/console/models`、`/console/approvals`、`/console/traces` 与 `?settings=models` 只做重定向到 `agents?tab=`；`NavMenu` 的 `GROUP_DEFS.workspace` 去掉 `models`，`nav-icons` / `nav.models` 文案同步清理；`DefaultLayout`、`SettingsModal`、`stores/auth.ts` 里引用 `/console/models` 的注释与文档（`docs/ops/acp-runtime.md`、`docs/workbench/agent-e2e.md`）同步改指向云助手页签。

## Risks / Trade-offs

- [协作群整屏高度] 页签从 2 项变 6 项，窄屏会折行 → `AgentConsolePage` 的 `--agent-tabs-offset` 按实际行高核算，E2E `11-mobile-workspace.sh` 同步更新选择器与高度断言。
- [大盘依赖概览接口] 精简 `AgentInsight` 后若漏改 `AgentRuntimeCard` 会白屏 → 先改前端类型与组件再改后端，前后端单测同批更新；`AgentRuntimeCard` 继续用 `totalTokens`。
- [名称映射漂移] 前端 `BUILTIN_SEED_NAMES` 与后端 `agent_seed.go` 需逐字一致 → 增补单测锁定映射表与种子表一致，并补 `agentDisplayName` 用例。
- [旧深链失效] 删除 `/console/models` 路由记录后，书签进入 `agents?tab=models` 仍可用；`route_docs.json` 只增改描述，不增删路由。

## Migration Plan

1. 前端先落路由、页签与页面分支（D1/D2），删除 `ModelSettings.vue` 与侧栏 `models`。
2. 落名称映射表（D3）并替换所有消费方。
3. 精简卡片与 `useAgentFleet`（D4），同步前端类型 / 转换 / mock 与 i18n。
4. 精简后端 `FleetInsights` / DTO / `route_docs.json`，补 Go 测试。
5. 更新单测、E2E 与 `ui/AGENTS.md` 约定，跑全量门禁。
