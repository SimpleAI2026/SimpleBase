# Proposal

## Why

云助手控制台拆分为「集群门户 / 协作群工作台」并迁移到 `codex-acp` 执行内核后，控制台到云助手的主路径仍有多处回归：

- 首页「试试这样说」确认后创建了项目，却跳到不消费 `starter` 参数的集群页，既不创建搭建会话，也不发送种子提示词，用户看到的是「点了没反应」。
- 在首页刷新后还会遇到另一个入口问题：首页不执行登录态恢复，本地有有效访问令牌但尚未加载 `user` 时会被当成未登录并弹出登录框。
- 云助手拆页后会话深链没有随之迁移：`/console/threads/:threadID` 的路径参数从未被读取，「继续上次会话」与运行页的会话跳转会选中当前群第一条会话；旧 `/console/agents?thread=...` 地址和 E2E 夹具也仍指向旧工作台。`lastThreadId` 还是全局键，切换项目后会指向另一项目的会话。
- 云助手两页的页签行垂直位置随页面变化，切换到工作台会跳动；`AgentCapabilityNotice` 在没有任何提示时仍渲染带外边距的空容器；集群页仍展示用户明确不需要的实时队列，并保留了与页签重复的「进入协作群」按钮。运行页的「新建会话」实际只跳到工作台，不创建会话。
- 集群页没有助手或筛选无结果时看不到空态；没有默认模型时会跳过能力探测，页面卡在状态未知；初始加载阶段也直接显示「运行状态未知」；明确不可用时只有工作台禁用发送，集群卡片、详情页和 starter 自动发送仍可发起 run。
- 集群页与监控大盘的「全部」窗口实际向后端发送 `90d`，而后端只接受 `all`，选择后请求直接 400；「日均运行次数」也把 `90d` 当窗口天数折算。
- 集群卡片和详情页的「配置助手」只回填了名称、模块、身份与描述，向导不保留 `system_prompt`、`tool_ids`、`model_override`、`guardrails`，保存会把已有配置覆盖为空；MCP 列表也从未传入向导。
- `gocloudagent` 迁移为外部 `codex-acp` 后删除了大量运行时测试，`cloudagent` 的 `Runtime` 核心路径没有任何单测；执行内核的依赖边界只靠注释和评审约束，没有门禁；文档与历史 OpenSpec 仍将执行命令写成不存在的 `codex -acp` 形态。
- 运行时错误链路存在闭环缺陷：ACP 在正常响应中返回的 401/404/`max_tokens` 只转成普通事件，`Prompt` 返回的 `subprocess_exit`/`queue_overflow` 未经错误映射，`session/new` 失败不落握手错误；这些路径可能让失败的 run 落成 `completed` 或退化为通用上游错误。另发现 `workspace_root` 空值实际未落到文档宣称的 `<storage.data_dir>/agent-runs`、护栏 `Pause<=0` 语义与注释冲突、`GuardrailStopped` 字段从未赋值。
- 上一轮相关 OpenSpec 的真实二进制/真实模型端到端验收、前端门禁、手工回归与 examples 冒烟仍未完成；旧的首页搭建文档仍描述已不存在的分阶段搭建流程。

本次变更集中修复这些真实缺陷，并明确迁入与本次直接相关的旧 OpenSpec 未完成项，使「首页样例 → 云助手会话 → 助手配置 → 运行观测」这条链路有可验证的行为契约和测试基线。

## What Changes

- 修复首页样例入口：确认后进入真正消费 `starter` 意图的云助手会话视图；会话创建或首个轮次提交失败时保留可重试状态，成功后才记录「已发送」；补充从首页到工作台消费 `starter` 的集成用例。
- 修复首页登录态恢复与项目级「继续上次会话」，并让 `/console/threads/:threadID`、`?tag=` 与旧 `/console/agents` 深链都能恢复到正确群与会话。
- 收敛云助手控制台展示：移除实时队列卡片，移除与角色页签重复的「进入协作群」按钮；统一两页的页签行位置、内容间距与工作台高度；空能力提示不占位；补齐 375px 下的工作台回归。
- 修复页面状态与发起点：集群/筛选空态可达；能力探测区分加载中、未知与明确不可用且不被模型下拉短路；明确不可用时禁用集群卡片、详情与 starter 的全部发起点；能力、洞察、标签的旧项目/旧窗口响应不覆盖当前数据；列表与卡片对停用助手行为一致；运行页的「新建会话」不再名不副实。
- 统一运行统计窗口：前端只发送后端支持的 `7d` / `30d` / `all`；「全部」不再发送 `90d`；`all` 下的日均计算不把窗口天数当作 90 天。
- 修复助手配置编辑的数据完整性：从集群和详情进入配置向导时回填完整助手记录，保留未修改的 `system_prompt`、`tool_ids`、`model_override`、`guardrails` 与 MCP 列表；只提交用户修改的字段，禁止用描述覆盖系统提示词。
- 明确并验证 `gocloudagent` 执行边界：默认执行文件是外部 `codex-acp` 适配器，不引入第三方 ACP SDK，不在模块内实现模型流/工具调度；删除 `acp-go-sdk` 等陈旧注释，增加依赖与命令边界用例；经核实本机 `codex-cli 0.177.4` 没有可供调用的 ACP 子命令，不能把 `codex -acp` 当作可执行文件配置。
- 修复运行时错误闭环：适配器返回的 error/end 错误、`Prompt` 错误、握手失败、进程退出与连接溢出都必须映射为稳定错误码并驱动 run 失败；同步修正护栏阈值/字段与文档口径，并把空 `workspace_root` 对齐到 `<storage.data_dir>/agent-runs`。
- 为 `gocloudagent` 增加可重复、无真实模型依赖的测试：覆盖 ACP 连接/请求超时/反向请求/队列溢出、Runner 生命周期与恢复、进程组回收、Profile 配置渲染、护栏、`cloudagent.Runtime` 的准备/执行/错误映射/工作区清理/环境白名单/能力探测，以及 agentcore、MCP、CLI 与群聊的关键边界。
- 迁入上一轮 OpenSpec 的直接相关未完成项：`replace-gocloudagent-runtime-with-codex-acp` 的 9.1–9.6 / 9.8 / 9.9，`refine-agent-console-tabs-and-runtime-monitor` 的 5.4，`refresh-home-starters-with-app-examples` 的 6.2 / 6.5，并顺带执行 `fix-agent-run-timeout-and-replan` 的 5.5 手工冒烟；同时修正 `docs/workbench/agent.md` 中与当前首页样例/搭建会话不一致的描述。无关 backlog 不并入本变更，审计结论与理由见 design.md。
- 完成迁移的 examples 冒烟：修复验证工具链的首次登录强制改密与新版示例 BFF 端口变量适配，使 `jd` / `wechat` / `x-feeds` 三站 A/B 冒烟通过；该修复仅在测试夹具内，不改变产品 API 与云助手运行时。
- 不修改公开 API 路径、错误形状、SSE 帧格式与系统库结构；不新增第三方依赖；后端调度队列与 `/agents/insights.queue` 字段保留，只移除控制台展示；不实现旧的 `starter_stage` 分阶段搭建与交付卡片。

## Capabilities

### Modified Capabilities

- `console-ui`：首页样例到云助手会话的启动与恢复、云助手控制台页签/提示/队列展示约束、筛选窗口口径、助手配置编辑数据完整性、按项目隔离的继续会话入口。
- `agent-collaboration`：ACP 事件错误、Prompt 错误、握手失败与进程/连接错误必须形成 run 失败终态与稳定错误码，不得静默落成 `completed`。
- `platform-architecture`：云助手执行内核必须是外部 `codex-acp`，禁止第三方 ACP SDK 与进程内执行循环，并需由架构门禁验证该边界；运行工作区空值默认位置与配置文档一致。

## Impact

- 前端：`ui/src/components/agent/{AgentConsoleTabs,AgentCapabilityNotice}.vue`、`ui/src/components/agent/fleet/{RunningNowCard,AgentBuilderModal}.vue`、`ui/src/components/dashboard/AgentRuntimeCard.vue`、`ui/src/components/agent/agent-view.ts`、`ui/src/composables/{useStarterLaunch,useStarterThread,useAgentBuilder,useAgentCapabilities,useAgentFleet,useAgentWorkspace,useThreadNavigation}.ts`、`ui/src/pages/{Home,AgentFleet,AgentWorkspace,AgentDetail,AgentRunView}.vue`、`ui/src/router/index.ts`、`ui/src/stores/auth.ts`、`ui/src/locales/{zh-CN,en-US}.ts` 与相关单测；必要时同步 `ui/AGENTS.md` 的页签/间距约定。
- 运行时与测试：`gocloudagent/acp/{conn,runner,events,guardrails,profile_codex}.go`、`gocloudagent/cloudagent/runtime.go`、`gocloudagent/agentcore/*`、`internal/agentrun/run.go`（仅错误终态消费）、`internal/app/assemble_agent.go`（工作区默认）、各包新增测试与 fake agent/fake executor；不改公开 API 与执行协议。
- 文档：`docs/workbench/agent.md`（去掉不存在的阶段/模板/单助手旧描述）、`docs/ops/acp-runtime.md`、`gocloudagent/README.md`、`config.example.yaml`/`internal/config` 注释（统一 `codex-acp`、`workspace_root` 与错误/护栏口径）。
- 验证夹具：`scripts/examples-verify/bootstrap.mjs`（首次登录改密）与 `verify.sh`（新版示例 BFF 端口变量）。
- OpenSpec：新增本变更；迁移上述旧变更的验证任务，或在旧变更中标注已由本变更接管；不改动无关变更的既有范围。
- 风险：9.1–9.6 / 9.8 / 9.9 的真实模型与镜像端到端验收仍依赖外部凭据和可运行二进制；无环境时必须如实记录 SKIP，不得把未执行项标为完成。
