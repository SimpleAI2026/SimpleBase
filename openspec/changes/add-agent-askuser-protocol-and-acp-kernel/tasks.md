# Tasks

> 状态以 `[ ]` / `[x]` 维护；实施记录与偏差写在各组末尾。

## 1. ACP 提问协议（D1 D2）

- [x] 1.1 新增 `gocloudagent/acp/question.go`：`Question` / `QuestionOption` / `Answer` / `QuestionHandler`、`ErrQuestionUnavailable`；`protocol.go` 增 `MethodElicitationCreate` 与 `elicitationActionAccept|Decline|Cancel` 常量
- [x] 1.2 `acp/profile.go` 的 `Profile` 接口增加 `IsQuestion(ToolCallUpdate) bool`；`profile_codex.go` 按工具名/标题（`ask_user`、`askuser`、`AskUserQuestion`、`request_user_input`）实现，默认 false；`acp/profile_test.go` 或 codex profile 测试覆盖
- [x] 1.3 `acp/runner.go`：`RunnerConfig` 增 `OnQuestion` 与 `Args`；`openSession` 的空 `elicitation` 声明保留；`handler` 分发 `elicitation/create`（form 取值、accept/decline/cancel 形状）；`onPermission` 命中 `IsQuestion` 时等待选择，否则维持拒绝策略
- [x] 1.4 收敛语义：`Close` / `Cancel` 时所有待答回调收到 ctx 取消并回 `cancel`；`OnQuestion == nil` 时立即 decline（headless）
- [x] 1.5 `acp/fake_agent_test.go` 增提问脚本与用例：form 回答、decline、cancel、`mode!=form`、关闭时待答请求收敛、权限请求分流

## 2. cloudagent 事件与计时（D3）

- [x] 2.1 `cloudagent/run_types.go`：`Event` 增 `QuestionID` / `Options []EventOption` / `AllowFreeText` / `Answer` / `Resolved *bool`；常量 `question_required` / `question_resolved`
- [x] 2.2 `cloudagent/ports.go`：`QuestionWaiter` 接口、`Question` / `Answer` 别名、`ErrQuestionTimeout`；`RunPreparation` 或 `RunOptions` 承载等待器（按 run 传入，放 `ExecutorInput`）
- [x] 2.3 `cloudagent/runtime.go`：`Runtime.Questions` 透传 → `ExecutorInput.Questions` → `acp.RunnerConfig.OnQuestion`；`acpExecutor.Run` 接上；`question_required` / `question_resolved` 进 collector
- [x] 2.4 `cloudagent/runclock.go`：`enterWait` / `exitWait`（复用 inflight），等待期间不触发空闲超时；超时不进入 `wrapACPError`
- [x] 2.5 `cloudagent/runtime_test.go`：等待期间空闲计时暂停、`question_timeout` 不落失败、headless 立即不可用
- [x] 2.6 `internal/config/config_agent_types.go`：新增 `AgentConfig.QuestionTimeout`（`agent.question_timeout`）与 `EffectiveQuestionTimeout()`（零值 30m）；`validate.go` 校验 1m–2h；`config.example.yaml` 同步

## 3. 宿主等待表与 `ask_user` 工具（D1 D4）

- [x] 3.1 新增 `internal/agentrun/question.go`：`QuestionHub`（`Ask` / `Prepare` / `Answer` / `DropRun`）与 `ErrQuestionNotFound` / `ErrQuestionExpired` / `ErrQuestionDenied`；`question_test.go` 覆盖归属、重复、过期、收尾清理
- [x] 3.2 `internal/agentbridge`：实现 `cloudagent.QuestionWaiter`；新增 run 级 MCP 工具 `ask_user`（只读分类、参数与返回形状按 D1），无 `ask_user` 能力的路径也能提问
- [x] 3.3 `internal/app/assemble_agent.go`：`NewQuestionHub()` 在 `confirms` 之后构造，注入 `Runtime.Questions` 与 `RuntimeProvider`；`agentrun.NewService` 增加该依赖
- [x] 3.4 `internal/agentbridge` 测试：工具参数校验、headless 直接不可用、等待上下文取消

## 4. 用例与 API（D5）

- [x] 4.1 `internal/agentrun`: `Service.AnswerQuestion(ctx, projectID, principal, runID, callID, answer)`，校验项目归属、run 状态、主体与重复回答
- [x] 4.2 `internal/api/routes_agent.go` 注册 `POST /agent-runs/:runID/questions/:callID`；`agenthttp/run_events.go` 实现 handler（`require(DatabaseWrite)` + `writeGate`，权限同确认）
- [x] 4.3 `internal/api/httpkit/errors.go` 增加 `question_not_found` / `question_expired` 映射；`internal/api/agenthttp` 的 run 事件 DTO 补提问字段
- [x] 4.4 `internal/api/route_docs.json`：新路由的 `summary` / `description`（中文）与 `en`；`route_docs_test.go` 通过
- [x] 4.5 `agenthttp` 测试：只读 403、非发起人 403、404/409、成功返回

> 实施记录：路由在 `routes_agent.go`，handler 为 `agenthttp/run_events.go` 的 `AnswerQuestion`（`action` 缺省为 `submit`，非法值 400）。4.3 偏差：run 事件 SSE / 回放直接序列化 `cloudagent.Event`，提问字段已随事件带出，无需新增 DTO，只补了错误映射（`question_not_found` 404、`question_expired` 409、主体不符沿用 `forbidden` 403）。路由锁定清单 `agent_routes_test.go` 已同步。

## 5. 协作群轮次与失败分类（D5 D6）

- [x] 5.1 `internal/agentrun/group_runner.go`：把 run 级 `question_required` / `question_resolved` 映射为轮次 `question` 帧（带 `task_id`、`run_id`、`call_id`），不改轮次状态
- [x] 5.2 `gocloudagent/group/engine_state.go`：`runFailureError{code}`（`transientRunError` 保留别名）；`engine_exec.go` 的 `runOne` 对所有 `res.ErrorCode != ""` 返回该错误
- [x] 5.3 `gocloudagent/group/engine_exec.go` 的 `step`：在 `errNeedReplan` 之前识别 `runFailureError` → `failTurn(code)` + `EndFailed`；`isTransientRunCode` 只用于前端标记，不再决定是否再规划
- [x] 5.4 `failReplan` / `handoverHuman`：携带失败任务 `error_code` 与截断原因，人工任务正文替换固定文案
- [x] 5.5 `gocloudagent/group/types.go`：`Policy.MaxReplans` 注释与默认值（0 取 4）对齐
- [x] 5.6 用例：`engine_exec_test.go` 增「带码失败不调 Planner / 不 replan」「等待回答时轮次不失败」「回答后只执行一次」；`engine_transient_test.go` 保持通过

> 实施记录：`runFailureError`（`transientRunError` 保留为类型别名）在 `engine_state.go`；`runOne` 对所有 `ErrorCode != ""` 上抛，`step` 在 `errNeedReplan` 之前识别并 `failTurn(code)` + `EndFailed`。`isTransientRunCode` 保留但只用于前端标记，注释已写明不再决定是否再规划。群轮次提问帧用 `group.EventQuestion` / `EventQuestionResolved`，经 `group_runner.go` 的 `turnEventType` 把 run 级 `question_required` 映射过来，`isTurnStreamEvent` 同时接受 run 级与轮次级类型。`handoverHuman` 改由 `handoverMessage` 生成正文：目标 + 每个失败/受阻任务的 ref（错误码）与原因，不再用「再规划次数已用完」覆盖。
>
> 偏差与影响：`engine_transient_test.go` 的 `TestEngineBusinessFailureStillReplans` 断言的是被 C 组显式替换的旧语义，改写为 `TestEngineBusinessFailureFailsTurnWithoutReplan`；`engine_test.go` 两个「预算用尽」用例原本借带码失败进入 replan，改用不带码失败以保持用例意图。新增 `engine_failure_test.go` 覆盖 9 个错误码不调 Planner / 不消耗预算、无码失败仍 replan、人工正文携带 ref+码+原因。

## 6. ACP 客户端迁移到 Go SDK（D7）

- [x] 6.1 `gocloudagent/go.mod` 引入 `github.com/coder/acp-go-sdk v0.20.0`（固定版本）并提交 `go.sum`；确认模块依赖图仍不 import 根模块
- [x] 6.2 `gocloudagent/dependency_boundary_test.go`：从 `forbiddenModules` 移除 `coder/acp-go-sdk`，改为白名单 + 版本断言（v0.20.x），继续禁止其他 ACP SDK 与 Eino；同步 `gocloudagent/README.md` 与根 `AGENTS.md` §2.5 的措辞
- [x] 6.3 `acp/conn.go`：用 SDK 连接层替换手写分帧 / id 匹配 / 写锁，保留 `Handler` 回调与 `ErrConnClosed` 语义；`protocol.go` 只保留 SDK 未覆盖的常量
- [x] 6.4 `acp/runner.go`：`initialize` / `session/new` / `session/resume` / `session/load` / `session/prompt` / `session/cancel` / `session/set_config_option` 改用 SDK 类型化请求；`HandshakeError` 的阶段划分不变
- [x] 6.5 `acp/linefilter.go`：把 `subagent_update` 改写成私有方法（`_acp/subagent`），保证不触碰 SDK 的 10 MiB 行上限；`events.go` 的 `translator.subagent` 与前端事件形状不变
- [x] 6.6 队列与错误码：SDK 连接提前关闭时区分 `queue_overflow` / `subprocess_exit`，保留原错误码；通知顺序屏障（原 `flush`）用 SDK 的顺序保证替代或保留等价实现
- [x] 6.7 回归：`acp/fake_agent_test.go` 覆盖握手、resume/load 重放、权限、取消、护栏、超大行、子代理、401/404、进程退出、通知洪泛；新增 elicitation 用例
- [x] 6.8 删除 `conn_test.go` 中重复的线格式用例（保留行为用例）；`docs/ops/acp-runtime.md` 更新依赖、版本与「入口仍是 codex-acp、codex CLI 无 ACP 模式」的说明

> 实施记录（本轮核对 + 补齐）：6.1–6.7 的代码在先前批次已落地并实测通过——`conn.go` 包装 `acpsdk.Connection`（分帧 / id 匹配 / 通知队列交给 SDK），`protocol.go` 只保留 SDK 未覆盖的常量（`_acp/subagent`、`_filter/oversized`、`session/update` 变体、elicitation 动作），`runner.go` 的 initialize / session.new·resume·load·prompt·set_config_option 全部走类型化请求，`linefilter.go` 把 `subagent_update` 改写为私有方法，`dependency_boundary_test.go` 白名单放行 `coder/acp-go-sdk v0.20.x` 并继续禁止 Eino 与其他 ACP SDK。`conn_test.go` 只保留 6 个行为用例，无重复线格式用例。
>
> 本轮实际修改只有 6.8 的文档口径：`docs/ops/acp-runtime.md`、`gocloudagent/README.md`（模块表 `acp/` 行与「执行内核边界」段）与根 `AGENTS.md` §2.5 此前仍写着「标准库实现 / 不引入第三方 ACP SDK」，与已合并的实现直接矛盾，已全部改为「基于 coder/acp-go-sdk v0.20.0，固定版本，其他 SDK 与 Eino 由门禁禁止」。

## 7. 前端（D8）

- [x] 7.1 `ui/src/services/agent-stream.ts`：解析 `question_required` / `question_resolved`，补 handler 类型
- [x] 7.2 `ui/src/services/types/agent.ts` + `converters/agent.ts`：问题、选项与回答请求体
- [x] 7.3 `useAgentConversation.ts` / `useAgentCollaboration.ts`：`phase='awaiting_answer'`、问题状态、提交与拒绝调用
- [x] 7.4 新增 `components/agent/AgentQuestionCard.vue` 并在 `AgentWorkspace.vue` / 群消息流接入；提交后置灰
- [x] 7.5 `locales/{zh-CN,en-US}.ts`：提问卡、等待态、错误码文案；key 集合一致
- [x] 7.6 失败提示按 `error_code` 展示，`replan_budget_exhausted` 降为兜底
- [x] 7.7 前端测试：卡片渲染、提交/拒绝、重复提交拦截、i18n

> 实施记录：`services/types/agent.ts` 增 `AgentQuestionOption` / `AgentQuestionEvent` / `AgentQuestionResolvedEvent` / `AgentQuestionAnswerRequest` 与两个 handler；`types/api.ts` 的 `agentThreads` 增 `answerQuestion`；`services/agent-stream.ts` 新增 `dispatchQuestionRequiredFrame` / `dispatchQuestionResolvedFrame`（`question_required` 映射 `call_id`/`name`(标题)/`message`(正文)/`options`/`allow_free_text`，缺省降级为空串与空数组）。`useAgentConversation` 增 `awaiting_answer` 阶段、`question` 状态与 `resolveQuestion`（失败保留卡片供重试，与 `resolveConfirm` 同口径）；`useAgentCollaboration` 增按 `${runId}:${callId}` 索引的 `questions` / `questionList` / `resolveQuestion`。
>
> 新增 `components/agent/AgentQuestionCard.vue`（行内卡，与 `AgentConfirmCard` 同形态但取内容而非放行）：单选选项 + 自由文本互斥、提交后本地置灰防重复、Esc 等于「无法处理」。接入 `ConversationView.vue`（固定助手会话，新增 `answer` / `decline` 事件，`followKey` 带上 `question.callId`）与 `AgentWorkspace.vue`（协作会话的 `collabQuestion` 卡片）。
>
> i18n 新增 `agentPhase.awaitingAnswer`、`pages.agents.answerFailed`、`components.agentQuestion.*`、`error.codes.replan_failed`，中英两棵树同步。任务 7.6：`replan_budget_exhausted` 此前有文案但未登记进 `CODE_KEYS`，等于不会按码展示；本轮补登记并加 `replan_failed`，注释写明这两个是计划级缺陷的兜底分支，执行层错误码（`subprocess_exit` 等）优先原样展示。
>
> 门禁：`yarn typecheck` 0 错误、`yarn lint` 通过、`yarn test` 193 文件 / 1934 用例全通过（statements 96.47%、branches 90.03%、functions 90.01%、lines 96.47%），`yarn build` 成功。新组件覆盖率 100%。

## 8. 验证与验收（D9）

- [x] 8.1 `(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race ./...)`
- [x] 8.2 `CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...`
- [x] 8.3 `CGO_ENABLED=1 go test ./internal/agentrun/ ./internal/agentbridge/ ./internal/api/... ./internal/app/`
- [x] 8.4 `go test ./internal/app -run TestArchitectureGate`、`go test ./internal/api -run 'TestKernelResidueFiles|RouteDocs'`
- [x] 8.5 `(cd ui && yarn typecheck && yarn test && yarn build)`
- [x] 8.6 `openspec validate add-agent-askuser-protocol-and-acp-kernel --strict`

> 验收记录（本轮实测）：8.1 `gocloudagent` GOWORK=off build / vet / `go test -race ./...` 全通过；8.2 根模块 `CGO_ENABLED=1 go build ./internal/... ./cmd/...` 与 `go vet` 通过；8.3 `internal/agentrun` / `agentbridge` / `api/...` / `app` 全通过（`-p 1` 串行）；8.4 `TestArchitectureGate` 与 `TestKernelResidueFiles|RouteDocs` 通过；8.5 `yarn typecheck`（0 错误）/ `yarn test`（193 文件 1934 用例）/ `yarn build` 通过，覆盖率 statements 96.47% / branches 90.03% / functions 90.01% / lines 96.47%；8.6 `openspec validate --strict` 通过。
>
> 8.7 之后的对齐审计（本轮）：逐条把 `specs/**/spec.md` 的要求与实现对照后补了三处真实缺口——①`ConversationView` 的忙碌三点只排除了 `confirmation`，等待回答时会与提问卡同时显示，违反「独立的等待态」，已加 `!question` 并补用例；②轮次失败提示只用固定文案「本轮中断或失败」，没有读 `AgentTurn.errorCode`，违反「按错误码给可读原因、不得用统一文案覆盖」，已改为经 `agentRunFailureText({code})` 渲染并在无码时回退；③前端 `agent-stream.ts` 只识别 `question_required`，而后端群轮次把该帧映射为 `question`（`group_runner.go` 的 `turnEventType`），协作会话的提问帧会被静默丢弃，已同时识别 `question`。失败提示还补了「新建会话」入口（spec 要求继续 / 重试 / 新建会话）。三处均已先写失败用例再修，门禁复跑：typecheck 0 错误、lint 通过、193 文件 / 1937 用例全通过、覆盖率 statements 96.49% / branches 90.06% / functions 90.01%。
>
> 8.7 手工冒烟未执行：需要本机 `codex-acp` 与真实模型凭据，当前会话无法进行交互式控制台验证。风险点已在代码层覆盖（ACP 侧由 `acp/fake_agent_test.go` 的脚本化适配器验证 elicitation 与握手失败路径，宿主侧由 `QuestionHub` / `agentbridge` / `agenthttp` / `group` 的用例验证），但「控制台出现提问卡、回答后继续」的端到端观感仍需人工确认。
- [ ] 8.7 手工冒烟：在控制台发起一个需要补充信息的目标，确认出现提问卡、run 不失败、回答后继续；把 `agent.acp.command` 指向没有 ACP 模式的 `codex`，确认报 `acp_unavailable` / `acp_handshake_failed` 而不是伪装成功
