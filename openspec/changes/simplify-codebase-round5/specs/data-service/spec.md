## ADDED Requirements

### Requirement: 用户库并发写冲突的有界重放与 409 归类

用户库（DuckDB）的乐观并发冲突（错误文本含 `Transaction conflict` 或 `TransactionContext Error: Conflict on`）表示提交失败、语句未生效。`registry.Handle.Execute` 与事务批处理 MUST 对冲突做有界重放（总尝试不超过 5 次，退避随次数线性增长，并响应 `ctx` 取消）；重放耗尽后 MUST 返回 `godatabase.ErrWriteConflict`，HTTP 层 MUST 映射为 409 与错误码 `write_conflict`，MUST NOT 以 500 `internal_error` 暴露引擎原文。非事务批处理 MUST NOT 整批重放（失败前的语句已各自提交），冲突只做 409 归类。

#### Scenario: 冲突后重放成功
- **WHEN** 同一行被并发更新，首次执行返回 `Conflict on update!`
- **THEN** 服务端重放同一语句，客户端收到成功响应，且语句只生效一次

#### Scenario: 重放耗尽
- **WHEN** 连续 5 次尝试都返回冲突
- **THEN** 响应为 409 `write_conflict`，响应消息为固定文案（不含引擎原文），审计与日志不含 SQL 参数

#### Scenario: 非事务批处理中途冲突
- **WHEN** 非事务批处理的第 N 条语句冲突，前 N-1 条已提交
- **THEN** 不重放整批，前 N-1 条不会被再次执行，响应为 409 `write_conflict`

#### Scenario: 非冲突错误
- **WHEN** 语句返回语法错误或约束错误
- **THEN** 立即返回原有错误映射，不重放

### Requirement: 系统库只读热路径缓存的新鲜度与容量上界

文档读写热路径上的系统库只读查询 MAY 使用进程内短 TTL 缓存，但 MUST 满足：项目记录（`GetProject`）与项目设置（`GetProjectSetting`）与函数触发器列表（`ListFunctionTriggers`）的缓存 TTL 不超过 5 秒；集合 schema 的「不存在」结果缓存 TTL 不超过 5 秒。经本进程写入的项目设置、函数触发器与集合 schema MUST 在写成功后立即失效对应缓存项，保证写后读一致；在途读取的结果 MUST NOT 在失效之后回写旧值。缓存条目数 MUST 有上限（超限时不缓存而非无界增长），共享的单飞查询 MUST NOT 因某个调用方取消而向其他调用方返回取消错误；缓存返回值 MUST 与调用方隔离（改动返回值不得污染缓存）。查询出错的结果 MUST NOT 被缓存。

#### Scenario: 写后读
- **WHEN** 调用 `PutProjectSetting` 成功后立即 `GetProjectSetting` 同一键
- **THEN** 读到新值，而不是缓存中的旧值或缺失值

#### Scenario: 新建集合后立即可见
- **WHEN** 某集合先被读取为「不存在」，随后经本进程 `Repository.Put` 创建
- **THEN** 下一次 `Get` 返回新 schema，不等待 TTL

#### Scenario: 随机集合名探测
- **WHEN** 客户端用大量不同的集合名反复探测
- **THEN** 缓存条目数不超过上限，超限后的请求退化为直接查库且结果正确

#### Scenario: 调用方取消
- **WHEN** 发起共享查询的请求在查询期间被取消
- **THEN** 同一时刻等待该查询的其他请求仍得到正常结果
