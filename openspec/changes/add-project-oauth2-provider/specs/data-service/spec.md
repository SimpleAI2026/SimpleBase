# Spec Delta

## ADDED Requirements

### Requirement: 终端用户访问集合文档的行级约束

终端用户主体通过集合文档 API 访问集合时，被访问操作的生效规则 MUST 带 owner 限制：读要求 `owner_read` / `owner_write`，写要求 `owner_write`；或该操作声明了引用 `@request.auth.id` 的行级表达式（若在途变更 `add-row-rules-remote-databases-and-vectors` 已落地）。集合规则为 `off` 且无此类表达式时，终端用户的读写 MUST 返回 403 `enduser_row_rule_required`。仅含不引用主体的表达式（如 `status = "published"`）不构成 owner 限制。满足条件时，服务端 SHALL 按既有行级规则过滤与校验，终端用户只能读写归属为自己的文档。终端用户更新或补丁 MUST NOT 修改 owner 字段。

#### Scenario: 规则关闭的集合
- **WHEN** 终端用户列出规则为 `off` 的集合文档
- **THEN** 返回 403 `enduser_row_rule_required`，不返回任何文档

#### Scenario: owner_read 集合的写入
- **WHEN** 终端用户在 `owner_read` 集合中创建文档
- **THEN** 返回 403 `enduser_row_rule_required`；读取列表仍只返回本人文档

#### Scenario: 修改 owner 字段
- **WHEN** 终端用户在 `owner_write` 集合中更新自己的文档，并把 owner 字段改为其他值
- **THEN** 返回 403 `forbidden_row`，文档不变

#### Scenario: 读取他人文档
- **WHEN** 终端用户按 id 读取归属其他主体的文档
- **THEN** 返回 403 `forbidden_row`，不返回文档内容

### Requirement: 终端用户的行归属标识

终端用户主体在集合文档中的行归属值 SHALL 为 `enduser:<终端用户 id>`，与项目用户 `user:<id>`、API Key `key:<id>` 处于不同的前缀域。创建文档时服务端 MUST 写入该归属值，客户端提交的归属字段 MUST 被覆盖。终端用户 MUST NOT 通过任何方式取得项目用户或 API Key 的归属值。

#### Scenario: 创建时写入终端用户归属
- **WHEN** 终端用户在 `owner_write` 集合中创建文档，请求体把归属字段写成 `user:1`
- **THEN** 文档保存成功，归属字段为该终端用户的 `enduser:<id>`

### Requirement: SQL 通道拒绝终端用户

SQL 查询与执行接口 MUST 拒绝终端用户 token，返回 401。系统 MUST NOT 因为引入 OAuth2 终端用户登录而为终端用户开放 SQL 通道，也 MUST NOT 改变「行级规则不适用于 SQL 通道」的既有边界。文档 SHALL 说明终端用户只能经集合文档 API 访问数据。

#### Scenario: 终端用户执行 SQL
- **WHEN** 终端用户带会话 token 调用 `POST /v1/projects/:projectID/databases/:databaseID/query`
- **THEN** 返回 401，不执行 SQL
