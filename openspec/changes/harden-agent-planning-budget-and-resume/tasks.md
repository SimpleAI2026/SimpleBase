# Tasks

> 每组自带测试与文档；括号内是 `design.md` 的决策编号。1–2 组可与其余组并行，3–4 组需要先合 1 组（错误码与默认值）。

## 1. 预算口径统一（D1）

- [x] 1.1 `internal/config/config.go`：`defaultAgentMaxIterations` 12 → 36，注释同步成本口径；`internal/config/config_agent_types.go` 的 `EffectiveAgentMaxIterations` 注释改为「零值 36」；`internal/config/agent_config_test.go` 更新默认值断言（并新增 96 通过、97 拒绝的边界用例）；跑 `go test ./internal/config/`
- [x] 1.2 `internal/config/validate.go`：`agent_max_iterations` 允许范围 1–20 → 1–96，错误文案同步；刷新 `config.example.yaml` 与仓库内 `config.yaml` 注释为 `1–96`；跑 `go test ./internal/config/ -run TestValidateLLM`
- [x] 1.3 `gocloudagent/cloudagent/runtime.go`：`maxIterations()` 兜底 8 → 36；`runtime_limits_test.go` 新增「未配置时上限为 36」断言；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`
- [x] 1.4 `gocloudagent/cli/agent_loop.go`：默认 12 → 36，`cli/config.go` 注释同步；CLI 侧新增「未配置时用 36」用例；跑 `(cd gocloudagent && GOWORK=off go test ./cli/)`
- [x] 1.5 `gocloudagent/cloudagent/runtime.go` + `finishRun`：`ErrExceedMaxIterations` 结果落 `Reason=max_iterations` 且不改变 `completed` 语义；`runtime_wrapup.go` 的 `WrapUpNotice` 文案改为「本轮预算已用尽（N 轮），可继续」；`runtime_limits_test.go` 断言文案不含「上限」字样、`Result.Reason=="max_iterations"`；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`

## 2. 错误可续跑分类（D5）

- [x] 2.1 `gocloudagent/cloudagent/errors.go`：`RunError` 增加 `Retryable` / `Resumable bool`；`ClassifyError` 按 design 表格填充；`errors_test.go` 用表驱动覆盖 `llm_timeout` / `llm_rate_limited` / `llm_upstream_error` / `max_iterations` / `agent_thread_busy` / `llm_auth_failed` / `llm_model_not_allowed` / `command_policy_unavailable` 八档；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`
- [x] 2.2 `internal/agentbridge/errors.go`：透传 `Retryable` / `Resumable`（llmgateway 哨兵分支按 design 表格补值）；`internal/agentbridge/bridge_test.go` 补三档断言；跑 `go test ./internal/agentbridge/`
- [x] 2.3 `internal/api/agenthttp`：SSE `error` 帧输出 `retryable` / `resumable`（`cloudagent.Event` 增加两字段并在 `write` 路径填充，不改既有字段）；`agent_e2e_usage_retry_test.go` 断言超时帧两字段为 true、鉴权失败帧为 false；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentE2E`
- [x] 2.4 同步 `internal/api/route_docs.json`：`/agent-threads/:threadID/runs` 的 `summary`/`description` 与 `en` 说明 `continue_of_run_id` 与错误帧新字段（路径不变）；跑 `go test ./internal/api -run TestRouteDocs`

## 3. run 续跑（D4）

- [x] 3.1 `internal/agentrun/run.go`：`DirectRunInput` 增加 `ContinueOfRunID`；新增 `loadContinue`（目标 run 属本 thread、状态 ∈ failed/canceled/completed、`error_code` 不在不可续跑集合），新增错误码 `ErrInvalidContinue` 到 `internal/agentrun/errors.go` 与 `internal/api/httpkit/errors.go` 的 `sentinelErrorMappings`（`invalid_continue`，400）；`run_test.go` 表驱动覆盖 6 种非法输入 + 3 种合法输入；跑 `go test ./internal/agentrun/ ./internal/api/`
- [x] 3.2 `internal/agentrun/run.go` 的 `historyWithoutUserTurn`：改为接收续跑模式；`continue` 模式保留目标 run 的 assistant 消息与 `tool_calls_json`，`retry` 模式维持剔除；新增 `continueInstruction(cards)` 生成「已完成摘要 + 不要重复」前缀（单条 300 字、总量 4000 字）；`run_test.go` 断言历史条数与摘要截断；跑 `go test ./internal/agentrun/`
- [x] 3.3 `internal/api/agenthttp/agent_run_handler.go`：请求体增加 `continue_of_run_id` 并透传；`agent_e2e_usage_retry_test.go` 新增「超时后续跑」用例：先让 fakellm 超时，再以 `continue_of_run_id` 发起，断言新 run 历史含原 run 的 tool 卡摘要且 user 消息只有一条；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentE2E`
- [x] 3.4 **调整**：重试仍保持「从头执行」的既有语义（`historyForRun` 的 `historyModeRetry` 剔除目标 run 全部消息），不引入「保留工具摘要」——重试的语义是原样重做，注入摘要会让模型误以为部分工作已完成，与 `continue_of_run_id` 的职责重叠。`run_test.go` 的 `TestLoadContinueKeepsHistory` 同时断言了 retry 模式历史为空。

## 4. 群再规划预算与栅栏规则（D2 D3）

- [x] 4.1 `gocloudagent/group/engine_state.go`：`maxReplans()` 默认 2 → 4，注释说明；`engine_test.go` 的 `Policy{MaxReplans:1}` 用例保持，新增「Policy 零值 → 4」断言；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 4.2 `gocloudagent/group/engine_exec.go`：`replan` 预算耗尽改返回哨兵 `errReplanBudgetExhausted`，`step`/`settle` 的失败路径用错误码 `replan_budget_exhausted` 落库；人工可用时仍转人工待办；`engine_exec_test.go` 新增「预算耗尽 → error_code 为 replan_budget_exhausted」与「有人则 waiting_human」两例；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 4.3 `internal/systemdb/agent_tags.go`：`AgentTagConfig` 增加 `MaxReplans *int \`json:"max_replans,omitempty"\``（指针区分「未设置」与「0」）；`internal/agentrun/group_engine.go` 组装 `group.Policy.MaxReplans` 时透传（未设置 → 0，交由引擎取默认）；`agent_tags_test.go` 断言读写往返；跑 `go test ./internal/systemdb/ ./internal/agentrun/`
- [x] 4.4 `gocloudagent/group/fence.go`：新增 `ruleShortcut(in, g) (plan.Decision, bool)`，实现 design D3 的 1–4 条件（单成员、单点名、≤40 字无多步词且有兜底、含多步词不短路）；`fence_test.go`（新建）表驱动覆盖 8 组输入并断言 `Source == plan.SourceRule`；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 4.5 `internal/api/agenthttp/collab_e2e_test.go`：新增「三人群发『你好』不产生规划请求」用例（断言 `fakellm.RequestCount()` 只增加成员执行那一次）与「多步请求走规划」用例（断言请求数 +1 且 plan 帧含依赖）；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestCollab`
- [x] 4.6 `internal/api/route_docs.json`：标签创建/更新请求补充 `max_replans` 说明（中文 + `en`）；`go test ./internal/api -run TestRouteDocs` 通过。另把 `max_replans` 接到标签读写 API（`agentTagDTO` / `agentTagBody` / `normalizeTagBody` 校验 -1..20）与前端类型/转换器，`TestAgentTagMaxReplansRoundTrip` 覆盖往返、负数关闭与越界拒绝。

## 5. 群聊实现缺陷修复（D6 D7）

- [x] 5.1 `internal/systemdb/agent_collab.go`：新增 `UpdateAgentTurnResult(ctx, projectID, turnID, routeJSON)`，只更新 `route_json` 与 `updated_at`，不动 `version`（结果表由调用方在 `collabGroupStore.updateResults` 内合并后整份写入，避免在存储层解析 JSON）；`TestUpdateAgentTurnResultKeepsVersion` 断言版本不变、结果可读、缺失轮次返回 `ErrTurnNotFound`。
- [x] 5.2 `internal/agentrun/group_store.go` 的 `TransitionTask`：结果写改走 5.1，不再调用 `updateRoute`/`UpdateAgentTurnStatus`；新建 `internal/agentrun/group_store_test.go` 并新增「任务 pending→running→completed 后轮次版本不变」；跑 `go test ./internal/agentrun/`
- [x] 5.3 `gocloudagent/group/engine.go` + `engine_exec.go`：`execute` 的 defer 在轮次终态时 `e.brokers.Delete(turn.ID)`；`engine_control.go` 的 `Converge` 清理终态遗留 broker；`engine_test.go` 新增「轮次完成后 broker 数量归零」（通过导出诊断方法或包内断言）；跑 `(cd gocloudagent && GOWORK=off go test ./group/ -race)`
- [x] 5.4 `gocloudagent/group/scheduler.go` 的 `Progress`：返回 `(done, total int)` 结构化计数，`progressJSON` 增加 `done`/`total` 字段（保留 `percent`/`summary` 兼容）；`scheduler_test.go` 或 `engine_test.go` 断言字段；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 5.5 版本语义由两层覆盖：`TestUpdateAgentTurnResultKeepsVersion`（存储层：任务结果写入不改版本）+ 既有 `TestCollabPlanConfirmRemoveDispatch`（确认仍用快照版本且成功）。未新增专门的长轮次 E2E：`TransitionTask` 已无 `UpdateAgentTurnStatus` 调用，版本只随轮次状态/决策变化。

## 6. 轮次失败恢复（D4 群侧）

- [x] 6.1 `gocloudagent/group/engine_control.go` 的 `Resume`：支持 `TurnFailed`（任务重置范围加 `TaskFailed`，轮次经 `reviveTurn` 复活）；`Running`/`WaitingHuman`/`AwaitingPlanConfirm` 早退；`engine_test.go` 新增「failed 轮次 resume → running 并保留已完成任务」与「running 轮次 resume 幂等」两例；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 6.2 `internal/agentrun/turn.go` 的 `ResumeTurn` + `internal/api/agenthttp/collab_handler.go`：`action=resume` 对 `failed` 轮次生效（不再返回 500），错误映射补 `invalid_transition` 之外的 `turn_not_resumable`（409）；`collab_e2e_test.go` 新增「失败轮次 resume 后继续执行」；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestCollab`

## 7. 简单计划不造步骤（D8）

- [x] 7.1 `gocloudagent/plan/validate.go` 的 `Normalize`：`complexity != complex` 时清空 `Steps`；`validate_test.go` 新增「simple 带步骤被清空」「complex 缺步骤仍报错」；跑 `(cd gocloudagent && GOWORK=off go test ./plan/)`
- [x] 7.2 `gocloudagent/plan/schema.go` 的 `planDescription` 与 `prompt.go` 的 Planner system 提示：软化「BEFORE doing the work」，simple 明确「不要填 steps、不要编造分工」；`planner_test.go` 断言提示词含约束句、不含强制每次规划的措辞；跑 `(cd gocloudagent && GOWORK=off go test ./plan/)`
- [x] 7.3 `internal/agentbridge/modules.go` 的 `platformBasePrompt`：不新增「先 plan」要求；`internal/agentbridge/prompt_test.go` 断言提示词不含「always call plan」类措辞；跑 `go test ./internal/agentbridge/`
- [x] 7.4 `internal/api/agenthttp/agent_plan_tools_e2e_test.go`：新增「单助手调用 plan 写 simple + 步骤 → 落库计划无步骤、下发 plan 帧无 steps」；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentE2EPlanTool`

## 8. 前端：错误三态与续跑入口（D9）

- [x] 8.1 `ui/src/services/types/agent.ts` + `ui/src/services/converters/agent.ts`：`ChatMsg` 增加 `errorCode` / `retryable` / `resumable`；`toChatMessage` 从 `error_code` 推断（`llm_timeout`/`llm_rate_limited`/`llm_upstream_error`/`max_iterations` 可续跑）；`ui/tests/chat-messages.test.ts` 补三例；跑 `(cd ui && yarn test chat-messages)`
- [x] 8.2 `ui/src/composables/useAgentConversation.ts`：`onError` 保留 `retryable`/`resumable`；新增 `continuable` 计算属性；`onEnd('max_iterations')` 不置 `error` 只置 `iterationLimited`；`ui/tests/useAgentConversation.test.ts` 补两例；跑 `(cd ui && yarn test useAgentConversation)`
- [x] 8.3 `ui/src/composables/useAgentSender.ts`：新增 `continueLast()`（发 `continue_of_run_id`，不清失败气泡）；`retryLast()` 保留；`canRetry` 与 `canContinue` 分开；`ui/tests/AgentManager.test.ts` 断言两个按钮的可见性与请求体；跑 `(cd ui && yarn test AgentManager)`
- [x] 8.4 `ui/src/components/agent/ConversationView.vue`：失败块按 `retryable`/`resumable` 渲染「继续」「重试」按钮组，`busy` 时全禁用；新增 props 与事件；`ui/tests/ConversationView` 相关断言（复用 `useAgentConversation.test.ts` 的挂载方式）；跑 `(cd ui && yarn test useAgentConversation)`
- [x] 8.5 `ui/src/pages/AgentManager.vue` + `ui/src/composables/useThreadNavigation.ts`：`turn.status ∈ {failed, interrupted}` 时底部渲染「继续本轮」并调用 `collab.resume()`；`resumeActiveRun` 对 failed/interrupted 只刷新快照不自动续跑；`ui/tests/AgentManager.test.ts` 新增用例；跑 `(cd ui && yarn test AgentManager)`
- [x] 8.6 `ui/src/locales/{zh-CN,en-US}.ts`：新增 `error.codes.invalid_continue`、`error.codes.replan_budget_exhausted`、`components.agentWorkspace.continueTurn/continueRun/risk.*`、`agentPhase.iterationLimitedResumable`；`ui/tests/locale-keys.test.ts`（若存在）或 typecheck 保证两语言 key 一致；跑 `(cd ui && yarn typecheck)`

## 9. 前端：计划卡可读性与折叠（D9）

- [x] 9.1 `ui/src/components/agent/AgentPlanCard.vue`：`text-[10px]`/`text-[11px]` 统一为 `text-xs`；折叠态（非 complex 且未确认）只渲染目标 + 进度；展开按钮带 `aria-expanded`；风险与状态走 i18n；`ui/tests/AgentManager.test.ts` 或新增 `AgentPlanCard` 用例断言折叠与文案；跑 `(cd ui && yarn test AgentManager)`
- [x] 9.2 卡片内「重试这一步」在 `failed/interrupted/blocked` 时显示；「继续本轮」放在会话底部（`AgentManager` 的 `[data-turn-resumable]` 区，轮次 failed/interrupted 时出现），卡片不重复承载轮次级动作。移动端：任务行改为 `flex-wrap` + `basis-40` + `break-words`，窄屏不横向溢出；`TestAgentManager` 覆盖按钮与文案，溢出由 E2E 脚本 `10-plan-collapsed.sh` 用 `scrollWidth` 断言。

## 10. 集成验证

- [x] 10.1 后端全量：`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、`gofmt -l`（无输出）通过；独立模块 `(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./... -race)` 全绿；架构门禁 `go test ./internal/app -run TestArchitectureGate` 通过。`go test ./...` 仅剩一条与本变更无关的既有失败（见 10.4）。
- [x] 10.2 前端全量：`(cd ui && yarn typecheck && yarn test && yarn build)` 通过（177 文件 / 1740 用例）。计划相关组件（`AgentPlanCard.vue` / `PlanConfirmDialog.vue` / `AgentHumanTaskCard.vue`）已无 `text-[10px]` / `text-[11px]`；仅侧栏徽标与标签弹窗提示仍保留 10–11px 的次要文字（不在「计划卡片不小于 12px」的规范范围内）。
- [x] 10.3 新增 `tests/e2e/cases/02-agents/09-continue-after-failure.sh`（失败/预算耗尽后「继续」入口与 `max_iterations` 标记）与 `10-plan-collapsed.sh`（simple 折叠、complex 展开、窄屏无横向溢出，用 `cli eval` 测量）；`bash -n` 语法通过。未执行：本机无 `aiboxtester-cli` 二进制，需在有 E2E 环境时跑 `tests/e2e/run.sh --only 02`。
- [x] 10.4 回归：`CGO_ENABLED=1 go build/vet ./internal/... ./cmd/...`、`gofmt`、`TestArchitectureGate`、`gocloudagent`（`GOWORK=off go test ./... -race`）、前端 `typecheck`/`test`（1740 用例）/`build` 全部通过。
  后端 `go test ./...` 仅剩 `TestAgentSkillsE2E/13c_log_stats_and_search_since` 失败，且**与本变更无关**：`internal/sbcli/cli_test.go:549` 断言 `from=2026-11-27T00:00:00.000Z`，`internal/api/agenthttp/agent_skills_e2e_test.go:751` 断言 `from=2026-11-27T00:00:00Z`，而 `packages/go-sdk/resources.go:336` 的 `setLogTimeQuery` 使用 `...05.000Z07:00` 布局——两条断言互相矛盾，属工作区既有未提交改动（`git diff --name-only` 含 `sbcli` 与 `go-sdk`，本变更未触碰）。需由该改动的作者统一时间格式断言。
  未运行：`./scripts/smoke.sh`、`scripts/examples-verify/verify.sh`（需起完整实例与端口，留给发布前跑）。

## Workflow follow-up

- 完成后 `openspec archive harden-agent-planning-budget-and-resume`，delta 合入 `specs/`，并更新 `openspec/README.md` 的「在途变更完成度」表。
- 轮次版本语义变化需要前后端同版本发布；在 CHANGELOG 或升级说明中标注旧前端会更容易遇到 `turn_conflict`（可刷新恢复）。
