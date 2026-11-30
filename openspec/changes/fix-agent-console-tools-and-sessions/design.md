# Design

## Context

现有日志 HTTP API 已提供 `GET /logs` 的 `from` / `to` 与 `GET /logs/stats` 的 `group_by` / 时间窗口，缺口只在 Go SDK、CLI 和技能文档。`internal/sbcli/commands.go` 没有 `log stats`，`cmdLogSearch` 只注册 `level/q/limit`，因此两个报错均发生在宿主 CLI 入口，不需要改服务端日志查询。

会话问题集中在前端：`useThreadNavigation.detachRun` 对固定助手调用 `conv.clear()`，对协作会话却只调用 `collab.detach()`；后者仅关闭连接，`running`、轮次、任务和 `pendingKey` 全部保留。随后 `resumeActiveRun` 以全局 `sending` 为前置条件，旧会话的运行态会让新会话直接跳过恢复。后端幂等查询限定在 `projectID + threadID` 内，跨会话复用键本身不会折叠轮次，但同一会话离开期间完成后，残留键会把下一次发送错误折叠到历史轮次。

空会话的群上下文改造已在 `fix-agent-tag-context-and-routing` 中规划并部分实施：协作会话没有单一 `agent_id`，欢迎页必须读取当前群而不是继续回落通用模块。本变更沿用该方向，只补本需求要求的定时提示和统计数据浏览动作，不重做默认成员解析。

约束：不新增依赖、公开路由、SSE 帧或错误形状；保留 Go SDK 已有公开方法签名；后台轮次生命周期仍由服务端持有。

## Goals / Non-Goals

**Goals:**

- 用现有 HTTP 语义补齐日志 CLI 与技能，使命令可发现、可只读执行、参数可测试。
- 将“关闭前台连接”和“清理前台会话状态”组合成导航边界，同时保证后台运行、同次重试幂等和旧事件隔离。
- 复用进行中的群模式欢迎页，在其上增加定时快捷提示与统计数据浏览路由动作。

**Non-Goals:**

- 不修改日志 API、系统表、轮次状态机、服务端幂等作用域或模型工具协议。
- 不为图表新增 Agent/CLI 后端，不让 Agent 直接写浏览器本地看板配置，也不新增自动选表或自动生成图表的深链协议。
- 不实现多会话同屏展示；目标是多个会话可后台并行，当前选中的会话可独立交互。
- 不重复完成 `fix-agent-tag-context-and-routing` 的群成员、路由或执行矩阵工作。

## Decisions

### 1. 扩展 SDK 而不破坏已有调用方

保留 `Client.SearchLogs(ctx, level, q, limit)` 原签名并委托给新增的带窗口方法；新增日志统计方法返回原始 JSON，与相邻资源方法一致。CLI 层负责 flag 与时长解析，SDK 层只接收已经解析的 `time.Time` 并编码 `from/to/group_by`，避免把命令行语义扩散到公共 SDK。

新增共享的 CLI 时间解析辅助：优先 `time.ParseDuration`，失败后 `time.Parse(time.RFC3339)`；相对值以本次命令的同一个 `now` 计算，输出 UTC。`log search` 增加 `--since`；`log stats` 增加 `--group-by/--since/--until`，只有显式传值时才设置对应查询参数，从而保留服务端默认 24 小时窗口与 30 天上限校验。解析失败、未来下界或起点晚于终点返回 `usagef`，不产生 HTTP 请求。

在 `commandSpecs` 注册 `log stats` 为只读，更新命令快照、只读对账和 Logs 文档的 `readonly` 标注与示例。`log search`/`log stats` 都是查询，不进入破坏性确认列表。

**备选：**直接修改原 `SearchLogs` 签名增加参数。否决，因为 Go SDK 是公开接口，会破坏现有调用方。

### 2. 在协作 composable 增加“清理前台”边界，而非取消后台轮次

为 `useAgentCollaboration` 增加供导航调用的清理方法：先复用 `detach()` 关闭轮次及全部子 run 连接，再重置 `running`、当前 turn/plan、任务 runtime、确认、帧归属、事件序号与 `pendingKey`。`useThreadNavigation.detachRun` 在切换会话、分区、项目和离开页面时同时清理固定助手与协作前台状态。

`start()` 内部仍为同次发送保留 `pendingKey`，底层流的重连也继续复用原 HTTP 请求；只有导航清理或明确终态才丢弃该键。返回会话时，`sending` 已不再受其他会话影响，`resumeActiveRun` 可读取该线程最新轮次并 `refresh/attach`。

在 `openAgentRunStream` 增加关闭标记：`close()` 后不再分发帧、触发结束回调或发起重连，读取循环协作式停止。这样即使旧响应已缓冲一个数据块，快速 A→B 切换也不会把 A 的 token/task/end 写进刚清理后的 B。

**备选 A：**为每个线程在前端长期保存完整 runtime 和连接。否决，当前页面只需一个前台订阅，长期保存会放大内存、连接数和跨项目清理复杂度；服务端已有持久快照与事件回放。

**备选 B：**仅在 `detach()` 中把 `running=false`。否决，残留任务、确认和幂等键仍会串会话，且无法阻止旧连接事件。

### 3. 欢迎页复用群上下文，统计动作走控制台路由

在现有群模式欢迎页上按 `builtinKey` 呈现场景：定时群默认提示补为“创建定时任务”“当前定时任务与下次执行”“最近运行/失败记录”；告警群沿用日志检索与级别统计；固定助手仍走 `promptI18nKeys(module)`。

统计群保留表/KV/对象数据问答提示，并额外渲染一个带独立测试钩子的“生成统计图表”动作。`AgentWelcome` 发出专用事件，`AgentManager` 通过既有 router 跳到 `{ name: 'data-browser' }`；该动作不调用 `pickPrompt`，因此不会写草稿、弹替换确认或创建轮次。文案只放中英文语言包。

数据浏览页已能选择数据库/集合或 SQL 表并生成默认看板，因此本变更只负责入口对接，不编造“已生成某张业务图表”的成功反馈。

**备选：**把“生成统计图表”作为普通提示词发给 Agent，并新增 CLI 图表工具。否决，现有图表是控制台本地交互与展示能力，CLI 无法完成用户所见的前端看板操作，新增后端会扩大协议且仍不能兑现点击即见图表。

## Risks / Trade-offs

- [清理前台状态可能误伤同次发送重试] → 只在导航边界清理 `pendingKey`；保留 `start()` 与底层网络重连的键复用，并分别写测试。
- [全局流关闭标记改变既有 `close()` 时序] → 用 held SSE 响应覆盖关闭后 token/end/重连均不再分发，同时复跑现有 error/end/cancel 测试。
- [与进行中的欢迎页改造触碰同一文件] → 在当前工作树基础上扩展群模式，不回退已有改动；任务先核对现状，只补缺失场景和动作。
- [相对时间测试易受执行时刻影响] → 在同一个命令调用中固定一次 `now`，HTTP 夹具断言时间落在执行前后的合理区间，绝对时间则精确断言。

## Migration Plan

纯代码与内嵌技能文档更新，无数据、配置或 API 迁移。旧 Go SDK 调用方和历史会话不受影响；回滚代码即可恢复旧行为，后台已经创建的轮次不需要补偿。

## 验证策略

- CLI/SDK：httptest 断言 `log search --since` 的 `from`、`log stats` 的 `group_by/from/to`、空窗口默认值、非法输入零请求与退出码；跑只读/命令快照/技能文档对账。
- 会话：模拟 A 运行中切到 B，断言 B 可加载、可发送且键不同；返回 A 可恢复；旧连接关闭后推 token/end 不得污染 B；同次重试仍同键。
- 欢迎页：逐群断言定时/告警/统计内容、固定助手兼容、提示只填草稿；统计动作只跳 `data-browser` 且零 `streamTurn` 调用；中英文 key 同构。
- 完成本变更后跑相关 Go/Vitest 测试、`go test ./packages/...`、架构门禁、前端 `typecheck/test/build`，再按项目门禁跑后端 build/vet/test；真实控制台有模型 profile 时复跑日志统计与 A/B 会话切换。
