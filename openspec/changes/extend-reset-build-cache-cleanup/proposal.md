# Proposal

## Why

`./build.sh reset` 当前只删除数据库与本地持久化数据，前端构建产物、Vite 缓存和后端 Go 编译缓存仍然保留，导致“重置”后仍可能复用陈旧编译内容，无法得到真正干净的本地构建环境。

## What Changes

- 扩展 `./build.sh reset` 的确认提示与帮助文案，明确列出数据库、UI 构建产物及后端编译缓存的清理范围。
- 在现有数据清理之外，删除 `ui/dist`、UI 的 Vite 缓存，以及同步到 `internal/web/dist` 的已构建前端文件，同时保留 `internal/web/dist/.keep` 以维持 `go:embed` 编译契约。
- 删除仓库内后端编译产物，并通过 Go 自带命令清理构建缓存与测试缓存；不清理模块下载缓存，不删除 `node_modules` 等依赖目录。
- 保留现有确认、占用检测、路径安全检查与 `--remote` 语义，取消或校验失败时不得执行任何清理。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `dev-experience`: 新增本地重置命令的构建产物与编译缓存清理要求。

## Impact

- 影响 `build.sh` 的 `reset` 子命令及帮助文本。
- 影响本地 `ui/dist`、`internal/web/dist`、仓库内后端二进制、UI 编译缓存和 Go 构建/测试缓存。
- 不改变公开 API、运行时数据协议、依赖版本或构建配置。
