# Design

## 1. 复核结论：上一版设计的 8 个问题与修订

| # | 上一版设计 | 复核发现的问题 | 本版修订 |
| --- | --- | --- | --- |
| 1 | 所有模型请求经本机环回 `/v1/projects/:pid/v1` + 委托令牌 | **Codex 只支持 Responses API**（`wire_api = "chat"` 已被上游移除，配置会直接报错）；而 SimpleBase 的 `/v1/responses` 是**无状态翻译子集**（`previous_response_id`/`conversation`/`background`/结构化输出一律 400），Codex 客户端还会带 `store` / `include` / `prompt_cache_key` / `metadata` / `reasoning` / `parallel_tool_calls`。强制环回等于把「能否跑起来」押在翻译层字段兼容上。 | **默认直连**：从 `sys_llm_settings`（即 `/console/models`）取项目 `base_url` + `api_key` + `default_model` 写进 `CODEX_HOME/config.toml`，由 Codex 直连供应商；仅当供应商不支持 Responses 时自动切 `gateway` 模式（同一个项目 key，经宿主 `/v1/responses` 翻译），并把该端点的无害字段改为接受并忽略。`agent.acp.llm_mode = auto\|direct\|gateway`。 |
| 2 | 直连后仍假定 `llmgateway` 记账 | 直连绕过网关 → 配额统计、`sys_llm_traces`、`usage` 全部断档。 | 用量改由 ACP `usage_update` / prompt response 提供，`finishRun` 写 `sys_agent_runs` 并调 `usage.Service.RecordLLM`（签名已确认存在）；配额仍在建 run 前 `CheckQuota`。直连模式写一条 `source=agent_acp` 的合成 trace（只有模型/耗时/token，无正文）。 |
| 3 | 密钥「不进 gocloudagent」 | `agentbridge/store.go` 现状注释明确「API Key / BaseURL 不出宿主」，但子进程环境必须由 spawn 方注入。含糊带过会留下静默违规。 | 新增显式契约：`RunPreparation.SecretEnv []string`（标注 secret），只做原样注入；`cloudagent` / `acp` 在 trace、stderr 转发、error wrap 前统一 `RedactSecrets`；新增单测断言日志与错误串不含任何 secret 值。同步修改 `SettingsAccess` 注释与 `internal/AGENTS.md` 口径（日志/审计仍不得含密钥）。 |
| 4 | 「宿主能力通过单轮受限本地 MCP 桥或 simplebase 子命令暴露」 | 含糊且要新增二进制 / IPC，违反「不新增依赖、不加构建产物」的约束。 | 定为**纯 HTTP 三路注入**：① 项目内置 MCP `/v1/projects/:pid/mcp`；② 新增 run 级 MCP `/v1/projects/:pid/agent-runs/:runID/mcp`（只暴露 `plan`/`explore`/`reflect` 与沙盒工具，令牌绑定 runID，run 结束 404）；③ 外部已启用 MCP 原样透传。零新产物。 |
| 5 | 「每助手并发上限」只提概念 | 没有落地机制；照搬 Kora 的 DB claim 队列会引入跨副本抢占复杂度（SimpleBase 是单写实例）。 | 进程内调度器：按 `agentID` 的信号量 + 现成 `systemdb.AgentRunQueued` 状态 + 启动 `Converge` 收敛残留 `queued`。不引入 DB 抢占。 |
| 6 | `gocloudagent` 同时装 `acp` / `cloudagent` / `group` / `plan` | 与「gocloudagent 只是 ACP 的封装」表述冲突，需解释否则评审会卡。 | 边界显式化：`acp/` + `cloudagent/` = ACP 协议封装与 Codex 门面（唯一执行内核）；`group/` / `plan/` = **框架无关编排库**（无模型调用、无工具执行），保留原位以避免搬动 40+ 文件与测试。design 用边界表说明理由。 |
| 7 | 系统库加列未标代价 | `schema.go` 是最终态建表、无版本化迁移 → 加列必然要求实例 reset。上一版只在 Impact 一句带过。 | 列为**迁移前置**并在任务里显式排期；同时收敛列数：agents +3、runs +2，成本不落库（按需估算）。 |
| 8 | `/console/agents` 直接改成门户 | 会改变用户落地页与会话入口；`AgentManager.vue` 体量大，重写风险高。 | 拆分而非重写：门户 `AgentFleet.vue` + 工作台 `AgentWorkspace.vue`（复用现有侧栏/会话/composable）；门户提供「继续上次会话」与「进入协作群」；`/llm`、`/settings`、`/console` 重定向保持。成本卡片改为「配置了单价才显示 $」，默认只显示 token。 |

> **本轮已确认的升级边界（2026-12-12）**：`llm_mode` 默认 `auto`；**不保留 Eino 回退**（一次性激进替换，ACP 不可用即失败）；**直接 reset**（项目完全升级，不迁移、不回填、不兼容历史数据与旧 SSE v3 客户端）。下文凡出现「回退 / 兼容旧数据 / 旧客户端」的表述均已按此约束删除。

## 2. Kora 参考与本仓库裁剪

| Kora 实现 | 移植决策 |
| --- | --- |
| `sessionmanager/acp_conn.go`：10 MiB 透传 / 32 MiB 截断 / 超限合成错误 + `subagent_update` 重写 | **移植**（大工具输出是 SimpleBase 的高频场景：SQL 结果、日志检索、对象列表）。 |
| `acp_runner.go`：`Setpgid` + `Kill(-pid)` 整组回收；`Interrupt` = `session/cancel` 后宽限强杀 | **移植**，并在 `app.Shutdown` 预算内调用。 |
| `acp_profile.go` + `acp_profile_codex.go`：Profile 八钩子；`CODEX_HOME/config.toml`、`env_vars` 白名单、`subagents` 能力、`_meta.terminal_output_delta` / diff 还原 | **移植并改造**：`base_url`/`env_key` 指向项目自有供应商；不照搬 Kora 的 `agent-full-access` 自动放行（SimpleBase 必须保留人工确认与只读助手）。 |
| `guardrails.go`：4 次告警 / 8 次暂停 | **移植**，阈值进 `sys_cloud_agents.guardrails_json`，前端可视化配置。 |
| `IdentityMode`（autonomous / delegated） | **移植**：`delegated` 取「助手权限 ∩ 发起人实时权限」，cron/触发无登录主体时禁止写。 |
| `run_scheduler.go` DB claim 队列、K8s Pod/CRD、SPIFFE/Envoy、`ManagedInGit` | **不移植**：单写实例 + DuckLake + Echo，进程内调度即可。 |
| 前端四层视图（门户 / 详情 / 运行流 / 三栏工作台）与 `CallBlock` 子代理嵌套、`RunRail` 内省 | **移植并 Vue 化**，融合协作群 Plan 卡、人工待办、行内确认。 |

## 3. 决策记录

### D1 传输与依赖：标准库 JSON-RPC，零新增依赖

`gocloudagent/acp` 用 `os/exec` + `bufio` + `encoding/json` 实现双向 JSON-RPC 2.0（请求/响应按 `id` 匹配、通知按序投递、服务端反向请求同步回调）。定义 `Transport` 接口，未来可替换为 `coder/acp-go-sdk`（需单独授权改 `go.mod`）。理由：`go.mod` 不可擅改；Kora 的 `acp_conn.go` 已证明自研分发 + 行过滤可行。

### D2 模型出口：项目直连为默认，网关仅兜底

事实基础（2026-10 核实）：Codex 仅支持 Responses API；`wire_api = "chat"` 会直接加载失败。`sys_llm_settings` 已有 `default_provider` / `default_model` / `api_key` / `base_url` 四列（`systemdb.GetLLMSettings` 可读），与 `/console/models` 页面同源。

```text
                       sys_llm_settings (源自 /console/models)
                        provider | base_url | api_key | default_model
                                    │
        ┌───────────────────────────┴────────────────────────────┐
        │ auto: provider 支持 Responses?                          │
        ├───────────────┬─────────────────────────────────────────┤
     direct 模式      gateway 模式
        │               │
  CODEX_HOME/config.toml   CODEX_HOME/config.toml
  base_url = <项目 base_url>   base_url = http://127.0.0.1:<port>/v1/projects/<pid>/v1
  env_key  = OPENAI_API_KEY    env_key  = OPENAI_API_KEY
        │               │
        ▼               ▼
   供应商 Responses    宿主 /v1/responses（Responses→Chat 翻译，仍用项目 key）
```

- 供应商能力表（`internal/agentbridge/modelendpoint.go`）：`openai` / `azure_openai` / `openrouter`（按配置）→ direct；`deepseek` / `glm` / `moonshot` / `qwen` / `custom_openai` → gateway；未登记按 gateway 处理（保守）。
- 覆盖入口：全局 `agent.acp.llm_mode` + 供应商能力表；`/console/models` 只显示兼容性提示（直连 / 需网关翻译），**不新增 `sys_llm_settings` 列**。
- 模型名：`agent.ModelOverride` 为空时取 `default_model`；仍为空 → 建 run 前返回 `llm_not_configured`。

### D3 密钥注入契约（新增显式不变量）

- `cloudagent.RunPreparation` 新增 `SecretEnv []string`（`KEY=VALUE`），注释与类型名双重标注「绝不记录」。
- 注入点只在 `acp` spawn 的 `cmd.Env`；**不写** `config.toml` 明文、**不写** argv（`/proc/<pid>/cmdline` 可见）、**不写**磁盘。
- 脱敏：`acp` 转发的 stderr 行、`normalizeRunErr` 的错误文案、`trace.Payload` 一律先 `agentcore.RedactSecrets`；`llmChatClient` 同理。
- 测试锁定：`gocloudagent/acp/secret_test.go` 断言 trace 与 error 串不含 `sk-` 前缀测试值；`internal/agentbridge` 断言 `/actions` 响应与审计 detail 不含 key。

### D4 宿主工具注入：内置 MCP + run 级 MCP + 外部 MCP

```text
session/new.mcpServers
  ├── {type:http, name:"simplebase", url:"/v1/projects/<pid>/mcp",           headers:{Authorization: Bearer <run-token>}}
  ├── {type:http, name:"runtime",    url:"/v1/projects/<pid>/agent-runs/<runID>/mcp", headers:{...}}
  └── {...每个已启用的外部 MCP（原 SSRF 守卫）}
```

- **run 级 MCP**（新增）：handler 放 `internal/api/mcp_builtin_run.go`，路由 `/v1/projects/:projectID/agent-runs/:runID/mcp`；工具集 = `simplebase` CLI 工具 + 只读 DB / 对象 / 日志 + 沙盒工具 + `plan` / `explore` / `reflect`，按助手 module、`tool_ids` 与 `writable` 裁剪；令牌校验 `runID` 归属与可写性；run 终态后 404。这样不需要新二进制，也天然带生命周期。
- 内置 MCP 与外部 MCP 的执行端继续走既有 `MCPPolicy`（未登记工具按写处理，fail-closed）。
- Codex 会过滤 stdio MCP 的子进程环境，故 run 级 MCP 采用 HTTP，不做 stdio。

### D5 审批与 fail-closed：ACP 权限 + MCP 执行端双层

1. **ACP 层**：`session/request_permission` → `AwaitConfirmation`。
   - 交互模式：阻塞 `ConfirmHub.Wait`，前端 `AgentConfirmCard` 行内确认；超时→拒绝。
   - `Headless`（cron/触发/协作群 headless）：直接 `reject_once`，并落 `confirmation_resolved(false)`。
2. **MCP 执行端**：run 级 MCP 工具在真正执行前再校验 `DelegationToken.writable`、`CommandPolicy.Classify`、`MCPPolicy.Classify`。即使 Codex 侧被配置成不询问，也无法写。
3. 只读助手（`writable=false`）：委托令牌在签发起即剥离写权限，并在工具入口二次拒绝，错误码 `write_not_allowed`。
4. 外发网络：`shell_isolation` 开启时由 `gosandbox/host` 限制读路径（禁 `data_dir`/`config.yaml`/`.env`）与可执行白名单（`codex`、`codex-acp`）。

### D6 隔离：每 run 一个工作区与 CODEX_HOME

```text
<cache>/agent-runs/<runID>/
  ├── work/          # codex cwd，唯一可写；初始为空，写入即视为污染
  ├── codex_home/    # CODEX_HOME，含 config.toml（无明文 key）
  └── tmp/           # TMPDIR
```

- 环境白名单重建：保留 `PATH` / `HOME(=work)` / `TMPDIR` / `LANG`，注入 `CODEX_HOME` / `CODEX_PATH` / `OPENAI_API_KEY` / run 令牌变量；剥离全部 `SIMPLEBASE_*`、AWS/S3、`*_TOKEN` / `*_SECRET`。
- run 终态（含失败/取消）后 `os.RemoveAll`，失败只告警不阻断收尾写库。
- 停机：`session/cancel` → 5s 宽限 → `Kill(-pid)`；`agentrun.Wait` 之后仍有残留则记 `subprocess_leak` 告警。

### D7 用量、配额与追踪

- 采集：`session/update.usage_update`（增量）与 `session/prompt` 响应的 `usage`（终值）取 `prompt` / `completion` / `cached` / `reasoning`。
- 落库：`finishRun` 写 `sys_agent_runs.prompt_tokens` / `completion_tokens` / `cached_tokens` / `reasoning_tokens`；再调 `usage.Service.RecordLLM(ctx, projectID, provider, model, usage.LLMUsage{...})`。
- 配额：`StartDirectRun` / `SubmitTurn` 现有 `CheckQuota(ctx, projectID, "llm")` 保留；`RecordLLM` 让计数继续有效。
- 追踪：`gateway` 模式由 `llmgateway` 自然产生 trace；`direct` 模式在 `finishRun` 写一条 `sys_llm_traces{source:"agent_acp", trace_id:runID}` 汇总行（无正文、无 tools_json）。
- 成本：不落库；前端在配置了模型单价时按 token 估算，未配置只显示 token。

### D8 并发与排队（进程内）

```text
StartDirectRun / SubmitTurn
   └─ scheduler.Acquire(agentID)   // 信号量 = agent.guardrails.max_concurrency（默认 3）
        ├─ 立即获得 → 建 run（running）→ 执行
        └─ 已满     → 建 run（queued）→ 入队；槽位释放时 FIFO 出队
```

- `queued` 是既有状态，不新增枚举；`Converge` 启动时把残留 `queued` 落 `interrupted`（与 running 同口径）。
- 排队超时：`agent.acp.queue_timeout`（默认 5m），超时落 `failed` + `queue_timeout`。

### D9 `gocloudagent` 包边界

| 包 | 职责 | 是否含执行循环 |
| --- | --- | --- |
| `acp/` | ACP 协议、行过滤、进程托管、Codex Profile、护栏 | 是（唯一） |
| `cloudagent/` | 对外门面：`RunRequest`/`Event`/`RunResult`/确认等待/计时，内部转发 `acp.Runner` | 否（转发） |
| `group/` | 群轮次状态机、DAG 调度、broker | 否（宿主注入 `Runner`） |
| `plan/` | 计划 schema / 校验 / 重放 / 纯工具 handler | 否 |
| `cli/` | 本地 REPL，走 `acp` + 本地 `codex-acp` | 是（本地场景） |

> 结论：「gocloudagent 只是 ACP 的封装」体现在**执行内核唯一**且**不 import 根模块**；`group`/`plan` 是无模型、无工具的纯逻辑库，保留原位以满足「通用模块可独立复用」，同时避免大规模搬迁带来的评审噪音。

### D10 前端信息架构与成本展示

- `/console/agents` = 集群门户（新 `AgentFleet.vue`）；`AgentManager.vue` 拆为 `AgentWorkspace.vue`（三栏会话/协作）+ `AgentRunView.vue`（单 run 三栏观测）。
- 门户顶部提供「继续上次会话」与「进入协作群」，避免落地页变化造成断流；`localStorage` 记录 `lastThreadId`。
- 路由：`agents`（门户）/`agent-detail`/`agent-runs`/`agent-thread`/`agent-run-view`；`/llm`→`agents`、`/settings`→`?settings=1`、`/console`→`agents` 全部保持。
- 成本：`AgentStatTiles` 默认展示 token；仅当实例配置了模型单价（`llm.pricing`，可选）时展示估算 `$`，并在卡片脚注标明「估算」。

## 4. 事件与帧映射（ACP → SSE v4，不兼容 v3）

| ACP 消息 | `cloudagent.Event` / 宿主行为 |
| --- | --- |
| `session/update.agent_message_chunk` | `token{content}`；累计到 `RunResult.Content`；刷新空闲计时 |
| `session/update.agent_thought_chunk` | `thinking{content}` |
| `session/update.tool_call` / `tool_call_update`（pending→in_progress） | `tool_call{call_id, name, arguments, parent_call_id?}`；5s 心跳 `tool_progress` |
| 同上（completed / failed） | `tool_result{call_id, content ≤32KiB, is_error, parent_call_id?, diffs?}` |
| `session/update.subagent_update` | 记录子会话→父调用；子会话工具帧带 `parent_call_id` |
| `session/update.usage_update` | 累计 token，不发帧（收尾落库） |
| `session/update.plan` | 忽略（SimpleBase 计划走自己的 `plan` 工具与 `plan` 帧） |
| `session/request_permission` | `confirmation_required` → `ConfirmHub.Wait` → `confirmation_resolved`；headless 直接 reject |
| `session/prompt` 响应 `end_turn` | `end{reason:"stop"}` |
| 响应 `max_tokens` | `end{reason:"length"}` |
| 响应 `cancelled` | `end{reason:"canceled"}` |
| 响应错误 / JSON-RPC error / Profile 分类为终止错误 | `error{code}` + `end{reason:"error", code}` |
| 护栏触发 | `guardrail_warning{kind, count, tool}`；达暂停阈值 → `end{reason:"guardrail"}` |
| 适配器进程退出（stdout EOF） | `subprocess_exit` → run `failed`，`error_code=subprocess_exit` |

## 5. 后端改动清单（文件级）

### 5.1 `gocloudagent`（嵌套模块，不 import 根模块）

| 文件 | 变更 |
| --- | --- |
| `acp/conn.go`（新） | JSON-RPC 2.0 分发、请求超时、通知队列（非阻塞，溢出即断流并报 `queue_overflow`）、`session/update` 处理不阻塞 I/O |
| `acp/linefilter.go`（新） | 10 MiB 透传、≤32 MiB 截断 `tool_call*` 的 `content`/`rawOutput`、超限合成 `-32603`；`subagent_update` 重写为内部方法 |
| `acp/process.go`（新） | `Setpgid` 派发、`Kill(-pid)`、stderr 有界扫描 + 脱敏、`CODEX_PATH`/`CODEX_HOME` |
| `acp/runner.go`（新） | `Start`/`Prompt`/`Cancel`/`Close`/`SessionID`/`Resume`；`initialize` 30s 超时；会话恢复用 `session/resume` 或 `session/load` |
| `acp/profile.go` + `acp/profile_codex.go`（新） | `Command`/`Prepare`/`ClientCapabilities`/`SessionParams`/`ClassifyError`/`IsQuestion`/`AdapterSignal`/`ToolView`；`config.toml` 渲染（provider/base_url/env_key/wire_api/approval_policy/sandbox_mode/`[mcp_servers.*]`） |
| `acp/events.go`（新） | 译码 + `parent_call_id` + diff 归一 |
| `acp/guardrails.go`（新） | 重复调用指纹（工具名 + 规范化入参 hash）、告警/暂停阈值、`guardrail_warning` |
| `cloudagent/runtime.go` | 内部改调 `acp.Runner`；保留 `StartRun` 签名、`idleClock`、`ClaimThread` |
| `cloudagent/ports.go` | `RunPreparation` 增加 `SecretEnv`、`ModelEnv`、`MCPServers`、`SandboxMode`；删除 `Tools []tool.BaseTool` |
| `cloudagent/run_types.go` | `Event` 增 `ParentCallID`、`Diffs`、`Guardrail*`；`RunResult` 增 `CachedTokens` |
| `cloudagent/{mcptool,callgate,history,runtime_wrapup}.go` | 删除（工具循环与 MCP 包装随 Eino 一起退役） |
| `agentcore/model*.go` / `stream*.go` | **删除**（模型流合并、协议回退、工具增量聚合全部由 Codex 内部完成）；只保留 `Truncate`/`RedactSecrets`/`MarshalToolJSON`/`ErrorEnvelope` 等被 `plan` 与宿主复用的小工具 |
| `plan/tool.go`、`plan/planner.go` | 去 Eino 依赖：`Tools` 输出 `[]ToolSpec` + `Invoke(ctx,args)`；`Planner` 保留最小 HTTP Chat 客户端 |
| `group/*` | 仅清理类型引用，状态机不变 |
| `cli/*` | 走 `acp`；`go.mod` 移除 `cloudwego/eino`、`eino-contrib/jsonschema`、`voocel/litellm`（若 planner 改用标准库） |

### 5.2 `internal/agentbridge`

| 文件 | 变更 |
| --- | --- |
| `modelendpoint.go`（新） | `ResolveModelEndpoint(ctx, projectID, agent)`：读 `sys_llm_settings`，按 `llm_mode` + 供应商能力表返回 `{Mode, BaseURL, APIKey, Model, WireAPI}`；`gateway` 模式返回环回 URL + run 令牌 |
| `ports.go` | `SettingsReader` 扩展为 `ProjectLLM(ctx, projectID) (LLMSettings, error)`（含 provider/base_url/api_key/default_model，仅宿主内部使用） |
| `store.go` | `SettingsAccess` 实现扩展；注释改为「凭据只用于子进程 env，不回传 API、不落日志」 |
| `runtime_provider.go` | `Prepare` 产出 `SecretEnv`（`OPENAI_API_KEY`）、`MCPServers`（内置 + run 级 + 外部）、脱敏 `Instruction`（含「数据访问走 simplebase 工具」约束）、`SandboxMode` |
| `principal.go` | `delegated` 降权：与发起人 `Principal` 求权限交集；无登录主体直接失败 |
| `mcp.go` | `MCPConnector` 改为产出 ACP `McpServer` 描述（HTTP），保留 SSRF 守卫与策略分类 |
| `skilltool.go` / `tools.go` / `tools_sandbox.go` | Eino `BaseTool` → 通用 `MCPTool{Name,Description,Schema,Invoke}`；`CommandPolicy`/`MCPPolicy` 判定顺序不变 |
| `errors.go` | 新增映射：`acp_unavailable`、`acp_handshake_failed`、`subprocess_exit`、`queue_timeout`、`guardrail_paused` |

### 5.3 `internal/agentrun`

| 文件 | 变更 |
| --- | --- |
| `scheduler.go`（新） | 按 `agentID` 的信号量 + FIFO 队列；产出 `queued` 行；`queue_timeout`；`Shutdown` 取消排队 |
| `run.go` | `StartAgentRun(agentID, content)`（门户一键运行）；`finishRun` 回填 `cached_tokens` / `source` 并调 `usage.RecordLLM`；直连模式补合成 trace |
| `service.go` | `Capabilities` 增加 `ACPReady`（二进制探活 + 模型凭据可用） |
| `group_runner.go` | 子 run 来源标记 `collab`；移除 Eino 引用 |
| `plan_tools.go` | 规划工具改为注入 run 级 MCP（不再塞进 Eino 工具列表） |
| `ports.go` | `RunStore` 增加 `ListAgentRunsFiltered` / `AgentRunStats` / `AgentInsightWindows` 窄接口 |

### 5.4 `internal/systemdb`

| 文件 | 变更 |
| --- | --- |
| `schema.go` | `sys_cloud_agents` +`identity_mode VARCHAR DEFAULT 'autonomous'`、`guardrails_json VARCHAR DEFAULT '{}'`、`framework VARCHAR DEFAULT 'codex-acp'`；`sys_agent_runs` +`source VARCHAR DEFAULT 'manual'`、`cached_tokens BIGINT DEFAULT 0` |
| `agents.go` | 行类型与读写、`Guardrails` 编解码、默认值回填 |
| `agent_runs.go` | 过滤分页（agent / status / source / 关键词 / 时间窗）、状态计数、按助手窗口聚合（成功率、tokens、耗时分位） |
| `llm.go` | 无 schema 变更：`LLMSettings` 四项（provider / base_url / api_key / default_model）已够用，仅供 `ResolveModelEndpoint` 读取 |

### 5.5 `internal/api`

| 文件 | 变更 |
| --- | --- |
| `routes_agent.go` | 新增路由（见下表），全部挂 `g.require(...)`，写接口加 `g.writeGate` |
| `agenthttp/fleet_handler.go`（新） | `GET /agents/insights`、`GET /agent-runs`、`GET /agents/:id/overview`、`GET /agents/:id/runs`、`POST /agents/:id/runs`、`GET /agent-runs/:runID` |
| `agenthttp/agent_dto.go` | DTO 增 `identity_mode`、`guardrails`、`source`、`cached_tokens`、`framework`、`parent_call_id` |
| `mcp_builtin_run.go`（新） | run 级 MCP 端点：令牌校验、工具裁剪（CLI / 只读数据 / 沙盒 / `plan` 族）、终态 404 |
| `mcp_builtin*.go` / `mcp_dispatch.go` | 支持 `X-Run-Id` 传递、run 令牌授权、`plan`/沙盒工具注册 |
| `llmhttp/oai_responses.go` | 放宽 Codex 无害字段（`store`/`metadata`/`include`/`prompt_cache_key`/`parallel_tool_calls`/`reasoning`）为接受并忽略；有状态字段仍 400 |
| `route_docs.json` | 新增 6 条路由的中英摘要与模块归类 |

新增接口表：

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /v1/projects/:pid/agents/insights?period=` | `database:read` | 集群 4 指标 + 按助手分布 + 队列计数 |
| `GET /v1/projects/:pid/agent-runs?agent_id&status&source&q&limit&offset` | `database:read` | 全局运行流（含来源、发起人、耗时、摘要） |
| `GET /v1/projects/:pid/agents/:id/runs?status` | `database:read` | 单助手运行列表 + 状态计数 |
| `POST /v1/projects/:pid/agents/:id/runs` | `database:read` + `writeGate` | 一键建会话并运行（内部建 thread + start run） |
| `GET /v1/projects/:pid/agents/:id/overview?period=` | `database:read` | 概览：耗时直方图、来源占比、模型用量 |
| `GET /v1/projects/:pid/agent-runs/:runID` | `database:read` | 单 run 详情（thread/turn/来源/模型/沙盒快照） |
| `POST /v1/projects/:pid/agent-runs/:runID/mcp` | run 令牌 | run 级 MCP（Streamable HTTP） |

### 5.6 配置、装配、镜像

```yaml
agent:
  acp:
    enabled: true
    command: codex-acp          # 空=禁用 ACP 运行时
    codex_path: codex           # 子进程内 CODEX_PATH
    llm_mode: auto              # auto | direct | gateway
    handshake_timeout: 30s
    close_grace: 5s
    queue_timeout: 5m
    sandbox_mode: workspace-write   # read-only | workspace-write | danger-full-access
    max_concurrent_default: 3
    workspace_root: ""          # 空=<cache>/agent-runs
```

- `internal/app/assemble_agent.go`：启动探活（`codex-acp --version`）→ 失败只告警并置 `ACPReady=false`；`Shutdown` 先 `agentrun.BeginShutdown` 再 `Wait`，最后由 `acp` 回收残留进程。
- `Dockerfile` / `build.sh`：服务镜像内固定版本 `codex`（musl）与 `codex-acp`，校验 sha256；`bench/agent` 同步二进制路径。
- `internal/app/arch_gate_test.go`：确认 `gocloudagent` 仍只 import 自身与 `gosandbox`。

### 5.7 破坏性清理清单（一次性替换，不留兼容分支）

| 清理项 | 范围 | 验收 |
| --- | --- | --- |
| Eino 执行路径 | `cloudagent/{runtime,mcptool,callgate,history,runtime_wrapup}.go`、`agentcore/{model,model_stream,stream}*.go`、`agentbridge` 中 `eino/components/tool` 用法 | `grep -rn "cloudwego/eino" --include=*.go .` 为零 |
| 依赖 | `gocloudagent/go.mod`、根 `go.mod` 的 `cloudwego/eino`、`eino-contrib/jsonschema` 及仅为其服务的间接依赖 | `go mod tidy` 后 `git diff` 只减不增；两个模块 build 通过 |
| 旧 SSE v3 | 前端 `agent-stream` / `useAgentConversation` / `useAgentCollaboration` 中的 v3 分支、`utils/plan-replay.ts` 中仅为旧帧服务的兜底 | 只保留 v4 解析；前后端同版本发布 |
| 旧数据兼容 | 「历史运行（Eino）」标签、旧 `tool_calls_json` 缺字段兜底、旧 `queued` 残留修复逻辑（改由 `Converge` 统一处理） | reset 后全新库跑通，无兼容分支 |
| 旧配置 | `agent.acp.enabled=false` 曾被解释为「回退 Eino」的分支 | 该值只表示「未启用 ACP」，run 返回 `acp_unavailable` |

## 6. 前端方案（Vue 3 + Tailwind v4 + reka-ui）

### 6.1 路由与页面归属

| 路由 | name | 组件 | 说明 |
| --- | --- | --- | --- |
| `/console/agents` | `agents` | `pages/AgentFleet.vue` | 集群门户（默认落地页；顶部有「继续上次会话」） |
| `/console/agents/:agentID` | `agent-detail` | `pages/AgentDetail.vue` | 四页签详情 + 配置向导弹窗 |
| `/console/agents/:agentID/runs/:runID` | `agent-run-view` | `pages/AgentRunView.vue` | 单 run 三栏观测 |
| `/console/threads` / `/console/threads/:threadID` | `agent-thread` | `pages/AgentWorkspace.vue` | 会话与协作群三栏工作台（原 `AgentManager.vue` 主体迁入） |
| `/console/runs` | `agent-runs` | `pages/AgentRuns.vue` | 全局运行流 |
| `/console/models` | `models` | `pages/ModelSettings.vue` | 增补「Codex 兼容性」只读提示 |

- `AgentManager.vue` 保留为薄壳（按 `route.name` 分发到 `AgentFleet` / `AgentWorkspace`），避免外部深链与 E2E 夹具大面积改动；也可直接替换并保留同名文件。**决策：直接替换为新组件并删除旧文件**，但同步更新所有引用它的测试与 E2E 夹具。
- 侧栏「工作台」组：`云助手`（门户）+ `运行监控` + `模型与追踪` + `监控大盘`；协作群入口在门户内与工作台左栏都可达。

### 6.2 新增 / 升级组件

| 类型 | 文件 | 要点 |
| --- | --- | --- |
| 新 | `components/agent/fleet/AgentStatTiles.vue` | 4 指标（助手数 / 活跃 run / 完成率 / token），分段条 + 图例 + 脚注（窗口 / 对比） |
| 新 | `components/agent/fleet/AgentsSpendCard.vue` | 按助手 token 或估算 $ 占比；无单价时只显示 token |
| 新 | `components/agent/fleet/AgentCard.vue` | 名称 / slug / 身份模式 / 框架 / 状态 / 占比条 / 活跃数 / 运行与设置 |
| 新 | `components/agent/fleet/RunningNowCard.vue` | 实时队列（状态图标 + 标题 + 助手 + 来源 + 耗时）；随后由 `fix-cloud-agent-console-integration` 按产品要求移除 |
| 新 | `components/agent/fleet/AgentBuilderModal.vue` | 5 步向导（身份 → 模型与指令 → 工具/MCP 树 → 护栏与并发 → 确认） |
| 新 | `components/agent/detail/AgentOverviewTab.vue` | 指标卡 + `AgentDurationHistogram.vue` + 最近运行 + 指令与授权只读卡 |
| 新 | `components/agent/detail/AgentRunsTab.vue` | 状态筛选 + 表格（复用 `TablePager`） |
| 新 | `components/agent/detail/AgentTriggersTab.vue` | 复用现有 `CronJobs` / `FunctionTriggers` 数据源，按 `agentID` 过滤 |
| 新 | `components/agent/detail/AgentGuardrailsForm.vue` | 重复调用阈值、并发上限、空闲/硬超时；`identity_mode` 只读展示 |
| 新 | `components/agent/detail/AgentMcpToolTree.vue` | 按 Server 勾选工具，标注只读/破坏性 |
| 新 | `components/agent/run/AgentRunRail.vue` | 参与人 / 来源链路 / 模型与沙盒 / token 与护栏 / 关联历史 |
| 升级 | `components/agent/AgentToolCard.vue` | `parentCallId` 缩进嵌套、命令块、文件 diff 行、exit code、截断提示 |
| 升级 | `components/agent/ConversationView.vue` | 支持 `guardrail_warning` 提示条与「护栏暂停」终止态 |
| 复用 | `AgentConfirmCard` / `AgentPlanCard` / `PlanConfirmDialog` / `AgentHumanTaskCard` / `AgentRosterBar` / `AgentWorkspaceSidebar` | 行为不变，仅样式对齐新的三栏壳 |

### 6.3 Composables 与服务层

| 文件 | 变更 |
| --- | --- |
| `composables/useAgentFleet.ts`（新） | 门户数据（insights + 助手列表 + 活跃 run 轮询），`useLoadState` 三态 |
| `composables/useGlobalRunsFeed.ts`（新） | 运行流筛选、防抖搜索、分页与增量刷新 |
| `composables/useAgentDetail.ts`（新） | 详情四页签数据、状态计数、运行分页 |
| `composables/useAgentBuilder.ts`（新） | 向导状态、分步校验、保存/创建 |
| `composables/useAgentConversation.ts` / `useAgentCollaboration.ts` | 解析 `guardrail_warning`、`parent_call_id`、`diffs` |
| `services/types/agent.ts` | `AgentInsight`、`AgentOverview`、`RunListItem`、`Guardrails`、`IdentityMode`、`ModelCompatibility` |
| `services/converters/agent.ts` | snake→camel；`guardrails_json` 解析；缺省值 |
| `services/http-api/agent.ts` | 新增 6 个接口 + `startAgentRun` |
| `locales/{zh-CN,en-US}.ts` | 全量同步（含 `pages.agentFleet.*`、`pages.agentDetail.*`、`pages.agentRuns.*`、`components.agentRun.*`） |
| `src/test/api-mock/agent.ts` | 新接口的 mock；`resetApiMocks` 覆盖 |

### 6.4 样式与交互约束（沿用 `ui/AGENTS.md`）

- 只用语义 token（`bg-card` / `text-muted-foreground` / `status-error` 等），不新增十六进制色。
- 列表卡片统一 `SbListCard`，页签统一 `SbTabsPanel`，弹窗统一 `SbModal`（`AgentBuilderModal` 用默认 520 或 `maxWidth=760`，长内容正文滚动）。
- 手机端：左栏折叠为 `min-h-11` 摘要条（`data-nav-expand`）；右栏折叠为 `Sheet`；阅读区高度用 `h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad))]`，折叠时再扣 `3.75rem`；`AiChatComposer` 保留 IME 保护与触屏「Enter 换行」。
- 破坏性操作仍用 `ConfirmAction`；运行内确认仍用行内 `AgentConfirmCard`（不复用弹窗）。
- 新组件与 composable 全部计入覆盖率，保持 `vite.config.ts` 阈值（≥90%）。

## 7. 数据与迁移影响

1. **全量 reset，不做迁移**：`schema.go` 是最终态建表、无版本化迁移。升级步骤：停服 → 备份（仅留档，不用于回灌）→ `simplebase reset --confirm=<instance_id> --local-only` → 重建。**不写数据迁移脚本、不回填历史 run、不保留旧会话**。
2. **`sys_llm_settings` 不加列**：`provider` / `base_url` / `api_key` / `default_model` 四项足够；出口由全局 `agent.acp.llm_mode` + 供应商能力表判定，`/console/models` 只显示提示。
3. **旧 run / 旧会话不可见**：reset 后库中只有新数据；详情页与运行流不实现任何「历史引擎」展示分支。
4. **消息结构**：`tool_calls_json` 直接采用新形状（含 `parent_call_id` / `diffs`），不为缺字段的旧行写兜底；`sys_agent_runs.model` 记录本轮实际模型名，供列表与详情展示。
5. **前端与后端同版本发布**：SSE v4 不兼容 v3；不接受「旧前端连新后端」的组合。

## 8. 风险与回滚

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| R1 项目模型 key 进入子进程 env | 子进程若被注入恶意指令，理论上可读取环境变量 | 默认 `shell_isolation`；工作区为空目录；`sandbox_mode` 默认 `workspace-write`；env 白名单；需要「key 只在宿主进程内」时把 `llm_mode` 设为 `gateway` |
| R2 供应商能力判定错误 | chat-only 供应商被误判为 direct，run 立即失败 | 能力表集中在 `modelendpoint.go` 并带单测；`llm_mode=gateway` 可强制纠偏；错误码 `llm_provider_incompatible` 指向 `/console/models` |
| R3 上游协议漂移（`codex-acp` 2.x） | 帧字段/配置键变化 | 版本固定在镜像 + 启动探活；`Profile` 隔离差异；`testdata/acp` 回放夹具 |
| R4 直连模式用量口径 | 与网关统计存在差异（无 provider 原始响应） | 以 ACP usage 为准；`sys_llm_traces` 标记 `source=agent_acp`；前端标注「估算」 |
| R5 大工具输出 | 断流或内存膨胀 | 行过滤 + 结果 32 KiB 截断 + 事件落库上限 |
| R6 无回退路径 | 上线后发现问题只能整版回滚 | 发布前用 fake agent + 真实 `codex-acp` 双跑；镜像与前端同版本打包；回滚 = 退镜像 + reset（旧数据不复用） |
| R7 落地页变化 | 用户找不到旧会话 | 门户顶部「继续上次会话」；侧栏保留「协作群」；`localStorage` 记忆（reset 后为空，属预期） |

**升级开关语义**：`agent.acp.enabled=false` 只表示本实例不启用 ACP 运行时（`ACPReady=false`，发起 run 返回 `acp_unavailable`）；**不存在回到旧引擎的路径**。`agent.acp.llm_mode` 只影响模型出口，不影响执行内核。

## 9. 界面原型

### 9.1 云助手集群门户 `/console/agents`

```text
+---------------------------------------------------------------------------------------------------+
| [SimpleBase] 项目: prod-analytics v          [继续上次会话 ›]  [文档] [引导] [语言] [设置] [用户] |
+------------------+--------------------------------------------------------------------------------+
| 工作台           | 云助手集群                                        [窗口: 7天 v]  [+ 新建助手]    |
|   云助手      ●  | 管理与观测项目内的 Codex Agent；也可以进入协作群让多个助手分工。                  |
|   运行监控       |--------------------------------------------------------------------------------|
|   模型与追踪     | +----------------+ +----------------+ +----------------+ +----------------------+ |
|   监控大盘       | | 助手 6         | | 活跃 3         | | 完成率 90%     | | Token 1.84M (7天)    | |
| 数据             | | 5 就绪·1 停用  | | 2 运行·1 排队  | | 128/142        | | 420K缓存 1.1M入 320K出| |
|   数据库         | | 2 委托型       | | 最长 01:42     | | 日均 20.3 次   | | 缓存命中 28%          | |
|   数据浏览       | +----------------+ +----------------+ +----------------+ +----------------------+ |
|   Key-Value      | +------------------------------------------+ +--------------------------------+ |
|   对象存储       | | 消耗分布（仅显示 token；有单价才显示 $） | | 队列: 1 排队 / 3 运行中        | |
| 自动化           | | sql-analyst   42%  ████████              | | [○] 核对孤儿文件  排队中 00:00 | |
|   Go 云函数      | | ops-guardian  33%  ██████                | | [●] 订单异常分析  运行中 01:42 | |
|   触发器         | | s3-curator    25%  █████                 | | [●] 错误日志汇总  运行中 00:18 | |
|   定时任务       | +------------------------------------------+ +--------------------------------+ |
|   云沙盒         |--------------------------------------------------------------------------------|
| 运维             | 集群 [全部 6][自主 4][委托 2]      [卡片|列表]      [进入协作群工作台 ›]     |
|   API 预览       | +-------------------------+ +-------------------------+ +--------------------+ |
|   系统日志       | | [Bot] SQL 分析助手 就绪 | | [Bot] 运维巡检 就绪     | | [群] 协作群        | |
|   用户管理       | | db · 委托 · codex-acp   | | logs · 自主 · codex-acp | | 3 个工作组         | |
|                  | | 只读分析库表与慢查询    | | 定时巡检异常与指标      | | 告警/统计/通用     | |
|                  | | token 61% · 1 运行中    | | token 29% · 空闲        | | 点击进入多助手会话 | |
|                  | | [运行] [设置]           | | [运行] [设置]           | | [打开]             | |
|                  | +-------------------------+ +-------------------------+ +--------------------+ |
+------------------+--------------------------------------------------------------------------------+
```

### 9.2 全局运行监控 `/console/runs`

```text
+---------------------------------------------------------------------------------------------------+
| 运行监控                                                        [自动刷新: 开]  [刷新]           |
| 跨助手查看手动对话、定时任务、事件触发与协作群子任务。                                             |
|---------------------------------------------------------------------------------------------------|
| [全部 145][运行中 3][待确认 1][完成 128][失败 13]    来源:[全部 v]   搜索:[运行标题 / 助手 / 发起人] |
|---------------------------------------------------------------------------------------------------|
| 状态 | 标题                                  | 助手            | 来源         | 耗时   | 开始    |
|------+---------------------------------------+-----------------+--------------+--------+---------|
| ●    | 分析 slow_queries 并给出索引建议       | SQL 分析助手    | 手动·张三    | 01:42  | 刚刚    |
| !    | 待确认: simplebase sql exec DROP ...  | 数据库管理员    | 手动·李四    | 00:35  | 1 分钟前|
| ✓    | 每日错误日志聚合                       | 运维巡检助手    | 定时          | 00:24  | 12 分钟 |
| ✗    | 归档同步（护栏暂停于第 8 次重复调用）  | 存储整理助手    | 触发器        | 00:58  | 38 分钟 |
| ✓    | [群任务 #2] 生成周报图表               | 通用助手        | 协作群轮次    | 00:41  | 1 小时  |
|------+---------------------------------------+-----------------+--------------+--------+---------|
| 共 145 条                                                          [< 上一页] 1/8 [下一页 >]  |
+---------------------------------------------------------------------------------------------------+
```

### 9.3 单助手详情 `/console/agents/:agentID`

```text
+---------------------------------------------------------------------------------------------------+
| ‹ 返回集群                                                                                         |
| [Bot] SQL 分析助手  [就绪]  [codex-acp]  [委托 Delegated]        [配置助手]  [运行]               |
| 只读查询项目库表与业务指标，生成图表与结论。  模型: gpt-5.3-codex · 直连(/console/models)          |
|---------------------------------------------------------------------------------------------------|
| [概览] [运行记录] [触发与定时] [权限与护栏]                                                        |
|---------------------------------------------------------------------------------------------------|
| +------------+ +------------+ +------------+ +------------+ +-----------------------------------+ |
| | 总运行 64  | | 成功率 94% | | 均耗时 18s | | Token 820K | | 指令与能力快照（只读）             | |
| | 48手/16自  | | 60/4       | | P95 42s    | | 命中 31%   | | 身份: Delegated · 写入: 否         | |
| +------------+ +------------+ +------------+ +------------+ | MCP: simplebase, analytics-db     | |
| +--------------------------------------+ +------------------+ | 护栏: 4 告警 / 8 暂停 · 并发 3   | |
| | 耗时直方图                           | | 来源占比         | +-----------------------------------+ |
| | ▁ ▃ █ ▆ ▃ ▂ ▁                        | | 手动 75% ███████ | 最近运行                          | |
| | <5s  15s  30s  60s  2m+              | | 定时 15% █       | ✓ 2 分钟前 14.2s                  | |
| +--------------------------------------+ | 触发 10% █       | ✗ 昨天 护栏暂停                    | |
|                                          +------------------+-----------------------------------+ |
+---------------------------------------------------------------------------------------------------+

[配置助手 5 步]  ①身份与框架 → ②模型与指令 → ③工具与 MCP 树 → ④护栏与并发 → ⑤确认
  ① 名称 / 模块 / 身份(自主|委托) / 可写开关
  ② 模型（默认取 /console/models 的 default_model）/ 系统指令 / 技能绑定
  ③ 内置能力 + MCP Server 树（逐工具标只读/破坏性）+ 云沙盒
  ④ 重复调用告警 4 / 暂停 8 / 空闲 300s / 硬上限 30m / 并发 3
```

### 9.4 三栏运行工作台 `/console/agents/:agentID/runs/:runID`（`/console/threads/:threadID` 同壳）

```text
+----------------------+--------------------------------------------------+--------------------------+
| 会话与协作群 (220)   | 运行线程（阅读宽居中）                           | 运行检查 (280, 可折叠)   |
|----------------------+--------------------------------------------------+--------------------------|
| [+ 新建会话]         | [SQL 分析助手] [codex-acp] [● 运行中 00:32]      | 参与 (People)            |
|                      |--------------------------------------------------| [张] 张三 (发起人)       |
| 当前助手会话         | [用户·张三]                                      | [Bot] SQL 分析助手       |
| > 订单异常趋势       | 排查近 7 天 orders 超时订单分布并给出原因。      |                          |
|   慢查询索引         |--------------------------------------------------| 来源与链路 (Links)       |
|   上月留存漏斗       | ▸ 思考过程 3.2s [展开]                            | · 手动 · 控制台          |
|                      |                                                  | · 会话 thr_8a9f…         |
| 协作群               | ┌ [SQL] mcp__simplebase__readonly_sql   180ms  ┐ | · Trace: 合成 / 网关     |
| # 通用协作群 [3]     | │ SELECT status,count(*) FROM orders …        │ |                          |
|   · 订单故障排查     | └─────────────────────────────────────────────┘ | 运行环境 (Runtime)       |
| # 告警值守群 [2]     |                                                  | · 引擎 codex-acp 2.6.0   |
| # 统计看板群 [2]     | ┌ [Bot] subagent schema-explorer      1.4s   ┐ | · 模型 gpt-5.3-codex     |
|                      | │  ├ [read] read_schema orders          90ms  │ | · 路径 直连(/console/models) |
|                      | │  └ [grep] search_logs timeout        210ms  │ | · 身份 Delegated         |
|                      | └─────────────────────────────────────────────┘ | · 隔离 workspace-write   |
|                      |                                                  | · MCP simplebase, runtime|
|                      | ┌ [⚠] 待确认 (AgentConfirmCard)              ┐ |                          |
|                      | │ simplebase function deploy --id fn_retry    │ | 用量与护栏 (Usage)       |
|                      | │ [确认执行]                        [拒绝]     │ | · 入 12.4K (32% 缓存)    |
|                      | └─────────────────────────────────────────────┘ | · 出 1.8K · 耗时 32.1s   |
|                      | ┌ [⏸] 护栏告警 4/8: 重复调用 read_schema     ┐ | · 护栏 0 告警            |
|                      | └─────────────────────────────────────────────┘ |                          |
|                      | (协作群: AgentPlanCard + AgentHumanTaskCard)     | 关联历史运行             |
|                      |--------------------------------------------------| ✓ 2 小时前 14.2s         |
|                      | [输入：下一步任务，@助手，Ctrl/Enter 发送]       | ✗ 昨天 护栏暂停          |
|                      | [停止] [继续本轮] [重试]                          |                          |
+----------------------+--------------------------------------------------+--------------------------+
```

## 10. 测试策略

| 层 | 用例 |
| --- | --- |
| `gocloudagent/acp` | 脚本化 fake ACP agent：握手、流式、权限批准/拒绝/超时、取消与整组回收、10/32 MiB 行过滤、`queue_overflow`、`subagent_update` 重写、secret 不落日志 |
| Profile | `config.toml` 渲染快照（direct / gateway 两种 base_url；`env_key` 不出现明文 key）；`ClassifyError` 快照（`testdata/acp` 回放） |
| 宿主 | `ResolveModelEndpoint` 能力表分流；委托降权交集；MCP 端点 run 令牌与终态 404；`CommandPolicy`/`MCPPolicy` fail-closed；`oai_responses` 巨型字段兼容 |
| 应用服务 | 排队/超时/`Converge`；`finishRun` 用量回填与 `RecordLLM`；护栏暂停落 `failed`；headless 审批拒绝 |
| 前端 | 门户/详情/运行流/工作台组件测试（真实 reka 组件，不桩 `components/ui`）；`useAgentFleet`/`useGlobalRunsFeed` 单测；i18n 双树一致；`yarn lint`/`typecheck`/`build` |
| E2E | 单助手流式 + 子代理嵌套 + 护栏提示；协作群 Plan 确认与人工待办；375px 视口折叠；旧路由重定向 |
