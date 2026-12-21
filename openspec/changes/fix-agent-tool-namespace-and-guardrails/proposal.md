# Proposal

## Why

真实运行（线程 `6f2b0fa2-25db-451d-b741-41b03548e55f`，模型 `deepseek-ai/DeepSeek-V4.1-Flash`）暴露 MCP 工具 `unsupported call`、模型反复重试、最终撞上重复调用护栏，以及同一轮上游因默认输出上限截断（`reason: max_output_tokens`）导致 codex 断流重连。隔离实例真实 codex-acp 复跑进一步确认：出站 `function_call` 去掉 `namespace` 会导致 `unsupported call`，把命名空间与扁平全名一起回传也会被 Codex 再次拼接；只有保留 `namespace` + 短 `name` 才能让 Codex 的 `(namespace, name)` 工具注册表命中（见 design D1）。

同轮还确认三个独立缺陷：上游默认输出上限偏小；助手的 `guardrails.repeat_warn/repeat_pause` 在控制台可配、在服务端落库，却从未注入运行时，阈值恒为默认 4/8；护栏暂停提示不包含被拦工具与次数。它们都不改变公开路由，但会让长任务在无人值守时失败得毫无线索。

## What Changes

- **锁定 Responses 命名空间工具的往返形状**：请求侧把 `type:"namespace"` 子工具展开成 `<namespace>__<name>` 给模型，出站把已声明命名空间的调用还原为 `namespace` + 短 `name`；普通 `function` 工具不写空 `namespace`，输入历史仍合并还原为扁平名。真实会话判定该形状是 Codex 可分派的唯一选项。
- **Responses 路径回填默认输出上限**：请求未指定 `max_output_tokens` 时按新增配置 `llm.responses_default_max_tokens`（默认 8192，0 表示不回填）填给上游，避免推理模型被供应商默认上限截断后触发客户端重连风暴。chat 路径保持透传不变。
- **护栏阈值真正接线**：`internal/agentrun` 把助手记录的 `guardrails.repeat_warn/repeat_pause` 经 `agentbridge.RunContext` 传给 `RuntimeProvider.Prepare`，写入 `cloudagent.RunPreparation.Guardrails`；零值仍按 4/8 归一。
- **暂停诊断可读**：`guardrail_paused` 的后端 message 追加结构化诊断「重复调用 `<tool>` `<n>` 次」，前端与既有 `acp_handshake_failed` 同法拼接，用户直接看到被拦的调用与次数。
- **写操作不重试**：能力段提示词明确「写命令返回 `write_not_allowed`、`confirmation_denied` 或已取消时 MUST NOT 重试或换名绕过，只报告一次」，从源头减少无意义重试。
- **观测补齐**：run 结束时记录 `guardrail_kind` / `guardrail_tool` / `guardrail_count`；上游调用失败记录 `provider` / `base_url` / `upstream_status` / `upstream_message`（不含密钥），不再只靠子进程 stderr 推断。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `llm-gateway`：`Responses API 是有状态子集` 需求补充命名空间工具的展开与回传形状、输入历史还原、默认输出上限；新增「上游调用失败诊断」需求，约束失败日志只含元数据。
- `agent-collaboration`：新增「重复调用护栏」需求（阈值来源与暂停诊断的形状）；`安全边界与 fail-closed` 需求补充写操作被拒绝或取消后禁止重试的提示词口径。
- `console-ui`：新增「运行失败保留结构化诊断」需求，规定 `guardrail_paused` 与握手失败一样展示后端诊断片段，而不是只显示一句固定文案。

## Impact

- 后端：`internal/api/llmhttp/oai_responses.go`（工具展平、`function_call` 形状锁定、默认上限）、`internal/llmgateway/service.go`（上游失败日志）、`internal/config`（新增 LLM 配置项）、`internal/agentbridge/{context.go,runtime_provider.go,prompt.go}`、`internal/agentrun/{run.go,group_runner.go}`（护栏注入）、`gocloudagent/cloudagent/runtime.go`（暂停诊断与 finish 字段）。
- 前端：`ui/src/utils/agent-errors.ts`、`ui/src/locales/{zh-CN,en-US}.ts`；护栏暂停文案从固定句改为「固定句 + 诊断片段」。
- 契约：不新增或变更公开路由、错误信封与 SSE 帧结构；保留 `function_call.namespace` 的还原形状，普通 `function` 工具与 chat 路径零影响。
- 配置：`config.example.yaml` 与 `internal/config` 增加 `llm.responses_default_max_tokens`；默认值使现有部署行为更宽松（上限从供应商默认提升到 8192）。
- 验收：`internal/api/llmhttp`、`internal/agentbridge`、`internal/agentrun`、`gocloudagent/cloudagent` 定向测试；前端 `typecheck` + `test` + `build`；用真实 codex-acp 会话复跑 feeds 长度任务，确认 MCP 工具可被分派、`run finish` 非 `guardrail`、日志无 `unsupported call` 与 `max_output_tokens` 截断。
- 不新增第三方依赖，不改数据表结构，不改 `guardrails_json` 的序列化格式。
