# Spec Delta

## ADDED Requirements

### Requirement: 集合行级规则编辑

控制台集合设置 SHALL 展示并编辑既有 owner 模式与 `owner_field`，并允许项目管理员按操作（list / view / create / update / delete）选填表达式。保存失败时 MUST 展示服务端校验错误。界面 MUST 明确提示：行级规则只作用于集合文档 API，SQL / KV 不受约束。

#### Scenario: 保存 owner 模式
- **WHEN** 项目管理员在集合设置中选择 `owner_write` 并保存
- **THEN** 控制台展示保存成功，随后文档列表仅显示本人数据（非管理员）

#### Scenario: 保存非法表达式
- **WHEN** 管理员提交无法通过校验的 list 表达式
- **THEN** 控制台展示错误且不假装已保存

### Requirement: owner 模式等价表达式只读预览

控制台集合设置 SHALL 为项目管理员提供「把 owner 模式翻译成表达式」的只读预览：当集合 owner 模式为 `owner_write` 时，展示与之等价的按操作（list / view / create / update / delete）表达式；当模式为 `owner_read` 时，预览 SHALL 同样按操作展示其等价表达式。预览中使用的绑定 MUST 限于 P0 精简集（`@request.auth.id`、`@request.auth.role` 与文档字段比较，`owner_field` 取集合配置值）。预览 MUST 只读：管理员 MUST NOT 能在预览中编辑表达式并回写保存。查看预览 MUST NOT 改变已保存的 owner 模式或已保存的操作表达式。

#### Scenario: 预览 owner_write
- **WHEN** 集合 owner 模式为 `owner_write` 且 `owner_field=owner_id`，项目管理员打开等价表达式预览
- **THEN** 预览只读展示 list、view、create、update、delete 对应的 `owner_id = @request.auth.id`

#### Scenario: 预览 owner_read
- **WHEN** 集合 owner 模式为 `owner_read`，项目管理员打开等价表达式预览
- **THEN** 预览只读展示 list、view 对应的 `<owner_field> = @request.auth.id`，并标明 create、update、delete 不附加行级限制（写仍按项目权限）

#### Scenario: 预览不回写
- **WHEN** 管理员查看只读预览后离开集合设置
- **THEN** 预览不提供保存或回写操作，已保存的 owner 模式与操作表达式保持不变

### Requirement: 外部 SQL 数据源挂接入口

控制台 SHALL 在本地用户数据库引擎（`duckdb | sqlite`）之外，提供挂接外部 SQL 数据源（`postgres | mysql`）的入口与表单。创建数据库流程 MUST 保持既有本地引擎选择与单文件说明，MUST NOT 把 `postgres` / `mysql` 做成替换本地引擎的单选。外部数据源表单 MUST 收集连接字段与密钥，且 MUST NOT 回显密码或完整 DSN。表单 SHALL 将用户名字段放在数据库字段之前；数据库字段 SHALL 使用下拉选择，在探测成功后展示远端数据库选项。底栏 SHALL 在取消与确定之外提供探测按钮，探测期间展示进行中状态，探测失败时展示错误且不保存数据源。挂接成功后，控制台 SHALL 标识已挂接的外部 SQL 数据源（用于 SQL 查询 / 执行），并 MUST NOT 禁用或隐藏本地集合与 KV 入口。

#### Scenario: 挂接 Postgres 外部数据源
- **WHEN** 用户在外部 SQL 数据源入口选择 Postgres 并填入连接信息
- **THEN** 提交成功后，控制台标识该项目已挂接 Postgres 外部 SQL 数据源，本地用户库及其集合、KV 入口保持可用

#### Scenario: 探测后选择数据库
- **WHEN** 用户填写主机、端口、用户名与凭据，点击底栏「探测」且远端连接成功
- **THEN** 表单展示成功反馈，数据库下拉列出远端数据库供选择；用户名位于数据库字段左侧，探测不新增已挂接数据源

#### Scenario: 探测失败
- **WHEN** 用户点击「探测」但连接或凭据校验失败
- **THEN** 弹窗保持打开并展示错误，数据库下拉不展示伪造选项，也不保存数据源

#### Scenario: 建库仍只选本地引擎
- **WHEN** 用户打开创建数据库流程
- **THEN** 用户数据库引擎选项仍为 `duckdb` 与 `sqlite`，Postgres / MySQL 不作为替换本地引擎的选项出现

#### Scenario: 外部数据源详情不回显密钥
- **WHEN** 用户查看已挂接外部 SQL 数据源的详情
- **THEN** 控制台展示数据源类型、主机、端口、数据库名与用户名，不展示密码或完整 DSN

### Requirement: 向量字段与检索入口

集合 schema 编辑 SHALL 支持添加 `vector` 类型字段并填写维度。文档浏览或集合工具 SHALL 在存在向量字段时提供相似度检索入口（度量至少 cosine）。维度错误与引擎不支持检索时 MUST 展示服务端错误文案。当本地用户库引擎为 SQLite 时，控制台 SHALL 允许配置与写入 `vector` 字段，但 MUST 对相似度检索展示明确的不支持说明（对应服务端 `engine_capability_unsupported` 或同等错误）；相似度检索 P0 只保证 DuckDB。

#### Scenario: 添加向量字段
- **WHEN** 用户为集合添加 `vector` 字段并设置维度后保存
- **THEN** schema 展示该字段，后续写入受维度校验约束

#### Scenario: 发起检索
- **WHEN** 用户在 DuckDB 项目的集合检索入口提交合法查询向量
- **THEN** 控制台展示按相似度排序的结果列表或明确错误

#### Scenario: SQLite 项目检索不支持
- **WHEN** 用户在 SQLite 项目中对含 `vector` 字段的集合发起相似度检索
- **THEN** 控制台展示「SQLite 仅存储向量，相似度检索不支持」一类的明确错误文案，不展示检索结果
