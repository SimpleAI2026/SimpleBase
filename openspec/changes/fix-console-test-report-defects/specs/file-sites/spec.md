# Spec Delta

## MODIFIED Requirements

### Requirement: 站点文件夹上传

控制台 SHALL 支持一次选择整个目录上传，按相对路径保留目录结构创建对象。每个文件 MUST 沿用单文件大小上限与 Content-Type 嗅探规则；任一文件失败 MUST 报告文件名与原因，已成功文件不回滚但需在结果中列出。

#### Scenario: 上传站点目录

- **WHEN** 用户选择包含 `index.html` 与 `assets/app.js` 的目录
- **THEN** 两个对象按相对路径写入，站点可直接访问

#### Scenario: 单个文件超限

- **WHEN** 目录中某个文件超过上限
- **THEN** 该文件被拒绝，其余文件继续上传，结果列出失败文件名、实际大小与允许上限

#### Scenario: 单个文件请求失败

- **WHEN** 目录中某个文件因键校验或服务端请求失败而未上传
- **THEN** 其余文件继续上传，结果列出失败文件名与对应校验或请求错误原因
