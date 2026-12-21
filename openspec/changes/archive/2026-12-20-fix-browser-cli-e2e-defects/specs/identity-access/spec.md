# Spec Delta

## ADDED Requirements

### Requirement: 平台账号用户名格式

创建平台账号时，用户名在去除首尾空白并转为小写后 MUST 满足：以字母或数字开头，其后只含字母、数字、`_`、`.`、`-`，总长 1 至 64 个字符。不满足时 MUST 返回 400 与错误码 `invalid_username`，且 MUST NOT 创建账号。该约束只作用于新建，MUST NOT 影响既有账号的登录、查询、编辑与禁用。控制台创建表单 SHALL 在提交前给出同口径的即时提示，后端仍独立校验。

#### Scenario: 含空格与标点的用户名
- **WHEN** 管理员创建用户名为 `bad name!` 的账号
- **THEN** 返回 400，`code` 为 `invalid_username`，用户列表中不出现该账号

#### Scenario: 合法用户名
- **WHEN** 管理员创建用户名为 `Alice_01` 的账号
- **THEN** 创建成功，用户名按小写 `alice_01` 保存

#### Scenario: 过长或空用户名
- **WHEN** 用户名为空白、或超过 64 个字符
- **THEN** 返回 400，`code` 为 `invalid_username`

#### Scenario: 既有账号不受影响
- **WHEN** 此前已创建、用户名含不再合法字符的账号登录或被编辑
- **THEN** 行为与本约束生效前一致
