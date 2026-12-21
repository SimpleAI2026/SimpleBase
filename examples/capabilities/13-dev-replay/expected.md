# 预期结果

| 步骤 | 通过条件 |
|---|---|
| validate | `sbdev.py validate` 退出码 0，摘要为 `ok: 1 个库 / 1 个迁移 / 1 个集合 / 1 个函数 / 1 个定时任务` |
| plan | `sbdev.py plan --seed` 退出码 0，含种子；动作种类覆盖 database/migration/collection/document/function/cron |
| apply | `sbdev.py apply --seed --yes` 退出码 0，`完成：N 项变更` 且 N≥1 |
| apply-idempotent | 第二次 `apply --seed --yes` 退出码 0，`changes=0` 且所有动作 `skip` |
| status | 输出包含 `local#<project>`、`applied_at:` 与 database 记录 |
| resource-db | 数据库列表里 `devmain-<suffix>` 恰好 1 个 |
| resource-function | 函数列表里 `devfn<suffix>` 恰好 1 个 |
| resource-cron | 定时任务列表里 `devcron-<suffix>` 恰好 1 个 |
| delete-db / delete-function / delete-cron | 三类资源删除成功 |
| 工作区 | 临时副本被删除，仓库内不产生 `.simplebase/` |

> 同一项目重复跑本用例也应为 PASS：每次随机后缀生成新名字；旧 `devmain-*` 残留会被先清掉。
> 远端实例上第一次 `sbdev.py apply` 额外要求 `--yes`（本用例已带）；不带时退出码为 3。
