# Spec Delta

## ADDED Requirements

### Requirement: macOS 虚拟化后端可用性与降级

macOS 上的沙盒后端 SHALL 支持 `applevm`，用 Apple Virtualization.framework 运行一个 Linux 虚拟机承载命令与文件操作。该后端在创建前 MUST 探测虚拟化能力（entitlement、可用内核与根镜像、磁盘空间）；任一不满足 MUST 返回 `sandbox_unavailable`(503) 且 MUST NOT 回退到宿主裸执行或 Seatbelt 后端。`Probe` 结果 MUST 区分「平台不支持」与「产物缺失」两类原因。

#### Scenario: 缺少虚拟化 entitlement

- **WHEN** 进程未签名或缺少 `com.apple.security.virtualization`
- **THEN** 创建沙盒返回 `sandbox_unavailable`，消息指明缺少 entitlement，不启动任何进程

#### Scenario: 引导产物缺失

- **WHEN** 配置的内核或根镜像路径不存在
- **THEN** `sandbox.backend=applevm` 启动校验失败并列出缺失路径，服务不进入就绪状态

### Requirement: 只读共享与写隔离边界

`vm.Spec` SHALL 支持 `ReadOnlyMounts`（宿主绝对路径 → 沙盒内路径），applevm MUST 以只读方式共享这些目录；沙盒内的可写范围 MUST 仅限虚拟机磁盘（根文件系统可写层与工作区），`ReadOnlyMounts` 之外的宿主路径 MUST 不可见。不支持该字段的后端 MUST 返回 `ErrNotSupported` 而不是忽略。沙盒内浏览器 MAY 以 `--no-sandbox` 运行，此时隔离边界 MUST 由虚拟化而非浏览器沙箱提供，文档 MUST 明确说明。

#### Scenario: 沙盒内写入只读共享

- **WHEN** 沙盒内进程尝试修改只读共享目录中的文件
- **THEN** 写入失败并返回只读错误，宿主侧文件内容与 mtime 均不变

#### Scenario: 不可见的宿主路径

- **WHEN** 沙盒内进程访问 `ReadOnlyMounts` 之外的宿主路径
- **THEN** 路径不存在或必须经环境变量显式共享才可见

#### Scenario: 后端不支持只读共享

- **WHEN** 调用方给 `vm/local` 指定 `ReadOnlyMounts`
- **THEN** 驱动返回 `ErrNotSupported`，上层 capabilities 标注该项不可用

### Requirement: 沙盒内进程通信与端口隧道

applevm 沙盒内的进程 MUST 能访问同一沙盒内的回环地址与端口；宿主 MUST 能通过端口隧道访问沙盒内的监听端口，且隧道 MUST 支持半关闭与流式响应。沙盒默认 MUST 无出网。

#### Scenario: 沙盒内回环互通

- **WHEN** 沙盒内一个进程监听 `127.0.0.1:18088`，另一个进程向该地址发起请求
- **THEN** 请求成功，响应体完整

#### Scenario: 宿主经隧道访问

- **WHEN** 宿主通过 `DialPort` 连接沙盒内监听端口并发送带请求体的 GET
- **THEN** 收到完整响应并在读取结束后收到 EOF

### Requirement: E2E 编排入口

`tests/e2e/sandbox-run.sh` SHALL 在 applevm 沙盒内完成一次控制台 UI E2E：启动被测服务与 fakellm、导入 fixtures、按分片执行用例、把 `results.jsonl`、`summary.md` 与 `screenshots/` 取回宿主指定目录。分片 MUST 可并行且结果不互相覆盖。脚本 MUST 在沙盒释放后不残留宿主侧端口监听与临时进程。

#### Scenario: 完整一轮

- **WHEN** 执行 `tests/e2e/sandbox-run.sh --report docs/testreport/<ver>/ui-e2e`
- **THEN** 归档目录含 `results.jsonl`、`summary.md`、`screenshots/`，用例数与当前全量一致

#### Scenario: 中途失败

- **WHEN** 沙盒内某个分片异常退出
- **THEN** 脚本仍取回已完成分片的结果，非零退出，且不删除已产出的截图
