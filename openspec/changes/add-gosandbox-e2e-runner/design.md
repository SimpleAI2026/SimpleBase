# Design

## 0. 约束与前提

| 项 | 结论 | 依据 |
| --- | --- | --- |
| 平台 | 仅 darwin/arm64；Linux 走既有 `vm/box` | `vm/box` 全部 `*_linux.go` |
| 宿主现状 | macOS 27.2 arm64，无 `bwrap`/`pasta`/docker/kiri | 本机实测 |
| 镜像 | 本变更不做 | 用户要求：按 `--no-sandbox` 执行 |
| 隔离边界 | 只读复用宿主，写全在虚拟机内 | 用户要求 |
| 参考实现 | `thirdparty/kiri` 的 `crates/kiri-vmm/src/apple.rs`（Rust + objc2） | 已读 |
| 时长 | `max_duration` 默认 30 分钟 < E2E 25–45 分钟 | `internal/config/defaults.go:143` |

## 1. 为什么必须是虚拟机，而不是收紧 Seatbelt

Seatbelt 后端在 macOS 上**没有任何网络规则**，`(deny default)` 直接拒绝全部 socket（`gosandbox/host/seatbelt.go:85`）。E2E 需要沙盒内 Chromium 访问 `127.0.0.1:18088`、fakellm 监听 `:8788`；放开回环就得往 `seatbeltBase` 里加 `(allow network* (remote ip "localhost:*"))`，那是改一个已经上线、被其它调用方依赖的策略基线，风险大于收益。

而且 Seatbelt 是「根可读」模型：宿主的整个文件系统对沙盒可见，`DenyRead` 是黑名单。E2E 要的是「只读复用仓库、其余不可见」，白名单语义，只有挂载命名空间能做。macOS 上没有 `bwrap`，能给出挂载命名空间的只有虚拟机。

## 2. 方案：`gosandbox/vm/applevm`

### 2.1 分层

```
gosandbox/vm/applevm/
  driver_darwin.go      vm.Driver 实现（Ensure/Exec/ReadFile/.../Remove）
  driver_other.go       非 darwin：New 返回 vm.ErrUnavailable
  vmm_darwin.go         Virtualization.framework 桥（cgo + objc）
  vmm_other.go          桩
  probe_darwin.go       Probe：entitlement / 产物 / 磁盘
  boot.go               引导参数与产物解析（平台无关，可测）
  guest.go              宿主 ↔ guest agent 会话（复用 box/session 的帧协议）
```

依赖方向保持既有约束：`vm/applevm → box → {proto, netx, host}`，不新增跨层导入。guest 侧复用 `gosandbox/agent`（PID 1：进程表、PTY、文件服务、中继），因此帧协议、日志落盘、端口隧道都不用重写。

### 2.2 虚拟机配置

对应 kiri `apple.rs` 的 `Config`：

| kiri 字段 | 本方案 | 说明 |
| --- | --- | --- |
| `cpus` / `memory_mib` | `vm.Spec.CPUs` / `MemoryMiB` | 直接映射 |
| `kernel` / `initrd` / `cmdline` | `applevm.Config` | 本地路径，必填 |
| `disk` | 沙盒自己的 `disk.img`（稀疏文件） | 可写层，`Root/<name>/disk.img` |
| `share: (dir, tag)` | `ReadOnlyMounts`，每项一个 tag | **只读**挂载；kiri 用 virtiofs 共享目录，Virtualization.framework 的 `VZVirtioFileSystemDeviceConfiguration` 支持 `VZSharedDirectory(directoryURL:readOnly:)` |
| `agent_port` | 固定 vsock 端口 | guest agent 连上来，与 kiri 一致 |
| `nat_mac` | 不用 | `network=none` 时不给网卡；不给网卡就没有出网，也没有 DHCP 依赖 |
| `console` | `<Root>/<name>/console.log` | 引导失败可诊断 |

不使用 NAT 网卡是刻意的：E2E 只需要回环互通，宿主访问走 vsock 端口隧道。没有网卡，出网从配置层面就不可能，比事后加黑洞路由更简单。

### 2.3 与 `Spec.ReadOnlyMounts` 的契约

```go
type Mount struct {
    Host      string // 宿主绝对路径，必须存在且是目录
    Guest     string // 沙盒内绝对路径
    ReadOnly  bool   // 首版只接受 true
}

type Spec struct {
    ...
    ReadOnlyMounts []Mount
}
```

- `vm.ValidateMounts(mounts)`：路径绝对、`filepath.Clean` 后无 `..` 逃逸、`Guest` 不重叠、数量上限 16。四个后端共用。
- `vm/local` / `vm/box` / `vm/fake` 在 `ReadOnlyMounts` 非空时返回 `ErrNotSupported`（**不是**忽略），上层 capabilities 里把 `readonly_mounts` 标为 `false`。这条是 spec 里的硬要求，避免「配了没生效」。
- `ReadOnly` 为 false 时首版返回 `ErrNotSupported`，不做读写共享：E2E 不需要，且 virtiofs 写共享会引入宿主侧一致性问题。

### 2.4 写隔离的具体边界

| 路径 | 沙盒内可见性 | 可写 |
| --- | --- | --- |
| `ReadOnlyMounts` 里的宿主目录 | 挂载点 | 否（`VZSharedDirectory(readOnly: true)`） |
| 虚拟机磁盘（rootfs + `/workspace`） | 是 | 是 |
| 宿主其它路径 | 不可见 | — |

E2E 里共享的是**整个仓库根**（只读）：沙盒要读 `tests/e2e/**`、`ui/src/**`、`simplebase` 二进制，写全在 `/workspace`。这样 `--no-sandbox` 的 Chromium 也不会碰到宿主文件——它的写操作落在虚拟机磁盘。

### 2.5 引导产物

首版只接受本地产物，不做在线拉取（`image` 包已有 registry 拉取，但拉 Linux 内核不在它的语义内）：

```yaml
sandbox:
  applevm:
    kernel: /abs/path/vmlinuz
    initrd: /abs/path/initrd.img
    rootfs: /abs/path/rootfs.img   # ext4，只读挂给虚拟机
    cpus: 6
    memory_mib: 8192
    disk_mib: 16384                # 稀疏，实际占用按需
```

`boot.go` 负责：路径存在性、大小上限、架构匹配（arm64 Image 头 `0x644d5241`）、cmdline 拼装。这些是纯函数，直接单测覆盖，不需要真起虚拟机。

`Probe` 的 `ErrUnavailable` 消息分三类：`virtualization unsupported`（无 entitlement / 老系统）、`boot artifacts missing: <paths>`、`insufficient disk`。

### 2.6 时长

`clampTimeout` 会把任何请求截断到 `max_duration`（`internal/sandbox/manager.go:373`）。E2E 需要 45 分钟：

- 不新增「按沙盒指定上限」能力（会绕过配额语义）；
- E2E 宿主实例用独立配置：`SIMPLEBASE_SANDBOX_MAX_DURATION=90m`、`SIMPLEBASE_SANDBOX_IDLE_TIMEOUT=60m`；
- `tests/e2e/sandbox-run.sh` 启动宿主时显式传这两个变量，并在报告里记录实际值。

### 2.7 E2E 编排

```
tests/e2e/sandbox-run.sh
  1. 起宿主 simplebase（sandbox.backend=applevm，端口 18088）
  2. POST /e2b/sandboxes {readonly_mounts:[repo]}      → sandbox id
  3. Exec: 在 /workspace 里建数据目录，跑 fixtures.sh up
  4. 对每个分片：Exec 起 `run.sh --only <modules> --report ...`（后台）
  5. 轮询 Logs / 等退出
  6. 合并各分片 results.jsonl → summary.md（沿用现有 python 合并脚本，挪进 tests/e2e/lib/）
  7. 取回截图：tar 打包 + 分段 FsRead（见 2.8）
  8. DELETE sandbox；宿主实例停止
```

分片并行用 `E2E_RUN_ID` + 独立浏览器会话（上一轮已验证），**不用快照 fork**：fork 出来的沙盒没有进程，server 要重启，收益不如直接并行。

### 2.8 大文件进出

现状：`MaxFileBytes` 默认 1MiB，box 的 `ReadFile` 兜底 `1<<20`（`vm/box/files_linux.go:54`）。18MB 截图取不回来。

首版走「分块 + 客户端拼接」：

- 宿主侧 `sandbox-run.sh` 把截图目录 `tar -cf` 到沙盒内文件，再按 512KiB 分块 `ReadFile` 取回拼接。`Exec` 输出有 64KiB 上限，不能走 stdout。
- 上传同理：`simplebase` 二进制由**只读共享**提供，不走文件 API，所以不需要大文件上传。
- 后续（不在本变更）再加 tar 流帧，proto 的「帧后跟裸字节」已经支持，属于增量优化。

## 3. 备选与不采用

| 方案 | 不采用原因 |
| --- | --- |
| 放开 Seatbelt 回环 + `DenyRead` 白名单反向写 | Seatbelt 无挂载命名空间，白名单语义做不出来；且要改已上线的策略基线 |
| macOS 用 `vm/local` + Chromium `--no-sandbox`，不隔离 | 宿主数据目录仍可写，等于没隔离 |
| 依赖 Docker Desktop / OrbStack / kiri 的 docker socket | 引入外部依赖，`gosandbox` 明确「不依赖第三方沙盒服务」；且 CI 未必装 |
| 让 `vm/box` 支持 macOS | 需要 Linux 内核 + bwrap，macOS 没有；等价于自己写 VMM |
| 在线拉取内核/根镜像 | 首版没必要，本地产物足够；拉取逻辑另开变更 |
| 快照 fork 做分片 | fork 无进程，server 重启成本高于直接并行 |

## 4. 风险

- **Virtualization.framework 需要 entitlement**：未签名的开发构建会拿到 `virtualization unsupported`。`Probe` 必须给出可操作提示（用 `codesign --entitlements` 或走已签名的发行版），不能只说「不可用」。
- **cgo + objc 在 Go 里**：需要 `//go:build darwin` 隔离；`GOOS=linux` 交叉检查不受影响（`driver_other.go` 顶上）。首次引入 cgo 会增加构建时间，但只在 darwin 生效。
- **virtiofs 只读语义**：只读共享下 `open(O_WRONLY)` 由框架拒绝，返回 `EROFS`；需在真机验证 Docker/kiri 之外的行为（kiri 用的是可写共享）。
- **`--no-sandbox` 的 Chromium**：虚拟机内不需要，但若未来要在 box 后端跑，需要额外 seccomp 放行；本变更只记录，不实现。
- **磁盘增长**：稀疏 `disk.img` 跑一轮 E2E 可能涨到数 GB；`Remove` 必须删干净，`Meter.DiskUsedBytes` 如实报告。
