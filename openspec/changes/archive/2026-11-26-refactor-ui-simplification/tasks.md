# Tasks

## 1. 第 0 批：基线与特征测试确认

- [x] 1.1 复核基线（不覆盖未提交改动）：`yarn typecheck` / `yarn test`（含 coverage 四项数值）/ `yarn build`（记录主要 chunk 尺寸）；与 design「基线」一节对比，不一致先更新 design（实测与 design 一致：162 文件 / 1537 用例，coverage 97.53 / 93.31 / 91.42）
- [x] 1.2 A-01 前置：确认 `useAgentCollaboration` 的特征测试覆盖同 seq 重放、计划确认后状态、`syncTasks` 增量合并；缺失的在 `tests/useAgentCollaboration.test.ts` 补齐并跑通（补：syncTasks 增量合并保留流式正文与工具卡、同帧重放不重复应用）
- [x] 1.3 A-02 前置：在 `agent-turn-stream.test.ts` 等直接流测试中覆盖 identity / plan / token / tool / meta 每族帧的正反路径，以及 `_sse_id` 重复丢弃、帧归属、`task` 的 `onTask/onRun` 顺序、`end/error` 短路与 `settled` 后 close 空操作；先跑通再动实现（新增 4 例：帧归属 / onTask→onRun 顺序 / _sse_id 去重 / end 短路与 settled close 空操作 / 各帧族正反路径）
- [x] 1.4 B-01 前置：写对照断言，确认 `TrendChart` 与 `bi-chart` 的 `cssVar` / `withAlpha` / `compact` 在相同输入下输出一致，同时记录 `TrendChart.themeColors` 与 BI 色板各自不同的 fallback；相关测试通过后才允许合并（三处实现逐字一致；合并后对照断言转为 `tests/chart-theme.test.ts` 直测）
- [x] 1.5 D-01 前置：盘点 FunctionTriggers / Sandboxes 的行锁，以及 CronJobs / S3Manager 的相似实现，逐项记录重复调用短路、canWrite、reload、成功/失败 toast 与 Set 更新方式；据此冻结 `useRowAction` 只负责锁的签名，并用现有页面测试确认基线（结论：FunctionTriggers / Sandboxes 可迁移；CronJobs 无重复调用短路、S3Manager 整体重建 Set，语义不同保留）

## 2. 第 1 批：agent 域大单元拆分（A 系列）

- [x] 2.1 A-01 `useAgentCollaboration` 按 1.2 拆出 `agent-collab-events.ts` / `agent-collab-plan.ts`（工厂注入依赖），以导出清单校验完整 key 集合、字段类型与 ref/reactive 身份不变（当前 25 个字段）；若形成依赖回环则缩小拆分；跑 `useAgentCollaboration.test.ts` + `agent-collab-ui.test.ts` + `useAgentRunLayer.test.ts`（全部通过；共享类型随事件层迁出并自入口重导出，依赖方向为单向下无回环）
- [x] 2.2 A-02 主函数保留 `_sse_id`、帧归属、生命周期与重连，只抽叶级帧 handler；逐分支保持分发和状态提交顺序；跑 1.3 新增用例及 `agent-turn-stream` / `agent-skills-stream` / `agent-errors` 相关用例（全部通过；plan / plan_confirmation / turn 帧 paused 由叶级 handler 返回值上报，主分发器提交）
- [x] 2.3 A-03 `useCronJobForm` 按字段定义 / 调度 / 提交三段抽函数；`vm.form` 访问路径不变；跑 `CronJobModal.test.ts` + `CronJobs.test.ts`（同文件内 createScheduleFields / createFormState / createValidation / createSubmit 四个工厂）
- [x] 2.4 A-04 `useAgentWorkspace` / `useThreadNavigation` / `useAgentConversation` 只抽有稳定职责且没有依赖回环的函数组；无净收益的项保留并在实施记录说明；跑各自测试 + `AgentManager.test.ts`（useAgentWorkspace 抽出分页写入段 createThreadPageStore；useThreadNavigation 与 useAgentConversation 保留，理由见实施记录）
- [x] 2.5 批后验证：`yarn typecheck` + 全量 `yarn test`，coverage 不低于批前；拆分新增分支导致下降时，在本批补对应行为测试，不带缺口进入下一批（批后 162 文件 / 1544 用例，coverage 97.62 / 93.32 / 91.48，均不低于基线）

## 3. 第 2 批：重复收敛（B-01）

- [x] 3.1 B-01 新建 `utils/chart-theme.ts`，只合并 `cssVar` / `withAlpha` / `compact`；`TrendChart` / `bi-chart` / `useBiTheme` 改引用，两个主题色板及 fallback 保持原状；1.4 的对照断言转为对唯一实现的直测，并跑 `bi-chart` / `TrendChart` / BI 主题相关测试（`compact` 经 `bi-chart` 重导出，既有 `import { compact } from '@/utils/bi-chart'` 调用方不变）
- [x] 3.2 批后验证：`yarn typecheck` + 全量 `yarn test`；确认 B-02 的各领域复制薄壳与 B-03 的两个 `cellText` 均未被改动（163 文件 / 1547 用例，coverage 97.62 / 93.34 / 91.47）

## 4. 第 3 批：归位迁移（C 系列，propose——批准后执行）

- [x] 4.0 等待批准：C-01 modal 分域 + C-02 ai/chat 并入 agent 的目录方案；批准记录以 design 的明确归属清单为准（含 FunctionTriggerModal → gofunction、McpServerModal → settings）（已批准，2026-11-27）
- [x] 4.1 C-01 迁移 `components/modal/` 除 `SbModal` 外的 20 个业务文件（cronjob / databases / agent / settings / platform / gofunction / s3 / sandbox）；同一提交内更新全部 src 与 tests import、`tests/modal-input-layout.test.ts` 路径清单、`ui/AGENTS.md` 与 `ui/README.md` 目录职责，并跑迁移组件相关测试（已完成：diff 校验只含 rename 与 import 行；`modal-input-layout.test.ts` 三处 read 路径同步）
- [x] 4.2 C-02 `AiChatComposer` / `MessageScroller` 移入 `components/agent/`，删除 `ai/` `chat/` 空目录；更新全部引用与文档，跑 composer / scroller / ConversationView 相关测试（已完成）
- [x] 4.3 批后验证：`yarn typecheck` + 全量 `yarn test` + `yarn build`；检查 diff 只含 rename、import / 测试扫描路径与文档更新，不包含组件模板、props/emits 或脚本逻辑变化（已完成：164 文件 / 1550 用例全绿；build 6.83s，index 1008.87kB、AgentManager 115.17kB）

## 5. 第 4 批：样板收敛（D-01）

- [x] 5.1 新建 `composables/useRowAction.ts`，每种操作各持一个锁，`run(id, task)` 只做重复调用短路、加锁与 finally 解锁，不接管 toast / canWrite / reload；补重复调用、异常解锁、不同 id 并行测试，并同步 `ui/AGENTS.md` composable 清单（已实施：锁为 reactive Set，`has(id)` 驱动模板 disabled）
- [x] 5.2 优先替换 FunctionTriggers 与 Sandboxes；CronJobs / S3Manager 仅在保持各自重复调用和 Set 更新语义且有净收益时迁移，GoFunctions / Databases / Logs 不强行接入；每页替换后跑该页测试，不同构的保留原样并在实施记录注明（已实施：FunctionTriggers / Sandboxes 已替换并通过页面测试；CronJobs 缺重复调用短路、S3Manager 整体重建 Set，语义不同保留原样；GoFunctions / Databases / Logs 未接入）
- [x] 5.3 批后验证：`yarn typecheck` + 全量 `yarn test`，确认各页成功/失败 toast、权限短路和操作后的 reload 行为与批前一致（已实施：164 文件 / 1550 用例全绿，coverage 97.62 / 93.36 / 91.48）

## 6. 第 5 批：测试基建（T-01，propose——批准后执行）

- [x] 6.0 等待批准：`api-mock` 按域拆分方案（`src/test/api-mock/{platform,data,agent}.ts` + `index.ts`），确认共享 `api` 单例、83 个测试文件的桶文件导入路径、默认值和重置顺序均不变（已批准，2026-11-27）
- [x] 6.1 拆分执行；`kv.exec` 留在 data 域，以真实请求/返回类型消除 `as any`，不改变测试调用签名；`resetApiMocks` / `applyApiDefaults` 语义与初始化调用次数不变（已完成：`kv.exec` / `execBatch` 以 `vi.fn<Api['kv']['exec']>()` 定型，新增 `cmdArg` / `cmdArgs` 读取器；KV 测试回调仅对齐类型标注，运行时调用不变）
- [x] 6.2 批后验证：`yarn typecheck` + 全量 `yarn test`；重点验证重复 reset 后默认值只应用一次、跨域 mock 不互相覆盖、现有 83 个导入方无需改路径（已完成：新增 `tests/api-mock.test.ts` 锁单例、重复 reset、跨域不覆盖；165 文件 / 1554 用例全绿）

## 7. 收尾

- [x] 7.1 全量复跑 `yarn typecheck` + `yarn test` + `yarn build`，coverage 四项与基线对比；chunk 尺寸对比记录进实施记录（终态复跑：typecheck 0 错误；165 文件 / 1554 用例全绿；coverage 97.62 / 93.35 / 91.48，均不低于基线；chunk：index 1008.87kB（基线 1007.63，+0.12%）、AgentManager 115.17kB（+1.2%）、DataBrowser 200.31kB、GoFunctions 2692.38kB，均在 ±5% 内）
- [x] 7.2 检查最终 diff：没有混入无关改动、没有残留转发文件或死 import、组件 props/emits 未变（对比迁移前后 `defineProps` / `defineEmits`）、i18n key 集合未变（TrendChart 仅删本地重复函数改引用，props/emits 未动；未触碰 locales、B-02 / B-03 代码与 `components/ui/**`）
- [x] 7.3 回填 design「实施记录」与 tasks：完成 / 部分 / 保留 / 取消逐项标注，记录实际执行的命令与未验证的边界（如真实浏览器视觉回归未做，指向 E4）；不提前打勾
- [x] 7.4 复核各批已同步的 `ui/AGENTS.md` 目录职责与 composable 清单、`ui/README.md` 目录结构与测试文件数，确保与最终代码一致（AGENTS.md 增补 useRowAction、目录职责与 api-mock 分域说明；README 测试文件数 155 → 165、目录结构图更新）
- [x] 7.5 更新 `openspec/README.md` 在途变更表进度，并运行 `openspec validate refactor-ui-simplification --strict` 确认最终文档有效

## Workflow follow-up

- 完成实施、复核与上述验收后，运行 `openspec archive refactor-ui-simplification` 归档变更。
