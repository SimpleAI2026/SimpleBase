# add-row-rules-remote-databases-and-vectors

扩展集合行级规则（按操作表达式 + owner 模式只读预览）、在本地用户库之外挂接外部 SQL 数据源（远端 Postgres/MySQL，统一 godatabase）、以及向量字段与 DuckDB 相似度检索。

## 产物

| 文件 | 说明 |
| --- | --- |
| `proposal.md` | 动机、变更范围、能力清单 |
| `design.md` | 三章设计：行级规则、外部 SQL 数据源、向量；含与 PocketBase/Supabase 对照与 Decisions（已拍板，2026-12-09） |
| `tasks.md` | 可勾选任务，按三项分组、可独立验收 |
| `specs/identity-access/spec.md` | 行级规则与主体绑定 delta |
| `specs/data-service/spec.md` | 集合过滤、向量（检索 P0 只保证 DuckDB）、外部 SQL 数据源 SQL delta |
| `specs/project-catalog/spec.md` | 单项目单库与外部 SQL 数据源挂接 / 连接凭据 delta |
| `specs/llm-gateway/spec.md` | embeddings 出口与追踪 delta |
| `specs/console-ui/spec.md` | 规则编辑与只读预览、外部 SQL 数据源挂接、向量 UI delta |

## 注意

- 第 1 项建立在已归档 `add-row-level-access-control` 之上，不重复实现 owner 模式。
- 第 2 项为「本地引擎之外再挂一个外部 SQL 数据源」的双轨模型，不替换本地用户库引擎；集合、KV、单文件快照继续走本地引擎。
- 第 2 项为 Postgres/MySQL 新增 `godatabase` 驱动依赖已于 2026-12-09 获批；本轮只改 OpenSpec，实施时再改 `go.mod` 与 `godatabase` 依赖白名单。
