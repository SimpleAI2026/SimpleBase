# Proposal

## Why

GitHub Actions 的全量前端测试偶发发现 `HomeDemo` 卸载后仍残留一个定时器，导致构建失败；同时前端目前没有 lint 工具，构建与 CI 无法统一发现或自动修复可机械修正的问题。

## What Changes

- 修正 `HomeDemo` 的定时器句柄清理判断，确保卸载、暂停和切换阶段时旧定时器都能取消。
- 为 `ui/` 引入 ESLint 的 Vue 与 TypeScript 检查及自动修复脚本，并补充必要的开发依赖和锁文件。
- 在 `./build.sh` 的前端构建前执行 lint 自动修复。
- 在 GitHub Actions 前端任务中执行 lint 自动修复，并检查修复后无残留错误、无未提交差异，避免 CI 静默接受需要修改的源码。
- 运行定向测试、前端完整测试、类型检查、lint 和构建验证。

## Capabilities

### New Capabilities

无。本变更仅修复既有组件生命周期行为并完善工程工具链。

### Modified Capabilities

无。本变更不修改产品级行为契约，已在 `.openspec.yaml` 设置 `skip_specs: true`。

## Impact

- 前端组件：`ui/src/components/home/HomeDemo.vue`。
- 前端工程：`ui/package.json`、`ui/yarn.lock`、新增 ESLint flat config；按用户明确要求增加 lint 开发依赖，不触碰运行时代码依赖。
- 构建与 CI：`build.sh`、`.github/workflows/build1.25.yml`。
- 文档约束：补充 `ui/AGENTS.md` 的 lint 验证命令。
- 不影响公开 API、数据库、运行时依赖或前端产品交互。
