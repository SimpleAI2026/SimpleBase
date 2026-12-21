# simplify-codebase-round5

第 5 轮简化与优化。**计划 + 经验证的补丁，尚未应用到仓库。** 结论先说：

- **没有达到 −10%~−20% 代码行**，也不可能靠等价清理达到：全部补丁后生产代码净 **+31 行**（`gocloudagent` −0.8%）。越过 −10% 只有整块裁剪（外移 `gocloudagent/cli` 等），需要用户拍板。
- **性能**：同机 `perfbench -suite db -c 8 -n 300`，文档创建 **×92**、文档列表 **×35**、文档更新删除 **×92**、SQL 路径 **×5~×9**，全部用例 0 错误。
- **缺陷**：4 个已验证并附回归测试（`idleClock` 误取消 run、群轮次 panic 带走进程、出站 SSRF 网段缺口、用户库并发写返回 500）；1 个经核实**不该改**（`proc.kill`）。

## 怎么用（弱模型 / 新会话从这里开始）

1. 读 `tasks.md` 的「执行者必读」（6 条），然后**按编号顺序**做任务：每个任务给出要应用的补丁、验证命令、期望结果与失败处理。
2. 补丁在 `evidence/patches/`，用 `evidence/scripts/apply-patches.sh --check | --apply NN | --reverse NN` 操作；**不要手改补丁**。
3. 有 2 个需要你留意的点：`02` 必须与 `03` 一起应用；`05` 有一个产品决策（`100.64.0.1` 从允许改为拒绝），默认选拦，选项见 `tasks.md` T1.3。

## 文件

| 文件 | 内容 |
| --- | --- |
| `proposal.md` | 为什么、11 个补丁一览（含每个的生产行数变化）、目标核算、影响面与风险 |
| `design.md` | 取证方法、行数核算、D1–D7 决策（含被否决的方案）、取证覆盖与缺口、风险表 |
| `tasks.md` | 可逐条执行的任务（做什么 / 验证 / 期望 / 失败怎么办）与需批准项 |
| `specs/data-service/spec.md` | delta：并发写冲突重放与 409；系统库只读热路径缓存的新鲜度与容量上界 |
| `specs/agent-collaboration/spec.md` | delta：空闲计时代数；群轮次 panic 收敛；出站地址防护网段 |
| `evidence/README.md` | 证据目录索引 |
| `evidence/perf.md` | 前后对比表、CPU 归因、被证伪的假设、复现命令 |
| `evidence/dead-symbols.md` | 死代码与未使用测试辅助的取证表、重复扫描结论 |
| `evidence/findings.md` | 缺陷详情、原型自查出的缺陷、已否决项、低置信候选 |
| `evidence/patches/` | 11 个 `git apply` 补丁（01–10 由验证副本生成并逐字节对账；11 为手写文档补丁） |
| `evidence/perf/` | 基线与两次优化后的原始 `perfbench` 报告 JSON、基线 CPU profile |
| `evidence/scripts/` | `apply-patches.sh`、`mkpatches.py`、`fiximports.py`、`deldecl.go.txt`、`deadsyms.py`、`testdead.py`、`loc_dir.sh`、`clones.py`、`uiexports.py` |

`.openspec.yaml` 没有 `skip_specs`：本变更有 3 处外部可见行为变化，必须有 delta spec。
