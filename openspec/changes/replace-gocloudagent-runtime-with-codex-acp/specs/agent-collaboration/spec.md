# Spec Delta

## MODIFIED Requirements

### Requirement: Run 生命周期与流式协议

每次 Agent run SHALL 有唯一 run 标识、来源标注（手动 / 定时 / 触发器 / 协作群）、本轮模型名与终态（`completed` / `failed` / `canceled`），终态不可被后续更新覆盖。流式协议随本变更升级为 **v4**：MUST 以 `run` 帧开始，按需发送 `token`、`thinking`、`tool_call`（支持嵌套子代理标识与文件变更块）、`tool_progress`、`tool_result`、`guardrail_warning`、`error`、`end` 帧，并以 `[DONE]` 结束；响应头 MUST 带 `X-Run-Id`（群轮次带 `X-Turn-Id`）。断线重放 MUST 检测游标缺口并下发 `stream_gap`。v4 MUST NOT 为 v3 客户端保留降级分支；前后端 MUST 同版本发布。

#### Scenario: 非流式 run 被客户端取消
- **WHEN** 非流式请求的 HTTP 上下文被取消
- **THEN** run 被取消并落 `canceled`，错误码为空

#### Scenario: 流式连接断开
- **WHEN** 流式客户端断开连接
- **THEN** run 继续执行并落库，重连时按最后事件序号补齐或收到 `stream_gap`

#### Scenario: 子代理嵌套工具调用
- **WHEN** 外部 Agent 在 run 内派发子代理执行工具调用
- **THEN** 子代理产生的 `tool_call` 与 `tool_result` 帧携带父调用标识，支持前端按层级折叠渲染

### Requirement: 审批、取消与恢复

需要确认的破坏性工具调用或外部 Agent 权限请求 SHALL 产生 `confirmation_required` 事件，用户决定后发出 `confirmation_resolved`；未确认或超时的调用 MUST NOT 执行。无人值守（headless / cron）轮次收到权限请求时 MUST 自动拒绝并落拒绝记录。取消 SHALL 向在途 Agent 会话发送协议取消信号并在宽限期后终止其执行进程，使 run 或轮次落取消态；服务重启后 `waiting_human` 与 `awaiting_plan_confirm` 轮次保持待办，其余运行中的轮次收敛为 `interrupted`。

#### Scenario: 审批被拒绝
- **WHEN** 用户拒绝一个待确认的权限请求或工具调用
- **THEN** 宿主向 Agent 返回拒绝结果，该调用不执行，run 收到拒绝反馈并可继续或结束

#### Scenario: 服务重启
- **WHEN** 进程重启时存在运行中的轮次
- **THEN** 这些轮次被标记为 `interrupted`，人工待办仍可恢复

#### Scenario: 取消运行中的 run
- **WHEN** 客户端取消正在执行中的 run 或服务进入停机阶段
- **THEN** 系统发送协议取消通知并在超时后终止对应子进程，run 落 `canceled`，且不遗留孤儿进程

### Requirement: 安全边界与 fail-closed

Agent 提示词 MUST 按固定段落组装，且 MUST NOT 包含 S3 对象键、provider 密钥、`credential_ref` 原文、DSN 或存储前缀；敏感内容只做一次脱敏。受控 Agent 子进程的环境 MUST 按白名单重建：除本轮项目模型凭据与 run 委托令牌外，MUST NOT 继承宿主进程的任何凭据或实例配置；项目模型凭据 MUST 只出现在子进程环境变量中，MUST NOT 进入命令行参数、磁盘明文、日志、审计或错误文案。工作目录与配置目录 MUST 与平台数据目录隔离。每个助手 MUST 声明身份模式（`autonomous` 自主或 `delegated` 委托），`delegated` 模式下签发的委托令牌 MUST 取助手权限与发起人实时权限的交集；`writable=false` 的助手、cron 触发的 run 以及策略缺失/分类出错时 MUST 在执行前拒绝写操作，并返回 `write_not_allowed` 或 `command_policy_unavailable`。

#### Scenario: 策略不可用
- **WHEN** 命令策略或 MCP 策略缺失、分类报错时
- **THEN** 工具不确认、不执行，返回 `command_policy_unavailable`

#### Scenario: 定时任务越权
- **WHEN** cron 触发的 Agent 尝试写数据库
- **THEN** 因只读主体被拒绝，run 记录失败原因

#### Scenario: 不可写助手或委托越权调用
- **WHEN** `writable=false` 的助手或权限不足的 `delegated` 委托用户尝试调用写工具
- **THEN** 即使外部 Agent 未发起客户端权限询问，宿主工具端仍直接拒绝并返回 `write_not_allowed`

#### Scenario: 模型凭据不落日志
- **WHEN** 一次 run 携带项目模型凭据执行，且运行中发生工具失败或子进程报错
- **THEN** 运行日志、审计记录、SSE 错误帧与错误落库文本均不包含该凭据原文，只有错误码与脱敏后的描述

### Requirement: 云助手进程内访问

云助手访问平台受控资源与内置工具 MUST 通过携带单轮降权委托令牌的受控传输（受信任的内置 MCP 端点与 run 级 MCP 端点）完成，MUST NOT 允许受控 Agent 运行时绕过宿主权限直接访问系统库、用户库文件、对象存储凭据或实例配置文件；外部 MCP 连接器继续拒绝回环与私网地址。内置 Server 的启用状态 SHALL 影响云助手可用工具列表，run 级 MCP 端点 MUST 在 run 进入终态后拒绝访问。

#### Scenario: 云助手调用内置工具
- **WHEN** 助手在 run 中引用内置 Server 或平台工具
- **THEN** 调用通过当轮签发的降权委托令牌进入宿主 MCP 校验链路，不产生越权访问或读取宿主磁盘配置文件

#### Scenario: 内置 Server 关闭
- **WHEN** 项目关闭内置 Server
- **THEN** 控制台与云助手都不再向该轮次注入该 Server，直接调用返回未找到或被拒绝

## ADDED Requirements

### Requirement: ACP 运行时封装与隔离执行

云助手执行引擎 SHALL 通过标准 ACP（Agent Client Protocol）协议连接并控制外部编码 Agent（默认 `codex-acp`），将其流式增量、思考过程、工具调用、子代理会话与权限请求映射为统一的 run SSE 事件流；每次 run SHALL 运行在独立隔离的会话目录与受限环境中，不得跨项目或跨会话共享子进程状态。

外部 Agent 的模型请求 MUST 复用项目在模型设置页配置的 API 与密钥（`sys_llm_settings` 的 `default_provider` / `base_url` / `api_key` / `default_model`），SHALL 支持两种出口：供应商原生支持 Responses API 时直连供应商（`direct`）；仅支持 Chat Completions 时经宿主 `/v1/responses` 翻译（`gateway`，仍使用同一项目凭据）。两种模式 MUST 在 run 收尾统一回填 token 用量并计入项目配额，不得出现「运行成功但用量为零」。

#### Scenario: 正常流式对话与用量回填
- **WHEN** 用户向助手发起流式 run
- **THEN** 运行时完成 ACP 握手与会话创建，实时输出增量与工具事件，并在 run 结束时记录准确的输入、输出、缓存与推理 token 用量

#### Scenario: 运行时不可用
- **WHEN** 实例未安装、未启用或未正确配置 ACP Agent 可执行文件
- **THEN** 能力探测报告运行时不可用，发起 run 返回明确错误码（`acp_unavailable`）而非挂起、静默等待或切换到任何旧执行实现

#### Scenario: 项目模型直连
- **WHEN** 项目模型供应商原生支持 Responses API，且 `llm_mode` 为 `auto` 或 `direct`
- **THEN** 子进程使用项目设置的 `base_url` 与密钥直连供应商，run 结束后 token 用量与配额计数正确更新

#### Scenario: 仅支持 Chat 的供应商
- **WHEN** 项目模型供应商只提供 Chat Completions 接口
- **THEN** 运行时自动改走宿主 `/v1/responses` 翻译路径，仍使用同一项目凭据，并在 trace 中标记为网关来源

### Requirement: 运行循环护栏与限额控制

云助手运行期间 SHALL 检测连续重复的相同工具调用并执行分级护栏：达到告警阈值时向事件流写入 `guardrail_warning` 并向 Agent 注入提示，达到暂停阈值时安全中止本轮执行并落库可观测原因；同时 SHALL 支持每个助手的并发 run 上限排队调度。

#### Scenario: 连续重复调用触发护栏
- **WHEN** Agent 连续调用完全相同的工具及参数达到告警与暂停阈值
- **THEN** 系统先发出 `guardrail_warning` 事件，超过暂停阈值后中止失控循环并记录终止原因

### Requirement: 集群级运行查询与统计聚合

系统 SHALL 提供项目维度的 Agent 集群统计接口（按时间窗口聚合各助手的 run 成功率、活跃队列数、token 消耗与估算开销）以及跨助手的全局运行分页与筛选查询（支持按助手、状态、触发来源与关键词过滤），支持实时刷新。

#### Scenario: 按窗口查看集群统计与全局运行流
- **WHEN** 客户端请求项目 Agent 洞察统计与运行列表
- **THEN** 返回时间窗口内的各助手汇总指标与按时间倒序的运行列表，不泄露任何提示词正文或密钥
