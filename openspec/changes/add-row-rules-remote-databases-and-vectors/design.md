# Design

## Context

- 行级权限已由归档变更 `2026-11-26-add-row-level-access-control` 合入基线：`identity-access` 的「集合行级访问规则 / 行级越权拒绝」与 `data-service` 的「集合文档的行级过滤 / 行级规则不适用于 SQL 通道」。实现落在 `internal/collection/access.go`（`off | owner_read | owner_write` + `owner_field`），由 `api/datahttp` 注入过滤。
- PocketBase（`thirdparty/pocketbase`）在集合上挂五类规则 `listRule / viewRule / createRule / updateRule / deleteRule`；`nil` 表示仅 superuser，`""` 表示公开；非空表达式经 `RecordFieldResolver` 解析 `@request.auth.*`、`@request.body.*`、`@collection.*` 等，并编译进查询 `AndWhere`。
- Supabase RLS（`thirdparty/supabase/.../row-level-security.mdx`）是 Postgres 原生 policy：按 `SELECT/INSERT/UPDATE/DELETE`、角色 `anon/authenticated`、`using` / `with check`，常用 `(select auth.uid()) = user_id`；对任意 SQL 与第三方工具生效。
- 用户库引擎在 `internal/config` 只允许 `duckdb | sqlite`；`godatabase/dialect.go` 的 Dialect 仅覆盖二者元数据查询，注释写明「用户 SQL 原样执行，不做转译」。系统库走 DuckLake。核心约束是**单写实例、每项目一个单文件库**，S3 模式下以快照 + manifest 同步（见 `godatabase/AGENTS.md` 与 `project-catalog`）。
- 向量：Supabase AI 工具包基于 Postgres + pgvector。SimpleBase 集合字段类型目前为 `text|number|bool|date|email|url|select|json`，全仓业务代码未见向量列 / VSS；`llmgateway` 是聊天兼容网关。`thirdparty/musql` 有 libSQL 向量，但不是当前运行时依赖。

## Goals / Non-Goals

**Goals:**

1. 在不破坏现有 owner 模式的前提下，为集合文档 API 提供按操作的表达式规则能力（对齐 PocketBase 模型，而非 Postgres RLS）。
2. 在项目本地用户数据库（`duckdb | sqlite` 单文件库）之外，允许再挂接一个外部 SQL 数据源（远端 `postgres` / `mysql`），两者统一由 `godatabase` 接入，并给出能力分工与凭据安全边界。
3. 在现有 DuckDB/SQLite 用户库上提供向量字段存储，相似度检索 P0 只保证 DuckDB，并可选经 llmgateway 生成 embedding。

**Non-Goals:**

- 不在 DuckDB/SQLite 上实现真正的 Postgres RLS，不对任意用户 SQL 做行级重写。
- 不用远端 Postgres/MySQL 替换项目的本地用户库引擎；外部 SQL 数据源不承载集合 / KV / 单文件快照，这些能力继续由本地引擎提供。
- 不引入 pgvector、musql 或 DuckDB VSS 等向量扩展（本次未批准）。Postgres/MySQL 驱动依赖已于 2026-12-09 获批；本轮只改 OpenSpec，实施时再改 `go.mod` 与 `godatabase` 依赖白名单。
- 不改变公开 API 路径与既有错误信封形状；不改四个嵌套模块「不得 import 根模块」的约束。

---

## 第一章：行级权限 / 集合 API Rules

### 现状（已实现，不得当新需求重复）

| 能力 | 状态 |
| --- | --- |
| `owner_field`（默认 `owner_id`） | 已有 |
| 模式 `off / owner_read / owner_write` | 已有 |
| 集合文档读注入 owner 过滤；写校验 owner；创建盖章 owner | 已有 |
| 越权 `403 forbidden_row`；管理员绕过 | 已有 |
| SQL 通道不受行级规则约束 | 已有且保持 |

### 与 thirdparty 的差距

| 维度 | SimpleBase 现状 | PocketBase | Supabase RLS |
| --- | --- | --- | --- |
| 作用面 | 仅集合文档 API | 仅集合 Record API | 任意触及该表的 SQL |
| 操作粒度 | 读/写两档（owner 模式） | list/view/create/update/delete 五类 | SELECT/INSERT/UPDATE/DELETE（+ ALL） |
| 表达式 | 无（固定 owner 等值） | Filter 表达式 + `@request.*` | SQL 表达式 + `auth.uid()` |
| 关闭语义 | `off` = 项目权限 | `nil` = 仅超管；`""` = 公开 | 未 enable RLS = 靠 GRANT |

### 决策

1. **保留 owner 模式为预设**：继续是一等公民；UI / API 可把「仅本人读写」一键映射为 `owner_write`，不必强迫用户写表达式。
2. **新增可选 `rules`（按操作）**：`list / view / create / update / delete`，每项为字符串表达式或省略。省略时回退到 owner 模式（若启用）或项目权限（`off`）。**不采用** PocketBase「nil = 仅超管」作为默认，以免破坏存量 `off` 语义。
3. **表达式能力（P0）**：支持与现有集合过滤语言同构的子集，外加只读绑定：
   - `@request.auth.id`（当前主体标识）
   - `@request.auth.role`（控制台 / 终端用户角色枚举，只读）
   - 文档字段比较（`owner_id = @request.auth.id`、`status = "published"` 等）
   - P0 **不**做 `@collection.*` 跨集合子查询，**不**做完整 `@request.body`（2026-12-09 已拍板接受该精简集），避免半套 PocketBase。
4. **强制点不变**：仍只在集合文档 API 入口统一求值；SQL / KV / 对象存储明确不受约束；规则解析失败 fail-closed（`access_rule_invalid` / `access_rule_unavailable`）。
5. **与 Supabase 的定位差异写进文档**：SimpleBase 行级是「应用层集合规则」，不是「引擎层 RLS」。需要引擎层隔离时，可在挂接的外部 Postgres 数据源上由远端自行配置 RLS（见第二章），SimpleBase 不代理执行远端 policy 管理。

### 风险

- 表达式若与过滤语言分叉，会双倍维护 → 复用 `collection/query` 条件 AST，仅扩展绑定变量。
- 表达式覆盖 owner 回退可能放宽读权限（如 `owner_read` + 更宽的 `list`，导致列表可见而 `view` 仍按 owner 拒绝）→ 控制台保存时展示各操作的「生效规则」汇总，并在不一致时提示。
- `@request.auth.role` 取值需稳定：项目成员取项目角色枚举，API Key 取 `apikey`，终端用户（见 `add-project-oauth2-provider`）取 `enduser`；未知主体 fail-closed。
- `create` 表达式没有 `@request.body`，只能引用 `@request.auth.*` 与常量，用于「谁能创建」；文档字段比较在 create 时不适用，规则校验须拒绝在 create 中引用文档字段。
- 实时订阅 / 触发器事件当前不经集合行级规则，可能把无权限行推给订阅者 → 本变更不改变，但在文档与控制台规则页明确列入「不受约束」清单，另立变更处理。
- 用户误以为 SQL 也受规则约束 → 控制台与错误提示继续强调边界（已有 requirement，本变更补充表达式场景下的提示）。

---

## 第二章：外部 SQL 数据源（远端 Postgres / MySQL）

### 现状

- 全局 / 建库引擎：`duckdb | sqlite`；路径由 `godatabase.PathForProject` 推导；S3 快照与 lease 以单文件为前提。
- Dialect 只服务元数据；用户 SQL 不转译。
- `godatabase` 依赖白名单：`duckdb-go/v2`、`go-sqlite3`、`google/uuid`、`zap`。

### 能力分工（双轨，已拍板）

已采纳模型：项目保留本地引擎单文件库作为**用户数据库**，在此之外再挂接**外部 SQL 数据源**；二者可以并存，统一由 `godatabase` 接入。

| 能力 | 本地用户数据库（单文件 DuckDB/SQLite） | 外部 SQL 数据源（远端 Postgres/MySQL） |
| --- | --- | --- |
| 集合文档 API | 可用（表在同一文件），挂接外部数据源后保持可用 | 不承载；不影响本地集合 API |
| 项目 KV（`__` 表） | 可用，保持可用 | 不承载 |
| S3 快照 / manifest 同步 | 可用，仍以本地单文件为前提 | 不参与单文件快照 |
| 基于文件的备份恢复 | 可用 | 不适用；使用远端自身备份 |
| SQL 查询 / 执行 | 可用 | **可用**（经连接代理，经 sqlguard） |
| sqlguard | 适用 | 适用（同一守卫） |
| 单项目单库 | 指这一个本地用户数据库文件 | 附加数据源，不是第二个项目用户库 |

### 决策

1. **已采纳：本地引擎 + 外部 SQL 数据源（双轨）**（2026-12-09 拍板）：项目仍保留本地引擎（`duckdb | sqlite`）单文件库作为用户数据库；在此之外再挂接一个外部 SQL 数据源（`postgres | mysql`），两者统一由 `godatabase` 接入。本地用户库与外部 SQL 数据源可以并存。「单项目单库」仍指一个本地用户数据库文件；外部 SQL 数据源是附加数据源，不是第二个项目用户库。用户库建库入口的引擎枚举不变（仍为 `duckdb | sqlite`）；外部数据源通过独立的挂接入口配置。
2. **挂接参数与凭据**：挂接外部 SQL 数据源时必须提供连接参数（host、port、database、user、`credential_ref` 或一次性密钥写入凭据存储），**响应、审计与日志永不回显密码或完整 DSN**。
3. **能力分工**：集合文档、项目 KV、单文件 S3 快照同步继续走本地引擎，挂接外部 SQL 数据源后保持可用；不得因挂接外部数据源而对本地集合 / KV / 快照返回 `engine_capability_unsupported`。外部 SQL 数据源用于 SQL 查询 / 执行，经 sqlguard。
4. **连接生命周期**：外部数据源连接纳入现有打开 / 空闲回收语义的「逻辑库」抽象，但实现上走独立拨号路径；只读实例门禁仍生效。
5. **驱动依赖（已批准，2026-12-09）**：允许为 Postgres/MySQL 新增 `godatabase` 驱动依赖，并允许在实施时更新 `godatabase` 依赖白名单（当前为 `duckdb-go/v2`、`go-sqlite3`、`google/uuid`、`zap`）。
   - Postgres 候选：`pgx` 或 `lib/pq`
   - MySQL 候选：`go-sql-driver/mysql`
   - 本轮只改 OpenSpec，不改 `go.mod`、不改 `godatabase/AGENTS.md`；实施时再改。嵌套模块 `godatabase` 仍不得 import 根模块。
6. **未采纳：「替换引擎」方案**：即在建库处让用户库引擎四选一（`duckdb | sqlite | postgres | mysql`）、远端成为项目唯一用户库、远端上集合 / KV / 快照不可用。该方案与「单项目单文件 + S3 快照」模型冲突，2026-12-09 用户选择双轨附加数据源。
7. **SQL 目标寻址**：外部数据源有独立 id，SQL 查询 / 执行经独立路径 `.../data-sources/:dataSourceID/query|exec`（实施时按现有路由风格定名），不复用本地库的 `.../databases/:databaseID/query`，避免同一路径按隐式状态切换目标。每项目外部数据源数量 P0 上限 1（与「附加一个」口径一致），数据源有 `read_only` 开关，默认 true。
8. **出网安全（SSRF）**：挂接与探测时的 host 解析后 MUST 拒绝回环、链路本地、元数据地址（如 169.254.169.254）与内网私有网段，除非实例配置显式白名单；探测、查询均设连接 / 语句超时与结果行数 / 字节上限。生产建议要求 TLS（`sslmode` / `tls` 可配置，默认 require）。
9. **方言级 SQL 守卫**：现有 sqlguard 面向 DuckDB / SQLite 语法。Postgres / MySQL 需要方言专属规则：禁止 `COPY ... PROGRAM`、`pg_read_file`、`lo_*`、`dblink`、`SELECT ... INTO OUTFILE`、`LOAD_FILE`、`LOAD DATA` 等文件 / 外联函数与语句；`read_only=true` 时额外在连接层使用只读事务（`SET TRANSACTION READ ONLY` / `default_transaction_read_only`）作为纵深防御，不只依赖语法守卫。建议用于该连接的远端账号为最小权限账号，控制台挂接表单给出提示。
10. **挂接前探测与数据库选择**：`POST /data-sources/probe` 复用挂接的出网校验、凭据解析与连接超时，但不写目录或凭据。数据库名留空时 Postgres 连接默认 `postgres`，MySQL 连接 `information_schema`，随后查询当前账号可连接的数据库并限制最多 200 个名称。控制台先收集 User，再点击底栏「探测」填充 Database 下拉；连接字段变化即作废旧选项，最终挂接仍对所选数据库再次 Ping。MySQL DSN 使用驱动 `FormatDSN`，避免 URL 形式被 go-sql-driver 拒绝。

### 风险

- Dialect / 元数据浏览对 Postgres/MySQL 需要新实现；用户 SQL 仍不转译 → 控制台对外部 SQL 数据源的「表浏览」先做最小 `information_schema` 支持，做不到的功能隐藏并返回 `engine_capability_unsupported`（仅针对外部数据源的元数据浏览，不影响本地集合 / KV / 快照）。
- 远端 RLS / 权限是远端自己的事；SimpleBase 项目权限只决定「能否对该连接发 SQL」，不在代理层伪造 `SET ROLE`，除非后续单独立项。

---

## 第三章：向量 / AI 工具包

### 现状

- 无向量字段、无相似度 API；llmgateway 覆盖 chat/completions 与 responses 子集。
- DuckDB 对 `LIST`/`ARRAY` 与列表相似度函数有原生支持潜力；SQLite 无内置向量索引；musql / pgvector 均非当前依赖。

### 决策

1. **字段类型 `vector`**：schema 必填 `dimensions`（正整数，设上限，如 ≤ 4096）；文档值为 number 数组，长度必须等于维度，否则 `vector_dimension_mismatch`。
2. **存储**：在 DuckDB 用 `FLOAT[]` / `LIST(FLOAT)`；在 SQLite 用 JSON 数组文本（或 BLOB 约定）存储。向量检索 P0 只保证 DuckDB（2026-12-09 已拍板）：SQLite 可以存储 `vector` 字段，但不提供相似度检索，SQLite 上的检索请求返回 `engine_capability_unsupported`（或同等明确错误）。**不**引入 pgvector、musql 或 VSS/HNSW 等向量扩展（本次未批准）。
3. **检索 API**：集合上提供相似度查询（输入向量、度量 `cosine` 必选，可选 `l2`、上限 `top_k`、可选阈值）；结果仍走集合文档读路径，**必须叠加**该集合当前行级规则（owner 或表达式）。**行级过滤 MUST 先于排序与 `top_k` 截断**（在 SQL `WHERE` 中过滤后再 `ORDER BY 距离 LIMIT top_k`），不得先取全局 top_k 再过滤，否则会漏结果并通过结果数量泄露他人行的存在。`top_k` 设上限（如 ≤ 100）；响应默认不回传向量字段本身（可用 `include_vector` 显式请求），避免大响应。要求调用方具备该集合读权限，按 `list` 操作的规则判定。向量字段不参与普通过滤表达式。
4. **Embedding 生成（可选）**：`llmgateway` 增加 OpenAI 兼容 `POST .../v1/embeddings`（供应商不支持则 400 明确错误）；云助手 / SDK 可「生成并写入」向量字段。追踪与脱敏沿用网关规则，不记录向量全文到系统库 logs。
5. **不做**：独立向量库、自动 chunk 流水线、与 Supabase vecs 对等的 Python 客户端（文档示例即可）。

### 风险

- SQLite 项目无法使用相似度检索 → 控制台与文档明确说明「SQLite 仅存储向量，检索只保证 DuckDB」，并在检索入口展示服务端返回的不支持错误。
- 维度与模型不一致 → 严格校验，禁止静默截断。

---

## 跨章约束

- 不改公开路径；新增错误码进入统一映射。
- 四个嵌套模块不得 import 根模块。外部数据源拨号若进 `godatabase`，其 Postgres/MySQL 驱动依赖已于 2026-12-09 获批，实施时再更新 `go.mod` 与 `godatabase/AGENTS.md` 白名单；`godatabase` 仍不得 import 根模块。
- 密钥只经凭据引用；审计只记引擎 / 数据源类型、规则摘要、维度与度量，不记 DSN 密码或向量内容。

## Migration Plan

1. 存量项目：规则默认仍 `off`；无向量字段；引擎仍为本地文件。
2. 新规则字段与向量字段均为可选扩展；客户端忽略未知字段须保持兼容。
3. 外部 SQL 数据源为附加挂接，可随时挂接或移除；不影响、也不迁移存量项目的本地用户库。
4. 回滚：关闭新 UI 入口（表达式规则、外部数据源挂接、向量检索）并停止接受外部数据源挂接即可；已写入的表达式规则在旧版本可按「未知模式」fail-closed 或忽略（实施时选 fail-closed 并在发布说明写明）。

## Decisions（已拍板）

以下五点已由用户于 2026-12-09 拍板，均为已决决策，不再列为待确认。

1. **行级表达式 P0 = 精简集**（2026-12-09）：保留 owner 模式（`off | owner_read | owner_write`）；在其上增加按操作的可选表达式 `list / view / create / update / delete`。P0 绑定只有 `@request.auth.id` 与 `@request.auth.role`，加上文档字段比较。P0 明确不做 `@collection` 跨集合子查询，不做完整 `@request.body`。规则仍只约束集合文档 API，SQL 通道不受约束。
2. **远端 Postgres/MySQL = 本地引擎之外的外部 SQL 数据源（双轨）**（2026-12-09）：项目仍保留本地引擎（`duckdb | sqlite` 单文件库）作为用户数据库，在此之外再挂一个外部 SQL 数据源，统一 `godatabase` 接入；二者可以并存。「单项目单库」仍指一个本地用户数据库文件；外部数据源是附加数据源。集合文档、项目 KV、单文件 S3 快照继续走本地引擎，保持可用。外部数据源用于 SQL 查询 / 执行，经 sqlguard；凭据不回显密码或完整 DSN。控制台在本地引擎之外提供挂接外部数据源的入口 / 表单，不把 Postgres/MySQL 做成替换本地引擎的单选。「替换引擎」方案未采纳。
3. **批准为 Postgres/MySQL 新增 `godatabase` 驱动依赖**（2026-12-09）：允许更新 `godatabase` 依赖白名单（当前为 `duckdb-go/v2`、`go-sqlite3`、`google/uuid`、`zap`）。候选驱动：Postgres 用 `pgx` 或 `lib/pq`，MySQL 用 `go-sql-driver/mysql`。依赖已批准，实施时再改 `go.mod` 与白名单；本轮只改 OpenSpec。嵌套模块 `godatabase` 仍不得 import 根模块。
4. **向量检索 P0 只保证 DuckDB**（2026-12-09）：SQLite 可以存储 `vector` 字段，但不提供相似度检索；SQLite 上的检索请求返回 `engine_capability_unsupported`（或同等明确错误）。不引入 pgvector / musql / VSS 等向量扩展，除非另有确认。
5. **提供「把 owner_write 翻译成表达式」的只读预览**（2026-12-09）：控制台为管理员提供只读预览，展示由 `owner_write`（以及合理时 `owner_read`）生成的等价表达式；预览中不能编辑并回写，预览不改变已保存的 owner 模式。

---

## 实施记录（2026-12-09）

### 行级规则验收

- `TestExpressionRuleFiltersListAggregateAndExport` 在真实 DuckDB / SQLite 上，以 `user:test` 与 `user:other` 验证 `owner_write + rules.list`；列表、聚合并导出均只含本人行，管理员绕过保留。
- 同一测试经 SQLHandler 直接 `SELECT data FROM tasks`，仍返回两名成员的行，确认 SQL 不注入 owner / 表达式过滤。
- `TestAccessRuleExpressionValidation`、`TestAccessRuleOperationFallbackAndOwnerBinding` 与 query 测试覆盖非法绑定、create 文档字段拒绝、匿名 fail-closed 与角色映射。
- `CollectionSchemaModal.test.ts` 验证五类表达式、生效规则、覆盖警告与 owner_write 只读预览；预览不发保存请求，也不改变已保存模式。

### 外部 SQL 数据源验收

- 已注册 `lib/pq v1.12.3` 与 `go-sql-driver/mysql v1.10.2`；只有获批驱动及 MySQL 的 `edwards25519` 传递依赖进入锁文件，无向量扩展依赖。
- 单测覆盖 host 出网拒绝、方言危险 SQL、项目上限、探测失败、独立凭据存储与解析、连接层只读事务、超时/行数上限和 information_schema 表/列。
- `TestExternalDataSourceLeavesLocalCollectionKVAndSnapshotUsable` 在真实 SQLite 上验证挂接前后集合、KV 与快照均可用；`ExternalDataSourceCard.test.ts` 验证挂接表单、脱敏、元数据与确认移除。
- 挂接表单新增不落库探测、User / Database 顺序调整、数据库下拉与底栏「探测」；`TestProbeDatabasesDoesNotSaveDataSource`、`TestProbeDataSourceListsDatabasesWithoutSaving` 和真实 reka Select 组件测试验证不保存、脱敏、选项与失败反馈。`TestMySQLDSNUsesDriverFormat` 通过驱动解析验证 MySQL DSN。
- **未完成的真实环境前置**：执行机器没有 Docker、Postgres / MySQL 客户端或服务，因此没有执行真实 Postgres/MySQL 挂接与读写。任务 2.7 保持未完成；不能用 fake driver 冒充此项验收。

### 向量与 embeddings 验收

- `TestVectorFieldValidation` 覆盖 schema 维度、数组长度、有限数字与错误码。
- `TestVectorSearchRealEngines` 经 mock OpenAI embeddings 生成向量并写回真实 DuckDB / SQLite。DuckDB 在他人行更相似时仍先按 owner 过滤再取 top_k=1，响应默认不含向量；SQLite 写入成功且检索返回 `engine_capability_unsupported`。
- 实际 DuckDB 验收要求固定长度数组，实现使用已校验维度生成 `DOUBLE[N]`，不是未验证的 SQL 字符串假设。
- llmgateway 与 llmhttp 测试覆盖 embeddings 成功、供应商不支持、上游失败、OpenAI 错误信封及 trace/audit 不含输入原文与向量全文。

### 门禁记录

- `openspec validate add-row-rules-remote-databases-and-vectors --strict` 通过。
- 根模块 build / vet、`TestArchitectureGate`、路由文档与内核清单测试通过；godatabase build / vet / test 通过；相关 Go 包、前端定向测试与两套 SDK 测试通过。
- 根模块 `go test ./...` 中本次相关包全部通过；仅有预存在的 `openspec/changes/simplify-backend-modules/evidence/forensics` 因多个 main / skipDirs 重复声明而失败，该目录不属于本变更实现。
