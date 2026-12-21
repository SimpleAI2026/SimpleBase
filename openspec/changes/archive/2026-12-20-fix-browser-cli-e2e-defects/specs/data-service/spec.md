# Spec Delta

## ADDED Requirements

### Requirement: SQL 语句级错误可读

用户库 SQL 的 `query` 与 `execute` 接口 MUST 把由语句本身引起的错误（语法错误、表或列不存在、约束冲突、类型转换失败、参数越界等）返回为 400，错误码 `sql_error`，`message` 为引擎错误的首行文本且长度受限，响应信封与 `request_id` 保持不变。非语句原因的失败（超时、取消、行数超限、写冲突、实例不可写、存储或引擎内部故障）MUST 继续沿用既有状态码与错误码，MUST NOT 被误标为 `sql_error`。错误文本 MUST NOT 包含引擎附带的 SQL 回显行或候选列清单，系统库 MUST 同样适用该截取规则。语句错误 MUST NOT 作为「未处理错误」被完整写入服务日志。

#### Scenario: 查询不存在的表
- **WHEN** 客户端在查询接口执行 `SELECT * FROM no_such_table`
- **THEN** 返回 400，`code` 为 `sql_error`，`message` 说明表不存在，而不是 `internal error`

#### Scenario: 语法错误
- **WHEN** 客户端提交语法错误的 SQL
- **THEN** 返回 400，`code` 为 `sql_error`，`message` 为语法错误的首行说明

#### Scenario: 执行接口的约束冲突
- **WHEN** 客户端在执行接口提交违反唯一或非空约束的写语句
- **THEN** 返回 400，`code` 为 `sql_error`，数据不变

#### Scenario: 非语句原因的失败
- **WHEN** 查询因超时、结果行数超限或写冲突失败
- **THEN** 仍返回既有的状态码与错误码，不返回 `sql_error`

#### Scenario: 错误文本不含 SQL 回显
- **WHEN** 引擎错误文本包含 SQL 片段回显或候选列清单
- **THEN** 响应 `message` 只含错误首行，不含回显行与候选清单
