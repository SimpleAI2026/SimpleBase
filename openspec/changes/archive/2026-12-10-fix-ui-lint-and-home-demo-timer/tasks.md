# Tasks

## 1. 定时器生命周期修复

- [x] 1.1 将 `HomeDemo.vue` 的定时器存在性判断改为显式比较 `undefined`，并在 `Home.test.ts` 增加数值句柄 `0` 也会在卸载时清理的回归用例；运行 `yarn vitest run tests/Home.test.ts --coverage.enabled=false` 验证全部首页测试通过。

## 2. ESLint 工具链

- [x] 2.1 使用 Yarn 4 添加 ESLint、`eslint-plugin-vue` 与 `typescript-eslint` 开发依赖，新增 flat config 和 `lint` / `lint:fix` 脚本；运行 `yarn install --immutable` 验证锁文件一致。
- [x] 2.2 运行 `yarn lint:fix` 并修复剩余 lint 错误，不引入无关样式重写；随后运行 `yarn lint` 和 `yarn typecheck` 验证均为零错误。
- [x] 2.3 更新 `ui/AGENTS.md` 工程规则，记录 `yarn lint` / `yarn lint:fix` 的用途与提交门禁，并验证描述与实际脚本一致。

## 3. 构建与 CI 接入

- [x] 3.1 在 `build.sh` 的前端依赖安装后、`yarn build` 前调用 `yarn lint:fix`，更新帮助和流程注释；运行 `bash -n build.sh` 与 `./build.sh --help` 验证脚本语法和说明。
- [x] 3.2 在 `.github/workflows/build1.25.yml` 的 UI job 中加入自动修复与 `git diff --exit-code -- ui` 检查，确保顺序为 lint、typecheck、test；解析 YAML 并检查步骤配置有效。

## 4. 集成验证

- [x] 4.1 运行 `yarn test` 验证 179 个测试文件及覆盖率门禁通过，重点确认 `HomeDemo > never stacks timers when stages are clicked rapidly` 卸载后无残留计时器。
- [x] 4.2 运行 `./build.sh --ui-only` 验证自动修复、Vite 构建和 embed 同步端到端通过，再运行 `yarn build` 验证最终交付物可重复构建。
- [x] 4.3 检查 `git status --short`，清理验证过程产生的非交付文件，并运行 `openspec validate fix-ui-lint-and-home-demo-timer --strict`。

## Workflow follow-up

- 实施和评审完成后归档该变更并验证归档结果。
