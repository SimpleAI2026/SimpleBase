# add-project-oauth2-provider

参考 PocketBase OAuth2 provider，为每个项目自带项目级 OAuth2 登录 API（P0 内置 Google），登录后签发 SimpleBase 终端用户会话，并让该会话在集合文档 API 上按行级规则读写本人的行；封装进 gosdk / jssdk；控制台「API 预览」展示 OAuth2 接口，「用户管理」提供 OAuth2 provider 管理与终端用户 / OAuth 身份查看。

## 产物

| 文件 | 说明 |
| --- | --- |
| `proposal.md` | 动机、变更范围、能力清单、影响 |
| `design.md` | PocketBase 对照、API 设计、登录流程、Decisions、数据模型、风险 |
| `tasks.md` | 7 组可独立验收任务 |
| `specs/identity-access/spec.md` | 项目自带 OAuth2、provider 配置与 secret、登录方式 / 发起 / 回调 / 兑换、身份关联、会话、集合文档受控入口、管理接口 |
| `specs/data-service/spec.md` | 终端用户访问集合文档的行级约束、`enduser:<id>` 归属、SQL 通道拒绝终端用户 |
| `specs/console-ui/spec.md` | API 预览 OAuth2 示例、用户管理 OAuth2 登录页签、终端用户页签 |
| `specs/dev-experience/spec.md` | gosdk / jssdk 终端用户 OAuth2 封装与会话 |

## 注意

- 只写规范，未改业务代码、SDK、`go.mod`，未提交。
- 不改既有公开路径与错误信封；OAuth2 路由全部为新增路径。
- provider client secret 只存服务端；浏览器 JS 直写后端使用终端用户会话 token。
