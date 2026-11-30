# Design

依据：`skills/simplify-code/SKILL.md`（Refactor 模式）及 `references/refactoring.md`、`references/frontend.md`。评估基于 2026-11-26 工作区（HEAD `c7203ba` 加未提交改动），用只读方式采样：文件行数、超 150 行的函数（tree-sitter outline）、跨文件同名私有函数、列表页样板模式四条线筛选。这是采样结论，不代表 `ui/` 已没有其他问题。

## 冻结契约（Frozen surface）

- 路由路径与 redirect 映射（`router/index.ts`）、`meta.titleKey` / `meta.requiresRole`。
- 组件对外 API：props / emits 名称与载荷、slots、`v-model` 参数、`data-*` 测试钩子（`data-plan-*`、`data-tag-conflict`、`data-icon` 等）。
- i18n：key 树结构（`zh-CN.ts` / `en-US.ts` 两棵树 key 集合一致由 `tests/i18n.test.ts` 锁定）、`useI18n()` / `t()` / `resolveText()` 的使用边界。
- API 层：`api.*` 唯一入口、`http-api/{platform,data,agent}.ts` 分域、converters 映射函数名、`types.ts` 桶文件、SSE 帧格式与分发语义（`agent-stream.ts` 的 `_sse_id` 去重、`settled` 后 close 为空操作等既有注释即契约）。
- 三态语义：160ms 占位延迟、`emptyOn` 空资源判定、`toast.error(errorMessage(...))` 失败提示模式。
- 本地存储键：`sb_settings_v1`、`sb_access_token` / `sb_refresh_token` / `sb_api_key`、各 BI 看板持久化键。
- 测试基建契约：`helpers.ts` 的 stub 集合（`uiStubs` / `real*Stubs`）与交互辅助、测试不桩 reka 交互组件的约定。
- 构建与门禁：`vite.config.ts` 不改（coverage 90 阈值、include/exclude 清单）、`yarn typecheck` 0 错误、`yarn test` 全绿、`yarn build` 通过。
- `components/ui/**` 视为 fork 库代码：本变更完全不触碰。

## 可变内部面（Free surface）

composable 内部函数边界与文件划分、组件文件归属目录、私有 helper 位置、页面内脚本组织、测试文件的分组与命名。搬移组件前确认无按路径的源码断言测试（已核对：`modal-input-layout.test.ts` 只扫 `modal/` 下输入布局约定，分域迁移后需同步其路径清单）。

## 候选清单

优先级：P1 = 维护负担大、收益明确；P2 = 收益有界的局部收敛；P3 = 可选项。分类 apply / propose / skip 依据 `references/assessment.md`。

| ID | P | 位置 | 问题 → 方案 | 风险 | 分类 |
| --- | --- | --- | --- | --- | --- |
| A-01 | P1 | `composables/useAgentCollaboration.ts`（557 行单函数，22 个内部函数） | 把事件应用（`upsertTask` / `applyTaskEvent` / `ensureTurnContainer`）抽到 `agent-collab-events.ts`、计划与确认（`applyPlan` / `buildHandlers` 的 plan 分支、`confirmPlan`）抽到 `agent-collab-plan.ts`，以 `createXxx(deps)` 工厂注入共享 refs；保持返回对象的完整 key 集合、字段类型与 ref/reactive 身份完全不变（当前 25 个字段） | 中：闭包变量众多，拆分即改依赖注入；先补「同 seq 重放 / 计划确认后状态」特征测试；出现依赖回环则缩小拆分 | apply（返回面不变，`useAgentRunLayer` 与测试都消费同一返回对象） |
| A-02 | P2 | `services/agent-stream.ts` `openAgentRunStream`（231 行） | 主函数继续持有 `_sse_id` 去重、帧归属上下文、`runId/turnId`、`paused/failed/ended/settled`、重连与 close；只把 plan / token / tool / meta 等叶级帧映射抽成私有 handler，经显式结果更新共享状态。`end/error` 的短路、`task` 同时发 `onTask/onRun` 等顺序逐分支保持，不把 `_sse_id` 归入某一种帧族 | 中：帧分发顺序与生命周期即行为；`tests/agent-turn-stream.test.ts`、`agent-skills-stream.test.ts` 只覆盖部分路径，先补每族及重放用例再动 | apply |
| A-03 | P2 | `components/cronjob/useCronJobForm.ts`（302 行单函数） | 按职责抽段：字段定义与校验、调度字段（复用既有 `CronJobScheduleFields` 语义）、保存提交；返回字段与 `CronJobModal` 对 `vm.form` 的访问路径不变 | 低：已有 `CronJobModal.test.ts` 锁表单行为 | apply |
| A-04 | P2 | `composables/useAgentWorkspace.ts`（242 行）、`useThreadNavigation.ts`（197 行）、`useAgentConversation.ts`（241 行） | 各自按注释段抽有稳定职责的内部函数组；导出面不变（`tests/agent-workspace-composables.test.ts`、`useThreadNavigation.test.ts` 直接消费返回对象）。若只是搬运闭包或增加依赖回环，没有净收益的实现保留原状并记录 | 中：闭包拆分同 A-01 | apply（排在 A-01 之后，复用其拆法；允许逐项保留） |
| B-01 | P1 | `TrendChart.vue` 与 `utils/bi-chart.ts` 重复的 `cssVar` / `withAlpha` / `compact`；`useBiTheme.ts` 的 `cssVar` | 仅把逐字一致的 `cssVar` / `withAlpha` / `compact` 收敛到 `utils/chart-theme.ts`，三处改引用；`TrendChart.themeColors` 与 BI 的 `FALLBACK_PALETTE` / `readBiTheme` 保留各自 fallback 和返回形状，不为合并而参数化 | 低：纯函数，`bi-chart.test.ts` 锁定 `compact` 与图表输出，另补 `cssVar` / `withAlpha` 直测 | apply |
| B-02 | P2 | `ConnectionPanel` / `ModelDefaultsPanel` / `SandboxDrawer` 三份 `copyText` 薄壳 | 三处已经共同调用 `utils/clipboard.ts` 的 `copyText`；本地薄壳分别承担领域 i18n 文案与 label 组合，签名差异有实际来源，不再统一 | 无 | skip（现状已收敛，改签名没有净收益） |
| B-03 | P3 | `SchemaRowsModal` 与 `BiWidgetCard` 的 `cellText` | 现状并不同构：`SchemaRowsModal` 对 null 显示 `null`、对 undefined 返回 `JSON.stringify` 的结果，`BiWidgetCard` 对两者显示空字符串；`utils/format.ts` 的 `formatCell` 又显示 `NULL`。保留各展示语义，不新增公共 helper | 无 | skip（合并会改变可见行为） |
| C-01 | P1 | `components/modal/` 除 `SbModal` 外的 20 个业务文件跨域混放 | 按域归位：cronjob（CronJobModal / CronJobRunsModal）、databases（CreateCollectionModal / DocumentListModal / DocumentKvModal / SqlWorkModal / SqlResultPanel）、agent（AgentTagModal / AgentGroupMembersModal / ThreadRenameModal）、settings（McpServerModal，唯一引用方为 `McpServersPanel`）、platform（CreateProjectModal / UserFormModal / LoginModal）、gofunction（GoFunction* 3 个 + FunctionTriggerModal）、s3（S3PreviewModal）、sandbox（SandboxCreateModal）；`SbModal` 原地保留。同步更新全部 import、`tests/modal-input-layout.test.ts` 扫描路径、`ui/AGENTS.md` / `README.md` 目录职责 | 中：跨 src 与 tests 的 import 较多，一次性原子迁移 | propose（目录结构属于团队约定，批准后执行） |
| C-02 | P2 | `components/ai/AiChatComposer.vue`、`components/chat/MessageScroller.vue` 只被 agent 域引用 | 移入 `components/agent/`，更新 import；`ai/`、`chat/` 目录删除 | 低：引用方仅 3-4 处 + 测试 | propose（与 C-01 同批决策） |
| C-03 | P3 | `components/async-region-state.ts` 是组件目录里唯一的类型文件 | 移到 `composables/` 或保持现状（`SbAsyncRegion` 与页面都引用它）；若移动需同步 `README` 的类型说明 | 低 | skip（现状可用，收益小于改动面） |
| D-01 | P2 | `FunctionTriggers` 的三组 `Set<string>` 操作锁与 `Sandboxes` 的 `runRow` + 三组操作锁同构；其他列表页主要复用既有组件，并不都有行锁 | 抽 `useRowAction`：每种操作各持一个锁，`run(id, task)` 负责重复调用短路、加锁与 finally 解锁；task 内保留各页 API、canWrite、reload、成功/失败 toast。优先迁移 FunctionTriggers 与 Sandboxes；CronJobs / S3Manager 仅在保持现有重复调用与 Set 更新语义且有净收益时迁移，GoFunctions / Databases / Logs 不为使用率强行接入 | 中：统一 toast 或改变重复调用短路会改变行为；过度抽象会伤可测性 | apply（只抽锁，不抽页面骨架或提示策略） |
| D-02 | P3 | `pages/AgentManager.vue`（553 行）继续瘦身 | E3 已拆过一轮；剩余大头是模板区（208 行）。把侧栏（`AgentWorkspaceSidebar` 已存在）之外的群/会话切换头部再抽一个展示组件，脚本编排保持 | 中：模板抽取影响 DOM 钩子 | propose（收益 / 风险比一般，排最后） |
| T-01 | P2 | `src/test/api-mock.ts`（674 行单桶，1 处 `as any`） | 按域拆 `src/test/api-mock/{platform,data,agent}.ts` + `index.ts` 组装；所有模块共享同一个 `api` 单例，`resetApiMocks` / `applyApiDefaults` 的调用次数、默认值与重置顺序不变；`kv.exec` 留在 data 域，用真实请求/返回类型消除第 650 行 `as any`，不改变测试调用签名 | 中：162 个测试文件里 83 个 import 它；原子迁移一次完成 | propose（测试基建，批准后执行） |
| T-02 | P3 | `tests/` 顶层 162 个平铺文件 | 按域建子目录（pages/ components/ composables/ services/ …）分组 | 中：vitest glob 无影响，但 CI 与 IDE 习惯会变 | skip（无功能收益，纯组织偏好） |

### 明确不在本变更内

- `components/ui/**`：fork 库代码，只在「删除零引用组件前全局确认」规则下被动响应，本变更不主动改。
- BI 看板视觉与增强（R3/R4）：`complete-bi-dashboard` 负责。
- E2（工具栏间距 / 状态文案统一）、E4（截图回归）：`close-legacy-backlog` 负责。
- 首页引导（starter 卡）：`complete-home-starter-delivery` 负责。
- `locales/zh-CN.ts`（2283 行）/ `en-US.ts`（2270 行）：大是因为文案多，不是结构问题；`i18n.test.ts` 已锁两棵树一致性。不按页面拆文件（会破坏「权威树」约定）。
- 性能优化（`index-*.js` 1007kB / `GoFunctions` 2.7MB chunk）：属构建产物优化，不是等价重构；且改 `vite.config.ts` 违反冻结契约。列入 skip，若要做另开变更。

## 迁移策略

- **闭包拆分（A 系列）**：每项先确认特征测试覆盖（存在即引用，缺失先补），再拆。拆分方式统一为「同文件或相邻文件内工厂函数注入依赖」，不引入类、不引入新的响应式模式。先画共享状态与回调依赖；若形成回环、deps 只是原闭包的整体别名或抽取后没有净收益，则缩小范围或保留原实现。每个 composable 一个检查点。
- **SSE 拆分（A-02）**：全局去重、上下文和生命周期不得下沉到叶级帧 handler；每个 handler 只处理明确帧族，主分发器保留原分支顺序与状态提交时机。
- **纯搬移（C 系列）**：目录迁移一次性原子提交（搬移 + 全部 import 更新 + 测试路径同步 + 文档更新在同一个检查点），不保留转发文件，方便按 rename 对比 diff。
- **重复收敛（B 系列）**：先写「各实现输出一致」的对照断言，再合并到唯一实现；发现输出或空值语义不同即停止合并并保留调用方语义。
- **样板收敛（D 系列）**：只抽有明确语义边界的 `useRowAction`；锁与提示解耦，抽完后逐页替换并跑该页测试。
- 每个检查点完成后跑 `yarn typecheck` + 相关测试；每批完成后跑全量 `yarn test` + `yarn build`。

## 验证

| 范围 | 命令 |
| --- | --- |
| 静态 | `yarn typecheck`（含 tests/，基线 0 错误） |
| 单测 | `yarn test`（162 文件 / 1537 用例全绿；coverage 不低于基线：lines 97.53% / functions 91.42% / branches 93.31%，且任何维度 ≥90% 阈值） |
| 构建 | `yarn build` 通过；产物 chunk 尺寸与基线相比无异常增长（±5% 以内视为等价，`GoFunctions` / `index` 等 vendor 主因不变） |
| i18n | `tests/i18n.test.ts` 全绿（两棵树 key 一致、无空文案、无中文残留） |
| 源码断言测试 | `modal-input-layout.test.ts`、`table-align.test.ts`、`ui-state-attributes.test.ts`、`loading-surfaces.test.ts` 在目录迁移后同步路径清单并通过 |

基线（2026-11-26 实测，HEAD `c7203ba` + 未提交改动）：

- `yarn typecheck`：0 错误。
- `yarn test`：162 文件 / 1537 用例全部通过；coverage lines 97.53%（27434/28127）、functions 91.42%（1737/1900）、branches 93.31%（9018/9664）。
- `yarn build`：6.62s 通过；主要 chunk：`index` 1007.63kB（gzip 370.74kB）、`GoFunctions` 2692.38kB（gzip 698.76kB，monaco 主因）、`DataBrowser` 200.68kB、`AgentManager` 113.80kB。
- `ui/src` 生产代码（除 `components/ui/`）211 个文件 39048 行；tests/ 162 个文件。
- 已知唯一 `as any`：`src/test/api-mock.ts:650`（T-01 处理）。

## 回滚

只撤销当前检查点自己的改动；不整目录 restore，不 `reset --hard`。目录迁移（C 系列）如出问题整体 revert 该提交（rename diff 使 revert 干净）。纯搬移出现回归时先确认是否混进了逻辑改动。

## 实施记录

2026-11-27 实施全部批次（A / B / C / D / T 系列）与收尾 7.x；C 系列与 T-01 经批准后执行，变更已完成并归档。

- **第 0 批**：基线实测与本文一致（162 文件 / 1537 用例，coverage 97.53 / 93.31 / 91.42；chunk index 1007.63kB）。1.2 补两例：`syncTasks` 增量合并保留流式正文与工具卡、同帧重放不重复应用；1.3 补四例：帧归属、`task` 的 onTask→onRun 顺序、`_sse_id` 去重（含非数字 id 不参与）、end 短路与 settled 后 close 空操作、各帧族正反路径一揽子断言；1.4 确认三处 `cssVar` / `withAlpha` / `compact` 逐字一致；1.5 冻结行锁盘点结论（见 D-01）。
- **A-01 完成**：`useAgentCollaboration` 拆出 `agent-collab-events.ts`（事件应用与分页/气泡）与 `agent-collab-plan.ts`（applyPlan / plan_confirmation / confirmPlan），`createXxx(deps)` 工厂注入；共享类型随事件层迁出并自入口重导出；返回面 25 个 key、字段类型与 ref/reactive 身份不变；帧归属（currentRunId / currentAgentId）留主文件经 `frameContext()` 注入，无依赖回环。
- **A-02 完成**：`openAgentRunStream` 抽出 13 个叶级 `dispatchXxxFrame`（plan / plan_confirmation / task / human / turn / thinking / token / tool 家族）；`_sse_id` 去重、帧归属、runId/turnId、end/error 短路、settled 与重连均留主函数；plan / plan_confirmation / turn 帧的 `paused` 由 handler 返回值上报、主分发器提交（同步提交时机与拆分前等价）。
- **A-03 完成**：`useCronJobForm` 主体拆为同文件四工厂：`createScheduleFields`（调度换算与载荷）、`createFormState`（isEdit 与重置/回填）、`createValidation`（校验与 targetPayload）、`createSubmit`（保存）；`vm.form` 访问路径与 `UseCronJobForm` 返回面不变。
- **A-04 部分**：`useAgentWorkspace` 抽出分页写入段 `createThreadPageStore`（pageOf / setPage / appendPage / unshift / remove / replace / mergeFirstPage）。`useThreadNavigation` 保留：每个函数都是导航编排且共享 ws/conv/router 闭包，拆分只是搬移闭包；`useAgentConversation` 保留：`bindHandlers` 与 phase 状态机强耦合，抽取无净收益。
- **B-01 完成**：新建 `utils/chart-theme.ts`（唯一实现），TrendChart / bi-chart / useBiTheme 改引用；`compact` 经 bi-chart 重导出保持既有导入路径；两处色板与 fallback 原样。对照断言转为 `tests/chart-theme.test.ts` 直测。B-02 / B-03 未触碰。
- **C-01 / C-02 完成**：`components/modal/` 20 个业务文件按 cronjob / databases / agent / settings / platform / gofunction / s3 / sandbox 归位（`platform/` `gofunction/` `s3/` 为新建目录，与候选清单一致）；`AiChatComposer` / `MessageScroller` 移入 `components/agent/`，`ai/` `chat/` 删除；`SbModal` 原地保留。组件内部只改 import 行（`./SbModal` → `../modal/SbModal`、CronJobModal 的 `../cronjob/` → `./`），`git diff -M` 校验迁移文件无模板 / props / emits / 脚本逻辑变化；`modal-input-layout.test.ts` 三处 read 路径同步；`ui/AGENTS.md` `ui/README.md` 目录职责同步。
- **D-01 完成**：新建 `composables/useRowAction.ts`（reactive Set，`has(id)` 驱动 disabled，`run(id, task)` 只做短路/加锁/finally 解锁），补三例锁行为测试。FunctionTriggers（toggling / invoking / removing）与 Sandboxes（starting / stopping / deleting，删除页面内 runRow）已替换；**CronJobs 保留**（现状无重复调用短路，接入会新增行为）、**S3Manager 保留**（整体重建 Set，更新语义不同）；GoFunctions / Databases / Logs 未接入。各页 toast / canWrite / reload 行为不变（页面测试全绿）。
- **T-01 完成**：`src/test/api-mock.ts` 拆为 `src/test/api-mock/{platform,data,agent}.ts` + `index.ts`（s3 / kv 归 data，与 `http-api` 分域一致）；`index.ts` 按拆分前的键顺序逐命名空间引用，`api` 仍为单例，`resetApiMocks` 遍历顺序不变，默认值语句逐字搬移且只在模块加载时应用一次；`kv.exec` / `execBatch` 以 `vi.fn<Api['kv']['exec']>()` 定型消除 `as any`，新增 `cmdArg` / `cmdArgs` 读取器；KV 四个测试文件的回调仅对齐类型标注，运行时调用不变；83 个导入方路径未改。新增 `tests/api-mock.test.ts`。
- **验收（终态）**：`yarn typecheck` 0 错误；`yarn test` 165 文件 / 1554 用例全绿，coverage statements 97.62% / branches 93.35% / functions 91.48% / lines 97.62%（均不低于基线）；`yarn build` 6.74s 通过，chunk：index 1008.87kB（+0.12%）、AgentManager 115.17kB（+1.2%）、DataBrowser 200.31kB、GoFunctions 2692.38kB，均在 ±5% 内。
- **文档同步**：`ui/AGENTS.md` composable 清单增补 `useRowAction`；`ui/README.md` 测试文件数 155 → 165、目录结构图与 api-mock 说明更新。
- **未验证边界**：真实浏览器视觉回归未做（E4 由 `close-legacy-backlog` 负责）；SSE 重连退避路径仅依赖既有用例。
