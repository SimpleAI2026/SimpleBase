# Proposal

## Why

当前 `gocloudagent` 在进程内用 `cloudwego/eino/adk` 自建 ReAct 循环与工具调度，前端 `/console/agents` 只有「标签分组 + 单会话聊天」一种形态，缺少 Agent 集群总览、跨助手运行监控、单助手多维详情与运行内省视图。

参考 `thirdparty/kora`（Go 控制面 + Next.js 控制台）的 `acp-agent-harness-protocol` 演进：Kora 用**单一 ACP 客户端 + Profile 抽象**驱动 `codex-acp`，把三套解析器收敛成一套，并用「集群门户 → 单 Agent 详情 → 全局运行流 → 三栏运行工作台」重做控制台。SimpleBase 要在**不引入 K8s / sidecar / 微服务拆分**的前提下移植这套形态，必须解决三个本仓库特有的约束：

1. **模型凭据只有一处事实来源**：项目的 `base_url` / `api_key` / `default_model` 存在 `sys_llm_settings`，由 `/console/models` 页维护。ACP 运行时 MUST 复用同一行，不另建模型配置。
2. **Codex 只讲 Responses API**（`wire_api = "chat"` 已被上游移除），而项目里可能配置 chat-only 供应商（DeepSeek / GLM / Kimi 等）。因此「直连项目模型」与「经宿主翻译」必须按供应商能力分流，不能一刀切。
3. **SimpleBase 有 Kora 没有的东西**：协作群 DAG、整份 Plan 确认、人工待办、行内工具确认、`writable=false` 只读助手、内置 MCP 与云沙盒。这些安全与协作语义不能因换执行内核而丢。

## What Changes

**A. 执行内核：`gocloudagent` 收敛为 ACP 封装 + Codex 控制器**

- 新增 `gocloudagent/acp`：标准库实现的 JSON-RPC 2.0 over stdio 客户端（零新增依赖），含 10 MiB / 32 MiB 输出行过滤（截断超大工具输出、重写 `subagent_update`）、进程组托管与整组回收、`initialize` / `session/new` / `session/load` / `session/resume` / `session/prompt` / `session/cancel` / `session/set_config_option`，以及 `Profile` 插件接口（首期只实现 `codexProfile`）。
- 重构 `gocloudagent/cloudagent`：保留 `Runtime` / `RunRequest` / `RunResult` / `Event` / `ConfirmationWaiter` / 空闲+硬上限计时等**类型与签名**（供宿主一次性集中升级），删除整个 `eino/adk` 执行循环与 Eino 工具包装，不保留旧循环分支；新增 `parent_call_id`（子代理嵌套）、`diffs`（文件变更块）与 `guardrail_warning`。
- 新增运行护栏（连续重复调用告警/暂停），`group` / `plan` 与执行内核解耦：`plan` 工具改为纯 schema + handler，经宿主 MCP 暴露；`group` 状态机保持纯 Go。

**B. 模型出口：直接使用 `/console/models` 的项目 API 与 Key**

- 每次 run 从 `sys_llm_settings` 读取 `default_provider` / `base_url` / `api_key` / `default_model`，写入该轮隔离的 `CODEX_HOME/config.toml`（`model_providers.<name>.base_url` + `env_key`），密钥只进子进程环境变量，不进命令行参数、不落盘明文、不进日志/审计/错误文案。
- 两种模式，`agent.acp.llm_mode = auto|direct|gateway`，默认 `auto`：
  - `direct`：供应商原生支持 Responses API（OpenAI / Azure OpenAI / 兼容网关）→ Codex 直连供应商，**用项目自己的 base_url 与 key**；
  - `gateway`：供应商只有 Chat Completions（DeepSeek / GLM / Kimi 等）→ 走宿主 `POST /v1/projects/:pid/v1/responses`（同一个项目 key，由 SimpleBase 做 Responses→Chat 翻译），并放宽该端点对 Codex 无害字段（`store` / `metadata` / `include` / `prompt_cache_key` / `parallel_tool_calls` / `reasoning`）的拒绝。
- 用量与配额：直连模式下 `llmgateway` 不再记账，改为从 ACP `usage_update` / prompt response 取 token，run 收尾写入 `sys_agent_runs` 并调用 `usage.Service.RecordLLM`；配额仍在 run 创建前检查。`sys_llm_traces` 直连模式写一条只含模型/耗时/token 的合成 trace（无正文）。

**C. 宿主桥接：MCP 化 + 双层 fail-closed + 隔离**

- 删除「stdio MCP bridge / 新二进制」设想，改为纯 HTTP：
  - 项目内置 MCP `/v1/projects/:pid/mcp` 作为 Streamable HTTP Server 注入 `session/new.mcpServers`；
  - 新增 **run 级 MCP** `/v1/projects/:pid/agent-runs/:runID/mcp`，承载 `simplebase` CLI、只读数据查询、沙盒与 `plan`/`explore`/`reflect`，Bearer=run 委托令牌，run 结束即 404；
  - 外部已启用 MCP 原样透传（SSRF 守卫不变）。
- `session/request_permission` 桥接 `ConfirmHub`：交互模式阻塞等待前端确认，`Headless`（cron/触发）直接拒绝；宿主 MCP 执行端再按 `writable` / `CommandPolicy` / `MCPPolicy` 二次拦截。
- 每轮独立临时工作区与 `CODEX_HOME`；`shell_isolation` 开启时用 `gosandbox/host` 包裹 `codex-acp`；子进程环境白名单重建（剥离 `SIMPLEBASE_*` 与 S3/API 密钥，只留 `CODEX_HOME`、模型凭据、run 令牌）。

**D. 身份、并发与可观测**

- 助手新增身份模式 `autonomous`（自主授权）/ `delegated`（取助手权限 ∩ 发起人实时权限，fail-closed），以及每助手并发上限与排队（进程内调度 + 现成 `queued` 状态，重启由 `Converge` 收敛）。
- 新增项目级集群统计与全局运行查询接口，支撑前端门户、监控流与详情页。

**E. 前端：参考 Kora 重建云助手集群控制台（Vue 3 + Tailwind v4 + reka-ui）**

- `/console/agents` 改为**集群门户**（4 指标卡 + 开销分布 + 卡片/列表切换 + 身份筛选 + Running Now + 5 步创建向导 + 一键进工作台/协作群）。
- 新增 `/console/agents/:agentID`（概览 / 运行记录 / 触发与定时 / 权限与护栏四页签 + 配置向导弹窗）、`/console/runs`（全局运行流，状态/来源筛选 + 防抖搜索）。
- 现有三栏会话能力迁到 `/console/threads`（协作群与会话导航）与 `/console/agents/:agentID/runs/:runID`（单 run 观测），拆分为 `AgentWorkspace.vue` + `AgentRunView.vue`，复用 `AgentConfirmCard` / `AgentPlanCard` / `PlanConfirmDialog` / `AgentHumanTaskCard`；`AgentToolCard` 升级支持子代理嵌套与 diff 块。
- `/console/models` 增补「Codex 运行出口」（直连 / 经本实例翻译）只读提示，作为模型凭据唯一入口。

**F. 升级策略：一次性替换，不做向后兼容**

- **不保留旧执行引擎**：删除 Eino 运行循环、`agentcore/model*`、Eino 工具包装与相关依赖；`agent.acp.enabled=false` 只表示「本实例未启用 ACP 运行时」，此时发起 run 直接返回 `acp_unavailable`，**不回落到任何旧实现**。
- **不保留历史兼容**：实例按 `reset` 全量重建（无版本化迁移、无数据回填、无「历史运行（Eino）」展示分支）；SSE 契约随本次升级到 **v4**，前后端同版本发布，不承诺旧 v3 客户端可读。
- **依赖清理**：`gocloudagent/go.mod` 与根 `go.mod` 中的 `cloudwego/eino`、`eino-contrib/jsonschema`（以及仅为其服务的间接依赖）全部移除，`go mod tidy` 后确认全仓零引用。

## Capabilities

### New Capabilities

- （无）

### Modified Capabilities

- `agent-collaboration`：执行内核迁移为 ACP + Codex；模型凭据取自项目 `/console/models`；运行护栏、子代理嵌套事件、双身份模式、并发排队与集群统计。
- `llm-gateway`：Responses 兼容子集放宽 Codex 无害字段；新增「项目模型凭据复用为 Codex 直连出口」与 ACP 用量记账口径。
- `console-ui`：云助手从单一聊天工作台升级为「集群门户 + 运行监控 + 单助手详情 + 三栏运行/协作工作台」，并与模型设置页联动。
- `platform-architecture`：`gocloudagent` 边界收敛为 ACP SDK + Profile + 框架无关编排；停机回收外部子进程。

## Impact

- **后端**：`gocloudagent/{acp/*,cloudagent/*,cli/*,group/*,plan/*,go.mod}`；`internal/agentbridge/{runtime_provider,mcp,store,principal,skilltool,tools,tools_sandbox,errors,cron_agent,prompt}.go`；`internal/agentrun/{service,run,turn,plan_tools,group_runner,group_engine,ports}.go`；`internal/systemdb/{schema,agents,agent_runs,llm}.go`；`internal/api/{routes_agent,route_docs.json,agenthttp/*,mcp_builtin*,llmhttp/oai_responses.go}`；`internal/config/*` 与 `config.example.yaml`；`internal/app/{assemble_agent,app,arch_gate_test}.go`；`Dockerfile`、`build.sh`、`scripts/*`、`bench/agent/*`。
- **前端**：`router/index.ts`、`components/{NavMenu,nav-icons}`、`pages/{AgentFleet,AgentDetail,AgentRuns,AgentWorkspace,AgentRunView,ModelSettings}.vue`、`components/agent/*`、`composables/*`、`services/{types,converters,http-api}/agent.ts`、`locales/{zh-CN,en-US}.ts`、`tests/*`。
- **数据**：`sys_cloud_agents` +3 列（`identity_mode`、`guardrails_json`、`framework`），`sys_agent_runs` +3 列（`source`、`cached_tokens`、`model`）。系统库为最终态建表、无版本化迁移，**升级即 `reset` 全量重建，不迁移、不回填历史**。
- **不再承诺的兼容性**：SSE 帧契约（升级为 v4，允许破坏性字段调整）、旧 run / 旧会话可读性、旧前端可连接性。**保留**：公开 `/v1` 路由路径与错误信封、系统库只读、单项目单库、`writeGate` 与权限守卫、`/llm` / `/settings` / `/console` 重定向（零成本的导航兼容）。
- **安全口径变化（需显式评审）**：项目模型 `api_key` 首次进入 Agent 子进程环境变量（此前 `agentbridge` 注释注明「API Key / BaseURL 不出宿主」）。约束改为「只进子进程 env，永不进 argv / 磁盘明文 / 日志 / 审计 / 错误文案」，由测试锁定；`llm_mode=gateway` 是供应商能力分流，**不是旧路径回退**。
