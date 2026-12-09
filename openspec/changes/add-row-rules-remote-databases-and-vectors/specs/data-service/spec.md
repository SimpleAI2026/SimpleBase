# Spec Delta

## MODIFIED Requirements

### Requirement: 集合文档的行级过滤

启用行级规则的集合，读接口（列表、按 id、聚合、导出）MUST 在服务端注入过滤条件，分页与总数 MUST 基于过滤后的集合计算。过滤条件来源优先级为：该操作的表达式规则（若声明）→ 否则在 `owner_read` / `owner_write` 下注入 owner 等值过滤 → 否则不注入行级过滤。

`owner_write` 模式下写接口（更新、补丁、删除、批量、导入）MUST 校验目标行 owner；若声明了对应操作的表达式，则 MUST 以表达式结果为准并与写校验结合（任一失败即拒绝）。`owner_read` 模式只限制读，写仍按项目权限，除非该写操作声明了表达式。任何启用 owner 模式（含仅表达式但创建需归属的场景）下，创建 MUST 写入当前主体的 owner 值；表达式不得用于伪造他人 owner。

#### Scenario: 列表只返回本人数据
- **WHEN** 普通成员列出启用了 `owner_read` 的集合
- **THEN** 只返回 owner 为自己的文档，分页总数也只统计这些行

#### Scenario: 创建时写入 owner
- **WHEN** 普通成员在启用规则的集合中创建文档且未提供 owner 字段
- **THEN** 服务端写入当前主体标识，客户端不能伪造为他人

#### Scenario: 更新他人文档
- **WHEN** 普通成员尝试更新或删除 owner 为其他成员的文档
- **THEN** 返回 403 `forbidden_row`，数据不变

#### Scenario: list 表达式过滤
- **WHEN** 集合声明 `list` 表达式且普通成员调用列表
- **THEN** 只返回满足表达式的文档，分页与导出使用同一条件

#### Scenario: 表达式与 owner 同时配置
- **WHEN** 集合 `mode=owner_read` 且同时声明更宽的 `list` 表达式
- **THEN** 列表以 `list` 表达式为准；未声明表达式的读操作仍回退 owner 过滤

### Requirement: 行级规则不适用于 SQL 通道

行级规则（含 owner 模式与操作表达式）MUST 只约束集合文档 API；SQL 查询与执行仍按项目权限判定。系统 MUST 在文档与错误提示中明确该限制，不得让用户误以为 SQL 也受 owner 或表达式过滤。KV 与对象存储 API 亦 MUST NOT 应用集合行级规则。

#### Scenario: 通过 SQL 读取集合
- **WHEN** 普通成员以项目读权限对集合底层表执行 SELECT
- **THEN** 请求按 SQL 权限放行且不注入 owner 或表达式过滤，文档明确说明该行为

#### Scenario: 外部 SQL 数据源上的 SQL
- **WHEN** 项目在本地用户库之外挂接了 postgres 或 mysql 外部 SQL 数据源，成员对该外部数据源执行 SQL
- **THEN** 行级集合规则仍不适用；是否受远端自身 RLS 约束由远端数据库决定，SimpleBase 不在代理层声称已执行集合规则

## ADDED Requirements

### Requirement: 向量字段与维度校验

集合 schema SHALL 支持字段类型 `vector`。`vector` 字段 MUST 声明正整数 `dimensions`（不超过平台上限）。写入或更新时，值 MUST 为长度等于 `dimensions` 的有限数字数组；长度不符 MUST 返回 `vector_dimension_mismatch`，非数字或非有限值 MUST 返回字段类型错误。未声明 `vector` 字段的集合行为不变。

#### Scenario: 写入正确维度
- **WHEN** 客户端向 `dimensions=8` 的向量字段写入长度为 8 的数字数组
- **THEN** 文档保存成功

#### Scenario: 维度不匹配
- **WHEN** 客户端写入长度与 `dimensions` 不符的数组
- **THEN** 返回 `vector_dimension_mismatch`，文档不变更

### Requirement: 集合相似度检索

系统 SHALL 为含向量字段的集合提供相似度检索：调用方指定字段、查询向量、度量（至少支持 `cosine`）与 `top_k`。检索 MUST 在服务端执行，行级读规则（表达式或 owner）MUST 在排序与 `top_k` 截断之前作为过滤条件生效，不得先取全局 top_k 再过滤；`top_k` MUST 有上限，响应默认不含向量字段本身。查询向量维度必须与字段维度一致，否则返回 `vector_dimension_mismatch`。相似度检索的 P0 只保证本地用户库引擎为 `duckdb` 时可用。本地用户库引擎为 `sqlite` 时，集合 MAY 存储 `vector` 字段，但相似度检索 MUST 返回 `engine_capability_unsupported`（或同等明确错误），不得返回未过滤的全表。

#### Scenario: cosine 检索
- **WHEN** 本地用户库引擎为 `duckdb`，成员对启用向量字段的集合发起 cosine 检索且 `top_k=5`
- **THEN** 返回最多 5 条按相似度排序的文档，且不含行级规则拒绝的行

#### Scenario: 检索也受行级约束
- **WHEN** 集合启用 `owner_read`，成员发起相似度检索
- **THEN** 结果中不出现 owner 为他人的文档

#### Scenario: 先过滤再取 top_k
- **WHEN** 集合启用 `owner_read`，他人文档与查询向量更相似，成员发起 `top_k=5` 检索且本人有 8 条文档
- **THEN** 返回本人最相似的 5 条，而不是「全局前 5 条中过滤后剩余的条数」

#### Scenario: SQLite 仅存储不检索
- **WHEN** 本地用户库引擎为 `sqlite`，客户端向 `vector` 字段写入合法向量后发起相似度检索
- **THEN** 向量写入成功；检索请求返回 `engine_capability_unsupported`（或同等明确错误），不返回检索结果

### Requirement: 外部 SQL 数据源上的 SQL 与本地集合 / KV

项目 SHALL 能在本地用户数据库（`duckdb | sqlite` 单文件库）之外挂接外部 SQL 数据源（`postgres | mysql`）。对外部 SQL 数据源的 SQL 查询与执行 SHALL 经独立的数据源路径寻址（不复用本地库的查询路径），在项目权限与方言专属 sqlguard 约束下可用；对 Postgres / MySQL，守卫 MUST 拒绝文件读写与外联类函数与语句（如 `COPY ... PROGRAM`、`dblink`、`INTO OUTFILE`、`LOAD_FILE`），数据源 `read_only` 时连接层 MUST 使用只读事务。集合文档 API 与项目 KV API SHALL 继续由本地用户数据库提供；挂接外部 SQL 数据源后这些 API MUST 保持可用，MUST NOT 因已挂接外部 SQL 数据源而返回 `engine_capability_unsupported`。

#### Scenario: 外部 SQL 数据源执行 SQL
- **WHEN** 项目已挂接外部 SQL 数据源，成员在权限允许下对该外部数据源执行只读 SQL
- **THEN** 请求经 sqlguard 后发往该外部连接并返回结果或远端错误

#### Scenario: 挂接外部数据源后集合与 KV 仍可用
- **WHEN** 项目已挂接 postgres 或 mysql 外部 SQL 数据源，成员调用集合文档列表或项目 KV
- **THEN** 请求由本地用户数据库按既有行为处理并返回，不返回 `engine_capability_unsupported`
