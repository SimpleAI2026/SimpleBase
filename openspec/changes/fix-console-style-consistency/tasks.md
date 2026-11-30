# Tasks

## 1. 提示词按钮与 API 预览字号

- [x] 1.1 修改 `ui/src/components/agent/AgentTagOverview.vue` 提示词卡片按钮：`items-start` → `items-center`、图标去 `mt-0.5`，保留 `min-w-0` 与换行可读；在 `ui/tests` 对应组件测试补对齐 class 与多行不溢出断言，`yarn test` 相关用例通过
- [x] 1.2 修改 `ui/src/pages/ApiPreview.vue` 条目按钮的方法 + 路径行补 `text-xs` 与分类行一致；在 ApiPreview 测试补字号 class 断言，`yarn test` 相关用例通过

## 2. 运行失败携带具体错误

- [x] 2.1 后端：`internal/agentrun/run.go` 的 `finishRun` 失败分支生成错误详情（`agentbridge.ClassifyError(runErr)` 的 `Message`，空则 `err.Error()`，`strutil.Truncate(..., 300)`；取消不写详情），随 run 收尾写入 `sys_agent_runs.error`（扩展 agentrun 内部状态/指标更新与 `internal/systemdb/agent_runs.go` 实现，不改门禁允许范围）；`go test ./internal/agentrun/ ./internal/systemdb/` 通过并含详情落库与截断用例
- [x] 2.2 后端：`internal/systemdb/agent_threads.go` 的 `ListAgentMessages` 增取 `COALESCE(r.error, '')`，`systemdb.AgentMessage` 与 `internal/api/agenthttp/agent_dto.go` 的 `messageDTO` 增加 `error_message`（`omitempty`）；补消息列表透传测试，`go test ./internal/systemdb/ ./internal/api/agenthttp/` 通过
- [x] 2.3 前端：`ui/src/locales/{zh-CN,en-US}.ts` 增加 `pages.agents.runFailedWithDetail`（`运行失败: {detail}` / `Run failed: {detail}`）；`ui/src/utils/agent-errors.ts` 增加统一格式化入口（详情优先 → 错误码映射 → `runFailed` 兜底），补 `agent-errors` 与 i18n key 一致性测试
- [x] 2.4 前端：`useAgentConversation.onError`、`useAgentCollaboration` 任务失败路径与 `ui/src/utils/chat-messages.ts` 的 `toChatMessage` 统一走 2.3 格式化函数，`ui/src/services/types/agent.ts` 的 `AgentMessage` 增加 `error_message`；补实时错误、历史消息（有/无详情）测试，`yarn typecheck && yarn test` 通过

## 3. 弹窗尺寸统一与审计

- [x] 3.1 以最新源码 `./build.sh` 构建后实测群设置（`AgentTagModal`）与计划确认（`PlanConfirmDialog`）弹窗渲染宽度；若差异来自 `internal/web/dist` 旧构建则同步产物修复，若来自内容撑开或私有 class 则定位修正；实测两弹窗最大宽度一致、内容超高仅正文滚动，并在 design 实施记录写明差异根因
- [x] 3.2 全量审计 `SbModal` 调用方与绕过 `SbModal` 的 `DialogContent` 使用，按 design D4 分档结论修正越规项（同域同用途不同档 / 私有 Dialog 外壳 / 固定高度不写滚动）；审计清单与结论记入 design 实施记录
- [x] 3.3 新增 `ui/tests` 源码断言测试（参照 `ui/tests/modal-input-layout.test.ts`）：`AgentTagModal` / `AgentGroupMembersModal` / `ThreadRenameModal` / `PlanConfirmDialog` 不得传 `maxWidth` / `minWidth`、不得出现固定高度类；`yarn test` 通过

## 4. 集成验证

- [x] 4.1 后端 `CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`go test ./internal/app -run TestArchitectureGate`、`go test -race ./internal/agentrun/ ./internal/api/ ./internal/app/` 通过
- [x] 4.2 前端 `cd ui && yarn typecheck && yarn test && yarn build` 通过（覆盖率不低于阈值），`./build.sh` 同步 `internal/web/dist`
- [x] 4.3 真实链路复验四处用户场景：标签总览提示词按钮居中、运行失败气泡与刷新后历史消息均显示「运行失败: <具体错误>」、API 预览分类与条目同字号、群设置与计划确认弹窗同宽；用 `tests/e2e/run.sh` 或手动实测记录结果

## Workflow follow-up

- 实施记录（弹窗差异根因、审计清单、实测结果）补入 design.md 后，满足项目评审要求再 `openspec archive fix-console-style-consistency`。
- 归档后确认 delta 合入 `openspec/specs/console-ui/spec.md`。
