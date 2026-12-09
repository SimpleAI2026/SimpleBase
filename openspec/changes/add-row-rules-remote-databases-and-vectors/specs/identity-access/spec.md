# Spec Delta

## MODIFIED Requirements

### Requirement: 集合行级访问规则

项目 SHALL 能为每个集合声明行级访问规则：`owner_field`（默认 `owner_id`）与模式 `off`、`owner_read`、`owner_write`。`owner_read` 只限制读，`owner_write` 同时限制读写。规则默认 `off`，存量项目行为不变。规则变更 MUST 由项目管理员发起并写审计（只记规则摘要）。

在 owner 模式之外，集合 SHALL 能按操作声明可选表达式规则：`list`、`view`、`create`、`update`、`delete`。表达式 MUST 使用与集合过滤语言同构的受限子集，其可用绑定遵循下文「行级表达式的主体绑定」（P0 精简集）。某操作未声明表达式时，SHALL 回退到该集合的 owner 模式（若启用）或项目权限（`mode=off`）。表达式规则 MUST NOT 改变「默认 off、存量兼容」的承诺，也 MUST NOT 采用「缺省仅超管可访问」的隐式拒绝。

#### Scenario: 关闭规则
- **WHEN** 集合规则为 `off` 且未声明任何操作表达式
- **THEN** 项目成员按原有项目权限读写，不注入 owner 或表达式过滤

#### Scenario: 修改规则
- **WHEN** 项目管理员把规则从 `off` 改为 `owner_read`
- **THEN** 规则持久化成功并写审计，后续读请求按 owner 过滤

#### Scenario: 为 list 声明表达式
- **WHEN** 项目管理员为集合设置 `list` 表达式为 `status = "published" || owner_id = @request.auth.id`
- **THEN** 规则持久化成功并写审计；后续列表请求按该表达式过滤，分页总数基于过滤后集合

#### Scenario: 操作未声明表达式时回退 owner
- **WHEN** 集合 `mode=owner_write` 且未设置 `update` 表达式，普通成员更新自己的文档
- **THEN** 仍按 owner 校验放行；更新他人文档返回 403 `forbidden_row`

#### Scenario: 非法表达式被拒绝
- **WHEN** 项目管理员提交无法解析或引用未允许绑定的表达式
- **THEN** 请求被拒绝，规则不落库，返回可识别的规则校验错误

#### Scenario: P0 范围外的绑定被拒绝
- **WHEN** 项目管理员提交引用 `@collection` 跨集合子查询或 `@request.body` 字段的表达式
- **THEN** 请求被拒绝，规则不落库，返回可识别的规则校验错误

## ADDED Requirements

### Requirement: 行级表达式的主体绑定

集合行级表达式求值时，系统 MUST 注入当前请求主体的只读绑定：`@request.auth.id` 为该主体稳定标识，`@request.auth.role` 为其角色枚举。客户端 MUST NOT 通过请求体覆盖这些绑定。行级表达式的 P0 为精简集：可用绑定只有 `@request.auth.id`、`@request.auth.role` 与文档字段比较；P0 MUST NOT 支持 `@collection` 跨集合子查询，也 MUST NOT 支持完整的 `@request.body`，引用这些绑定的表达式 MUST 被拒绝。无认证或无法解析主体时，启用了表达式或 owner 限制的操作 MUST fail-closed。

#### Scenario: 表达式引用当前用户
- **WHEN** 普通成员调用列表，集合 `list` 表达式为 `owner_id = @request.auth.id`
- **THEN** 只返回 owner 等于该成员标识的文档

#### Scenario: 伪造主体被忽略
- **WHEN** 客户端在请求体或查询参数中携带自定义 `@request.auth.id`
- **THEN** 求值仍使用服务端认证得到的主体，不采用客户端伪造值

#### Scenario: 匿名访问受保护集合
- **WHEN** 未认证请求访问启用了表达式或 owner 限制的集合文档接口
- **THEN** 返回 401/403，不返回任何文档行
