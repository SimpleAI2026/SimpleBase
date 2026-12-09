# Tasks

## 1. 规范与注册表

- [x] 1.1 `ui/src/constants/consoleTour.ts`：抽出通用 `TourStep` 类型与 `TOUR_ID_CONSOLE`，全局引导改为 `ConsoleTour { id, version, steps }` 形状（内容与版本不变）
- [x] 1.2 新建 `ui/src/constants/pageTours.ts`：`PageTour` 接口与 8 条引导（databases / data-browser / gofunctions / sandboxes / s3 / cron-jobs / function-triggers / key-value），每条 3–4 步，锚点 `<id>-<region>`，只写 i18n key
- [x] 1.3 `openspec validate add-console-page-tours --strict` 通过

## 2. store 与 composable

- [x] 2.1 `ui/src/stores/tour.ts`：`records` 按 id 分开（`console` 保持顶层字段兼容旧结构），新增 `pages`、`autoPage`、`hasSeen(id, version)`、`markPageSeen()`、`setAutoPage()`、`resetPage()`；旧 JSON 自动补默认值
- [x] 2.2 `ui/src/composables/useTour.ts`：`start({ id?, replay? })` 按 id 取步骤；`stop()` 不写已读；`onDestroyStarted` 写入对应 id；导出 `pageTourFor(routeName)`、`usePageTourAutoStart()`
- [x] 2.3 自动触发规则：已登录 + `autoPage` + 无弹窗 + 全局已看过 + 本会话未关过全局 + 该页未看过 + 无引导在放；路由切换时停止上一条；`requestIdleCallback` 延迟
- [x] 2.4 单测：`tour-store.test.ts` 补 `hasSeen` / `setAutoPage` / `resetPage` / 旧结构兼容；`use-tour.test.ts` 补按 id 启动、页面已读写入对应 id、互斥与路由切换停止

## 3. 页面锚点

- [x] 3.1 `pages/Databases.vue`：`databases-list`（列表卡片）、`databases-create`（新建）、`databases-row-actions`（首行操作）；`SbListCard` 支持 `headerAttrs` 透传或在页面层包裹
- [x] 3.2 `pages/DataBrowser.vue`：`data-browser-toolbar`、`data-browser-actions`（数据操作按钮）、`data-browser-detail`、`data-browser-board`（添加组件 / 看板）
- [x] 3.3 `pages/GoFunctions.vue`：`gofunctions-endpoint`（调用前缀 code）、`gofunctions-exports`（首行导出函数）、`gofunctions-versions`（首行版本列）、`gofunctions-row-actions`
- [x] 3.4 `pages/Sandboxes.vue`：`sandboxes-list`、`sandboxes-create`、`sandboxes-filters`、`sandboxes-row-actions`
- [x] 3.5 `pages/S3Manager.vue`：`s3-toolbar`、`s3-upload`、`s3-public`（外部访问列表头）、`s3-row-actions`（实施时去掉了原计划的 `s3-list` 标题区锚点，首步改指向工具条）
- [x] 3.6 `pages/CronJobs.vue`：`cron-jobs-list`、`cron-jobs-create`、`cron-jobs-enabled`（首行开关）、`cron-jobs-row-actions`
- [x] 3.7 `pages/FunctionTriggers.vue`：`function-triggers-list`、`function-triggers-create`、`function-triggers-enabled`、`function-triggers-row-actions`
- [x] 3.8 `pages/KeyValue.vue` + `components/databases/kv/KvPanel.vue`：`key-value-list`、`key-value-create`、`key-value-tabs`（`<KvPanel data-tour>` 属性透传到其根元素）、`key-value-search`（落在 `KvKeyListPanel` 的搜索条上）

## 4. 入口与文案

- [x] 4.1 新建 `ui/src/components/TourTrigger.vue`：当前路由有引导时渲染顶栏按钮，点击 `replay` 本页；引导播放中禁用
- [x] 4.2 `ui/src/layouts/DefaultLayout.vue`：`header-tools` 组内挂 `<TourTrigger>`；调用 `usePageTourAutoStart()`
- [x] 4.3 `ui/src/components/UserMenu.vue`：「重新查看引导」文案明确为全局；新增「显示页面引导」开关项（Switch），绑定 `tourStore.autoPage`
- [x] 4.4 `ui/src/locales/zh-CN.ts`：`components.tour.pages.<id>.<step>.{title,body}` × 8、`components.tour.pageTrigger`、`components.userMenu.pageTours`
- [x] 4.5 `ui/src/locales/en-US.ts` 同构补齐，`tests/i18n.test.ts` 通过

## 5. 测试与验证

- [x] 5.1 新建 `ui/tests/page-tours.test.ts`：注册表静态检查（id / route / 步数 / 前缀 / i18n key 存在）+ 锚点守卫（逐页挂真实组件，mock 一条数据）
- [x] 5.2 新建 `ui/tests/page-tour-autostart.test.ts`：自动触发 6 条规则、路由切换停止、手动入口不受开关影响
- [x] 5.3 `cd ui && yarn typecheck` 0 错误；`yarn test` 全过且 coverage ≥ 阈值；`yarn build` 通过
- [x] 5.4 `tests/e2e/lib/harness.sh`：`tour_mark_seen` 预置 `pages` 全部已读 + `autoPage: false`
- [x] 5.5 新增 `tests/e2e/cases/00-global/10-page-tours.sh`：清空 → 跳过全局 → 进云函数页出现 → 走完 → 刷新不出现 → 顶栏重放 → 关开关后进沙盒页不弹；根 `AGENTS.md` 用例数 110 → 111
- [x] 5.6 `SBUI_PORT=18088 tests/e2e/run.sh --only 00-global`、`05-databases`、`07-gofunctions`（或对应模块）回归 0 失败
- [x] 5.7 浏览器手测：浅色 / 深色、窄屏（表格横向滚动时行操作锚点能滚进视野）、侧栏折叠

## 6. 收尾

- [x] 6.1 `ui/AGENTS.md`「使用引导」补页面引导约定（注册表、锚点前缀、每页 ≤ 4 步、守卫测试、E2E 预置）
- [x] 6.2 design §10 实施记录；`openspec/README.md` 登记；`openspec archive add-console-page-tours`
