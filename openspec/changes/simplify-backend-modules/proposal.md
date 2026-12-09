# Proposal

## Why

`internal/`、`gosandbox/`、`gocloudagent/`、`godatabase/` 能通过构建与架构门禁,但仍有可量化的结构负担。按生产代码(排除 `_test.go`)统计:

| 区域 | 总行 | 注释 | 空行 | 有效代码 | 目标(总行) |
| --- | --- | --- | --- | --- | --- |
| `internal/` | 76,741 | 11,827 | 5,501 | 59,413 | ≤ 50,000 |
| `gosandbox/` | 20,634 | 5,215 | 1,549 | 13,870 | ≤ 15,000 |
| `gocloudagent/` | 16,934 | 2,877 | 1,242 | 12,815 | ≤ 10,000 |
| `godatabase/` | 14,321 | 3,153 | 1,035 | 10,133 | ≤ 10,000 |

本变更用 `skills/simplify-code`(submodule `81347c5`,v2.3.0)的 Refactor 模式、`ultra` 强度,按「先取证、再分类、后动手」推进,不靠删注释或压缩写法凑行数。

**注释保留是硬约束**:注释只能随它所描述的代码一起删除,由 `scripts/comment_guard.sh` 在每个检查点机械校验。注释与空行(`internal` 17,328、`gosandbox` 6,764、`gocloudagent` 4,119、`godatabase` 4,188)因此视为固定成本,所有削减只能来自代码。

## 先说结论:总行目标在等价重构下不可达

注释与空行固定后,总行目标等价于下面的代码行目标:

| 区域 | 现有代码 | 目标下允许代码 | 需削减 | 占比 |
| --- | --- | --- | --- | --- |
| `internal/` | 59,413 | 32,672 | −26,741 | 45% |
| `gosandbox/` | 13,870 | 8,236 | −5,634 | 40% |
| `gocloudagent/` | 12,815 | 5,881 | −6,934 | 54% |
| `godatabase/` | 10,133 | 5,812 | −4,321 | 42% |

取证(见 `design.md`)能证明的等价削减,在四个区域合计约 3–5k 行代码,远小于缺口。把「重复行」按 15–25% 实际可合并估算(经验区间,未经测量),也只到约 8–12k。要接近目标,只能删除功能或移出统计目录,这不是简化,而是范围决策。本变更把它拆成三类交付,并要求每类单独标注:

1. **A 类(等价,可直接做)**:死代码、纯转发层、重复样板、长函数拆分,`skip_specs` 成立。
2. **B 类(需批准)**:收窄导出面、合并单实现接口、表驱动编解码、CLI 命令表。会改变签名或需补测试基础设施。
3. **C 类(范围决策,不计入简化收益)**:`perfbench` 外移、`sbcli`/`cli` 归属、`e2b`/`mcp` 等整块功能是否仍保留。

## What Changes

- 取证先行:每个候选都有实测数字(`go/ast` 引用统计、纯转发检测、单实现接口检测、8 行窗口归一化重复、人工读源码)。取证结果与估算分开写,估算明确标注为估算。
- 按杠杆分类,不按文件均摊:
  - 零引用与仅测试引用的符号(实测 361 + 737 行),
  - 纯转发函数(实测 98 个),
  - 单实现接口(实测 150 个,多数是 `ports.go` 的分层端口,不能一刀切),
  - 样板族:`s.conn()` 124 处、`httpkit.RequireProject` 85 处、`ErrNoRows` 3 行映射 73 处、`sbcli` 的 `need/mustFlags` 93 处,
  - 同构编解码:`gosandbox/proto/codec.go` 60 个函数、714 行成对结构,
  - 同构 CRUD:`godatabase/kv` 五类型。
- 每批开始与结束都跑 `scripts/loc.sh`(行数、需削减代码行占比)和 `scripts/comment_guard.sh`,数字不动即视为该批无效。
- 不做的事:不删注释、不压缩注释块、不弱化或删除测试断言、不为凑行数改写成更密的一行式、不搬目录冒充简化。

## Capabilities

### New Capabilities

(无)

### Modified Capabilities

(无)

A 类不改变对外可见行为,`.openspec.yaml` 保持 `skip_specs: true`。B/C 类任何一项若改变错误文案、HTTP 形状、配置语义、导出签名、字节布局或目录归属,先移除 `skip_specs`、补 delta spec,经批准后再实施。

## Impact

- 受影响代码:`internal/{systemdb,api/*http,sbcli,config,objectstore,observability,agentbridge,agentrun}`、`gosandbox/{proto,host,vm,box,image}`、`gocloudagent/{cli,tools,group,cloudagent,plan}`、`godatabase/{kv,ducklake,filedb,cmd}`。
- 新增脚本:`scripts/loc.sh`(口径与目标)、`scripts/comment_guard.sh`(注释保护)。
- 门禁:`TestArchitectureGate` 基线只降不升;`TestKernelResidueFiles` 在 `internal/api` 顶层文件数变化时同步。
- 文档:删代码时同步更新文件头里的「用法 / 主要符号 / 关键引用」索引(这类注释随代码一起变,不属于删注释)。
- 不影响:系统库 schema、S3 键布局与 manifest、`gocloudagent/group/state.go` 状态机、四个嵌套模块独立性(R9)。
