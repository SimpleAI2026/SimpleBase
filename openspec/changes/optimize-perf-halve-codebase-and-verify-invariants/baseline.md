# Baseline（Phase 0 取证）

测量时间：2026-12-14（CST）。全部数字为**实测**，命令附在每节末尾，可在任意机器重放；机器差异只影响性能绝对值，不影响行数与引用计数。

## 1. 代码体积（口径：生产文件 = 排除 `_test.go`）

| 区域 | 文件 | 总行 | 注释 | 空行 | **代码行** | 测试行 |
| --- | --- | --- | --- | --- | --- | --- |
| `internal/` | 377 | 81,205 | 12,763 | 5,886 | **62,556** | 71,120 |
| `gosandbox/` | 124 | 20,327 | 5,269 | 1,570 | **13,488** | 12,160 |
| `gocloudagent/` | 67 | 14,642 | 2,710 | 1,102 | **10,830** | 6,614 |
| `godatabase/` | 70 | 14,125 | 3,182 | 1,050 | **9,893** | 11,809 |
| `gofunction/` | 60 | 10,249 | 2,254 | 882 | **7,113** | 8,646 |
| **后端合计** | 698 | **140,548** | 26,178 | 10,490 | **103,880** | 110,349 |
| `ui/src/`（ts+vue） | 435 | 53,718 | 3,084 | 3,791 | **46,843** | `ui/tests` 36,739 |

> 测试代码（110,349 行 Go + 36,739 行 TS）与生产代码同量级。**任何"删一半"的讨论都必须先说明删的是生产行还是含测试行**：删除生产代码时其专属测试随之删除属于正常连带，但不构成"测试削弱"。

复现：

```bash
for d in internal gosandbox gocloudagent godatabase gofunction; do
  find "$d" -name '*.go' -not -name '*_test.go' -print0 | xargs -0 cat |
    awk '{t++; l=$0; sub(/^[ \t]+/,"",l); if(l=="")b++; else if(l~/^\/\//)c++} END{print t, c+0, b+0}'
done
```

## 2. 分布（决定削减杠杆落在哪里）

| 区域 | 总行 | 代码行 |
| --- | --- | --- |
| `internal/api`（含 11 个 `*http` 子包） | 43,000+ | ≈35,000 |
| ├ `datahttp` | 7,914 | 6,939 |
| ├ `httpkit` | 1,478 | 973 |
| `internal/systemdb` | 9,955 | 7,587 |
| `internal/app` | 4,488 | 3,414 |
| `internal/agentrun` | 4,313 | 3,222 |
| `internal/auth` | 4,268 | 3,068 |
| `internal/sbcli`（含 `dev_*` 1,628） | 4,178 | 3,495 |
| `internal/config` | 3,451 | 2,609 |
| `internal/catalog` | 2,675 | 1,954 |
| `internal/sandbox` | 2,149 | 1,605 |
| `internal/llmgateway` | 1,389 | 1,025 |
| `gosandbox/vm` | 4,934 | 3,292 |
| `gosandbox/host` | 3,820 | 2,435 |
| `gosandbox/box` | 3,416 | 2,280 |
| `gosandbox/agent` | 2,719 | 1,829 |
| `gosandbox/image` | 2,416 | 1,669 |
| `gosandbox/proto` | 1,458 | 1,034 |
| `gocloudagent/cli`（`group_*` 1,027） | 3,374 | 2,513 |
| `gocloudagent/group` | 2,815 | 2,213 |
| `gocloudagent/acp` | 2,802 | 2,050 |
| `gocloudagent/plan` | 2,141 | 1,806 |
| `godatabase/ducklake` | 4,263 | — |
| `godatabase/kv` | 2,724 | — |
| `godatabase/filedb` | 1,594 | — |
| `gofunction/internal/interp` | ≈5,600 | — |
| `ui/src/components`（310 文件） | 23,920 | — |
| `ui/src/pages`（20 文件） | 6,391 | — |
| `ui/src/services` | 6,125 | — |
| `ui/src/locales`（4 文件，`zh-CN` 2,897 + `en-US` 2,884） | 5,869 | — |
| `ui/src/composables` | 5,585 | — |

最大单文件：`gosandbox/proto/codec.go` 1,028（62 个 `encode*/decode*`）、`internal/agentrun/run.go` 1,025、`internal/api/datahttp/data_handler.go` 972、`internal/systemdb/schema.go` 837、`internal/api/llmhttp/oai_responses.go` 838、`internal/catalog/sql_repository.go` 762、`internal/catalog/service.go` 751、`internal/sbcli/dev_workspace.go` 745、`gofunction/internal/interp/compilefast.go` 715。

## 3. 样板与重复（按生产代码实测，非估算）

| 样板 | 实测次数 / 规模 | 说明 |
| --- | --- | --- |
| `s.conn()` 前置样板 | **66** | 早期计划文档记作 124，含测试；本口径只数生产 |
| `httpkit.RequireProject` 前置样板 | **29** | 早期记作 85，含测试与重复行 |
| `errors.Is(err, sql.ErrNoRows)` 映射 | **123** | 最大样板族 |
| `rows.Scan` 裸调用 | **30** | 与 `queryList` 泛型并存 |
| `httpkit.WriteError` 调用点 | **843** | 错误出口已高度统一，属正面资产 |
| `gosandbox/proto` 编解码 | 62 函数 / 1,028 行 | 成对结构与边界错误文本是 wire 契约 |
| `datahttp/kv_cmd_*.go` | 6 文件 / 1,162 行 | 每命令一份手写解析 |
| `godatabase/kv` | 2,724 行 / 5 类型 | `getMeta`+`validKeys` 骨架重复 4–5 次 |
| `sbcli/dev_*` | 1,628 行 | 与 `sbdev.py` 双写同一套校验 |
| `gocloudagent/cli/group_*` | 1,027 行 | 与 `gocloudagent/group` 端口重复编排 |
| `filedb/remote*` + `ducklake/syncer*` | ≈2,000 行 | 两套同构远端快照/水位/修剪状态机 |

## 4. 零引用符号（`go/ast` + `go/scanner` 单遍统计，5 个模块）

结果：顶层声明 5,254 个，**零引用 52 个、仅测试引用 60 个**。按目录：

| 目录 | 零引用 | 仅测试引用 |
| --- | --- | --- |
| `internal/systemdb` | 8 | 10 |
| `internal/objectstore` | 4 | 3 |
| `internal/datasource` | 4 | 0 |
| `internal/e2bproto` | 3 | 0 |
| `internal/api/datahttp` | 2 | 0 |
| `gocloudagent/mcp` | 11 | 2 |
| `gosandbox/image` | 4 | 3 |
| `gofunction/importer` | 0 | 9 |
| 其余 25 个目录 | 各 0–3 | 各 0–6 |

注意两点（避免把噪声当收益）：
1. 多数零引用是**状态常量**（如 `TurnStatusCompleted`、`MessageKindAgent`），代码按字符串比较而非常量，删除前必须确认不是协议值清单。
2. 同名声明会互相计数，本统计只用于判断**规模**：52 + 60 个符号按均长 10–15 行估算约 **700–1,100 行**，不足以支撑"死代码削减数千行"的说法。

Wave 1 的协议保留清单（即使静态零引用也不得直接删除）：

- 路由、状态与 wire 值：`VectorSearchRoutePath`、`ExitOOM`、`FileTypeUnspecified`、`ContentTypeUnary`、`StatusOpening/Closing/Closed/Recovering`、SystemDB 的 `TurnStatus*` / `MessageKind*` / `Task*` / `TurnInitiator*`。
- 持久化标识与持久化级别：`InternalTablePrefix`、`DurabilitySyncedS3`。
- MCP / Agent 错误码：`CodeTimeout`、`CodeToolError`、`CodePolicyUnavailable`、`CodeConfirmation*`、`CodeWriteNotAllowed` 及 ACP/Agent 哨兵。
- 公开扩展点：gofunction importer 构造器与 `HostRows`、对象存储内存实现、沙盒镜像配置类型、数据源策略辅助。它们须由单独的 API 弃用变更处理，不计入本变更死代码收益。

脚本：`.session_tmps/<session>/deadcode.go`（一次性取证，不入库）。

## 5. 跨模块耦合事实（约束重写边界）

| 事实 | 结论 |
| --- | --- |
| 根模块 `internal/`、`cmd/`、`packages/`、`bench/` **零引用** `gofunction/value` | `value` 层可自由重构（Tagged Union 重写不需要跨模块改调用方） |
| `godatabase/kv` 被宿主 **7 个生产文件** 引用（`internal/app/{app,assemble_api,gofunction_host}.go`、`datahttp/kv_*.go`、`httpkit/errors.go`） | 只允许**内部**重构，导出签名与错误形状必须保持 |
| 根模块引用 `gocloudagent/*`：`cloudagent` 72 处、`group` 29、`agentcore` 22、`mcp` 17、`plan` 13、`acp` 9、`cli` 1 | `cli` 仅 1 处引用（`gocloudagent/cli_entry.go` 门面），可大幅收缩 |
| `gocloudagent/docs/{eino-guide,pi-guide}.md` | 109,784 + 87,536 字节；**已淘汰引擎文档**，删除只减文档不减代码行 |

## 6. 性能基线与门禁实测

取证环境：Apple M4 Pro、14 CPU、GOMAXPROCS=14、darwin/arm64、Go 1.26.1；UI 使用 Node 25.8.0、Yarn 4.17.0。所有用例先预热 50 次，`-n 500 -d 2s`，同机独立实例连续跑两轮。报告保存在 `perf-baseline/run{1,2}/2026-12-14/`，包含 P50/P95/P99、RPS、错误码直方图与阶段占比。

| 用例 | 并发 | RPS 第1轮 | RPS 第2轮 | 波动 | P95 ms | P99 ms | 错误 1/2 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| HTTP-SELECT1 | 8 | 2919.7 | 2899.0 | 0.71% | 3.72 | 4.42 | 0/0 |
| HTTP-LISTDB | 8 | 631.1 | 636.7 | 0.88% | 14.08 | 14.51 | 0/0 |
| HTTP-HEALTH | 8 | 4644.0 | 4620.7 | 0.50% | 1.91 | 2.14 | 0/0 |
| HTTP-SELECT1 | 32 | 2769.9 | 2862.4 | 3.34% | 26.03 | 38.19 | 0/0 |
| HTTP-LISTDB | 32 | 627.5 | 630.8 | 0.51% | 110.64 | 167.10 | 0/0 |
| HTTP-HEALTH | 32 | 5171.2 | 5374.6 | 3.93% | 11.20 | 14.94 | 0/0 |
| DB-INSERT | 8 | 2590.3 | 2812.5 | 8.58% | 4.52 | 5.60 | 0/0 |
| DB-SELECT | 8 | 2915.6 | 2912.9 | 0.09% | 3.73 | 4.45 | 0/0 |
| DB-UPDATE | 8 | 2995.5 | 2993.7 | 0.06% | 3.72 | 4.44 | 0/0 |
| DB-DELETE | 8 | 1472.5 | 1478.5 | 0.40% | 6.94 | 9.10 | 0/0 |
| DB-BATCH | 8 | 2316.0 | 2358.6 | 1.84% | 4.35 | 5.26 | 0/0 |
| DB-DOC-CREATE | 8 | 107.0 | 107.6 | 0.59% | 79.59 | 99.72 | 0/0 |
| DB-DOC-LIST | 8 | 224.9 | 224.8 | 0.05% | 38.32 | 39.89 | 0/0 |
| DB-DOC-UPDATE-DELETE | 8 | 31.1 | 32.6 | 4.86% | 271.00 | 278.04 | 1/1 |
| DB-INSERT | 32 | 2821.6 | 2809.5 | 0.43% | 24.29 | 34.17 | 0/0 |
| DB-SELECT | 32 | 2815.3 | 2825.2 | 0.35% | 24.93 | 36.26 | 0/0 |
| DB-UPDATE | 32 | 2820.1 | 2807.5 | 0.45% | 24.93 | 34.42 | 0/0 |
| DB-DELETE | 32 | 1430.0 | 1420.7 | 0.65% | 41.36 | 53.59 | 0/0 |
| DB-BATCH | 32 | 2655.8 | 2642.9 | 0.49% | 22.17 | 30.10 | 0/0 |
| DB-DOC-CREATE | 32 | 90.4 | 91.6 | 1.33% | 516.83 | 635.39 | 0/0 |
| DB-DOC-LIST | 32 | 185.0 | 189.3 | 2.32% | 295.93 | 353.28 | 0/0 |
| DB-DOC-UPDATE-DELETE | 32 | 28.2 | 28.4 | 0.55% | 1534.37 | 1674.47 | 0/1 |
| KV-SET | 8 | 2181.7 | 2199.8 | 0.83% | 4.32 | 5.34 | 0/0 |
| KV-GET | 8 | 2852.2 | 2831.4 | 0.73% | 3.74 | 4.39 | 0/0 |
| KV-HSETALL | 8 | 2768.5 | 2712.2 | 2.03% | 3.86 | 4.74 | 0/0 |
| KV-INCR | 8 | 1790.6 | 1815.9 | 1.41% | 4.91 | 5.64 | 0/0 |
| KV-DEL | 8 | 1187.7 | 1166.0 | 1.82% | 7.50 | 9.75 | 0/0 |
| KV-SET | 32 | 2243.0 | 2229.4 | 0.61% | 16.00 | 23.32 | 0/0 |
| KV-GET | 32 | 2726.5 | 2821.6 | 3.49% | 25.62 | 45.65 | 0/0 |
| KV-HSETALL | 32 | 2846.9 | 2789.7 | 2.01% | 23.77 | 34.36 | 0/0 |
| KV-INCR | 32 | 1734.3 | 1787.6 | 3.07% | 22.68 | 28.78 | 0/0 |
| KV-DEL | 32 | 1141.6 | 1247.5 | 9.27% | 39.05 | 56.78 | 0/0 |

- 32 个“用例 × 并发”组合的 RPS 波动全部 ≤10%，最大为 `KV-DEL c=32` 的 **9.27%**。P95/P99 取第 1 轮；`DB-DOC-UPDATE-DELETE` 每样本 4 请求、`KV-DEL` 每样本 2 请求，表内延迟保持报告原始复合样本口径。
- `DB-DOC-UPDATE-DELETE` 出现少量 `TransactionContext Conflict`，两轮错误数分别为 1/1（c=8）与 0/1（c=32）；错误码与计数保留在 JSON 中，不按零错误宣称。
- 初次取证时首登被 `423 must_change_password` 阻断，且没有 baseline 对比模式。现已完成初始改密与重登、版本化汇总 JSON、`-baseline` / `-max-regress` 和 setup 失败非零退出；真实对比命令已通过。

`gofunction` 全量解释器基准执行两遍（`-benchtime=1s -count=2`），完整输出见 `perf-baseline/gofunction-bench.txt`：

| 基准 | 第1轮 | 第2轮 | 内存 / 分配 |
| --- | ---: | ---: | ---: |
| `BenchmarkExecFib18` | 1,022,926 ns/op | 1,023,046 ns/op | 604 / 601 B/op；7 allocs/op |
| `BenchmarkNativeFib18` | 5,584 ns/op | 5,450 ns/op | 0 B/op；0 allocs/op |
| `BenchmarkBuildProgram` | 29,219 ns/op | 28,192 ns/op | 39,176 / 39,164 B/op；623 allocs/op |
| `BenchmarkExecArithLoop` | 157,769 ns/op | 156,772 ns/op | 29,752 B/op；1,829 allocs/op |

`ExecFib18` 当前约 **1.023ms**，后续 ≤0.7ms 目标的基线使用本表；历史 `gofunction/bench_report.md` 的 1,779,489 ns/op 仅作旧记录。

UI `yarn build` 通过，耗时 6.72s，完整输出见 `perf-baseline/ui-build.txt`。主 chunk `index-Cn3zYAku.js` 为 **1,108.29 kB**（gzip 408.59 kB），后续 ≤50% 目标为 **554.15 kB**；`GoFunctions-iKbAl4QR.js` 为 2,692.80 kB。构建仍报告大 chunk 与 store 动静态混合引用警告。浏览器 LCP 与列表帧时间本轮未采集，不作为已完成指标。

复现命令：

```bash
for run in 1 2; do
  for suite in http db kv; do
    for c in 8 32; do
      go run ./cmd/perfbench -suite "$suite" -c "$c" -n 500 -d 2s \
        -out "openspec/changes/optimize-perf-halve-codebase-and-verify-invariants/perf-baseline/run${run}"
    done
  done
done
(cd gofunction && GOWORK=off go test ./internal/interp -run '^$' -bench . -benchmem -benchtime=1s -count=2)
(cd ui && yarn build)
```

## 7. 削减可达性算术（为什么"删一半"需要分档承诺）

以第 1 节 **103,880 行后端生产代码 + 46,843 行前端代码 = 150,723 行**为分母：

| 档位 | 内容 | 后端 | 前端 | 合计削减 |
| --- | --- | --- | --- | --- |
| **T1 等价削减** | 死符号 0.7–1.1k、别名/薄转发 1k、表驱动（systemdb −3k、config −1.4k、kv −1k、codec −0.75k、kv_cmd −0.75k、httpkit 等 −0.8k）、结构合并（syncx −1.2k、dev 双写 −1.5k、cli group −0.5k、sandbox 去重 −1k、oai dto −0.5k） | −14k ~ −16k（−15% ~ −17%） | −14k（−30%） | **≈ −20%** |
| **T2 整块功能移除（需批准）** | `sbcli dev` 工具链 −3.5k、`gocloudagent/cli` −2.5k、E2B 兼容层 −2.0k、内置 MCP 桥 −1.2k、`gosandbox/image` −1.7k、`gosandbox` 单平台驱动 −1.5k | 再 −12k（累计 −28% ~ −30%） | — | **≈ −29%** |
| **T3 产品面裁剪（需产品决策）** | 沙盒模块整体 13.5k、KV 命令层 1.2k、LLM OpenAI 兼容出口 2.6k、集合传输/向量检索等 | 再 −19k（累计 −48% ~ −50%） | — | **≈ −50%（此时已不是"不破坏功能"）** |

这与 `openspec/changes/simplify-backend-modules` 的取证结论一致（等价改写只能覆盖需求缺口的 9%–13%）。本变更按 T1 作为**硬承诺**，T2/T3 作为**需显式批准的决策项**，见 `design.md` 与 `tasks.md`。
