# Tasks

## 1. 移动端导航抽屉关闭（D1）

- [x] 1.1 `DefaultLayout.vue` 经 `useSidebar()` 取 `setOpenMobile`，在 `<NavMenu>` 上监听既有 `navigate` 事件调用 `setOpenMobile(false)`；验证 `ui/tests/` 中 DefaultLayout 相关用例通过
- [x] 1.2 新增单测：模拟窄屏打开抽屉后触发 `NavMenu` 的 `navigate`，断言 `openMobile` 变为 `false`（含点击当前已选中项、路由不变的场景）；验证新用例通过且宽屏行为无回归

## 2. 云助手输入框 IME 与触屏换行（D2）

- [x] 2.1 `AiChatComposer.vue` 的 `onKeydown` 增加 `isComposing`（含 `keyCode 229` 兜底）判断，组合输入期间不发送；新增单测触发带 `isComposing` 的 Enter keydown，断言不 emit `send`、草稿保留，用例通过
- [x] 2.2 用 `useMediaQuery('(pointer: coarse)')` 判定触屏形态：触屏 Enter 换行不发送、发送只走按钮；非触屏维持 Enter 发送 / Shift+Enter 换行；单测分别桩两种媒体查询结果覆盖三条键盘路径，全部通过
- [x] 2.3 按形态补充输入提示文案，`zh-CN.ts` / `en-US.ts` 同步新增 `components.aiComposer.*` key；验证 `ui/tests/i18n.test.ts` 与 `yarn typecheck` 通过

## 3. 窄屏云助手工作台导航折叠与触摸目标（D3、D5）

- [x] 3.1 `AgentManager.vue` 窄屏将 `AgentWorkspaceSidebar` 包入页内折叠容器：无会话默认展开、选中群/会话后收起为「当前名称 + 展开按钮」摘要条，深链带会话时默认收起；宽屏双栏与全部 `data-tour` / `data-sidebar-*` 锚点不变；单测覆盖收起/展开与选择会话后自动收起
- [x] 3.2 `AgentWorkspaceSidebar` 群行 `size-6` 操作按钮按 D5 加 `after:` 伪元素扩展命中区（约 44px），视觉尺寸不变；单测或源码断言命中区 class 存在，且不引入横向溢出
- [x] 3.3 同步核对并更新受折叠影响的既有测试（`AgentManager.test.ts`、`page-tours.test.ts`、`page-tour-autostart.test.ts` 等）；验证 `cd ui && yarn test` 相关文件全绿，引导锚点缺失时按既有跳过机制处理

## 4. 弹窗动态视口高度（D4）

- [x] 4.1 `DialogContent.vue`、`SbModal.vue`、`SettingsModal.vue` 三处 `100vh` 改为 `100dvh`，宽度/居中/正文滚动不动；更新 `SettingsModal.test.ts` 等类名断言并补「不含 100vh」断言，`yarn test` 相关用例通过

## 5. 375px E2E 巡检与整体验证（D6）

- [x] 5.1 `tests/e2e/cases/00-global/` 新增窄屏用例：`cli set viewport 375 812` 遍历核心控制台路由断言 `document.documentElement.scrollWidth <= 375`，覆盖「抽屉内点击菜单（含当前项）后抽屉关闭」；用例结束恢复 1280 视口，`tests/e2e/run.sh --only 00-global` 通过
- [x] 5.2 `tests/e2e/cases/02-agents/` 补窄屏用例：选中会话后导航收起、消息区与输入框视口内可见、可重新展开切换会话；`tests/e2e/run.sh --only 02-agents` 通过（含既有 `10-plan-collapsed.sh`）
- [x] 5.3 巡检若暴露非本变更引入的溢出，修复阻断项、其余记录为后续变更（design Risks）；验证交付前 `cd ui && yarn lint && yarn typecheck && yarn test && yarn build` 全绿

## Workflow follow-up

- 满足项目评审要求后执行 `openspec archive fix-mobile-adaptation`，delta 合入 `openspec/specs/console-ui/spec.md`。
- 归档后核对主 spec 新增需求与场景完整。
