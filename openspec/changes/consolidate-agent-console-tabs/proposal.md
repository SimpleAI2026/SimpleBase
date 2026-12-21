# Proposal

## Why

控制台工作台的信息架构仍分散在多个独立入口：模型设置页（模型 / MCP / 审批队列 / Trace 四个页签）独占一个侧栏项，云助手集群页与协作群工作台、运行监控又并列在侧栏，用户需要在多个入口间来回切换才能完成「配置模型 → 调整 MCP → 处理审批 → 查看 Trace → 管理助手」这一条完整链路。同时云助手集群页的助手卡片堆叠了占比进度条、活跃数、运行数等更新频率高但决策价值低的指标，标题区把说明文字、统计窗口与新建按钮拆成两行并左右撑开，卡片名称又与协作群使用的本地化显示名不一致（内置助手的种子名与各语言显示名混用），导致同一助手在集群卡片与协作群里显示成两个名字。

## What Changes

- **BREAKING** 将「模型 / MCP / 审批队列 / Trace」四个页签合并进云助手的胶囊页签，云助手页签顺序固定为：协作群、助手、审批队列、模型、MCP、Trace 日志。移除侧栏的「模型」入口与独立的模型设置页入口。
- **BREAKING** 路由收敛到云助手：`/console/agents` 作为云助手主路由（`?tab=` 承载助手 / 审批队列 / 模型 / MCP / Trace 日志），`/console/threads` 作为协作群页签；旧 `/console/models`、`/console/approvals`、`/console/traces` 与 `?settings=models` 统一重定向到云助手对应页签，不做旧路由兼容保留。
- 云助手「助手」页签头部把说明文字、统计窗口（日期）与「新建助手」放在同一行，紧凑排布，不再左右拉开间距。
- 定义一份前后端共用的助手名称映射表：内置助手（按种子名标识）在各语言下统一显示本地化名称，新建助手在未自定义名称时也按该映射表取默认名；协作群、集群卡片、运行监控、模型 Trace 等所有展示助手名的地方使用同一解析结果。
- 精简云助手助手卡片：只保留身份 / 执行内核 / 就绪状态等标签、描述信息与「运行」「设置」两个按钮；移除占比进度条、活跃数、运行数及列表视图里的占比展示，并激进清理不再被消费的前后端逻辑（每助手运行数 / 活跃数 / 均耗时 / 占比字段、`queue` 冗余字段、前端轮询合并与相关 i18n、组件、测试）。
- 不做向后兼容：删除 `pages/ModelSettings.vue`、侧栏 `nav.models`、相关兼容重定向实现与陈旧文案；现有单测 / E2E 与 `route_docs.json` 同步更新为新契约。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`：云助手胶囊页签扩展为六个页签并收敛路由、移除侧栏模型入口、助手页签头部单行排布、统一助手名称映射、助手卡片精简与相关交互清理。
- `agent-collaboration`：云助手集群概览接口（`GET /agents/insights`）移除不再需要的按助手占比 / 活跃 / 运行数 / 均耗时与冗余队列字段，只保留统计窗口内看板与指标卡仍需的聚合数据。

## Impact

- 前端：`ui/src/router/index.ts`、`ui/src/components/agent/{AgentConsoleTabs,AgentConsolePage}.vue`、`ui/src/components/agent/fleet/{AgentCard,AgentBuilderModal,AgentStatTiles}.vue`、`ui/src/components/agent/AgentGroupMembersModal.vue`、`ui/src/components/NavMenu.vue`、`ui/src/pages/{AgentFleet,ModelSettings}.vue`（后者删除）、`ui/src/composables/useAgentFleet.ts`、`ui/src/utils/agent-names.ts`、`ui/src/components/dashboard/AgentRuntimeCard.vue`、`ui/src/services/{types/agent.ts,converters/agent.ts,http-api/agent.ts}`、`ui/src/locales/{zh-CN,en-US}.ts`，以及 `ui/tests/`、`tests/e2e/cases/02-agents/11-mobile-workspace.sh`、`ui/AGENTS.md`。
- 后端：`internal/agentrun/{fleet.go,ports.go}`、`internal/api/agenthttp/{fleet_handler.go,agent_dto.go}`、`internal/api/route_docs.json` 及对应单测；不改 `internal/api/routes_agent.go` 的路径与鉴权、不改 SSE 帧格式、不改系统库表结构。
- 不新增第三方依赖，不改 `go.mod` / `package.json` / 构建配置与锁文件。
