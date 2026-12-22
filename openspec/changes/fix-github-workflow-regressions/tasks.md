# Tasks

## 1. HomeDemo 定时器生命周期

- [x] 1.1 在 `ui/tests/Home.test.ts` 保留原快速点击与零残留断言，为相关用例增加 set/clear 句柄记录及挂载后立即卸载覆盖；先运行 `yarn vitest run tests/Home.test.ts --coverage.enabled=false`，确认测试能区分未清理与清理后重建，不用统一 clear 代替组件修复。
- [x] 1.2 在 `HomeDemo.vue` 增加卸载终态标记、调度入口防护和 `onUnmounted` 最终清理，保留数值 `0` 句柄处理；运行同一定向测试，确认播放、暂停、重播、visibility、IntersectionObserver、快速阶段切换和卸载全部通过。
- [x] 1.3 运行 `yarn lint:fix && yarn lint && yarn typecheck && yarn test && yarn build`，确认 lint 无残留差异、类型零错误、194 个现有测试文件及覆盖率门禁通过、首页构建成功；记录实际数量变化，不沿用旧验证数字。

## 2. box 多段 UID/GID 映射能力门禁

- [x] 2.1 在 `gosandbox/box` 现有测试中增加 bwrap help 同时含/缺 `--uidmap` 与 `--gidmap`、命令失败的用例，断言有效映射同时驱动 bwrap 参数和 agent 规格，降级时两者都为空且原因明确；用 `GOOS=linux go test -c -o /dev/null ./box` 验证 Linux 测试可编译。
- [x] 2.2 在 `launch_linux.go`/`subid_linux.go` 实现按 bwrap 路径缓存的能力探测与单次有效映射决策，补充降级日志并修正文件头、过时注释；运行 `gofmt` 与 `GOOS=linux go vet ./box`，确认无新增依赖和根模块导入。
- [x] 2.3 更新 `gosandbox/README.md` 的多用户镜像前置条件与降级说明；在真实 Linux + bwrap 环境运行 `go test ./box -run 'TestSubID|Test.*IDMap|TestEgressBlocksMetadataAndPrivate|TestEgressAllowsPublic|TestEgressHidesHostLoopback|TestEgressKeepsSandboxLoopback' -count=1 -v`，确认不再出现 `Unknown option --uidmap`，pasta 可用时的原始 egress 用例通过；本机缺少该环境时保留为 CI 必验，不标记已实测。

## 3. host masked path 类型修复

- [x] 3.1 在 `bwrap_args_extra_test.go` 增加 `/proc/scsi` 目录与 `/proc/kcore` 文件并存的参数回归，断言目录使用空 tmpfs、文件使用 `/dev/null` 且旧目录绑定消失；运行 `go test ./host -run 'TestBwrapArgsMasked|TestBwrapArgsGolden' -count=1`。
- [x] 3.2 修改 `bwrap_args.go` 将 `isDir` 传入系统挂载段并按类型生成参数，保持现有顺序与 ReadonlyPaths 行为；运行 `gofmt`、`go test ./host -run 'TestBwrapArgs|TestFilterForSelection' -count=1`、`GOOS=linux go vet ./host/... ./cmd/...` 和 `GOOS=linux go test -c -o /dev/null ./host`。
- [x] 3.3 在真实 Linux + bwrap 环境运行 `go test ./host -run 'TestLinux' -count=1 -v`，确认原始 `/proc/scsi` 错误消失，工作区写入、逃逸阻断、只读规则、断网、超时、helper 失败与 PTY 用例均按既有语义通过；本机缺少该环境时保留为 CI 必验，不用 Skip 充当通过。

## 4. 长期修复规则

- [x] 4.1 在根 `AGENTS.md` 第 7 节增加「Workflow 报错修复」规则，覆盖实际 run/headSha、首条致命错误、历史归档检索、定时器句柄证据、外部命令能力探测、目录/文件挂载差异、真实 Linux/CI 验证与临时产物清理；检查规则与本变更 `design.md` 一致，未要求新增依赖或放宽测试。
- [x] 4.2 扫描本次改动文件的注释和 README，确认不存在把历史实验写成已合入、把交叉编译写成真实 bwrap 通过或继续引用 `SubIDReason` 的陈旧描述；以最终代码行为为准修订。

## 5. 集成验收

- [ ] 5.1 在 `gosandbox` 运行 `GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./... -timeout 15m`，并在真实 Linux/CI 复跑同一模块全量命令；确认前端和 Go 两组原始失败均消失，其他失败按首条错误单独定位，不顺带修改无关问题。
- [x] 5.2 删除下载的 Node 22、保存的 CI 日志、临时 helper/测试二进制与其他非交付产物，运行 `git status --short` 和 `openspec validate fix-github-workflow-regressions --strict`，核对最终差异只包含本变更预期文件。

## Workflow follow-up

- 包含改动的提交推送后，通过 `gh run list --workflow build1.25.yml` 找到对应 `headSha` 的 run，用 `gh run watch` 和 job 日志确认 UI test 与 Go vet and test 均通过。
- 项目评审与真实 CI 验收完成后，按 OpenSpec 流程归档变更并核对归档结果。
