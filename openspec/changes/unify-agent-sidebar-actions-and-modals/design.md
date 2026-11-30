# Design

## Context

动机与验收行为见 `proposal.md` 和 `specs/console-ui/spec.md`。当前 `AgentWorkspaceSidebar.vue` 在标签行的两个操作按钮上使用 `opacity-0 group-hover/row:opacity-100`，会话行则使用 `hidden group-hover:flex`。项目已经存在通用 `SbModal`：默认最大宽度为 520px，通过 `--sb-modal-max-w` / `--sb-modal-min-w` 下发尺寸，并统一提供标题、正文滚动、底栏和关闭按钮。云助手四个业务弹窗均已使用该组件，但会话重命名覆盖为 440px、计划确认覆盖为 720px。

本次只改 Vue/Tailwind 表现层，不新增依赖，不改变 `components/ui/` 的 reka-ui 基础组件风格，也不改变弹窗业务状态与事件协议。

## Goals / Non-Goals

**Goals:**

- 用最小改动区分标签行与会话行的操作可见性，并保持行布局稳定、键盘可达。
- 让云助手弹窗全部从 `SbModal` 默认值取得尺寸和外观，消除云助手局部宽度参数。
- 用真实 reka Popover/Dialog 测试锁定交互与尺寸，同时保留现有业务组件测试。

**Non-Goals:**

- 不修改 `SbModal` 的全局 520px 默认值，不统一其他页面显式声明的 640px、720px、880px、960px 等宽弹窗。
- 不新增另一套 Modal、尺寸分档 API 或固定高度 API，不改 `DialogContent`、`AlertDialogContent` 和 `ConfirmAction`。
- 不重排弹窗表单字段，不改变标签、成员、会话或计划确认的保存与审批逻辑。

## Decisions

### 1. 标签操作常显，会话操作按行悬浮或聚焦显示

在 `ui/src/components/agent/AgentWorkspaceSidebar.vue` 中：

- 标签行 `+` 与 `⋯` 移除默认透明及悬浮恢复透明的类，保留既有尺寸、图标、aria-label、Popover 和事件。标签名称、待办角标、会话计数及选中样式不变。
- 会话行 `⋯` 保持非悬浮时不可见，改用可见性工具类配合 `group-hover` 与 `group-focus-within`，避免显示/隐藏时改变行内布局；外层会话获得键盘焦点时显示更多入口，随后可 Tab 到该按钮。
- 不调整会话选择按钮、时间、运行状态或预览文本。必要时只为测试补充稳定的 `data-*` 定位钩子，不引入新的业务状态。

替代方案是四处都常显或继续只用 `hidden` / `group-hover:flex`；前者不符合需求，后者会造成布局跳动且无法表达聚焦显示，因此不采用。

### 2. 复用现有 `SbModal`，不创建平行通用组件

保留 `ui/src/components/modal/SbModal.vue` 作为唯一业务弹窗壳及其现有 props、事件和 DOM 结构。该组件已经统一提供：

- `maxWidth = 520` 的默认最大宽度，以及窄屏 `max-w-[calc(100%-2rem)]` 收缩；
- 统一遮罩、边框、圆角、间距、标题、描述、底栏和关闭按钮；
- `max-h-[calc(100vh-2rem)]` 的视口限高、短内容自适应高度、长内容仅正文纵向滚动；
- 正文 `px-1 -mx-1` 的焦点环保护，实施时不得删除。

云助手调用方按以下方式收敛：

- `AgentTagModal.vue` 与 `AgentGroupMembersModal.vue` 已继承默认值，保持现有调用方式并复核没有局部外壳尺寸覆盖。
- `ThreadRenameModal.vue` 删除 `:max-width="440"`。
- `PlanConfirmDialog.vue` 删除 `:max-width="720"`，保留其计划编辑 footer 插槽和审批逻辑。
- 四个弹窗均不新增 `minWidth`、固定高度或私有 Dialog 包装。其他业务页面继续按内容需要显式传入 `maxWidth`。

替代方案是新建云助手专用 Modal 或把全局默认值改为 720px；前者继续分裂样式，后者会扩大所有未显式设置宽度的弹窗，均不采用。

### 3. 测试同时覆盖组件契约与真实交互

- 在侧栏测试中遍历内置与自定义标签，断言两个操作按钮没有默认隐藏/透明类；用真实 Popover 分别打开 `+` 和 `⋯`，确认原菜单仍可用。
- 断言会话更多按钮保留默认不可见、行悬浮和行聚焦可见类；继续通过真实 Popover 验证重命名与归档入口。
- 在 `ui/tests/SbModal.test.ts` 增加默认 520px CSS 变量断言，保留现有视口限高、正文滚动、footer 和关闭行为测试。
- 在云助手组件测试中使用真实 `SbModal` + Dialog（`realDialogStubs` / `installJsdomPolyfills`），逐个确认四个业务弹窗未传私有宽度并呈现同一默认尺寸；业务表单测试仍可沿用现有 SbModal 桩。
- jsdom 不计算真实悬浮样式和视口布局，因此浏览器手工验收覆盖未悬浮/悬浮/键盘导航、窄屏、长计划滚动与短重命名弹窗。

## Risks / Trade-offs

- [计划确认从 720px 收敛到 520px 后内容更密集] → 保留统一正文滚动，检查长目标、长任务消息、依赖文本和 footer 在桌面与窄屏下无横向溢出；不通过云助手局部加宽规避。
- [仅改 class 可能在 jsdom 中“通过”但真实悬浮不生效] → 使用 Tailwind 标准 `group-hover` / `group-focus-within` 选择器，并在浏览器实际悬浮和 Tab 导航验收。
- [标签按钮常显后压缩长标签名称] → 保留按钮 `shrink-0` 与名称 `min-w-0 flex-1 truncate`，检查长名称、待办角标和会话计数并存时不溢出。
- [误改全局弹窗会扩大回归面] → 不修改默认宽度和其他页面显式尺寸，完整运行前端测试并抽查设置、项目创建等默认弹窗。

## Migration Plan

这是纯前端交互与样式调整，无数据迁移或接口兼容步骤。实施顺序为侧栏、云助手调用方、测试与 `ui/AGENTS.md` 约定同步，随后执行前端 typecheck、test、build 和浏览器验收。若出现问题，可整体回退这些组件与文档改动，不影响后端数据和已保存会话。
