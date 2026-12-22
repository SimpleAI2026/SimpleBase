# Proposal

## Why

当前 `main`（`e44265fa`）的 GitHub Actions run `50797199262` 同时出现前端和 Linux 沙盒回归：首页演示卸载后仍有一个 fake-timers 计数，bwrap 因不识别 `--uidmap` 无法启动，目录 `/proc/scsi` 又因绑定 `/dev/null` 导致大量 `host` 用例失败。这些问题阻断合并门禁；其中两项在历史修复或真实 Linux 验证中已有记录，需要把根因定位与验证方法沉淀为长期规则。

## What Changes

- 修复 `HomeDemo` 的定时器生命周期：保留现有自动播放、暂停、重播与阶段切换行为，查明并消除卸载后残留计时的路径；回归用例必须记录实际创建与清理的句柄，不通过删除、跳过或放宽断言掩盖问题。
- 为 `gosandbox/box` 的多段 UID/GID 映射增加 bwrap 参数能力门禁：只有 subuid/subgid、newuidmap/newgidmap 与 bwrap `--uidmap`/`--gidmap` 支持同时满足时才启用；不支持时沿用单段映射，且 bwrap 参数与 agent 的 `--uidmap` 规格保持一致。
- 修正 `gosandbox/host` 的 masked path 挂载：文件绑定 `/dev/null`，目录覆盖空 `tmpfs`，保持现有遮蔽语义、参数顺序和 fail-closed 行为。
- 打通真实 Linux（含 Ubuntu 26.04 AppArmor `unpriv_bwrap` 环境）下非 root egress 与 PTY 用例：bwrap 单段固定 inner `--uid 0 --gid 0`，宿主侧在 bwrap 外通过 `nsenter --user --net` 安装黑洞路由、agent 启动前只读校验齐全（fail-closed），pasta 非 root 使用 `--userns`+`--netns` 前台运行并指向真实沙盒 netns；修正测试 helper/工作区避开 `--tmpfs /tmp` 遮蔽、PTY `setCtty` 非会话首领 `EPERM` 兜底。
- 在根 `AGENTS.md` 增加 workflow 报错修复规则，覆盖实际 run/提交核对、历史记录检索、环境与版本能力探测、回归证据、真实 Linux 验证及临时产物清理。
- 运行前端定向与全量验证、gosandbox 的 Linux 构建/vet/参数测试，并在具备真实 bwrap 的 Linux 环境执行相关集成测试；无法本地完成的项目明确交由 CI 验证，不将其写成已通过。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

无。本变更恢复 `sandbox` 与 `console-ui` 已声明的隔离和组件生命周期预期，不修改产品级需求，已在 `.openspec.yaml` 设置 `skip_specs: true`。

## Impact

- 前端：`ui/src/components/home/HomeDemo.vue`、`ui/tests/Home.test.ts`。
- 沙盒：`gosandbox/box/{launch_linux.go,subid_linux.go}` 及测试、`gosandbox/host/{bwrap_args.go,bwrap_args_extra_test.go}`、`gosandbox/host/inner/inner_linux.go`、`gosandbox/host/run_linux_test.go`、`gosandbox/netx/{netx.go,pasta_linux.go,blackhole_linux.go}`、`gosandbox/agent/{agent.go,netfilter_linux.go}`；同步 `gosandbox/README.md` 的多用户映射前置条件与 egress 说明。
- 工程约束：根 `AGENTS.md`。
- 验证：GitHub Actions `Go1.25` workflow 的 UI 与独立 Go 模块测试。
- 不新增依赖，不修改公开 API、配置结构、锁文件或产品交互。
