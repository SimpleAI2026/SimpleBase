# Proposal

## Why

云助手的两个入口（集群门户 `/console/agents` 与协作群工作台 `/console/threads`）是并列页面，切换要绕侧栏，与「模型」页的胶囊页签体验不一致；门户上的状态指标与消耗分布只服务少数场景，却把跨助手的运行观测割裂在云助手页里。同时「运行引擎不可用」会在引擎实际可用时误报：能力接口把「未启用 ACP」与「二进制缺失」混为一个 `acp_ready=false`，前端又把任意一次能力请求失败（401 / 404 / 网络抖动）当成 `acp_ready=false`，用户看到的是硬性阻断提示且没有恢复入口。运行监控页的筛选下拉还把空字符串当作「全部」选项，触发 reka-ui 的 `SelectItem` 断言并使整页渲染中断。

## What Changes

- 云助手集群与协作群改为同一页的两个胶囊页签（与 `/console/models` 一致），支持在两者间直接切换并保留各自路由深链。
- 把「运行状态分布」与「消耗分布」从云助手集群页迁到监控大盘，作为一张独立的「Agent 运行监控」大卡片；云助手页保留入口（实时队列随后由 `fix-cloud-agent-console-integration` 移除）。
- 修正「运行引擎不可用」的判定：
  - 能力探测区分「未启用 ACP 运行时」「ACP 二进制缺失」「执行器已注入」三种情况，不再互相冒充；
  - 前端区分「已知不可用」与「暂时无法确认」：请求失败不再渲染硬性「运行引擎不可用」，改为可重试的状态未知提示，且不因此禁用发送。
- 修复运行监控与助手详情筛选下拉使用空字符串 `value` 导致的渲染中断，统一使用既有 `__all__` 哨兵约定。
- 同步 i18n、`ui/AGENTS.md` 的页签与下拉约定，并补齐前端单测与后端能力探测用例。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `agent-collaboration`：明确运行引擎可用性探测的口径（配置开关、执行内核、注入执行器）与对外字段语义。
- `console-ui`：新增云助手页签导航、监控大盘的 Agent 运行监控卡、能力状态未知时的提示与重试，以及筛选下拉的哨兵值约定。

## Impact

影响 `internal/agentrun/service.go`、`internal/app/assemble_agent.go`、`internal/api/agenthttp/collab_handler.go`（新增诊断字段）、`ui/src/components/SbTabsPanel.vue`、`ui/src/pages/{AgentFleet,AgentWorkspace,AgentDetail,AgentRunView,Dashboard}.vue`、`ui/src/composables/`（能力探测收敛）、`ui/src/locales/{zh-CN,en-US}.ts`、`ui/AGENTS.md` 与相关测试；不改路由路径、不改既有错误码与 SSE 帧格式、不新增依赖。
