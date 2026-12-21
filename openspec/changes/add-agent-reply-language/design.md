# Design

## Context

- 平台提示词里唯一的语言规则是 `- Answer in the user's language.`（`internal/agentbridge/modules.go:56`、`internal/agentbridge/prompt.go:61`），没有更强的约束，也没有服务端可注入的位置。
- 指令由 `PromptParts` 组装：`AssembleInstruction` 依次拼「平台规则 / 能力段 / 模块模板 / 助手提示词 / 技能 / 项目环境 / 快照」，空段落自动跳过（`gocloudagent/cloudagent/prompt.go:36`），所以新增一段可选段落不需要改动拼接逻辑。
- 控制台语言状态在 `ui/src/stores/settings.ts`（`setLocale` → i18n + `<html lang>`），白名单是 `LOCALES = ['zh-CN','en-US']`（`ui/src/locales/index.ts:18`）。
- 三个运行入口：`POST /agent-threads/:threadID/runs`（`createRunBody`）、`POST /agent-threads/:threadID/turns`（`createTurnBody`）、`POST /agents/:agentID/runs`（匿名 body 结构）；分别落到 `DirectRunInput`、`TurnInput`、`AgentRunInput`。
- 运行上下文目前只有 `ProjectID / Principal / Skills / RunID / ThreadID / Headless / Writable / IdentityMode / Emit / PlanningTools`（`internal/agentbridge/context.go:41`），没有语言位；`buildInstruction` 只从 `req.Agent` 与 `rc` 取值。
- 现有 CORS 允许头是 `Authorization, Content-Type, X-Request-Id`（`internal/config/defaults.go:63`）；`Accept-Language` 属于 CORS 安全列表请求头，不需要加入该白名单。

## Goals / Non-Goals

**Goals:**

- 让回复语言由调用方显式声明，而不是靠模型猜。
- 语言值只来自白名单，任何未知输入都退化成「与改动前一致」。
- 一处规则、三处入口同口径，不为每个入口各写一套。

**Non-Goals:**

- 不做站点级语言配置，不给 `sys_site_*` 加列，不改已发布站点的 `web/` 内容。
- 不做前端界面的新本地化、不改 i18n 资源结构。
- 不回溯改写历史消息，不翻译已有的工具卡与计划文本。
- 不引入「翻译」能力：语言声明只影响书写语言，不改变工具调用与数据。

## Decisions

### D1 语言走请求头 `Accept-Language`，不新增请求体字段

复用标准头，三个入口零协议扩展，且将来非控制台客户端（SDK、脚本）可以自然传入。备选方案是在 body 里加 `locale` 字段：需要在三个 handler 里各加一个字段并同步前端三处 body，收益相同而改动面更大；`createRunBody` 已经为「数据看板图表」加过一次白名单透传，正是这类字段容易再次被静默丢弃的地方。

CORS 先在代码里确认过：`Accept-Language` 是安全列表头，不需要改 `http.allowed_headers` 默认值，也就不需要运维改配置。

### D2 服务端白名单归一，解析结果只有三种

`httpkit` 新增解析函数：取 `Accept-Language`，按逗号拆分并去权重，只认 `zh-CN` / `en-US`（大小写不敏感，`zh` 归一为 `zh-CN`，`en` 归一为 `en-US`），其余返回空串。返回类型用固定常量而非裸字符串，避免下游拼错。

不在提示词里回显原始头：请求头是用户可控输入，直接拼接等于把任意文本塞进系统指令。

### D3 语言段落放在平台规则之后、能力段之前

语言是全局风格约束，应该比「本轮能写不能写」更早出现，且与能力段的动作指令分开。段落形状固定为 `Reply language: <名称> (<标识>).` 加一句遵从用户换语言请求的说明；语言未知时整段返回空串，由 `AssembleInstruction` 的空段落跳过保证零影响。

备选方案：直接把 `Answer in the user's language.` 替换成具体语言。否决理由：语言未知（cron、旧客户端）时就没有规则了，会退化成模型随意发挥。

### D4 语言随运行上下文传递，不落库

`RunContext` 加一个字段，`buildInstruction` 读取；不写 `sys_agent_runs`，不改表结构。理由：语言是「这次请求的表达方式」，不是运行的事实；重跑一个历史 run 时应当按当时的界面语言重新决定，而不是复读旧值。

备选方案：落库到 run 行，供历史回看时对齐语言。否决理由：历史消息本身已保留了实际输出，再存一份声明值没有消费方。

### D5 生效范围只到「新发起的运行」

已生成消息、工具卡、计划文本都不重写。远端站点、SDK 调用方不传该头时行为与改动前一致，属于有意的向后兼容。

## Risks

- **模型仍可能不遵守**：语言是提示层面的约束，不是硬门。缓解是把它放在平台规则之后、每轮都注入，而不是只在首次会话注入。
- **协作群内多助手语言不一致**：一轮内每个子 run 都带同一语言值，理论上一致；若某个助手自己的 `SystemPrompt` 写死了语言，会以助手提示词优先。这属于用户配置，变更不覆盖。
- **`Accept-Language` 被中间代理追加**：解析只认白名单首个匹配项，未知值退化为空，不会把代理注入的 `q=0.9` 之类拼进提示词。
