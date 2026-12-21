# Spec Delta

## ADDED Requirements

### Requirement: 云助手执行内核依赖边界

云助手运行 MUST 由外部 `codex-acp` 适配器进程执行；`gocloudagent` MUST NOT 在模块内实现模型流、工具调度或多轮循环，MUST NOT 依赖第三方 ACP SDK（如 `acp-go-sdk`）。模块内的 ACP 协议客户端只用于与该外部适配器通信；执行命令、依赖清单与架构门禁 MUST 锁定这一边界。`codex -acp` 不是受支持的可执行文件配置。

#### Scenario: 默认执行命令
- **WHEN** 安装中未覆盖执行命令配置
- **THEN** 云助手通过 PATH 上的 `codex-acp` 适配器启动，能力探测在缺失时报告该二进制名

#### Scenario: 引入第三方 ACP SDK
- **WHEN** `gocloudagent` 的依赖新增了外部 ACP 客户端库
- **THEN** 架构/依赖门禁失败并指出违例，合入被阻止

#### Scenario: 进程内执行循环
- **WHEN** 有人试图在 `gocloudagent` 中恢复模型流或工具调度实现
- **THEN** 架构门禁与依赖检查失败，运行仍只经外部适配器执行

#### Scenario: 测试不依赖真实二进制
- **WHEN** 在未安装 `codex-acp` 的机器上运行 `gocloudagent` 单测
- **THEN** 通过脚本化 ACP 假 Agent 验证握手、事件、权限、取消与错误路径，不启动真实模型或真实 `codex-acp`

### Requirement: 云助手运行工作区默认位置

每轮 Agent 运行 MUST 在独立的临时工作区子目录中执行，并在 run 结束后清理；`agent.acp.workspace_root` 为空时，父目录 MUST 与配置文档一致地落在 `<storage.data_dir>/agent-runs`，不得静默改用系统临时目录。显式配置 `workspace_root` 时 MUST 使用配置值。

#### Scenario: 未配置工作区根目录
- **WHEN** 实例配置未显式设置 `agent.acp.workspace_root`
- **THEN** 运行工作区创建在 `<storage.data_dir>/agent-runs` 下的独立子目录，run 结束后删除

#### Scenario: 显式配置工作区根目录
- **WHEN** 实例设置了 `agent.acp.workspace_root=/srv/agent-runs`
- **THEN** 该轮工作区创建在 `/srv/agent-runs` 下，不创建在默认数据目录
