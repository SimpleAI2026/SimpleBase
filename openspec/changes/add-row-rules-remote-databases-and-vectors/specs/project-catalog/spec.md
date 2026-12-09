# Spec Delta

## MODIFIED Requirements

### Requirement: 单项目单库

每个项目 SHALL 只有一个用户数据库；再次创建数据库 MUST 返回 `database_already_exists`。数据库状态机 SHALL 只包含创建中、就绪、降级、删除中与已删除，不向调用方暴露打开/关闭状态。「单项目单库」仍指一个本地用户数据库文件，用户数据库引擎仍为 `duckdb` 或 `sqlite`。项目 MAY 在该本地用户数据库之外挂接外部 SQL 数据源（`postgres` 或 `mysql`）；外部 SQL 数据源是附加数据源，不是第二个项目用户库，本地用户数据库与外部 SQL 数据源可以并存。

#### Scenario: 重复建库
- **WHEN** 项目已存在用户数据库时再次调用创建
- **THEN** 返回 `database_already_exists`，不创建第二个文件

#### Scenario: 降级
- **WHEN** 数据库进入降级状态
- **THEN** 状态保持降级并可用于诊断，不自动回退为就绪或删除

#### Scenario: 本地用户库与外部 SQL 数据源并存
- **WHEN** 项目已有本地用户数据库（`duckdb` 或 `sqlite`），并挂接 `postgres` 或 `mysql` 外部 SQL 数据源并提供合法连接配置
- **THEN** 本地用户数据库及其引擎保持不变，目录把外部 SQL 数据源记录为附加数据源，不返回 `database_already_exists`，也不替换本地引擎

## ADDED Requirements

### Requirement: 外部 SQL 数据源连接配置与凭据

挂接或更新外部 SQL 数据源（`postgres` / `mysql`）时，请求 MUST 提供主机、端口、数据库名、用户名，以及密钥凭据（一次性写入凭据存储或 `credential_ref`）。本地用户数据库与外部 SQL 数据源 SHALL 统一由 `godatabase` 接入。系统 MUST NOT 在 API 响应、审计正文或普通日志中返回密码或完整 DSN。连接探测失败时 MUST 将外部 SQL 数据源标记为降级或拒绝挂接，不得标记为就绪。挂接前 MUST 对主机解析结果做出网校验：回环、链路本地、云元数据与内网私有地址默认 MUST 被拒绝，除非实例配置显式白名单。连接与语句 MUST 有超时，结果 MUST 有行数 / 字节上限。外部数据源默认只读（`read_only=true`）。挂接外部 SQL 数据源 MUST NOT 改变项目本地用户数据库的引擎。

#### Scenario: 挂接指向内网或元数据地址
- **WHEN** 挂接请求的主机解析为回环、链路本地、云元数据或内网私有地址，且实例未配置白名单
- **THEN** 请求被拒绝，不发起连接，不写入目录项

#### Scenario: 挂接时缺少密钥
- **WHEN** 挂接外部 SQL 数据源的请求未提供密码或 `credential_ref`
- **THEN** 请求被拒绝，不写入就绪状态的外部数据源目录项

#### Scenario: 读取外部 SQL 数据源详情
- **WHEN** 客户端获取外部 SQL 数据源详情
- **THEN** 响应可包含数据源类型（postgres / mysql）、主机、端口、数据库名与用户名，但不包含密码明文或完整 DSN

#### Scenario: 挂接前探测并列举数据库
- **WHEN** 项目管理员提供数据源类型、主机、端口、用户名与凭据并发起挂接前探测，数据库名留空
- **THEN** 系统经既有出网校验和连接超时探测远端服务，返回该账号可访问的数据库名列表，不写入外部数据源目录项或新凭据，响应不包含密码或完整 DSN

### Requirement: 本地用户库与外部 SQL 数据源的能力分工

目录 MUST 能区分项目的本地用户数据库与附加的外部 SQL 数据源。集合文档、项目 KV、单文件 S3 快照同步与基于文件的备份恢复 SHALL 继续由本地用户数据库（`duckdb | sqlite`）提供；挂接外部 SQL 数据源后这些能力 MUST 保持可用，MUST NOT 因已挂接外部 SQL 数据源而对它们返回 `engine_capability_unsupported`。外部 SQL 数据源 SHALL 用于 SQL 查询与执行（经 sqlguard），不承载集合文档、项目 KV 或单文件快照；单文件快照仍只针对本地单文件库。

#### Scenario: 挂接外部数据源后本地快照不变
- **WHEN** 项目已挂接外部 SQL 数据源，系统对本地用户数据库执行单文件 S3 快照同步
- **THEN** 快照仍针对本地单文件库执行，行为与未挂接时一致

#### Scenario: 本地库能力不变
- **WHEN** 项目挂接或移除外部 SQL 数据源
- **THEN** 本地用户库的集合、KV 与既有快照行为与变更前一致
