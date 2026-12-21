---
title: ACP 运行时（codex-acp）
order: 4
---

# ACP 运行时（codex-acp）

云助手的执行内核是**外部编码 Agent**（默认 `codex-acp`），经 ACP（Agent Client Protocol，JSON-RPC 2.0 over stdio）驱动。实例内没有进程内模型流、工具调度或本机工具实现，也**没有回退到旧执行引擎的路径**：`agent.acp.enabled=false` 时发起 run 直接返回 `acp_unavailable`。

模型与工具循环都在 codex-acp 子进程里；SimpleBase 只负责派发与回收子进程、握手与会话生命周期、事件译码、护栏、规划与群聊编排，以及把宿主工具经 run 级 MCP 暴露给 Agent。

## 依赖与探活

| 组件 | 配置 | 说明 |
| --- | --- | --- |
| `codex-acp` | `agent.acp.command`（默认 `codex-acp`） | ACP adapter，必须在 PATH 上 |
| `codex` | `agent.acp.codex_path`（默认 `codex`） | 注入子进程的 `CODEX_PATH` |

启动时用 `exec.LookPath` 探活：缺失只打告警 `cloud agent ACP runtime unavailable`，服务照常启动。`GET /v1/projects/:projectID/agent-workspace-capabilities` 返回三个字段：`acp_enabled`（原样反映 `agent.acp.enabled`）、`acp_ready`（现在能否发起运行，含注入执行器）与 `acp_detail`（`disabled` / `executor_injected` / 探活失败原因，只用于选择文案）。前端只在 `acp_ready=false` 时提示「运行引擎不可用」，并按 `acp_detail` 区分「未启用」与「内核缺失」；能力请求失败属于「状态未知」，只给重试入口，不阻断发送。

`gocloudagent` 的 ACP 客户端建立在维护中的 `github.com/coder/acp-go-sdk v0.20.0`（Apache-2.0，固定版本，对应 ACP schema 1.34.1）之上：`acp/conn.go` 只做连接关闭语义、队列溢出检测与上下文错误映射，分帧、id 匹配、通知队列与类型化请求/响应都由 SDK 承接；`acp/protocol.go` 只保留 SDK 未覆盖的常量（`_acp/subagent`、`_filter/oversized`、`session/update` 变体名与 elicitation 动作）。模块自身仍保留进程组派发与回收、stderr 脱敏、stdout 行过滤（10 MiB 透传 / 32 MiB 截断）、事件译码、护栏与 Profile 渲染；`subagent_update` 由行过滤器改写为私有方法 `_acp/subagent`，不触碰 SDK 的行上限。依赖边界由 `gocloudagent/dependency_boundary_test.go` 锁定：只放行该 SDK 的 v0.20.x，继续禁止其他 ACP SDK 与 Eino。

`codex` CLI 本身没有 ACP 模式（不存在可用的 `codex -acp` 子命令或选项），因此执行内核入口仍是外部 `codex-acp`，不依赖 npm 包、不在运行期调用 `npx`。仓库的 `thirdparty/kora` 是独立归档参考工程，不参与本模块构建与依赖图。

镜像构建通过 `--build-arg CODEX_URL / CODEX_SHA256 / CODEX_ACP_URL / CODEX_ACP_SHA256` 安装固定版本并校验 sha256；未提供参数时跳过安装（实例仍可启动，`acp_ready=false`）。

当前固定的发布资产（sha256 已按 GitHub API digest 下载实测一致）：

| 组件 | 版本 | 资产 | sha256 |
| --- | --- | --- | --- |
| `codex` | `openai/codex` `rust-v0.177.4`（2026-12-12） | `codex-x86_64-unknown-linux-musl.tar.gz` | `ce7f935d57c42f85e579062da33705e99bd1f88dd174d2abd866db077e63d22c` |
| `codex-acp` | `zed-industries/codex-acp` `v0.16.0`（2026-06-08） | `codex-acp-0.16.0-x86_64-unknown-linux-musl.tar.gz` | `2e123b97871846fa2e01e835a921f0d7a373a6fc91e76a556dc7cf7eb3910587` |

两点需要注意：

- `zed-industries/codex-acp` **已归档**（最后推送 2026-07-22），README 写明开发迁到 `agentclientprotocol/codex-acp`。新适配器基于 Codex App Server，**只经 npm 分发**（`@agentclientprotocol/codex-acp`，GitHub release 无二进制资产），要换用需同时改镜像安装方式并复核 `gocloudagent/acp` 的握手与配置面。
- 归档版 `v0.16.0` 的 `Cargo.toml` 静态链接 `openai/codex` 的 `rust-v0.137.0` crate，因此镜像里另装的 `codex` 0.177.4 主要供 `CODEX_PATH` 覆盖与本地 CLI 使用；`codex-acp` 归档自带的 `codex-resources/bwrap` 会一并安装（`/usr/local/bin/bwrap` 与 `/usr/local/bin/codex-resources/bwrap`）。

## 配置（`agent.acp`）

| 键 | 默认 | 环境变量 | 说明 |
| --- | --- | --- | --- |
| `enabled` | `false` | `SIMPLEBASE_AGENT_ACP_ENABLED` | 总开关；关闭时 run 返回 `acp_unavailable` |
| `command` | `codex-acp` | `SIMPLEBASE_AGENT_ACP_COMMAND` | ACP Agent 可执行文件 |
| `codex_path` | `codex` | `SIMPLEBASE_AGENT_ACP_CODEX_PATH` | 注入子进程的 `CODEX_PATH` |
| `llm_mode` | `auto` | `SIMPLEBASE_AGENT_ACP_LLM_MODE` | `auto` / `direct` / `gateway` |
| `handshake_timeout` | `30s`（1s–5m） | `SIMPLEBASE_AGENT_ACP_HANDSHAKE_TIMEOUT` | `initialize` 握手超时 |
| `close_grace` | `5s`（1s–1m） | `SIMPLEBASE_AGENT_ACP_CLOSE_GRACE` | 取消后强杀前的宽限 |
| `queue_timeout` | `5m`（10s–1h） | `SIMPLEBASE_AGENT_ACP_QUEUE_TIMEOUT` | 并发槽位排队上限 |
| `sandbox_mode` | `workspace-write` | `SIMPLEBASE_AGENT_ACP_SANDBOX_MODE` | `read-only` / `workspace-write` / `danger-full-access` |
| `max_concurrent_default` | `3`（0–32） | `SIMPLEBASE_AGENT_ACP_MAX_CONCURRENT_DEFAULT` | 助手未单独配置时的并发 run 上限 |
| `workspace_root` | `""` | `SIMPLEBASE_AGENT_ACP_WORKSPACE_ROOT` | 每 run 隔离工作区父目录；空 = `<storage.data_dir>/agent-runs` |

## 模型出口与凭据

模型与凭据来自控制台「云助手 → 模型」（`sys_llm_settings`，`/console/agents?tab=models`）；**不要**在 `config.yaml` 里配模型密钥。

Codex 只讲 Responses API，因此 `llm_mode` 决定本轮模型出口：

- `auto`：供应商原生支持 Responses 则直连其 `base_url`；只支持 Chat Completions 的供应商改走本实例 `/v1/projects/<pid>/v1/responses` 翻译（仍用同一项目 key）。未登记的供应商按 gateway 处理（保守，避免误判 direct 后 run 立刻失败）。
- `direct`：强制直连供应商。
- `gateway`：强制经宿主翻译。

已登记为原生 Responses 的供应商：`openai`、`azure_openai`、`azure`、`openrouter`、`custom_openai`。项目未配置模型或密钥时返回 `llm_not_configured`；供应商协议不兼容返回 `llm_provider_incompatible`。

**密钥口径**：凭据只经子进程环境变量注入（生成的 `config.toml` 只写 `env_key`），不进 argv、不写盘、不进日志 / 审计 / 错误文案；子进程 stderr 先脱敏再上抛。

## 宿主工具：run 级 MCP

```http
POST /v1/projects/:projectID/agent-runs/:runID/mcp
```

- Bearer 用**本 run 的委托令牌**；只接受签发给该 run 的令牌（跨 run / 跨项目一律拒绝），run 不存在或已进入终态返回 404。
- 工具集 = 宿主工具（数据 / CLI / 沙盒，按助手 module 与令牌可写性裁剪）+ 规划工具（`plan` / `explore` / `reflect`）；宿主工具优先，内置 simplebase API 工具同名时让位；单次结果按上限截断。
- 只注册 POST（Streamable HTTP）；GET / DELETE 由框架返回 405。
- 为什么不用 stdio：codex 会过滤 stdio 子进程的环境，run 令牌无法经 stdio 传给宿主工具。
- 外部 MCP Server 仍受 `agent.mcp.*` 与 SSRF 守卫约束；策略缺失或出错时 fail-closed。

## 身份模式

| 模式 | 权限 |
| --- | --- |
| `autonomous` | 助手自身权限 |
| `delegated`（默认；未知值按 delegated） | 助手权限 ∩ 发起人实时权限；无登录主体（cron / 触发器 / API Key）降为只读 |

委托令牌只带已降权后的权限；权限判定与鉴权同口径（`database:admin ⊃ write, read`，`write` 不含 `read`）。

## 护栏、并发与排队

助手级 `guardrails`（`PATCH /v1/projects/:projectID/agents/:agentID`）：

| 字段 | 含义 | 校验 |
| --- | --- | --- |
| `repeat_warn` / `repeat_pause` | 连续相同（工具名 + 规范化入参）调用的告警 / 暂停阈值 | 非负；两者都非零时 `pause > warn` |
| `max_concurrency` | 该助手并发 run 上限（0 = 用 `agent.acp.max_concurrent_default`） | 0–50 |
| `idle_timeout_seconds` / `hard_timeout_seconds` | 覆盖全局空闲与硬上限（0 = 用全局） | 非负 |

- 达到 warn 发 `guardrail_warning` 帧；达到 pause 中止本轮，run 落 `failed` + `guardrail_paused`，`end.reason=guardrail`。
- 并发按助手信号量 + FIFO：满则落 `queued`，超过 `queue_timeout` 落 `failed` + `queue_timeout`；重启后由 `Converge` 收敛残留 `queued`。
- 每 run 一个隔离工作区 `<workspace_root>/<run>/{work,codex_home,tmp}`：`work` 是 codex 的 cwd（唯一可写工作区），`codex_home` 放 `config.toml`，`tmp` 是子进程 `TMPDIR`；run 结束整目录删除。

## SSE v4

流式出口在 run 创建接口上（`stream: true`）：

- `POST /v1/projects/:projectID/agent-threads/:threadID/runs`
- `POST /v1/projects/:projectID/agents/:agentID/runs`（门户一键运行）
- 回放：`GET /v1/projects/:projectID/agent-runs/:runID/events`；群轮次：`GET /v1/projects/:projectID/agent-turns/:turnID/events`

帧类型：`run`、`token`、`thinking`、`tool_call`、`tool_result`、`tool_progress`、`confirmation_required`、`confirmation_resolved`、`plan`、`usage`、`error`、`end`、`guardrail_warning`。

v4 新增字段：`parent_call_id`（子代理嵌套）、`diffs[{path,kind?,patch?}]`（文件变更块）、`guardrail_kind` / `guardrail_count` / `guardrail_tool`。`end.reason` ∈ `stop | length | canceled | error | timeout | guardrail`。

`GET /v1/projects/:projectID/agent-workspace-capabilities` 返回 `protocol_version=4` 与 `acp_enabled` / `acp_ready` / `acp_detail` / `llm_configured` / `runtime`。**旧 v3 前端连新后端必须明确失败**，不要混用前后端版本。

## 停机

`App.Shutdown` 顺序：

1. `agentrun.BeginShutdown()` 取消在途 run / 轮次（非阻塞）。
2. 关闭 HTTP 与观测监听、调度器、触发器。
3. `agentrun.Wait(10s)` 等收尾落库；超时告警 `agent runs did not settle before deadline` 并列出残留轮次。
4. 若仍有未回收的 ACP 子进程，告警 `acp agent subprocesses not reclaimed before shutdown deadline`（含 pid）。子进程是独立进程组（`Setpgid`），**不会**随宿主退出自动消失，需要按 pid 排查。

停机期间新建 run / 轮次 / 群定时返回 503 `service_stopping`；`waiting_human` / `awaiting_plan_confirm` 轮次不动。

## 升级须知（不迁移）

- 本版本不保留旧执行引擎与旧运行数据：升级即 `reset`（`./simplebase reset --confirm=<instance_id>`），不提供数据迁移，也不提供回退开关。
- 旧的 `agent.shell_isolation` 配置段已删除（本机 shell 隔离改由 `agent.acp.sandbox_mode` 承担）；旧 `config.yaml` 里的该段会被忽略，`SIMPLEBASE_AGENT_SHELL_ISOLATION_*` 环境变量不再生效。
- 旧的 `llm.agent_tool_protocol` / `llm.agent_max_iterations` 已删除（进程内模型循环不存在，轮数与工具协议由 codex 决定）；旧 `config.yaml` 里的这两个键会被忽略，`SIMPLEBASE_LLM_AGENT_TOOL_PROTOCOL` / `SIMPLEBASE_LLM_AGENT_MAX_ITERATIONS` 不再生效。`llm.agent_run_timeout` / `llm.agent_run_timeout_max` 仍然有效。
- 本地 CLI（`gocloudagent`）不再有 `--yolo` / `--shell-isolation` / stdio MCP，配置改为 `~/.gocloudagent/config.json` 的 `sandbox_mode` / `approval_policy` / `mcp_servers`（仅 Streamable HTTP）。

## 排查

| 错误码 | 含义 | 处理 |
| --- | --- | --- |
| `acp_unavailable` | 未启用或二进制缺失 | 打开 `agent.acp.enabled`，确认 `codex-acp` 在 PATH |
| `acp_handshake_failed` | `initialize` / `session/new` 失败或超时 | 看脱敏后的子进程 stderr；必要时调大 `handshake_timeout` |
| `subprocess_exit` | 子进程中途退出 | 核对 `codex` 版本与 `CODEX_PATH` |
| `queue_overflow` | Agent 输出过载，通知队列溢出 | 可重试 / 续接；检查工具输出体量 |
| `queue_timeout` | 并发槽位排队超时 | 调大 `max_concurrency` 或 `agent.acp.queue_timeout` |
| `guardrail_paused` | 重复调用护栏暂停 | 调 `repeat_warn` / `repeat_pause` 或改提示词 |
| `llm_provider_incompatible` | 供应商不支持所需协议 | 改 `llm_mode` 或换模型 |
| `llm_not_configured` | 项目未配置模型或密钥 | 在「设置 → 模型」配置 |
| `store_unavailable` | Agent 存储不可用 | 查系统库 |
| `service_stopping` | 实例停机中 | 稍后重试 |
