# Spec Delta

## ADDED Requirements

### Requirement: SDK 一致性用例与测试门槛

两个 SDK SHALL 由同一份共享契约用例驱动协议断言：用例 MUST 声明方法、HTTP 动词、含项目与数据库占位符的路径、查询参数与期望响应，且 MUST 由 Go 与 TypeScript 两侧测试分别读取并通过同一 `id` 登记对应调用。任一侧新增或修改方法而未在共享契约中登记、或契约用例未在某一侧登记调用，对应测试 MUST 失败。

两侧 MUST 至少为每个公开方法提供一条成功路径与一条错误路径的测试；涉及流式上传/下载的方法 MUST 断言实际发送或接收的字节。`packages/go-sdk` 语句覆盖率 MUST ≥ 90%。

日志查询的 `from` / `to` 时间参数 SHALL 使用 UTC RFC3339 毫秒格式（`YYYY-MM-DDTHH:mm:ss.sssZ`），与 JavaScript `Date.toISOString()` 及共享契约中的字面量一致；Agent 经 CLI/SDK 访问日志时 MUST 保持同一形状。

#### Scenario: 路径编码漂移
- **WHEN** 某一侧把项目或数据库标识改为未转义拼接
- **THEN** 共享契约用例在两侧同时失败，错误信息指出实际路径与期望路径

#### Scenario: 新增方法未登记
- **WHEN** 在任一 SDK 新增一个公开方法但没有加入共享契约
- **THEN** 该侧一致性测试失败，提示缺少契约条目

#### Scenario: 契约有无调用
- **WHEN** 共享契约中存在某条用例，但某一侧未登记对应调用
- **THEN** 该侧测试以 `no invocation registered for <id>` 失败

#### Scenario: 流式读写
- **WHEN** 测试覆盖集合导入导出或对象上传
- **THEN** 断言实际请求体的 content type 与字节内容、或断言导出流被完整写出到调用方 Writer

## MODIFIED Requirements

### Requirement: SDK 错误与安全提示

TypeScript / Go SDK MUST 将 HTTP 错误映射为包含 `status`、`code`、`requestId` 与可选 `details` 的统一错误对象。浏览器环境使用 API Key 时 MUST 提示「该 Key 拥有其全部权限」，且 SDK MUST NOT 假定存在行级权限隔离。

两个 SDK MUST 覆盖相同的项目级能力集合：数据库与 Schema、SQL、集合文档与集合 Schema、对象存储与站点、云沙盒、云函数与版本、定时任务、事件触发器、项目日志、备份、迁移状态、KV 以及项目/Key/用户管理，MUST NOT 要求调用方手写原始 HTTP 才能触达其中某一类。除显式原始请求逃生口外，公开方法 SHALL 返回具名类型。

#### Scenario: 捕获 SDK 错误
- **WHEN** 调用失败且服务端返回 `invalid_request`
- **THEN** 抛出的错误对象包含 status、code、requestId，调用方可按 code 分支

#### Scenario: 浏览器直连
- **WHEN** 应用在浏览器中携带 API Key 调用 SDK
- **THEN** 文档与类型注释提示 Key 权限范围，不宣称前端沙箱隔离

#### Scenario: 能力面一致
- **WHEN** 某项目级能力被一个 SDK 封装
- **THEN** 另一个 SDK 也提供对应方法，双方路径、参数与错误语义一致

#### Scenario: 返回原始 JSON
- **WHEN** 调用方需要自行解析响应原始字节
- **THEN** 只能通过显式的原始请求或 `Raw` 方法获得，常规业务方法返回具名类型
