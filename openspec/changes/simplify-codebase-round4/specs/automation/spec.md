# Spec Delta

## REMOVED Requirements

### Requirement: 本地重放与 dev 一致

**Reason**: `simplebase dev` 的 Go 端实现已删除，本地重放统一由 `skills/simplebase/scripts/sbdev.py` 承担，双实现逐字对账（`internal/sbcli/testdata/dev/*/expect.json`）不再存在。

## ADDED Requirements

### Requirement: 本地重放唯一实现

`skills/simplebase/scripts/sbdev.py` MUST 是本地重放（清单校验、迁移、SQL 种子与集合种子）的唯一实现；`simplebase` CLI MUST NOT 再提供 `dev` 子命令。校验文案、动作序列与记账名 MUST 保持稳定：迁移记 `<文件名>`、SQL 种子记 `seed:<路径>`、集合种子记 `seed-doc:<集合>/<id>`。服务端建文档 MUST 忽略客户端 `id`，按 id 去重 MUST 改用 `_migrations` 记账。

#### Scenario: 重复 apply

- **WHEN** 对同一工作区重复执行 `sbdev.py apply`
- **THEN** 已记账的迁移与种子不重复执行，输出与首次一致

#### Scenario: CLI 不再提供 dev 子命令

- **WHEN** 用户执行 `simplebase dev`
- **THEN** CLI 以用法错误结束，不执行任何迁移、种子或清单校验动作
