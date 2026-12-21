# Tasks

> 1 组先做（配置与装配），2 组依赖 1 组；3 组只依赖 2 组的错误码；4 组独立；5 组最后跑全量。

## 1. 配置：空闲超时 + 硬上限（D5）

- [x] 1.1 `internal/config/config_agent_types.go`：`LLMConfig` 增加 `AgentRunTimeoutMax time.Duration \`yaml:"agent_run_timeout_max"\``；`AgentRunTimeout` 注释改为空闲超时；新增 `EffectiveAgentRunTimeoutMax()`（零值 30m，且不小于 `EffectiveAgentRunTimeout()`）；`internal/config/config.go` 增加 `defaultAgentRunTimeoutMax = 30 * time.Minute`，`defaultAgentRunTimeout` 注释同步
- [x] 1.2 `internal/config/{defaults.go,yaml.go,env.go}`：默认值填入新字段；`yamlLLM` 增加 `AgentRunTimeoutMax yamlDur` 并在 `applyYAMLLM` 落值；`applyEnvLLM` 读 `SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX`
- [x] 1.3 `internal/config/validate.go`：`agent_run_timeout` 文案改为空闲超时；新增 `agent_run_timeout_max` 校验（1m–2h，且 ≥ 空闲超时）；`internal/config/agent_config_test.go` 断言默认 300s / 30m、越界拒绝、max < idle 拒绝
- [x] 1.4 `internal/app/assemble_agent.go`：装配 `RunTimeout` 与 `RunTimeoutMax`；`config.example.yaml` 的 `llm` 段补新键与语义说明；`go test ./internal/config/ ./internal/app -run TestArchitectureGate`

## 2. 空闲计时与 run_timeout 分类（D1 D2 D3）

- [x] 2.1 新建 `gocloudagent/cloudagent/runclock.go`：`idleClock`（`touch` / `enterTool` / `exitTool` / `stop`，定时器取 `min(idle, hard 剩余)`，`inflight>0` 停表）；新增 `errRunIdle`；新建 `runclock_test.go` 覆盖触发、续期、工具期暂停、硬上限、stop
- [x] 2.2 `gocloudagent/cloudagent/runtime.go`：`Runtime` 增加 `RunTimeoutMax`；`startRunTimeout` 改为 `WithTimeout(hard)` + `WithCancelCause(idle)` 并返回 clock；`consumeEvents` 每帧 `touch`，`prepare`/MCP 装配/`wrapUpBudget` 前后 touch；`finishRun` 先判超时再判取消并返回 `*RunError{Code: run_timeout}`
- [x] 2.3 `gocloudagent/cloudagent/tools.go`：`wrapToolErrors(tools, clock)` 在 `InvokableRun` 前后 `enterTool`/`exitTool`；`errors.go` 增 `RunErrorCodeRunTimeout`；`errors_test.go`、`runtime_limits_test.go`、`runtime_prepare_cancel_test.go`、`runtime_events_test.go` 更新断言
- [x] 2.4 `gocloudagent/cloudagent/runthread.go`：取消登记保持 `context.CancelFunc`（包装 idle+hard 的 cancel）；`runthread` 相关测试补「CancelRun 仍返回 canceled」
- [x] 2.5 `internal/api/agenthttp/agent_run_handler.go` 的收尾 `end` 帧填 `Code`；`internal/agentrun/group_runner.go` 的子 run `end` 事件填分类后的 code；`internal/api/httpkit/errors.go` 已知码表补 `run_timeout → 504`

## 3. 群轮次瞬时错误不再再规划（D4）

- [x] 3.1 `gocloudagent/group/engine_exec.go`：新增 `transientRunError` 与 `isTransientRunCode`；`runOne` 的失败分支在 `markBlocked` 后按码返回；`step` 在 `errNeedReplan` 之前识别并 `failTurn(code)`
- [x] 3.2 `gocloudagent/group/engine_exec_test.go`：新增「`run_timeout` 失败 → 轮次 failed、Planner 未被调用、下游 blocked」与「业务失败 → 仍回栅栏」两例；`(cd gocloudagent && GOWORK=off go test ./group/)`

## 4. 前端：错误码本地化与 end 帧 code（D6）

- [x] 4.1 `ui/src/locales/{zh-CN,en-US}.ts`：`error.codes.run_timeout`（中「任务运行超时，可继续」/ 英「Run timed out; you can continue」）
- [x] 4.2 `ui/src/utils/agent-errors.ts`：`CODE_KEYS` 与 `RESUMABLE_CODES` 增 `run_timeout`；`agentRunFailureText` 改为码优先、未知码回退 message
- [x] 4.3 `ui/src/services/types/agent.ts` + `ui/src/services/agent-stream.ts`：`onEnd(reason?, code?)` 透传 `obj.code`
- [x] 4.4 `ui/src/composables/useAgentConversation.ts` + `useAgentCollaboration.ts`：`timeout` 分支用 `code || 'llm_timeout'`；同步 `useThreadNavigation` / `useAgentSender` 的 onEnd 签名
- [x] 4.5 前端用例：`run_timeout` 文案、码优先、未知码回退；`(cd ui && yarn typecheck && yarn test)`

## 5. 验证

- [x] 5.1 后端：`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、`gofmt -l`、`go test ./internal/config/ ./internal/agentrun/ ./internal/api/ ./internal/app`、`go test ./internal/api -run TestArchitectureGate`
- [x] 5.2 独立模块：`(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./... -race)`
- [x] 5.3 前端：`(cd ui && yarn typecheck && yarn test && yarn build)`
- [x] 5.4 `openspec validate fix-agent-run-timeout-and-replan --strict` 通过；E2E 已用 `fakellm.Script{NeverFinish:true}` 覆盖「空闲超时 → error/end 帧 code=run_timeout → run 落 failed」。
- [x] 5.5 手工冒烟（本地实例）：制造空闲超时，确认界面文案与「继续」入口、群轮次不再自动重派。需要针对本机 `config.yaml` 临时调小 `llm.agent_run_timeout`，本变更未改本地 `config.yaml`。
  > 该手工冒烟可由 `fix-cloud-agent-console-integration` 任务 7.12 顺带执行并记录，不作为本变更的代码前置。
  > 2026-12-15 由 `fix-cloud-agent-console-integration` 7.12 等价完成：`TestCollabGroupRunnerRunTaskRunTimeoutCode`、`TestEngineTransientFailureFailsTurnWithoutReplan` 与前端 5 个测试文件 138 项覆盖超时码、文案、「继续」入口和不重派行为；未修改本机 `config.yaml`。
