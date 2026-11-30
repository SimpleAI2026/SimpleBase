# Spec Delta

## ADDED Requirements

### Requirement: 日志检索时间下界

`simplebase log search` SHALL 接受可选 `--since`，支持 Go 时长（如 `1h`、`30m`）或 RFC3339 时间，并分别转换为当前时间向前推算的起点或直接作为起点；请求 MUST 将该起点映射到现有日志 API 的 `from` 参数。非法或晚于当前时间的取值 MUST 返回用法错误，不得发起查询。

#### Scenario: 使用相对时间检索

- **WHEN** 用户或 Agent 执行 `simplebase log search --since 1h --level error`
- **THEN** CLI 以最近一小时为下界调用日志检索 API，并保留级别过滤与统一成功信封

#### Scenario: 使用绝对时间检索

- **WHEN** 用户传入合法 RFC3339 的 `--since`
- **THEN** CLI 将该时间原义转换为 UTC `from` 参数并返回匹配日志

#### Scenario: 时间参数非法

- **WHEN** `--since` 无法解析或表示未来时间
- **THEN** CLI 返回 `usage` 错误与退出码 2，不调用日志 API

### Requirement: 只读日志统计命令

`simplebase log stats` SHALL 作为只读命令调用现有日志统计 API，支持可选 `--group-by`、`--since` 与 `--until`；未指定时间时沿用服务端默认窗口。Logs 技能文档、命令清单和只读分类 MUST 覆盖该命令，禁止用不存在的命令名引导 Agent。

#### Scenario: 按级别统计

- **WHEN** Agent 按 Logs 技能执行 `simplebase log stats --group-by level --since 24h`
- **THEN** CLI 调用现有统计 API 的 `group_by=level` 与对应时间窗口，并以统一信封返回统计项

#### Scenario: 只读运行统计日志

- **WHEN** 只读 Agent 执行 `log stats`
- **THEN** 命令被分类为只读并允许执行，不触发写权限拒绝或破坏性操作确认

#### Scenario: 统计时间范围非法

- **WHEN** `--since` 或 `--until` 无法解析，或起点晚于终点
- **THEN** CLI 返回 `usage` 错误与退出码 2，不调用统计 API
