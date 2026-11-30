# Tasks

## 1. 统一内置群默认值与领域解析

- [x] 1.1 按 design.md 的成员表更新 `internal/agentrun/tags.go` 默认成员、通用兜底、路由提示词和告警/统计/定时快捷指令，并在 `internal/agentrun` 增加 BE-01 精确成员/顺序/提示词断言；运行 `CGO_ENABLED=1 go test ./internal/agentrun/ -run 'TestBuiltinAgentTag'`，确认统计含 S3、定时含 cron 且单域路由文案不再要求无条件双助手。
- [x] 1.2 在 `Service.ResolveAgentTag` 内为所有未持久化内置群统一解析 `builtin_key → 项目真实 Agent ID` 与真实兜底 ID，和 `workspaceCandidates` 共用能力可用性判定；补齐 BE-02～BE-06（列表/执行同源、项目隔离、缺成员、覆盖配置优先、只读无副作用），运行 `CGO_ENABLED=1 go test ./internal/agentrun/ -run 'TestResolveAgentTag|TestWorkspaceCandidates|TestBuiltinAgentTag'` 全部通过。
- [x] 1.3 增加 BE-08/BE-09 领域用例，验证无路由模型时使用真实通用 ID 兜底、完全无候选时保持既有 `routing_failed` 且无虚构成功消息；运行 `CGO_ENABLED=1 go test ./internal/agentrun/ -run 'Test.*Fallback|Test.*RoutingFailed|Test.*Candidates'`，再执行 `gofmt` 检查本组改动文件。

## 2. 收敛 HTTP 适配与新建会话契约

- [x] 2.1 将 `internal/api/agenthttp/agent_tag_handler.go` 的四个内置群列表组装改为调用 `agentrun.ResolveAgentTag`，删除列表私有 `keyToID` 默认解析分支，并同步修正 `internal/systemdb/agent_tags.go` 等仍声称“默认合并只在 API 层”的陈旧注释；扩展 `agent_tag_handler_test.go` 覆盖 BE-01～BE-06，运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestListAgentTags|TestPatchAndDeleteAgentTag'` 通过且重复 GET 不写覆盖行。
- [x] 2.2 为 `CreateThread` 增加 BE-07 表驱动测试，依次在 general/alerts/stats/scheduled/自定义群创建缺省类型协作会话并断言 `chat/alert/statistics/scheduled/chat`、群归属与消息隔离；若测试证明现有推断已正确则保留生产逻辑，仅补回归，运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'Test.*CreateThread|TestAgentThreadsTagFilter'` 通过。

## 3. 实现场景化空会话欢迎页

- [ ] 3.1 扩展 `AgentWelcome.vue` 的协作群/固定助手双模式，在 `AgentManager.vue` 从 `activeTag` + `activeThread.thread_kind` 构造群上下文，并在 `zh-CN.ts` / `en-US.ts` 增加同构场景标题与说明；群提示词复用 `activeTag.prompts`，仅通用群空配置回落现有通用五卡，固定助手继续按 module 取值。用 `agent-welcome-confirm.test.ts` 覆盖 UI-01～UI-07、UI-09，运行 `cd ui && yarn test --run tests/agent-welcome-confirm.test.ts tests/i18n.test.ts` 通过。
- [ ] 3.2 保持提示卡点击只 `pick(content)`，接入既有草稿替换确认并增加稳定场景测试钩子；在 `AgentManager.test.ts` 覆盖 UI-03 截图复现路径、UI-08 快速切群无旧内容、UI-10 取消/确认替换均不自动发送，运行 `cd ui && yarn test --run tests/AgentManager.test.ts tests/agent-welcome-confirm.test.ts` 通过。
- [ ] 3.3 在 `useThreadNavigation.test.ts` 与页面集成测试中锁定“新建请求不自行复制 tag→kind 映射、选中创建响应返回的 thread_kind”，并覆盖 EX-14 的提示词 Enter 后只走当前会话 `/turns`、正文一致且不重复发送；运行 `cd ui && yarn test --run tests/useThreadNavigation.test.ts tests/AgentManager.test.ts tests/agent-turn-stream.test.ts` 通过，再执行 `yarn typecheck`。

## 4. 建立可核验回复的执行测试矩阵

- [x] 4.1 复用 `internal/api/agenthttp` 现有 fake LLM/E2E harness，增加仅测试用的路由请求捕获、合法 Plan/分工脚本、工具夹具与最终消息重读辅助，能记录候选 Agent、RoutingPrompt、task target、message agent、工具名和关键参数；用现有 `collab_e2e_test.go` 自检一个最小场景，运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestCollab|TestGroupEvent'` 确认辅助层本身不破坏既有用例。
- [x] 4.2 增加 EX-01～EX-05 表驱动 E2E：告警日志、表行数、KV 统计、对象统计、定时任务/运行查询分别断言预期主 Agent、工具、关键参数、轮次终态和持久化事实，并断言简单单域任务没有无条件通用助手额外任务；CLI 关闭的 KV 变体必须诚实报不可用，运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestBuiltinTagScenarioReplies'` 通过。
- [x] 4.3 增加 EX-06/EX-07 多助手用例，验证 Database+S3 跨源结果均保留、显式 `@Logs @通用助手` 不被默认分工替换或丢弃；运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestBuiltinTagScenarioReplies.*(Cross|Mention)|Test.*Multiple'` 通过，并核对最终 GET 与流式任务归属一致。
- [x] 4.4 扩展默认内置群 `GroupEvent` 测试覆盖 EX-08/EX-09：默认告警与统计机器入口都使用真实成员并产生有事实的回复，重复 `external_id` 不重复建会话/轮次；运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestGroupEvent'` 通过。
- [x] 4.5 扩展 `collab_cron_test.go` 覆盖 EX-10/EX-11：默认定时群 headless 执行能解析 cron/通用真实成员、不产生人工任务，尝试创建任务或写数据库时仍被只读策略拒绝且资源不变；运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'Test.*GroupCron|Test.*Scheduled' -count=1` 通过。
- [x] 4.6 增加 EX-12/EX-13 与完全无候选变体，分别验证工具错误不被包装成成功、无路由模型时真实通用兜底可完成且回复有工具证据、无兜底时明确路由失败；运行 `CGO_ENABLED=1 go test ./internal/api/agenthttp/ -run 'TestBuiltinTagScenarioReplies.*(ToolError|Fallback|NoCandidate)' -count=1` 通过。

## 5. 端到端回归与交付验收

- [ ] 5.1 执行全量工程门禁：`gofmt` 检查改动 Go 文件，`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`CGO_ENABLED=1 go test ./...`、`go test -race ./internal/agentrun/ ./internal/api/agenthttp/ ./internal/app/`、`go test ./internal/app -run TestArchitectureGate`，以及 `cd ui && yarn typecheck && yarn test && yarn build`；确认无新增依赖、路由、DTO/SSE 变化或测试产物需要保留。
- [ ] 5.2 有真实模型 profile 时按 design.md D 组复跑告警、表统计、对象统计、定时任务至少各一条，记录模型、实际 Agent、工具、最终消息 ID 和可核验事实；无 profile 时明确记录 SKIP。验收标准是主领域正确、事实来自工具、无路由失败/技能拒绝循环或凭空成功，不要求逐字文案。
- [ ] 5.3 对照 design.md 的 UI-01～10、BE-01～09、EX-01～14 逐项核对已有自动化结果或明确 SKIP 原因，更新本文件对应复选框前运行 `openspec validate fix-agent-tag-context-and-routing --strict` 并确保通过；不得将未执行的真实模型项标记为已验证。
