# Tasks

三项可独立验收：完成「一」即可交付表达式行级规则；完成「二」（本地引擎之外的外部 SQL 数据源）所需的 Postgres/MySQL 驱动依赖已于 2026-12-09 获批；完成「三」不依赖外部 SQL 数据源。跨项集成放最后一节。

状态标记：`[x]` 已完成；`[~]` 部分完成（行尾说明缺口）；`[ ]` 未开始。

## 1. 行级权限 / 集合 API Rules（扩展已有 owner 模式）

- [x] 1.1 盘点并文档化现状：对照 `openspec/specs/identity-access`、`data-service` 与 `internal/collection/access.go`，列出已实现场景清单，确认本变更不重复实现 `off/owner_*` / `forbidden_row` / SQL 免过滤；将差距表写入本变更 design（已有则校对）。
  - 证据：`design.md`「第一章 → 现状（已实现，不得当新需求重复）」表 +「与 thirdparty 的差距」表。
- [x] 1.2 扩展规则模型：为集合访问规则增加可选 `list/view/create/update/delete` 表达式字段与校验（非法表达式拒绝落库）；表达式按 P0 精简集限定绑定为 `@request.auth.id`、`@request.auth.role` 与文档字段比较，引用 `@collection` 或 `@request.body` 的表达式作为未允许绑定拒绝落库；省略时回退 owner / off。
  - 证据：`access_expr.go` 限定绑定、拒绝 create 文档字段；`PutAccessRule` 在落库前完成语法编译/主体求值；`internal/collection/access_expr_test.go` 与 `access_rule_expression_test.go` 覆盖非法规则拒绝和回退。
- [x] 1.3 实现表达式绑定：求值注入 `@request.auth.id` / `@request.auth.role`（项目成员取项目角色，API Key 取 `apikey`，终端用户取 `enduser`），忽略客户端伪造；无主体 fail-closed；`create` 表达式拒绝引用文档字段。
  - 证据：编译与 create 求值在无主体或缺失引用绑定时显式报错；`Principal.Actor()` 统一 `enduser:<id>`；query 与 datahttp 测试覆盖参数化主体、匿名拒绝、create 文档字段拒绝和终端用户角色。
- [x] 1.3a 控制台保存规则时展示各操作「生效规则」汇总，表达式与 owner 回退不一致（如 `owner_read` + 更宽 `list`）时提示；规则页列出不受约束的通道（SQL / KV / 对象存储 / 实时订阅与触发器事件）。
  - 证据：`CollectionSchemaModal.vue` 展示每操作表达式/owner/项目权限回退、覆盖警告与完整不受约束通道清单。
- [x] 1.4 接入集合文档 API：列表 / 按 id / 聚合 / 导出 / 写路径按操作选择表达式或 owner；保持管理员绕过与 `forbidden_row`；`go test` 覆盖 datahttp/collection 相关包。
  - 证据：列表、按 id、创建、更新/补丁、删除、聚合、导出与向量检索统一按「表达式 → owner → 不注入」；`TestExpressionRuleFiltersListAggregateAndExport` 在 DuckDB/SQLite 验证三通道与管理员绕过；`go test ./internal/collection/... ./internal/api/datahttp` 通过。
- [x] 1.5 控制台集合规则编辑：展示 owner 模式与五类表达式，保存错误可见，并提示「仅集合 API，SQL/KV 不受约束」；补 Vitest / i18n。
- [x] 1.6 控制台 owner 模式只读预览：在集合规则设置中提供「翻译成表达式」只读预览，展示由 `owner_write`（以及合理时 `owner_read`）生成的等价表达式（按 list / view / create / update / delete）；预览不可编辑、不可回写，打开预览不改变已保存的 owner 模式；补 Vitest / i18n。
  - 证据：规则类型/转换/API 支持 `rules`；UI 使用五个操作编辑框、行内错误与无输入控件的只读预览；`CollectionSchemaModal.test.ts` 验证预览不发请求、不改变模式及表达式保存。
- [x] 1.7 验收本组：用两个普通成员验证 owner_write 与 list 表达式；用 SQL SELECT 验证仍无行级注入；验证 owner_write 只读预览内容正确且不改动已保存模式；更新相关文档说明。
  - 证据：`TestExpressionRuleFiltersListAggregateAndExport` 以 user:test/user:other 验证 owner_write + list 表达式，并经 SQLHandler 直接 SELECT 两行证明无过滤注入；Vitest 验证 owner 预览只读不回写；`docs/data/sql.md` 已更新。

## 2. 外部 SQL 数据源：远端 Postgres / MySQL（双轨附加，驱动依赖已批准）

- [x] 2.1 外部 SQL 数据源模型：在项目本地用户库（`duckdb|sqlite`）之外，于 `catalog` / `godatabase` 增加外部 SQL 数据源（`postgres|mysql`）的挂接与记录；用户库引擎枚举不变；本地用户库与外部数据源可以并存；单测覆盖并存、拒绝非法数据源类型、不产生第二个项目用户库。
  - 实现改为独立包 `internal/datasource`（`Kind` 只有 `postgres|mysql`）+ 系统表 `sys_project_data_sources`，不触碰 `catalog` 引擎枚举。
  - 测试：`TestAttachRejectsMissingPassword` / `TestAttachEnforcesPerProjectLimit` / `TestAttachRejectsPrivateHost` 等。
- [x] 2.2 驱动依赖落地（已批准，2026-12-09）：实施时为 Postgres（`pgx` 或 `lib/pq`）/ MySQL（`go-sql-driver/mysql`）更新 `go.mod` 与 `godatabase/AGENTS.md` 依赖白名单（当前：`duckdb-go/v2`、`go-sqlite3`、`google/uuid`、`zap`）；确认 `godatabase` 不 import 根模块。
  - 证据：`godatabase/sqldrivers/open.go` 注册 `lib/pq v1.12.3` 与 `go-sql-driver/mysql v1.10.2`；`internal/datasource` 默认经该入口拨号。依赖 diff 只含这两个驱动及 MySQL 的 `edwards25519` 传递校验，既有版本未升级；godatabase build/vet 与根模块 datasource 测试通过。
- [x] 2.3 连接配置与凭据：挂接外部数据源时收集 host/port/database/user/secret；密钥入凭据存储；详情 API 不回显密码或完整 DSN；探测失败 → 降级或拒绝就绪；补 catalog/API 测试。
  - 证据：密码写入独立 `sys_project_data_source_credentials`，目录仅存 credential_ref；支持已有 `credential_ref` 挂接；探测失败拒绝落库。`systemdb/datasource_repo_test.go` 验证事务与删除清理，`datahttp/datasource_handler_test.go` 验证 201 响应无密码、ref 或 DSN。
- [x] 2.3a 出网与守卫：挂接 / 探测前做 host 解析校验（拒绝回环 / 链路本地 / 元数据 / 内网，白名单可配）；连接与语句超时、结果上限；`read_only` 默认 true 且连接层只读事务；Postgres / MySQL 方言专属 sqlguard 规则（`COPY PROGRAM`、`dblink`、`INTO OUTFILE`、`LOAD_FILE`、`LOAD DATA` 等）；每项目外部数据源上限 1；SQL 经独立数据源路径寻址；补对应单测。
  - 证据：既有出网/方言/上限测试保留；`Conn.QueryContext` 对 read_only 使用 `BeginTx(ReadOnly:true)` 并在 Release 回滚，`TestReadOnlyConnUsesTransaction` 验证；handler 不再裸用 `conn.DB.QueryContext`。
- [x] 2.4 能力分工强制：外部数据源上的 SQL 查询 / 执行经 sqlguard 可执行；挂接外部数据源后，本地集合文档、KV、单文件 S3 快照保持可用；补测试证明挂接前后本地集合 / KV / 快照行为一致。
  - 证据：`TestExternalDataSourceLeavesLocalCollectionKVAndSnapshotUsable` 用真实 SQLite 在挂接前后创建/列出集合文档、读写项目 KV，并通过 `filedb.SnapshotFile` 生成与校验本地快照；外部探测使用无网络 fake driver。
- [x] 2.5 最小元数据浏览（可选但推荐）：外部数据源 `information_schema` 表/列列表；做不到的控制台入口隐藏并显示不支持文案。
  - 证据：`datasource/metadata.go` 按 Postgres CURRENT_SCHEMA / MySQL DATABASE 查询表列，带超时和行数上限；新增 GET schema 路由、文档及 `TestMetadataUsesInformationSchema`。
- [x] 2.6 控制台外部数据源入口：在本地引擎之外提供挂接外部 SQL 数据源的入口 / 表单（连接字段与密钥）；建库向导不把 Postgres/MySQL 做成替换本地引擎的单选；挂接后集合 / KV 入口保持可用；补组件测试与中英文案。
  - 证据：`ExternalDataSourceCard.vue` 提供独立挂接、密码/凭据引用、只读开关、详情、元数据与确认移除；未改本地建库模型/引擎选项，既有集合/KV 入口不变；`ExternalDataSourceCard.test.ts` 通过。
- [x] 2.6a 挂接前探测与数据库选择：提供不落库的探测 API，在数据库名留空时验证连接并返回可访问数据库列表；控制台交换 User / Database 位置，将 Database 改为探测结果下拉，底栏增加带加载与错误反馈的「探测」按钮；补 Go / Vitest、路由文档与中英文案。
  - 证据：`POST /data-sources/probe` 复用出网校验、凭据解析与连接超时，数据库缺省分别连接 Postgres `postgres` / MySQL `information_schema`，只返回数据库名且不写目录或凭据；MySQL DSN 改用驱动 `FormatDSN`。`TestProbeDatabasesDoesNotSaveDataSource`、`TestProbeDataSourceListsDatabasesWithoutSaving`、`TestMySQLDSNUsesDriverFormat` 与 `ExternalDataSourceCard.test.ts` 覆盖接口、脱敏、字段/按钮顺序、真实下拉选择及失败反馈。
- [ ] 2.7 验收本组：对测试 Postgres/MySQL 各挂接一个外部数据源，SQL 读写成功；同一项目本地集合 / KV / 快照仍可用；日志无密码或完整 DSN。
  - 前置阻塞：驱动与本地共存测试已完成，但执行机器没有 Docker、Postgres/MySQL 客户端或服务；真实挂接与读写仍未执行，不能以 fake driver 代替。

## 3. 向量 / AI 工具包

- [x] 3.1 集合字段 `vector`：schema 校验 `dimensions`；写入长度与有限数字校验；错误码 `vector_dimension_mismatch`；`fieldtypes` 单测。
  - 证据：`TestVectorFieldValidation` 覆盖合法向量、缺失/越界维度、长度不符、非数字、NaN 与 Inf；`go test ./internal/collection` 通过。
- [x] 3.2 DuckDB 相似度检索：实现 cosine（可选 l2）+ `top_k`（设上限）；行级过滤在排序与截断之前以 `WHERE` 生效；默认不回传向量字段；维度不一致报错；`go test` 覆盖「先过滤再 top_k」与过滤叠加。
  - 证据：`internal/api/datahttp/vector_search.go`（`array_cosine_distance` / `array_distance`，`SELECT 距离 → WHERE 行级 → WHERE 阈值 → ORDER BY → LIMIT` 的参数顺序已对齐）；`vector_search_test.go` 的 `TestVectorSearchFiltersBeforeTopK` / `TestVectorSearchRejectsDimensionMismatch`；默认 `withoutVectorFields` 移除向量。
- [x] 3.3 SQLite 策略落地（已拍板：向量检索 P0 只保证 DuckDB）：SQLite 可存储 `vector` 字段并做维度校验；SQLite 上的相似度检索返回 `engine_capability_unsupported`（或同等明确错误）；补对应测试与文档。
  - 证据：`TestVectorSearchRealEngines` 验证 SQLite 写入成功、检索明确不支持；`docs/data/sql.md` 与控制台均说明仅存储。
- [x] 3.4 llmgateway embeddings：增加兼容 `.../v1/embeddings`；不支持则 400；默认追踪无原文/向量全文；网关测试与脱敏用例。
  - 证据：`llmgateway/embeddings.go` 使用现有供应商配置 + 标准库实现 OpenAI 兼容调用；`llmhttp/oai_embeddings.go` 提供路由与 OpenAI 错误信封；测试覆盖真实 HTTP 成功、不支持、上游失败与 trace/audit 脱敏。
- [x] 3.5 控制台：schema 编辑可加向量字段；检索入口（cosine）；SQLite 项目展示「仅存储、检索不支持」的明确文案；错误文案；Vitest / i18n。
  - 证据：Schema 编辑器支持 vector/dimensions；文档列表含字段选择、查询向量、top_k 与 cosine 检索，展示结果和错误；DocumentListModal/CollectionSchemaModal 测试与中英文案通过。
- [x] 3.6 验收本组：DuckDB 项目写入向量 → 检索命中本人行、不命中行级拒绝行；SQLite 项目写入向量成功、检索返回明确不支持；embeddings 生成并写回（若供应商可用）。
  - 证据：`TestVectorSearchRealEngines` 经 mock OpenAI embeddings 生成 [1,0] 并写回真实 DuckDB/SQLite；DuckDB top_k=1 命中本人行而排除更相似的他人行，SQLite 写入成功并返回明确不支持。真实外部供应商可用性不影响 mock 闭环。

## 4. 跨项集成与门禁

- [x] 4.1 架构与依赖门禁：确认 `go.mod` / 锁文件变更仅限已批准的 Postgres/MySQL 驱动，无向量扩展依赖；嵌套模块不 import 根模块；`gofmt` / build / vet / 相关 `go test` 通过。
  - 证据：依赖 diff 仅两个获批驱动与必要传递项；`gofmt -l` 无输出；根模块 build/vet、架构/路由/内核门禁、相关 Go 测试与 godatabase build/vet/test 均通过。根 `go test ./...` 仅既有 forensics 重复声明失败，已在 design 记录。
- [x] 4.2 前端 `yarn typecheck && yarn test && yarn build` 通过。
  - 证据：179 个测试文件 / 1774 项全部通过；覆盖率 statements/lines 96.63%、branches 91.37%、functions 90%；`yarn build` 成功。
- [x] 4.3 `openspec validate add-row-rules-remote-databases-and-vectors --strict` 保持通过；三组验收记录写入 design 实施记录（待实施时）。
  - 证据：严格校验通过；`design.md`「实施记录（2026-12-09）」已写入三组验收与门禁结果，并明确 2.7 的真实环境前置未完成。

## 实施进度核对（2026-12-09）

- 第 1 组：表达式模型、主体绑定、全部集合读路径（含聚合/导出）与控制台均完成，真实双引擎与 SQL 边界验收通过。
- 第 2 组：获批驱动、独立凭据存储、连接层只读事务、出网/方言守卫、元数据、挂接前探测与数据库下拉、路由与控制台均完成；本地集合/KV/快照共存测试通过。仅 2.7 的真实 Postgres/MySQL 挂接与读写因执行环境无服务而未完成。
- 第 3 组：向量字段、真实 DuckDB 固定维度检索、SQLite 明确不支持、embeddings 与控制台均完成。
- 第 4 组：严格校验、依赖/架构/路由门禁、前端完整门禁与相关 Go 测试通过；预存在 forensics 编译问题已记录。当前 25/26，尚不可 archive。
