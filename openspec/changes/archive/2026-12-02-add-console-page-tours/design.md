# Design

## 1. 目标

把全局引导的「6 步讲地图」扩展为「每个复杂页面 3–4 步讲怎么下手」，同时不引入新依赖、不复制 driver.js 逻辑、不让引导连环弹。

## 2. 结构

```text
constants/consoleTour.ts    全局引导（不变）
constants/pageTours.ts      新增：PageTour { id, routeName, version, steps[] } × 8
stores/tour.ts              扩展：records 按 id 分开（'console' | pageId），autoPage 开关
composables/useTour.ts      扩展：start({ id }) 按 id 取步骤；usePageTourAutoStart()
components/TourTrigger.vue  新增：顶栏「本页引导」按钮（当前路由有引导才渲染）
layouts/DefaultLayout.vue   挂 <TourTrigger> 与页面引导自动触发
components/UserMenu.vue     「显示页面引导」开关；「重新查看引导」= 全局
```

`ConsoleTourStep` / 锚点解析 / driver.js 配置 / 钩子 / 样式覆盖全部复用，不新增渲染层。

## 3. 引导注册表

```ts
export interface PageTour {
  /** 同时是 localStorage 里 records 的 key */
  id: string
  /** 路由名，与 router/index.ts 的 name 一致 */
  route: string
  version: number
  steps: TourStep[]
}
```

| id | route | 步骤（锚点 → 要点） |
| --- | --- | --- |
| `databases` | `databases` | 列表卡片（集合 / SQL 标签、展开看数据）→ 新建数据库（两种数据类型怎么选）→ 行操作（SQL 工作台、新建集合、删除异步） |
| `data-browser` | `data-browser` | 工具条（数据源 = 集合或 SQL 表）→ 数据操作（Schema 设计器 / 导入 / 导出）→ 明细表 → 看板（添加组件、恢复默认） |
| `gofunctions` | `gofunctions` | 调用前缀（HTTP+JSON）→ 导出函数列（点击复制路径）→ 版本列（生效版 vs 最新版）→ 行操作（测试不改生效版、版本里切换生效） |
| `sandboxes` | `sandboxes` | 列表卡片（项目级隔离、无网络、空闲回收）→ 新建沙盒 → 筛选栏 → 行操作（打开终端 / 暂停 / 恢复） |
| `s3` | `s3` | 工具条（前缀筛选、面包屑）→ 上传按钮（单文件 / 目录）→ 外部访问列（访问 URL）→ 行操作 |
| `cron-jobs` | `cron-jobs` | 列表卡片（按 UTC 调度）→ 新建定时任务 → 启用开关 → 行操作（立即执行、记录） |
| `function-triggers` | `function-triggers` | 列表卡片（记录 / 文件 / HTTP 事件）→ 新建触发器 → 启用开关 → 行操作（调用、删除） |
| `key-value` | `key-value` | 列表卡片（Redis 语义、按项目）→ 新建 Key → 页签（数据 / API）→ 搜索与类型过滤 |

共 8 条、每条 3–4 步；监控大盘、云助手、模型、API 预览、日志、用户本期不做（前两者有自己的空态与首屏引导，后四者结构简单）。

## 4. 锚点规则

- 全部 `data-tour="<pageId>-<region>"`，**页面内唯一、跨页面不重复**（同一页不会同时挂两条引导，但保持前缀可读、守卫好写）。
- 行操作类锚点挂在**第一条数据行**的操作单元格上：`<TableRow v-for>` 内用 `:data-tour="i === 0 ? 'databases-row-actions' : undefined"`。空列表时锚点缺失 → 该步自动跳过，并在列表卡片那一步的文案里已经说明过操作，不丢信息。
- `SbListCard` 的标题区 / 操作区通过给 `CardHeader` 传 `data-tour` 透传（`Card` 系列组件都是单根 `div`，`class` 之外的属性走 Vue 默认 `inheritAttrs`）。
- `ui/components/ui/**` 不加锚点；需要指到 `Table`/`Tabs` 时在页面层外包 `<div data-tour>`。
- 窄屏下表格换成卡片（数据库页）或横向滚动（其他页），行操作锚点在窄屏可能落到屏幕外：`useTour` 启动前已对零尺寸 / 隐藏做过滤，driver.js 自己会 `scrollIntoView`；锚点在横向滚动容器内时 driver.js 1.5 的 `scrollIntoView` 能把它滚进视野（`smoothScroll: true`）。

## 5. 触发规则（`usePageTourAutoStart`）

在 `DefaultLayout` 中与全局 `useTourAutoStart` 并列调用，`watch(route.name)`：

```
canAuto =
  auth.isAuthenticated
  && tourStore.autoPage                     // 总开关
  && !blocked                                // 弹窗
  && tour.hasSeenConsole(TOUR_VERSION)      // 全局已看过（completed / skipped）
  && !consoleDismissedThisSession           // 本会话没关过全局引导
  && pageTour = pageTours.find(route)
  && !tourStore.hasSeen(pageTour.id, pageTour.version)
  && !useTour().active.value                // 没有引导在放
```

满足则 `requestIdleCallback` → `start({ id: pageTour.id })`。切换路由时：上一页引导若仍在播放则 `stop()`（不写已读），再评估新页面。手动点「本页引导」= `start({ id, replay: true })`，不看 `canAuto`。

`hasSeenConsole` 的语义：全局引导记录存在且 `version >= TOUR_VERSION` 且 `mode` 为 `completed` 或 `skipped` —— 用户只要对全局引导做过任何一个出口动作，就算「看过了」。

## 6. 持久化结构

`sb_tour_v1` 升级为：

```json
{ "console": { "version": 1, "seenAt": 0, "mode": "completed" },
  "pages": { "databases": { "version": 1, "seenAt": 0, "mode": "completed" } },
  "autoPage": true }
```

读旧结构（只有 `console`）时 `pages = {}`、`autoPage = true`，无需迁移。`reset()` 只清 `console`；新增 `resetPage(id)` 与 `setAutoPage(bool)`。

## 7. 顶栏入口

`TourTrigger.vue`：`<Button variant="ghost" size="icon-sm" aria-label="本页引导"><CircleHelpIcon/></Button>`，放在 `header-tools` 组的最前面（与主题 / 设置 / 语言同一排）。`pageTours.find(route)` 为空时 `v-if` 不渲染；窄屏 `header-tools` 整组隐藏，按钮随之隐藏（可用性由自动触发覆盖）。引导播放中禁用，避免叠两条。

## 8. 测试

- `page-tours.test.ts`：
  - 注册表静态检查：id 唯一、route 都是真实路由名、每条 3–4 步、锚点带页面前缀、`titleKey/bodyKey` 在两棵语言树里都存在；
  - **锚点守卫**：对 8 个页面分别 `mountWithApp` 真实组件（mock api 返回一条数据，让首行渲染），断言每个步骤的 `[data-tour]` 都存在；
  - 自动触发：全局未看过不触发；本会话关过全局不触发；`autoPage=false` 不触发；同页二次进入不触发；页面切换时上一条被 `stop`；手动入口不受开关影响。
- 既有 `use-tour.test.ts` / `tour-store.test.ts` 补 `start({ id })`、`hasSeen`、`setAutoPage`、旧结构兼容。
- E2E：`00-global/10-page-tours.sh` —— 清空已读 → 跳过全局引导 → 进入云函数页出现页面引导 → 走完 → 刷新不再出现 → 顶栏「本页引导」可重放 → 关闭开关后进入沙盒页不弹。`harness.sh` 的 `tour_mark_seen` 改为预置 `pages` 全部已读 + `autoPage: false`，避免页面引导干扰其他模块用例。

## 9. 风险

| 风险 | 缓解 |
| --- | --- |
| 连环弹窗惹人烦 | 全局刚被关掉时本会话不再自动弹；每页只弹一次；总开关一键关 |
| 页面重构后锚点静默失效 | 锚点守卫单测逐页挂真实组件；缺锚点自动跳步不阻塞 |
| 行操作锚点依赖有数据 | 空列表自动跳步；文案把操作说明放在列表那一步 |
| 首屏体积 | 新增仅步骤常量与一个按钮，driver.js 仍按需加载 |
| 覆盖率 | 新逻辑集中在 `useTour` / store / 注册表，均有单测 |

## 10. 实施记录

- **范围**：8 条页面引导（databases / data-browser / gofunctions / sandboxes / s3 / cron-jobs / function-triggers / key-value），共 29 个步骤；全局引导内容与版本不变。
- **结构**：`constants/consoleTour.ts` 抽出通用 `Tour` / `TourStep`，全局引导改为 `consoleTour`（旧的 `TOUR_VERSION` / `consoleTourSteps` 保留为别名）；`stores/tour.ts` 增加 `pages`、`autoPage`、`hasSeen`、`setAutoPage`、`resetPage`、`resetAll`，旧结构读取时补默认值；`useTour` 支持 `start({ id })`、`replayPage`、`usePageTourAutoStart`；新增 `TourTrigger.vue`（顶栏）与 UserMenu 的「显示页面引导」开关。
- **与设计的差异**：
  1. s3 首步改指向工具条（`s3-toolbar`），不再有 `s3-list`，因为对象存储页的标题区与筛选条是分开的。
  2. 页面引导的**可选锚点会等待数据渲染**（最多 1.8s，各锚点并行）。设计里只等必选锚点，实测行操作 / 启用开关等要等接口返回才出现，不等就会被误判为缺失而跳步，页面引导变成只剩 1–2 步；全局引导的可选锚点（窄屏隐藏、未登录）不会因等待出现，仍不等。
  3. `main-view` **去掉了常驻 `tabindex="-1"`**，焦点兜底改为 `useTour` 临时加 tabindex、失焦即移除。常驻 tabindex 会让可聚焦的主内容区进入无障碍树，E2E 的 `find role combobox` 选到了顶栏语言下拉而不是数据源下拉，导致 `06-data-browser/01-datasource-switch` 失败；逐项对照后确认只与它有关（见下）。
  4. 页面引导的 `route` 用路由 name，`pageTours.ts` 里行操作步骤共用 `rowActions()` 构造函数。
- **踩坑**：`useTour` 里页面引导的自动触发 `watch(ready)` 一开始没带 `immediate`，直接刷新进入某页时不会触发，只有切换页面才触发；由 `page-tour-autostart` 的「自动播放」用例发现。
- **测试**：`yarn test` 176 个文件 / 1713 条用例通过，整体 statements 96.93%、branches 91.74%、functions 91.12%；`useTour.ts` 99.06%、`pageTours.ts` 98.96%、`stores/tour.ts` 97.1%、`TourTrigger.vue` 96.77%。新增 `tests/page-tours.test.ts`（注册表静态检查、32 条静态锚点守卫、5 条真实挂载守卫含空列表）与 `tests/page-tour-autostart.test.ts`（16 条触发规则 / 入口用例）。`yarn build` 通过，driver.js 仍为独立异步 chunk。
- **E2E**：新增 `00-global/10-page-tours`（13 步：自动出现、首步标题、走完、已读写入且全局记录不变、刷新不再出现、顶栏重放、`Esc` 关闭、监控大盘无入口、关开关后不自动弹、关开关后手动入口可用）；`tour_mark_seen` 预置全部已读并 `autoPage:false`；`09-console-tour` 走完后关闭 `autoPage`，避免与页面引导串扰。用例总数 111。回归：`00-global`（10 条）、`05-databases`（12）、`06-data-browser`（5）、`07-key-value`（10）、`08-s3`（9）、`09-gofunctions`（8）、`10-triggers`（除 05）、`11-cron-jobs`、`12-sandboxes` 全部通过。
- **已知遗留**：`10-triggers/05-delete` 失败（`locate-row-delete 未找到该行删除按钮`），**在仅含全局引导的上一版上同样失败**，与本变更无关，未处理。
- **手测**（隔离实例，真实浏览器）：桌面 8 页逐条走完，气泡均落在视口内；窄屏 390px 深色下云函数与定时任务页 4 步齐全，`scrollWidth` 等于视口宽、无横向溢出，行操作锚点落在可横向滚动的表格里能被滚进视野；`data-browser` 的「数据操作」按钮仅在选中集合时出现，选 SQL 表时该步被跳过（共 3 步，符合预期）。
