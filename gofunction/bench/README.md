# gofunction HTTP 服务性能示例

演示 SimpleBase 的典型生产形态：**HTTP 接入层（本目录用标准库 `net/http`，避免给独立模块引入 echo 依赖），云函数脚本
（gofunction 解释器执行）承载业务逻辑**，并与同等逻辑的原生 Go 实现
做性能对照。

## 三组有性能代表性的负载

| 负载 | 代表场景 | 脚本函数 |
|---|---|---|
| Compute | 递归 fib(22)，纯 CPU 解释执行开销 | `Compute(n int) int` |
| JSON | 订单校验汇总：json.Unmarshal + 遍历 + 浮点比较，真实业务形态 | `JSON(order string) string` |
| Text | 50 行日志解析聚合：字符串切分/拼接/map，IO 服务常见 | `Text(logs string) string` |

## 三条对照路径

| 路径 | 说明 |
|---|---|
| `POST /native/*` | 原生 Go 编写的同逻辑 handler（性能上限基准） |
| `POST /bench/*` | 脚本经 `RunJSON` 执行（生产调用路径，含每请求 BuildProgram + JSON 绑定） |
| `POST /inproc/*` | 脚本函数进程内直调（剥离 HTTP 开销，测解释执行净耗时） |

另有 `GET /payload/json`、`GET /payload/text` 输出压测负载
（由 Go 侧按脚本同款算法生成，保证校验路径可命中）。

## 运行

```bash
cd gofunction   # 本目录属于 gofunction 独立模块，须在模块根执行
go run ./bench
# gofunction bench server on http://127.0.0.1:8091
```

## 性能测试

### 1. 进程内基准（剥离 HTTP，纯逻辑对照）

```bash
go test -run='^$' -bench=. -benchmem ./bench
```

> 下表是 2026-09-19 **改造前**的历史数字，仅作对照。`accelerate-gofunction-interpreter` 改造后的同口径实测
> （分层倍数、分配数、未达标项）见 [`../bench_report.md`](../bench_report.md) 的「v7 加速改造」一节，复测命令见本文末「性能门禁口径」。

2026-09-19 实测（Apple M4 Pro）：

| 基准 | ns/op | allocs/op |
|---|---|---|
| NativeFib22 | 38,714 | 0 |
| ScriptFib22（预编译直调） | 12,800,485 | 21 |
| RunJSONFib22（全链路） | 13,415,863 | 6,592 |
| NativeJSON | 133 | 3 |
| ScriptJSON | 74,628 | 1,617 |
| NativeText | 15,984 | 258 |
| ScriptText | 189,366 | 4,068 |

结论：
- **CPU 密集（fib22）**：解释执行约为原生的 **1/330**（12.8ms vs 38.7μs），
  符合 gofunction 基准报告的 ~330x 差距；分配 21 次（几乎全部来自
  编译期一次性开销，运行期分配已被 P3 优化压到零）。
- **JSON 业务**：脚本含 `json.Unmarshal`（原生反射执行，非解释），
  差距缩至 **~560x → 74.6μs vs 0.13μs**；注意脚本版本额外含
  Unmarshal 步骤，严格同逻辑对照应看 Text。
- **文本处理**：纯解释路径 **~12x**（189μs vs 16μs）——字符串/切片/
  map 的 SSA 降级形态（Split/Fields 为原生调用）占比高，
  解释器优势场景。
- **RunJSON 全链路**仅比预编译直调慢 ~5%（13.4ms vs 12.8ms），
  每请求 BuildProgram 成本 ~0.15ms 可忽略；
  但每请求编译产生 ~6.5k 分配，生产应复用 Program（如 inproc 路径）。
  **v6.5 更新**：RunJSON 已内置 LRU 编译缓存（同源码命中后 fork +
  init 重放，分配 1133 → 377，短脚本场景命中 19μs vs 未命中 59μs），
  `/bench/*` 与 `/inproc/*` 的编译开销差距大幅缩小；内存敏感场景用
  `gofunction.SetProgramCacheLimit(n)` 调节或关闭（默认 128 项）。

### 2. HTTP 压测（HTTP 全链路）

```bash
ab -t 15 -c 8 -q http://127.0.0.1:8091/native/compute
ab -t 15 -c 8 -q http://127.0.0.1:8091/inproc/compute
ab -t 15 -c 8 -q http://127.0.0.1:8091/bench/compute
curl -s http://127.0.0.1:8091/payload/text > /tmp/logs.txt
ab -t 15 -c 8 -q -p /tmp/logs.txt http://127.0.0.1:8091/native/text
ab -t 15 -c 8 -q -p /tmp/logs.txt http://127.0.0.1:8091/inproc/text
ab -t 15 -c 8 -q -p /tmp/logs.txt http://127.0.0.1:8091/bench/text
curl -s http://127.0.0.1:8091/payload/json > /tmp/order.json
ab -t 15 -c 8 -q -p /tmp/order.json http://127.0.0.1:8091/{native,inproc,bench}/json
```

2026-09-19 实测（ab，15s，并发 8）：

| 端点 | RPS | 单请求均值 |
|---|---|---|
| /native/compute | 15,504 | 0.52ms |
| /inproc/compute | 69 | 116.6ms |
| /bench/compute | 66 | 120.7ms |
| /native/json | 16,522 | — |
| /inproc/json | 13,976 | — |
| /bench/json | 5,648 | — |
| /native/text | 14,928 | — |
| /inproc/text | 7,969 | — |
| /bench/text | 4,013 | — |

结论：
- **短逻辑脚本**（json/text）经 echo 全链路后仍有 **2.4k~14k RPS**，
  与 native 的差距被 HTTP 框架开销大幅稀释（text 场景仅 ~1.9x）。
- **CPU 密集脚本**（compute fib22）吞吐完全由解释执行主导，
  HTTP 层开销可忽略（69 vs 66 RPS）。
- 生产建议：**高频调用必须复用编译产物**（`/inproc/*` 形态），
  `/bench/*` 的每请求编译在 fib22 场景无感，但在短脚本场景
  （text/json）是 2~3x 吞吐损失的主要来源。
  **v6.5 后**：`/bench/*`（RunJSON 路径）已自动命中编译缓存，
  该差距预期收窄；如需复测对照，直接重跑本节 ab 命令即可。

## 顺带发现并修复的引擎缺陷

冒烟暴露 `runRange` 只实现了 map 路径：`for range string` 误走
`MapKeys` panic（SSA 对 string/slice 的 range 也走 Range/Next 协议）。
已按 Kind 分派修复并加回归测试
（`gofunction/internal/interp/valuecache_test.go: TestRangeStringSliceMap`）。

`accelerate-gofunction-interpreter` 的差分对拍与金标又暴露并修复了这些既有缺陷（均有回归用例）：
移位计数 ≥ 64 或为负、`recover()` 在无 panic 时返回非 nil、`a[0], a[1] = a[1], a[0]` 的读取别名、
循环里 Phi 换位 / 轮转（`a, b = b, a`）、`for range` 字符串的键误给 rune 序号（应为字节偏移）、
`for range` map 产出遍历中已删除的键、脚本无限递归杀死整个进程（现在返回深度超限错误）。
仍未修复的既有缺陷：自引用结构体类型使进程 fatal，`typeCache` 无上限（见 `report.md`）。
## 性能门禁口径（`accelerate-gofunction-interpreter`）

解释器优化的验收不看上面的历史数字，只看**冻结基线**与同机重跑的对比。基线、环境、复现方法与既有问题见
`openspec/changes/accelerate-gofunction-interpreter/baseline.md`，原始数据在同目录 `perf-baseline/`。

### 分层

| 层 | 基准 | 说明 |
| --- | --- | --- |
| A | `ExecArithLoop`、`ExecCall100`、`ExecGcdLoop`、`ExecNestedLoop`、`ExecFloatLoop` | 标量热循环与小函数，头条门禁 |
| B | `ExecFib18`、`ExecMethod100`、`ExecClosure100` | 递归与分派 |
| C | `ExecSlice100`、`ExecMap100`、`ExecString100`、`ExecExternal100` | 内建容器、字符串、宿主调用 |
| D | `RunJSONCacheHit`、`RunJSONCacheMiss`、`BuildProgram` | 端到端与编译期成本 |

分层登记在 `compare.py` 顶部；基准函数名不改，避免破坏历史引用。

### 口径

1. **每项至少 5 次运行取中位数**，加速比 = 基线中位数 / 新中位数。
2. **噪声规则**：同一代码、同一侧、同一基准的 5 次运行极差不超过中位数的 10%（`--check-noise` 检查）。超过则数据作废，在安静的机器上重跑；同机两次重跑的**中位数**偏差不超过 10%。
   `BuildProgram` 与 `RunJSONCacheMiss` 每次迭代都重新编译，极差天然偏大（实测 12–15%），按中位数判定，`compare.py` 对它们的噪声警告属预期。
3. **进程隔离**：Exec 组、`BuildProgram`、`bench/` 包、`RunJSONCacheMiss` 各用独立进程（`run_baseline.sh` 已固化），并对每次都编译的两项使用固定迭代数（`Nx`）。
   原因是每次编译都会产生大量一次性分配，且 `typeCache`（以 `go/types` 类型对象为键、只增不删的进程级表，见 `baseline.md` §4.1 与 `report.md`）仍未做上限；
   改造前连 `programRegistry` 也永久持有整套 SSA（已在任务 2.1 修复），同进程里先跑它们曾让后面的基准背着几 GB 无法回收的堆。
   `RunEndToEnd`、`ExecutorExecute`、`PoolParallelExecute` 同样每次都编译，`-count=5` 下实测把测试进程推到 13 GB 以上，因此不进入门禁，只在 `-count=1` 下作参考。
4. 测量期间机器保持安静：不要同时编译、跑测试或开启其他重负载（`run_baseline.sh` 会在 `env.txt` 记录 load）。

### 命令

```bash
# 在仓库任意位置执行；约 6 分钟
gofunction/bench/run_baseline.sh /tmp/gf-new

# 对照基线并判定门禁（--gate: none|stage1|spike|stage2|stage3|final）
python3 gofunction/bench/compare.py \
  --base openspec/changes/accelerate-gofunction-interpreter/perf-baseline/*.txt \
  --new  /tmp/gf-new/*.txt --gate stage2

# 只检查某份输出的噪声
python3 gofunction/bench/compare.py --check-noise /tmp/gf-new/interp-exec.txt

# compare.py 自身的单元测试（在 gofunction/ 下）
python3 -m unittest discover -s bench -p 'test_compare.py'
```

门禁判定：`none` 只打印对照表；`stage1`（阶段性进度线）、`spike`（go/no-go）、`stage2`（Tier A/B）、`stage3`（再加 Tier C）、`final`（再加端到端）。
缺少任一所需基准一律判失败，不能因为没跑就当通过。退出码 0 通过、1 失败、2 用法错误。
