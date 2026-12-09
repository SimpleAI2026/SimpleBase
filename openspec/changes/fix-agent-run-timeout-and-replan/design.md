# Design

## D1 run 计时：空闲超时 + 硬上限

`Runtime` 目前用一个 `context.WithTimeout` 罩住整个 run（含 `Prepare`），到期后所有内部调用都看到 `DeadlineExceeded`。改成两层：

```
parent(ctx) ── WithTimeout(hard) ── WithCancelCause ── runCtx
                                      ▲
                               idleClock 到期 → cancel(errRunIdle)
```

- **硬上限**用真正的 `context.WithTimeout`：到期时 `runCtx.Err() == context.DeadlineExceeded`，工具/技能里既有的 `errors.Is(ctx.Err(), DeadlineExceeded)` 判定（沙盒命令、CLI 技能）保持原样。
- **空闲超时**用 `context.WithCancelCause` + `time.Timer`：到期时 `cancel(errRunIdle)`，`context.Cause(runCtx)` 可区分「空闲超时」与用户取消（`context.Canceled`）。`runCtx.Err()` 此时是 `Canceled`，内部工具会按取消处理，语义正确（run 已判定结束）。
- 取消登记（`r.cancels`）保存的仍是 `context.CancelFunc`：包装成 `func(){ clock.stop(); idleCancel(nil); hardCancel() }`，`CancelRun` 与 `stopOnce` 行为不变。
- 默认值：空闲 300s、硬上限 30m；`RunTimeout` 字段沿用（语义改为空闲），新增 `RunTimeoutMax`。

### 续期（进展）信号

`idleClock` 提供三个入口，全部幂等：

| 入口 | 调用点 | 说明 |
| --- | --- | --- |
| `touch()` | `consumeEvents` 每收到一个事件；`prepare` / MCP 装配返回后；`wrapUpBudget` 前 | 有模型输出或工具结果即续期 |
| `enterTool()` / `exitTool()` | `errorTolerantTool.InvokableRun` 前后（`wrapToolErrors` 注入 clock） | 工具执行期间停表；工具自身超时不受影响 |
| `stop()` | run 收尾 | 停止计时，避免收尾阶段误触发 |

工具可能在同一个 agent 内并发，`inflight` 用计数而非布尔。`armLocked` 每次把定时器设成 `min(idle, hard 剩余)`：硬上限永远压过续期。

`finishRun` 的判定顺序（重要）：先判超时（`runErr`/`runCtx.Err()` 为 `DeadlineExceeded`，或 `context.Cause(runCtx) == errRunIdle`），再判 `context.Canceled`。否则空闲超时会被 `Canceled` 分支吃掉，落成「已取消」。

## D2 错误码：`run_timeout` 与 `llm_timeout` 的分工

- `RunErrorCodeRunTimeout = "run_timeout"`（新增于 `errors.go`），`Retryable=true`、`Resumable=true`，Message 固定「任务运行超时」。
- `finishRun` 在 D1 的超时分支返回 `*RunError{Code: run_timeout}`，不再返回裸 `context.DeadlineExceeded`。调用方只经 `agentbridge.ClassifyError` 取码，`*RunError` 原样透传，宿主无需新增分支。
- `cloudagent.ClassifyError` 保留 `context.DeadlineExceeded → llm_timeout`：它只在「run 内部某个上游调用直接返回 DeadlineExceeded」时命中，这正是单次模型/网络超时的语义。
- `internal/api/httpkit` 的已知码表补 `run_timeout → 504`。

## D3 结束帧携带错误码

`cloudagent.Event` 已有 `Code` 字段，`end` 帧只是没填。改动三处：

1. `internal/api/agenthttp/agent_run_handler.go` 的收尾：`write(Event{Type:"end", Reason: res.Reason, Code: re.Code})`（`re` 与 `error` 帧同一次分类）。
2. `internal/agentrun/group_runner.go` 的子 run `end` 事件：失败时填 `agentbridge.ClassifyError(runErr).Code`。
3. 前端 `readSse` 的 `end` 分支把 `code` 传给 `onEnd(reason, code)`；`useAgentConversation` / `useAgentCollaboration` 用它决定 `llm_timeout` 还是 `run_timeout`。

不新增帧类型、不改字段名，旧客户端忽略 `code` 即可。

## D4 群轮次：瞬时错误直接失败

`engine_exec.go` 的 `runOne` 在任务失败后仍返回 `nil`，`settle` 看到 `anyFailed` 就回栅栏。新增一个内部错误类型：

```go
type transientRunError struct{ code string }
```

- `runOne` 的 `res.Failed` 分支：先照常把任务迁到 `failed`、发布任务帧、`markBlocked` 下游；然后若 `res.ErrorCode` 属于瞬时集合（`run_timeout`、`llm_timeout`、`llm_rate_limited`、`llm_upstream_error`），返回 `&transientRunError{code}`。
- `step` 在 `errNeedReplan` 判定之前识别该类型：`e.failTurn(ctx, *turn, code, err)` + `b.finish(EndFailed)`，执行循环退出。`failTurn` 已保证不覆盖终态、写入错误码并释放会话占用。
- 不在失败分支内直接 `failTurn`：`step` 是唯一收尾点，保持「执行循环内的状态迁移集中在一处」的既有约定。
- `markBlocked` 保留：下游标记为 `blocked` 后，`Resume` 已支持把 `failed`/`blocked` 重置为 `pending`（既有 `reviveTask`），用户「继续本轮」即可重跑未完成部分。
- 非瞬时失败仍返回 `nil`（交给 `settle` 的再规划预算），行为不变。

## D5 配置

| 字段 | 默认 | 校验 | 环境变量 |
| --- | --- | --- | --- |
| `llm.agent_run_timeout`（空闲） | 300s | 10s–15m | `SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT` |
| `llm.agent_run_timeout_max`（硬上限） | 30m | 1m–2h，且 ≥ 空闲超时 | `SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX` |

`EffectiveAgentRunTimeoutMax()` 在零值时取默认；装配处 `internal/app/assemble_agent.go` 把两个值一起传给 `cloudagent.Runtime{RunTimeout, RunTimeoutMax}`。校验在 `validateLLMAgent` 内做，避免 `Effective*` 里静默夹逼掩盖配置错误（运行时仍兜底 `max < idle` 时取 idle）。

## D6 前端

- `agent-errors.ts`：`CODE_KEYS` 增 `run_timeout`；`RESUMABLE_CODES` 增 `run_timeout`；`agentRunFailureText` 改成**码优先**（码在表内用 i18n，否则回退 message）。理由：`ClassifyError` 的固定中文文案不带「请稍后重试」这类语气，码优先才能中英一致；未知码仍保留 message 的具体性。
- `services/types/agent.ts`：`onEnd?: (reason?: string, code?: string) => void`。
- `useAgentConversation.onEnd` 与 `useAgentCollaboration.settleRuntime`：`reason === 'timeout'` 时用 `code || 'llm_timeout'` 生成文案并写入 `errorCode`。
- i18n：`error.codes.run_timeout` 中文「任务运行超时，可继续」、英文「Run timed out; you can continue」。

## 测试与风险

- `gocloudagent/cloudagent`：新增 `runclock_test.go`（无进展触发、touch 续期、工具期暂停、硬上限压过续期、stop 后不触发）；`runtime_limits_test.go` 的空闲/硬上限用例与 `finishRun` 错误码断言更新；`errors_test.go` 补 `run_timeout`。
- `gocloudagent/group`：`engine_exec_test.go` 新增「瞬时错误 → turn failed 且不调用 Planner」「业务失败 → 仍 replan」。
- `internal/agentrun`：`group_runner_test.go` 断言 `end` 帧带 code；`run_test.go` 断言 `run_timeout` 落库。
- `internal/api/agenthttp`：E2E 断言超时帧 code 为 `run_timeout`（用可控 fakellm 制造空闲超时）。
- 前端：`ui/tests/agent-errors`（若存在）或 `chat-messages.test.ts` 补 `run_timeout`、码优先、未知码回退三例。
- 风险：空闲超时依赖事件流；非流式 run 在整段模型调用期间没有中间事件，若供应商单次响应接近空闲窗口会被误判。缓解：非流式路径的训练/生成仍受供应商请求超时约束，默认空闲 300s 远大于常见请求时长；需要更长的实例可调大 `agent_run_timeout`。
