# Spec Delta

## ADDED Requirements

### Requirement: 日志分组错误统计

日志分组统计 SHALL 在每个分组项中同时返回总数 `count` 与错误数 `errors`，并保留现有 `key`、`count` 字段。`errors` MUST 按与 `count` 相同的项目、时间窗口和分组口径统计 `level=error` 的记录；控制台错误趋势 MUST 使用该值，不得以常量代替。

#### Scenario: 小时分组包含错误

- **WHEN** 某一小时内存在两条信息日志和一条错误日志，客户端按小时查询日志统计
- **THEN** 该小时分组项包含 `count=3` 与 `errors=1`，并保留对应的时间 `key`

#### Scenario: 分组没有错误

- **WHEN** 某一分组只有非错误日志
- **THEN** 该分组项返回真实的 `count` 且 `errors=0`

#### Scenario: 旧客户端读取统计

- **WHEN** 旧客户端只读取日志统计中的 `key` 与 `count`
- **THEN** 新增 `errors` 不影响其原有解析与统计含义
