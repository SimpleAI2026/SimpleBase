# Tasks

## 1. 子 run 事件与结束原因

- [x] 1.1 在 `internal/agentrun/group_runner.go` 将首个 `run` 事件移到 `OnRunID` 发布之前；新增回调内同步 `ReplayRunEvents` 的竞态回归测试，并验证后续 token 可订阅。运行 `CGO_ENABLED=1 go test ./internal/agentrun/ -run 'Test.*(RunTask|RunEvent)'`，同时保留缓存淘汰与真实 `stream_gap` 测试通过。
- [x] 1.2 调整协作子 run 收尾，保留 `timeout` 等具体 `result.Reason`，仅在需要时回退为 `error`；补充超时结束帧与 `llm_timeout` 落库测试。运行相关 `internal/agentrun` 与 `internal/api/agenthttp` 定向测试。

## 2. 前端终态与事件归属

- [x] 2.1 在 `ui/src/utils/tool-cards.ts` 增加共享收尾纯函数，只转换未完成的生成中、待执行、执行中、待确认卡，保留已有成功/失败结果；在 `ui/tests/tool-cards.test.ts` 覆盖 timeout、canceled、interrupted、混合结果及无状态卡片，运行 `cd ui && yarn test --run tests/tool-cards.test.ts`。
- [x] 2.2 修改 `useAgentConversation`：所有 run 结束先收敛工具卡，`timeout` 映射为 `llm_timeout` 的可重试、可继续失败而非 done；在 `ui/tests/useAgentConversation.test.ts` 覆盖实时提示、恢复入口、其他结束原因不回归，并运行该测试文件。
- [x] 2.3 修改 `useAgentCollaboration`：子 run 内容处理器使用固定 run 作用域，子 run 结束按原因收尾并提示超时，轮次结束对未完成 runtime 兜底为中断，续接错误不改业务终态；在 `ui/tests/useAgentCollaboration.test.ts` 覆盖迟到旧帧隔离、子 run timeout、轮次兜底和 `stream_gap`，运行该测试文件。
- [x] 2.4 修改 `ui/src/utils/chat-messages.ts` 与 `AgentToolCard.vue`，历史按 run 终态收敛卡片，执行中改为显式非终态枚举，超时/取消/中断默认折叠并显示状态；同步中英文语言包。更新 `ui/tests/chat-messages.test.ts`、`ui/tests/agent-toolcard-variants.test.ts` 和必要的组件测试，运行这些测试及 `ui/tests/i18n.test.ts`。

## 3. 集成与浏览器验收

- [x] 3.1 运行 `CGO_ENABLED=1 go test ./internal/agentrun/ ./internal/api/agenthttp/ ./internal/app/ -run 'Test(ArchitectureGate|.*Run|.*Turn|.*Collab|.*Agent)'` 及 `go test ./internal/app -run TestArchitectureGate`，确认事件生命周期、架构门禁通过且无 systemdb 基线上升。
- [x] 3.2 运行 `cd ui && yarn typecheck && yarn test && yarn build`，确认测试与覆盖率阈值通过；在仓库根运行 `./build.sh` 将前端同步到 embed 并完成服务构建。
- [x] 3.3 用隔离实例和有限 fake LLM 剧本执行真实浏览器长任务：首帧前续接后持续展示 token、多个工具调用与心跳，而非结束时批量刷新；成功工具结果正常折叠，失败/超时/取消的未完成卡分别进入中断/超时/取消，超时提示与恢复入口在刷新后保留。记录 DOM 采样、工具状态和服务端结束原因。
- [x] 3.4 回到 `fix-agent-conversation-auto-scroll` 重跑其任务 3.3 的真实浏览器验收，确认持续流式增长自动到底、上滚暂停、回底/按钮恢复和会话切换；全部满足后勾选该变更的 3.3。
- [x] 3.5 运行 `openspec validate fix-agent-stream-lifecycle --strict` 与 `openspec validate fix-agent-conversation-auto-scroll --strict`，并检查涉及文件 `git diff --check`；清理所有隔离服务、浏览器会话和临时产物。

## Workflow follow-up

- 两个变更均完成评审与验收后，再分别 archive；不要因新变更完成而隐式归档自动滚动变更。
