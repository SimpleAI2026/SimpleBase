# Tasks

## 1. 统一云助手侧栏操作可见性

- [x] 1.1 修改 `AgentWorkspaceSidebar.vue`，让所有内置与自定义标签行的 `+`、`⋯` 常显且保持原 Popover 行为；补充对应测试并运行 `cd ui && yarn test --run tests/AgentManager.test.ts`，确认未悬浮时按钮可见、两个菜单均可打开。
- [x] 1.2 将会话行 `⋯` 改为默认不可见、行悬浮与行聚焦可见的稳定布局，保持会话选择、重命名和归档事件不变；补充可见性类及真实 Popover 回归测试并运行 `cd ui && yarn test --run tests/AgentManager.test.ts tests/agent-collab-ui.test.ts`。

## 2. 统一云助手弹窗尺寸与通用组件复用

- [x] 2.1 删除 `ThreadRenameModal.vue` 的 440px 和 `PlanConfirmDialog.vue` 的 720px 宽度覆盖，复核 `AgentTagModal.vue`、`AgentGroupMembersModal.vue` 均直接继承 `SbModal` 默认值；增加四个弹窗的真实 Dialog 尺寸断言并运行相关云助手组件测试，确认都使用 520px 默认最大宽度且业务提交行为不变。
- [x] 2.2 在 `ui/tests/SbModal.test.ts` 补充默认宽度、窄屏收缩类、短内容自适应和既有长内容滚动结构断言，不修改通用组件的 props 与事件；运行 `cd ui && yarn test --run tests/SbModal.test.ts`，确认 CSS 变量、标题、正文、footer 和关闭行为全部通过。
- [x] 2.3 更新 `ui/AGENTS.md` 的云助手弹窗约定，将计划确认弹窗描述改为继承 `SbModal` 默认 520px，并明确四个云助手业务弹窗不得设置私有宽度；检查文档不再残留计划确认使用 720px 的旧说明。

## 3. 集成验证与浏览器验收

- [x] 3.1 运行 `cd ui && yarn typecheck`，确认 TypeScript 与测试类型检查 0 错误。
- [x] 3.2 运行 `cd ui && yarn test`，确认前端完整测试通过且覆盖率达到项目阈值；若出现失败，区分本次回归与工作区既有失败，不隐藏失败结果。
- [x] 3.3 运行 `cd ui && yarn build`，确认 Tailwind 类、Vue 模板和生产构建成功，并检查未产生需要提交的额外构建产物。
- [x] 3.4 在真实浏览器验收云助手：标签按钮未悬浮也可见；会话按钮仅悬浮/聚焦显示；键盘可打开菜单；长标签不溢出；四个弹窗桌面端同宽，窄屏无横向溢出，短内容自适应，长计划仅正文滚动且标题与底栏可见；抽查设置和项目创建弹窗未发生非预期尺寸变化。
- [x] 3.5 运行 `openspec validate unify-agent-sidebar-actions-and-modals --strict`，确认 proposal、delta spec、design 与 tasks 一致且严格校验通过。
