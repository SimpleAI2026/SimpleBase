# Spec Delta

## MODIFIED Requirements

### Requirement: 唯一组合根与反向释放

系统 SHALL 由 `internal/app` 完成全部跨模块装配与生命周期管理，任何模块不得自行构造其他模块的具体实现。启动失败时 SHALL 按创建顺序的逆序释放已分配资源；关停时 SHALL 先取消在途 Agent run 与有执行循环的轮次（向活动 ACP 会话发送取消信号），再在独立收尾预算内等待写库完成并确保终止回收所有外部子进程。

#### Scenario: 启动中途失败
- **WHEN** 任一模块构造或初始化失败
- **THEN** 已创建的对象按逆序关闭，进程以非零状态退出，且不遗留后台协程

#### Scenario: 服务关停
- **WHEN** 进程收到 SIGTERM 或收到关停调用
- **THEN** 在途 run 落 `canceled`，有执行循环的轮次落 `canceled`（其 running 任务落 `interrupted`），`waiting_human` 与 `awaiting_plan_confirm` 轮次状态不变，活动 ACP 子进程被取消与回收，且收尾写库在超时内完成

### Requirement: 架构门禁随测试执行

依赖方向与系统库使用面基线 SHALL 由随 `go test` 执行的门禁强制；基线只能下降，不得因重构而上升。门禁 SHALL 扫描宿主 `internal/` 与四个嵌套独立模块（含重构为 ACP 客户端 SDK 与编排引擎的 `gocloudagent`），并拒绝独立模块 import 根模块。

#### Scenario: 引入反向依赖
- **WHEN** 任一包 import 了规则禁止的包
- **THEN** `TestArchitectureGate` 失败并给出违例条目；修复后通过

#### Scenario: 更新基线
- **WHEN** 等价搬迁导致计数下降
- **THEN** 用 `go test ./internal/app -run TestArchitectureGate -update` 重新生成基线，评审只接受下降的 diff

#### Scenario: 独立模块保持边界
- **WHEN** `gocloudagent` 完成 ACP 协议封装改造并接入 Codex Profile
- **THEN** `gocloudagent` 不 import 根模块任何包，`TestArchitectureGate` 全量通过
