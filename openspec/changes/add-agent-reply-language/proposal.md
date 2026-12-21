# Proposal

## Why

当前平台提示词只写了一行 `Answer in the user's language.`（`internal/agentbridge/modules.go:56`、`internal/agentbridge/prompt.go:61`），语言完全由模型从用户内容里猜。控制台已支持简体中文与英文切换，但这条信息从未进入服务端：请求里没有任何语言字段，`RunContext` 也没有位置存放。结果是英文界面下用中文提问、或提示词本身是中文而用户要英文回答时，回复语言不可控；协作群一轮里多个助手还可能各说一种语言。

## What Changes

- **运行请求携带调用方语言**：前端在拉起的运行请求上带 `Accept-Language`（取当前界面语言，`zh-CN` / `en-US`）。该头是 CORS 安全列表内的请求头，不需要改 `http.allowed_headers`；`ui/src/services/http.ts` 的 axios 拦截器与 `agent-stream.ts` 的三个 fetch 入口统一注入。
- **服务端白名单归一**：新增 `httpkit` 语言解析（`Accept-Language` → `""` / `zh-CN` / `en-US`），只接受白名单值，未知或缺失返回空；绝不把请求头的原始字符串拼进提示词。
- **三个发起入口透传**：`agent-threads/:id/runs`、`agent-threads/:id/turns`、`agents/:id/runs` 把语言放进 `DirectRunInput` / `TurnInput` / `AgentRunInput`，经 `agentbridge.RunContext.Locale` 到 `buildInstruction`；cron 与 headless 无调用方，保持为空。
- **提示词新增「回复语言」段落**：`PromptParts` 增加 `ReplyLanguage`，在平台规则之后插入一段固定文案（`Reply language: Simplified Chinese (zh-CN). …`）；语言未知时不插入，`Answer in the user's language.` 原样保留，行为不回归。
- **例外口径**：段落明确「用户明确要求换语言时遵从」，避免把语言锁死到无法切换。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `agent-collaboration`：新增「回复语言」需求，规定语言来源、白名单归一、提示词段落形状与缺省行为。
- `console-ui`：新增「运行请求携带界面语言」需求，规定控制台在运行类请求上注入 `Accept-Language` 并与当前界面语言保持一致。

## Impact

- 后端：`internal/api/httpkit`（语言解析）、`internal/api/agenthttp/{agent_run_handler.go,collab_coordinator.go,fleet_handler.go}`、`internal/agentrun/{run.go,turn.go,group_runner.go}`、`internal/agentbridge/{context.go,runtime_provider.go,prompt.go,modules.go}`。
- 前端：`ui/src/services/http.ts`、`ui/src/services/agent-stream.ts`；新增测试覆盖请求头注入。
- 契约：不改公开路由与错误信封；`Accept-Language` 由已有的 CORS 安全列表覆盖，不改 `http.allowed_headers` 默认值；SSE 帧结构不变。
- 范围外：已发布站点（`web/`）的多语言与站点级语言字段（当前 `sys_site_*` 表与 `file-sites` 规格都没有语言列）。若「站点语言」指的是每个已发布站点各自的语言，需要先加站点配置，另开变更。
- 验收：后端语言解析与提示词段落定向测试、入口透传测试；前端 `yarn typecheck && yarn test && yarn build`；真实会话确认中英界面各回一种语言。

## Open Questions

1. **「站点」指哪个语言？** 本变更按「控制台界面语言」实现（单一事实来源、无需新表）。若你指的是每个已发布站点各自的语言，需要先在站点设置里加语言字段并定义其与运行语言的绑定关系，本变更不含这部分。
2. **历史消息是否回溯？** 本变更只影响新发起的运行；已生成的消息保持原语言。
