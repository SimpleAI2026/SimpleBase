# Design

## Context

`HomeDemo.vue` 只使用 `setTimeout` / `clearTimeout` 串行推进动画，`clear()` 当前以 `if (timer)` 判断句柄是否存在；数值句柄 `0` 是合法值但会被漏清。现有定向用例在本机连续运行 30 次未复现 CI 的偶发失败，因此实现应修正明确的句柄判断缺陷，而不是放宽断言或仅在测试中强制清空计时器。

`ui/` 当前只有 `typecheck`、`test` 和 `build` 脚本，没有 ESLint 配置。用户明确要求新增 lint 修复工具，因此允许增加相应开发依赖并更新 `package.json` 与 `yarn.lock`；不新增运行时依赖。

## Goals / Non-Goals

**Goals:**

- 对所有合法定时器句柄执行可靠清理。
- 让本地构建与 CI 使用同一套 Vue / TypeScript lint 规则。
- 本地构建自动应用安全修复；CI 能给出可修复问题的差异并失败，而不是静默接受。
- 保持现有类型检查、覆盖率和构建门禁不变。

**Non-Goals:**

- 不借引入 lint 大规模重排代码或调整 Vue 样式约定。
- 不引入 Prettier、lint-staged、husky 或新的 CI 服务。
- 不修改后端、公开 API 或前端运行时依赖。
- 不通过删除、跳过或放宽测试掩盖定时器问题。

## Decisions

### 定时器清理

将 `clear()` 的存在性判断改为 `timer !== undefined`，无论句柄是对象还是数值都调用 `clearTimeout`，随后复位为 `undefined`。保留现有单一计时器调度、`onBeforeUnmount` 和 watcher 清理结构，不新增第二套生命周期逻辑。

### ESLint 规则与范围

采用 ESLint flat config，组合 `eslint-plugin-vue` 的 essential 规则与 `typescript-eslint` 的推荐规则，检查 `ui/src` 和 `ui/tests` 的 TypeScript / Vue 文件。关闭与项目既有单单词基础组件命名冲突的规则，并保留项目已有的禁止 `any`、对象形状优先 `interface` 约束。排除 `dist`、`coverage` 和 `node_modules`。

选择 essential 而不是包含大量格式规则的 stylistic/recommended 全集，避免自动修复造成与缺陷无关的大规模模板改写。若基线暴露既有错误，只修复 lint 明确指出的问题，不调整无关业务行为。

脚本约定：

- `yarn lint`：只检查并返回非零退出码。
- `yarn lint:fix`：对同一范围执行 `eslint --fix`，剩余不可自动修复的问题仍返回非零退出码。

### build.sh 与 CI

`build.sh` 在依赖安装后、`vite build` 前执行 `yarn lint:fix`，使本地构建直接产出修复后的前端代码；`--skip-ui` 不执行前端 lint。

GitHub Actions 的 UI job 在类型检查前运行 `yarn lint:fix`，随后执行 `git diff --exit-code -- ui`。这样自动修复仍无法解决的问题会直接失败，可自动修复但源码未更新的问题会显示差异并失败，要求提交修复结果。CI 不提交或推送任何自动修改。

## Risks / Trade-offs

- [新增推荐规则可能暴露较多历史问题] → 先运行 `lint:fix`，再逐项处理剩余错误；不降低 TypeScript 或测试门禁。
- [CI 同时执行修复和差异检查看似重复] → 修复用于生成清晰的可应用结果，差异检查保证仓库本身已通过 lint，不会把 CI 工作区中的临时修复当作成功。
- [本地构建会修改源码] → 这是用户要求的自动修复行为；只运行 ESLint 安全修复，不执行格式化全仓重写。

## Migration Plan

安装更新后的 Yarn 锁文件即可使用，无运行时迁移。回滚时移除 lint 脚本、配置和构建/CI 调用，并恢复 `HomeDemo` 之外的 lint 机械修改；组件清理修复可独立保留。
