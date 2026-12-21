# Proposal

## Why

控制台里一个仿 JD 商城的目标，模型只跑了一次就被判「自动执行失败且再规划次数已用完，请人工接管」。这不是模型能力问题，是三处实现叠加的结果：

1. **提问通道是空的**。`gocloudagent/acp/runner.go` 在 `initialize` 里声明了 `elicitation` 能力，但 `handler` 只处理 `session/update` 与 `session/request_permission`：`elicitation/create` 落进 default 分支返回 `null`，`session/request_permission` 一律选 `reject_*`。codex 一旦需要用户补充信息（选方案、给参数、确认口径），拿到的不是「等人回答」，而是空结果或拒绝——本轮只能失败收场。
2. **失败被再规划吞掉**。子 run 失败后 `group.Engine.runOne` 落 `TaskFailed` 返回 nil，`settle` 见 `anyFailed` 就回栅栏重新派发；只有 `run_timeout` / `llm_timeout` 这类瞬时码才直接判失败。重规划几次后预算耗尽，`handoverHuman` 写一条「再规划次数已用完」的人工任务，把真正的 run 级错误（`subprocess_exit`、`acp_handshake_failed`、模型拒绝等）盖掉了。用户看到的是「跑一次就失败」，看不到原因，也没有可回答的问题。
3. **ACP 客户端是手写的，协议面已经落后**。`gocloudagent/acp/conn.go` + `protocol.go` 用标准库自己实现 JSON-RPC 分帧、id 匹配、通知队列与反向请求；`protocol.go` 只登记了 7 个客户端方法和 2 个反向方法，`elicitation` 只有声明没有实现。手写层的问题在这次故障里暴露得很直接：能力声明与处理逻辑脱节；后续 ACP schema 演进（提问、会话配置、扩展更新）还要逐个追。生态里已有 Go 的 ACP SDK：`github.com/coder/acp-go-sdk`（v0.20.0，对应 ACP schema 1.34.1，类型化请求/响应 + elicitation 类型），仓库内 `thirdparty/kora` 就是用它接入 ACP 的参考实现。

另外确认一个事实：本机 `codex-cli 0.177.4` 没有 `-acp` 或 `acp` 入口，ACP 入口始终由 `codex-acp` 适配器提供。本次不追求「argv 直连 codex」，而是把适配器换成标准 Go SDK 客户端，入口不变。

本次把「codex 询问用户 → 停下来等人 → 回答后继续」做成协议级能力，并让失败与再规划的分工回到正确位置。

## What Changes

**A 组：提问（ask_user）协议**

- `gocloudagent/acp`：新增提问通道与 `Question` / `Answer` 类型。
  - 应答 `elicitation/create`（`mode=form`）：按 `requestedSchema` 的 `properties` 取第一个字段键，纯文本答案放该键下，JSON 对象视为整份表单；拒绝回 `{"action":"decline"}`，取消回 `{"action":"cancel"}`。
  - `session/request_permission` 区分「审批」与「提问」：带问题语义的请求（工具名/标题命中提问工具）等待用户选择，其余维持现有策略（宿主 MCP 侧授权）。
  - `RunnerConfig.OnQuestion` 由宿主提供；`Close` / `Cancel` 时所有待答请求回 `cancelled`，不留下挂起 goroutine。
- `gocloudagent/cloudagent`：`Runtime.Questions`（等待器）透传到执行器；run 事件新增 `question_required` / `question_resolved`；等待用户回答期间计时器按 `enterTool` 口径暂停空闲计时，硬上限不延长；回答超时按 `question_timeout` 回给 Agent，**MUST NOT** 把 run 落成失败。
- `internal/agentbridge`：新增宿主 `ask_user` MCP 工具（run 级、只读、无副作用），作为不依赖 codex 原生提问能力的稳定通道；与 ACP 原生提问共用同一等待表与事件形状。
- `internal/agentrun`：新增 `QuestionHub`（镜像 `ConfirmHub` 的登记/放行/回收语义）与 `AnswerQuestion` 用例；做主客体、重复回答、过期回答校验。
- `internal/api`：新增 `POST /agent-runs/:runID/questions/:callID`（`{answer, action: submit|decline}`），权限与 run 确认一致（写权限 + 发起人或项目管理员）。
- 前端：消息流内渲染提问卡（问题标题、正文、选项、自由文本、提交 / 无法处理）、`awaiting_answer` 阶段、提交后本地置灰防重复；中英文案同步。
- headless（cron / 告警）不发起提问：直接返回「无人可答」，由模型继续或收尾。

**B 组：ACP 客户端改用 Go SDK（入口仍是 codex-acp）**

- 依赖：引入 `github.com/coder/acp-go-sdk v0.20.0`（固定版本），只在 `gocloudagent` 模块内使用；**不引 npm 包、不调用 npx**。
- 协议层：`acp/conn.go` 的手写 JSON-RPC 分帧、id 匹配与请求/响应类型，以及 `protocol.go` 的方法常量，改由 SDK 承接；`initialize` / `session/new` / `session/resume` / `session/load` / `session/prompt` / `session/cancel` / `session/set_config_option` 改用 SDK 的类型化请求。
- 保留自有实现：进程组派发与回收、stderr 脱敏、stdout 行过滤（10 MiB 透传 / 32 MiB 截断）、事件译码、护栏、Profile 配置渲染。`subagent_update` 这类 SDK 尚未类型化的自定义更新，继续由行过滤器改写成模块私有方法后交给 handler。
- 能力协商：`initialize` 的 `clientCapabilities` 用 SDK 类型构造，显式声明 `elicitation.form`；未知扩展通知按 ACP 规范忽略，不当作错误。
- 依赖门禁：更新 `gocloudagent/dependency_boundary_test.go` 的白名单（放行 `coder/acp-go-sdk`，继续禁止 Eino），同步 `gocloudagent/README.md` 与根 `AGENTS.md` 中「不引入第三方 ACP SDK」的措辞。
- 入口不变：执行内核仍是本机 `codex-acp`；`agent.acp.command` 仍是可执行文件名，不新增 argv 配置。

**C 组：失败分类与再规划预算**

- 子 run 以带错误码的方式失败时（任何已登记错误码，不只瞬时码），轮次 SHALL 直接落 `failed` 并携带该码，**MUST NOT** 回到栅栏重新派发；用户在「继续本轮 / 重试」里决定。
- 再规划预算只服务计划级缺陷：助手显式 `replan`、计划不可执行、依赖失败且存在可行新计划。
- 预算耗尽转人工时，人工任务 MUST 携带失败任务的 `error_code` 与可读原因；**BREAKING**（文案口径）：不再用「自动执行失败且再规划次数已用完」覆盖 run 级错误。
- 等待用户回答期间不消耗再规划预算、不判失败。

**D 组：测试**

- ACP：假 Agent 脚本化 `elicitation/create`（form / decline / cancel / 超时）、`session/request_permission` 提问与审批分流、Close 时待答请求收敛。
- 宿主：`QuestionHub` 的归属与过期、headless 直接不可用、事件落库与回放。
- 群：子 run 带码失败不再 replan、等待回答时轮次不失败、回答后同 run 继续并只执行一次。
- 前端：问题卡渲染、提交/拒绝、阶段与 i18n key 对齐。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `agent-collaboration`：新增「用户提问的暂停与恢复」「提问的通道与时效」「ACP 协议一致性与能力协商」「内核不可用与框架标识」「失败分类与再规划预算」；协作群轮次补充「等待回答不判失败、回答后同一轮继续」。
- `console-ui`：云助手工作台补充提问卡与 `awaiting_answer` 阶段、失败提示按错误码呈现。

## Impact

- 受影响代码：
  - `gocloudagent/acp/{protocol.go,conn.go,runner.go,profile.go,profile_codex.go,linefilter.go}`（SDK 承接协议层、提问方法与回调、留下进程/行过滤/事件译码）
  - `gocloudagent/{go.mod,go.sum,dependency_boundary_test.go,README.md}`（引入 `coder/acp-go-sdk v0.20.0`、依赖门禁与文案）
  - `gocloudagent/cloudagent/{ports.go,runtime.go,run_types.go,runclock.go,confirmation.go}`（等待器、事件、计时暂停）
  - `internal/agentbridge/{runtime_provider.go,skilltool.go,question.go(新)}`（等待器注入、`ask_user` 工具）
  - `internal/agentrun/{question.go(新),run.go,turn.go,group_runner.go,service.go}`（用例、归属校验、群事件）
  - `internal/api/{routes_agent.go,agenthttp/run_events.go,agenthttp/agent_dto.go}`、`internal/api/route_docs.json`（新路由与中文描述）
  - `internal/config/{config_agent_types.go,validate.go,config.example.yaml}`（`question_timeout`）
  - `ui/src/services/{agent-stream.ts,types/agent.ts,converters/agent.ts}`、`ui/src/composables/{useAgentConversation.ts,useAgentCollaboration.ts}`、`ui/src/components/agent/*`、`ui/src/locales/{zh-CN,en-US}.ts`
- 协议：新增 SSE 帧 `question_required` / `question_resolved`（run 级）与群轮次 `question` 帧；已有帧形状不变。
- API：新增 `POST /agent-runs/:runID/questions/:callID`；已有路径与错误信封形状不变。
- 配置：新增 `agent.question_timeout`（默认 30m）；`agent.acp.command` 仍默认 `codex-acp`，不新增 argv 配置。
- 数据：不新增表、不新增列；提问与回答只进既有 run 事件环。
- 依赖：**新增** `github.com/coder/acp-go-sdk v0.20.0`（Apache-2.0，固定版本，仅 `gocloudagent` 模块引用）；根模块 `go.mod` 不新增依赖；`gocloudagent` 仍不 import 根模块。`AGENTS.md` 与 `gocloudagent/README.md` 中「不引入第三方 ACP SDK」的约束改为「仅允许该 SDK，固定版本」。
