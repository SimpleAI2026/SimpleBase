# Spec Delta

## ADDED Requirements

### Requirement: 群聊计划展示

群轮次的 Plan 卡 MUST 展示目标、复杂度、进度与任务分工。`complexity=simple` 且无需确认的 Plan 卡 MUST 默认折叠为单行摘要（目标 + 进度），展开后显示任务明细；`complexity=complex` 或需要确认时 MUST 默认展开。步骤与任务的可见文字 MUST 使用界面语言，不得直接展示内核英文常量。任务状态点 MUST 与任务真实状态一致，失败、阻塞与中断 MUST 可区分。计划卡片文字 MUST 不小于 12px，在移动端宽度下不得挤压或溢出。

#### Scenario: 简单计划折叠
- **WHEN** 一轮群消息只分派一个助手且计划为 simple
- **THEN** Plan 卡显示为单行摘要，点击后展开任务明细

#### Scenario: 复杂计划展开
- **WHEN** 计划为 complex 或需要整轮确认
- **THEN** Plan 卡默认展开，显示步骤与任务依赖

#### Scenario: 状态文案本地化
- **WHEN** 任务风险为 `destructive`、状态为 `blocked`
- **THEN** 卡片显示对应中文文案，而不是原始英文标识

### Requirement: 助手会话错误展示

助手消息的失败文案 MUST 为「运行失败: <具体原因>」，原因按错误码映射为界面语言；未知错误码回退后端脱敏后的消息，两者皆无时只显示「运行失败」。同一错误 MUST NOT 同时以 toast 与消息气泡重复呈现。预算耗尽与部分完成 MUST 使用「已完成部分 + 待继续」的措辞，不得表述为失败。

#### Scenario: 已知错误码
- **WHEN** run 以 `llm_rate_limited` 失败
- **THEN** 气泡显示「运行失败: 模型服务限流，请稍后重试」

#### Scenario: 预算耗尽措辞
- **WHEN** run 以 `max_iterations` 结束
- **THEN** 界面使用「本轮预算用尽，可继续」措辞，不出现「运行失败」


### Requirement: 失败与中断的可执行入口

助手消息或轮次处于失败、中断、预算耗尽状态时，会话区 MUST 提供与该状态匹配的下一步操作，且 MUST NOT 只显示错误文本：

- 错误可续跑（`resumable=true`）时 MUST 显示「继续」，点击后以 `continue_of_run_id` 发起新 run；
- 错误可重试（`retryable=true`）时 MUST 同时显示「重试」，点击后以 `retry_of_run_id` 发起新 run；
- run 以 `max_iterations` 结束时 MUST 显示「继续」提示，单助手与群轮次一致；
- 轮次状态为 `interrupted` 或 `failed` 时 MUST 显示「继续本轮」，点击后对轮次执行 `action=resume`；
- 轮次 `error_code` 非空时 MUST 在会话底部渲染可读错误提示，包含错误分类文案与上述操作。

打开会话并读到最近一次 run 或轮次后，若其状态为可续跑/可重试/已中断，MUST 恢复对应入口，不得只在实时流式期间可见。所有操作入口 MUST 在请求进行中禁用，避免重复提交。

#### Scenario: 超时后显示继续
- **WHEN** run 以 `llm_timeout` 失败
- **THEN** 失败气泡旁显示「继续」与「重试」，点击「继续」发起续跑 run

#### Scenario: 鉴权失败只显示重试
- **WHEN** run 以 `llm_auth_failed` 失败
- **THEN** 只显示「重试」，不显示「继续」

#### Scenario: 刷新后入口仍在
- **WHEN** 用户刷新页面并重新打开一个最近失败或中断的会话
- **THEN** 会话底部仍显示对应的「继续」/「重试」/「继续本轮」入口

#### Scenario: 轮次预算耗尽
- **WHEN** 群轮次以 `replan_budget_exhausted` 失败
- **THEN** 会话底部提示预算用尽并给出「继续本轮」与「新建会话」

#### Scenario: 请求进行中禁用
- **WHEN** 续跑或重试请求已发出且尚未结束
- **THEN** 所有再执行入口禁用，不产生并发的第二个 run
