# SimpleBase 前端约束（ui/）

Vue 3 + TypeScript + Vite 控制台。技术栈固定：Pinia、vue-router、Tailwind CSS v4、reka-ui（shadcn-vue 风格）、vue-sonner、axios、ECharts（图表）、Monaco Editor（SQL/Go 编辑器）、marked + DOMPurify（文档渲染）、driver.js 1.5.x（使用引导）。面向使用者的说明见 [README.md](./README.md)。

## 目录职责

| 目录 | 职责 | 约束 |
| --- | --- | --- |
| `src/pages/` | 路由页面（Home / Dashboard / Databases / DataBrowser / ApiPreview / KeyValue / S3Manager / GoFunctions / FunctionTriggers / CronJobs / AgentFleet / AgentDetail / AgentRuns / AgentRunView / AgentWorkspace / Logs / Users / DocsWiki） | 页面只做数据编排与布局；新页面必须在 `router/index.ts` 注册并配 `meta.titleKey`，需角色控制的配 `meta.requiresRole`；Users 页为页签级权限（平台账号仅 `superadminl1`，终端用户/OAuth2 为当前项目管理员），不再设置整页角色门禁。全局设置不是全页，见 `SettingsModal` |
| `src/components/ui/` | 基础组件库（button / table / dialog / select 等，shadcn 风格） | **视为本地 fork 的库代码**：只增删组件不改风格约定；删除组件前必须全局确认零引用 |
| `src/components/` | 业务组件：`databases/` `agent/` `cronjob/` `gofunction/` `settings/` `platform/` `s3/` `sandbox/` `editor/` `docs/` `bi/` 分域；`modal/` 只放通用 `SbModal`，业务弹窗一律归所属域（如 `gofunction/GoFunctionModal`、`platform/LoginModal`、`agent/ThreadRenameModal`），不在 `modal/` 下新增业务文件，加顶层通用件（ConfirmAction / NavMenu / PageContainer / TablePager / SettingsModal / GlobalProjectSwitcher / TrendChart / SbAsyncRegion / SbEmptyState / SbErrorState / SbTabsPanel / SbCodeBlock / UserMenu 等；`dashboard/` 放监控大盘专用卡，如 `AgentRuntimeCard`） | 命名 `PascalCase.vue`；业务组件不得反向被 `ui/` 依赖。`bi/` 是数据看板（planv6.7）：**只有 `BiChart.vue` 直接使用 echarts**，其余组件只传 option 或渲染描述；图表构造、类型兼容、自动推断、筛选合成全在 `utils/bi-*.ts` 纯函数里 |
| `src/services/` | API 层：`api.ts`（固定导出 `httpApi`）→ `http-api.ts`（按域组装 `http-api/{platform,data,agent}.ts`）→ `http.ts`（axios 实例、token 存取、401 处理）→ `types.ts`（契约） | 所有请求只经 `api.*`；页面禁止直接 import axios 或 `http-api` |
| `src/stores/` | Pinia store（auth 登录态与角色 / project 项目切换 / settings） | 跨页面状态才进 store；组件内状态用 `ref` |
| `src/composables/` | 组合函数（usePagination / useLoadState / useLocale / useBiDashboard / useBiQuery / useBiTheme / useBiDataSource / useBiDetail / useAgentConversation / useAgentCollaboration / useAgentWorkspace / useActiveRunsPoll / useAgentTagEditor / useStarterThread / useThreadNavigation / useAgentDirectory / useAgentSender / useAgentRunLayer / useHumanTasks / useThreadCapabilities / useWorkspaceView / useQueryPatch / useStarterLaunch / useApiParamOptions / useCanWrite / useProjectReload / useFilterChips / useKvEditor / useRowAction） | 在组件外取文案用 `@/locales` 导出的 `t()`，不要在 composable 里调 `useI18n()` |
| `src/locales/` | i18n 文案源（`zh-CN.ts` 权威树、`en-US.ts` 同构、`index.ts` 实例与 `setI18nLocale`） | 唯一文案来源；不得在别处新建语言包 |
| `src/layouts/` | DefaultLayout（`/console` 控制台）/ DocsLayout（`/docs` 文档站）；Home 页独立于两布局 | — |
| `src/docs/` | 文档目录、按需加载 / 搜索、Markdown 安全渲染 | 文档正文来自仓库根 `docs/`；新增文档遵循 `docs/README.md` 并通过 `ui/tests/docs-content.test.ts` 的链接、锚点与 frontmatter 校验；大型上游镜像不要进首页 chunk |

## API 层规则

- 接口契约集中在 `services/types.ts`（桶文件，实体按域拆在 `services/types/{platform,data,agent,api}.ts`，全仓仍从桶文件引入）；后端字段用 snake_case 转 camelCase 的映射函数（`toProjectItem` 风格，位于 `services/converters/`），不透传 raw。项目级路径只经 `services/paths.ts` 的 `projectPath()` 构造，列表读取经 `services/wire.ts` 的 `listOf()`。
- 路径构造函数模式：`xxxPath(projectId, …)` 统一 `encodeURIComponent`。
- 运行时 mock 层（`mock.js` / `mock-kv.js` / `VITE_USE_MOCK` / `isMock` 徽标）已于 v4.0 退役，**不得重新引入**；新增接口只需改 `types.ts` + 对应域的 `http-api/{platform,data,agent}.ts`，单测桩统一走 `src/test/api-mock/`：按 `http-api` 的域拆成 `platform.ts` / `data.ts` / `agent.ts`，`index.ts` 按原键顺序拼成单例 `api` 并提供 `resetApiMocks`；测试仍从 `@/test/api-mock` 导入，新增命名空间放进对应域文件，各域文件不得自行调用默认值函数。

## admin（系统）项目规则

`stores/project.ts` 中 `ADMIN_PROJECT_ID`（= 后端 `ReservedSystemProjectID`）、`isAdmin` getter 是唯一判定入口：

- `Databases.vue`：admin 下**隐藏**新建数据库按钮与删除按钮，**保留**「查看数据」（展开集合）与「SQL」（只读查询）入口。
- `CollectionPanel` / `DocumentListModal` / `SqlWorkModal` 通过 `readonly` prop 进入只读模式：隐藏写按钮、SQL 仅显示「查询」模式。
- 前端只读是**体验层**的；真正的保护在后端（`ErrSystemProtected`），前端不得假设后端不校验。

## 登录态与角色（login-auth-plan）

- `stores/auth.ts` 是登录态唯一入口：JWT access/refresh 自动轮换（`services/http.ts` 存取）；未登录可继续用 API Key（SettingsModal 设置）。
- 角色 `superadminl1` > `admin`（只读管理员）> `user`；判定一律用 getter（`isSuper` / `isAdminRole` / `isUser` / `canWrite` / `canManageUsers` / `canViewUsers`），不得散落比较 role 字符串。
- `canWrite`：未登录（API Key 通道）沿旧行为可写；登录态下仅 superadminl1 与 user 可写，admin 只读。
- 401 统一由 auth store 记录 `lastUnauthorizedAt` 并打开 `LoginModal`（含 `must_change_password` 强制改密流程）。
- 路由级角色控制用 `meta.requiresRole`；Users 页使用组件内页签级权限，平台账号仍只经 `auth.isSuper` 展示。

## 多语言（i18n）

- 依赖为 `vue-i18n`（Composition API，`legacy: false`）。语言包是 `.ts` 静态导入，**不做懒加载**、不引入 `@intlify/unplugin-vue-i18n`。
- 语言只有 `zh-CN` 与 `en-US` 两种，**默认中文且不做浏览器探测**；语言状态存在 `stores/settings.ts` 的 `locale` 字段（与 `theme` 同一份 localStorage，`sb_settings_v1`），`setLocale()` 同步 `document.documentElement.lang`。
- 组件内用 `useI18n()`；**组件外**（`services/http.ts`、`utils/*`、`composables/*`、Pinia getter）一律用 `@/locales` 导出的 `t()`（即 `i18n.global.t`）—— `useI18n()` 在无组件上下文处会抛错。
- 「key 或已是文案」的兜底入口（`useLoadState({ fallback })`、`errorMessage(e, fallback)`）传 i18n key 即可，内部经 `resolveText()` 解析；传后端裸文案则原样保留。
- 带插值的文案用命名参数（`t('agentPhase.done', { secs, tokens, calls })`），不要在代码里拼接中文/英文片段。
- 以下**不属于**待迁移文案：代码注释、`services/http-api/*.ts`、`constants/llmProviders.ts` 的服务商名、`src/docs/*`（文档正文）、`src/components/ui/**`（fork 库代码，如 `DialogContent` 的 `Close`）。
- key 用命名空间点号：`common.*` / `nav.*` / `status.*` / `logLevel.*` / `cron.*` / `error.*` / `pages.<page>.*` / `components.<component>.*`。新增文案必须**同时**补 `zh-CN.ts` 与 `en-US.ts`，两棵树 key 集合必须完全一致（`ui/tests/i18n.test.ts` 会卡）。
- 路由标题走 `meta.titleKey`（不是 `meta.title`），由 `NavMenu` 与 `DefaultLayout` 的 `t()` 消费。
- 禁止在 `v-for` 模板里现拼 key；列表项文案用 `computed` 预算或绑定常量 key。
- 组件默认值（`SbModal` 的 `okText` / `cancelText`、`ConfirmAction` 的 `description`、`SbEmptyState` 的 `title` / `description`）走 `common.*`，但**必须保留 props 覆盖能力**（已翻译文案仍可由调用方传入）。
- 后端返回的自由文本不翻译：`agent-errors.ts` 只把已知错误码映射到 `error.<code>`，未知码回退后端原始 `message`。
- 不为 i18n 改 `vite.config.ts` / `tsconfig.json`，也不下调覆盖率阈值。

## 样式与 UI 约定

- Tailwind v4，样式写在 template 的 class 中；不写自定义 CSS 文件（全局仅 `style.css` 的主题 token）。
- **颜色只用语义 token**：表面用 `bg-background` / `bg-card` / `bg-muted` / `bg-accent`，文字用 `text-foreground` / `text-muted-foreground`，边框用 `border-border` / `border-input`，强调与状态用 `text-primary` / `text-destructive` / `text-success` / `text-warning` / `text-info`。业务页面不得新增十六进制、RGB、Tailwind 固定色（如 `text-blue-500`）或私有明暗色值；需要新颜色时只能在 `style.css` 定义同时覆盖 `:root` 与 `.dark` 的语义 token。
- 卡片沿用 `rounded-xl border bg-card`，选中态使用 `bg-accent`，主要操作使用 `primary`，不为单个页面发明另一套颜色、圆角或阴影。方法名、路径等技术标识用 `font-mono`，正文仍用系统字体。
- **页签统一胶囊样式**：多页签只经 `SbTabsPanel`，默认 `variant="default"`，与云助手胶囊页签一致；`variant="line"` 只保留给已定稿的设置面板，API 预览等页面不得自行改回下划线或新写 Tabs 骨架。
- **导航型页签**：云助手六个胶囊页签（顺序固定：`workspace` 协作群 / `fleet` 助手 / `approvals` 审批队列 / `models` 模型 / `mcp` MCP / `traces` Trace 日志）用 `components/agent/AgentConsoleTabs.vue`，它只渲染 `TabsList`、不渲染 `TabsContent`，选中态由路由名与 `query.tab` 推导、切换走 `router.push`。`AgentFleet.vue` 按 `query.tab` 分支渲染助手 / 审批队列 / 模型 / MCP / Trace 日志，与 `AgentWorkspace.vue` 统一包裹 `components/agent/AgentConsolePage.vue`：它把页签行放在页面说明之前，并把页签行高度与外壳间距合并成 CSS 变量 `--agent-tabs-offset`（当前 3.5rem）；整屏页引用 `100svh` 算高度时必须引用该变量，改页签高度或外壳 gap 时一起改。不要把整屏协作群路由塞进 `SbTabsPanel` 的内容槽（reka 的 `TabsContent` 会同时挂载两份页面）。助手页签顶部将说明文字、统计窗口与「新建助手」放同一行紧凑排布（不加 `ms-auto`）；助手名称统一经 `utils/agent-names.ts` 的 `AGENT_NAME_MAPPING` / `agentDisplayName` / `defaultAgentName` 解析；助手卡片只展示标签、描述与运行 / 设置按钮，不展示占比进度条、活跃或运行计数。
- **运行能力四态**：引擎可用性只经 `composables/useAgentCapabilities.ts`（`loading` / `unknown` / `ready` / `blocked`）。初始加载不是未知；只有请求失败才是 `unknown`（只显示可重试提示，**不得**在 `catch` 里写 `acpReady: false` 或据此禁用发送）；只有成功响应且 `acp_ready=false` 才是 `blocked`，并按 `acp_detail` 区分「未启用」与「内核缺失」。发起点统一读 `blockReason`；提示统一用 `components/agent/AgentCapabilityNotice.vue`，无提示时不渲染根节点。
- **纵向空间节奏**：新页面或调整内容密集型工作台时，主要区域之间用 `gap-6`，内容卡片用 `p-5`，页签与内容之间用 `mt-6`；同组表单项可用 `gap-3` / `gap-4`。不要叠加多层 `mb-*` 制造随机间距，也不为撑高页面新增固定高度；窄屏仍须折行且不出现横向溢出。API 预览的主网格、详情区和代码示例网格按此使用 `gap-6`。
- **手机端表单与操作**：输入网格默认单列，从 `sm` 或 `md` 再分栏；表单与操作区使用明确的 `gap-5` / `gap-6`，主要按钮在手机上 `w-full`、从 `sm` 恢复 `w-auto`。长标识允许换行或截断，列表高度按 `sm` / `lg` 分级，卡片可用 `p-4 sm:p-5`，不得依赖固定桌面宽度。
- **手机端导航与对话**（fix-mobile-adaptation）：①窄屏 Sheet 抽屉点击任一菜单项（含当前项）后必须关闭，接线在 `DefaultLayout` 的内部组件 `SidebarNav`（`useSidebar` 只能由 `SidebarProvider` 后代注入，`NavMenu` 保持无耦合，不要改成路由 watch——路由不变时关不掉）。②云助手窄屏下工作台导航经 `navCollapsed` 收起为摘要条（`data-nav-expand`），收起挂在 `select-thread` / `select-section` 事件上而非仅 `watch(threadId)`；整屏工作台用固定可视角高度的 flex 列，提示条与摘要条先占位，对话卡用 `min-h-0` / `flex-1` 吃掉剩余高度，不得再给对话卡单独写 `h-[calc(...)]` 按窄屏条件扣高度（否则 blocked/unknown 提示会把输入框推出视口）。③`AiChatComposer` 发送快捷键必须跳过 IME 组合输入（`isComposing` / `keyCode 229`）；`pointer: coarse` 触屏下 Enter 换行、只走发送按钮，placeholder 用 `placeholderTouch`。④弹窗高度上限一律 `100dvh`，不写 `100vh`（移动浏览器地址栏伸缩会裁切）。⑤行内小按钮的触摸命中区用窄屏 padding + 负 margin 扩展（如 `max-md:py-2.5 max-md:-my-2.5`，垂直到约 44px、水平每侧最多 2px 防相邻重叠），**不用 `after:` 伪元素**——E2E 点击检查会把按钮自身 `::after` 判为遮挡；触屏无 hover，行内 `invisible group-hover:visible` 的操作必须补 `max-md:visible`。375px 视口回归见 `tests/e2e/cases/00-global/12-mobile-viewport.sh` 与 `02-agents/11-mobile-workspace.sh`。
- 控制台「API 预览」不维护前端手写接口清单；新增接口以后端 `route_docs.json` 和 OpenAPI 为唯一数据源。新增模块 key 时，必须同步 `zh-CN.ts` / `en-US.ts` 的 `pages.apiPreview.modules.*`。
- 已定稿的规范不得回退：
  - 侧边栏菜单项 `h-11`（sm 下 `h-9`）、间距 `gap-1.5`；
  - 主内容区铺满全宽（不加 `max-w-*` 限制）；
  - 右上角顺序：使用文档 → 项目切换器（`w-56`）→ 设置（planv6.7 R4 已移除顶栏「刷新页面」，刷新只在各列表卡片头 `SbRefreshButton`）；
  - 页面标题只用 PageContainer 的 subtitle 单行（不加 h2 大标题）。
- **状态样式必须匹配 reka-ui 2.10.5 的真实属性**：它输出 `data-state`（`checked`/`unchecked`、`active`/`inactive`、`open`/`closed`）与 `data-disabled`/`data-highlighted`/`data-selected` 等，**没有**裸 `data-checked`/`data-unchecked`/`data-open`/`data-closed`。写 `data-[state=checked]:…`，不要写 `data-checked:…`；后者编译出的选择器永不命中，开关会「点了没反应」且无报错（`Switch` / `Dialog*` / `PopoverContent` / `SelectContent` / `Sheet*` / `TooltipContent` / `Combobox*` 都在这个坑里，见 planv5.0 §4.1）。
- **`data-active` 是唯一例外**：reka 的 `RovingFocusItem` 会给选中项渲染**空属性** `data-active`（`node_modules/reka-ui/dist/RovingFocus/RovingFocusItem.js`），所以 `TabsTrigger` 上写 `data-active:` 本来就能命中（`ui/tests/ui-state-attributes.test.ts` 已断言选中项 `data-active === ''`）。新代码仍统一写 `data-[state=active]:` 保持一致性；**不要**据此认为 `data-active:` 失效。
- 组件测试**不要桩掉 `src/components/ui/` 的 reka 交互组件**：`Select / Switch / Tabs / Popover / Command / Combobox / ToggleGroup / Slider / Dialog / Sheet / AlertDialog` 在 `src/test/helpers.ts` 里**已全部移除桩**，`uiStubs` 只保留展示类与布局类桩（Card / Table / Field / Sidebar 等）和应用层壳（`SbModal` / `ConfirmAction` / `SbEmptyState` / `ProjectScope` / `PageContainer` / `TablePager`）。原因：桩能发出真实组件发不出的值（如不存在的选项），也会无条件渲染弹层内容，让失效的下拉 / 菜单 / 开关假通过。
  - 需要真实弹层时，在测试文件顶层调用 `installJsdomPolyfills()`（补 `scrollIntoView` / pointer capture / `ResizeObserver`，并在每条用例后自动卸载包装器），用 `attachTo: document.body` 挂载，再合入对应的 stub 集合：`realPopoverStubs`（Popover + Command）、`realSelectStubs`、`realDialogStubs`（SbModal + Dialog）、`realAlertDialogStubs`（ConfirmAction + AlertDialog）、`realToggleStubs`。
  - 交互辅助都在 `helpers.ts`：`clickTab` / `openPopover` / `chooseFromPopover` / `clickInPopover` / `popoverEl` / `openSelect` / `pickSelectOption` / `selectOptions` / `selectTriggers` / `closeSelect` / `alertDialogEl` / `clickAlertDialog` / `dialogEl` / `closeDialog`。reka 的 `TabsTrigger` 响应 `mousedown`、`SelectItem` 响应 `pointerup`/键盘 Enter（jsdom 的 PointerEvent 不完整，用键盘路径），不要用 `.trigger('click')` 去碰它们。
  - 真实弹层关闭时**不渲染**内容：断言「选项里有什么 / 菜单里有什么」必须先打开再读 `document.body`，不要读 wrapper 文本。
  - 已知问题（真实组件才暴露，`tests/ConfirmAction.test.ts` 已锁定现状）：`ConfirmAction` 点「取消」会发两次 `cancel`、受控模式点「确定」会先多发一次 `cancel`。全仓没有 `@cancel` 消费者，故暂无实际后果。
- 图标用 `@lucide/vue`；按钮内图标加 `data-icon="inline-start"`（或 inline-end）配合样式钩子。
- **按钮尺寸规范**（planv6.7 `ui-simplify-ux-plan.md` S1）：卡片头 `CardAction` 与筛选栏按钮一律 `size="sm"`（次要 `outline`、主动作 `default`，每卡最多一个主动作）；表格行内操作 `variant="ghost" size="sm"`，删除用 `destructiveGhost`；行内图标按钮 `ghost` + `icon-sm` 并带 `aria-label`；chip / 小标签按钮 `size="xs"`。**不要**在 `<Button>` 上再写 `h-* / px-* / size-*` 覆盖尺寸（唯一例外：顶栏 `DefaultLayout` / `UserMenu` 的 `h-8`，为顶栏控件同高，勿改）。列表页「刷新」统一用 `components/SbRefreshButton.vue`，写入口用 `canWrite = !isAdmin && auth.canWrite` 控制。列表卡片骨架统一用 `components/SbListCard.vue`（planv6.7 S5）：`title` / `description` 属性 + `actions` / `toolbar` / 默认插槽，`pager` 属性传入后内嵌 `TablePager`（footer 样式），**不要**再手写 `CardHeader` 换行 class、筛选 `CardContent` 或 `TablePager variant="footer"`。
- 下载 Blob 用 `utils/download.ts` 的 `downloadBlob`（延迟回收 URL），复制文本用 `utils/clipboard.ts` 的 `copyText`，不要再手写锚点 / clipboard 片段。
- 提示统一 `vue-sonner` 的 `toast`；确认操作统一 `ConfirmAction` 组件。
- 弹窗用 `SbModal`；空态用 `SbEmptyState`；分页用 `TablePager`（配合 `usePagination`）。
- `SbModal` 宽度只有一条通道：`maxWidth`，与 `minWidth` 分别换算成 CSS 变量 `--sb-modal-max-w` / `--sb-modal-min-w`，不再走 `sm:max-w-5xl` 之类的分档类；历史 `width` 别名已删除，调用方统一使用 `maxWidth`。`okButtonProps` 是 `SbModalOkButtonProps`（`variant` / `size` / `class` / `disabled`），会整体透传给确认按钮；`okText` / `cancelText` 缺省走 `common.ok` / `common.cancel`。
- `SbModal` 正文容器带 `px-1 -mx-1`：它有 `overflow-x-hidden`，不留这 4px 会把输入框的 `ring-3` 焦点环裁掉；内边距与负外边距相互抵消，视觉位置不变。改正文容器时不要去掉。
- **弹窗内「输入框 + 其他元素」并排行**：父容器必须 `flex flex-wrap`；主输入框用 `min-w-0 flex-1`（或 `min-w-32 flex-1`）；固定宽度输入只给短输入（数字、分数），并加 `shrink-0`；需要宽屏保持固定宽度而窄屏撑满的，写 `min-w-0 flex-1 sm:w-48 sm:flex-none`。不要在不换行的 `flex` 行里给 `Input` / `SelectTrigger` 写裸 `w-*`——会把输入框撑出弹窗。该约定由 `ui/tests/modal-input-layout.test.ts` 按源码断言守住。
- 下拉优先用 `ui/select`（可搜索输入用 `ui/combobox`），新代码不写原生 `<select>` / `<option>`。原生 `<select>` 已清零（`SandboxCreateModal`、`Sandboxes`、`CreateProjectModal`、`AgentTagModal` 均已迁移）。`SelectItem` 的 value 不允许空串（reka 会抛错），表示「无 / 全部」时用 `__none__` / `__all__` 哨兵值，参见 `BiWidgetEditor`、`AgentTagModal`。筛选下拉的「全部」一律用 `__all__` 并在 change 时映射回空查询参数（`AgentRuns` 的来源、`AgentRunsTab` 的状态、`Logs` 的级别、`Sandboxes` 的筛选）；不要把 `''` 直接当选项值，否则整页组件更新会中断。
- 加载/空/错误三态经 `SbAsyncRegion`；**错误态只有一个实现**，即 `SbErrorState`（`variant: 'inline'` 给表格 `tbody`、`'block'` 给普通区域），不得再在页面里手写 `Alert + 重试按钮`。
- **空态归属**：区域自己就是列表/内容的渲染方时（如 `ConversationView` 的消息流），把空态交给它的 `empty` 插槽，并给 `SbAsyncRegion` 传 `:show-empty="false"`。否则 `SbAsyncRegion` 会在空数据时接管整个区域，插槽内容（消息、列表项）根本不挂载——云助手首条消息看不见就是这个原因（planv6.0 §0.1）。
- **「资源未建立」不等于「加载失败」**：后端用 404 + 登记过的错误码表示「这个项目还没有这份存储」（如 `kv_store_not_found`）。这类错误经 `utils/api-errors.ts` 的 `isEmptyResourceError` 判定，传给 `useLoadState({ emptyOn })`，命中时按空态处理、不 toast。**只有明确登记进 `EMPTY_RESOURCE_CODES` 的码才算**，否则会把真正的失败吞掉。
- 多页签面板用 `SbTabsPanel`（`items` + 每个 `value` 一个具名 slot），不要在业务侧重复拼 `Tabs` + `TabsList variant="line"` + 滚动容器。
- 表单字段用 `ui/field` 的 `Field` / `FieldGroup` / `FieldLabel` / `FieldError`，不手写 `<label>` + 裸 `Input` 组合。
- `SbEmptyState` 的操作按钮图标由 `actionIcon` 决定（默认 `PlusIcon` 仅适合「新建」语义；「重试/刷新/查看」必须显式传图标）。
- **页面内边距只走 `--page-pad`**（`style.css` 定义，`DefaultLayout` 施加在 `router-view` 容器上，带窄屏/大屏断点）。需要按视口算高度的页面（如云助手整屏壳 `h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad)-var(--agent-tabs-offset))]`）必须引用这些变量，**不要写 `6rem` 之类的字面量**——那等于把布局的内边距复制到页面里，改一处就会让另一处对不上。
- **确认交互**：删除、覆盖一类破坏性操作统一用 `ConfirmAction`（`AlertDialog`）。例外有两个，都在**云助手对话**里：①**工具级运行确认**用 `components/agent/AgentConfirmCard.vue` 行内卡片，因为模态会遮住上下文，而用户需要一边看工具调用一边决定是否放行（planv6.0 §3.6 #1）；②**整份 Plan 的确认**（群轮次执行任何助手之前）用 `components/agent/PlanConfirmDialog.vue`（`SbModal`，继承默认 520px 最大宽度，展示 goal / steps / 每个 dispatch，可编辑 message 或移除 dispatch 后批准，或拒绝），因为用户需要看全局分工再决定（planv6.8 §13.3 / §13.9）。两者必须严格区分：行内卡片只放行单次工具调用，弹窗只决定整份计划。群轮次的 Plan 卡是 `components/agent/AgentPlanCard.vue`（目标 / 步骤 / 分工 / 进度条 / 失败重试，`data-plan-*` 与 `data-dispatch-*` 钩子），任务气泡按 `taskId` 绑定（`ChatMsg.taskId`），不要按 `agentId` 找气泡——同一助手在历史里回答过或一轮里有两个任务时会串。删除助手/会话仍用 `ConfirmAction`；替换输入框草稿（提示词）也用 `ConfirmAction` 的受控模式，不用 `window.confirm`。行内卡片出现时聚焦「确认执行」，`Esc` 等于取消，**不绑定 Enter 确认**（避免与输入框的 Enter 发送冲突）。
- **云助手弹窗尺寸**：`AgentTagModal` / `AgentGroupMembersModal` / `ThreadRenameModal` / `PlanConfirmDialog` 统一复用 `SbModal` 并继承默认 520px 最大宽度，不得传入私有 `maxWidth` / `minWidth`、固定高度或另写 Dialog 外壳；长内容只经通用正文区滚动。
- **子 run 二级续接**：群轮次的 `task` 帧带 `run_id` 时，`useAgentCollaboration` 为该 run 单独 `attachRun`（`/agent-runs/:id/events`），token / 工具帧写进对应任务气泡，run 结束、轮次结束或离开会话时关闭，轮次结束后以落库消息刷新；不要把内容帧塞进轮次事件流。固定助手会话的 `plan` 帧由 `useAgentConversation.plan` 叠加（合并规则在 `utils/plan-replay.ts`，与 Go 侧 `ReplayCall` / `mergeUpdate` 同口径），重新打开会话时从历史 plan 调用重放；任务内助手的 `plan` 帧（带 `task_id`）只更新进度，不改任务列表。
- 全局设置：右上角齿轮打开 `SettingsModal`（`SbModal` + `:max-width="720"` + `hide-footer`），不是全页、不是 Sheet。页签为 `connection` / `storage` / `backups`（「模型」已合并进云助手 `/console/agents?tab=models`），由 `SbTabsPanel`（`variant="line"`）承载；`SettingsTab` 类型在 `stores/auth.ts`，`DefaultLayout.vue` 的 `SETTINGS_TABS` 白名单必须同步。模型连接（API Key / Base URL）与默认参数在云助手「模型」页签复用 `ModelDefaultsPanel`，写同一个 `sys_llm_settings` 行；审批队列、MCP 与 Trace 日志同在云助手胶囊页签下，`/console/models`、`/console/approvals`、`/console/traces` 与 `?settings=models` 统一重定向到 `/console/agents?tab=models|approvals|traces`。界面语言切换在顶栏（设置按钮旁的 `Select`），窄屏（<sm）顶栏整组隐藏时回落到侧栏底部那组入口，与文档/主题/设置一致。侧栏常规菜单不放「设置」或「模型」。`/settings` 仅作 deep-link redirect。

## 使用引导（driver.js）

- **唯一引导库**：driver.js 1.5.x（MIT，零依赖），`package.json` 锁 `~1.5.0`，升级小版本前先核对 `dist/driver.css` 类名与 `Config` 字段。不引入 intro.js / shepherd.js（AGPL-3.0 或商业授权）、vue3-tour、v-onboarding 等其他引导库，也不手写第二套遮罩 / 气泡。
- **调用入口唯一**：页面与业务组件不得 `import 'driver.js'`；只经 `composables/useTour.ts`（`start` / `replay` / `stop`），由它 `await import('driver.js')` 动态加载 JS，保证引导代码不进首屏主包；`driver.css`（约 4KB）只在 `style.css` 里以 `@import "driver.js/dist/driver.css" layer(components.driver)` 引入，不要在别处再 import。步骤定义只在 `constants/consoleTour.ts`（锚点 + i18n key + `side` / `align`），已读状态只在 `stores/tour.ts`（localStorage `sb_tour_v1`，带 `version`）。
- **锚点**：一律 `data-tour="<id>"`，步骤 `element` 传函数（解析失败返回 `undefined`），不用 class / DOM 结构选择器；`src/components/ui/**` 不加锚点，在业务侧外包一层。启动前由 `useTour` 过滤掉缺失或零尺寸的锚点，**不得**依赖 driver.js 对缺失元素的「居中 over」回退（会出现指向空白的气泡）。
- **就绪判定**：锚点必须「连续两次采样位置一致（1px 内）+ 无 `sb-fade` 路由过渡 + 字体已加载」才算可用；页面引导的可选锚点仍然并行等待接口数据（最多 1.8s）。不要退回「元素存在即启动」——路由淡出只移除 `transform`、不触发 `resize`，`ResizeObserver` 收不到通知，会整条引导都按启动瞬间的旧坐标定位。
- **启动调度**：自动触发条件满足后立即预取 driver.js 动态 chunk；`requestIdleCallback`（200ms 上限）与 150ms 定时兜底竞速，任一路只启动一次并取消另一路。不要恢复 1500ms 空闲上限或把资源下载串到锚点等待之后；锚点稳定判定仍独立执行。
- **定位跟随**：引导期间由 `useTour` 监听捕获阶段滚动、用 `ResizeObserver` 观察根节点 **与当前锚点的全部祖先**、并监听 `main-view` 的 `transitionend`，统一 `driver.refresh()`；每步 `drive()` 后还会按 `__activeStagePosition` 与实际锚点矩形比对（容差 1px、最多补两次）再刷新一次，抵消 driver.js 自己施加的 `overflow:hidden` 与 `scrollIntoView` 造成的位移。停止时释放全部监听与观察者。
- **文案**：标题、正文、按钮（`nextBtnText` / `prevBtnText` / `doneBtnText`）、进度（`progressText`，`{{current}}` / `{{total}}` 由 driver.js 替换）全部来自 `components.tour.*`，切换语言后重新 `setConfig`；不在步骤常量里写中英文字面量。
- **样式（第三方 CSS 唯一例外）**：driver.js 的 `driver-*` 类无法写 Tailwind class，允许且只允许在 `style.css` 的 `@layer components` 里集中维护一组 `.sb-tour` 前缀覆盖（库样式在更低的 `components.driver` 子层，覆盖与按钮 Tailwind class 都不需要 `!important`）（`popoverClass: 'sb-tour'`），颜色 / 圆角 / 阴影 / 字体只引用语义 token（`var(--card)`、`var(--border)`、`var(--primary)`、`var(--radius)`…），同时适配 `:root` 与 `.dark`；遮罩色经 `overlayColor` 传入 `getComputedStyle` 解析出的 `--tour-scrim`（`:root` 与 `.dark` 各定义一份，切换主题 / 语言时 `useTour` 会重建配置）。不得在组件 `<style>` 或其他文件里写 `driver-*` 覆盖，也不得出现十六进制 / 固定色。
- **按钮视觉**：通过 `onPopoverRender` 给 driver.js 生成的按钮追加与 `Button` 一致的 `buttonVariants({ size: 'sm' })` class（「下一步 / 完成」用 `default`，「上一步」用 `outline`），不新写按钮样式。
- **交互约定**：`allowClose: true`、`allowKeyboardControl: true`（`Esc` 关闭视为跳过、`←` / `→` 切换，焦点由 driver.js 在气泡内循环）；`overlayClickBehavior` 必须是空钩子，**不得**用默认的 `'close'`，也不得改成 `allowClose: false`（那会连「关闭」与 `Esc` 一起废掉）——引导期间的页面锁定由它保证：点遮罩不关闭、不推进，`disableActiveInteraction: true` 让被高亮区域不响应点击，`lockPage()` 给 `<html>` 加 `sb-tour-lock` 并拦截 `wheel` / `touchmove` / 翻页键（气泡内与输入框放行）。只有「下一步 / 上一步 / 完成 / 关闭」与 `Esc` 能改变引导状态。登录弹窗、强制改密、`SettingsModal` 打开或收到 401 时立即 `destroy()`。
- **测试**：单测对 `driver.js` 做 `vi.mock`，断言传入的 steps / config（锚点过滤、文案 key、`onDestroyed` 写入已读）；不在 jsdom 里断言 SVG 遮罩几何。真实渲染只在 `tests/e2e/` 验证，既有 E2E 夹具预置 `sb_tour_v1` 已读，避免遮罩挡住其他用例。

### 页面级引导

- **注册表唯一**：页面引导只在 `constants/pageTours.ts` 的 `pageTours` 里声明（`id` / `route` / `version` / `steps`），渲染与触发复用 `useTour`，不为单个页面另写引导逻辑。`id` 同时是 `sb_tour_v1.pages` 的 key 与锚点前缀；`route` 必须是 `router/index.ts` 的路由 name。
- **步数与内容**：每页 3–4 步，只讲「这页是干什么的、第一下点哪、最容易踩的坑」；文案放 `components.tour.pages.<id>.<step>.{title,body}`，中英两棵树同步。
- **列表类首步锚整卡**：列表页的首步用 `data-tour="<pageId>-card"`（经 `SbListCard` 的 `card-attrs` 透传到 `Card` 根节点），不要只挂卡片头 `CardHeader`——气泡贴着一条细带会显得「没指对地方」。
- **锚点**：`data-tour="<pageId>-<region>"`，全局唯一。行操作类锚点只挂第一条数据行（`:data-tour="row === paged[0] ? '…' : undefined"`），空列表时缺失 → 该步自动跳过；页面引导的可选锚点启动时会等待接口数据渲染（最多 1.8s），全局引导的可选锚点不等。`SbListCard` 用 `:header-attrs` 透传标题区锚点；`components/ui/**` 不加锚点。
- **触发**：全局引导看过（完成或跳过）→ 本会话没关过全局引导 → 开关「显示页面引导」开 → 该页该版本未看过 → 当前没有引导在放，才自动播放；一次只放一条，离开该页面即停止（不写已读）。开关从关闭重新打开时清空全部页面已读记录、保留全局记录并收起账号菜单，让当前页可重新自动展示；重复写入开启状态不清记录。顶栏「本页引导」（`TourTrigger`）随时可重放，不受已读与开关限制；没有页面引导的路由不渲染入口。账号菜单的「重新查看引导」走 `useTour().replayCurrent()`：**按用户当前所在路由**选内容——本页有页面引导就重放页面引导，否则重放全局引导。
- **不要加常驻 `tabindex`**：`main-view` 不能带常驻 `tabindex="-1"`（会改变无障碍树里 combobox 的顺序，E2E 的 `find role combobox` 会选错元素）；焦点兜底由 `useTour` 临时加、失焦即移除。
- **测试**：新增 / 改页面引导必须过 `tests/page-tours.test.ts` 的锚点守卫（静态扫描 + 真实挂载）与 `tests/page-tour-autostart.test.ts`；E2E 夹具 `tour_mark_seen` 预置全部已读并关闭 `autoPage`，页面引导专用用例见 `tests/e2e/cases/00-global/10-page-tours.sh`。

## 拆分后的目录约定

- `components/cronjob/`：`useCronJobForm.ts`（表单状态、校验、保存；内部按调度 / 初始化 / 校验 / 提交分段）+ `CronJobScheduleFields.vue`（调度字段）+ `CronJobModal.vue` / `CronJobRunsModal.vue`；`CronJobModal.vue` 只做布局编排并原样暴露 composable 字段，以兼容既有测试的 `vm.form` 访问。
- `components/databases/SqlResultPanel.vue`：`SqlWorkModal` 的结果区，**分页状态由它自己持有**，宿主不再暴露 `queryPage`；测试走 `TablePager` 桩的 `.pager-next` 或真实分页按钮交互。
- `components/settings/`：`ModelDefaultsPanel.vue` 是「模型」页唯一实现（默认供应商 / API Key / Base URL / 采样参数），`ConnectionPanel.vue` 是「连接」页。早期按 `section` 转发的 `SettingsPanel.vue` 薄壳与 `ProviderKeysPanel.vue`（按厂商配 Key）、`LanguagePanel.vue`（面板式语言切换）已下线，不要重新引入。
- 新拆出的组件、composable 都会计入 coverage（只有 `src/components/ui/**` 被排除），拆分时同步补测，别让 `functions` 阈值再掉回 90% 以下。

## 工程规则

- 构建：`yarn build` 必须通过（改完跑一遍）；本地开发 `yarn dev`（推荐仓库根 `./build.sh dev` 一键起前后端）；测试 `yarn test`（coverage 90% 阈值，以 `vite.config.ts` 为准）。
- `yarn lint` 执行 Vue / TypeScript 静态检查，`yarn lint:fix` 自动应用安全修复；两者覆盖 `src/` 与 `tests/`，配置统一在 `eslint.config.js`。提交前必须先运行自动修复并确保 `yarn lint` 零错误。
- `yarn typecheck`（`tsc --noEmit`，含 `tests/`）必须通过，当前基线 0 错误；与 `yarn lint`、`yarn build`、`yarn test` 一起作为提交门禁。
- 不新增依赖、不升级依赖版本、不改 `package.json` / `tsconfig.json` / `vite.config.ts`，除非用户明确要求。已批准的例外：`driver.js ~1.5.0`（使用引导，`add-console-onboarding-tour`）。
- 类型：不使用 `any` 落盘新代码；跨层契约必须走 `types.ts`；对象形状一律用 `interface` 定义（不用 `type`）。
- 已删除的零引用组件（checkbox / drawer / dropdown-menu / pagination / radio-group）不得重新引入——对应能力分别由 switch、sheet、原生方案、TablePager、toggle/radio 内联实现。
- 路由 redirect：`/console` 与控制台入口（首页「进入控制台」、文档站「返回控制台」）落到 `agents`（`/console/agents`）；监控大盘是 `/console/dashboard`。旧路径仍是 `/databases` 等八个 → `/console/*`，`/sql` → `/console/databases`，`/data` → `/console/data`（真实数据浏览器），`/llm` → `/console/agents`，`/models` / `/approvals` / `/traces` → `/console/agents?tab=*`，`/settings` → `/console/agents?settings=1`，`/runs` → `/console/runs` → `/console/agent-runs`（缺根级映射会让 `<router-view>` 无内容而空白）。开发代理键必须用锚定的 `'^/go/'`：裸 `'/go'` 按前缀匹配会把前端路由 `/gofunctions` 转发给后端（生产不受影响，后端的 `/go/:projectID` 分组不匹配它），由 `tests/arch-conventions.test.ts` 守住。 未知路径由 `pages/NotFound.vue` 兜底：`/console` 的 children 末尾与根级各有一条 `:pathMatch(.*)*` 通配（`meta.hidden`、`titleKey: 'nav.notFound'`，不进导航），必须放在所有具名路由之后；`/docs/*` 等有自己子路由的前缀不要被通配吞掉。
