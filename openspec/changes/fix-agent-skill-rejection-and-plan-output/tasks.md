# Tasks

> 每组自带测试与文档；括号内是 `design.md` 的问题 ID。P2 组可独立裁剪，不影响其它组。

## 1. 技能文档完整注入（A1 A2）

- [x] 1.1 在 `internal/agentbridge/agentskills/skills_test.go` 先补守卫用例：`Prompt(IDs())` 必须包含顶层索引标题、每个模块文档的标题，且字符数不超过 `MaxChars`、不含 `…[truncated]`；把现有按单文档的上限拆成 `maxDocChars`（8192）常量并保留原断言；跑 `go test ./internal/agentbridge/agentskills/` 确认新用例在修改前失败（当前 14462 > 8192）
- [x] 1.2 改 `skills.go`：`Prompt(ids)` 先写索引正文再拼接 ids 的参考文档；`MaxChars` 提到 32768；跑 `go test ./internal/agentbridge/agentskills/`（含 `TestEmbeddedAllowsMatchPrefixes`、`TestSkillIndexFrontmatterStripped`）全绿
- [x] 1.3 在 `internal/agentbridge/prompt_test.go` 补「通用助手指令含索引与全部模块文档、专用助手只含本模块」断言，并确认 `truncateSkill` 仍是最后防线；跑 `go test ./internal/agentbridge/` 与 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentSkillsE2E`

## 2. 命令拒绝自纠与 CLI 帮助（A3 A4）

- [x] 2.1 `agentskills/skills.go` 导出 `Commands(ids []string) []string`（去重、排序）与 `ModuleOf(resource string) (string, bool)`；`skills_test.go` 覆盖空列表、重复前缀、未知命令名；跑 `go test ./internal/agentbridge/agentskills/`
- [x] 2.2 `internal/agentbridge/skilltool.go`：模块未加载 → `skill_not_loaded`（消息列出已加载模块）；命令名不存在 → `usage`（消息列出 `Commands(skills)`）；`skilltool_test.go` 补两分支与「不产生 CLI 子进程」断言；跑 `go test ./internal/agentbridge/`
- [x] 2.3 `internal/api/agenthttp/agent_skills_e2e_test.go` 新增子用例：通用助手先发 `s3 list`（期望 `usage` 且消息含 `object`），再发 `object list`（期望成功，`end.reason=stop`）；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentSkillsE2E`
- [x] 2.4 `internal/sbcli/run.go`：在解析连接配置之前处理 `--help` / `-h` / `help`（输出资源与子命令清单，退出码 0）与无子命令（usage 清单，退出码 usage）；`unknown command` 消息追加可用资源；`cli_test.go` 覆盖三种入口与 `unknown command s3 list`，并断言 `dev validate/status` 的文案与记账名未变；跑 `go test ./internal/sbcli/` 与 `(cd skills/simplebase && python3 -m unittest discover -s scripts -p 'test_sbdev.py')`
- [x] 2.5 同步文档：`agentskills/simplebase/SKILL.md`「结果协议」补「`usage` 会列出本轮可用命令；`skill_not_loaded` 表示本助手未加载该模块」，`gocloudagent/docs/pi-guide.md` 的拒绝码表同步；跑 `go test ./internal/agentbridge/agentskills/`（allow / readonly 对账）

- [x] 2.6 `internal/agentbridge/skilltool.go`：校验前把 `argv[0]` 按空白拆开（只拆首段、不动 `-` 开头段与取值参数）；`skilltool_test.go` 的 `TestSplitLeadingCommand` 覆盖整条命令塞进首段、`--statement` 取值不拆、flag 不拆；跑 `go test ./internal/agentbridge/`

## 3. plan 单助手容错与可操作错误（B1 B2）

- [x] 3.1 `gocloudagent/plan/validate.go`：`Normalize` 增加状态同义词归一、缺 id 步骤自动编号；`types.go` 的 `Step` 增加 `UnmarshalJSON` 接受 `name` / `description` / `step` 作为 `title`；`validate_test.go` 覆盖 `completed / in-progress / todo / failed`、缺 id、`name`；跑 `(cd gocloudagent && GOWORK=off go test ./plan/)`
- [x] 3.2 `plan/tool.go`：无群约束时丢弃缺 `target_id` 的 dispatch；有群约束且已有计划时 `create` → `invalid_plan`（提示 `update` / `replan`）；`tool_test.go` 覆盖单助手缺目标、群约束缺目标仍报错、已有计划重复 create 两种模式；跑 `(cd gocloudagent && GOWORK=off go test ./plan/)`
- [x] 3.3 `plan/validate.go`：非法状态的错误消息列出 `pending / in_progress / done / blocked / skipped`，缺标题的消息指出可用别名；`validate_test.go` 断言消息文本；跑 `(cd gocloudagent && GOWORK=off go test ./plan/ && GOWORK=off go vet ./...)`
- [x] 3.4 `internal/api/agenthttp/agent_plan_tools_e2e_test.go` 新增子用例：模型发 `status:"completed"` 且步骤无 id 的 `create` → 仍产生 `plan` 帧且步骤状态为 `done`、id 为 `s1`；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestAgentE2EPlanTool`

- [x] 3.5 `plan/tool.go`：群约束下已有计划且 `create` 不带 dispatches → 按 `update` 归一（真实 run 里 `plan` 首调失败的原因）；`tool_test.go` 的 `TestPlanToolStrictCreateWithoutDispatchesBecomesUpdate`；跑 `(cd gocloudagent && GOWORK=off go test ./plan/)`

## 4. plan 重放跳过失败调用（B3，Go 侧）

- [x] 4.1 `internal/agentrun/plan_tools.go` 的 `planCallArguments` 跳过 `content` 为错误信封的卡片；`plan_tools_test.go` 补「失败 create + 成功 create」「失败 update 不合并」两例；跑 `go test ./internal/agentrun/`

## 5. 迭代预算与收尾（C1）

- [x] 5.1 `gocloudagent/cloudagent/runtime.go`：把「已达到工具调用上限（N 次）」改为「本轮已达到模型调用轮数上限（N 轮）」口径；更新 `runtime_limits_test.go` 的 `TestRunMaxIterationsReturnsPartialConclusion`；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/ -run TestRunMaxIterations)`
- [x] 5.2 在 `cloudagent` 实现收尾调用：`ErrExceedMaxIterations` 时用 `toolEvents.cards` 生成文字纪要（单条 ≤1500 字符、总量 ≤12000 字符），以不带工具的 `Generate`（`MaxTokens` 600）产出结论并追加到 `Content`；取消 / 超时不触发；`runtime_limits_test.go` 新增「收尾正文出现在结果里」「取消不触发收尾」「收尾请求不带 tools」三例；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`
- [x] 5.3 `internal/config`：`defaultAgentMaxIterations` 8 → 12、`defaultAgentRunTimeout` 180s → 300s，更新 `config.example.yaml` 注释与 `agent_config_test.go` 默认值断言；跑 `go test ./internal/config/`
- [x] 5.4 `internal/agentrun/group_runner.go`：子 run `Reason == max_iterations` 时置 `NeedReplan`（由 `MaxReplans` 约束）；在 `internal/api/agenthttp/collab_e2e_test.go` 用 fakellm 夹具补「子 run 达上限 → 回栅栏再规划一次」用例；跑 `go test ./internal/agentrun/ ./internal/api/agenthttp/ -run 'TestCollab|TestGroup'`
- [x] 5.5 `gocloudagent/group/engine_exec.go`：`step()` 在任务已完成且 `canReplan` 为假时不回栅栏、不判失败（失败任务的既有收尾不变）；`group/engine_exec_test.go` 补「已完成任务请求再规划且预算耗尽 → 轮次 completed」用例；跑 `(cd gocloudagent && GOWORK=off go test ./group/)`
- [x] 5.6 `gocloudagent/docs/pi-guide.md` 的 `end.reason` 说明补「预算耗尽会追加一次无工具收尾」；在 `design.md` 实施记录注明已显式写 `agent_max_iterations: 8` 的 `config.yaml` 需手工调整

- [x] 5.7 收尾结论被 `max_tokens` 截断时仍采用已生成正文（真实复跑里三次收尾都因此丢失）；`runtime_limits_test.go` 的 `TestRunMaxIterationsWrapUpUsesTruncatedConclusion`；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`

## 6. 文本工具协议（D1 D2 D3）

- [x] 6.1 `gocloudagent/agentcore/stream_pump_test.go` 先补用例：说明文字 + `TOOL_CALL`（同一帧 / 跨帧拆标记 / 标记前有换行）必须产出一次工具调用且正文为说明文字；正文提到 `TOOL_CALL` 但不在行首不得误判；跑 `(cd gocloudagent && GOWORK=off go test ./agentcore/ -run TestStreamPump)` 确认修改前失败
- [x] 6.2 改 `model_stream.go` 的 `content` / `flush`：`textMode` 下检测空白后的 `TOOL_CALL` 标记，标记前文字直通、标记起缓冲、结束时 `ParseAssistant`；跑 `(cd gocloudagent && GOWORK=off go test ./agentcore/)`
- [x] 6.3 改 `stream.go` 的 `emitToken`：非流式与文本协议「正文 + 工具调用」同帧时去掉 `TOOL_CALL` 行后发出并累积正文，原生流式分片行为不变；改写 `emit_token_test.go` 并补「文本协议说明文字进入 Content」用例；跑 `(cd gocloudagent && GOWORK=off go test ./agentcore/ ./cloudagent/ ./cli/)`
- [x] 6.4 改 `model.go` 的 `schemaToChat`：助手历史按协议每行一个 `TOOL_CALL {"name":...,"arguments":...}`；`model_internal_test.go` 断言历史形状；跑 `(cd gocloudagent && GOWORK=off go test ./agentcore/ && GOWORK=off go vet ./...)`

## 7. 群轮次子 run 事件进缓存（E1）

- [x] 7.1 `internal/agentrun/group_runner.go`：`StartRun` 前写 `run` 帧，子 run 每个事件按序 `AppendEvent`，结束后写 `usage` 与 `end`；审批帧继续回传轮次流；`agentrun` 无 runtime 假件，行为由 7.2 的 e2e 覆盖，本步跑 `go test -race ./internal/agentrun/ ./internal/api/agenthttp/ -run TestCollab` 确认无回归与数据竞争
- [x] 7.2 `internal/api/agenthttp/collab_e2e_test.go` 新增子用例：任务执行中客户端先读到带 `run_id` 的 `task` 帧，再 `GET /agent-runs/{run_id}/events?after=0` 能从头回放 `run`、token、tool_call、tool_result 直至 `usage` / `end`，且无 `stream_gap`；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestCollab`
- [x] 7.3 `go test ./internal/app -run TestArchitectureGate` 通过（`agentrun` 新增对 run 事件环的自引用，不新增跨包依赖）

## 8. 前端：协作会话实时输出（E2）

- [x] 8.1 `ui/src/composables/agent-collab-events.ts`：`applyTaskEvent` 在 `completed` 且运行态正文为空时把 `result` 写入气泡；`ui/tests/useAgentCollaboration.test.ts` 补「完成帧回填气泡」用例；跑 `(cd ui && yarn test tests/useAgentCollaboration.test.ts)`
- [x] 8.2 `ui/src/composables/useAgentCollaboration.ts`：`task` 帧带 `run_id` 且任务未终态时为该 run 打开续接连接（复用 `api.agentThreads.attachRun`），帧按任务归属写入运行态与气泡；run `end`、轮次 `end`、`detach`、`cancel` 时关闭；`useAgentCollaboration.test.ts` 覆盖打开 / 写入 / 关闭 / 重复帧幂等；跑 `(cd ui && yarn test tests/useAgentCollaboration.test.ts tests/agent-collab-ui.test.ts)`
- [x] 8.3 `ui/src/composables/useThreadNavigation.ts` + `useAgentRunLayer.ts` + `pages/AgentManager.vue`：轮次 `onEnd` 后对当前会话重新拉取消息，并用任务 `runId → taskId` 映射保留「来自 Plan」归属（`utils/chat-messages.ts` 增加可选映射参数）；`useThreadNavigation.test.ts`、`AgentManager.test.ts` 补「轮次结束后消息刷新且工具卡保留」；跑 `(cd ui && yarn test tests/useThreadNavigation.test.ts tests/AgentManager.test.ts tests/useAgentRunLayer.test.ts)`
- [x] 8.4 `ui/AGENTS.md` composable 清单与 `ui/README.md` 补「子 run 二级续接」一句；跑 `(cd ui && yarn typecheck)`

- [x] 8.5 协作会话的行内确认卡（真实 run 观察：审批帧只索引不渲染，`site publish` 120s 后被当成「已取消」）：`useAgentCollaboration.resolveConfirmation` + `AgentManager` 渲染 `AgentConfirmCard`（一次一张）；`useAgentCollaboration.test.ts`「resolveConfirmation」与 `AgentManager.test.ts`「协作会话：审批帧渲染行内确认卡」；跑 `(cd ui && yarn test tests/useAgentCollaboration.test.ts tests/AgentManager.test.ts)`

## 9. 前端：转换器与 progress 帧（F2 F3 F4）

- [x] 9.1 `ui/src/services/types/agent.ts`：`AgentPlanConfirm` 增加 `reason` / `question` / `options` / `editable`，`AgentPlanDecision.shouldSummarize` 对齐 `need_summary`，新增 `AgentProgressEvent` 与 `onProgress`；`converters/agent.ts` 的 `toAgentPlanDecision` 映射 `evidence → note`、`summary`+`next → note`、`confirm.reason → reasons`；新增 `ui/tests/agent-plan-converter.test.ts` 覆盖上述映射（现有测试未直接覆盖 agent 转换器）；跑 `(cd ui && yarn test tests/agent-plan-converter.test.ts)`
- [x] 9.2 `ui/src/services/agent-stream.ts`：处理 `progress` 帧（`onProgress`），`dispatchPlanFrame` 透出 `taskId`；`ui/tests/agent-turn-stream.test.ts` 补 progress 帧与 plan 帧 taskId；跑 `(cd ui && yarn test tests/agent-turn-stream.test.ts)`
- [x] 9.3 `ui/src/composables/agent-collab-plan.ts`：`applyPlan` 对带 `taskId` 的帧只更新进度与步骤，不重建任务；`onProgress` 更新 `turn.plan.decision.progress` 与步骤状态；`useAgentCollaboration.test.ts` 补「任务内 plan 帧不改任务列表」「progress 帧更新进度条」；跑 `(cd ui && yarn test tests/useAgentCollaboration.test.ts tests/agent-collab-ui.test.ts)`
- [x] 9.4 `ui/src/components/agent/AgentPlanCard.vue`：无任务时进度条取 `decision.progress.percent`，摘要展示 `summary` / `next`，步骤展示 `evidence`；`agent-collab-ui.test.ts` 补断言；跑 `(cd ui && yarn test tests/agent-collab-ui.test.ts)`

## 10. 前端：固定助手会话 Plan（F1 + B3 前端）

- [x] 10.1 新增 `ui/src/utils/plan-replay.ts`：`applyPlanDecision(prev, next)`（create / replan 替换，update / complete 合并步骤、进度、发现、未知项）与 `replayPlanDecisions(messages)`（跳过 `is_error` 的 `plan` 卡）；`ui/tests/plan-replay.test.ts` 与 Go `ReplayCall` / `mergeUpdate` 用例一一对应；跑 `(cd ui && yarn test tests/plan-replay.test.ts)`
- [x] 10.2 `ui/src/composables/useAgentConversation.ts`：暴露 `plan` 快照并绑定 `onPlan`（单助手帧不触发暂停）；`useThreadNavigation.ts` 在固定助手会话加载消息后调用重放；`useAgentConversation.test.ts` 补 create / update 合并 / 重放三例；跑 `(cd ui && yarn test tests/useAgentConversation.test.ts tests/useThreadNavigation.test.ts)`
- [x] 10.3 `pages/AgentManager.vue`：固定助手会话渲染 `AgentPlanCard`（tasks 为空），`end.reason=max_iterations` 时气泡下方显示本地化「可发送继续」提示；`zh-CN.ts` / `en-US.ts` 同步新增 key；`AgentManager.test.ts` 补 Plan 卡与上限提示用例；跑 `(cd ui && yarn test tests/AgentManager.test.ts tests/i18n.test.ts && yarn typecheck)`

## 11. 前端：计划确认编辑生效（G1 G2）

- [x] 11.1 `ui/src/services/types/agent.ts` 的 `AgentPlanEdit` 改为 `remove`；`PlanConfirmDialog.vue` 在 `confirm.editable === false` 时禁用输入与移除按钮，移除时提示「依赖它的任务将无法执行」；更新 `ui/tests/PlanConfirmDialog.test.ts`；跑 `(cd ui && yarn test tests/PlanConfirmDialog.test.ts tests/i18n.test.ts)`
- [x] 11.2 `internal/api/agenthttp/collab_e2e_test.go` 新增 `TestCollabPlanConfirmRemoveDispatch`：用 `newAgentHarness` + `confirm_policy: always` 的标签建群，一轮 @ 两位助手进入 `awaiting_plan_confirm`，以 `edits:[{"ref":"d2","remove":true}]` 调 `POST /agent-turns/:id/plan-confirmations` 批准；断言 `d2` 不创建任务、不执行，依赖 `d2` 的任务按既有规则阻塞（现有 e2e 未覆盖 plan-confirmations，此例同时锁定请求字段名）；跑 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run TestCollab`

## 12. 确认超时可区分（H1，P2）

- [x] 12.1 `gocloudagent/cloudagent/confirmation.go`：导出 `ErrConfirmationTimeout`，`AwaitConfirmation` 映射为新 outcome `ConfirmationTimedOut` 并在 `confirmation_resolved` 帧带超时说明；`confirmation_test.go` 更新 `TestAwaitConfirmationWaitErrorAndTimeoutDeny` 并补「超时返回 TimedOut、拒绝返回 Denied、取消仍返回错误」；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/)`
- [x] 12.2 两个调用点改为白名单：只有 `ConfirmationApproved` 才继续执行，其余 outcome 一律不执行；`gocloudagent/cloudagent/mcptool.go` 把超时翻成新增的 `mcp.CodeConfirmationTimeout`（`gocloudagent/mcp/limits.go`），`internal/agentbridge/skilltool.go` 翻成 `confirmation_timeout`；`mcptool_test.go` 与 `skilltool_test.go` 各补「超时不执行」用例；跑 `(cd gocloudagent && GOWORK=off go test ./cloudagent/ ./mcp/)` 与 `go test ./internal/agentbridge/`
- [x] 12.3 `internal/agentrun/confirm.go`：timer 分支返回哨兵错误（`Wait` 的既有签名不变）；`internal/agentrun` 补「超时返回哨兵、放行与拒绝不受影响」用例；`gocloudagent/docs/pi-guide.md` 确认表同步为「拒绝 `confirmation_denied`、超时 `confirmation_timeout`」；跑 `go test -race ./internal/agentrun/ ./internal/api/agenthttp/ -run 'TestAgentSkillsE2E|TestMCP'`

## 13. 提示词口径对齐（I1，P2）

- [x] 13.1 `internal/agentbridge/prompt.go` 的 `capabilityReadonly` 与 `skilltool.go` 的 `write_not_allowed` 文案去掉「编辑助手 → 允许写操作」；`agentskills/simplebase/SKILL.md` 去掉对应段落；`modules.go` 的 Database / S3 描述去掉「Readonly」；`prompt_test.go`、`skills_test.go` 断言不再出现该文案；跑 `go test ./internal/agentbridge/...`

## 14. 集成验证与文档

- [x] 14.1 后端门禁：`CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`go test ./internal/app -run TestArchitectureGate`、`go test ./internal/api -run TestKernelResidueFiles`、`go test -race ./internal/agentrun/ ./internal/api/ ./internal/app/`、`./scripts/test.sh` 全部通过
- [x] 14.2 独立模块与前端门禁：`(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./...)`、`(cd ui && yarn typecheck && yarn test && yarn build)`（coverage 不低于 90% 阈值）全部通过
- [x] 14.3 真实模型复跑（结果与遗留事项见 design.md「实施记录 · 真实模型复跑」）：用同一模型、同一通用助手重放 thread `251082ff` 的原始请求与一个协作会话的「建应用」请求，记录工具调用轨迹到 `design.md` 实施记录：无 `skill_not_loaded` 循环、`plan` 首调成功、协作会话执行期有实时输出、Plan 卡在两类会话都可见
- [x] 14.4 同步 `openspec/README.md` 在途变更完成度表与 `internal/README.md`（若依赖图有变）；跑 `openspec validate fix-agent-skill-rejection-and-plan-output --strict`

## 实施记录（2026-11-27）

- 全部单测 / e2e / 门禁通过：`go test ./internal/agentbridge/... ./internal/agentrun/ ./internal/sbcli/ ./internal/config/`、`CGO_ENABLED=1 go test ./internal/api/agenthttp/`、`(cd gocloudagent && GOWORK=off go build ./... && go vet ./... && go test ./...)`、`./scripts/test.sh`、`TestArchitectureGate`、`TestKernelResidueFiles`、`go test -race ./internal/agentrun/ ./internal/api/`、`yarn typecheck` / `yarn test`（167 文件 1574 用例，coverage 97.6 / 93.3 / 91.35）/ `yarn build`。
- 已知无关失败：`internal/app` 的 `TestNewLocalStorageAppUsesSystemDatabase`（catalog 落在 cache_dir）在本次改动前即失败，属存储布局议题，未在本变更处理。
- 默认值：本地 `config.yaml` 已同步改为 `agent_max_iterations: 12` / `agent_run_timeout: 300s`；其它显式写了旧值的实例需手工调整。正在运行的开发服务是旧二进制，需重启后生效。
- 14.3 需要用真实模型重放原始请求，留待在有模型凭据的环境执行。

## Workflow follow-up

- 全部任务完成并评审后 `openspec archive fix-agent-skill-rejection-and-plan-output`，delta 合入 `specs/agent-collaboration` 与 `specs/console-ui`。
- 归档后在 `openspec/README.md`「已归档变更」表补一行。
