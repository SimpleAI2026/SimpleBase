# Proposal

## Why

控制台 UI E2E（`tests/e2e/`，109 条用例，全量约 25 分钟）现在只能在开发者宿主上裸跑：直接启动 `./simplebase`、fakellm 和无头 Chromium，测试进程对宿主数据目录、`.session_tmps/` 和端口有完全写权限。跑一轮会在仓库里留下 18MB 截图和一份隔离实例数据，中途失败时残留进程还要手工清理。

gosandbox 已经有 `vm/local`、`vm/box` 两个后端和完整的能力声明（常驻进程、日志回放、端口隧道、快照 fork）。但在这台开发机（macOS arm64，无 `bwrap`/`pasta`/docker）上两个后端都用不了：`vm/box` 只支持 Linux，`vm/local` 在 macOS 走 Seatbelt 且**网络全拒绝、连回环都不通**，而 E2E 必须能在沙盒内访问本机 `:18088` 和 `:8788`。

本变更给 gosandbox 补上第三个后端 `vm/applevm`：在 macOS 上用 Apple Virtualization.framework 跑一个 Linux 虚拟机，容器/进程与文件写都落在虚拟机磁盘上，宿主目录**只读**共享进去，回环通信由 virtiofs/vsock 与端口隧道保证。参考实现是 `thirdparty/kiri`（Rust + objc2 调 Virtualization.framework，`crates/kiri-vmm/src/apple.rs`）。

E2E 镜像本变更不处理：按用户要求，浏览器以 `--no-sandbox` 运行即可，隔离的边界是「写环境」而不是「读环境」——宿主的仓库目录以只读方式共享进沙盒，写全部落在虚拟机内的可写层。

## What Changes

- **新增 `gosandbox/vm/applevm`（仅 darwin）**：实现 `vm.Driver` 与既有可选能力接口（`Interactive`、`LogSource`、`PortDialer`、`Watcher` 按实现情况声明），底层是 Virtualization.framework 虚拟机 + 一个常驻 guest agent（复用 `gosandbox/agent` 的 PID 1 代码路径）。不可用时返回 `vm.ErrUnavailable`（fail-closed，绝不退回宿主裸执行）。
- **虚拟机引导产物**：内核 + initrd + 根镜像的获取与缓存，以及从 `thirdparty/kiri` 复用的引导参数。首版只接受本地已构建产物（`gosandbox-image` 目录或配置路径），不做在线拉取。
- **只读共享宿主目录**：`vm.Spec` 增加 `ReadOnlyMounts`（宿主绝对路径 → 沙盒内路径），applevm 用 virtiofs 以只读方式挂载；`vm/local` 与 `vm/box` 对该字段返回 `ErrNotSupported` 而不是静默忽略，上层据此在 capabilities 里如实标注。
- **写隔离**：沙盒内的可写层只有虚拟机磁盘（rootfs + 工作区）；宿主的 `ReadOnlyMounts` 之外一律不可见。浏览器以 `--no-sandbox` 运行，不依赖 Chromium 自己的沙箱，这一点写进 E2E 文档而不是藏起来。
- **E2E 编排入口**：新增 `tests/e2e/sandbox-run.sh`，负责「启动一个 `sandbox.backend=applevm` 的宿主实例 → 在沙盒里跑 fixtures + 分片 → 取回 `results.jsonl`/`summary.md`/`screenshots/`」。分片并行沿用 `E2E_RUN_ID` + 独立会话，不依赖快照 fork。
- **配置**：`sandbox.backend` 增加 `applevm`；补齐 `config.example.yaml` 与校验错误文案（现在报错写的是「must be local or fake」）。新增的 applevm 子段（内核/initrd/根镜像路径、CPU/内存、共享目录）用独立结构，不改既有字段语义。
- **时长**：E2E 全量 25 分钟、上限 30 分钟太紧。`sandbox.max_duration` 保持既有上限语义不变，改为在 E2E 宿主实例的配置里显式调高（`SIMPLEBASE_SANDBOX_MAX_DURATION`），不新增「按沙盒指定」能力。

## Capabilities

### New Capabilities

无新 capability 目录；能力增量写入既有 `sandbox` spec。

### Modified Capabilities

- `sandbox`：新增「macOS 虚拟化后端」需求（可用性、fail-closed、只读共享边界、写隔离范围），以及「只读共享挂载」的声明式能力开关要求。

## Impact

- 新增目录与代码：`gosandbox/vm/applevm/**`（darwin，含 `//go:build darwin` 与 cgo/objc 桥接）、引导产物解析（平台无关，便于测试）。
- 改动：`gosandbox/vm/driver.go`（`Spec.ReadOnlyMounts` + 能力探测）、`internal/config`（backend 取值与校验文案）、`internal/app/assemble_sandbox.go`（装配 applevm）、`config.example.yaml`。
- 新增脚本：`tests/e2e/sandbox-run.sh`；`tests/e2e/lib/*.sh` 去掉写死的 `/.session_tmps/sbui` 与 `$REPO_ROOT/simplebase` 假设，改为全部走环境变量。
- 不引入新的 Go 依赖：Virtualization.framework 通过 cgo + Objective-C 运行时调用，`go.mod` 不变；`applevm` 不进 Linux 构建（`//go:build darwin`）。
- 不做：在线拉取镜像、Chromium 自带沙箱、沙盒内构建 `simplebase`（二进制由宿主只读共享进去）、macOS x86 支持。
- 风险：Virtualization.framework 需要签名与 entitlements（`com.apple.security.virtualization`），未签名的开发构建拿不到该权限；本变更要求 `Probe` 如实报告并在缺失时 fail-closed。
