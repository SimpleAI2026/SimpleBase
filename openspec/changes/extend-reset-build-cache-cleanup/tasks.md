# Tasks

## 1. 重置流程与说明

- [ ] 1.1 更新 `build.sh` 顶部注释、`usage` 与重置确认输出，明确新增 UI 构建产物/缓存、后端编译产物及 Go 构建/测试缓存的清理范围，并通过 `./build.sh reset --help` 核对文案。
- [ ] 1.2 在现有确认和安全检查之后扩展本地文件清理：删除 `ui/dist`、`ui/node_modules/.vite`、根 `node_modules/.vite`、`simplebase` 与 `build/bin`，清空 `internal/web/dist` 时保留 `.keep`；通过临时工作区放置哨兵文件并执行 `reset -y`，确认目标删除且源码、依赖、`config.yaml`、`.env` 与 `.keep` 保留。
- [ ] 1.3 在确认后的清理流程中调用 `go clean -cache -testcache`，不使用 `-modcache`；通过临时工作区注入记录参数的伪 `go` 命令，确认仅收到 `clean -cache -testcache`，并验证未确认或安全校验失败时不会调用它。

## 2. 回归验证

- [ ] 2.1 执行 `bash -n build.sh` 与临时工作区端到端重置，核对数据目录、数据库缓存、UI 产物/缓存、后端产物和 Go 缓存清理结果及所有保留项，确保现有 `--remote` 分支和参数错误行为未改变。
- [ ] 2.2 运行 `openspec validate extend-reset-build-cache-cleanup --strict` 并检查 `git status`，确认变更校验通过且没有遗留验证临时文件。
