---
title: OpenSpec 实战：如何先写规格，再让 AI 写代码
order: 2
description: 以 SimpleBase 的真实目录为例，介绍 OpenSpec 的规格驱动开发流程与实践经验。
---
# OpenSpec 实战：如何先写规格，再让 AI 写代码

用 Claude Code、Codex 或 Cursor 写过跨天的功能，大概率会遇到同一类问题：需求只存在于几十轮对话里，改到第十个文件时，最初说好的行为已经没人记得；换个人接手，只能从 diff 里猜意图。

OpenSpec 要解决的就是开头那一段：**在写代码之前，先把「要建什么」变成仓库里的 Markdown 文件**，人和 AI 对着同一份文件说话。

SimpleBase 是一个为 AI 构建的 Serverless 基建（https://github.com/SimpleAI2026/SimpleBase），它的所有涉及 AI 的写代码部分全部采用 `AGENTS.md` + OpenSpec 的规范驱动开发，截至 2026-11-27，这个仓库有 12 份能力基线、7 个已归档变更、7 个在途变更，本文上半部分讲 OpenSpec 本身，实践与补充案例全部取自这套真实目录，而不是假想项目。

项目地址：<https://github.com/Fission-AI/OpenSpec>（MIT，官网 <https://openspec.dev>）

## 它到底是什么

一句话：Spec-driven development（SDD）for AI coding assistants。

它不是代码生成器，也不接管 IDE。它提供三样东西：

- 一套目录约定：`openspec/specs/` 放当前规格，`openspec/changes/` 放在途变更。
- 一个 CLI（`openspec`），负责建骨架、生成给 agent 的指令、校验格式、归档合并。
- 一组 skills，把 CLI 编排成 agent 能直接触发的固定流程。

官方给的五条理念是 *fluid not rigid / iterative not waterfall / easy not complex / built for brownfield not just greenfield / scalable from personal projects to enterprises*。翻成工程语言：不设阶段门，任何产物随时可改；默认你改的是一个已经存在的仓库，而不是从零开始。

和同类方案的差别（官方口径）：GitHub 的 Spec Kit 完备但重，有刚性阶段门、大量 Markdown 和 Python 环境；AWS 的 Kiro 强但锁 IDE 与模型。OpenSpec 只要求一个 CLI 加你本来就在用的编辑器。

## 核心模型

```text
SimpleBase/
├── openspec/
│   ├── config.yaml                       # 项目上下文与产物规则
│   ├── README.md                         # 计划与变更规范唯一入口
│   ├── specs/                            # 现状：12 个能力基线，按限界上下文划分
│   │   ├── platform-architecture/spec.md
│   │   ├── data-service/spec.md
│   │   └── ops-governance/spec.md
│   └── changes/                          # 计划：还没落地的变更
│       ├── add-ops-maturity/
│       │   ├── proposal.md               # 为什么、改什么
│       │   ├── specs/ops-governance/spec.md   # delta：只写行为差异
│       │   ├── design.md                 # 怎么做
│       │   ├── tasks.md                  # 可勾选清单
│       │   └── .openspec.yaml            # schema / created / skip_specs
│       └── archive/
│           └── 2026-11-26-add-row-level-access-control/
```

![OpenSpec 的两份真相：specs 现状与 changes 在途变更](../images/openspec-two-truths.png)

*图：左边 `specs/` 是长期保持的现状，右边每个 change 独占一个目录、可以并行；`archive` 只把 delta 合回主规格，再把变更目录移进 `changes/archive/`。*

两个关键设计决定：

1. **change 里放的是 delta，不是整份 spec。** 只写 `## ADDED Requirements`（以及 MODIFIED / REMOVED / RENAMED），归档时才合进 `specs/`。好处是多个 change 并行时不会互相覆盖同一个 spec 文件。
2. **文件名固定。** proposal / specs / design / tasks 四件套由 schema 定义，CLI 和 agent 按同一套约定读写，不靠 prompt 里「记得先写设计文档」这种口头约定。

需求写法是纯 Markdown，没有专有语法。下面这段不是示意，摘自 SimpleBase 在途变更 `openspec/changes/add-ops-maturity/specs/ops-governance/spec.md`：

```markdown
### Requirement: HTTP 就绪端点

系统 SHALL 提供 `GET /v1/system/readiness`，返回每个关键依赖的 ready 状态与失败原因。
该端点 MUST 无写副作用，依赖全就绪时返回 200，否则返回 503。

#### Scenario: 依赖全部就绪
- **WHEN** 管理员调用就绪端点且系统库等依赖可用
- **THEN** 返回 200 与结构化 ready 列表

#### Scenario: 依赖不可用
- **WHEN** 任一依赖检查失败
- **THEN** 返回 503，指出失败依赖与原因，不泄露凭据或 DSN
```

这个 delta 里并列写着 4 条 ADDED Requirements（保留清理、死表、就绪端点、告警外部通知）；归档时它们才合进 `openspec/specs/ops-governance/spec.md`。

`Requirement` 用 SHALL / MUST NOT 描述行为契约，`Scenario` 用 WHEN / THEN 描述可验证路径。这段文字既是你 review 计划的落点，也是 agent 后续自检的落点。

## 安装与初始化

```bash
npm install -g @fission-ai/openspec@latest    # 需要 Node.js >= 22.20
# 或者
brew install openspec
```

在项目里初始化：

```bash
openspec init --tools codebuddy --scope project
```

`--tools` 接受 30 多个编码工具（claude、codex、cursor、codebuddy、gemini、copilot 等），也可以传 `none` 只用 CLI。以 2.2.0 + codebuddy 实测，它只落这几样：

```text
openspec/config.yaml
openspec/specs/.gitkeep
openspec/changes/archive/.gitkeep
.agents/skills/openspec-*/SKILL.md        # 7 个 skill
.codebuddy/skills/openspec-*/SKILL.md     # 同一份，按工具目录再落一次
```

注意 2.x 的集成载体是 **skills**，不是插件，也不是 MCP；1.x 的 `/opsx:*` 命令体系已经退役。默认装 7 个：总入口 `openspec`，加上 `explore` / `propose` / `apply-change` / `update-change` / `archive-change` / `sync-specs`。另外 6 个（`new` / `continue` / `ff` / `bulk-archive` / `verify` / `onboard`）默认不装：

```bash
openspec config profile    # 切 default / expanded
openspec update            # 把新的 skills 写入各工具目录
```

`openspec update` 在日常里还有另一个用途：团队把 skills 提交进 Git 后，每个项目跑一次，保证本机装的 skill 与仓库里的版本一致。

## CLI 全貌

`openspec -h`（2.2.0）给出的命令，按用途分组：

| 用途 | 命令 |
| --- | --- |
| 初始化与升级 | `init`、`update`、`install` |
| 查看 | `list`、`show`、`view`、`status`、`context`、`doctor` |
| 新建 | `new change`、`change`、`spec` |
| 驱动 agent | `instructions`（artifact / apply / archive） |
| 校验 | `validate --strict` |
| 收尾 | `archive` |
| 定制 | `config`、`schema`、`templates`、`schemas` |
| 多仓与工作视图 | `store`（beta，独立规划仓）、`workset`（纯本地工作视图） |

真正把它和「写文档」区分开的是 `instructions`。CLI 不是给你一份空模板，而是把「这次该写哪个文件、必须包含哪几节、项目有哪些不可违反的约束」生成成一段带标签的指令。下面是在 SimpleBase 仓库里跑 `openspec instructions specs --change add-ops-maturity` 的真实输出（节选，绝对路径缩写为 `…/`）：

```text
<artifact id="specs" change="add-ops-maturity" schema="spec-driven">

<task>
Create the specs artifact for change "add-ops-maturity".
</task>

<project_context>
SimpleBase：单写实例的云端数据库服务（Go 1.25 + Echo v4 + Vue 3）。所有产物用简体中文，change-id 用 kebab-case。

架构范式：战略 DDD + 六边形应用服务。事实来源
openspec/specs/platform-architecture/spec.md；……

新代码落点：有 HTTP/WS/SSH 帧 → api/<context>http；协议原语 → api/httpkit；
多入口复用或跨请求生命周期 → internal/agentrun 或领域包；……

不可违反：不新增第三方依赖、不改 go.mod 之外的构建配置；
不改公开 API 路径 / 错误形状 / SSE 帧格式；系统库只允许 SELECT；……
</project_context>

<dependencies>
<dependency id="proposal" status="done">
  <path>…/openspec/changes/add-ops-maturity/proposal.md</path>
  <description>Initial proposal document outlining the change</description>
</dependency>
</dependencies>

<output>
Write to: …/openspec/changes/add-ops-maturity/specs/**/*.md
</output>

<instruction>
Create specification files that define WHAT the system should do.

A spec is a behavior contract, not an implementation plan.

Avoid in specs:
- Internal class/function names
- Library or framework choices
- Step-by-step implementation details
</instruction>
</artifact>
```

`<project_context>` 逐字来自 `openspec/config.yaml` 的 `context`；`<dependencies>` 要求 agent 写 specs 前重读已经完成的 proposal；`<instruction>` 还会提醒「spec 写可观察行为，不写类名、依赖库和实施步骤」。

加 `--json` 更实用。`openspec instructions apply --change <id> --json` 的核心是三块：`contextFiles`（这次该读哪几个文件）、`tasks`（每条带 `line` 与 `done`）、`progress`。对 `add-ops-maturity` 实测返回 4 个 `contextFiles`、15 条 tasks 与 `progress: {total: 15, complete: 1, remaining: 14}`。agent 不需要猜任务清单在哪儿，也不需要靠上一轮对话记进度。

## 一次完整变更（SimpleBase 实操）

![OpenSpec 一次变更的闭环：从 specs 基线到归档合并](../images/openspec-sdd-workflow.png)

*图：六步闭环与三层分工。`openspec` CLI 负责建骨架、生成 `instructions`、校验和归档，skills 把 CLI 编排成 agent 能触发的固定流程，agent 按指令读写四件套产物；归档时 delta 合回 `specs/`，基线随之更新。*

以 SimpleBase 里真实在途的 change `add-ops-maturity` 为例：它要补生产就绪的四块能力——保留清理、小时聚合、HTTP 就绪端点、告警外部通知；目前四件产物齐全，15 条任务只勾了 1 条。下面六步就是从开档到归档的完整走法。

**第一步，开变更。**

```bash
openspec --version                     # 2.2.0
openspec new change add-ops-maturity --description "补齐生产就绪能力"
# 或者让 agent 触发 /openspec-propose "加 HTTP 就绪端点"
```

仓库 `AGENTS.md` 规定 change-id 用动词开头的 kebab-case，产物按 proposal → specs → design → tasks 依次产出，并且不再新建 `plan/` 目录。

**第二步，看还缺哪件产物。**

```text
$ openspec status --change add-ops-maturity
Change: add-ops-maturity
Schema: spec-driven
Change root: …/openspec/changes/add-ops-maturity
Progress: 4/4 artifacts complete

[x] proposal
[x] specs
[x] design
[x] tasks

All planning artifacts complete!
Next: openspec instructions apply --change "add-ops-maturity" --json
```

刚 `new change` 时四项都是 `[ ]`；四件套写完后就是上面的输出。这一步随时可跑，中途补改 design 也不用重开档。

**第三步，逐件生成。**

```bash
openspec instructions proposal --change add-ops-maturity
openspec instructions specs    --change add-ops-maturity
openspec instructions design   --change add-ops-maturity
openspec instructions tasks    --change add-ops-maturity
```

把输出里的 `<instruction>` 当写作提纲、`<project_context>` 当红线、`<dependencies>` 当必读文件，每写完一件回到第二步看状态。想一次生成全套就用 `openspec-propose` skill。这个 change 的 proposal 里明确写了「不新增第三方依赖（SMTP 用标准库 `net/smtp`，Webhook 用 `net/http`）」「数据迁移只做删除过期行，不改表结构」——这些约束随后会随每次 `instructions` 反复注入，不会写着写着就丢。

**第四步，校验。**

```bash
openspec validate add-ops-maturity --strict
# Change 'add-ops-maturity' is valid
```

这一步只过格式与 delta 章节，不编译代码；代码对不对要靠后面的测试门禁。

**第五步，实施。**

```bash
openspec instructions apply --change add-ops-maturity --json
```

agent 拿到 contextFiles 和未完成任务，按序改代码，每完成一条立刻把 `tasks.md` 里的 `- [ ]` 改成 `- [x]`。真实清单长这样（节选）：

```markdown
## 2. 小时聚合表（legacy A2）

- [x] 2.1 复核 `sys_metric_rollups_hourly` 是否仍零读写，记录证据
- [ ] 2.2 默认移除该表并同步 `schema.go`、`SystemTableCount` 与发布说明

## 3. 就绪端点（legacy H1）

- [ ] 3.1 复用 doctor 检查器实现 `GET /v1/system/readiness`，要求管理员权限

## 5. 验证

- [ ] 5.1 `go test ./internal/systemdb ./internal/alerts ./internal/api ./internal/app` 通过
- [ ] 5.2 `TestArchitectureGate` 通过；新增配置项不写入 YAML 密钥
```

勾选就是进度条。跨天接手不用翻聊天记录，跑一次 `openspec list`（撰写时的输出节选）：

```text
$ openspec list
Changes:
  add-api-preview-modules-and-rate-limit        ✓ Complete
  fix-agent-skill-rejection-and-plan-output     ✓ Complete
  close-legacy-backlog                          6/54 tasks
  add-ops-maturity                              1/15 tasks
  complete-bi-dashboard                         0/12 tasks
  complete-home-starter-delivery                0/14 tasks
  add-godatabase-runtime-refactor               0/25 tasks
```

`openspec/README.md` 里还有一张给人看的「在途变更完成度」核对表：38/38 的 rate-limit 变更写明「架构门禁、前端 1587 用例通过、待归档」，1/15 的 `add-ops-maturity` 写明「仅完成死表复核」，6/54 的 `close-legacy-backlog` 写明已关闭的编号。进度、验证结果、遗留问题都在文件里。

**第六步，归档。**

```bash
openspec archive add-ops-maturity   # 等 15 条勾完再跑
```

`archive` 会做四件事：校验变更、把 delta 合进 `openspec/specs/`、把目录移到 `changes/archive/YYYY-MM-DD-<id>/`、报告合并条数（`Specs to update`、`+ added / ~ modified` 与 Totals）。SimpleBase 已归档的 7 个变更都有账可查，`openspec/README.md` 记着：

| 归档目录 | 合入规范 |
| --- | --- |
| `2026-11-26-add-row-level-access-control` | `specs/identity-access`（+2）、`specs/data-service`（+2） |
| `2026-11-26-add-object-storage-path-access` | `specs/file-sites`（+4） |
| `2026-11-26-refactor-module-simplification` | 无 delta（`skip_specs: true`，纯等价重构） |

`add-ops-maturity` 还没归档，所以这里不放虚构的完成输出：进度表显示 1/15，就说明它还在途。

![归档时 delta 合入主规格的四个步骤与两类结果](../images/openspec-archive-delta.png)

*图：`archive` 的四个动作与两处结果。左侧 change 只写 ADDED / MODIFIED / REMOVED 差异，合并后 `specs/` 更新为新的现状，原目录按日期留档。*

纯文档、纯重构、工具链类变更不写 delta，而是在变更目录的 `.openspec.yaml` 设 `skip_specs: true`（SimpleBase 的做法，见下一节案例）；`-y` 会跳过确认，未完成任务也能归档（但会打 warning）。

### 校验器到底卡什么

这几个边界我逐条试过，值得提前知道：

```text
✗ Requirement 没有 #### Scenario      → ERROR，必须至少有一个场景
✗ 章节名写成 ## Requirements          → ERROR，不是 delta 章节，被忽略
✗ 整个 change 没有任何 delta          → ERROR，提示改用 skip_specs: true
⚠ Requirement 正文没有 SHALL / MUST   → WARNING（RFC 2119 建议），不阻断
⚠ proposal 的 Why 少于 50 字符         → WARNING，不阻断
```

两个容易被忽略的细节：SHALL / MUST 要写在 `### Requirement:` 标题下的第一行，只写在标题里不算；delta 的章节名必须是 `## ADDED/MODIFIED/REMOVED/RENAMED Requirements` 之一，写成 `## Requirements` 会让这条需求被忽略，归档时不会进主 spec。SimpleBase 把 `openspec validate <id> --strict` 写进 `AGENTS.md` 第 6 节，CI 里再补一条 `validate --all --strict`。

## 实战案例：SimpleBase 的 `openspec/` 怎么跑起来

上一节是单个 change 的纵向走法；这一节从仓库视角看，它怎么变成日常开发方式。

**入口只有一处。** `openspec/README.md` 声明本目录是「计划与变更规范的唯一入口」；根 `AGENTS.md` 第 6 节把「新功能、重构或行为变化一律走 OpenSpec」写成硬约束。

agent 开工前先读 `openspec/specs/<capability>/spec.md` 基线，再开 change，不会另起一份只存在于对话里的计划。

**流程固定六步。** 行为变化必须有 delta spec；纯重构 / 工具 / 文档类在 `.openspec.yaml` 设 `skip_specs: true`，不为过校验编造需求：

```bash
openspec --version
openspec new change <动词开头的 kebab-case> --description "…"
openspec instructions <artifact> --change <id>     # proposal → specs → design → tasks
openspec validate <id> --strict
openspec instructions apply --change <id> --json   # 按 tasks.md 实施，逐条勾 [x]
openspec archive <id>                              # delta 合回 specs/
```

**基线按限界上下文切。** `specs/` 下有 12 个能力：`platform-architecture`、`identity-access`、`project-catalog`、`data-service`、`file-sites`、`automation`、`agent-collaboration`、`llm-gateway`、`sandbox`、`ops-governance`、`console-ui`、`dev-experience`。`platform-architecture/spec.md` 是架构事实来源；维护规则要求 spec 只描述可观察行为，不写内部类名、依赖库或实施步骤。例如 `openspec/specs/ops-governance/spec.md`（节选）：

```markdown
### Requirement: 健康检查与指标

服务 SHALL 提供存活与就绪探针；就绪探针 MUST 反映系统库等关键依赖状态，且不得产生写副作用。
```

**三类变更怎么分。** 同一个目录约定容纳完全不同的工作：

| 情况 | 真实例子 | 怎么写 |
| --- | --- | --- |
| 行为新增 | `add-row-level-access-control`（已归档） | proposal 指出「只有登录没有授权」的功能空洞，delta 分别落到 `identity-access`（+2）与 `data-service`（+2）；归档后成为基线 |
| 在途能力 | `add-ops-maturity` | 4 条 ADDED Requirements + 15 条 tasks，按 `[x]` 逐条推进，未做完不归档 |
| 等价重构 | `refactor-module-simplification`、`refactor-ui-simplification` | `.openspec.yaml` 设 `skip_specs: true`；proposal 写清「不改公开 API / 错误形状 / SSE 帧格式 / DDL」，实施记录与对照验证放 `design.md` |

纯重构变更的 `.openspec.yaml` 就是三行，行为变化则没有 `skip_specs`：

```yaml
schema: spec-driven
created: 2026-11-26
skip_specs: true
```

**跨天与多人接手。** 进度分三层：`tasks.md` 的 `- [x]` 是机器读的，`openspec status --json` / `openspec list` 随时重读，`openspec/README.md` 的完成度核对表（2026-11-27 核对）给人看。两个 change 已 38/38、51/51 并注明验证通过、待归档；`close-legacy-backlog` 6/54 记着已关闭的编号。信息都在文件里，不靠聊天记录，也不靠「我记得上次做到哪了」。

**红线怎么真正生效，靠三层。** 第一层是 `openspec/config.yaml` 的 `context`：生成每个产物时注入「新代码落点」「系统库只允许 SELECT」「四个嵌套独立模块不得 import 根模块」这类读代码推不出来的约束。第二层是根 `AGENTS.md` 的常驻规则与验收口径。第三层是代码侧硬门禁：`internal/app/arch_gate_test.go` 的 `TestArchitectureGate`、`CGO_ENABLED=1 go build ./internal/... ./cmd/...` 与 `go vet`、`go test ./...`、`gofmt`、前端 `yarn typecheck && yarn test && yarn build`、`scripts/smoke.sh`。`validate --strict` 只保证规格结构对，行为对不对由这些命令兜底——这正好补上 OpenSpec「只保证结构对」的短板。

**最大的收益是分工明确。** 「为什么做」留在 proposal，「怎么做」留在 design，「做到哪」由 tasks 和 README 核对表记录，「现状是什么」交给 specs。每份文件只管一段，diff 本身就是决策记录；归档把计划变成现状，规格库不会积过期文档。

## 让 agent 真正遵守项目约束

这一节是 OpenSpec 在工程上最有价值的部分：`openspec/config.yaml` 不是一个装饰文件，它的三段内容都会被注进 `instructions`。为了确认注入位置，我临时往 SimpleBase 的配置里加了三处 marker（验证完即移除；仓库正式配置只保留 `context`，`rules` / `operations` 目前还是 CLI 生成的注释模板）：

```yaml
schema: spec-driven

context: |
  PROJECT-CONTEXT-MARKER：所有产物用简体中文。

rules:
  proposal:
    - RULE-MARKER：提案不超过 500 字

operations:
  apply:
    guidance:
      - GUIDANCE-MARKER：每完成一条任务立即勾选
```

对应的注入位置：

- `context` → `<project_context>`，出现在所有 artifact 的指令里
- `rules.<artifact>` → `<rules>`，只出现在对应产物的指令里
- `operations.apply.guidance` → 出现在 apply 指令里

![config.yaml 三段配置注入 agent 指令的路径](../images/openspec-instructions-injection.png)

*图：三段配置各有落点——`context` 进所有产物的 `<project_context>`，`rules.<artifact>` 只进对应产物的 `<rules>`，`operations.apply.guidance` 只在实施阶段的 apply 指令里出现。*

SimpleBase 正式配置的 `context`（节选）：

```yaml
context: |
  SimpleBase：单写实例的云端数据库服务（Go 1.25 + Echo v4 + Vue 3）。所有产物用简体中文，change-id 用 kebab-case。

  架构范式：战略 DDD + 六边形应用服务。事实来源
  openspec/specs/platform-architecture/spec.md；
  约束摘要见仓库根 AGENTS.md「架构规则」与 internal/AGENTS.md。
  新代码落点：有 HTTP/WS/SSH 帧 → api/<context>http；协议原语 → api/httpkit；
  多入口复用或跨请求生命周期 → internal/agentrun 或领域包；外部系统适配 → agentbridge/dbbridge；
  仅装配用 → internal/app 私有。

  不可违反：不新增第三方依赖、不改 go.mod 之外的构建配置；
  不改公开 API 路径 / 错误形状 / SSE 帧格式；系统库只允许 SELECT；
  四个嵌套独立模块（godatabase / gocloudagent / gosandbox / gofunction）不得 import 根模块；
  依赖方向由 internal/app 的 TestArchitectureGate 强制。

  纯重构 / 工具 / 文档类变更在变更目录的 .openspec.yaml 设 skip_specs: true，
  不为通过校验编造需求；行为变化必须有 delta spec。
```

注意这里放的是 agent 读代码推不出来的东西：分层落点、跨模块红线、哪些变更可以不写 delta。能从仓库读出来的事实（模块清单、依赖图）交给 `internal/README.md`，不要塞进 `context` 占窗口。

这带来三个实际收益：

1. **约束只写一次。** 不用每次对话重新交代「不要新增依赖」。agent 生成 proposal 和 tasks 时自动带着它。
2. **不用靠 `AGENTS.md` 承担全部上下文。** 常驻的 `AGENTS.md` 管每轮行为，`context` 只在生成产物时注入一次，两者分工而不是二选一。
3. **纯重构不必编需求。** 在 `.openspec.yaml` 里设 `skip_specs: true`，校验会明确给出 INFO 而不是让你造一条假 Requirement（输出形如）：

```text
Change 'pure-refactor' is valid
ℹ [INFO] file: skip_specs is set in .openspec.yaml: change declares no
  spec-level behavior changes, zero deltas accepted
```

## 和同类方案的差别，以及什么时候不该用

用下来，OpenSpec 真正区别于「让 AI 写个设计文档」的地方是 delta 和归档这两个机制：

- 一个 change 一个目录，天然跟着 feature 分支走；delta 让并行开发不打架。SimpleBase 同时有 7 个在途变更，`specs/` 基线没有被互相覆盖。
- 归档把「计划」转成「现状」，规格库不会变成一堆过期文档。
- 没有阶段门：design 可以后补，tasks 可以边做边加，适合棕地迭代。

它的代价也要说清楚：**它只保证结构对，不保证内容好。** Requirement 写成废话照样能过 `validate`，`- [x]` 勾得虚也一样能归档。所以人的 review 不能省，代码侧的测试与架构门禁也不能省。

以下场景我会建议不用：

- 改文案、修 typo、一次性脚本，写 proposal 的时间比改代码长。
- 需求还在探索，先让 agent 用 `explore` 聊清楚，再开 change。
- 团队没人看 spec，OpenSpec 的价值一半在「人看计划再放手」，全自动 apply 等于没有。

## 实践准则

1. `openspec init --tools <你的工具> --scope project`，把 `openspec/` 提交进 Git；写一份 `openspec/README.md` 当唯一入口。
2. 先只写 `context`，跑两三个 change 之后，再按实际痛点补 `rules`。放分层落点与不可违反的红线，能靠读代码得到的事实别放。
3. 一个 change 只做一件事，change-id 用动词开头的 kebab-case；跨三个模块的改动拆成三个 change。
4. Requirement 写行为（SHALL / MUST NOT），`specs/` 只写可观察行为；接口签名、文件路径和实施步骤留给 design 与 tasks。
5. tasks 每条都要能验证（命令加期望输出），每完成一条立即勾 `[x]`，否则归档时无法判断「做完了」。
6. 纯重构 / 文档 / 工具链变更在 `.openspec.yaml` 设 `skip_specs: true`，别为过校验编需求；实施记录放 `design.md`。
7. CI 跑 `openspec validate --all --strict`；想拦「任务没勾完就归档」，另跑一条 `openspec validate --archived`。
8. 长任务开始实施前清空上下文（官方建议），中途用 `openspec status --json`、`openspec list` 与 README 完成度表重读进度，别靠记忆。
9. 把验收挡在代码侧：`TestArchitectureGate`、build / vet / test / `gofmt`、前端 typecheck / test / build、`scripts/smoke.sh`，必要时跑端到端脚本。`validate` 只管规格结构。
10. 不想上报就 `openspec config set telemetry.enabled false`，或设 `OPENSPEC_TELEMETRY=0` / `DO_NOT_TRACK=1`；它只采命令名与版本号。

## 最后

OpenSpec 没有发明新格式：Requirement 与 Scenario 是行为驱动设计的老写法，proposal / design / tasks 是 RFC 和任务清单的老组合。它的价值在两件事上：

一是**把「对齐」变成 commit**。在 SimpleBase 里，7 个已归档变更的 delta 已经合进 12 份能力基线，在途进度落在 `tasks.md` 的勾选与 README 的核对表上；需求不再是一段段聊天记录，而是一组可以 review、diff、归档的文件。

二是**给 AI 一个确定的读写契约**。`openspec instructions` 告诉它写哪个文件、写哪几节、项目红线是什么；`openspec status` 告诉它还差什么；`openspec archive` 负责把计划变成现状。中间没有一步靠 prompt 猜。
