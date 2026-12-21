# Design

## 1. 背景与结论

`44215816` 把原 `/console/agents` 的 `AgentManager` 拆成两个路由（`AgentFleet` 门户与 `AgentWorkspace` 工作台），并同步把执行内核迁到外部 `codex-acp`。拆分后的代码仍保留旧路由假设，首页入口、会话深链、E2E 夹具与部分配置编辑逻辑没有随之迁移，形成一组互相叠加的回归。

本变更的直接目标：

1. 首页「试试这样说」确认后真正进入消费 starter 的云助手会话并自动创建、发送；
2. 修复云助手控制台的样式、重复入口、无意义队列与时间窗口错误；
3. 修复助手配置编辑的数据丢失与系列页面状态/导航缺陷；
4. 给 `gocloudagent` 补上可重复的协议、运行时与错误路径测试；
5. 明确 `codex-acp` 执行内核与「不引入第三方 ACP 库」的依赖边界；
6. 把直接相关的旧 OpenSpec 未完成验证项迁入本变更，并清理与之冲突的旧要求。

**经核实的前提**：本机 `codex-cli 0.177.4` 没有 `acp` 子命令或 `-acp` 选项；`codex -acp` 会被解析为 `-a cp` 并报错。SimpleBase 当前也没有 `acp-go-sdk` / Eino 依赖，默认命令是 `codex-acp`。因此本变更不把「直连 `codex -acp`」写成目标；执行内核仍是外部 `codex-acp` 适配器，模块内只保留必要的 stdio ACP 客户端。

## 2. 控制台 → 云助手：问题与根因

### 2.1 首页 starter 不生效

实际链路：

```text
Home 确认样例
  → useStarterLaunch 建项目
  → router.push({ name: 'agents', query: { starter: id } })
  → 挂载 AgentFleet
  → AgentFleet 不读取 route.query.starter
  → useStarterThread 只在 AgentWorkspace 中初始化
  → 不创建搭建会话、不提交种子提示词
```

- `ui/src/composables/useStarterLaunch.ts:93-97` 仍跳转到旧的工作台路由名 `agents`；路由拆分后 `agents` 是 `AgentFleet`，工作台是 `agent-threads`（`ui/src/router/index.ts:121-145`）。
- 唯一调用 `useStarterThread` 的地方是 `ui/src/pages/AgentWorkspace.vue:679-685`。因此 `starter` 永远无人消费。
- 旧测试反而锁死了错误目标：`ui/tests/useStarter.test.ts:50-61` 断言落到 `name: 'agents'`；`ui/tests/StarterFlow.test.ts:69-80` 把 `agents` 路由 stub 成空 div，没有验证真正消费 starter 的页面。
- 新路由下 `?starter` 与 `?thread` 两个旧深链都静默失效；`/console/agents?thread=...` 曾指向工作台，现在指向门户。`tests/e2e/cases/02-agents/` 下 6 个用例仍使用这个旧地址。
- 另一个链路干扰：`Home` 不在 `DefaultLayout` 中，不会执行 `auth.bootstrap()`；本地有 accessToken 但 `user` 为空时，刷新首页被判定为未登录，点 starter 会先弹登录框，而不是继续创建（`ui/src/pages/Home.vue:199-213`、`ui/src/stores/auth.ts:173`、`ui/src/layouts/DefaultLayout.vue:207`）。
- `useStarterThread` 在创建会话前就写入 `markStarterSent` 并消费 `?starter`（`ui/src/composables/useStarterThread.ts:61-67`）；创建/首次发送失败后无法重试。

**设计**：门户不再承担 starter 消费；首页直接路由到工作台（`?starter=`），工作台负责创建会话和发送。路由层为旧 `/console/agents?starter=...` 与 `?thread=...` 提供保留参数的兼容跳转。`Home` 在存在 token 时先恢复用户信息，再判断登录态。去重标记改为成功后写入，创建失败保留可重试状态，重试不得重复建会话。

### 2.2 会话深链与「继续上次会话」

- `/console/threads/:threadID` 的 path 参数从未被 `AgentWorkspace` 读取；它只读 `route.query.thread`（`ui/src/pages/AgentWorkspace.vue:483-499`、`ui/src/composables/useThreadNavigation.ts:156-174`）。
- `AgentFleet.continueLastThread`（`ui/src/pages/AgentFleet.vue:345-348`）和 `AgentRunView.openThread`（`ui/src/pages/AgentRunView.vue:274`）都使用 path 形式。进入后工作台选中当前群第一条，并把 URL 的 query 改写成第一条会话的 id；path 仍指向目标会话，形成「地址是 A、内容是 B」。
- `watch(threadId)` 将回退选中的第一条会话写入 `lastThreadId`，进一步污染「上次会话」。
- `lastThreadId` 是全局 localStorage 键，未按项目隔离；切换项目后会跳到另一个项目的会话。
- `?tag=` 只被写入、不被恢复；刷新后 section 回到 `general`。旧 `thread`/`starter` 深链也没有迁移。

**设计**：把 route param 与 query 统一到一个可解析的会话标识（推荐在工作台启动时合并 `params.threadID ?? query.thread`，或由路由把 path 重定向成 query 规范形式）。目标会话不在当前群时先切群；刷新保留群与会话；旧 `/console/agents` 深链在路由层重定向到工作台并保留参数。`lastThreadId` 改为项目级 key，并能处理会话已删除的情况。

### 2.3 样式、页签与队列

| 问题 | 证据 | 影响 |
| --- | --- | --- |
| 页签垂直位置不一致 | `AgentFleet` 的 `PageContainer` 先渲染 subtitle 再渲染 `AgentConsoleTabs`（`AgentFleet.vue:3-4`）；`AgentWorkspace` 没有 subtitle（`AgentWorkspace.vue:7-8`） | 两页切换时页签行上下跳动 |
| 页签与内容间距不符合约定 | `PageContainer` 固定 `gap-4 sm:gap-5`（16/20px），`ui/AGENTS.md:64` 要求 `mt-6`（24px） | 视觉节奏与其它页签面板不一致 |
| 空能力提示占位 | `AgentCapabilityNotice.vue:4` 根节点无条件渲染并带 `mb-4` | ready 状态下仍留出空白；有提示时其高度未计入工作台高度 |
| 工作台高度公式失真 | `AgentWorkspace.vue:64-66` 硬编码扣 `3.25rem`；实际页签 list 是 `h-auto p-0.75` + trigger `min-h-7`，又随断点变化 | 375px 下输入区可能被推出视口，提示出现时跳动 |
| 注释引用不存在的常量 | `AgentConsoleTabs.vue:25` 提到 `AGENT_TABS_OFFSET`，仓库无此符号 | 后续维护者按错误前提改高度 |
| 重复入口 | 页签已经提供「协作群」，`AgentFleet.vue:18-21` 还保留「进入协作群」按钮；`AgentRunView` 的「新建会话」与「进入协作群」都只跳到 `/console/threads`（`AgentRunView.vue:37-61,274-279`） | 语义重复；「新建会话」名不副实 |
| 实时队列仍在展示 | `AgentFleet.vue:77` 渲染 `RunningNowCard`；`useAgentFleet` 保留 `queue` 与 10s 轮询（`useAgentFleet.ts:15-16,64,123-128,143-159`） | 与「云助手不需要展示队列」直接冲突 |

**设计**：移除集群页的实时队列卡片与重复的「进入协作群」按钮（后端调度队列和 `/agents/insights.queue` 字段保留，不破坏调度语义与 API 形状；指标卡里的聚合运行/排队计数可保留，它不等同于实时队列列表）；运行页的「新建会话」删除或改为真实创建会话，二者取其一。两页共用同一页头/页签布局，页签行始终处于同一垂直位置；页签行高度、到内容的间距、工作台高度用一个共享来源（布局组件或 CSS 变量）计算，不再复制 `3.25rem`。工作台本身用固定可用视口高度的 flex 列，能力提示与窄屏摘要条都在列内先占位，对话卡以 `flex-1` / `min-h-0` 吃掉剩余高度；因此 blocked/unknown 提示不会把输入区推出视口，也不再为窄屏单独扣除 `3.75rem`。`AgentCapabilityNotice` 只在至少一种提示可见时渲染根节点；父布局的 gap 负责间距，去掉固定 `mb-4`。

旧的 `replace-gocloudagent-runtime-with-codex-acp` 与 `refine-agent-console-tabs-and-runtime-monitor` 增量 spec 要求「集群门户展示实时队列 / 保留队列」，与本变更直接冲突；这两处规范中的队列要求已同步删除（见 §6），并在旧任务清单标注由本变更接管，避免归档后出现互相矛盾的规格。

### 2.4 时间窗口：`90d` 不被后端接受

- 后端 `parsePeriod` 只接受 `""` / `24h` / `1h` / `7d` / `30d` / `all`（`internal/api/agenthttp/fleet_handler.go:45-61`）。
- 前端集群页和 Dashboard 的「全部」选项 value 是 `90d`（`ui/src/pages/AgentFleet.vue:27`、`ui/src/components/dashboard/AgentRuntimeCard.vue:15`），选择后请求 400，整个区块进入错误态。
- `useAgentFleet.avgRunsPerDay` 用 `parseInt(period, 10)` 得到 `90` 并做除法（`useAgentFleet.ts:266-270`）；即使把选项改成 `all`，也需要重新定义「日均」。

**设计**：选项值改为 `7d` / `30d` / `all`；`all` 表示不限时间，日均为空或按实际数据范围计算，不得再按 90 天折算。补齐两个页面的切换用例，特别覆盖 `all` 以及旧响应乱序。

### 2.5 助手配置编辑的数据丢失

`AgentBuilderModal` 使用 `AgentView` 作为编辑源，但：

- `AgentView` 只有 `id/name/module/description/identityMode/framework/guardrails/enabled`，没有 `system_prompt`、`tool_ids`、`model_override`（`ui/src/components/agent/agent-view.ts:33-43`）。
- `useAgentBuilder.open` 只回填 `name/module/identityMode/description/guardrails`，从未回填 `instruction` 对应的系统提示词、工具、模型（`ui/src/composables/useAgentBuilder.ts:74-84`）。
- `submit` 固定把 `form.instruction` 同时写入 `description` 与 `system_prompt`，并总是发送 `tool_ids`（默认空数组）与 `model_override`（空字符串）（`useAgentBuilder.ts:128-145`）。
- 后端 PATCH 对 `description`/`system_prompt` 的非空值覆盖，对 `tool_ids` 非 nil 覆盖，对 `model_override` 指针非 nil 覆盖（`internal/api/agenthttp/agent_crud_handler.go:194-214`）。

结果是：从集群或详情点「配置助手」，打开而不改任何字段直接保存，也会把系统提示词换成描述、清空工具与模型覆盖、把护栏恢复默认值。集群页的 `openBuilder` 还只传了部分字段；详情页虽加载了 MCP 列表，也未传给向导。**这是与首页入口同等级的数据完整性缺陷，必须与页面修复一起处理。**

**设计**：编辑向导打开前通过已有的 `GET /agents/:agentID`（前端补齐调用）或概览快照取得完整助手记录并回填；表单区分 `description` 与 `system_prompt`；保存时只提交用户实际修改的字段，未修改的字段不进入 PATCH；后端保持局部更新语义。MCP 列表由页面传入，工具步骤展示真实 Server。

### 2.6 空态、能力探测与发起点

- `useAgentFleet.load()` 在成功后固定返回 `true`（`useAgentFleet.ts:132-140`），即使没有任何助手；`SbAsyncRegion` 因此不显示空态，用户看到 4 个全零指标卡和空白网格。
- 身份模式筛选后无匹配也没有空态。
- `AgentFleet.loadAuxiliary` 在 `default_model` 为空时提前 `return`（`AgentFleet.vue:284`），跳过了其后的 `capsState.reload()`；没配置默认模型的项目会永远卡在 unknown。
- 初始能力状态就是 `unknown`（`useAgentCapabilities.ts:32`），页面挂载第一帧就显示「运行状态未知」，与「请求失败才是未知」的规范不符。
- 明确不可用时，工作台 composer 会禁用，但集群卡片/详情页的「立即运行」不检查能力状态；starter 自动发送也绕过工作台门禁。
- 列表视图的运行按钮没有禁用 `!enabled`（`AgentFleet.vue:140-147`），卡片视图有。

**设计**：引入 `loading` 或 `settled` 区分初始加载与失败后的 unknown；未知只可重试、不阻断；明确不可用时所有发起 run 的入口统一禁用。`default_model` 只影响下拉选项，不短路能力探测。集群空态与筛选空态可达，列表/卡片对停用助手一致。`useAgentCapabilities` 用项目 id + 请求序号防止旧响应覆盖新项目，`useAgentFleet` 与标签加载同样处理乱序响应。

### 2.7 其他已核实问题

- `AgentCapabilityNotice` 空提示占位、`AgentConsoleTabs` 过时注释、`AgentFleet` 页头注释仍写「实时队列」等，属于同一批清理。
- `docs/workbench/agent.md:32-45` 仍描述已不存在的 `starter_template` / `starter_stage` / 旧模板 id；这会误导用户以为搭建流程是分阶段技能注入。
- 基线 `console-ui` 的首页提示词场景写「创建或复用项目」，但确认弹窗和实现明确每次都新建项目；本变更将该场景修正为「创建项目」，与产品文案一致。
- E2E 夹具还使用旧 `/console/agents?thread=...` 与旧 starter 模板，不能作为当前实现的有效验收。
- 可访问性（筛选按钮无 `aria-pressed`、导航页签不是链接语义）是已确认但本次不作为主验收项的改进，列入后续事项。

## 3. gocloudagent：执行内核边界与运行语义

### 3.1 `codex-acp`、`codex -acp` 与「不引用 ACP 库」

事实：

- `gocloudagent/go.mod` 直接依赖只有 `modelcontextprotocol/go-sdk`、`voocel/litellm`、`zap`；根 `go.mod` / `go.sum` 与 `go list -deps ./...` 均无 `acp-go-sdk`、`coder/acp`、Eino。
- 默认命令在 `internal/config/defaults.go:132-135`、`config.example.yaml:252-264`、`gocloudagent/acp/profile_codex.go:93-100`、`gocloudagent/cli/config.go:55` 与 Dockerfile 中均为 `codex-acp`。
- 模块内 `gocloudagent/acp` 是标准库实现的协议客户端，不是第三方库；`cloudagent`、CLI、群成员任务都经它执行，模块内没有模型流/工具循环。
- `plan.Planner` / `reflect` / CLI 群规划仍有一次性的非流式 LLM 调用；它们不执行工具或模型循环，是现有架构的显式例外（不在本变更迁移）。
- `thirdparty/kora` 是独立的归档参考模块，其 `go.mod` 真正引用了 `github.com/coder/acp-go-sdk`；不在本仓库构建/依赖图中。边界检查必须排除它，不能写成全仓 grep 零依赖。
- 本机 `codex-cli 0.177.4` 无 ACP 子命令；`codex -acp` 实际报 `invalid value 'cp' for '--ask-for-approval'`。把命令写成 `codex -acp` 无法工作。当前 `codex-acp` 是独立适配器，内部自带的 codex 版本与单独安装的 `codex` 也不是同一构建。

**设计**：默认且唯一执行内核仍是外部 `codex-acp`，不引入第三方 ACP SDK；保留模块内最小 ACP 客户端，不把它误写成第三方库。删除 `conn.go` 中对 `acp-go-sdk` 的陈旧比较，更新 README/AGENTS 引用，并加依赖边界测试（检查 `go.mod` / 包导入，排除 `thirdparty/kora`）。若未来产品坚持直连 codex，需要单独评估 `codex app-server` 私有协议，不属于本变更。

### 3.2 运行错误被吞掉

- ACP 在正常响应中识别出的错误（如 401/404 的 `session_info_update`、`max_tokens`）通过 `EventError` 与 `EventEnd` 发送；`cloudagent` 的 collector 只把它们转成普通 `error`/`end` 事件（`gocloudagent/cloudagent/runtime.go:517-529`），不会设置 `runErr`。
- `Runtime.StartRun` 的 `runErr` 只来自 executor 的返回值；`Prompt` 对上述错误正常返回 nil（`cloudagent/runtime.go:209-232`）。
- 宿主在事件层明确过滤 `error`/`end`（`internal/agentrun/run.go:564-566`），最终 SSE 终态与 `sys_agent_runs.error_code` 只来自 `out.RunErr`。因此 401/404 等会落成 `completed`。
- `acpExecutor.Run` 只对 `Start` 调用 `wrapACPError`；`Prompt` 返回的 `*acp.RunError`（`subprocess_exit` / `queue_overflow`）直接透传（`cloudagent/runtime.go:263-268`），经宿主分类后变成通用的 `llm_upstream_error`。`session/new` 的失败也不匹配 `initialize` 判断，不会落成 `acp_handshake_failed`（`runtime.go:458-463`、`acp/runner.go:238-241`）。

**设计**：在 ACP 事件层/collector 中捕获终止性错误并转换为 `RunResult` 的错误，确保与 `Prompt` 错误使用同一错误码集合；`Prompt` 错误也经过 `wrapACPError`。错误码保持产品已有映射（`llm_auth_failed`、`llm_provider_incompatible`、`subprocess_exit`、`queue_overflow`、`acp_handshake_failed`），不新增未登记的错误码。错误路径必须落 `failed`，不得落 `completed`。RPC 错误原实现已会经 `endTurn` 产出事件，本次进一步让它同时作为 `Prompt` 错误返回并补测试锁住（避免事件路径与调用方返回值不一致）。

### 3.3 其他 gocloudagent 发现

| 发现 | 处置 |
| --- | --- |
| `GuardLimits` 注释说 `Pause <= 0` 表示只告警，`normalize` 却改回默认 8（`guardrails.go:48,55-65`）；宿主 `systemdb.AgentGuardrails` 的既有契约是零值取默认 4 / 8（`internal/systemdb/agents.go:68`） | **保留默认值语义**（与宿主契约一致），删除或改写 `GuardLimits` 的错误注释，并补「零值取默认」用例；不把 0 改成无限告警 |
| `PromptResult.GuardrailStopped` 从未赋值，README 却把它当契约（`runner.go:66-67`、`README.md:66`） | 赋值或删除字段，并同步 README |
| `workspace_root` 文档/配置注释称空值落到 `<storage.data_dir>/agent-runs`，实际拿到空值调用 `os.MkdirTemp("", …)`（`assemble_agent.go:107`、`runtime.go:364-383`） | 在装配或 runtime 中补默认路径，补「空值/显式值/清理」测试；若决定改为系统临时目录，则反向修改配置示例/文档，不能继续不一致 |
| MCP Server 的 `Authorization`（含 run 委托令牌）会经 `renderCodexConfig` 写进临时 `config.toml`（`profile_codex.go:511-518`、`runtime_provider.go:142`） | **本变更不改传输方式**，但列为安全/兼容评审项：`session/new.mcpServers` 已携带 headers，若 live codex-acp 验证可只经协议传递，再单独改为不落盘。当前 README 的「凭据只经环境变量」应明确区分模型密钥与短生命周期 MCP 令牌 |
| README 称 fake agent 覆盖权限请求、`testdata/acp` 回放；实际无 permission 脚本、无 `testdata/acp`（`gocloudagent/README.md:178`、`acp/fake_agent_test.go`） | 补测试或修正文档，不保留虚假覆盖声明 |
| `Close` 立即强杀，但 README 说先宽限再杀（`README.md:64`、`acp/runner.go:411-428`） | 统一文档与实现；Cancel 的宽限 goroutine 应先判断进程已退出，避免 pid 复用误杀 |
| 旧任务清单把 `codex-acp --version` 当作探活；实际用 `exec.LookPath`，本机 `codex-acp --version` 还会报错 | 更新文档与任务记录，不引入依赖 `--version` 的探活 |
| `PromptResult.Text` 在 `endTurn` 清空累积文本之后才读取，正常流式结果正文恒为空（`acp/runner.go`） | 在结算前取走正文；补 runner 测试 |
| `session/load` 关闭回放抑制前未排空通知队列，较晚到达的回放文本会混入本轮结果（`acp/runner.go:255-270`） | 响应后先 flush 再关闭抑制；补 Resume/load 测试 |
| `ToolContent` 未反序列化 `_meta`，diff 的 kind 丢失（`acp/profile.go`）；`RedactSecrets` 会把已脱敏 JSON 再改写坏 | 保留 `_meta`；脱敏规则跳过已含 `[REDACTED]` 的片段；补回归测试 |

### 3.4 测试现状与缺口

当前 `GOWORK=off go test ./...` 全部通过，但关键路径覆盖薄弱（审计测量：`acp` 60.9%、`cloudagent` 32.3%、`cli` 50.0%、`agentcore` 32.9%）。`cloudagent.Runtime` 的 `StartRun`/`prepare`/`buildEnv`/`wrapACPError`/`Capabilities`/`acpExecutor`/`finishRun`/collector 没有运行时单测；`cloudagent` 只有 confirmation/errors/clock/trace。

脚本化 fake agent 已覆盖基本握手、流式、工具帧、子代理、大行截断、进程退出、取消回收，但未覆盖：`session/request_permission`、`session/resume` 优先与 `session/load` 回放、`session/cancel` 通知是否真的写出、进程组/孙进程回收、通知队列溢出、并发 JSON-RPC id 匹配、握手失败与 `session/new` 失败、Prompt 返回值错误映射、错误事件到 run 终态。`fake_agent_test.go` / README / 旧任务清单的「权限/Cancel/回放测试」声明超出了事实。

**设计**：先补能直接暴露上述 bug 的测试（错误事件、Prompt 错误、session/new 失败），再补 fake agent 脚本与 fake executor 的协议/运行时矩阵；真实 `codex-acp` 仅作为环境允许时的 live 验证。详细矩阵见 §5。

## 4. 关键决策

- **D1 入口归属**：首页只负责建项目并把 `starter` 意图带到工作台；工作台是唯一消费方。`/console/agents?starter=` / `?thread=` 兼容重定向。
- **D2 幂等**：`starter` 的「已发送」标记只在会话创建与首次提交被接受后写入；失败保留重试且不重复创建会话。
- **D3 会话标识**：支持 `/console/threads/:threadID` 与 `?thread=` 两种入口并归一化；目标不在当前群时切换群；URL 不因默认第一条被篡改。
- **D4 页面信息架构**：队列不展示、重复入口删除、页签行位置固定、能力提示无内容不占位；后端队列与统计接口保持兼容。
- **D5 能力门禁**：`loading` / `ready` / `unknown` / `blocked` 四态；unknown 不阻断、blocked 阻断所有发起点；所有数据请求按项目/窗口/序号防乱序。
- **D6 助手配置**：向导从完整数据回填，只提交改动字段；`description` 与 `system_prompt` 分离；MCP 列表真实传入。
- **D7 运行错误**：任何 adapter 错误、RPC/握手/进程错误都必须成为 run 失败终态与稳定错误码；不只依赖 executor 返回值。
- **D8 执行内核**：唯一定位为外部 `codex-acp`；不引入第三方 ACP SDK；保留内部最小客户端；`thirdparty/kora` 排除在依赖口径外。
- **D9 工作区**：`workspace_root` 空值落 `<storage.data_dir>/agent-runs`，与示例/文档一致；显式配置优先，run 结束清理。
- **D10 测试**：默认测试不依赖真实模型/真实 `codex-acp`；使用脚本化 fake agent、fake executor 和 `httptest`。真实二进制/模型验收单列，环境不满足时记录 SKIP。
- **D11 旧变更**：只接管与云助手主链路/ACP 验收直接相关的未完成项；无关 backlog 保留原位，审计表记录理由。旧 `complete-home-starter-delivery` 标为过期/不实施 `starter_stage`，避免继续误导。
- **D12 规格一致性**：删除旧 `replace` / `refine` 增量 spec 中「实时队列/保留 RunningNowCard」的要求，并在旧任务清单标注本变更的接管关系。

## 5. 测试设计

### 5.1 前端

- **真实 router 集成**：`Home → 确认 → agent-threads → AgentWorkspace → api.agentThreads.create 一次 → startTurn 一次`。禁止再以 stub 的 `agents` 路由断言终点。
- **starter 失败恢复**：`create` / `startTurn` 失败后可重试；成功后再进入不重复；项目切换不写入旧项目标记。
- **首页鉴权**：只有 token 无 user 时恢复身份并可启动 starter；无 token 不弹登录；API Key 通道保持原行为。
- **路由**：`/console/threads/:id` 直接打开、带 `?tag=` 刷新、旧 `/console/agents?thread=`/`?starter=` 重定向、目标不在当前群、目标不存在；`AgentRunView` 的会话入口打开目标。
- **项目记忆**：A/B 项目切换、会话删除、服务端校验失败。
- **能力**：loading 不显示 unknown；失败才 unknown；blocked 禁用 Fleet/Detail/starter 发起点；unknown 不阻断；默认模型为空仍探测；项目/窗口切换乱序响应不覆盖。
- **空态**：无助手、筛选无匹配、列表停用助手禁用运行。
- **窗口**：7d/30d/all 的请求值与文案；`all` 不 400、日均不按 90 天；Dashboard 卡片覆盖。
- **配置**：从 Fleet 与 Detail 回填完整字段；只改名称/护栏时 PATCH 不包含未修改字段；MCP 列表进入向导；`description` 不回写 `system_prompt`。
- **样式结构**：无提示时不渲染 `AgentCapabilityNotice` 根节点；两页页签行结构一致；375px/1280px 可用浏览器验证，composer 完整可见。
- **E2E**：更新 `tests/e2e/cases/01-home/03-starter-prompts.sh` 的新模板与自动发送断言；更新 6 个 `/console/agents?thread=` 旧路径；新增/调整 375px 与页签切换检查。

### 5.2 gocloudagent

新增/扩展测试文件（默认 `GOWORK=off` 运行，不依赖真实 codex）：

| 包 | 必测场景 | 建议文件 |
| --- | --- | --- |
| `acp` | JSON-RPC 并发 id、超时、反向请求、队列溢出、关闭；Start 参数校验/不存在二进制/握手超时/`session/new` 失败；Resume 优先 `session/resume`、回退 `session/load` 且抑制回放、无能力报错；Cancel 发出 `session/cancel`、宽限回收、已退出进程不被误杀；进程组/孙进程回收；Profile TOML/头/权限/转义；ClassifyError 401/404/其他；ToolView/diff/exit code；护栏 warn/pause/只告警；错误/结束事件 | `conn_test.go`、`runner_lifecycle_test.go`、`process_test.go`、`profile_codex_test.go`、`guardrails_test.go`、`events_test.go`、扩展 `fake_agent_test.go` |
| `cloudagent` | StartRun 成功与失败、prepare 失败/Cleanup、无模型 `llm_not_configured`、线程占用、工作区创建清理、环境白名单、`Capabilities`、`wrapACPError` 全表、错误事件驱动终态、collector/usage/diff/guardrail、idle/hard timeout | 新增 `runtime_test.go`、扩展 `runclock_test.go` |
| `agentcore` | `ToolCallGate` 序/超时/释放、`ProcessRunner` argv/环境/输出限幅/超时、`ValidateExecutable`、`RedactSecrets`/`Truncate` | `callgate_test.go`、`process_test.go`、`redact_test.go` |
| `cli` | 配置掩码与 set 校验、`run/resume` 的 ACP session id、MCP check/allow-private、群定义持久化、chatclient 错误/脱敏 | 扩展 `config_test.go`、`command_test.go`，新增 `group_store_test.go`、`chatclient_test.go` |
| `group` | 状态迁移全表/终态/恢复判定、ConfirmPlan 成功路径、订阅顺序、回退决策 | 扩展 `state_model_test.go`，新增 `engine_confirm_test.go` |
| `mcp` | HTTP 客户端未注入时必须 fail-closed、关闭错误、stdio 支持口径 | 新增 `client_test.go` |
| 根/`cmd` | 门面测试已有；`cmd` 无测试可作为包装层说明，不强制 |  |

- 新增 fake agent 脚本：`permission`、`resume`、`load`、`tree`（孙进程）、`overflow`、`cancel`（记录 stdin 通知）以及错误（401/404/MAX_TOKENS）。
- 命令：`GOWORK=off go test -race ./...`；如 `-cover` 在当前 Go 工具链受模块缓存权限影响，先使用隔离的 `GOMODCACHE`/`GOCACHE` 获取覆盖，不把工具链问题误报成代码失败。
- 覆盖率以 §3.4 的当前数据为参考，优先保证上表 P0 场景存在且断言实际语义；不只看总百分比。

### 5.3 验收命令

```bash
openspec validate fix-cloud-agent-console-integration --strict
CGO_ENABLED=1 go build ./internal/... ./cmd/...
CGO_ENABLED=1 go vet ./internal/... ./cmd/...
go test ./internal/app -run TestArchitectureGate
go test ./internal/agentrun ./internal/api/agenthttp ./internal/app
(cd gocloudagent && GOWORK=off go test -race ./...)
(cd ui && yarn typecheck && yarn test && yarn build)
```

真实模型/镜像验收见 §7。

## 6. 旧 OpenSpec 审计与迁移

截至 2026-12-14，`openspec/changes` 共 36 个目录（含本变更）：16 个任务全完成但未 archive，20 个仍有未完成项（其中 1 个为本变更）。完整审计关注：

| 旧 change | 未完成 | 处置 |
| --- | --- | --- |
| `replace-gocloudagent-runtime-with-codex-acp` | 9.1–9.6、9.8、9.9（8 项） | **迁入本变更**：真实模型/镜像端到端与 9.6 前台回归。9.8/9.9 依赖实例环境与旧 v3 产物，环境不满足时明确记录 SKIP，不得回填为完成。 |
| `refine-agent-console-tabs-and-runtime-monitor` | 5.4 手工回归 | **迁入**：页签/深链、375px、监控卡与断网重试的手工验收。 |
| `refresh-home-starters-with-app-examples` | 6.2 前端门禁、6.5 示例冒烟 | **迁入**：在本变更的前端与 examples 验证中执行，通过后同步原变更勾选。 |
| `complete-home-starter-delivery` | 全 14 项 | **不迁入、标为过期**：仍引用已删除的 `AgentManager.vue` / `modules.go` 和未实现的 `starter_template`/`starter_stage`；当前产品流程是单个种子提示词，不做分阶段和交付卡。仅其 4.2 的文档纠偏在本变更处理。 |
| `fix-agent-tag-context-and-routing` | 3.1–3.3、5.1–5.3 | **不迁入**：3.x 的代码路径已存在，任务文本指向已删除文件，应先修正旧任务或补少量断言；5.x 属独立收尾验证。 |
| `fix-agent-run-timeout-and-replan` | 5.5 手工冒烟 | 与本链路相关，**可顺带执行**并记录；不作为本变更核心验收阻塞。 |
| `fix-console-tour-anchoring-and-replay`、`add-gosandbox-e2e-runner`、`add-project-oauth2-provider`、`add-row-rules-remote-databases-and-vectors`、`close-legacy-backlog`、`optimize-perf-halve-codebase-and-verify-invariants`、`simplify-backend-modules`、`add-ops-maturity`、`complete-bi-dashboard`、`add-godatabase-runtime-refactor`、`extend-reset-build-cache-cleanup`、`test-release-v1-1-5-23`、`fix-release-v1-1-5-23-test-gates` | 其余 | **不迁入**：与本变更的云助手主链路无直接代码/验收重叠，保留在原变更；16 个已完成变更建议单独归档，不在本次范围。 |

已同步处理的规范冲突：

- `replace-gocloudagent-runtime-with-codex-acp/specs/console-ui/spec.md` 中「集群门户 MUST 展示实时运行队列」及依赖它的场景；
- `refine-agent-console-tabs-and-runtime-monitor/specs/console-ui/spec.md` 中「实时队列与新入口仍保留」；
- 本变更把「不展示队列」写入新的 `console-ui` 需求，因此上述两处已删除队列要求，并在旧 tasks 中注明由本变更接管，避免归档顺序不同产生冲突。

## 7. 风险、依赖与非目标

- **真实模型验收**：9.1–9.5、9.8、9.9 依赖本机/镜像里的 `codex-acp`、`codex`、有效模型凭据与 reset 流程；本 OpenSpec 不伪造完成状态，无环境时按任务要求记录 SKIP 与原因。
- **旧 v3 前端**：9.9 需要旧 v3 产物；当前仓库未必能还原，需在验收时确认来源或记录阻塞。
- **浏览器 E2E 环境**：2026-12-15 的浏览器 CLI 自动启动被当前沙箱拒绝（`~/.aiboxtester-cli` 会话锁 / Chrome CDP Auto-launch）；改用独立桌面尺寸 headless Chrome 并通过 `--cdp` 连接后，`01-home/03-starter-prompts`、`02-agents/11-mobile-workspace`（含能力三态 × 375/1280 视口、unknown 重试恢复、页签位置稳定性、会话深链与旧入口重定向）与 `04-dashboard/01-cards` 已实际执行并 PASS。CI 若使用默认自动启动，仍需保证浏览器缓存目录与窗口尺寸可写、可用。
- **examples 冒烟工具链**：2026-12-15 执行 `scripts/examples-verify/verify.sh --only jd,wechat,x-feeds` 时发现 bootstrap 未处理首次登录强制改密、新版示例 BFF 未收到各自端口变量。已在 examples-verify 工具链内修复并重跑，三站 A/B 全流程 PASS；该修复仅涉及测试夹具，不改变产品 API 或云助手运行时行为。
- **规格归档顺序**：旧 `replace`/`refine` 与当前基线有重叠，且 16 个已完成变更尚未归档；队列冲突要求已在本变更中删除，实施/归档时按依赖顺序处理并继续复核。
- **安全项**：MCP Header 委托令牌写入临时 `config.toml` 的现状需单独安全/兼容评审；本变更只记录，不在未验证 codex-acp 行为前切换传输方式。`thirdparty/kora` 的 `acp-go-sdk` 引用不纳入本仓库依赖边界。
- **明确不做**：引入第三方 ACP SDK、进程内模型循环、删除后端调度队列、实现旧 `starter_stage`/交付卡片、改变公开 API 路径/错误形状/SSE 帧、系统库 schema 变更、新增依赖或配置文件结构。
