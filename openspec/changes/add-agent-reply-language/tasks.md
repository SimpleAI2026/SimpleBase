# Tasks

## 1. 服务端语言解析与提示词段落

- [x] 1.1 在 `internal/api/httpkit` 新增 `Accept-Language` 解析：只认 `zh-CN` / `en-US`（`zh`→`zh-CN`、`en`→`en-US`，大小写不敏感），未知或缺失返回空；常量集中定义。补表驱动测试覆盖空值、`zh-CN,zh;q=0.9`、`en-US,en;q=0.9`、`fr-FR`、大小写混写。运行 `go test ./internal/api/httpkit/`。
- [x] 1.2 在 `internal/agentbridge/prompt.go` 给 `PromptParts` 增加 `ReplyLanguage`，`AssembleInstruction` 在平台规则之后、能力段之前插入固定段（`Reply language: <名称> (<标识>). Follow the user if they explicitly ask for another language.`）；空值返回空串。`modules.go` 的既有 `Answer in the user's language.` 保留不动。补测试：中文/英文段落文本、空值不插入、段落顺序。运行 `go test ./internal/agentbridge/ -run 'Test.*Prompt'`。
- [x] 1.3 在 `internal/agentbridge/runtime_provider.go` 的 `buildInstruction` 读 `rc.Locale` 写入 `parts.ReplyLanguage`；`internal/agentbridge/context.go` 增加 `Locale` 字段并写明只接受白名单值。运行 `go test ./internal/agentbridge/`。

## 2. 三个入口透传

- [x] 2.1 `internal/api/agenthttp/agent_run_handler.go`：`createRunBody` 不变，从请求头解析语言后写入 `agentrun.DirectRunInput.Locale`；`internal/agentrun/run.go` 的 `DirectRunInput` 增加字段并在组装 `agentbridge.RunContext` 处透传。运行 `go test ./internal/api/agenthttp/ -run 'Test.*Run'`。
- [x] 2.2 `internal/api/agenthttp/collab_coordinator.go`：同上写入 `agentrun.TurnInput.Locale`，`internal/agentrun/turn.go` 透传到子 run 的 `RunContext`（`group_runner.go`）。运行 `go test ./internal/agentrun/ -run 'Test.*(Turn|Collab)'`。
- [x] 2.3 `internal/api/agenthttp/fleet_handler.go`：一键运行同样解析并写入 `agentrun.AgentRunInput.Locale`。补一条端到端断言：三个入口在同一请求头下产出的指令都含相同语言段。运行 `go test ./internal/api/agenthttp/`。

## 3. 前端注入请求头

- [x] 3.1 `ui/src/services/http.ts` 的请求拦截器统一注入 `Accept-Language`：取当前界面语言（`i18n.global.locale.value`），只发白名单值。避免与 `stores/settings.ts` 的 `setLocale` 顺序耦合。
- [x] 3.2 `ui/src/services/agent-stream.ts` 的两个 POST 入口（`streamAgentTurn`、`streamAgentRun`）当前用手写 `headers`，不经过 axios 拦截器，需分别补 `Accept-Language`。补测试断言三处请求头一致。运行 `cd ui && yarn test --run tests/agent-acp-contract.test.ts`（或就近新增用例文件）。
- [x] 3.3 运行 `cd ui && yarn typecheck && yarn test && yarn build`。

## 4. 验收

- [x] 4.1 后端 `go build ./... && go vet ./... && gofmt -l internal`，并跑 `go test ./internal/app -run TestArchitectureGate`。
- [ ] 4.2 真实会话验证：中文界面发一次、切到英文再发一次，确认两次的系统指令分别含对应语言段（用 `agent.trace_log` 打开后的 instruction 日志核对），且回复语言随界面变化；cron 触发的 run 不含该段。
- [x] 4.3 `openspec validate add-agent-reply-language --strict` 通过；`git diff --check` 无空白错误。

## Workflow follow-up

- 与 `fix-agent-tool-namespace-and-guardrails` 独立：两者改动文件有交集（`prompt.go`、`runtime_provider.go`、`context.go`），但需求边界不同，可分开实施与归档；若同时进行，先合入护栏接线再叠加语言字段，避免 `RunContext` 结构冲突。
