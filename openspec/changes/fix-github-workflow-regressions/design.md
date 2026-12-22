# Design

## Context

失败 run 的 `headSha` 与当前 `main` 均为 `e44265fa`。Go job 使用 `ubuntu-latest`，实际镜像为 Ubuntu 26.04.1；日志中的第一条致命错误分别是 `bwrap: Unknown option --uidmap` 和 `bwrap: Can't create file at /proc/scsi: Is a directory`，后续 `agent did not say hello: EOF`、命令未执行与 PTY 输出超时都是下游结果。

`box/buildArgs` 当前两次读取 `ProbeSubIDs()`，只检查 subuid/subgid 和 newuidmap/newgidmap，没有检查 bwrap 是否接受映射参数；宿主参数与 agent 的 `--uidmap` 规格也分别生成，容易在降级时不一致。`host/systemMountArgs` 对全部 `MaskedPaths` 使用 `--ro-bind /dev/null`，但 `/proc/scsi`、`/sys/firmware` 可以是目录。归档变更 `2026-11-26-refactor-module-simplification` 的真实 Linux 记录已经指出应给目录盖空 tmpfs，但当时明确没有合入修复。

`HomeDemo` 的句柄 `0` 判断已在归档变更 `2026-12-10-fix-ui-lint-and-home-demo-timer` 修过，本次相同计数断言再次失败，说明那次修复不能作为本次根因证明。当前组件只有 `schedule()` 创建 timeout，调用方包括 `tick()`、阶段/重播操作和 `watch(running)`；`onBeforeUnmount` 负责清理。定向测试、本机 Node 25 全量测试及 Node 22.24.0 全量测试均通过，CI 的失败具有偶发性。Vitest 3.2.7 的 `getTimerCount()` 同时计算 timeout 和内部 job，因此诊断必须记录组件实际创建/清理的句柄，不能只凭总计数推断来源。

## Goals / Non-Goals

**Goals:**

- 让组件卸载成为调度的终态，卸载返回后不存在组件持有的 timeout。
- 让多段映射的宿主参数和 agent 能力声明由同一份有效映射计划产生。
- 让 masked path 按文件/目录选择 bwrap 可接受的遮蔽方式，同时保持遮蔽与 fail-closed 语义。
- 让 CI 报错修复可追溯到实际日志、代码路径、历史记录和验证证据。

**Non-Goals:**

- 不改变首页播放节奏、暂停/重播交互、样式或文案。
- 不通过升级 runner、安装新版 bwrap、跳过用例或降低覆盖率来绕过失败。
- 不改变单段映射语义、多段映射区间算法、网络策略、seccomp/Landlock 策略或公开 API。
- 不新增依赖，不调整 `package.json`、锁文件、workflow 结构或测试阈值。

## Decisions

### 1. HomeDemo：句柄证据 + 卸载终态 + 最终清理

在组件中增加私有的 `disposed` 标记。`onBeforeUnmount` 先设置标记，再清理 timer、observer 和事件监听；`schedule()` 在清掉旧 timer 后，对 `disposed || !running` 都直接返回。这样阶段操作、visibility/observer 回调或 watcher 即使在卸载边界被调用，也不能再创建 timer。增加 `onUnmounted(clear)` 作为最终清理，覆盖卸载期间同步 flush 产生的任何残留；保留 `onBeforeUnmount` 的早期清理，避免把资源释放推迟到卸载完成之后。

保留 `timer !== undefined`，不能用 truthiness 回退；数值 `0` 是合法句柄。`tick()` 到点仍先把当前句柄复位，正常播放仍只有一个 timeout。

测试继续使用原始快速点击、异步推进、卸载流程，并保留 `getTimerCount() === 0`。在 fake timers 安装后 spy `setTimeout`/`clearTimeout`，记录组件返回的句柄和实际 clear 参数：卸载后每个已创建句柄都必须有对应清理，失败输出必须能区分“没有清理”“清理后又有新建”与“计数包含非组件 job”。增加挂载后立即卸载、快速点击后卸载两组边界覆盖；数值 `0` 用例继续独立存在。若句柄证据证明问题来自测试运行器内部 job，再针对所有权修正断言，但不得直接删除零残留检查或调用 `vi.clearAllTimers()` 掩盖组件泄漏。

备选方案是把 watcher 改成 `flush: 'sync'` 或完全手工调用 start/stop；这会改变调度时序且不能处理所有卸载边界，因此不采用。仅增加 `nextTick` 等待也不能保证组件没有新建 timer，不作为修复。

### 2. bwrap UID/GID 映射：一次决策，两处共用

在 `buildArgs` 开头只读取一次 `ProbeSubIDs()`。新增按 bwrap 绝对路径缓存的 `--help` 能力探测，只有输出同时包含 `--uidmap` 和 `--gidmap` 才视为支持；命令执行失败或输出缺项都退回单段。不要根据 Ubuntu 版本或 bwrap 版本号猜能力，也不要复用 `--disable-userns`/`--size` 作为替代判据。

将有效 `SubIDMap` 同时用于：

- bwrap 的 `IDMapArgs()`；
- agent 的 `subIDSpec()`。

bwrap 不支持时，将有效映射的 `Reason` 设为明确原因，使两个出口都为空，并经 `Config.Log` 记录单段降级原因。`cfg.Bwrap == ""` 是既有的无隔离协议测试入口，不扩大本次行为变更；生产 bwrap 路径必须遵守同一决策。能力探测按路径缓存，避免每个沙盒多启动一次 `--help`；测试使用临时可执行文件或注入的 help 输出，并清理缓存，不依赖宿主机是否配置 subuid。

参数测试至少覆盖：完整能力时两侧都有映射；help 缺 `--uidmap`、缺 `--gidmap`、命令失败时两侧都没有映射并给出原因。现有 `buildPlan`、范围截断和 agent 解析测试保持不变。

### 3. masked path：存在性与文件类型分别判断

`BwrapArgs` 已解析 `exists` 和 `isDir` 探针，将二者一起传入 `systemMountArgs`。对 `MaskedPaths`：

- 不存在：不生成参数；
- 目录：生成 `--tmpfs <path>`，用空目录遮蔽；
- 文件：生成 `--ro-bind /dev/null <path>`。

`ReadonlyPaths` 仍使用 `--ro-bind <path> <path>`，因为文件和目录都可只读绑定。masked/readonly 段继续位于 `/dev`、`/proc` 和 `/dev/shm` 之后、namespace 参数之前；目录 tmpfs 不带 `--size`，避免引入无关的版本要求。

在 `bwrap_args_extra_test.go` 增加目录与文件并存的测试，明确 `/proc/scsi` 使用 tmpfs、`/proc/kcore` 使用 `/dev/null`，并断言不存在旧的目录到文件绑定。golden 用例继续锁定未改场景的完整 argv。

CI 与本地真实 Linux 验证补充（runs `50979149334`、`50981104424`，并在本机一次性 Lima Ubuntu 26.04.1 arm64 VM 以非 root 用户复现与实测）：

- 归档既有问题确认并修复：Linux 测试把 helper（含假脚本）、哨兵与工作区放在默认 `/tmp` 的 `t.TempDir()`，被 `--tmpfs /tmp` 遮蔽，统一改到不被遮蔽的 `/var/tmp`（`os.MkdirTemp` + `t.Cleanup`）；`newSupervisedSession` 补 `t.Cleanup` 关闭会话并等待该用例 supervisor 从 `/proc` 消失，消除测试全 PASS 后 supervisor 持有 stderr 管道导致的 `Test I/O incomplete`；缓存测试每次用独立 `Root`（`policy.json` 为 `0400` 不可覆写）；helper `setCtty` 在 `TIOCSCTTY` 返回 `EPERM`（`--unshare-pid` 下非会话首领）时先 `Setsid()` 再重试，保留真实控制终端语义。
- 标准 bubblewrap 上游并不提供 `--uidmap`/`--gidmap`（原生多段映射走 `--userns FD`），因此能力探测在生产环境稳定退回单段，符合预期。
- 非 root 单段 bwrap 若默认 `opt_sandbox_uid = real_uid`，会因 `--dev` 再套一层子 userns 使 inner uid 不等于 0；bwrap 固定传 `--uid 0 --gid 0`，与 agent `user.go`「单段映射只有 uid/gid 0 可用」契约一致。
- `box` egress 的 `add blackhole ... EPERM` 真正根因是 Ubuntu 26.04 自带 AppArmor `bwrap-userns-restrict`：bwrap exec 出的所有子进程进入 `bwrap//&unpriv_bwrap`（`audit deny capability`），内核审计明确记录 `DENIED capable net_admin`，沙盒内进程加路由必败。修复为：bwrap 加 `--info-fd` 拿真实位于沙盒 netns/userns 的 `child-pid`（bwrap 外部 monitor 仍在宿主 netns），宿主侧 `netx.InstallBlackholeRoutes` 用 `nsenter --preserve-credentials --user --net`（先切子 userns 再切 netns，避免 `setgroups`）写入 `netx.BlockedPrefixes()`；任一失败即杀沙盒并返回错误（fail-closed）。agent 通过 `--egress-preset` 接收同一前缀清单，用只读 netlink `RTM_GETROUTE` dump 复核全部黑洞路由存在（无需 capability）后才 `Serve`。
- pasta 非 root 接入修正：单独 `--netns` 隐含 `--netns-only` 导致 `setns` EPERM，改为 `--userns` + `--netns` 同传、去掉 `--runas 0`（非 root 映射下 `setgid(0)` EPERM），统一加 `--foreground` 与 `--ns-ifname tap0` 并让 `netx.Start` 等待默认路由配置完成再返回；`controlConn.Pid()` 在 egress 下返回 `child-pid`（沙盒 netns），不再把仍在宿主 netns 的 bwrap monitor pid 交给 pasta。

### 4. AGENTS.md：把修复证据链写成硬规则

在根 `AGENTS.md` 第 7 节增加「Workflow 报错修复」规则，要求：

1. 先用实际 run/job 日志确认 `headSha`、runner OS/镜像、工具版本和第一条致命错误；下游 EOF、空输出、超时不能替代根因。
2. 修改前检索 `git log` 与 `openspec/changes/archive/**` 的错误文本和符号；历史中的「未修改」「未验证」「实验补丁」不得读成已修复，曾通过一次 CI 也不能证明另一处理论缺陷就是根因。
3. 定时器问题必须检查句柄 `0`、重复调度和卸载边界，用 set/clear 句柄证据回归；不得靠放宽断言、跳过测试或测试末尾统一 clear 来通过。
4. 外部命令的可选参数必须探测真实能力，相关下游参数同步降级；沙盒挂载同时判断存在性和类型，不得为消除错误取消安全遮蔽或退回裸执行。
5. macOS 交叉编译不能替代真实 bwrap；修改 Linux 隔离参数后必须在真实 Linux 跑原始失败用例，或由同一 workflow 验证。未执行的项目明确标为未验证。
6. 定向测试之外还要跑对应全量门禁；删除下载的 runtime、CI 日志、临时 helper 与测试产物，最终用 `git status --short` 核对交付面。

同步更新 `gosandbox/README.md` 的多用户镜像前置条件，写明 bwrap 也必须接受两组映射参数；更新改动文件的文件头符号清单和过时注释（包括不存在的 `SubIDReason` 引用）。

## Risks / Trade-offs

- [help 输出缺项但实际可执行映射] → 保守退回既有单段模式，只损失多用户镜像能力；日志给出原因，不让沙盒启动失败。
- [每个 bwrap 路径新增一次 help 调用] → 按路径缓存；不改现有 overlay 探测和缓存行为。
- [目录从只读根下的既有内容变为空 tmpfs] → 这正是 masked path 的既定语义；用原始 Linux 用例验证启动与隔离。
- [新增卸载终态可能让恢复可见时不再播放] → 终态只在 unmount 设置；visibility/observer 的正常暂停/恢复用例必须全部通过。
- [本机无法执行 Linux 集成测试] → 完成可运行的跨平台单测、Linux build/vet/交叉编译后，将真实 bwrap 用例列为 CI 必验项，不能把参数单测写成真实隔离已通过。

## Migration Plan

无需数据或配置迁移。按前端、box、host、文档分组实施，每组先补回归再改实现；任何一组出现新的行为差异可独立回滚对应文件。交付前删除本地下载的 Node 22 与保存的 CI 日志，不提交临时诊断产物。
