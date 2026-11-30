# Proposal

## Why

`v1.1.5` 之后主干已前进 23 个提交（HEAD `14d2283`），并叠加了 252 个未提交的工作区改动（`add-api-preview-modules-and-rate-limit`、`fix-agent-console-tools-and-sessions` 等在途变更已基本实施完毕），期间没有做过一次完整的版本级回归。需要在不修改产品代码的前提下，对当前工作区做一轮可复现的验收测试，并把结论沉淀为正式测试报告，供后续归档在途变更与决定是否打 tag 参考。

## What Changes

- 按 `AGENTS.md` §5「常用命令」与 §7「提交前自查」的验收口径，对当前工作区执行静态门禁（`gofmt` / `go build` / `go vet` / 架构门禁）、根模块与四个嵌套模块的单元测试、前端 `typecheck` / `test` / `build`、Go / JS SDK 测试与 `sbdev.py` 单测。
- 以**隔离数据目录 + 独立端口**启动当前源码构建出的 `simplebase`，不触碰仓库 `data/` 下既有实例数据；验证健康检查与控制台可访问。
- 运行 `examples/run_all.sh` 的 15 个能力用例（开启 `backup.enabled`），并补充权限与安全负向用例（401 / 403 / 系统库只读 / SQL 守卫）。
- 使用 `aiboxtester-cli`（CDP 驱动系统 Chrome）对控制台做黑盒端到端验证：登录 / 首次改密 / 项目 / API Key / 数据库 / KV / 对象存储 / 云函数 / 定时任务 / 监控大盘 / API 预览 / 用户管理 / 日志 / 主题与语言切换 / 刷新保持登录态 / console 错误采集。
- 输出测试报告到 `docs/testreport/v1.1.5-23-g14d2283/`（`report.md` + `attachments/`），并在 `docs/testreport/README.md` 登记索引。
- 本变更**不修改任何产品代码、测试代码、配置或依赖**；测试中发现的缺陷只记录到报告，修复另开变更。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

无。

本变更为纯验证 / 文档类，不改变任何对外可见行为，`.openspec.yaml` 设置 `skip_specs: true`。测试过程中若发现需要修复的缺陷，另开 `fix-*` 变更并补 delta spec。

## Impact

- 新增文件：`openspec/changes/test-release-v1-1-5-23/{proposal,design,tasks}.md`、`docs/testreport/README.md`、`docs/testreport/v1.1.5-23-g14d2283/{report.md,attachments/**}`。
- 临时产物（不入库）：`.session_tmps/<session>/sbtest/`（隔离配置与数据目录）、`/tmp/simplebase-examples/`、`/tmp/sb-e2e-*.log`。
- 会被覆盖的 gitignore 产物：根目录 `simplebase` 二进制、`internal/web/dist/`（由 `./build.sh` 重新生成）。
- 不影响：任何已跟踪的源码、配置、锁文件；仓库 `data/` 下既有实例数据；本机 8080 端口上的其他实例。
- 外部工具：`aiboxtester-cli 0.1.0`（已安装到 Box `engine/skills/user/aiboxtester-cli`，下载自 `http://ai.px.woa.com/api/skills/aiboxtester-cli/download`，当前无需鉴权）、系统 Google Chrome。
