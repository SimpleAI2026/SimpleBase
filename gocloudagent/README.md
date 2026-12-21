# gocloudagent

通用 Agent 能力模块，独立 Go module `github.com/linkxzhou/SimpleBase/gocloudagent`。模块不 import SimpleBase 根模块或任何 `internal/...` 包，可接入不同平台。

执行内核是**外部编码 Agent**（默认 `codex-acp`），经 ACP（Agent Client Protocol，JSON-RPC 2.0 over stdio）驱动。模块内**没有**模型流、工具调度、多轮循环、上下文压缩或本机工具实现——这些全部在 codex-acp 子进程里；本模块只负责派发与回收子进程、握手与会话生命周期、事件译码、护栏、规划与群聊编排，以及宿主工具的 MCP 暴露。

## 能力边界

| 包 | 职责 |
| --- | --- |
| `acp/` | ACP 客户端（基于 `github.com/coder/acp-go-sdk v0.20.0`，模块内唯一允许的 ACP SDK）。`conn.go` 包装 SDK 连接（关闭语义、`queue_overflow` 检测、上下文错误映射；分帧 / `id` 匹配 / 通知队列 / 类型化请求由 SDK 承接）；`process.go` 进程组派发（`Setpgid`）、`Kill(-pid)` 整组回收、stderr 有界扫描与脱敏；`runner.go` `Start`（握手 + `session/new`）/ `Prompt` / `Cancel` / `Close` / `SessionID` / `Resume`，握手与建会话失败返回带阶段的 `HandshakeError`；`profile.go` + `profile_codex.go` Profile 插件（渲染 `CODEX_HOME/config.toml`、声明 subagents、还原 codex 工具项）；`events.go` `session/update` → 统一事件（`parent_call_id`、`diffs`、usage 累计）；`guardrails.go` 重复调用指纹与告警 / 暂停；`linefilter.go` stdout 行过滤（`subagent_update` 改写为私有方法 `_acp/subagent`）；`protocol.go` 只保留 SDK 未覆盖的常量。 |
| `agentcore/` | 与运行时无关的纯函数与类型：Chat 请求 / 响应类型（Planner 用，已无流式类型）、文本工具协议解析（`ExtractToolCall` / `ToolsUnsupported`）、工具结果编码（`MarshalToolJSON` / `ErrorEnvelope` / `ToolResultIsError`）、`RedactSecrets` / `Truncate`、受控 argv 子进程 `ProcessRunner`、`ToolCallGate`、`ValidateExecutable`。 |
| `cloudagent/` | 云端门面：`Runtime.StartRun`（准备 → 驱动 `acp.Runner` → 事件映射 → 收尾）、`RunProvider` / `RunPreparation`（模型出口、密钥环境、MCP Server、沙盒档位、护栏阈值、headless、工作区根）、`RunRequest` / `RunResult` / `Event`、线程占用与取消、空闲计时、破坏性调用确认编排、错误分类、Tracer。 |
| `plan/` | 通用 Plan 能力：`plan` / `explore` / `reflect` 三个工具（`Tool` = `Spec()` + `Invoke(ctx, args)`，与运行时无关）、`Planner`（一次非流式补全，强制模型以 `plan` 工具调用产出决策）、`Validate`（首错返回）、`Store`（`MemoryStore` / `FileStore`，planning-with-files 布局）。只记录目标、分工、确认与进度，不执行任何操作。 |
| `group/` | 群聊引擎：栅栏（规则短路 + Planner）→ 人工确认 → 依赖调度 → 事件广播；状态机、registry、broker、`RunHeadless`、`Converge`。宿主实现 `Store` / `Runner` / `Members` 三个端口。 |
| `mcp/` | Streamable HTTP client、in-memory server、命名与分页上限、`HeaderTransport`、`NetPolicy`（SSRF 守卫：`CheckURL` / `IsBlockedIP` / `GuardDialContext`）。 |
| `skills/` | 从任意 `fs.FS` 加载 Markdown 技能文档（`ReadDocument` 去 frontmatter）；不内置任何平台技能或命令白名单。 |
| `cli/` | 本地命令行：ACP 会话封装、REPL、headless、JSONL 事件、会话文件、配置、外部 MCP Server、本地规划 MCP。 |
| `cmd/` | CLI 入口，只依赖模块根包的 `RunCLI` / `SetCLIVersion` 门面。 |

依赖方向：`acp → agentcore`；`cloudagent → acp, agentcore`；`plan → agentcore`；`group → agentcore, plan`；`mcp` 只依赖官方 go-sdk；`cli → acp, agentcore, mcp, plan`；`cmd → 模块根门面`。`cloudagent` 与 `cli` 互不 import；`plan` / `group` / `acp` / `mcp` 不得 import `cloudagent` / `cli`；任何包不得 import 根模块。

执行内核边界：默认且唯一的生产执行内核是外部 `codex-acp`（不是 `codex -acp`）；ACP 客户端使用 `github.com/coder/acp-go-sdk v0.20.0`（固定版本，模块内唯一允许的 ACP SDK），不再手写线格式，也不依赖 Eino。依赖边界由模块根包的 `dependency_boundary_test.go` 对 `go.mod` 与包 import 做门禁：放行该 SDK 的 v0.20.x，禁止其他 ACP SDK 与 Eino（仓库内 `thirdparty/kora` 是独立归档参考，不属于本模块依赖口径）。

SimpleBase 专属能力全部位于 `internal/agentbridge`：项目与身份、数据库 / KV / S3 / 日志 / 沙盒工具、SimpleBase CLI 与委托令牌、模块目录、技能文档、命令授权、模型端点解析与 run 级 MCP 装配。API 层只负责 HTTP 与持久化。

## 接入方式

`cloudagent.Runtime` 只依赖 `RunProvider`（宿主实现）与静态 `RunOptions`：

```go
rt := &cloudagent.Runtime{
    Provider: p, // internal/agentbridge.RuntimeProvider
    Options: cloudagent.RunOptions{
        Command:          "codex-acp",
        CodexPath:        "codex",
        HandshakeTimeout: 30 * time.Second,
        CloseGrace:       5 * time.Second,
        SandboxMode:      "workspace-write",
        WorkspaceRoot:    "/var/lib/simplebase/agent-runs",
    },
    Logger: logger,
}
res, err := rt.StartRun(ctx, req, emit) // emit 收 cloudagent.Event
```

`RunRequest.Context` 是 provider 与 MCP connector 共有的 opaque context，核心 Runtime 不解释它。`RunPreparation` 承载本轮全部执行参数：

| 字段 | 含义 |
| --- | --- |
| `Endpoint` | 模型出口：`Mode`（`direct` / `gateway`）、`BaseURL`、`Model`、`EnvKey`、`Provider`、`Framework` |
| `SecretEnv` | 只注入子进程环境的 `KEY=VALUE`（模型凭据） |
| `ModelEnv` | 公开的模型相关环境变量 |
| `MCPServers` | 本轮注入的 MCP Server（内置 + run 级 + 外部），Streamable HTTP |
| `SandboxMode` / `Guardrails` / `Headless` | codex 沙盒档位、重复调用护栏阈值、无人值守（审批策略 `never`） |
| `RunOptions.Wrapper` | 可选执行包裹器（如沙盒 host 包装器）；非空时以其为 binary，原命令作为参数 |
| `WorkRoot` | 隔离工作区父目录；Runtime 只清理自己创建的子目录 |
| `Instruction` / `Notes` / `Cleanup` / `OnToolCall` | 指令拼装、提示、收尾回调、工具调用登记 |

工作区布局（D6）：`<WorkRoot>/<run>/{work,codex_home,tmp}`。`work` 是 codex 的 cwd（唯一可写工作区），`codex_home` 承载 `config.toml`，`tmp` 是子进程 `TMPDIR`；配置目录不落进工作区。`Capabilities()` 报告 ACP 二进制是否可用，宿主据此决定 `acp_ready`。

## ACP 会话生命周期

- **Start**：按进程组派生子进程 → `initialize`（`protocolVersion` + client capabilities，默认 30s 超时）→ `session/new`（cwd、`mcpServers`）→ 记录 session id；`initialize` / `session/new` / 恢复失败的 error 是 `*acp.HandshakeError`（`cloudagent` 映射为 `acp_handshake_failed`，握手超时也不误报为 `llm_timeout`）。
- **Prompt**：`session/prompt`；期间 `session/update` 通知译成统一事件，服务端反向请求（权限请求）由回调应答——首期一律选择 `reject_*` 选项，由宿主 MCP 侧按 writable / CommandPolicy 做真正授权；JSON-RPC 错误同样经 `endTurn` 产出 `error` / `end` 事件。`Cancel` 先写出 `session/cancel`，宽限 `close_grace` 后只对仍未退出的进程组 `Kill(-pid)`；`Close` 立即整组回收（不等待宽限，宽限只属于取消路径）。
- **Resume**：优先 `session/resume`，回退 `session/load`；加载期间抑制重放事件并在排空通知队列后恢复记录。
- **护栏**：连续相同（工具名 + 规范化入参）调用达到 warn 阈值发 `guardrail_warning`，达到 pause 阈值中止本轮并置 `PromptResult.GuardrailStopped`；阈值零值取默认 4 / 8（与宿主 `systemdb.AgentGuardrails` 一致）。`cloudagent` 另据 `guardrail_warning{kind:"pause"}` 事件把 run 收尾为 `guardrail_paused`。
- **错误闭环**：`cloudagent` 同时消费 `Prompt` 返回的错误与事件层的终止错误（`EventError` / `reason=error` 的 `EventEnd`），映射为已登记错误码（`llm_auth_failed` / `llm_provider_incompatible` / `subprocess_exit` / `queue_overflow` / `acp_handshake_failed` / `llm_upstream_error` 等），不会把失败 run 落成 `completed`。
- **行过滤**：单行 10 MiB 透传、≤32 MiB 截断工具输出，超限合成 `-32603` 错误响应，保证连接不被一行撑死。
- **进程模型**：一次 Runner = 一个子进程 + 一个会话；run 结束即 Close，工作区可整目录删除，不存在跨 run 共享状态。

## 密钥口径

- `config.toml` 只写 `env_key`（环境变量名），**不写密钥值**。
- 密钥值只经子进程环境注入：不进 argv、不进 `config.toml`、不落会话文件、不进日志与错误文案。
- 子进程 stderr 经 `RedactSecrets` 后才上抛；`agentcore.MarshalToolJSON` 编码后同样脱敏。
- 注意区分：模型密钥仍只走环境变量；**短生命周期 MCP 委托令牌**当前会随 `MCPServers.Headers` 经 `renderCodexConfig` 写入临时 `config.toml`（仅放在 run 工作区的 `codex_home` 内，run 结束整目录删除）。这属于已知的传输现状，后续评估是否只经 `session/new.mcpServers` 协议传递后再改为不落盘。

## 规划工具组（`plan.Tools`）

- `plan`：`action=create|update|replan|complete`。单助手场景只需 `goal` + `steps` + `progress`（无 `Constraints` 时只做结构校验，`dispatches` 可空）；群场景由 `Constraints` 强制成员集合、被 @ 的助手必须出现、human 可用性与任务图上限，`replan` 必须带 `dispatches`，`update` 只改进度类字段。
- `explore`：追加一条探索记录（goal / questions / reads / findings / unknowns）到 `explore.jsonl`，返回累计摘要；**不读文件**，证据由 Agent 自己的工具先取。
- `reflect`：一次无工具的模型调用产出 `{aligned, risks, counterpoints, next_actions, facts}`，facts 写入 `facts.md`；`LLM` 为 nil 时退化为确定性检查清单。由模型自主决定调用。
- `OnDecision(ctx, d)` 在 `plan` 记录决策后回调，宿主据此广播 `plan` 帧；`ReplayCall` 从已落库的工具卡片重放 `plan` 调用，恢复「当前计划」供后续 run `update`。
- `FileStore` 布局：`plan.md` / `progress.md` / `findings.md` / `facts.md` / `explore.jsonl` / `decision.json`，临时文件 + rename 写入，单文件默认 256 KiB 超限滚动。
- 注入方式：宿主经 **run 级 HTTP MCP 端点**暴露给 codex（codex 会过滤 stdio 子进程环境，所以不用 stdio）；本地 CLI 由 `cli/plan_mcp.go` 起一个监听 `127.0.0.1` 随机端口的 in-process MCP Server 注入 `session/new` 的 `mcpServers`。

## 群聊引擎（`group.Engine`）

`NewEngine(planner, runner, store, members)` 后：

- `Submit(ctx, TurnInput)`：规则短路（单成员 / 无模型走 `fallback_agent`）或 Planner 决策 → `plan.ApplyConfirmPolicy`（模型建议 ∪ 宿主规则，`destructive` 永远强制）→ 需要确认停在 `awaiting_plan_confirm`，否则后台执行。执行循环以 `context.WithoutCancel` + 轮次级 cancel 运行，SSE 只是订阅者。
- `ConfirmPlan`（批准 / 编辑后批准 / 拒绝）、`Cancel`、`RetryTask`、`ReplyHuman`、`Resume`、`RunHeadless`（cron：需要确认按策略拒绝并记录）、`Converge`（重启后把非活动轮次收敛为 `interrupted`）、`Subscribe`（按 `seq` 续接）。
- 轮次状态：`planning → awaiting_plan_confirm → running ⇄ waiting_human → completed | failed | canceled | interrupted`，`planning → rejected`；所有迁移经 `Store.Transition*`，终态不被覆盖。状态机唯一权威在 `group/state.go`。
- 结构帧：`turn` / `plan` / `plan_confirmation` / `progress` / `task` / `human` / `confirmation_required` / `confirmation_resolved` / `end`，落事件表且实时与回放同形，`seq` 原子单调。子任务由 `Runner` 端口交给 `cloudagent.Runtime`。

## MCP 安全

- 出站守卫统一用 `mcp.NetPolicy`：默认拒绝回环与私网地址，本地 CLI 需 `http_allow_private=true` 显式放行；地址不合规直接报错，不静默跳过。
- 宿主侧 `MCPConnector` / `MCPPolicy`（`internal/agentbridge`）对工具做只读 / 破坏性分类：策略缺失或出错时 fail-closed；不可写 Agent 不能调用写工具；破坏性调用需要 `AwaitConfirmation`，无人值守运行直接拒绝。
- 收尾顺序：关闭 ACP 会话（子进程整组回收）→ `RunPreparation.Cleanup`（宿主 MCP 会话与临时资源）→ 释放线程占用。

## CLI

```
gocloudagent                          interactive REPL (needs a TTY)
gocloudagent "prompt"                 one-shot headless run
gocloudagent -p "prompt"              same, explicit flag
gocloudagent run [flags] "prompt"     headless with flags
gocloudagent resume <id> [prompt]     continue an existing session
gocloudagent sessions [list|show|rm]  manage local sessions
gocloudagent config [show|get|set|path]  manage ~/.gocloudagent/config.json
gocloudagent mcp [list|check]         inspect external MCP servers
gocloudagent --version | --help
```

Flags：`-p/--print <prompt>`、`--json`（每行一个 JSON 事件）、`--session <id>`、`--cwd <dir>`。文本模式下助手正文写 stdout，思考 / 工具 / 护栏 / 错误写 stderr；JSON 模式全部写 stdout。

配置文件 `~/.gocloudagent/config.json`（权限 0600，含 group/other 位直接拒绝读取）：

```json
{
  "base_url": "https://api.openai.com/v1",
  "api_key_env": "OPENAI_API_KEY",
  "model": "gpt-5.3-codex",
  "command": "codex-acp",
  "codex_path": "codex",
  "workspace": "/path/to/repo",
  "sandbox_mode": "workspace-write",
  "approval_policy": "on-request",
  "instructions": "",
  "plan_tools": true,
  "guard_warn": 4,
  "guard_pause": 8,
  "http_allow_private": false,
  "mcp_servers": {
    "docs": { "url": "https://mcp.example.com/mcp", "headers": { "Authorization": "Bearer ${DOCS_TOKEN}" } }
  }
}
```

- `base_url` 是完整的 OpenAI 兼容基础地址；模型凭据优先用 `api_key_env` 指向环境变量，`api_key` 只是兼容入口（`config show/get` 一律掩码）。
- 外部 MCP Server 仅支持 Streamable HTTP；Header 值支持 `${VAR}` 从进程环境展开（配置里保留占位符）。
- 环境变量覆盖（只读 `GOCLOUDAGENT_*`，不读 `SIMPLEBASE_*`）：`GOCLOUDAGENT_HOME`、`_BASE_URL`、`_API_KEY`、`_API_KEY_ENV`、`_MODEL`、`_COMMAND`、`_CODEX_PATH`、`_WORKSPACE`、`_SANDBOX_MODE`、`_APPROVAL_POLICY`、`_INSTRUCTIONS`、`_GUARD_WARN`、`_GUARD_PAUSE`、`_HTTP_ALLOW_PRIVATE`。
- 落盘：会话 `~/.gocloudagent/sessions/<id>.jsonl`（append-only，含 ACP session id 行供 `/resume`）。
- REPL 指令：`/help`、`/new`、`/resume [id]`、`/sessions`、`/status`、`/exit`。

## 构建与测试

```bash
cd gocloudagent
GOWORK=off go build ./...
GOWORK=off go vet ./...
GOWORK=off go test -race ./...
GOWORK=off go list -deps ./... | grep -c 'SimpleBase/internal'   # 期望 0
```

测试不依赖真实 codex：`acp/fake_agent_test.go` 与 `cli/fake_agent_test.go` 把测试二进制自身当作脚本化 ACP Agent 重放（握手 / 流式 / 权限 / 取消 / 护栏 / 恢复与加载回放 / 错误事件 401·404·max_tokens / 子代理嵌套 / 大输出截断 / 进程组与孙进程回收 / 通知队列溢出）；`cloudagent/runtime_test.go` 用 fake executor 覆盖 `Runtime` 的准备、执行、错误映射、工作区清理、环境白名单与超时。真实 `codex-acp` 与模型凭据只用于环境允许时的人工 live 验证。
