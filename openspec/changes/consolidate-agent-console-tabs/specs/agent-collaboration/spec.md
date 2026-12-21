# Spec Delta

## ADDED Requirements

### Requirement: 云助手集群概览接口精简

`GET /v1/projects/{projectID}/agents/insights` SHALL 只返回控制台仍消费的窗口内聚合：统计窗口标识、运行状态计数、助手数量、token 总量、成功率，以及每个助手的标识、名称、模块、身份模式、执行内核与总 token 数。响应 MUST NOT 再包含按助手运行数、活跃数、均耗时、输入/输出/缓存/推理 token 明细，以及冗余的实时运行队列字段；删除字段 MUST NOT 改变接口路径、鉴权要求、时间窗口参数取值或错误响应形状。

#### Scenario: 响应不含已删除字段
- **WHEN** 客户端请求 `/v1/projects/{projectID}/agents/insights?period=7d`
- **THEN** 返回 200，包含 `period`、`stats`、`agent_count`、`tokens`、`success_rate` 与 `agents`，其中每个 `agents` 元素只含标识、名称、模块、身份模式、执行内核与 `total_tokens` 字段，不含 `runs` / `active` / `prompt_tokens` / `completion_tokens` / `cached_tokens` / `reasoning_tokens` / `avg_duration_ms` 与 `queue`

#### Scenario: 看板仍可展示运行统计
- **WHEN** 监控大盘加载「Agent 运行监控」卡片
- **THEN** 仍依据同一接口的状态计数与 token 总量展示运行状态分布与助手消耗，不因精简字段出现空白或错误
