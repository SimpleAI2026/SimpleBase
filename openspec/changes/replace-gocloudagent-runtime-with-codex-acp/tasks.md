# Tasks

> 说明：阶段 0 是数据前置（系统库最终态建表、无版本化迁移），未完成时后续阶段无法联调。阶段 2–5 为后端，阶段 6–8 为前端与交付，每阶段结束都必须跑该阶段的验证命令。

## 0. 数据与配置前置

- [x] 0.1 `internal/systemdb/schema.go`：`sys_cloud_agents` 增 `identity_mode`（默认 `autonomous`）、`guardrails_json`（默认 `{}`）、`framework`（默认 `codex-acp`）；`sys_agent_runs` 增 `source`（默认 `manual`）、`cached_tokens`（默认 0）、`model`（默认 `''`）
- [x] 0.2 `internal/systemdb/{agents.go,agent_runs.go}`：行类型、默认值回填、`guardrails_json` 编解码；新增过滤分页与窗口聚合查询（按助手成功率 / token / 耗时 / 来源）
- [x] 0.3 `internal/config/config_agent_types.go` 与 `config.example.yaml`：新增 `agent.acp`（`enabled`/`command`/`codex_path`/`llm_mode`/`handshake_timeout`/`close_grace`/`queue_timeout`/`sandbox_mode`/`max_concurrent_default`/`workspace_root`）与默认值函数、校验
- [x] 0.4 在 `openspec/changes/.../design.md` 已完成；补充实例 reset 操作说明到 `docs/`（升级须知）
- [x] 0.5 修复 `agent.acp` 的 YAML 映射遗漏：`internal/config/yaml.go` 的 `yamlAgent` 补 `ACP yamlACP`，`applyYAMLAgent` 落 10 个字段（此前 `config.yaml` 的 `agent.acp.*` 被静默忽略，`enabled: true` 不生效，控制台一直报「本实例未启用运行引擎」）；`internal/config/agent_config_test.go` 增 `TestAgentACPYAMLMapping` 锁住映射，`go test ./internal/config` 通过

## 1. `gocloudagent/acp`：ACP 封装与 Codex Profile

- [x] 1.1 `acp/conn.go`：JSON-RPC 2.0 双向分发（`id` 匹配、超时、通知按序、服务端反向请求同步回调、非阻塞 update 队列与 `queue_overflow`）
- [x] 1.2 `acp/linefilter.go`：10 MiB 透传 / ≤32 MiB 截断 `tool_call*` 文本 / 超限合成 `-32603`；`subagent_update` 重写为内部方法
- [x] 1.3 `acp/process.go`：`Setpgid` 派发、`Kill(-pid)` 整组回收、stderr 有界扫描并脱敏、`CODEX_HOME` / `CODEX_PATH` 注入
- [x] 1.4 `acp/runner.go`：`Start`（30s 握手）/`Prompt`/`Cancel`/`Close`/`SessionID`/`Resume`（`session/resume` 优先，回退 `session/load` 且回放期间抑制事件）
- [x] 1.5 `acp/profile_codex.go`：渲染 `config.toml`（`model_provider` / `base_url` / `env_key` / `model` / `approval_policy` / `sandbox_mode` / `[mcp_servers.*]` / `env_vars`）；声明 `subagents`；`ToolView` 还原 `commandExecution` / `fileChange` / `mcpToolCall` / `collabAgentToolCall`
- [x] 1.6 `acp/events.go`：`session/update` → 统一事件，含 `parent_call_id`、`diffs`、`usage` 累计
- [x] 1.7 `acp/guardrails.go`：重复调用指纹（工具名 + 规范化入参）、告警/暂停阈值、`guardrail_warning`
- [x] 1.8 测试：`acp_fake_agent_test.go`（脚本化 fake agent 覆盖握手/流式/权限/取消/退出）、行过滤用例、secret 不落日志用例、`testdata/acp` 回放夹具
- [x] 1.9 `(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race ./acp/...)`

## 2. `gocloudagent` 门面与编排解耦

- [x] 2.1 `cloudagent/runtime.go` 内部改调 `acp.Runner`；保留 `RunRequest`/`RunResult`/`Event`/`idleClock`/`ClaimThread` 契约
- [x] 2.2 `cloudagent/ports.go`：`RunPreparation` 增 `SecretEnv`、`ModelEnv`、`MCPServers`、`SandboxMode`、`GuardrailLimits`；删除 `Tools []tool.BaseTool`
- [x] 2.3 `cloudagent/run_types.go`：`Event` 增 `ParentCallID`/`Diffs`/`GuardrailKind`/`GuardrailCount`；`RunResult` 增 `CachedTokens`
- [x] 2.4 删除 `cloudagent/{mcptool,callgate,history,runtime_wrapup}.go` 与 `agentcore/{model,model_stream,stream}*.go`；保留 `Truncate`/`RedactSecrets`/`MarshalToolJSON`/`ErrorEnvelope` 等被复用的小工具
- [x] 2.5 `plan/tool.go`、`plan/planner.go`：去 Eino 依赖（`ToolSpec` + `Invoke(ctx,args)`；Planner 用最小 HTTP Chat 客户端）
- [x] 2.6 `group/*` 清理 Eino 类型引用（状态机不动）；`cli/*` 改走 `acp`（不保留旧循环）
- [x] 2.7 `gocloudagent/go.mod` 与根 `go.mod` 移除 `cloudwego/eino`、`eino-contrib/jsonschema` 及仅为其服务的间接依赖；`go mod tidy` 后 `grep -rn "cloudwego/eino" --include=*.go .` 为零
- [x] 2.8 `(cd gocloudagent && GOWORK=off go test -race ./...)` 与根模块 build 全量通过
- [x] 2.9 清理旧兼容分支：`agent.acp.enabled=false` 不再解释为「回退 Eino」；删除任何 `eino` 条件编译 / 构建标签；同步删除已无消费方的死配置：`agent.shell_isolation`（本机 shell 隔离改由 `agent.acp.sandbox_mode` 承担）、`llm.agent_tool_protocol` 与 `llm.agent_max_iterations`（进程内模型循环已移除，轮数与工具协议由 codex 决定），含 `config.example.yaml` / `examples/run_all.sh` / `docs/workbench/agent-e2e.md` 与 `internal/config` 测试。追加清理：`max_iterations` 结束原因与错误码在 ACP 运行时已不可能产生，`cloudagent.RunErrorCodeMaxIterations`、`agentrun` 的两处判定与前端 `iterationLimited` 全链路一并删除

## 3. 宿主桥接：模型端点、密钥契约、MCP 与策略

- [x] 3.1 `internal/agentbridge/modelendpoint.go`：`ResolveModelEndpoint` 读 `sys_llm_settings`，按 `llm_mode`（auto/direct/gateway）+ 供应商能力表返回 `{Mode, BaseURL, APIKey, Model, WireAPI}`
- [x] 3.2 `agentbridge/ports.go` + `store.go`：`SettingsReader` 扩展为项目 LLM 四项；注释改为「凭据只用于子进程 env，不回传 API、不落日志」
- [x] 3.3 `agentbridge/runtime_provider.go`：`Prepare` 产出 `SecretEnv`（`OPENAI_API_KEY`）、`ModelEnv`、`MCPServers`、`SandboxMode`、脱敏 `Instruction`（含「数据访问走 simplebase 工具」）
- [x] 3.4 `agentbridge/principal.go`：`autonomous` / `delegated` 双身份；`delegated` 取助手权限 ∩ 发起人实时权限；无登录主体 fail-closed
- [x] 3.5 `agentbridge/mcp.go`：`MCPConnector` 产出 ACP HTTP `McpServer` 描述（内置 + run 级 + 外部），保留 SSRF 守卫与 `MCPPolicy`
- [x] 3.6 `agentbridge/{skilltool,tools,tools_sandbox}.go`：Eino `BaseTool` → `MCPTool{Name,Description,Schema,Invoke}`；`writable` / `CommandPolicy` / `MCPPolicy` 判定顺序不变
- [x] 3.7 `agentbridge/errors.go`：新增 `acp_unavailable` / `acp_handshake_failed` / `subprocess_exit` / `queue_timeout` / `guardrail_paused` / `llm_provider_incompatible`
- [x] 3.8 测试：端点分流矩阵、委托降权交集、策略 fail-closed、key 不出现在错误串与审计 detail

## 4. 应用服务：调度、用量、护栏状态

- [x] 4.1 `internal/agentrun/scheduler.go`：按 `agentID` 信号量 + FIFO；满则落 `queued`；`queue_timeout` 落 `failed`；`Shutdown` 取消排队
- [x] 4.2 `agentrun/run.go`：新增 `StartAgentRun(agentID, content)`（门户一键运行，内部建 thread + run）；`finishRun` 写 `cached_tokens` / `source`，调 `usage.Service.RecordLLM`，direct 模式补 `sys_llm_traces` 合成行（`source=agent_acp`，无正文）
- [x] 4.3 `agentrun/service.go`：`Capabilities` 增 `ACPReady`（二进制探活 + 模型凭据可用）；`Converge` 收敛残留 `queued`
- [x] 4.4 `agentrun/group_runner.go`：子 run 来源标记 `collab`；`plan_tools.go` 改为通过 run 级 MCP 注入，不再构造 Eino 工具
- [x] 4.5 `agentrun/ports.go`：新增窄接口 `ListAgentRunsFiltered` / `AgentRunStats` / `AgentInsightWindows`
- [x] 4.6 测试：排队与超时、`Converge`、用量回填、护栏暂停落 `failed`、headless 审批拒绝、`-race`

## 5. HTTP 接口与协议升级（SSE v4）

- [x] 5.1 `internal/api/routes_agent.go` + `agenthttp/fleet_handler.go`：新增 `GET /agents/insights`、`GET /agent-runs`、`GET /agents/:agentID/runs`、`POST /agents/:agentID/runs`、`GET /agents/:agentID/overview`、`GET /agent-runs/:runID`（已登记进 `agent_routes_test.go` 的路由锁）
- [x] 5.2 `internal/api/mcp_builtin_run.go`：run 级 MCP 端点（Bearer=run 委托令牌、工具裁剪、run 终态 404）
- [x] 5.3 `internal/api/mcp_builtin*.go` / `mcp_dispatch.go`：透传 `X-Run-Id`、run 令牌授权、注册 `simplebase` CLI / 只读数据 / 沙盒 / `plan` 族工具
- [x] 5.4 `internal/api/llmhttp/oai_responses.go`：Codex 无害字段（`store`/`metadata`/`include`/`prompt_cache_key`/`parallel_tool_calls`/`reasoning`）接受并忽略；有状态字段仍 400
- [x] 5.5 `internal/api/agenthttp/agent_dto.go`：DTO 增 `identity_mode`/`guardrails`/`source`/`cached_tokens`/`framework`/`parent_call_id`/`diffs`
- [x] 5.6 `internal/api/route_docs.json`：6 条新路由的中英摘要 + 模块归类；`go test ./internal/api -run 'TestRouteDocs|TestKernelResidueFiles'`
- [x] 5.7 handler 测试：权限（含委托）、`writeGate`、系统库拒绝、run 令牌越权（跨项目 / 跨 run）——新增 `internal/api/mcp_builtin_run_test.go`（API Key 403 / 跨 run 令牌 403 / 未知 run 404 / 终态 run 404 / 在途 run 工具面）

## 6. 前端契约与路由

- [x] 6.1 `services/types/agent.ts`、`services/converters/agent.ts`、`services/http-api/agent.ts`：`AgentInsight`/`AgentOverview`/`RunListItem`/`Guardrails`/`IdentityMode`/`ModelCompatibility` 与 7 个调用
- [x] 6.2 `src/test/api-mock/agent.ts`：新接口 mock，`resetApiMocks` 覆盖
- [x] 6.3 `router/index.ts`、`components/{NavMenu,nav-icons}.ts`：新增 `agent-detail`/`agent-runs`/`agent-thread`（`/console/threads`）/`agent-run-view`；`/llm`、`/settings`、`/console` 重定向保持
- [x] 6.4 `locales/{zh-CN,en-US}.ts`：全量同步（`pages.agentFleet.*`/`pages.agentDetail.*`/`pages.agentRuns.*`/`components.agentRun.*`/模型兼容提示）；两语言 key 集合一致，源码里已无缺失 key

## 7. 前端页面与组件

- [x] 7.1 拆分 `pages/AgentManager.vue`：新 `pages/AgentFleet.vue`（门户）+ `pages/AgentWorkspace.vue`（原三栏会话/协作主体）；孤儿页 `AgentManager.vue` 已删除，其测试迁到 `tests/AgentWorkspace.test.ts`
- [x] 7.2 门户组件：`AgentStatTiles` / `AgentsSpendCard`（无单价只显示 token）/ `AgentCard` / `RunningNowCard` / `AgentBuilderModal`（5 步）
- [x] 7.3 `pages/AgentDetail.vue` + `components/agent/detail/{AgentOverviewTab,AgentRunsTab,AgentTriggersTab,AgentGuardrailsForm,AgentMcpToolTree,AgentDurationHistogram}.vue`
- [x] 7.4 `pages/AgentRuns.vue`：状态/来源筛选、防抖搜索、`SbListCard` + `TablePager`、自动刷新开关
- [x] 7.5 `pages/AgentRunView.vue` + `components/agent/run/AgentRunRail.vue`：三栏壳、右栏内省、左栏会话切换
- [x] 7.6 升级 `AgentToolCard.vue`（`parentCallId` 嵌套、命令块、diff 行、exit code、截断提示）与 `ConversationView.vue`（`guardrail_warning` 提示条、护栏终止态）
- [x] 7.7 `composables/useAgentFleet.ts` / `useGlobalRunsFeed.ts` / `useAgentDetail.ts` / `useAgentBuilder.ts`；升级 `useAgentConversation`（`guardrail_warning`）与 `useAgentCollaboration`（`parent_call_id`）
- [x] 7.8 `pages/ModelSettings.vue` / `components/settings/ModelDefaultsPanel.vue`：增加「Codex 运行兼容性」只读提示（直连 / 需网关翻译）与指向 `agent.acp.llm_mode` 的说明，不改存储
- [x] 7.9 手机端（375px）：左栏摘要条、右栏 Sheet、阅读区高度用 `--page-pad` 计算、IME 保护
- [x] 7.10 `(cd ui && yarn lint && yarn typecheck && yarn test && yarn build)` 全部通过，覆盖率不低于阈值（Statements 96.73% / Branches 90.32% / Functions 90.41% / Lines 96.73%）

## 8. 装配、镜像与交付

- [x] 8.1 `internal/app/assemble_agent.go`：装配 `acp` 运行时与探活（`codex-acp --version`），失败置 `ACPReady=false` 只告警；`Shutdown` 顺序：`BeginShutdown` → `Wait` → 残留进程回收告警
- [x] 8.2 `Dockerfile` / `build.sh`：固定版本 `codex`（musl）与 `codex-acp`，校验 sha256；`scripts/{test.sh,smoke.sh}`、`bench/agent/*` 同步
  > 发布资产已下载实测，sha256 与 GitHub API digest 一致：`openai/codex` `rust-v0.177.4`（`codex-x86_64-unknown-linux-musl.tar.gz`，120,137,798 字节，`ce7f935d57c42f85e579062da33705e99bd1f88dd174d2abd866db077e63d22c`）；`zed-industries/codex-acp` `v0.16.0`（`codex-acp-0.16.0-x86_64-unknown-linux-musl.tar.gz`，78,683,516 字节，`2e123b97871846fa2e01e835a921f0d7a373a6fc91e76a556dc7cf7eb3910587`）。固定版本表与归档说明见 `docs/ops/acp-runtime.md`。
  > Dockerfile 修了两处：`install_pinned` 改为按目录深度定位二进制（兼容带平台后缀的归档成员），并把归档自带的 `codex-resources/bwrap` 同时装到 `/usr/local/bin/bwrap` 与 `/usr/local/bin/codex-resources/bwrap`。
  > 本机无 docker，镜像构建走 GitHub Actions（`.github/workflows/verify-acp-image.yml`，`ubuntu-24.04` / `linux/amd64`，`push: false`）。验收 run `49050239436` 通过：镜像内 `command -v` 命中 `/usr/local/bin/{codex,codex-acp,bwrap}`，`codex --version` = `codex-cli 0.177.4`；`codex-acp` 的 ACP `initialize`（protocolVersion 1）返回 `agentCapabilities.loadSession=true`、`mcpCapabilities.http=true`（sse/acp=false）、`sessionCapabilities{list,resume,close}`、`authMethods`（chatgpt / `CODEX_API_KEY` / `OPENAI_API_KEY`）、`agentInfo{codex-acp, 0.16.0}`，与 run 级 HTTP MCP、`session/resume` 优先、`SecretEnv` 注入 `OPENAI_API_KEY` 全部吻合；反向验证传错 sha256 时构建失败（校验生效）。
- [x] 8.3 `go test ./internal/app -run TestArchitectureGate`（`gocloudagent` 仍只 import 自身与 `gosandbox`）
- [x] 8.4 文档：`internal/AGENTS.md` 与 `agentbridge/store.go` 的密钥口径同步；`docs/` 增加「ACP 运行时、模型直连/网关、SSE v4、reset 升级须知（不保留旧数据与旧引擎回退）」

## 9. 端到端验收

> 9.7 为静态校验，已完成；8.2 的镜像内 ACP 握手已在 GitHub Actions 验收（见上）。9.1–9.6 / 9.8 / 9.9 仍需真实模型凭据与前后端同版本镜像，未执行。本机现已能发现 `codex-acp` / `codex` 二进制（以实际 PATH 为准），但未完成真实模型/镜像验收；这些未完成项已由 `fix-cloud-agent-console-integration` 接管，本清单保留原记录。
> 2026-12-15 复核：仍缺少真实模型凭据、可用的同版本镜像与旧 v3 前端产物；9.1–9.6 / 9.8 / 9.9 继续按 SKIP 记录，不伪造勾选。旧路由重定向与 375px 工作台 E2E 的已完成部分记录在 `fix-cloud-agent-console-integration`。

- [ ] 9.1 单助手：direct 与 gateway 两种模型路径各跑通一次流式 run，token 正确落库，`sys_llm_traces` 形态符合模式
- [ ] 9.2 子代理嵌套与 diff 渲染；护栏告警与暂停
- [ ] 9.3 只读助手 / 委托不足 / headless：三条路径都拒绝写且错误码正确
- [ ] 9.4 协作群：Plan 确认、人工待办、子 run 二级续接
- [ ] 9.5 取消与停机：无孤儿进程，run 落 `canceled`
- [ ] 9.6 前台回归：门户 → 详情 → 运行流 → 工作台；旧路由重定向；375px E2E 夹具
- [x] 9.7 无遗留校验：`grep -rn "cloudwego/eino" --include=*.go .` 为零；`go mod tidy` 后 `go.mod` / `go.sum` 只有删除项；`grep -rn "历史运行（Eino）\|eino 回退\|回退 Eino\|旧执行引擎" ui/src internal` 无命中（design 里的「关联历史运行」是新右栏功能，不算遗留）；`max_iterations` 在 `internal` / `gocloudagent` / `ui/src` 均为零
- [ ] 9.8 reset 全流程演练：空实例 → 启动探活 → 建助手 → direct/gateway 各跑一次 → 重启后 `Converge` 正常（无旧数据依赖）
- [ ] 9.9 版本对齐：前后端同版本镜像打包，验证旧 v3 前端连新后端时明确失败（不静默半可用）
