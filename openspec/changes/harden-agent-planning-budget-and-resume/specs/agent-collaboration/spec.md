# Spec Delta

## ADDED Requirements

### Requirement: 群聊进度与轮次版本

轮次进度 SHALL 以结构化字段（已完成数、总数）表达，MUST NOT 依赖自然语言摘要给前端展示。任务状态迁移 MUST NOT 递增轮次版本号；轮次版本号 SHALL 只在轮次自身状态、决策或确认状态变化时递增，使客户端基于版本的乐观锁不会因任务推进而误报 `turn_conflict`。轮次进入终态后，其事件广播缓冲 MUST 被释放，不得随轮次数量累积。

#### Scenario: 任务推进不改变轮次版本
- **WHEN** 一轮内的任务从 `pending` 变为 `running` 再变为 `completed`
- **THEN** 轮次版本号保持不变

#### Scenario: 计划确认使用版本
- **WHEN** 客户端以快照中的轮次版本提交计划确认
- **THEN** 确认成功；版本不匹配时返回 `turn_conflict` 并要求刷新

#### Scenario: 轮次结束后释放缓冲
- **WHEN** 一轮到达终态
- **THEN** 该轮的事件广播缓冲被释放，进程内存不随历史轮次增长

### Requirement: run 续跑与重试

`POST /agent-threads/:id/runs` MUST 同时支持两种基于既有 run 的再执行方式，且语义互不替代：

- `continue_of_run_id`（续跑）：目标 run MUST 属于本会话、状态为 `failed` / `canceled` / `completed`；续跑 MUST 把目标 run 已产生的助手正文与工具卡片作为历史带入，并追加一条「从中断处继续，不要重复已完成的工具调用」的用户指令；MUST NOT 重复落库原 user 消息。目标 run 状态不支持或已存在更新的 run 时 MUST 返回 `invalid_continue`。
- `retry_of_run_id`（重试）：保持既有语义（复用原 user 消息、丢弃目标 run 的全部产出、从头执行），校验规则不变（必须是本会话最近一次失败或取消的 run），失败返回 `invalid_retry`。

两者的历史装配 MUST 保证被引用 run 的消息不重复出现。续跑 MUST NOT 触发副作用重放：历史中的工具调用以文本摘要形式出现，不重新执行。

#### Scenario: 超时后继续
- **WHEN** 一次 run 因 `llm_timeout` 失败，用户点击「继续」
- **THEN** 新 run 以 `continue_of_run_id` 创建，历史包含原 run 的正文与工具摘要，用户消息不重复落库

#### Scenario: 继续已完成的 run
- **WHEN** 用户对一个 `completed` 但 `error_code=max_iterations` 的 run 发起续跑
- **THEN** 允许续跑，新 run 从原进度继续

#### Scenario: 续跑不可续的错误
- **WHEN** 目标 run 以 `llm_auth_failed` 失败且用户发起续跑
- **THEN** 服务端拒绝并以 `invalid_continue` 说明该错误不可续跑

#### Scenario: 重试仍然从头开始
- **WHEN** 用户对失败的 run 选择「重试」
- **THEN** 新 run 复用原 user 消息，历史不含目标 run 的任何产出

## MODIFIED Requirements

### Requirement: Run 生命周期与流式协议

每次 Agent run SHALL 有唯一 run 标识与终态（`completed` / `failed` / `canceled`），终态不可被后续更新覆盖。流式响应 MUST 以 `run` 帧开始，按需发送 `token`、`thinking`、`tool_call`、`tool_progress`、`tool_result`、`error`、`end` 帧，并以 `[DONE]` 结束；响应头 MUST 带 `X-Run-Id`（群轮次带 `X-Turn-Id`）。断线重放 MUST 检测游标缺口并下发 `stream_gap`。run 因模型调用轮数预算耗尽而结束时 MUST 落 `completed` 并带 `error_code=max_iterations`，`end` 帧的 `reason` 为 `max_iterations`；`error` 帧 MUST 携带 `retryable` 与 `resumable` 两个布尔标记，分别表示「重试可能成功」与「可基于已有进度继续」。

#### Scenario: 非流式 run 被客户端取消
- **WHEN** 非流式请求的 HTTP 上下文被取消
- **THEN** run 被取消并落 `canceled`，错误码为空

#### Scenario: 流式连接断开
- **WHEN** 流式客户端断开连接
- **THEN** run 继续执行并落库，重连时按最后事件序号补齐或收到 `stream_gap`

#### Scenario: 预算耗尽
- **WHEN** run 达到模型调用轮数上限且未被取消或超时
- **THEN** 追加一次不带工具的收尾生成，落库状态为 `completed`、`error_code` 为 `max_iterations`，`end.reason` 为 `max_iterations`

#### Scenario: 超时可续跑
- **WHEN** run 以 `llm_timeout` 失败
- **THEN** `error` 帧带 `retryable=true` 与 `resumable=true`

#### Scenario: 鉴权失败不可续跑
- **WHEN** run 以 `llm_auth_failed` 或 `llm_model_not_allowed` 失败
- **THEN** `error` 帧带 `retryable=false` 与 `resumable=false`

### Requirement: 计划只经 plan 工具产生

计划 MUST 只由 `gocloudagent/plan` 的 `plan` 工具生成；服务端 MUST NOT 写死阶段、阶段技能白名单或阶段完成判定。群会话的每条消息 SHALL 经栅栏产出整份计划决策，可经 `POST /agent-turns/:id/plan-confirmations` 整份确认；固定助手单聊的计划从历史中的 `plan` 工具卡片重放。`complexity=simple` 的计划 MUST NOT 携带步骤；`complexity=complex` 的计划 MUST 携带步骤，且每个分派 MUST 关联一个已存在的步骤。单助手会话 MUST 允许不带分派的计划。

#### Scenario: 群会话提交含计划的回答
- **WHEN** 助手在群轮次中调用 `plan` 工具
- **THEN** 生成可确认的计划决策并以 `plan` 帧下发，未确认前不执行计划中的写操作

#### Scenario: 重新会话
- **WHEN** 用户继续一个已有会话
- **THEN** 当前计划由历史中的 `plan` 工具调用重放得到，不依赖服务端阶段状态

#### Scenario: 简单计划带步骤
- **WHEN** 模型以 `complexity=simple` 提交计划且填写了步骤
- **THEN** 服务端丢弃步骤并按无步骤的简单计划记录，不报错

#### Scenario: 复杂计划缺步骤
- **WHEN** 模型以 `complexity=complex` 提交计划但没有步骤
- **THEN** 计划被拒绝，错误信息说明复杂计划必须带步骤

### Requirement: 协作群轮次

群会话（`dispatch_mode=collaborative`）的消息 MUST 只经 `POST /agent-threads/:id/turns` 提交；在群会话上调用 `/runs` MUST 返回 400 `turns_required`。一轮内可点名多个助手，系统 SHALL 按依赖串行执行全部被点名助手，不得替换或丢弃。需要人工参与时 SHALL 生成有对象、有状态的人工任务，人工回复后在同一轮继续。

栅栏 MUST 先走确定性规则，只有规则无法决定时才调用规划模型。以下情形 MUST 由规则直接派发且不消耗模型调用：单成员群且未点名他人；用户显式点名且只点名一个成员；用户只点名了当前人。规则短路产出的决策 MUST 与模型决策同形落库与下发（`source=rule`）。

纯寒暄（「你好」「谢谢」「在吗」等短句，且群配置了兜底助手）MAY 由规则派发给兜底助手。短业务请求（如「列一下有哪些数据库」）MUST 交给规划模型：规则没有成员职责信息，静默改派兜底助手会掩盖路由错误。没有兜底助手时 MUST NOT 用规则猜人。

#### Scenario: 群会话上直接发起 run
- **WHEN** 客户端对 `dispatch_mode=collaborative` 的会话调用 `/runs`
- **THEN** 返回 400 `turns_required`，不创建 run

#### Scenario: 多助手分工
- **WHEN** 用户在一轮中 `@` 两个存在依赖关系的助手
- **THEN** 被依赖的助手先执行，依赖满足后另一个助手执行，两者结果都保留在轮次中

#### Scenario: 人工待办
- **WHEN** 助手请求当前人处理
- **THEN** 轮次产生人工任务并等待；人工回复后轮次恢复执行

#### Scenario: 寒暄不调用规划模型
- **WHEN** 用户在三人群（已配置兜底助手）里发送「你好」
- **THEN** 栅栏按规则直接派发给兜底助手，不产生规划模型调用，轮次决策 `source` 为 `rule`

#### Scenario: 短业务请求仍走规划模型
- **WHEN** 用户在三人群里发送「列一下有哪些数据库」
- **THEN** 栅栏调用规划模型选人，不按规则静默改派兜底助手

#### Scenario: 单点名不调用规划模型
- **WHEN** 用户 `@` 了群里唯一一个助手并以任意文本请求
- **THEN** 直接派给该助手，不产生规划模型调用，`source` 为 `rule`

#### Scenario: 复杂消息走规划模型
- **WHEN** 用户发送包含先后依赖的多步请求（如「先查订单，再核对对象存储，最后汇总」）
- **THEN** 栅栏调用规划模型产出带依赖关系的分派

### Requirement: 审批、取消与恢复

需要确认的工具调用 SHALL 产生 `confirmation_required` 事件，用户决定后发出 `confirmation_resolved`；未确认的调用 MUST NOT 执行。取消 SHALL 停止 run 或轮次并落取消态；服务重启后 `waiting_human` 与 `awaiting_plan_confirm` 轮次保持待办，其余运行中的轮次收敛为 `interrupted`。

轮次终态为 `failed` 或 `interrupted` 时 MUST 支持显式恢复：`POST /agent-turns/:id/actions` 的 `action=resume` 把未完成任务（`failed` / `interrupted` / `blocked` / `canceled`）重置为待执行，把轮次复活为 `running` 并重新启动执行循环；已完成任务 MUST 保持不变。轮次处于 `waiting_human` 或 `awaiting_plan_confirm` 时 MUST NOT 被 `resume` 强制推进。

#### Scenario: 审批被拒绝
- **WHEN** 用户拒绝一个待确认的工具调用
- **THEN** 工具不执行，run 收到拒绝结果并可继续或结束

#### Scenario: 服务重启
- **WHEN** 进程重启时存在运行中的轮次
- **THEN** 这些轮次被标记为 `interrupted`，人工待办仍可恢复

#### Scenario: 恢复失败的轮次
- **WHEN** 用户对一个 `failed` 轮次执行 `resume`
- **THEN** 失败与未完成的任务回到待执行，已完成任务保留结果，轮次变为 `running` 并继续推进

#### Scenario: 恢复运行中的轮次
- **WHEN** 用户对一个 `running` 轮次执行 `resume`
- **THEN** 返回当前快照且不重复启动执行循环

#### Scenario: 恢复缺乏预算
- **WHEN** 恢复后的任务再次失败且再规划预算已用尽
- **THEN** 轮次以 `replan_budget_exhausted` 失败（人工可用时转人工待办），响应与快照中的错误码可读
