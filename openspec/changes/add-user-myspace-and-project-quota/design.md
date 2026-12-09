# Design

## Context

当前 `catalog.Service.CreateProject` 只写入 `sys_projects`，HTTP handler 随后调用 `auth.UserService.AssignProjectOwner`；项目名在租户内按应用层查重，项目 ID 为 8 位随机标识。登录由 `auth.SessionService.Login` 完成凭据校验和令牌签发，且 `auth` 不能反向依赖 `catalog`。只读管理员没有项目创建和业务写权限。现有 API Key 的 `Principal` 不携带用户 ID，项目创建后可以没有所有者。

本设计遵循 `proposal.md` 与三份 delta spec，保持现有路由、令牌格式、角色权限和 API Key 数据模型不变。

## Goals / Non-Goals

**Goals:**

- 在正式会话签发前完成可重试、幂等的个人项目供给。
- 使个人标识、项目及所有者可靠一致，并在并发登录和并发创建下维持唯一性与配额。
- 兼容已有同名普通项目和无归属 API Key 项目，不做数据重写。
- 让所有控制台建项目入口共享同一份配额状态。

**Non-Goals:**

- 不新增项目删除公开接口；当前没有该路由，本次只建立领域删除保护与前端契约。
- 不开放只读管理员写权限，不改变项目内数据库删除规则。
- 不为 API Key 增加签发者字段，也不把无归属项目纳入个人配额。
- 不自动选择或重命名项目，不迁移、删除存量超限项目。
- 不新增配置项或第三方依赖。

## Decisions

### 1. 用独立元数据表标识个人项目

在系统库 bootstrap 的最终态 schema 中新增 `sys_personal_projects(user_id, project_id, created_at)`，不修改 `sys_projects` 表结构。`catalog.Project` 增加运行期 `Personal bool`，仓储通过个人元数据表与项目表的关联填充；项目列表和详情响应统一输出 `personal`。

个人项目创建在事务中同时写入 `sys_projects`、`sys_project_owners` 和 `sys_personal_projects`。同一事务使供给失败不产生需要补偿的半归属项目；唯一性由用户级串行锁与事务内重查保证，符合当前系统库“应用层检查、单写实例”的既有约定。

备选方案是在 `sys_projects` 增加类型列，但这要求修改存量表；只凭 `name=myspace` 判断又会误伤已有普通项目，均不采用。

### 2. 个人供给走独立内部领域方法，不复用普通创建权限

`catalog.Service` 提供仅内部调用的 `EnsurePersonalProject`，输入为控制台用户及租户，不使用普通 `CreateProject` 的管理员写权限校验。该方法固定名称 `myspace`、自动生成项目 ID、绕过普通项目的租户内名称查重，并以用户级锁保证同一用户的并发登录只产生一个个人项目。

普通 `CreateProject` 仍执行原有权限和名称查重，并额外拒绝手工创建名称 `myspace`。个人供给方法不作为公开 HTTP 能力暴露，因此只读管理员可以获得个人项目，但既有 `CanWrite` 和项目管理权限不变。

### 3. 登录供给通过 auth 定义的窄回调注入

`auth.SessionService` 定义不依赖 catalog 的登录供给回调/窄接口。`Login` 在凭据校验和初始密码检查之后、会话落库与 JWT 签发之前调用；`IssueAfterPasswordChange` 在初始改密完成后、正式会话签发之前调用。`Refresh` 继续直接走既有签发流程，不执行补建。

`internal/app` 在装配阶段把 catalog 的个人供给能力适配并注入 SessionService，同时补充默认租户；不在 router 构造期回填依赖。供给成功后触发既有 `ProjectsChanged` 身份缓存失效，再签发令牌。供给失败直接终止登录，不创建会话；若个人项目已经提交而令牌签发失败，下次登录幂等复用。

备选方案是在 HTTP handler 中先调用现有 Login 再补建，但令牌已经签发，失败时需要撤销会话且语义不完整；在 auth 中直接调用 catalog 则会破坏依赖方向，均不采用。

### 4. 项目创建与最终所有者作为一个写入单元

把 `OwnerUserID` 纳入 `catalog.CreateProjectInput`，由领域服务确定最终所有者：登录用户默认是自己，仅超级管理员可指定其他用户；API Key 没有用户 ID 时继续走无归属旧路径。catalog 经消费方窄接口读取最终所有者，校验其存在和角色，不再由 handler 在项目创建后补写归属。

有所有者的创建使用仓储事务写入 `sys_projects` 与 `sys_project_owners`。对最终所有者为 `user` 的请求，按用户 ID 获取项目创建锁，在锁内重新统计非个人项目并在同一事务完成写入；个人表左关联为空的项目计为普通项目。超级管理员、只读管理员及无归属 Key 路径不应用该数量检查。提交后沿用 `Users.ProjectsChanged()` 使项目权限立即刷新。

备选方案是保留 handler 的“先建项目、后写归属”，但配额检查与归属无法形成一致边界，归属失败还会留下不可计数的项目，因此不采用。

### 5. 错误与删除保护在领域层定义

在 catalog 增加 `ErrProjectQuotaExceeded` 与 `ErrMyspaceProtected`，分别由统一错误出口映射为 403 `project_quota_exceeded` 和 403 `myspace_protected`。保留名继续复用 `invalid_project_name`。不增加裸错误或直接写 HTTP 状态的领域分支。

当前没有项目删除路由，不为了验证保护而新增路由；在 catalog 提供统一的项目可删除性校验，后续删除能力必须调用。数据库删除仍只按系统库等既有规则判断，不把个人项目当作系统项目。

### 6. 控制台共享派生配额，不增加新接口

在项目 wire/contract 转换中增加 `personal`。普通用户的项目列表本来就只包含其拥有项目，因此控制台以 `personal=false` 的项目数计算 `used/2`，无需新增配额 API。项目 store 或共享 composable 提供统一的 `used`、`remaining`、`quotaExceeded` 与最终创建可用性，项目切换器、新建弹窗和首页提示词流程共同消费。

服务端返回 `project_quota_exceeded` 时，显示中英文对应文案并重新加载项目列表。个人项目只增加标识，不自动切换当前项目；删除项目入口按 `personal` 隐藏，后端保护仍是权威。

## Risks / Trade-offs

- [登录链路新增同步系统库写入，故障会阻止新会话签发] → 用事务保证可重试，保持已有个人项目的登录只读校验；补充供给失败不签发 token 的测试。
- [初始改密已完成后若供给失败，用户仍未获得 token] → 旧会话已按既有流程吊销，用户可用新密码重新登录并幂等重试；不伪造改密失败。
- [同名个人项目在管理员的全量列表中不易区分] → 保留项目 ID 副行和个人标识，不以名称作为选择键或权限依据。
- [进程内用户锁依赖单写实例约束] → 锁内事务重查作为第二道校验；若未来支持多写实例，需要把唯一性和配额下沉到可跨实例的存储约束。
- [无归属 API Key 项目不受个人配额限制] → 这是已确认的兼容边界，在需求与文档中显式保留，不伪造用户归属。

## Migration Plan

1. 启动时通过既有 `CREATE TABLE IF NOT EXISTS` bootstrap 创建个人项目元数据表，不执行 ALTER，不改动存量项目行。
2. 新版本上线后不立即批量建项目；每个现有用户在下次成功登录时补建，已有同名普通项目不做转换。
3. 项目创建启用新的事务与配额路径；存量超限账号只限制新增，不清理数据。
4. 回滚应用代码时保留新表和已创建个人项目，不执行删除；旧版本仍可读取项目基础字段。回滚后不再自动补建或执行新配额，这是回滚的预期行为。
