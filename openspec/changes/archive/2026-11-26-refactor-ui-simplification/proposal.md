# Proposal

## Why

`ui/` 在多轮功能交付（planv6.x）后功能面已稳定（1537 个用例、coverage 97.5%），但积累了结构性负担：

- **超大单元**：`useAgentCollaboration` 单函数 557 行（闭包内 22 个内部函数）；`agent-stream.ts` 的 `openAgentRunStream` 231 行、`useCronJobForm` 302 行、`useAgentWorkspace` 242 行、`useThreadNavigation` 197 行、`useAgentConversation` 241 行。`AgentManager.vue` 已在 E3 拆过一轮仍剩 553 行。
- **同构重复**：`TrendChart.vue`、`utils/bi-chart.ts` 与 `useBiTheme.ts` 重复实现 `cssVar`，前两者还重复 `withAlpha` / `compact`；`FunctionTriggers` 的三组行内操作锁与 `Sandboxes` 的 `runRow` + 三组 `Set` 同构。其他列表页虽共享分页、三态与刷新组件，但业务差异真实存在，不再视为待抽框架的重复。
- **归位漂移**：`components/modal/` 除通用 `SbModal` 外的 20 个业务文件跨域混放；`ai/AiChatComposer`、`chat/MessageScroller` 只被 agent 域引用；顶层 `async-region-state.ts` 是唯一躺在组件目录里的 `.ts`。
- **测试脆弱点**：`src/test/api-mock.ts` 674 行单一 `vi.fn()` 桶（第 650 行有一处 `as any`），全部测试共用同一实例，重置与类型安全都靠约定。

本变更按 `skills/simplify-code`（Refactor 模式 + `references/frontend.md`）把上述问题整理成可分批执行、每批可单独回滚的等价重构计划。

## What Changes

- 只做等价重构：不改路由路径、组件 props/emits 契约、i18n key、API 路径与请求形状、本地存储键（`sb_settings_v1` 等）、三态语义（160ms 延迟）、coverage 阈值与脚本命令；不新增依赖、不改 `package.json` / `tsconfig.json` / `vite.config.ts`。
- 先记录基线、确认特征测试存在，再搬移或抽取代码。每个检查点只处理一项职责；纯搬移（文件移动、重命名）与逻辑抽取分开提交。
- 候选分 apply / propose / skip 三类。涉及测试基建改造（api-mock 拆分）、目录批量迁移（modal 分域）影响面大的列为 propose，需要单独批准后再执行。
- 只合并已确认输出与语义一致的 helper：已经共用 `utils/clipboard.ts` 的领域 i18n 薄壳不再统一签名，空值显示语义不同的 `cellText` 不强行抽象。
- E2（工具栏间距 / 状态文案）、E4（截图回归）、BI 看板 R3/R4 视觉与增强由 `close-legacy-backlog` 与 `complete-bi-dashboard` 负责，本变更不重复登记。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

（无）

本变更不改变任何对外可见行为，`.openspec.yaml` 设置 `skip_specs: true`。实施中如果发现某项必须改变契约（如组件 emits 形状、i18n key、路由），停在 propose，另开变更补 delta spec。

## Impact

- 受影响代码：`ui/src/composables/{useAgentCollaboration,useAgentConversation,useAgentWorkspace,useThreadNavigation,useBiTheme}.ts`、`ui/src/components/cronjob/useCronJobForm.ts`、`ui/src/services/agent-stream.ts`、`ui/src/components/TrendChart.vue`、`ui/src/utils/{bi-chart,chart-theme}.ts`、`ui/src/components/modal/**`、`ui/src/components/{ai,chat}`、`ui/src/pages/{FunctionTriggers,Sandboxes,AgentManager}.vue` 以及复核后确认同构的其他行锁调用方、`ui/src/test/api-mock.ts`。`async-region-state.ts` 维持现状。
- 需要同步的文档 / 门禁：`ui/AGENTS.md`（目录职责表、composable 清单）、`ui/README.md`（目录结构图、测试文件数）、`ui/tests/**`（import 路径、源码断言型测试如 `modal-input-layout.test.ts`、`table-align.test.ts` 扫描路径）。
- 不影响：`components/ui/**`（本地 fork 库代码，只增删不改风格）、后端 API、`openspec/specs/console-ui` 既有 requirement、Go 构建产物（`internal/web/dist` 为生成物不动）。
