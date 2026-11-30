# Tasks

## 1. 补齐日志 SDK、CLI 与技能

- [x] 1.1 在 `packages/go-sdk` 保留原 `SearchLogs` 签名并增加带时间窗口的检索与日志统计方法，编码现有 `from/to/group_by` 参数；新增 httptest 覆盖查询参数、空窗口省略和原方法兼容，运行 `go test ./packages/go-sdk` 通过。
- [x] 1.2 在 `internal/sbcli` 增加统一 `--since/--until` 解析、只读 `log stats` 和 `log search --since`，同步命令表、快照与只读期望；用 CLI httptest 覆盖相对/绝对时间、统计参数、默认窗口、非法输入零请求及退出码 2，运行 `CGO_ENABLED=1 go test ./internal/sbcli/ -run 'Test.*Log|TestCommand|TestSkill'` 通过。
- [x] 1.3 更新 `internal/agentbridge/agentskills/simplebase/references/logs.md` 与必要的技能索引说明，明确 `log stats --group-by level --since 24h`、`log search --since 1h` 和只读标注；运行 `CGO_ENABLED=1 go test ./internal/agentbridge/agentskills/ ./internal/agentbridge/ -run 'TestSkill|TestEmbedded|Test.*ReadOnly'`，确认示例命令全部可分发且权限分类一致。

## 2. 隔离并恢复多个协作会话

- [x] 2.1 在 `useAgentCollaboration` 增加导航专用的前台清理方法，关闭全部连接并重置运行、轮次、任务、确认、帧归属和待重试键；在 `useThreadNavigation.detachRun` 接入且不调用取消 API。扩展 `useAgentCollaboration.test.ts` / `useThreadNavigation.test.ts` 验证 A 运行中切 B 后 B 可发送、旧状态不继承且后端未取消，运行 `cd ui && yarn test --run tests/useAgentCollaboration.test.ts tests/useThreadNavigation.test.ts` 通过。
- [x] 2.2 在 `agent-stream.ts` 为连接增加关闭后停止分发、结束回调与重连的守卫；用 held SSE 响应覆盖 close 后推入 token/end、快速切换和既有 error/end/cancel 时序，运行 `cd ui && yarn test --run tests/agent-turn-stream.test.ts tests/useAgentConversation.test.ts` 通过。
- [x] 2.3 增加 A→B→A 集成回归：B 可独立恢复/发送且使用新幂等键，返回 A 可恢复最新轮次，同一次发送重试仍复用原键；运行 `cd ui && yarn test --run tests/useAgentCollaboration.test.ts tests/useThreadNavigation.test.ts tests/agent-turn-stream.test.ts tests/AgentManager.test.ts`，确认无旧帧写入新会话。

## 3. 完成场景化欢迎页与统计入口

- [x] 3.1 在当前工作树的群模式 `AgentWelcome` 基础上补齐定时群“创建任务/现有任务/运行记录”默认提示与告警、固定助手场景，必要时同步 `internal/agentrun/tags.go` 默认值；不得回退进行中的群上下文改造。扩展 `agent-welcome-confirm.test.ts`、相关后端默认值测试和中英文语言包，运行 `cd ui && yarn test --run tests/agent-welcome-confirm.test.ts tests/i18n.test.ts` 及对应 `internal/agentrun` 测试通过。
- [x] 3.2 为统计群增加独立“生成统计图表”动作，经 `AgentManager` 路由到 `{ name: 'data-browser' }`，保留表/KV/对象提示只填草稿；补测试断言该动作不写草稿、不弹替换确认、不调用 `streamTurn`，运行 `cd ui && yarn test --run tests/AgentManager.test.ts tests/agent-welcome-confirm.test.ts` 与 `yarn typecheck` 通过。

## 4. 集成与交付验证

- [x] 4.1 执行 `gofmt` 检查本变更 Go 文件、`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`go test ./packages/...`、`go test ./internal/sbcli/ ./internal/agentbridge/... ./internal/agentrun/`、`go test ./internal/app -run TestArchitectureGate` 和 `cd ui && yarn typecheck && yarn test && yarn build`；若有失败先区分本变更与既有基线，不通过不得勾选。
- [x] 4.2 按用户原始场景做端到端复验：Agent 成功执行 `log stats` 与 `log search --since`，两个协作会话可交替后台运行与恢复输出，定时/告警/统计欢迎入口各自正确且统计动作进入数据浏览页；无真实模型 profile 时明确记录模型项 SKIP，并用确定性 CLI/HTTP 与 UI 集成结果覆盖其余路径。
- [x] 4.3 检查 `git status` 仅保留预期源码、测试和 OpenSpec 文件，清理本次生成的临时产物，确认无新依赖、公开路由、SSE/DTO 或锁文件变更；运行 `openspec validate fix-agent-console-tools-and-sessions --strict` 通过并核对全部 delta 场景均有验证结果。
