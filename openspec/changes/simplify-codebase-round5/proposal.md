# Proposal

## Why

第 5 轮的目标是在 `gocloudagent` / `internal` / `ui` 上削减 10%~20% 代码、显著提升性能并修复 `gocloudagent` 缺陷。本轮先取证再立项，并把每一项改动在**隔离副本**里真正做出来、跑过全量测试、再固化成补丁。取证结论有三条：

1. **−10%~−20% 代码行无法靠等价清理达到。** 已验证的清理合计只能让 `gocloudagent` 净降 0.8%；第 4 轮留下的两个最大 Propose 项（`llmhttp/oai_responses.go`、E2B 层）经核实不能删。要越过 −10% 只有整块裁剪（外移 `gocloudagent/cli`，1,569 行）这类需要用户拍板的产品决策。
2. **性能有数量级的收益，而且它不在「写得啰嗦的代码」里。** 文档读写路径每个请求触发 4 次未缓存的系统库查询，占 CPU 的 91%；补上短 TTL 缓存后，同机 `perfbench` 实测：文档创建 ×92、文档列表 ×35、SQL 路径 ×5~×9。
3. **取证本身挖出了真缺陷。** 4 个已验证缺陷（`idleClock` 误取消 run、群轮次 panic 带走进程、出站 SSRF 网段缺口、用户库并发写返回 500）；另 1 个看起来像缺陷的（`proc.kill`）经核实**不该改**。

基线（`./scripts/loc.sh`，2026-12-19，生产代码行）：`gocloudagent` 10,711 · `internal` 60,238 · `ui/src` 45,886，三者合计 116,835；−10% ≈ 11,700 行。

## What Changes

本变更由 11 个补丁组成（`evidence/patches/`，每个都已在隔离副本上通过全量测试并与原工作树逐字节对账）：

| 补丁 | 类别 | 内容 | 生产代码行 |
| --- | --- | --- | ---: |
| 01 | 工具 | `perfbench` 增加 `PERFBENCH_PROFILE_DIR`（cpu / block / mutex profile） | +20 |
| 02 | 性能 | 系统库热路径读缓存：`GetProject`、`GetProjectSetting`、`ListFunctionTriggers`、集合 schema 负缓存；`queryCache` 增加 `Delete` 与在途失效保护、条目上限；共享查询脱离调用方取消 | +135 |
| 03 | 缺陷 | BUG-DATA-01：用户库并发写冲突有界重放；耗尽后 409 `write_conflict`；非事务批处理不重放 | +45 |
| 04 | 缺陷 | BUG-GCA-01：`idleClock` 旧定时器误取消 run | +3 |
| 05 | 缺陷 | BUG-GCA-03：`IsBlockedIP` 补特殊用途网段与 NAT64（**有一个产品决策点**）；删无人使用的 `GuardDialContext` | +18 |
| 06 | 缺陷 | BUG-GCA-04：`Engine.execute` 的 panic 收敛为 `internal_panic` 轮次失败 | +6 |
| 07 | 清理 | gocloudagent 死代码（13 个函数中真删 7 个、挪 6 个进 `_test.go`）与 3 个 staticcheck 小项 | −111 |
| 08 | 清理 | internal 零引用函数 7 个 | −63 |
| 09 | 清理 | `SSEWriter` 死字段与失真头注释、S1002、已弃用的 `strings.Title` | −2 |
| 10 | 清理 | 70 条未使用的测试辅助（U1000） | 0（测试 −560） |
| 11 | 文档 | `docs/data/sql.md`、`docs/sdk/go-errors.md` 补 `409 write_conflict` | — |

**目标核算（诚实口径）**：全部补丁后 `gocloudagent` −84（−0.8%）、`internal` +71（+0.1%）、`godatabase` +44（+0.5%），生产代码**净 +31 行**。增加的是缓存、重放与缺陷修复的必要代码（含上限与失效保护）；删除的是真正不可达的代码。验收口径是「缺陷与性能项闭环、同机前后倍数、全量测试与架构门禁通过、不为指标删注释或弱化测试」，**不是百分比**。

**不变**：公开 API 路径、SSE 帧、权限与系统库保护、依赖与锁文件、`arch-baseline.txt`（只降不升）、`TestKernelResidueFiles` 清单。**会变的外部可见行为**只有三处，都有 delta spec：并发写冲突的 500 → 409 `write_conflict`（`data-service`）；只读热路径缓存的新鲜度上界（`data-service`）；出站地址防护覆盖更多网段（`agent-collaboration`）。

**需用户批准、默认不执行**（`tasks.md` §6）：整体外移 `gocloudagent/cli`（1,569 行）；`sandbox/sshd`、`datasource` 的使用面调查；UI 死代码深扫；其余系统库按请求查询的剖析。

**已核实不做**：删 `oai_responses.go`、剥 E2B 层、缓存 `ensureCollection` / `checkUnique`、给 `proc.kill` 加 `exited()` 守卫、UI 三层镜像通用化（理由与证据见 `evidence/findings.md`）。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `data-service`：新增「用户库并发写冲突的有界重放与 409 归类」「系统库只读热路径缓存的新鲜度与容量上界」两条要求。
- `agent-collaboration`：新增「空闲计时只响应当前一轮定时器」「群轮次后台执行的 panic 收敛为轮次失败」「外部 MCP 出站地址防护覆盖特殊用途网段」三条要求。

## Impact

- **代码**：`gocloudagent/{cloudagent,group,mcp,acp,agentcore,plan}`；`godatabase/{errmatch.go,runtime.go,registry/handle.go}`；`internal/{systemdb,catalog,collection,datasource,api/httpkit,api/iamhttp,agentbridge}`；`cmd/perfbench`。
- **测试**：新增 21 条用例（回归 / 并发 / 容量上界 / 突变验证见 `design.md`）；删除与已删代码一一对应的专属测试与 70 条未使用辅助，不弱化其余断言。
- **文档**：`docs/data/sql.md`、`docs/sdk/go-errors.md` 各一行。
- **不触及**：`go.mod` / `go.sum` / `package.json` / 锁文件、`route_docs.json`（无新路由）、`internal/app/testdata/arch-baseline.txt`。
- **风险**（详见 `design.md` §5）：缓存带来最长 5 秒的跨实例可见延迟（只读副本读不到另一实例刚写的设置 / 集合 / 触发器）；05 推翻一条既有的 `100.64.0.1` 允许断言；补丁按取证时的工作树生成，目标文件变化后会 `FAIL`。
