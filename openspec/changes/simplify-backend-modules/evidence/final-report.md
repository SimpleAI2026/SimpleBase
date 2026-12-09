# 验收报告

## 行数现状与目标差额

| 区域 | 当前总行 | 有效代码 | 目标 | 总行差额 |
| --- | ---: | ---: | ---: | ---: |
| `internal/` | 73,613 | 56,661 | 50,000 | 23,613 |
| `gosandbox/` | 20,327 | 13,488 | 15,000 | 5,327 |
| `gocloudagent/` | 16,954 | 12,794 | 10,000 | 6,954 |
| `godatabase/` | 14,111 | 9,884 | 10,000 | 4,111 |

相对开工基线：`internal` 等价简化净减 1,301 行，另有 perfbench 外移 1,827 行；`gosandbox` 净减 307 行；`gocloudagent` 因既有功能与文件头净增 20 行；`godatabase` 净减 210 行。`gocloudagent` 的净增不记为减码收益。

## A 类：已做

- 零引用符号与纯转发删除；SQL/KV lease 适配器合并。
- systemdb 连接、查询、标量、无行映射与写入样板收敛；日志与 trace 列表/计数复用过滤器和行扫描，时间范围使用统一 helper。
- 71 个标准 handler 使用 `httpkit.WithProject`；OpenAI 专用错误形状和多返回值 helper 保留。
- sbcli 必填参数结构体解码与输出快照；条件必填保留显式分支。
- NewMetrics、RunDoctor、Import、Factory.Open、cache.evict 拆分，并有注册集合/快照/清理次数/LRU 顺序测试。
- 五个大文件纯搬移；函数体不改，新文件头与 import 为固定增量。
- DuckLake 六条读写路径共用 `runGated`，保留只读直跑、写锁、冲突重试与旧版 Stmt 回退。
- KV 集合元数据写入共用 `writeCollectionMeta`；批量读取、行查询和参数转换分别复用 `getMany`、`queryRows`、`anyValues`；零新增时不推进版本的语义不变。
- SQLGuard 复用字符串、注释和引用标识符扫描原语，不再维护多套词法循环。
- 配置环境变量统一使用 `setEnvStr` / `setEnvList`，保留 LookupEnv 的空串覆盖语义；YAML 密钥 presence 使用 `setYAMLSecret`，校验错误保持原顺序与文案。
- `vm/box` 与 `vm/applevm` 的执行、交互进程、文件操作和命令环境复用 `vm/internal/boxvm`；文件操作仍是先校验路径再启动会话，后端错误文本保持不变。
- Schema 行列表与聚合共用表读取和失败释放；DTO 非零时间复用 `httpkit.TimePtr`。

## B 类：已做

- proto 在全 Kind 金标保护下使用表驱动分发；布局仍显式列出字段，writer/reader 保存首个错误以去除重复分支。错误时编码仍返回 nil payload，解码保留已解出的前缀字段。
- KV 复用现有 guard/meta/delete 骨架与泛型 rows 收集；SQL 与返回类型不变。
- sbcli 命令表复核、gocloudagent 子命令注册表；本地群存储复用任务更新与轮次筛选，事件发布复用 `publishTask` 且不改变顶层 run_id 的出现条件。
- Plan 校验与 Depth 共用依赖深度递推，严格路径的未知/后向引用错误与展示路径的忽略语义分别保留。
- 单实现接口逐项复核；没有同时满足“同包唯一实现、无 fake、非跨层端口”的删除项，因此未内联端口。
- B 类 delta spec 已补，`skip_specs` 已移除，strict 校验通过。

## 未达数值目标

- 5.7 未达到：当前 8 行窗口重复率为 internal 24%、gosandbox 16%、gocloudagent 13%、godatabase 14%，没有任何一个区域可据此宣称相对基线下降 8pp。该指标受开工前其他未提交功能代码、新增文件头与窗口位置影响；不合并仅文本相似但知识不同的代码。
- 5.8 分项：`internal` 等价净减 1,301 行，未达到 −1,500…−2,500；`gosandbox` 净减 307、达到 −300；`gocloudagent` 净增 20、未达到 −200；`godatabase` 净减 210、达到 −200。
- `internal` ≥100 行函数从基线 21 个降至 11 个，达到 ≤12；两个 Schema 长函数已完成等价拆分，其他长函数保留领域流程。
- 四个绝对总行目标均未达到；仍需削减 41%–54% 的有效代码，与 proposal 的可达性结论一致。不通过删除必要能力、注释或压缩写法凑数。
- 用户已要求继续推进 5.7 / 5.8；上述实测缺口仍未消除，因此两项不勾选，变更为 44/46，不归档。

## C 类：已按用户选择仅外移 perfbench

- `internal/api/perfbench` 已迁至 `bench/perfbench`，全部 HTTP/DB/KV 场景、报告与 `cmd/perfbench` 入口保留。
- 外移总行数 **1,827**，其中有效代码 **1,496**；这是目录归属变化，不计入简化收益。
- R1 的 perfbench 例外已删除：现在只有 `internal/app` 可以 import `internal/api`。
- 其他 C 类功能全部保留，未删除或外移。

因此 `internal` 当前总行包含「等价简化净减 1,301」与「perfbench 外移 1,827」两部分；不得合并宣称为减码成果。
