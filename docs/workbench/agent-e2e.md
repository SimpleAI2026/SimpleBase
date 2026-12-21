---
title: 模型联调与验收
order: 3
group: 云助手
---

# 云助手模型联调与验收

本页用于验证云助手（ACP 运行时）的前后端能力。默认单元测试不访问外网；真实模型密钥只在控制台「设置 → 模型」填写，不要写进 `config.yaml`、`.env`、命令行或日志。

## 前置

- `codex-acp` 与 `codex` 在 PATH 上（`agent.acp.command` / `agent.acp.codex_path`），且 `agent.acp.enabled=true`。
- 项目已在「云助手 → 模型」配置供应商、Base URL、模型与 API Key（`sys_llm_settings`，`/console/agents?tab=models`）。
- 探活：`GET /v1/projects/:projectID/agent-workspace-capabilities` 返回 `protocol_version=4`、`acp_ready=true`、`llm_configured=true`。任一项不满足时前端必须明确提示，不要静默降级。

运行时配置、错误码与排查见 [ACP 运行时（codex-acp）](/docs/ops/acp-runtime)。

## 模型出口

Codex 只讲 Responses API，`agent.acp.llm_mode` 决定本轮模型出口：

| 模式 | 行为 |
| --- | --- |
| `auto`（默认） | 供应商原生支持 Responses 则直连其 `base_url`；只支持 Chat Completions 的供应商改走本实例 `/v1/projects/<pid>/v1/responses` 翻译（仍用同一项目 key）。未登记的供应商按 gateway 处理 |
| `direct` | 强制直连供应商 |
| `gateway` | 强制经宿主翻译 |

已登记为原生 Responses 的供应商：`openai`、`azure_openai`、`azure`、`openrouter`、`custom_openai`。项目未配置模型或密钥返回 `llm_not_configured`；供应商协议不兼容返回 `llm_provider_incompatible`。

凭据只经子进程环境变量注入（生成的 `config.toml` 只写 `env_key`），不进 argv、不写盘、不进日志 / 审计 / 错误文案。

## 手工 API 验收

启动服务并使用已有的项目 ID 和 API key（不要把真实 key 复制到文档或日志）：

```sh
./build.sh dev --no-open
P=<project_id>
KEY=<SimpleBase API key>
H="Authorization: Bearer $KEY"
curl -sS "localhost:8080/v1/projects/$P/agent-workspace-capabilities" -H "$H" | jq '{protocol_version,acp_ready,llm_configured}'
TH=$(curl -sS -X POST "localhost:8080/v1/projects/$P/agent-threads" -H "$H" -H 'Content-Type: application/json' -d '{"title":"e2e"}' | jq -r .id)
AG=$(curl -sS "localhost:8080/v1/projects/$P/agents" -H "$H" | jq -r '.agents[] | select(.module=="database") | .id' | head -1)
curl -N -sS -X POST "localhost:8080/v1/projects/$P/agent-threads/$TH/runs" -H "$H" -H 'Content-Type: application/json' \
  -d "{\"content\":\"列出项目里的数据库\",\"mentions\":[{\"agent_id\":\"$AG\"}],\"stream\":true}"
curl -sS "localhost:8080/v1/projects/$P/agent-threads/$TH/runs?limit=20" -H "$H" | jq '.runs[0] | {status,duration_ms,prompt_tokens,completion_tokens,cached_tokens,source}'
```

门户一键运行（内部建会话 + run）用 `POST /v1/projects/$P/agents/$AG/runs`；回放用 `GET /v1/projects/$P/agent-runs/$RUN/events`，群轮次用 `GET /v1/projects/$P/agent-turns/$TURN/events`。

SSE v4 帧类型：`run`、`token`、`thinking`、`tool_call`、`tool_result`、`tool_progress`、`confirmation_required`、`confirmation_resolved`、`plan`、`usage`、`error`、`end`、`guardrail_warning`。无响应时会有 `: ping` 保活；错误帧只带固定 `code` 与文案，不含上游错误详情与密钥。

v4 新增字段：`parent_call_id`（子代理嵌套）、`diffs[{path,kind?,patch?}]`（文件变更块）、`guardrail_kind` / `guardrail_count` / `guardrail_tool`；`end.reason` ∈ `stop | length | canceled | error | timeout | guardrail`。旧 v3 前端连新后端必须明确失败，不要混用前后端版本。

控制台验收：门户 → 助手详情 → 运行流 → 三栏工作台；观察思考中、回复中和工具卡片（含子代理嵌套与 diff）；护栏告警条与护栏终止态；停止后保留已生成内容并显示「已停止」；故意断网后可点击「重试」。

## 自动化回归

```sh
go test ./internal/agentbridge ./internal/api/... ./internal/config ./internal/systemdb
(cd gocloudagent && GOWORK=off go test ./...)
(cd ui && yarn typecheck && yarn test && yarn build)
```

真实模型验收必须跑真实 `codex-acp`（本机需具备两个二进制），不加入默认 CI；`bench/agent/` 的 smoke 把 `GOCLOUDAGENT_BASE_URL` 指向项目级出口 `http://127.0.0.1:<port>/v1/projects/<project>/v1`。旧的 `llm_integration` 标签用例（进程内 native/text 工具协议往返）已随进程内执行内核一起删除。

授权凭据必须经控制台或环境变量读取，不得硬编码进任何 Go/Vue 测试或计划文件。
