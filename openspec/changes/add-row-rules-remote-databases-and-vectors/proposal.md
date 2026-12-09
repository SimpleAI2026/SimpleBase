# Proposal

## Why

对照 PocketBase 的集合 API Rules 与 Supabase 的 Postgres RLS / pgvector 工具包后，SimpleBase 在三块能力上存在明确缺口：

1. **行级权限**：已合入的 `add-row-level-access-control` 只提供集合文档 API 上的 `owner_field` + `off | owner_read | owner_write`，无法表达「按操作拆分」「引用 `@request.auth`」「角色或成员关系」等规则；SQL 通道明确不受行级约束，这一边界要保留并写清，不能误做成 DuckDB/SQLite 上的伪 Postgres RLS。
2. **远端数据库**：用户库引擎目前只允许 `duckdb | sqlite`，项目没有挂接既有远端 Postgres / MySQL 并对其跑 SQL 的入口。远端库与「单项目单文件 + S3 快照」模型不同：已拍板采用双轨——项目仍保留本地引擎单文件库作为用户数据库，在此之外再挂接一个外部 SQL 数据源，两者统一由 `godatabase` 接入；集合文档、项目 KV 与单文件快照继续由本地引擎提供。
3. **向量 / AI 工具包**：`llmgateway` 已提供 OpenAI 兼容聊天出口，但集合字段没有向量类型，也没有相似度检索与 embedding 写入约定；Supabase 的 AI 工具包建立在 Postgres + pgvector 上，SimpleBase 需要在不引入 pgvector 的前提下给出可观察的向量能力边界。

## What Changes

- **扩展集合行级规则（在已有 owner 模式之上，不重复实现）**
  - 保留现有 `owner_field` 与 `off | owner_read | owner_write` 语义与错误码 `forbidden_row`。
  - 为集合增加按操作拆分的可选表达式规则（对齐 PocketBase 的 list / view / create / update / delete）。行级表达式 P0 = 精简集（2026-12-09 已拍板）：可用绑定只有只读的 `@request.auth.id` 与 `@request.auth.role`，加上文档字段比较；P0 不做 `@collection` 跨集合子查询，不做完整 `@request.body`。规则仍只作用于集合文档 API。
  - 控制台提供「把 owner_write（以及 owner_read）翻译成表达式」的只读预览（2026-12-09 已拍板）。
  - 明确 SQL 通道、KV、对象存储继续不受集合行级规则约束；管理员与系统内部主体继续绕过。
- **本地引擎之外挂接外部 SQL 数据源（远端 Postgres / MySQL）**（2026-12-09 已拍板为双轨附加数据源，不替换用户库引擎）
  - 项目仍保留本地引擎（`duckdb | sqlite`）单文件库作为用户数据库；在此之外可再挂接外部 SQL 数据源（`postgres | mysql`）。本地用户库与外部 SQL 数据源可以并存；两者统一由 `godatabase` 接入。「单项目单库」仍指一个本地用户数据库文件，外部 SQL 数据源是附加数据源，不是第二个项目用户库。
  - 外部 SQL 数据源以连接配置 + 凭据引用接入，用于 SQL 查询 / 执行，经 sqlguard；凭据不回显密码或完整 DSN。
  - 集合文档、项目 KV、单文件 S3 快照同步继续走本地引擎，挂接外部 SQL 数据源后保持可用；外部 SQL 数据源本身不承载集合 / KV / 单文件快照。
  - 驱动依赖已批准（2026-12-09）：允许为 Postgres（候选 `pgx` 或 `lib/pq`）/ MySQL（候选 `go-sql-driver/mysql`）新增 `godatabase` 驱动依赖并在实施时更新其依赖白名单。本轮只改 OpenSpec，不改 `go.mod`、不改 `godatabase/AGENTS.md`。
- **向量 / AI 工具包（基于现有用户库引擎 + llmgateway）**
  - 集合增加 `vector` 字段类型（维度必填）。
  - 提供集合级相似度检索（至少 cosine）。向量检索 P0 只保证 DuckDB（2026-12-09 已拍板）；SQLite 可以存储 `vector` 字段，但不提供相似度检索，SQLite 上的检索请求返回 `engine_capability_unsupported`（或同等明确错误）。
  - 可选：经 `llmgateway` 的 embeddings 兼容出口生成向量并写回集合字段；密钥与追踪规则沿用现有网关契约。
  - 本期不做独立向量数据库；不引入 musql / pgvector / DuckDB VSS 等向量扩展（本次未批准）。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `identity-access`：在已有「集合行级访问规则 / 行级越权拒绝」之上，增加按操作的表达式规则与主体绑定语义；不改动 API Key / 会话基本契约。
- `data-service`：扩展集合文档行级过滤以支持表达式规则；增加向量字段校验与相似度检索行为（P0 只保证 DuckDB，SQLite 检索返回明确不支持）；定义对外部 SQL 数据源执行 SQL 的行为，并明确挂接外部 SQL 数据源后本地集合 / KV 保持可用。
- `project-catalog`：在本地用户数据库之外增加外部 SQL 数据源（postgres / mysql）的挂接、连接配置与凭据边界；「单项目单库」仍指一个本地用户数据库文件，外部 SQL 数据源可与之并存；说明本地用户库与外部 SQL 数据源的能力分工。
- `llm-gateway`：增加 embeddings 兼容出口（若供应商支持）及与向量写入相关的脱敏 / 追踪边界。
- `console-ui`：集合规则编辑与「owner 模式翻译成表达式」只读预览、在本地引擎之外挂接外部 SQL 数据源的入口 / 表单、向量字段与检索入口的可观察 UI 行为。

## Impact

- **已有能力不得回退**：`owner_*` 模式、默认 `off`、SQL 通道不注入行级过滤、`forbidden_row` 语义保持；本变更是增量扩展。
- **受影响代码落点（实施阶段）**：`internal/collection`（规则与向量字段）、`internal/api/datahttp`、`internal/catalog` / `godatabase`（本地用户库与外部 SQL 数据源接入）、`internal/config`、`llmgateway`、`ui/src` 外部数据源挂接与集合设置；详见 `design.md`。
- **依赖**：为 Postgres/MySQL 新增 `godatabase` 驱动依赖已于 2026-12-09 获用户批准，实施时再更新 `go.mod` 与 `godatabase/AGENTS.md` 依赖白名单（当前白名单：`duckdb-go/v2`、`go-sqlite3`、`google/uuid`、`zap`）；本轮只改 OpenSpec。嵌套模块 `godatabase` 仍不得 import 根模块。向量扩展（pgvector / musql / VSS）未获批准，不引入。
- **公开 API**：不改既有路径与错误信封形状；仅新增错误码（如 `access_rule_invalid` 已有、`engine_capability_unsupported`、`vector_dimension_mismatch` 等）与兼容的响应字段。
- **数据迁移**：存量集合规则缺省仍为 `off`；无向量字段的集合行为不变；外部 SQL 数据源为附加挂接，不改变存量项目的本地用户库。
