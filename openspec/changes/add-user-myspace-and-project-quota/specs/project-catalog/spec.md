# Spec Delta

## ADDED Requirements

### Requirement: 个人 myspace 项目身份

每个控制台用户 SHALL 最多拥有一个持久化标识为个人项目的 `myspace`。其显示名 MUST 为 `myspace`，项目 ID MUST 由系统生成，个人身份 MUST 由个人项目标识与用户归属共同确定，不得仅凭项目名称判断。

#### Scenario: 不同用户的个人项目
- **WHEN** 两个用户分别获得系统自动创建的个人项目
- **THEN** 两个项目均显示为 `myspace`，但项目 ID 不同且分别归属对应用户

#### Scenario: 已有同名普通项目
- **WHEN** 系统中已经存在一个没有个人项目标识的 `myspace` 普通项目
- **THEN** 该项目保持原有归属、数据和可删除语义，系统仍可为其他用户创建各自的个人 `myspace`

#### Scenario: 手工创建保留名称
- **WHEN** 调用方通过普通项目创建入口提交名称 `myspace`
- **THEN** 返回 400 `invalid_project_name`，不创建带有个人项目标识的项目

### Requirement: 个人项目类型可见

项目读取响应 SHALL 通过布尔字段 `personal` 标识个人 `myspace`；个人项目返回 `personal=true`，其他项目返回 `personal=false`。客户端 MUST 使用该字段而非名称识别个人项目。

#### Scenario: 读取混合项目列表
- **WHEN** 项目列表同时包含个人 `myspace`、已有同名普通项目和其他普通项目
- **THEN** 只有系统自动创建的个人项目返回 `personal=true`，各项目仍可通过唯一 ID 区分

### Requirement: myspace 项目删除保护

任何项目删除入口 MUST 拒绝删除带有个人项目标识的 `myspace`，返回 403 `myspace_protected`。该保护 SHALL 只作用于项目本身，不得改变项目内数据库和数据资源既有的权限与删除规则。

#### Scenario: 删除个人项目
- **WHEN** 项目所有者、超级管理员或其他调用方请求删除个人 `myspace`
- **THEN** 返回 403 `myspace_protected`，项目及其全部资源保持不变

#### Scenario: 操作个人项目内资源
- **WHEN** 用户按既有角色权限操作个人 `myspace` 内的数据库或数据资源
- **THEN** 按普通项目的既有规则处理，不因个人项目标识额外放宽或收紧权限

### Requirement: 普通用户项目数量配额

每个 `user` 角色用户 SHALL 最多拥有 2 个非个人项目；个人 `myspace`、系统项目和其他用户拥有的项目 MUST NOT 计入该用户配额。达到或超过 2 个时，新建 MUST 返回 403 `project_quota_exceeded`，且不得产生新项目。

#### Scenario: 配额内创建
- **WHEN** 普通用户当前拥有 0 或 1 个非个人项目并创建项目
- **THEN** 创建成功，项目归属当前用户，创建后的非个人项目数不超过 2

#### Scenario: 达到配额后创建
- **WHEN** 普通用户已经拥有 2 个非个人项目并再次创建
- **THEN** 返回 403 `project_quota_exceeded`，既有项目不变且新项目不存在

#### Scenario: 存量项目超过配额
- **WHEN** 普通用户在变更生效前已经拥有超过 2 个非个人项目
- **THEN** 全部存量项目保持可用，不自动删除；该用户只有在非个人项目数降至少于 2 个后才能新建

### Requirement: 配额按最终所有者计算

登录用户创建的项目 MUST 归属当前用户；超级管理员指定其他用户为项目所有者时，MUST 按最终所有者的角色和当前项目数执行配额。超级管理员为自己创建项目不受普通用户配额限制，只读管理员的既有全局只读规则不得改变。

#### Scenario: 超级管理员代普通用户创建
- **WHEN** 超级管理员为已经拥有 2 个非个人项目的普通用户代建项目
- **THEN** 返回 403 `project_quota_exceeded`，不得通过指定所有者绕过该用户的配额

#### Scenario: 超级管理员为自己创建
- **WHEN** 超级管理员为自己创建第 3 个或更多非个人项目
- **THEN** 按既有项目管理权限正常创建，不应用普通用户的数量上限

#### Scenario: 只读管理员获得个人项目
- **WHEN** 只读管理员获得系统自动创建的个人 `myspace`
- **THEN** 其项目访问仍遵循全局只读权限，不能因此创建普通项目或执行既有规则禁止的写操作

### Requirement: 项目创建配额的并发一致性

同一普通用户的并发创建请求 MUST 串行化配额检查与项目归属写入，或通过等效机制保证原子性；任何并发结果都不得使该用户拥有超过 2 个非个人项目。

#### Scenario: 并发竞争最后一个配额
- **WHEN** 普通用户已有 1 个非个人项目，同时发起 2 个创建请求
- **THEN** 最多一个请求成功，最终该用户只有 2 个非个人项目，另一个请求返回 `project_quota_exceeded`

### Requirement: 无归属 API Key 项目兼容

无登录用户身份的 API Key 创建项目 SHALL 保持既有行为，不占用任何普通用户的个人配额；此类项目 MUST 保持无用户归属，不得被隐式分配给任意用户。

#### Scenario: API Key 创建项目
- **WHEN** 持有项目管理权限但不携带登录用户身份的 API Key 创建项目
- **THEN** 按既有规则处理，项目没有用户所有者，也不改变任何普通用户的已用配额
