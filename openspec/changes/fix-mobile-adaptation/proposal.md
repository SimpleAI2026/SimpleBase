# Proposal

## Why

对 `ui/` 的静态审查发现手机端存在一处功能 bug 与两处明显体验缺陷：移动端侧栏抽屉点击菜单后路由已切换但抽屉不关闭，遮住整个页面；云助手输入框未判断 IME 组合输入，中文输入法按 Enter 确认候选词会直接发送，且手机虚拟键盘没有 Shift 键导致无法换行；云助手页窄屏下群/会话导航整段堆在对话区上方，会话一多就要长滚动才能到输入框。同时弹窗高度上限仍用 `100vh`（移动浏览器地址栏伸缩会裁切）、部分行内按钮触摸目标偏小、移动端回归只有一条 375px E2E 用例，需要一并收敛。

## What Changes

- **修复移动端导航抽屉**：窄屏 Sheet 侧栏中点击任一菜单项完成路由跳转后，抽屉 MUST 自动关闭；`DefaultLayout` 消费 `NavMenu` 已有的 `navigate` 事件（或等价的路由监听）调用 `setOpenMobile(false)`。
- **修复云助手输入框键盘行为**：`AiChatComposer` 的 Enter 发送逻辑增加 IME 组合输入判断（`isComposing`），组合期间不发送；窄屏（无 Shift 键的触屏设备）提供可用的换行途径，发送仍可由发送按钮完成，桌面端 Enter 发送 / Shift+Enter 换行习惯不变。
- **收敛云助手页窄屏布局**：窄屏下工作台导航（群 + 会话列表）改为可折叠/抽屉式呈现，进入会话后对话区与输入框 MUST 无需长滚动即可达；宽屏现有双栏布局不变。
- **弹窗视口高度单位**：`DialogContent` / `SbModal` / `SettingsModal` 的高度上限从 `100vh` 改为 `100dvh`，避免移动浏览器动态工具栏裁切；宽度、居中与正文滚动契约不变。
- **触摸目标**：云助手工作台导航等行内小按钮（如 24px 的 `size-6`）扩大有效点击区域，主导航 `h-11` 的既有约定不回退；视觉尺寸可保持不变，通过扩大命中区实现。
- **移动端回归覆盖**：为核心控制台页面补 375px 视口「不横向溢出 + 关键操作可达」的 E2E 巡检，覆盖本次修复的抽屉关闭与输入框行为。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`: 新增移动端导航抽屉、云助手输入框键盘/输入法行为、窄屏工作台布局、弹窗视口高度与触摸目标、窄屏回归巡检的要求；既有引导、三态、i18n 等要求不变。

## Impact

- 前端：`ui/src/layouts/DefaultLayout.vue`、`ui/src/components/NavMenu.vue`（仅事件消费侧）、`ui/src/components/agent/AiChatComposer.vue`、`ui/src/pages/AgentManager.vue`、`ui/src/components/agent/AgentWorkspaceSidebar.vue`、`ui/src/components/ui/dialog/DialogContent.vue`、`ui/src/components/modal/SbModal.vue`、`ui/src/components/SettingsModal.vue`。
- 测试：`ui/tests/` 相关单测（输入框键盘行为、窄屏布局约定）、`tests/e2e/cases/` 新增或扩展 375px 视口用例。
- 不影响：后端 API、SSE 帧、路由路径、公开契约；不新增第三方依赖，不改 `package.json` / `vite.config.ts` / `tsconfig.json`。
- 风险：`AgentManager` 窄屏结构调整涉及既有 `data-sidebar-*` / `data-tour` 锚点与 E2E 选择器，需同步核对 `ui/tests/page-tours.test.ts` 与相关 E2E 用例。
