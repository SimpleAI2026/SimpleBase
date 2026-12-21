# Tasks

## 1. Responses 工具的声明与回传形状

- [x] 1.1 在 `internal/api/llmhttp/oai_responses.go` 锁定出站 `function_call` 形状：声明过 namespace 的调用还原为 `namespace` + 短 `name`，普通 `function` 工具不写空 `namespace`；`splitToolName` 用于出站还原，`joinRespToolName` 用于输入历史与工具声明展开；同步字段注释。运行 `go test ./internal/api/llmhttp/ -run 'TestResp(Namespace|Tools|Input)'`。
- [x] 1.2 扩充 `TestRespNamespaceToolsRoundTrip`：断言出站条目的 `namespace` 为 `mcp__runtime`、`name` 为 `get_goal`、普通 `function` 工具不受影响（含名字自带 `__` 但未声明命名空间的用例，且 JSON 不含空 `namespace`）、`function_call_output` 仍按 `call_id` 配对。运行该测试文件。
- [x] 1.3 复核 `flattenRespTools` 的报错文案定位信息（第几个工具 / 第几个子工具 / 实际 type），补一条内置工具与非法子类型的拒绝用例。运行 `go test ./internal/api/llmhttp/`。

## 2. 默认输出上限

- [x] 2.1 在 `internal/config` 增加 `llm.responses_default_max_tokens`（默认 8192，0 表示不回填），同步 `config.example.yaml` 的 LLM 段注释与环境变量前缀约定；补配置解析测试。运行 `go test ./internal/config/`。
- [x] 2.2 在 `toLLMRequest` 里对 Responses 路径回填该值（请求显式值优先，配置 0 时保持透传），chat 路径不变；`internal/api/llmhttp` 补「未指定时回填 / 显式值优先 / 配置为 0 不回填」三条用例。运行 `go test ./internal/api/llmhttp/`。

## 3. 上游失败诊断

- [x] 3.1 保留并补测 `internal/llmgateway/service.go` 的 `logUpstreamError`：覆盖 401 / 429 / 5xx 三种上游错误，断言日志含 `provider`、`base_url`、`upstream_status`，且不含密钥或消息正文。运行 `go test ./internal/llmgateway/`。

## 4. 护栏阈值接线与诊断

- [x] 4.1 在 `internal/agentbridge/context.go` 给 `RunContext` 增加护栏阈值字段；`internal/agentrun/run.go` 与 `group_runner.go` 从助手记录组装（负值按 0），`RuntimeProvider.Prepare` 写入 `prep.Guardrails`。补测试：配置 2/3 时实际阈值生效、零值仍为 4/8。运行 `go test ./internal/agentrun/ ./internal/agentbridge/ -run 'Test.*(Guard|Run|Prepare)'`。
- [x] 4.2 在 `gocloudagent/cloudagent/runtime.go` 让 `guardrail_paused` 的 message 追加「重复调用 `<tool>` `<n>` 次」（来源为已存在的 `GuardrailTool` / `GuardrailCount`），并在 `run finish` 的 meta 里补 `guardrail_kind` / `guardrail_tool` / `guardrail_count`。补测试：暂停错误带工具名与次数、日志字段完整、无入参与正文。运行 `go test ./gocloudagent/cloudagent/ -run 'Test.*(Guard|Run)'`。
- [x] 4.3 在 `internal/agentbridge/prompt.go` 给能力段补「写命令被拒绝或取消后不得重试或绕过」的规则；同步 `prompt_test.go` 的断言。运行 `go test ./internal/agentbridge/ -run 'Test.*Prompt'`。

## 5. 前端失败提示

- [x] 5.1 在 `ui/src/utils/agent-errors.ts` 复用 `handshakeDetail` 的模式为 `guardrail_paused` 提取诊断片段，拼在 i18n 固定句之后；中英文语言包同步（固定句保持不变）。覆盖实时 SSE 与历史消息两条入口，并补「旧记录无诊断只显示固定句」的用例。运行 `cd ui && yarn test --run tests/agent-errors.test.ts`（文件不存在则就近补到现有用例文件）。
- [x] 5.2 运行 `cd ui && yarn typecheck && yarn test && yarn build`，确认覆盖率阈值通过。

## 6. 真实会话验收（D1 判定闸门）

- [x] 6.1 用隔离实例和当前 `.env` 的 `pk-` 供应商配置，复跑一次等价于 feeds 的任务长度（建表 + 云函数 + 页面），确认：`gocloudagent: agent stderr` 不再出现 `unsupported call`；`run finish` 的 `reason` 不是 `guardrail`；`acp:` 与 `llm gateway` 日志中无 `max_output_tokens` 截断。
- [x] 6.2 实测回传形状：只回扁平名与「`namespace` + 扁平全名」均报 `unsupported call`；保留 `namespace` + 短 `name` 可正常分派，已更新 `design.md` 的 D1 与验收记录并锁定该形状。

## 7. 收尾

- [x] 7.1 运行 `go build ./... && go vet ./... && gofmt -l internal gocloudagent`，并跑 `go test ./internal/app -run TestArchitectureGate` 确认门禁未破。
- [x] 7.2 `openspec validate fix-agent-tool-namespace-and-guardrails --strict` 通过；`git diff --check` 无空白错误；确认未新增依赖、未改数据表结构与 SSE 帧格式。

## Workflow follow-up

- 6.1 未通过前不要 archive：D1 的形状结论属于本变更的核心契约。
- 变更归档时把 `Responses API 是有状态子集` 的 delta 合入 `openspec/specs/llm-gateway/spec.md`；`agent-collaboration` 与 `console-ui` 新增需求一并合入各自基线。
