# Tasks

## 1. 日志趋势与空态

- [x] 1.1 在 `internal/systemdb` 为日志分组增加真实 `errors` 聚合，补充混合级别、零错误、分组和项目范围测试，并以 `CGO_ENABLED=1 go test ./internal/systemdb ./internal/api/opshttp` 验证。
- [x] 1.2 在前端日志统计类型与转换器中接入 `errors`，让 `Logs.vue` 使用返回值；补日志趋势和无项目空态/零请求回归用例，并以 `cd ui && yarn vitest run tests/Logs.test.ts` 验证。
- [x] 1.3 为 `TrendChart.vue` 增加严格 ISO 标签的紧凑本地化格式及普通标签回退，补横轴原始值和格式化结果测试，并以 `cd ui && yarn vitest run tests/TrendChart.test.ts` 验证。

## 2. 平台用户筛选与精确分页

- [x] 2.1 在 `internal/auth` 增加参数化用户名/显示名关键字、角色、状态筛选和精确计数，共用筛选构造并保持游标分页；覆盖跨页匹配、组合筛选、LIKE 通配符和空筛选，以 `CGO_ENABLED=1 go test ./internal/auth` 验证。
- [x] 2.2 在 `internal/api/iamhttp` 解析并校验可选筛选参数，响应增加 `total`，同步 Go SDK 响应结构；补非法筛选 400 和兼容旧请求测试，以 `CGO_ENABLED=1 go test ./internal/api/iamhttp ./packages/...` 验证。
- [x] 2.3 更新前端用户 API 契约和 `Users.vue`，移除当前页本地筛选，筛选变更重置游标并只接收最新请求，按 `total` 计算分页；更新页面与 API mock 测试，以 `cd ui && yarn vitest run tests/Users.test.ts` 验证。

## 3. 异步权限守卫

- [x] 3.1 扩展 `DefaultLayout.vue` 的观察源以覆盖身份恢复和项目权限变化，补无权限深链重定向、有权限停留及项目切换重判测试，并以 `cd ui && yarn vitest run tests/DefaultLayout.test.ts` 验证。

## 4. 目录上传失败诊断

- [x] 4.1 让 `S3Manager.vue` 保留超限、键校验和请求异常原因并加入汇总提示，同步中英文文案；补各失败原因及其他文件继续上传的测试，以 `cd ui && yarn vitest run tests/S3Manager.test.ts tests/i18n.test.ts` 验证。

## 5. 集成验证

- [x] 5.1 对改动 Go 文件运行 `gofmt`，执行 `CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、相关包测试和 `go test ./internal/app -run TestArchitectureGate`，确认后端与架构门禁通过。
- [x] 5.2 在 `ui/` 依次运行 `yarn lint:fix`、`yarn lint`、`yarn typecheck`、`yarn test`、`yarn build`，确认静态检查、覆盖率和构建通过，并检查自动修复未改动无关文件。
- [x] 5.3 运行 `tests/e2e/run.sh --only 08-s3,14-logs,15-users --fresh` 验证真实控制台流程；若环境无法启动，保留单测结果并明确记录未完成的 E2E 项。
- [x] 5.4 执行 `openspec validate fix-console-test-report-defects --strict` 并检查 `git status --short`，确认无测试产物、无关修改或用户既有首页示例改动被覆盖。

## Workflow follow-up

- 实施与评审完成后归档变更，并确认 delta 合入对应主 specs。
