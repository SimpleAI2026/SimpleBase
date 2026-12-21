## ADDED Requirements

### Requirement: 空闲计时只响应当前一轮定时器

run 的空闲计时（`idleClock`）重设定时器后，已经到点但尚未拿到锁的旧定时器回调 MUST NOT 触发 run 取消。判定 MUST 以「定时器代数」为准：每次重设递增代数，回调只在自己的代数等于当前代数时生效。硬上限语义不变：到达绝对 deadline 仍然取消，工具执行期间只保留硬上限。

#### Scenario: 旧回调与续期竞争
- **WHEN** 空闲定时器到点、回调阻塞在锁上，此时 `touch()` 抢先重设了定时器
- **THEN** 旧回调在拿到锁后直接返回，run 不被取消，新的空闲窗口照常计时

#### Scenario: 真实空闲超时
- **WHEN** 在一个完整空闲窗口内没有任何 `touch()`
- **THEN** run 仍以 `run_timeout` 结束

### Requirement: 群轮次后台执行的 panic 收敛为轮次失败

群聊引擎在后台 goroutine 中执行轮次（`Engine.execute`）。执行过程中任何 panic（Runner、Store、计划校验）MUST 被恢复并收敛为一次轮次失败：轮次状态为 `failed`，错误码以 `internal_panic` 开头，broker 以 `failed` 结束，线程占用与注册表按既有收尾释放。panic MUST NOT 终止宿主进程。

#### Scenario: Runner 内 panic
- **WHEN** 某成员任务的 Runner 在执行中 panic
- **THEN** 该轮次进入 `failed`，错误码为 `internal_panic`，其他项目与轮次不受影响，进程继续运行

### Requirement: 外部 MCP 出站地址防护覆盖特殊用途网段

宿主 MCP 连接器与本地 CLI 共用的出站地址策略（`mcp.IsBlockedIP`）在默认策略下 MUST 拒绝：回环、私网、链路本地（含 169.254.169.254）、组播、未指定地址，以及共享地址空间 `100.64.0.0/10`（含阿里云元数据 `100.100.100.200`）、基准测试网段 `198.18.0.0/15`、IETF 协议分配 `192.0.0.0/24`、保留段与广播 `240.0.0.0/4`、NAT64 本地前缀 `64:ff9b:1::/48`，以及内嵌了被拒绝 IPv4 的 NAT64 知名前缀地址（`64:ff9b::a00:1` 即 `10.0.0.1`）。内嵌公网 IPv4 的 NAT64 地址（如 `64:ff9b::808:808`）MUST 放行。显式 `AllowPrivate=true` 的本机 CLI 策略 MAY 放行这些特殊用途网段，但未指定地址与组播 MUST 继续拒绝。

#### Scenario: 云元数据地址
- **WHEN** 外部 MCP 服务地址解析到 `100.100.100.200`
- **THEN** 拨号在实际连接 IP 校验处被拒绝，返回 `ErrBlockedAddress`

#### Scenario: IPv6-only 网络的合法出口
- **WHEN** 目标解析到 `64:ff9b::808:808`（内嵌 8.8.8.8）
- **THEN** 允许连接

#### Scenario: 本机 CLI 显式放行私网
- **WHEN** CLI 以 `AllowPrivate=true` 连接 `100.64.0.1`（如 Tailscale 地址）
- **THEN** 允许连接；但 `0.0.0.0` 与组播地址仍被拒绝
