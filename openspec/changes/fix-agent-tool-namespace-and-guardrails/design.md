# Design

## Context

一次真实 feeds 任务（线程 `6f2b0fa2`，`mode=gateway`）的日志与截图给出完整的失败链，`acp:` 诊断日志与 `gocloudagent: agent stderr` 都是改动前就已存在的观测点：

1. `acp: session ready` 正常，模型接口全程 200——不是握手或鉴权问题。
2. stderr 反复出现 `codex_core::tools::router: error=unsupported call: mcp__runtimeget_goal`、`mcp__runtimesandbox_capabilities`（初查归因于命名空间与工具名拼接）。后续隔离实例复跑表明：出站去掉 `namespace` 会继续报 `unsupported call`，保留 `namespace` + 短 `name` 才能让 Codex 分派，见 D1 实测。
3. 模型为拿到工具结果不断重试同一调用，第 8 次撞上重复调用护栏，界面显示「运行失败: 已因护栏暂停」，`run finish` 只有 `reason=guardrail, tool_calls=100`。
4. 同轮还有一次 `stream disconnected before completion: Incomplete response returned, reason: max_output_tokens`，codex 重连 1/5 后才继续。

代码侧确认的现状：

- `/v1/responses` 的翻译层已接受 `type:"namespace"` 并展开为 `<ns>__<name>`（本变更之前一轮已实现），但出站 `function_call` 又把扁平名拆回 `namespace` + 短名（`oai_responses.go` 的 `funcItem`/`splitToolName`）。
- `toLLMRequest` 直接透传 `r.MaxOutputTokens`；`llmgateway.PrepareRequest` 不做回填，nil 落到供应商默认上限。
- `systemdb.AgentGuardrails` 有 `RepeatWarn`/`RepeatPause`，CRUD、DTO、控制台表单都在传；但 `RuntimeProvider.Prepare` 从未给 `prep.Guardrails` 赋值，`agentrun` 的 `agentbridge.RunContext` 也没有该字段，运行时只能走 `acp.GuardLimits.normalize()` 的 4/8。
- `guardrail_paused` 的 message 固定为「连续重复调用触发护栏，本轮已中止」；前端 `agent-errors.ts` 对已知错误码优先用 i18n 固定句，因此后端的工具名与次数即便写进 message 也不会显示——已有 `handshakeDetail()` 是同类问题的先例。

## Goals / Non-Goals

**Goals:**

- 让 codex 能分派命名空间下的 MCP / 子代理工具，消除「工具不可用 → 反复重试 → 撞护栏」这条链。
- 让 Responses 路径不再被供应商默认输出上限截断，避免推理模型重连风暴。
- 让助手的重复调用阈值真正生效，并让暂停结论可归因（哪个调用、几次）。
- 减少无意义的写操作重试。

**Non-Goals:**

- 不放宽或取消重复调用护栏，也不把护栏命中当作成功。
- 不引入 Responses 的有状态能力（`previous_response_id` / `background`），不代理供应商原生 Responses 接口。
- 不改变 `guardrails_json` 序列化格式、`sys_cloud_agents` 表结构或助手 CRUD 的请求形状。
- 不为没有结果的工具调用伪造输出，不改 SSE 帧结构与错误信封。
- 不处理本轮任务暴露的其它问题（`POST /v1/projects/:id/mcp` 返回 403、站点发布、命令策略拒绝）。

## Decisions

### D1 出站 `function_call` 保留 `namespace` + 短 `name`

真实会话判定（2026-12-16，隔离实例、`llm_mode=gateway`、模型 `deepseek-ai/DeepSeek-V4.1-Flash`）实测了三种回传形状：

1. 只回扁平 `name`（本变更初版方案）：Codex stderr 报 `unsupported call: mcp__runtime__list_databases` 等，MCP 工具全部无法分派。
2. `namespace` + 扁平全名（初版 D1 的回落方案）：Codex 再拼一次前缀，报 `mcp__runtimemcp__runtime__list_databases`，仍无法分派。
3. `namespace` + 短 `name`（最终形状）：MCP 工具正常分派；`run finish` 为 `reason=stop`，stderr 无 `unsupported call`。

结论：Codex 以 `(namespace, name)` 作为工具注册表键，网关必须是请求侧声明的忠实反变换——`type:"namespace"` 下模型看到的 `<namespace>__<name>` 展开名，出站还原为 `namespace` + 短 `name`；普通 `function` 工具保持原名且不写空 `namespace`（避免 Codex 构造 `namespace: Some("")` 查不到已注册的 `namespace: None` 工具）。`splitToolName` 用于出站还原，`joinRespToolName` 用于输入历史与工具声明展开。初版方案 A（去掉 namespace）和方案 B（namespace + 扁平全名）都已被真实会话否定，不能用单测替代该判定闸门。

风险：出站形状必须与 Codex 的 `ToolName` 语义保持一致；本变更用真实 codex-acp 会话锁定，离线测试只锁住字段形状，不做替代验证。

**验收记录（2026-12-16）**：隔离实例使用 `.env` 中 `pk-` 供应商配置（SiliconFlow，`deepseek-ai/DeepSeek-V4.1-Flash`）、`agent.acp.llm_mode=gateway`，同一 feeds 长度任务（建表 + 云函数 + 页面）分别以三种形状跑：

- 只回扁平名：`gocloudagent: agent stderr` 出现 `unsupported call: mcp__runtime__list_databases` 等，`run finish reason=stop`。
- `namespace` + 扁平全名：出现 `unsupported call: mcp__runtimemcp__runtime__list_databases`，仍无法分派。
- `namespace` + 短名：MCP/子代理工具正常分派，日志无 `unsupported call`、无 `max_output_tokens`，`run finish reason=stop`；写命令在确认阶段被 Codex 权限策略取消（属于本轮非目标，不作为 D1 判定依据）。

### D2 命名空间展平规则固定在 `<namespace>__<name>`

chat 的函数名约束是 `^[a-zA-Z0-9_-]+$`，`__` 满足约束且与 codex 自身的 MCP 命名 `mcp__<server>__<tool>` 同构，模型也更容易保持原样复制。展平只在请求侧做一次，出站不再拆解，避免「展开—还原—再拼接」三处不一致。

### D3 只在 Responses 路径回填默认输出上限

新增 `llm.responses_default_max_tokens`（默认 8192，0 表示不回填）。选 Responses 而不是全局回填的理由：`/v1/responses` 的实际调用方是 agent 运行时（codex），长上下文加多轮工具调用必然超小上限；chat 路径面向通用 SDK，用户常在省略 `max_tokens` 时期望模型默认值，回填会改变既有语义。上限值本身用配置而非常量，便于按供应商能力调整。

不采用「读 `sys_llm_settings.max_tokens`」：该字段默认 1024，且语义是通用聊天上限，直接套到 agent 会话上仍然偏小，还会把两个用途耦合在一起。

### D4 护栏阈值经 `agentbridge.RunContext` 注入

`systemdb.AgentGuardrails` → `agentrun.RunContext`（新增字段）→ `RuntimeProvider.Prepare` 写 `prep.Guardrails` → `acpExecutor` 传给 `acp.GuardLimits`。零值仍由 `normalize()` 归一为 4/8，保证未配置的助手行为不变。

备选方案：在 `cloudagent.Agent` 上加字段。`Agent` 是运行时的公开入参结构，加护栏会让「助手描述」同时承担运行时策略，语义上不如 `RunPreparation`（本就是本轮准备结果）。`RunContext` 已经是 provider 私有上下文，扩展成本最低。

同时补一条校验：`agentrun` 组装 `RunContext` 时对负值按 0 处理，越界组合仍由 `normalize()` 兜底，避免 CRUD 绕过校验时把暂停阈值设成 0 颗「永不停」。

### D5 暂停诊断用结构化前缀，前端白名单拼接

后端 message 定为「连续重复调用触发护栏，本轮已中止：重复调用 `mcp__runtime__get_goal` 8 次」这类带固定前缀的形态；前端复用 `agent-errors.ts` 里 `handshakeDetail()` 的做法，只在 `guardrail_paused` 时按前缀提取尾部片段，拼在 i18n 固定句之后。这样既保证多语言，又不回显任意后端文本。

备选方案：把工具名与次数放进 SSE error 帧的新字段。会改动帧结构（项目硬约束不允许），且历史消息只有 `error_message`，刷新后就丢了。

### D6 写操作不重试写进能力段提示词

`capabilityWritable` 是每一轮都会注入的能力声明，比在具体技能里叮嘱更可靠。措辞要给出可执行动作（报告一次并说明原因），而不是只说「不要重试」——否则模型会改写成「换个参数再试」。

### D7 失败诊断进 zap，不进错误信封

上游失败日志补 `provider` / `base_url` / `upstream_status` / `upstream_type` / `upstream_message`；护栏进 `run finish` 的 `guardrail_*` 字段。两者都只含元数据，符合 `llm-gateway` 既有的「默认只记元数据」要求；用户侧错误信封一字不改。

## Risks

- **D1 已用真实客户端判定**：离线单测只能锁住字段形状（`namespace` + 短 `name`、普通函数省略空 `namespace`）；若后续 Codex 版本改变 `ToolName` 语义，需重跑真实会话确认。
- **默认 8192 可能与个别小窗口模型冲突**：供应商若拒绝超限的 `max_tokens`，表现为 400。回滚手段是把配置设 0，因此不留代码热修路径。
- **阈值接线后行为变化**：把 `repeat_pause` 调小的助手会更容易被暂停。这是配置本意，但需要在验收里显式确认默认值路径不变。
- **提示词收紧可能压制合法重试**：写操作遇到瞬时故障时模型会放弃。取舍是明确的——写命令本就需要确认，失败后应由用户决定是否重发。
