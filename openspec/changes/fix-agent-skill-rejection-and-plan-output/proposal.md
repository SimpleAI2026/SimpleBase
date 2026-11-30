# Proposal

## Why

一个通用助手会话（thread `251082ff`，run `20368118`）里 18 次工具调用有 10 次以 `skill_not_loaded`「当前回合没有加载该命令」被拒，最终以「已达到工具调用上限（8 次）」收场；同一批问题在其它路径上表现为：群轮次执行期间对话区没有任何输出、固定助手会话看不到 Plan 卡、Plan 确认弹窗里「移除任务」不生效。根因横跨技能文档注入、`plan` 工具校验、群轮次事件通道与前端帧处理，属于可复现的契约缺陷，需要一次性修掉。

## What Changes

- **技能文档完整注入**：已加载模块的参考文档与顶层索引（调用约定 / 结果协议 / 模块→命令对照）全部进入提示词，不再把 9 个模块的正文截在 8192 字符；总量超限由单测拦住，而不是静默截断。
- **拒绝可自纠**：模块已加载但命令名写错返回 `usage` 并列出本轮可用命令；只有模块确实未加载才返回 `skill_not_loaded` 并列出已加载模块。CLI 补 `--help` / `help`，`unknown command` 列出可用命令。
- **`plan` 单助手容错**：步骤状态同义词归一、缺 `id` 自动编号、`name` / `description` 代替 `title`、无目标的分派忽略；失败消息列出允许取值；重放历史时跳过失败的 `plan` 调用。群约束校验口径不变。
- **迭代预算收尾**：达到模型调用轮数上限时追加一次不带工具的收尾调用，给出结论 / 未完成事项 / 下一步；文案改为「模型调用轮数」；云端默认轮数与 CLI 对齐（12），默认 run 时限同步放宽。群轮次子 run 因上限结束时触发一次有界再规划。
- **文本工具协议**：流式回复里 `TOOL_CALL` 之前的说明文字照常输出，`TOOL_CALL` 行仍被解析为调用；历史回放使用协议规定的单行形状。
- **群轮次实时输出**：子 run 事件写入该 run 的事件缓存，`task` 帧带 `run_id`；前端按任务二级续接，任务完成帧的 `result` 回填气泡，轮次结束后以落库消息刷新。
- **前端 Plan 展示**：固定助手会话绑定 `plan` 帧并渲染 Plan 卡（含历史重放）；转换器补齐 `evidence` / `summary` / `next` / `confirm.reason` / `question` / `options` / `editable` / `need_summary`；处理 `progress` 帧；任务内助手的 `plan` 帧不改写任务列表。
- **计划确认编辑生效**：前端按服务端契约提交 `remove`，计划不可编辑时禁用编辑控件；后端 e2e 锁定该契约。
- **确认超时可区分**：超时返回 `confirmation_timeout`，不再与用户拒绝（`confirmation_denied`）混为一谈。
- **提示词口径对齐**：删除指向不存在的「编辑助手 → 允许写操作」开关的文案，模块描述不再声称只读。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `agent-collaboration`：新增技能文档完整注入、命令拒绝自纠、迭代预算收尾、`plan` 单助手容错、文本协议流式解析、群轮次实时输出、确认超时区分等要求。
- `console-ui`：新增执行期实时输出与完成后一致、固定助手会话 Plan 展示、计划进度与确认信息完整展示、计划确认编辑生效、迭代上限提示等要求。

## Impact

- 受影响代码：`internal/agentbridge/agentskills/{skills.go,simplebase/SKILL.md}`、`internal/agentbridge/{skilltool.go,prompt.go,modules.go}`、`internal/sbcli/run.go`、`gocloudagent/plan/{validate.go,tool.go,types.go}`、`gocloudagent/agentcore/{model_stream.go,stream.go,model.go}`、`gocloudagent/cloudagent/{runtime.go,confirmation.go,mcptool.go}`、`gocloudagent/mcp/limits.go`、`gocloudagent/group/engine_exec.go`、`internal/agentrun/{group_runner.go,plan_tools.go,confirm.go}`、`internal/config/{config.go,config.example.yaml 注释}`、`ui/src/services/{agent-stream.ts,converters/agent.ts,types/agent.ts}`、`ui/src/composables/{useAgentConversation.ts,useAgentCollaboration.ts,agent-collab-events.ts,agent-collab-plan.ts,useThreadNavigation.ts,useAgentRunLayer.ts}`、`ui/src/components/agent/{AgentPlanCard.vue,PlanConfirmDialog.vue}`、`ui/src/pages/AgentManager.vue`、`ui/src/utils/plan-replay.ts`（新增）、`ui/src/locales/`、`gocloudagent/docs/pi-guide.md`。
- 不改变：公开 API 路径、错误信封形状、SSE 帧类型集合与既有帧字段；`skill_not_loaded` / `usage` / `invalid_plan` / `confirmation_denied` 等既有错误码语义（新增 `confirmation_timeout` 一个取值）；系统库、委托令牌与命令策略的 fail-closed 行为；`gocloudagent` 四个嵌套模块不 import 根模块。
- 配置：`llm.agent_max_iterations` 默认 8 → 12、`llm.agent_run_timeout` 默认 180s → 300s（已显式写在 `config.yaml` 里的实例不受默认值影响）。
