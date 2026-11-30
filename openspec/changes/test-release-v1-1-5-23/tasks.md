# Tasks

## 1. 环境准备

- [ ] 1.1 记录基线信息：`git rev-parse HEAD`、`git describe --tags`、`git status --short | wc -l`、`go version`、`node -v`、`"$CLI" --version`，写入报告「环境」节。
- [ ] 1.2 创建隔离目录 `.session_tmps/<session>/sbtest/{config.yaml,data}`，`cache_dir` 与日志路径指向隔离目录；确认 `data/` 与 8080 端口上的既有实例不受影响。
- [ ] 1.3 清空 `/tmp/simplebase-examples/project_id` 与上次 `results.jsonl`，确保 `--fresh` 生效。

## 2. 静态门禁与单元测试（阶段 A）

- [ ] 2.1 执行 `gofmt -l`（排除 `examples/`）、`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、`go test -run TestArchitectureGate ./internal/app`，记录退出码。
- [ ] 2.2 执行根模块 `CGO_ENABLED=1 go test ./... -timeout 900s`，记录各包 ok / FAIL 与失败用例名；区分既有基线失败（`TestNewLocalStorageAppUsesSystemDatabase`）与本轮新失败。
- [ ] 2.3 执行嵌套模块：`gocloudagent`、`gosandbox`、`godatabase`（`GOWORK=off`）、`gofunction`（`-short`），记录退出码与失败用例。
- [ ] 2.4 执行 `go test ./packages/...`；`cd packages/js-sdk && yarn typecheck && yarn test`（Yarn Classic 1.22）。
- [ ] 2.5 执行 `cd ui && yarn typecheck && yarn test && yarn build`，记录用例数、coverage、chunk 警告。
- [ ] 2.6 执行 `sbdev.py` 单测与四站点 `sbdev.py validate`。
- [ ] 2.7 汇总阶段 A 结果到 `attachments/unit-tests.log`。

## 3. 构建与启动（阶段 B）

- [ ] 3.1 执行 `./build.sh`（前端 + 后端），确认 `simplebase` 二进制更新时间晚于源码最新改动。
- [ ] 3.2 以隔离配置在 `:18087` 启动，`SIMPLEBASE_BACKUP_ENABLED=true`；`/health/live`、`/health/ready` 返回 200，`GET /` 200 且含 `<div id="app">`。
- [ ] 3.3 确认仓库 `data/` 未被写入（对比 mtime），日志落在隔离目录。

## 4. 控制台 E2E（阶段 D，先于 C 执行以便完成首次改密）

- [ ] 4.1 登录与改密：D1–D4（登录页渲染、引导账号登录、强制改密、重登、工作台导航）。
- [ ] 4.2 项目与 Key：D5–D6（创建项目、签发 API Key）。
- [ ] 4.3 数据面：D7–D9（数据库建库建表插查、KV String/Hash、对象存储上传列表删除）。
- [ ] 4.4 自动化：D10–D11（云函数新建 / 试跑 / 激活 / 调用、定时任务 `once` 与运行记录）。
- [ ] 4.5 观测与运维：D12–D15（监控大盘、API 预览搜索、用户管理创建用户、日志管理脱敏）。
- [ ] 4.6 偏好与持久化：D16–D18（主题亮暗、语言中英、刷新保持登录态）。
- [ ] 4.7 采集 console error 与失败请求（D19），截图保存到 `attachments/screenshots/`，每步记录 PASS / FAIL / BLOCKED。

## 5. API 能力用例与安全负向用例（阶段 C）

- [ ] 5.1 执行 `./examples/run_all.sh --url http://127.0.0.1:18087 --skip-build --skip-agent --fresh`（`RESULT_FILE` → `attachments/results.jsonl`），统计 ok / fail / skip；SKIP 写明原因。
- [ ] 5.2 安全负向用例：无 Authorization 401、只读 Key 写入 403、系统库写拒绝、跨项目 403、SQL 多语句 / 拒绝清单 400。
- [ ] 5.3 对 FAIL 用例做一次最小复现并记录请求 / 响应（脱敏）。

## 6. 报告与收尾（阶段 E）

- [ ] 6.1 `"$CLI" close` 关闭浏览器会话，停止隔离后端进程；保留 `.session_tmps/<session>/sbtest/` 供复查。
- [ ] 6.2 生成 `docs/testreport/v1.1.5-23-g14d2283/report.md`：结论、环境与版本、统计总表、各阶段明细、缺陷清单、NOT RUN 项、附录。
- [ ] 6.3 归档 `attachments/{results.jsonl,screenshots/,server.log,unit-tests.log}`；日志与截图经脱敏，不含 Key / 口令。
- [ ] 6.4 新建 `docs/testreport/README.md` 登记报告索引（版本、日期、结论、路径）。
- [ ] 6.5 `openspec validate test-release-v1-1-5-23 --strict` 通过；`git status` 只新增 `openspec/changes/test-release-v1-1-5-23/**` 与 `docs/testreport/**`，无源码 / 配置 / 锁文件改动。
