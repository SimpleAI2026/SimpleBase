# Spec Delta

## ADDED Requirements

### Requirement: 备份未启用的稳定错误

备份未启用（`backup.enabled=false` 或装配条件不满足）时，`/v1/projects/:projectID/backups` 下的全部接口（列举、创建、下载、删除、恢复）MUST 仍然挂载并统一返回 503 与错误码 `backup_disabled`，错误信封保持不变；MUST NOT 以路由缺失的裸 404 作答。这些接口 MUST 先经项目管理员鉴权，无权限调用方 SHALL 得到 403 而不是暴露能力开关状态。备份已启用时行为不变。

#### Scenario: 未启用时列举备份
- **WHEN** 实例备份未启用，项目管理员请求 `GET /v1/projects/:projectID/backups`
- **THEN** 返回 503，错误码为 `backup_disabled`，信封含 `request_id`

#### Scenario: 未启用时写操作
- **WHEN** 实例备份未启用，项目管理员请求 `POST /v1/projects/:projectID/backups`
- **THEN** 同样返回 503 `backup_disabled`，不创建任何备份记录

#### Scenario: 非管理员调用
- **WHEN** 实例备份未启用，无项目管理员权限的调用方请求任一备份接口
- **THEN** 返回 403，不泄露备份是否启用

#### Scenario: 已启用时不变
- **WHEN** 实例备份已启用
- **THEN** 备份接口行为、状态码与响应与变更前一致
