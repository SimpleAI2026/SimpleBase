# Proposal

## Why

云助手的 run 计时只有一个固定总时长（`llm.agent_run_timeout`，默认 300s），且整段时限到期后一律按「模型响应超时」（`llm_timeout`）落库。长任务在 300s 处被硬砍，用户看到的是「模型没响应」，而实际是提示词里 36 轮预算还没用完。群轮次里这个错误还会被当成可再规划的业务失败：失败任务的下游被 blocked，随后自动回到栅栏重新派发，于是界面已经显示「运行失败」，任务却还在继续跑——同一条错误既误导用户，又白烧再规划预算。

## What Changes

**计时语义（A 组）**

- `llm.agent_run_timeout` 改为**空闲超时**：多久没有进展（模型输出 / 工具事件）才中断，默认 300s，范围仍 10s–15m；工具执行期间计时暂停（工具自身有超时），工具返回后重新计时。
- 新增 `llm.agent_run_timeout_max`：run 的**硬上限**（默认 30m，范围 1m–2h，且不得小于空闲超时）；到点无论有无进展都中断。环境变量 `SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX`。
- run 级中断的结束原因仍是 `timeout`（SSE 帧格式不变），但错误码从 `llm_timeout` 拆成 `run_timeout`；`llm_timeout` 只表示「上游模型/网络调用超时」。

**错误分类与再规划（B 组）**

- 新增稳定错误码 `run_timeout`（`retryable=true`、`resumable=true`），中英文案为「任务运行超时，可继续」。
- `end` 帧在失败时附带 `code`（既有字段，不新增帧类型），前端据此给子 run 气泡正确的失败文案，不再硬编码 `llm_timeout`。
- 群轮次：子 run 以 `run_timeout` / `llm_timeout` / `llm_rate_limited` / `llm_upstream_error` 这类**瞬时错误**失败时，轮次直接落 `failed`（携带该错误码），**不再自动再规划**；用户从「继续本轮 / 重试」入口决定是否重跑。业务失败（工具失败、助手请求再规划、计划不可执行）仍走既有再规划预算。

**前端（C 组）**

- `agent-errors` 增加 `run_timeout` 映射并加入可续跑集合；失败文案优先取错误码的 i18n 文案，错误码未知时才回退后端 message（保证中英文一致）。
- `AgentStreamHandlers.onEnd` 增加第二个参数 `code`，单聊与群聊都按实际错误码渲染失败气泡。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `agent-collaboration`：run 计时语义（空闲超时 + 硬上限）、`run_timeout` 错误码、结束帧携带错误码、群轮次瞬时错误不再自动再规划。
- `console-ui`：失败文案按错误码本地化（新增 `run_timeout`），子 run 结束帧的错误码透传。

## Impact

- 受影响代码：
  - `internal/config/{config.go,config_agent_types.go,defaults.go,env.go,yaml.go,validate.go,agent_config_test.go}`、`config.example.yaml`（新字段、默认值、校验范围）
  - `internal/app/assemble_agent.go`（把两个时限装配进 `cloudagent.Runtime`）
  - `gocloudagent/cloudagent/{runtime.go,runclock.go,errors.go,run_types.go,tools.go,runthread.go}` 及测试（空闲计时、`run_timeout` 分类、工具期暂停）
  - `gocloudagent/group/{engine_exec.go,engine_state.go}` 及测试（瞬时错误直接失败轮次）
  - `internal/agentrun/{run.go,group_runner.go}`（行级错误码与 `end` 帧 code）
  - `internal/api/httpkit/errors.go`（`run_timeout` → 504）
  - `internal/api/agenthttp/agent_run_handler.go`（`end` 帧带 code）
  - `ui/src/{utils/agent-errors.ts,services/agent-stream.ts,services/types/agent.ts,composables/useAgentConversation.ts,composables/useAgentCollaboration.ts,locales/zh-CN.ts,locales/en-US.ts}`
- 不改变：公开 API 路径、错误信封形状、SSE 帧类型集合；`gocloudagent` 四个嵌套模块仍不 import 根模块；不新增第三方依赖。
- 配置：`llm.agent_run_timeout` 语义变化（同名字段，值是空闲超时）；新增 `llm.agent_run_timeout_max`。写死旧值的 `config.yaml` 不会被拒绝，但 300s 现在表示「300s 无进展」而不是「总共 300s」。
- 数据：`sys_agent_runs.error_code` 出现新值 `run_timeout`；前端与历史消息需要同版本，否则旧前端把该码当未知码显示后端 message。
