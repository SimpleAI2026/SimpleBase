# Design

## Context

- 执行内核是外部 ACP Agent（本机 `codex-acp`）。协议客户端目前是 `gocloudagent/acp` 内基于标准库的手写实现：线格式、id 匹配、超时与队列都由自己维护，没有第三方 ACP SDK，也没有 npm 依赖。
- `acp.Runner.openSession` 向适配器声明 `elicitation: {form: {}}`，但 `handler` 没有 `elicitation/create` 分支（落到 default 返回 `null`），`onPermission` 对一切权限请求选 `reject_*`。适配器一旦向用户提问，只能拿到空结果或拒绝。
- 失败路径：`group.runOne` 在 `res.Failed` 时落 `TaskFailed`，只有 `isTransientRunCode` 命中的错误码才直接判轮次失败；其余返回 nil，`settle` 见 `anyFailed` 就 `replan`。再规划预算耗尽后 `handoverHuman` 写入固定文案「自动执行失败且再规划次数已用完」，真正的 run 错误码被吞掉。
- 本机实测（codex-cli 0.177.4）：`codex --acp` 与 `codex acp` 都不是有效入口，ACP 入口由独立的 `codex-acp` 二进制提供。本次不把「argv 直连 codex」当作目标，入口保持 `codex-acp`。
- 现有 ACP 客户端是手写的：`conn.go` 负责 JSON-RPC 分帧、id 匹配、通知队列与反向请求，`protocol.go` 只登记 7 个客户端方法与 2 个反向方法。生态里有 `github.com/coder/acp-go-sdk v0.20.0`（对应 ACP schema 1.34.1，Apache-2.0），提供类型化请求/响应和 elicitation 类型；仓库内 `thirdparty/kora` 用同版本接入 ACP，可作为对照实现。
- 现有确认机制（`cloudagent.AwaitConfirmation` + `agentrun.ConfirmHub` + `POST /agent-runs/:runID/confirmations/:callID`）已经证明「阻塞等待 + 事件 + 接口放行」可行，本次提问复用同一形状，但语义不同（不是授权，而是取内容）。

## Goals / Non-Goals

**Goals**

1. codex 需要用户输入时，run 停下来等人，事件与界面明确可见；回答后同一个 run 继续，不重跑、不新建 run。
2. 无论执行内核是否原生支持提问，能力都在（宿主 `ask_user` 工具兜底）。
3. 子 run 失败不再被再规划预算掩盖；预算只服务计划级缺陷。
4. ACP 客户端改用维护中的 Go SDK，协议能力（提问、未知扩展）由类型化实现承接；入口仍是本机 `codex-acp`，不引 npm、不经 shell；不可用时错误可操作。

**Non-Goals**

- 不实现模型流、工具调度或本机工具（仍在执行内核里）。
- 不新增 run / 轮次终态，不新增数据表或列。
- 不把等待回答设计成可跨进程重启恢复的待办：ACP 子进程随 run 结束回收，重启后问题已失去上下文。
- 不改 `POST /agent-runs/:runID/confirmations/:callID` 的授权语义。

## Decisions

### D1 双通道提问，事件同形

- **ACP 原生通道**：应答 `elicitation/create`（`mode=form`）。这是 ACP 已声明的能力，适配器支持时零额外依赖。
- **宿主工具通道**：run 级 MCP 工具 `ask_user`，入参 `{question, options?: [{id,label,description?}], allow_free_text?, context?}`，出参 `{answer?, option_id?, declined?, timed_out?}`。工具只读、无副作用，登记在 `agentbridge` 的 run 级 MCP 工具集里，权限分类为 `read`。
- 两个通道都汇到同一个等待表与同一对事件（`question_required` / `question_resolved`），上层（agentrun / API / UI）不区分来源。

理由：codex 的原生提问能力随版本变化，且本机版本无法确认；`ask_user` 工具由我们控制协议与超时，能保证行为稳定，而原生通道在新版本可用时自动获得更好体验。

### D2 ACP 层的类型与应答

```go
// acp/question.go
type Question struct {
    CallID        string
    Title         string   // 工具标题或表单标题
    Body          string   // 问题正文（来自 tool title / schema description）
    Options       []QuestionOption
    AllowFreeText bool
    Multi         bool
}
type QuestionOption struct{ ID, Label, Description string }
type Answer struct {
    Text     string
    OptionID string
    Declined bool
}
type QuestionHandler func(ctx context.Context, q Question) (Answer, error)
```

- `RunnerConfig.OnQuestion QuestionHandler`：为 nil 时立即回 `decline`（headless / 无人值守）。
- `handler` 新增 `MethodElicitationCreate`：
  - `requestedSchema.properties` 取第一个键（文档顺序，参考 kora 的 `firstJSONKey`）；纯文本答案放该键下，`action=accept`；JSON 对象视为整份表单。
  - 拒绝回 `{"action":"decline"}`；取消回 `{"action":"cancel"}`。
  - `mode != form`、缺 `toolCallId` 或键为空 → 直接 `decline` 并 warn。
- `session/request_permission` 增加提问分流：`Profile.IsQuestion(update ToolCallUpdate) bool`（默认 false）。命中的请求按选项等待用户选择（答案匹配 `optionId` 或选项名），未命中维持现有策略。
- `Runner.Close` / `Cancel`：所有待答请求回 `cancelled`，`OnQuestion` 的 ctx 被取消，阻塞的 goroutine 退出。与现有 `killAfterGrace` 一致，不额外等待。

### D3 cloudagent 事件、计时与透传

- `cloudagent.Event` 增补提问字段：`QuestionID`（= callID）、`Options []EventOption`、`AllowFreeText bool`、`Answer string`、`Resolved *bool`。新增帧类型 `question_required` / `question_resolved`；已有帧形状不变。
- `Runtime.Questions QuestionWaiter`（新端口，宿主注入），经 `ExecutorInput.Questions` 传到 `acp.RunnerConfig.OnQuestion`。
- `Runtime` 的事件收集器在 `question_required` 时调用 `idleClock.enterWait()`，在 `question_resolved` 时 `exitWait()`；实现上复用 `enterTool/exitTool` 的 inflight 计数，避免新增状态。硬上限不延长（超时由 `agent.question_timeout` 单独约束）。
- 提问超时：`QuestionWaiter` 返回 `ErrQuestionTimeout`；执行器把 `question_timeout` 作为工具结果/elicitation 答复回给模型，run 继续。**不**进入 `wrapACPError` 的错误映射。
- 未配置 `Questions`（如 CLI 或测试）时，`OnQuestion` 为 nil → 立即 decline，并在事件里给出 `question_unavailable` 说明。

### D4 等待表 QuestionHub 与用例

`agentrun.NewQuestionHub()` 镜像 `ConfirmHub`：

- `Ask(ctx, runID, callID, initiator, q, timeout) (acp.Answer, error)`：登记 → 等待 → 超时/取消回收；超时返回 `ErrQuestionTimeout`，取消返回 ctx 错误。
- `Prepare(runID, callID, initiator)`：在事件发出前登记，消除「问题先到、登记后到」竞态。
- `Answer(runID, callID, answer, caller) error`：主体校验（initiator 为空或与 caller 一致）、只放行一次；未知 key 返回 `ErrQuestionNotFound`，run 已结束返回 `ErrQuestionExpired`。
- `DropRun(runID)`：run 收尾时清空该 run 的所有待答项（与 `ConfirmHub.DropRun` 相同的 BUG-B4 教训）。

`Service.AnswerQuestion(ctx, projectID, principal, runID, callID, answer)` 负责：读取 run 校验项目归属与状态 → 主体校验 → `hub.Answer` → 返回。与 `ResolveConfirm` 同层，不进 `agenthttp`。

### D5 API 与事件续接

```
POST /agent-runs/:runID/questions/:callID
body: {"action": "submit" | "decline", "answer": "...", "option_id": "..."}
resp: {"ok": true, "action": "submit"}
```

- 权限与确认一致：写权限 + run 发起人或项目管理员；错误码 `question_not_found`（404）、`question_expired`（409）、403 用于主体不符。
- `question_required` / `question_resolved` 与其他 run 事件一样进事件环，`GET /agent-runs/:runID/events?after=` 可回放；断线重连先拿到未回答的问题，再续后续帧。
- 群轮次：`collabGroupRunner` 在事件回调里把 run 级 `question_required` 映射为轮次帧 `question`（`task_id`、`run_id`、`call_id`、问题内容），`question_resolved` 再发一次同类型帧并带 `resolved=true`。**不**改变轮次状态：等待回答的轮次仍是 `running`，因为该状态不能跨重启恢复，用 `waiting_human` 会让停机语义撒谎。
- `route_docs.json` 增加该路由的中文 `summary` / `description` 与英文 `en`。

### D6 失败与再规划

- `runOne`：`res.Failed` 且 `res.ErrorCode != ""` 时，落任务失败、`markBlocked` 后返回 `runFailureError{code}`（保留旧名 `transientRunError` 作为别名，避免测试大改）；`step` 在任何 `errNeedReplan` 判定之前识别它并 `failTurn(code)` + `b.finish(EndFailed)`。
- `isTransientRunCode` 不再作为是否再规划的开关；瞬时与业务错误的区别只影响前端 `retryable` / `resumable` 标记（沿用 `agentbridge.ClassifyError`）。
- `settle` 的 `anyFailed → replan` 只覆盖「没有错误码的失败」（存储/装配异常）；这类失败仍按预算再规划。
- `failReplan` / `handoverHuman` 携带失败任务 `error_code` 与截断原因；人工任务正文改为「子任务失败（<code>）：<reason>」，不再用再规划文案作为唯一说明。
- 等待回答期间 run 不返回，`runOne` 不返回，`settle` 不会被调用，天然不会消耗预算。

### D7 ACP 客户端迁移到 Go SDK

- **选型**：`github.com/coder/acp-go-sdk v0.20.0`（ACP schema 1.34.1，Apache-2.0）。理由：类型化 `initialize` / session / prompt / permission / elicitation；与 ACP schema 同步发布；`thirdparty/kora` 已有同版本生产用法可对照；固定版本可把升级变成显式动作。
- **替换范围**：`acp/conn.go` 的分帧、id 匹配、请求/响应分发与并发写锁；`protocol.go` 中由 SDK 提供的客户端方法、反向方法、`stopReason`、权限结果类型。`runner.openSession/Prompt/Cancel` 改用 SDK 连接与泛型请求（`SendRequest[T]` 一类），`initialize` 的 `clientCapabilities` 用 SDK 类型构造。
- **保留范围**：`process.go`（进程组、`Kill(-pid)`、stderr 脱敏）、`linefilter.go`（10 MiB 透传 / 32 MiB 截断）、`events.go`（统一事件译码）、`guardrails.go`、`profile*`（`config.toml` 渲染与会话参数）。这些是平台差异，不是协议线格式。
- **自定义更新**：SDK 0.20 不能解码 `session/update` 的 `subagent_update` 变体。沿用 kora 的做法：`linefilter` 在透传前把它改写成模块私有方法（如 `_acp/subagent`），handler 收到后仍走 `translator.subagent`，对上层事件形状不变。行过滤器同时保证不会出现超过 SDK 10 MiB 行上限的消息。
- **错误与队列语义**：SDK 的读循环按序调用 handler，我方不再持有 1024 容量的通知队列；`queue_overflow` 的触发条件改为「prompt 未返回而连接已关闭」，与 `subprocess_exit` 仍按 `conn.overflowed()` 的等价信号区分。行过滤超限继续合成 `-32603` 响应。
- **依赖门禁**：`gocloudagent/dependency_boundary_test.go` 的 `forbiddenModules` 移除 `coder/acp-go-sdk`，改成白名单（只允许该模块且版本为 v0.20.x），继续禁止 Eino 与其他 ACP SDK。同步 `gocloudagent/README.md`「不引入第三方 ACP SDK」与根 `AGENTS.md` §2.5 的措辞。
- **入口与配置不变**：`agent.acp.command` 仍是可执行文件名（默认 `codex-acp`），不新增 argv；`Capabilities()` 仍只做 `LookPath`。codex CLI 没有 ACP 模式属于外部事实，不在客户端里做探测或降级。
- **迁移顺序**：先加依赖并让 SDK 承接连接层（`Runner` 对外 API 不变，现有 fake-agent 回放测试作为回归网）；再逐个替换方法；最后删除 `protocol.go` 中 SDK 已提供的常量与 `conn_test.go` 里重复的线格式用例，保留行为用例。

### D8 UI 状态

- `useAgentConversation` 增补 `phase = 'awaiting_answer'`，与 `awaiting_confirm` 并列；`question` 状态携带 `{callId, title, body, options, allowFreeText, resolved}`。
- 提问卡与确认卡同层渲染，但按钮语义不同：确认是批准/拒绝，提问是提交/无法处理；提交后立即置灰（先本地标记，再以 `question_resolved` 收口）。
- 群协作路径（`useAgentCollaboration`）消费 `question` 帧，把卡片挂在对应 `task_id` 的消息流位置；若任务已结束则只展示只读历史。
- 「再规划次数已用完」文案降级为兜底；轮次失败优先展示 `error_code` 对应文案与「继续本轮 / 重试」。

### D9 测试矩阵

| 层 | 用例 |
| --- | --- |
| `acp` | 假 Agent 发 `elicitation/create` → 事件 → 回答 → `accept` 内容形状；decline / cancel；`mode!=form`；Close 时待答请求收敛；权限请求被 `IsQuestion` 命中走提问、未命中仍走拒绝；SDK 连接层回归（握手 / resume / load 重放 / 超大行 / 子代理更新 / 进程退出） |
| `cloudagent` | `question_required` 让空闲计时暂停、超时不落 run 失败；`Runtime.Questions` 为 nil 时 headless 立即 decline；事件进 snapshot |
| `agentrun` | `QuestionHub` 归属/重复/过期；`AnswerQuestion` 校验项目与状态；群 runner 映射 `question` 帧且不改轮次状态；子 run 带码失败不再 replan；`handoverHuman` 带错误码 |
| `api` | 新路由权限（只读 403、非发起人 403）、错误码 404/409、route_docs 覆盖 |
| UI | 提问卡渲染与提交、`awaiting_answer` 阶段、失败文案按码、i18n key 对齐 |
| 依赖 / 配置 | `dependency_boundary_test.go` 只放行固定版本 SDK；`Capabilities()` 探活；`question_timeout` 校验 |

## Risks / Trade-offs

1. **SDK 升级节奏受制于上游**：`acp-go-sdk` 仍是 0.x，schema 与类型会变；换来的是协议类型与 elicitation 由上游维护。缓解：固定 v0.20.0 并把升级做成显式变更；升级前跑 fake-agent 回放全套。
2. **SDK 的类型化覆盖不全**：`subagent_update` 等自定义更新仍需行过滤器改写；若上游后续提供类型，删除改写即可。风险局限在 `linefilter.go` 一处。
3. **队列与错误码语义变化**：不再有自有通知队列，`queue_overflow` 的判定改为连接提前关闭。缓解：保留原错误码，用 fake agent 构造「通知洪泛 + 连接关闭」用例锁住映射。
4. **长等待占用并发槽位**：run 在等待期间继续占用助手并发配额。缓解：`agent.question_timeout` 默认 30 分钟；UI 明示「正在等待你回答」；超时按 `question_timeout` 收口，不判失败。
5. **重启后问题不可恢复**：等待中的 run 收敛 `interrupted`，问题帧过期。缓解：事件里标记 expired，UI 不展示可提交卡片；用户可「继续本轮」重来（历史里保留提问前的正文与工具摘要）。
6. **失败语义收紧**：所有带码失败都不再自动再规划，可能让原本「碰运气重试成功」的场景需要用户点一次继续。取舍是错误可见、预算不被白烧；瞬时错误本来已有该行为。

## Migration Plan

1. 依赖：在 `gocloudagent` 模块引入固定版本 `github.com/coder/acp-go-sdk v0.20.0`，提交 `go.mod` / `go.sum`；根模块依赖图不变。
2. 门禁与文档同批改：`dependency_boundary_test.go`、`gocloudagent/README.md`、根 `AGENTS.md` §2.5 的措辞一次性同步，避免「代码用了、门禁还禁」。
3. 配置只新增 `agent.question_timeout`（默认 30m），`agent.acp.command` 仍默认 `codex-acp`，不新增 argv。
4. 事件新增帧类型，旧客户端忽略未知类型；前端同版本发布后展示提问卡。
5. 新路由需同步 `route_docs.json` 与两份语言包；`route_docs_test.go` 必须通过。
6. 失败分类变更影响群轮次行为，需在发布说明中写明「子 run 失败不再自动再规划，请用继续 / 重试」。
7. 回滚：SDK 迁移是单模块内的实现替换，回滚该模块代码与 `go.mod` 即可回到手写客户端；事件与路由为增量，等待中的 run 在重启时收敛为 `interrupted`。

## Open Questions

1. `acp-go-sdk` 后续版本若类型化 `subagent_update` 与会话配置，是否立即跟进，还是保持「每季度评估一次」？
2. 提问的回答权限是否放宽到「同项目任意写主体」？当前沿用确认的「发起人或管理员」。
3. 群轮次中一个任务在等待回答时，其他无依赖任务是否允许继续执行？当前受串行执行器限制，不额外放开。
