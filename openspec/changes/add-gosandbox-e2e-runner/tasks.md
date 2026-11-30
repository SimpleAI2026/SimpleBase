# Tasks

## 1. 契约与配置

- [x] 1.1 `gosandbox/vm`：新增 `type Mount struct{Host,Guest string; ReadOnly bool}` 与 `Spec.ReadOnlyMounts`，加 `ValidateMounts`（绝对路径、无 `..` 逃逸、Guest 不重叠、≤16 条）；单测覆盖每条拒绝分支。
- [x] 1.2 `vm/local`、`vm/box`、`vm/fake`：`ReadOnlyMounts` 非空时返回 `vm.ErrNotSupported`；`internal/api` capabilities 里新增 `readonly_mounts` 布尔。
- [x] 1.3 `internal/config`：`sandbox.backend` 增加 `applevm`；新增 `SandboxAppleVM` 子结构（kernel/initrd/rootfs/cpus/memory_mib/disk_mib），非 darwin 或 backend≠applevm 时忽略；修正 `validate.go` 里「must be local or fake」的错误文案；`config.example.yaml` 补齐 `box` 与 `applevm`。
- [x] 1.4 校验：`go test ./internal/config/` 覆盖三类错误（未知 backend、产物路径不存在、非 arm64）。

## 2. 引导产物解析

- [x] 2.1 `gosandbox/vm/applevm/boot.go`：`ValidateBoot(Config) error`（内核 arm64 Image 魔数、initrd 存在、rootfs 存在、总大小上限）；`BuildCmdline(Config) string`（`console=ttyAMA0`、`root=/dev/vda ro`、`agent_port=N`）；纯函数，单测覆盖。
- [x] 2.2 `probe_darwin.go`：`ErrUnavailable` 分三类原因（`virtualization unsupported` / `boot artifacts missing: …` / `insufficient disk`），消息可直接给用户看。

## 3. applevm 驱动

- [x] 3.1 `driver_other.go`（`!darwin`）：`New` 返回 `vm.ErrUnavailable`，保证 `GOOS=linux go build ./...` 通过。
- [x] 3.2 `vmm_darwin.go`：cgo + objc 调 `VZVirtualMachine`，配置 CPU/内存/内核/initrd/稀疏磁盘/只读 virtiofs 共享/vsock 设备；所有 VZ 对象在单一串行队列上访问（照 kiri `apple.rs` 的做法）。
- [x] 3.3 `driver_darwin.go`：`Ensure` 起虚拟机 + 等 guest agent 连上；`Exec` 走既有帧协议（`box/session.go` 复用）；`ReadFile`/`WriteFile`/`RemoveFile`/`ListDir` 走 `agent/fs.go`；`Status`/`Stop`/`Remove` 按 `Root/<name>/` 推导并清理 `disk.img`。
- [x] 3.4 可选能力：`Interactive`（进程句柄 + PTY）、`LogSource`（落盘日志）、`PortDialer`（vsock 隧道）、`Meter`（`DiskUsedBytes` 用 `du`）；`Watcher`/`Snapshotter`/`Pauser` 首版返回 `ErrNotSupported`，capabilities 如实标注。
- [ ] 3.5 真机验证（需签名构建）：沙盒内 `127.0.0.1` 互通、宿主 `DialPort` 半关闭、只读共享写失败、`ReadOnlyMounts` 之外的宿主路径不可见、`Remove` 后 `disk.img` 被删。

## 4. 装配与 E2E 编排

- [x] 4.1 `internal/app/assemble_sandbox.go`：`case config.SandboxBackendAppleVM` 装配 `applevm.New`；`Probe` 失败时 logs 给出三类原因，`Available()` 为 false。
- [x] 4.2 `tests/e2e/lib/*.sh` 去硬编码：`SBUI_DIR`、`SBUI_PORT`、`FAKELLM_PORT`、服务二进制路径全部走环境变量，默认值保持不变（宿主直接跑的行为不变）。
- [x] 4.3 `tests/e2e/sandbox-run.sh`：按 design §2.7 实现（建沙盒 → 跑 fixtures → 分片并行 → 合并 → 取回 → 清理）；`--report` 归档布局与现状一致。
- [ ] 4.4 大文件取回：截图目录 `tar` 后在沙盒内按 512KiB 分块 `ReadFile`，宿主拼接解包；对 18MB 归档实测。
- [x] 4.5 宿主实例用 `SIMPLEBASE_SANDBOX_MAX_DURATION=90m`、`SIMPLEBASE_SANDBOX_IDLE_TIMEOUT=60m`，脚本在报告头部记录实际值。

## 5. 验证与文档

- [x] 5.1 `(cd gosandbox && go build ./... && go vet ./... && go test ./...)`；`GOOS=linux go build ./...`（applevm 必须被排除）。
- [x] 5.2 `openspec validate add-gosandbox-e2e-runner --strict`。
- [ ] 5.3 全量 E2E 在 applevm 里跑一轮：109 条结果与宿主直跑一致，墙钟增量 ≤ 20%，宿主仓库目录 mtime 无变化（只读共享被写入则拒绝）。
- [x] 5.4 文档：`gosandbox/README.md` 增加 `vm/applevm` 一节（含 entitlement 要求、只读共享语义、`--no-sandbox` 说明）；`AGENTS.md` §5 追加 `tests/e2e/sandbox-run.sh`；`docs/testreport/README.md` 说明归档可来自沙盒运行。
