# Design

依据：`openspec/changes/fix-agent-skill-rejection-and-plan-output/proposal.md`（动机）与两份 delta spec（要求）。本文只写现状、取舍与落点。

## Context

### 现状与证据（2026-11-26 核对，HEAD `14d2283` + 未提交改动）

出问题的 run：thread `251082ff-7cb1-40a6-8362-d1c760f95c72`，run `20368118-284b-48cf-9d47-444a0549df3d`，module=`general`，8 轮模型调用、18 次工具调用、`reason=max_iterations`。后端日志（`backend.log` L239–L573）里 10 次调用以 `skill_not_loaded` 被拒：`s3 list`、`s3 ls`、`s3 bucket`、`s3 object`、`project get`、`--help`、`s3 --help`；首轮 `plan` 调用 `is_error=true`（trace_log 关闭，取不到参数）。

| ID | 层 | 问题（已用代码阅读 + 一次性探针核实，探针未入库） |
| --- | --- | --- |
| A1 | agentbridge | `Prompt(IDs())` = 14462 字符，`truncateSkill` 截到 8192，切在 `gofunction.md` 中间；kv / logs / project / s3 / sandbox / site 文档对通用助手不可见，但 `AllowArgv` 全放行 |
| A2 | agentbridge | `Prompt(ids)` 在 ids 非空时**不注入顶层索引** `SKILL.md`（调用约定、`--file -`、模块→命令对照表） |
| A3 | agentbridge | 模块已加载但命令名写错也返回 `skill_not_loaded`「当前回合没有加载该命令」，模型据此继续猜 |
| A4 | sbcli | CLI 无 `--help` / `help`（`--help` 被当成需要取值的 flag），`unknown command` 不列可用命令 |
| B1 | gocloudagent/plan | 单助手（无群约束）路径拒绝常见写法：`status: completed / in-progress / todo`、步骤缺 `id`、`name` 代替 `title`、dispatch 缺 `target_id`，全部 `invalid_plan` |
| B2 | gocloudagent/plan | 失败消息不列允许取值；已有计划时 `create` 直接覆盖（群任务里会让界面任务列表被改写） |
| B3 | agentrun / ui | `replayPlan` / 前端重放不区分失败与成功的 `plan` 调用 |
| B2b | gocloudagent/plan | 真实 run 复跑确认：群任务里子助手用 `create` 只写 steps 不写 dispatches，被严格校验拒成 `routing_failed: plan has no dispatch`——这就是 thread `251082ff` 首个 `plan` 失败的真实原因 |
| A3b | agentbridge | 模型把整条命令塞进 `argv[0]`（`["database list --limit","20"]`），复跑里 3 次 `usage` 后才自纠 |
| E3 | ui | 协作会话的工具确认卡从未渲染：`collab.confirmationList` 只索引不消费，`site publish` 在 thread `251082ff` 里 120s 后被当成「已取消」 |
| C1b | gocloudagent/cloudagent | 收尾调用撞到 `max_tokens` 时整段丢弃（复跑里三次收尾都丢了） |
| C1 | gocloudagent/cloudagent、config | 达到上限只追加一句「已达到工具调用上限（8 次）」（实为模型调用轮数），模型没有收尾机会；云端默认 8 低于 CLI 默认 12；`agent_run_timeout` 180s 与 120s 确认窗口叠加容易直接 `timeout` |
| D1 | gocloudagent/agentcore | 文本协议 + 流式：回复以说明文字开头时进入 `textMode`，其后的 `TOOL_CALL` 行被当作正文转发，`flush` 不再解析 → 工具调用丢失（已用单测复现：`frames=2 tool_calls=0`） |
| D2 | gocloudagent/agentcore | `emitToken` 丢弃「正文 + 工具调用」同帧的正文（文本协议与非流式路径的说明文字永远不显示、不落库） |
| D3 | gocloudagent/agentcore | 文本协议历史回放把 eino `[]ToolCall`（`id/type/function{name,arguments-string}` 原样 JSON）当作 `TOOL_CALL` 行，与协议规定的 `{"name","arguments"}` 不一致 |
| E1 | agentrun | `collabGroupRunner.RunTask` 只把审批帧回传轮次流；子 run 的 token / 工具帧既不进轮次流也不进 run 事件环（`ReplayRunEvents` 对子 run 返回 gap） |
| E2 | ui | 二级续接从未实现；`applyTaskEvent` 的 `result` 不写入气泡；轮次 `onEnd` 不刷新消息 → 执行中与结束后气泡都是空的 |
| F1 | ui | `useAgentConversation.bindHandlers` 未绑定 `onPlan`（探针：`onPlan` 为 `undefined`），后端已发出的 `plan` 帧被丢弃 |
| F2 | ui | `toAgentPlanDecision` 读 `note` / `reasons` / `should_summarize`，后端是 `evidence` / `summary`+`next` / `confirm.reason`+`question`+`options`+`editable` / `need_summary` → 进度摘要、步骤证据、确认原因永远为空 |
| F3 | ui | `agent-stream.ts` 不处理 `progress` 帧 |
| F4 | ui | `applyPlan` 对任何 `plan` 帧都按 dispatches 重建任务列表，任务内助手的 `create` 帧会把真实任务列表换成占位任务 |
| G1 | ui ↔ group | 弹窗提交 `edits[].drop`，`plan.Edit` 的字段是 `remove` → 「移除任务」静默无效，被移除的任务照常执行 |
| G2 | ui | `confirm.editable=false` 时编辑控件未禁用，提交后才报错 |
| H1 | cloudagent / agentrun | 确认超时与用户拒绝同为 `confirmation_denied`「已取消」 |
| I1 | agentbridge | `capabilityReadonly`、`write_not_allowed` 文案、`SKILL.md` 引用不存在的「编辑助手 → 允许写操作」开关；`Modules()` 仍声称 Database / S3 只读 |

### 约束

- 不新增依赖；不改公开 API 路径、错误信封形状、SSE 帧类型集合（`openspec/config.yaml`）。
- `gocloudagent` 不得 import 根模块；`agentrun` 不 import `api*` / Echo；新增业务 handler 只进 `api/<context>http`；`TestArchitectureGate` 必须通过。
- dev 双实现（`simplebase dev` / `sbdev.py`）不在本次范围，CLI 帮助改动不得触碰 `dev` 子命令的校验文案与记账名。

## Goals / Non-Goals

**Goals:**

- 通用助手拿得到全部已加载模块的完整文档与索引；命令被拒时一次就能自纠。
- `plan` 在单助手会话里对常见写法稳健，失败时错误可操作。
- 迭代预算耗尽有体面收尾；文案与默认值和 CLI 口径一致。
- 文本协议下说明文字与工具调用都正确产出（云端与 CLI 共享）。
- 群轮次执行期间与结束后，界面输出与落库一致；固定助手会话能看到 Plan。
- Plan 确认里的移除 / 编辑真正生效。

**Non-Goals:**

- 不改群引擎状态机、迁移表与栅栏决策规则（仅为「再规划预算耗尽」加一个不判失败的守卫）；不改审批权限与委托令牌逻辑。
- 不把内容帧落库到轮次事件表；不新增 SSE 帧类型。
- 不做按需读取技能文档的 `skill_read` 工具（见 Decisions 1 的备选）。
- 不改 CLI（`gocloudagent/cli`）自己的循环与收尾文案；CLI 只因共享 `agentcore` 而受益。
- 不处理「确认等待期间暂停 run 超时计时」（见 Open Questions）。
- 不改 `complete-home-starter-delivery` 在途变更里的阶段白名单议题。

## Decisions

### 1. 技能注入：索引 + 已加载模块全文，上限只作为守卫

`agentskills.Prompt(ids)` 始终先注入顶层索引，再按 ids 顺序拼接参考文档；`MaxChars` 提到 32768，`truncateSkill` 仍作为最后防线。新增守卫单测「全部模块 + 索引不超限」，并把现有按文档的上限拆成独立常量（单文档 8192 字符），避免上限提高后放松单文档约束。

- 备选 A：只注入索引 + 按需 `skill_read` 工具（pi-guide 曾描述）。否决：每读一个模块多消耗一轮迭代，而本次问题正是迭代预算被浪费。
- 备选 B：保持 8192，按助手类型裁剪。否决：通用助手需要跨模块能力，裁谁都会重现「放行了却没文档」。
- 代价：通用助手每轮提示词增加约 6K 字符；仅 module=general 受影响。

### 2. 拒绝分类：模块未加载 → `skill_not_loaded`，命令名不存在 → `usage`

`agentskills` 导出 `Commands(ids)`（已加载模块的放行命令，去重排序）与 `ModuleOf(resource)`（命令名 → 模块）。`execSimplebase`：

- `ModuleOf(argv[0])` 命中且该模块不在已加载列表 → `skill_not_loaded`，消息列出已加载模块；
- 其余未命中 → `usage`，消息列出 `Commands(skills)`。

不新增错误码（沿用既有 `usage`），信封形状不变。另外 `execSimplebase` 在校验前把 `argv[0]` 按空白拆开（只拆首段、不动以 `-` 开头的段），`["database list --limit","20"]` 这类常见写法不再先被拒一轮；`--statement` 等取值参数不受影响。CLI 侧在 `sbcli.RunIO` 之前处理 `--help` / `help` / 无子命令：输出资源与子命令清单（来自 `dispatch` 表），`unknown command` 附最近似的资源列表；`dev` 子命令文案不动。

### 3. `plan` 容错放在 `gocloudagent/plan`，宿主无关

归一化属于 plan 包职责（CLI 与云端共用）：

- `Normalize`：状态同义词表（completed / complete / finished → done；in-progress / inprogress / running / active / doing → in_progress；todo / not_started / new → pending；skipped / canceled → skipped；failed / error / stuck → blocked）；缺 id 的步骤按 `s1..` 编号；`Step` 增加 `UnmarshalJSON` 接受 `name` / `description` / `step` 作为 `title`。
- 无群约束时：缺 `target_id` 的 dispatch 丢弃（单助手没有可指派对象）；有群约束时保持 `invalid_plan`。
- 已有计划时 `create`：有群约束且不带 dispatches → 按 `update` 处理（记录步骤 / 进度正是本意）；有群约束且带 dispatches → `invalid_plan` 提示改用 `replan`；无群约束 → 允许替换（同会话换目标属正常）。
- 失败消息列出允许取值。
- 重放：`planCallArguments` 跳过 `content` 以错误信封开头的卡片；前端重放同口径。

### 4. 迭代收尾：一次无工具调用，落在 `cloudagent.Runtime`

`consumeEvents` 捕获 `adk.ErrExceedMaxIterations` 后，由 `finishRun` 之前的收尾步骤用本轮已登记的工具卡片构造一段文字纪要（每条截断 1500 字符、总量 12000 字符），追加一条「预算已用尽，请给出结论 / 未完成事项 / 下一步」的用户消息，调用一次不带工具的 `Generate`（`MaxTokens` 600）。取消 / 超时不触发。结论被 `max_tokens` 截断时仍采用已生成正文（总比没有尾段好）。`Reason` 保持 `max_iterations`，正文追加替换现有「已达到工具调用上限（N 次）」。文案改为「模型调用轮数」。

默认值：`defaultAgentMaxIterations` 8 → 12（与 CLI 一致），`defaultAgentRunTimeout` 180s → 300s；`config.example.yaml` 注释同步。群轮次：`RunTask` 在子 run `Reason == max_iterations` 时置 `NeedReplan`，由既有 `MaxReplans` 预算约束。注意 `step()` 现在把「任务完成但请求再规划、预算已耗尽」也走 `replan()` → `errReplanLimit` → 轮次 `replan_failed`；这个路径以前很少走到，本次会变常见，因此在 `step()` 调 `replan` 前加一个守卫：任务已完成且 `canReplan` 为假时不回栅栏、不判失败（失败任务的既有收尾规则不变）。这只是守卫，不改状态机与迁移表。

### 5. 文本协议修复在 `agentcore`（CLI 共享）

- `streamPump`：`textMode` 下继续检测行首 `TOOL_CALL` 标记（允许跨帧拼接）；标记之前的文字照常转发，标记起进入缓冲，`flush` 用 `ParseAssistant` 解析为工具调用。只在空白后出现标记时判定，避免误伤正文里的词。
- `emitToken`：非流式与文本协议消息同时带正文与工具调用时，正文去掉 `TOOL_CALL` 行后照常发出并累积；原生流式分片行为不变（现有 `TestEmitTokenSkipsEmptyAndToolCallMessages` 改写为新口径）。
- `schemaToChat`：助手历史消息按协议每行一个 `TOOL_CALL {"name":...,"arguments":<原样 JSON>}`，不再序列化 eino 结构。

### 6. 群轮次实时输出：复用 run 事件缓存 + 二级续接

`collabGroupRunner.RunTask` 在调用 `StartRun` 前 `AppendEvent(runID, run 帧)`，子 run 的每个事件按序 `AppendEvent` 进该 run 的事件环，结束后写 `usage` 与 `end`；审批帧继续走轮次流（持久化、断线可见）。`task` 帧已带 `run_id`（`OnRunID` 时发布，先于任何内容帧）。

协作会话的审批帧此前只进 `confirmations` 索引、没有任何组件消费，所以补上 `resolveConfirmation` 与 `AgentManager` 里的行内 `AgentConfirmCard`（一次一张，按到达顺序），确认走既有 `POST /agent-runs/:id/confirmations/:callId`。

前端：`useAgentCollaboration` 在 `task` 帧带 `run_id` 且任务未终态时，为该 run 打开一条续接连接（复用 `api.agentThreads.attachRun`），帧按该任务归属写入运行态与气泡；run `end` / 轮次 `end` / `detach` 时关闭。`applyTaskEvent` 在 `completed` 且正文为空时回填 `result`。轮次 `onEnd` 后刷新当前会话消息，并用任务 `runId → taskId` 映射保留「来自 Plan」归属。

- 备选 A：把内容帧作为「临时帧」广播进轮次流。否决：`broker.publish` 必落库，token 级帧会灌满 `sys_agent_turn_events`，且要改 `group` 包契约（`Event` 注释明确「内容帧走 run 事件缓存」）。
- 备选 B：仅靠任务完成帧的 `result`。否决：执行期间仍无输出，且 `result` 有长度上限。

### 7. 固定助手会话的 Plan：前端重放，不加接口

`useAgentConversation` 持有 `plan` 快照并绑定 `onPlan`（create / replan 替换，update / complete 合并），`useThreadNavigation.loadThreadMessages` 对固定助手会话调用 `utils/plan-replay.ts` 从历史工具卡片重放。合并规则镜像 `plan.ReplayCall` / `mergeUpdate`，用例与 Go 侧一一对应。`AgentPlanCard` 在无任务时以 `decision.progress.percent` 驱动进度条，展示 `summary` / `next` 与步骤 `evidence`。

- 备选：新增 `GET /agent-threads/:id/plan`。否决：约束「不改公开 API 路径」，且重放所需的全部信息已在消息的工具卡片里。

### 8. 计划确认编辑：以前端改字段为准，后端 e2e 锁定

`AgentPlanEdit` 改为 `remove`，`PlanConfirmDialog` 在 `confirm.editable === false` 时禁用输入与移除按钮；`collab_e2e_test.go` 增加「带 `remove` 批准后该任务不执行」用例，锁定字段名。

### 9. 确认超时：Waiter 返回哨兵错误，调用点改白名单

`cloudagent` 增加导出的 `ErrConfirmationTimeout`，`ConfirmationWaiter.Wait` 超时时返回它；`AwaitConfirmation` 映射为新 outcome `ConfirmationTimedOut`。两个调用点（`agentbridge` 的 CLI 工具、`cloudagent` 的 MCP 工具）当前都是 `switch outcome { case Unavailable…; case Denied… }` 的黑名单写法，新增枚举值会直接落到「继续执行」——因此同时改成白名单：只有 `ConfirmationApproved` 才执行。CLI 工具信封为 `confirmation_timeout`，MCP 工具为新增常量 `mcp.CodeConfirmationTimeout`。`agentrun.ConfirmHub.Wait` 的 timer 分支改返回该哨兵（签名不变）。`pi-guide.md` 的确认表同步。

### 10. 提示词口径

只删改文案：`capabilityReadonly` / `write_not_allowed` 不再指向开关；`SKILL.md` 去掉「只读助手…开启」段；`Modules()` 描述去掉「Readonly」。`PromptParts.Writable` 与 `stripWritePermissions` 逻辑不动（cron 只读主体仍依赖）。

### 修复落点

| ID | 落点 | 依据 |
| --- | --- | --- |
| A1 A2 | `internal/agentbridge/agentskills/skills.go` + `skills_test.go` | 技能文档加载与前缀表归 agentskills |
| A3 | `internal/agentbridge/agentskills/skills.go`（导出命令表）、`internal/agentbridge/skilltool.go`（分类拒绝） | 命令语义唯一事实来源在宿主 |
| A4 | `internal/sbcli/run.go` + `cli_test.go` | CLI 入口 |
| B1 B2 | `gocloudagent/plan/{validate.go,tool.go,types.go}` + 测试 | plan 包宿主无关，CLI / 云端共用 |
| B3 | `internal/agentrun/plan_tools.go`（Go 重放）、`ui/src/utils/plan-replay.ts`（前端重放） | 重放分别服务模型历史与界面 |
| C1 | `gocloudagent/cloudagent/runtime.go`（收尾）、`internal/config/{config.go,defaults.go,config.example.yaml}`（默认值）、`internal/agentrun/group_runner.go`（再规划标记）、`gocloudagent/group/engine_exec.go`（预算耗尽守卫） | 运行循环归 Runtime；默认值归 config；任务结果语义归 agentrun；再规划预算归引擎 |
| D1 D2 D3 | `gocloudagent/agentcore/{model_stream.go,stream.go,model.go}` | 模型协议适配，CLI 共享 |
| E1 | `internal/agentrun/group_runner.go` | run 事件环归应用服务（`run_events.go` 注释） |
| E2 F1 F3 F4 | `ui/src/composables/{useAgentCollaboration.ts,agent-collab-events.ts,agent-collab-plan.ts,useAgentConversation.ts,useThreadNavigation.ts,useAgentRunLayer.ts}`、`ui/src/services/agent-stream.ts` | 帧分发留 agent-stream，生命周期留 composable |
| F2 | `ui/src/services/converters/agent.ts`、`ui/src/services/types/agent.ts` | snake_case → camelCase 唯一入口 |
| G1 G2 | `ui/src/components/agent/PlanConfirmDialog.vue`、`ui/src/services/types/agent.ts`、`internal/api/agenthttp/collab_e2e_test.go` | 后端契约不变，前端对齐并加 e2e |
| H1 | `gocloudagent/cloudagent/confirmation.go`、`internal/agentrun/confirm.go` | 确认编排在 cloudagent，等待表在 agentrun |
| I1 | `internal/agentbridge/{prompt.go,modules.go}`、`agentskills/simplebase/SKILL.md` | 提示词与模块目录归 agentbridge |
| 文档 | `gocloudagent/docs/pi-guide.md`、`openspec/README.md` 在途表 | 文档随实现同步 |

## Risks / Trade-offs

- [通用助手提示词变长约 6K 字符] → 只影响 module=general；守卫单测限制上限；文档继续膨胀时再立项按需读取。
- [收尾调用多一次模型请求] → 只在 `max_iterations` 触发，`MaxTokens` 600；取消 / 超时不触发。
- [默认轮数与时限放宽拉长单次 run] → 仍受 `agent_run_timeout` 约束；显式写在 `config.yaml` 的实例不受影响，实施记录注明。
- [子 run 事件环 2000 帧上限，长任务重连可能 `stream_gap`] → 与固定助手会话同一降级口径：提示刷新，轮次结束后以落库消息为准。
- [二级续接每个运行中任务一条额外 SSE] → 并发默认 1，同时最多一条；并发 >1 时按任务数，连接随 run `end` 关闭。
- [文本协议标记检测误判正文含 `TOOL_CALL`] → 协议本就禁止；只在空白后出现标记时判定，并补「正文提到 TOOL_CALL 但不在行首」的用例。
- [`usage` 语义扩展到「未知命令」] → `usage` 本就是 argv 校验失败码；e2e 新增用例锁定两种拒绝的码与消息。
- [移除任务真正生效后，依赖被移除任务的下游会被阻塞] → 这是既有引擎语义（`markBlocked`），弹窗在移除时提示「依赖它的任务将无法执行」。
- [新增确认 outcome 若漏改调用点，超时后会执行破坏性命令] → 调用点统一改成「仅 `ConfirmationApproved` 执行」的白名单，并在 `mcptool_test.go` / `skilltool_test.go` 各补「超时不执行」用例；该组任务不与其它组共享合入点。

## Migration Plan

1. 合并顺序：技能注入与拒绝分类 → plan 容错 → 迭代收尾与默认值 → agentcore 文本协议 → 群轮次事件环 → 前端（实时输出、Plan、确认编辑）→ 确认超时 → 文案。
2. 无数据迁移、无 schema 变更；回滚即还原代码。默认值回滚只需在 `config.yaml` 显式写回 `agent_max_iterations: 8` / `agent_run_timeout: 180s`。
3. 实施完成后在 `design.md` 末尾追加「实施记录」：单测 / e2e / 前端门禁结果，以及用真实模型复跑 thread `251082ff` 的原始请求得到的工具调用轨迹（对照本次日志）。

## 实施记录

### 单测与门禁（2026-11-27）

- 通过：`go test ./internal/agentbridge/... ./internal/agentrun/ ./internal/sbcli/ ./internal/config/`、`CGO_ENABLED=1 go test ./internal/api/agenthttp/`、`./scripts/test.sh`、`TestArchitectureGate`、`TestKernelResidueFiles`、`go test -race ./internal/agentrun/ ./internal/api/`、`(cd gocloudagent && GOWORK=off go build ./... && go vet ./... && go test ./...)`、`(cd ui && yarn typecheck && yarn test && yarn build)`（167 文件 1574 用例，coverage 97.6 / 93.3 / 91.35）。
- 已知无关失败：`internal/app` 的 `TestNewLocalStorageAppUsesSystemDatabase`（catalog 落在 cache_dir）在本次改动前即失败，属存储布局议题，未在本变更处理。
- 默认值：本地 `config.yaml` 已同步改为 `agent_max_iterations: 12` / `agent_run_timeout: 300s`；其它显式写了旧值的实例需手工调整。正在运行的开发服务是旧二进制，需重启后生效。

### 真实模型复跑（14.3，2026-11-27）

环境：新二进制 + 隔离实例（`:18080`，独立 data/cache），DeepSeek（`.env` 的默认供应商），原始请求文本取自 thread `251082ff`（项目 `3bcftx73`，415 字，建销售看板）。协作会话、`#通用` 群、不点名助手。

| 轮次 | 配置 | 结果 |
| --- | --- | --- |
| 1 | provider 超时默认 60s | 3 个子 run 全部 `reason=timeout`（109s / 200s / 155s）——不是 run 时限，而是单次模型请求超过 60s 被网关切断（写云函数 / 页面的长生成） |
| 2 | `SIMPLEBASE_LLM_PROVIDER_TIMEOUT=300s` | 轮次 `done`，481s；3 个子 run（2 次有界再规划），`progress` 帧 3 条，`end.reason=done` |

对照验收口径：

- 无 `skill_not_loaded` 循环：两轮共 80+ 次 CLI 调用，命令名全部正确（`object list` / `schema show` / `schema rows` / `database get` …）。唯一的拒绝是轮次 2 开头 3 次 `usage`（模型把整条命令塞进 `argv[0]`），下一轮即自纠；随后实现里加了 `argv[0]` 拆分，这类写法不再被拒。
- `plan` 首调成功：子 run 的 `create`（只带 steps）被归一为 `update`，`plan` 帧 7 个步骤；之前这里直接 `routing_failed`。
- 执行期实时输出：第 3 个子 run 执行中读 `GET /agent-runs/:id/events?after=0`，依次回放 `run` → 402 个 token 帧（716 字说明文字）→ 26 次 `tool_call`/`tool_result`，顺序正确；已结束超过 2 分钟的 run 返回 `stream_gap`（设计口径）。
- Plan 卡：协作会话由既有 Plan 卡渲染（`plan` 帧 7 条）；固定助手会话的 Plan 卡由 `AgentManager.test.ts`「固定助手会话：从历史重放 Plan 卡」覆盖。
- 迭代收尾：三个子 run 都到了 12 轮上限并触发再规划，说明收尾 + 再规划链路在真实模型上跑通；该二进制里收尾因 `max_tokens` 丢失（已在代码里修复并由单测锁定）。

复跑暴露、本变更未处理的事项（另开变更）：

1. **provider 默认超时 60s** 对会写代码的助手太短：`SIMPLEBASE_LLM_PROVIDER_TIMEOUT` 需 ≥180s（`internal/config/env.go` 注释已有提示）。是否给 Agent 流式请求单独放宽，属 `llm-gateway` 能力的行为变化。
2. **再规划后的子 run 从头盘点资源**（`database list` / `site status` / `schema show` / `function get` …用掉约 8 轮）：上一子 run 的工具纪要没有进入下一任务的上下文，长任务因此更容易撞轮数上限。
3. **云函数运行时访问本项目 `/v1` 需要鉴权**：模型花了大量轮次探测无鉴权路径（全部 401）。这是产品限制，技能文档应直接说明，避免模型反复试错。

## Open Questions

- 确认等待期间是否暂停 `agent_run_timeout` 计时（当前 120s 确认窗口计入 180s/300s 时限）。会改变超时与停机语义，另开变更；本次以放宽默认时限缓解。
- 子 run 是否需要 `thinking` / `tool_progress` 心跳帧。不影响契约与任务拆分，可在后续按需补到 `RunTask`。
