# C 类范围决策表（不计入简化收益）

| 功能块 | 原估算有效代码 | 保留能力 | 外移/删除代价 |
| --- | ---: | --- | --- |
| `internal/api/perfbench` | 1,496 | 内置 HTTP/DB/KV 压测场景与阶段报告 | 外移到 `bench/` 需调整 `cmd/perfbench` 和 app 测试；只改变统计归属，不减少实际功能代码 |
| `internal/sbcli/dev_*` | 1,701 | 本地开发校验、apply、回放与种子记账 | 删除会失去 dev/sbdev 双实现与 examples 验证能力，不应为行数删除 |
| `internal/api/sandboxhttp/e2b_*` + `e2bproto` | 1,884 | E2B API/Connect/SSH/WebSocket 兼容 | 删除会直接失去 E2B 协议兼容和现有客户端能力 |
| `internal/api/mcp_*` | 1,175 | 内置 MCP Server、管理接口与子请求派发 | 删除会失去内置 MCP 工具入口 |
| `gocloudagent/cli` | 4,403 | 本地 REPL、session、群聊、MCP 与配置 CLI | 独立模块只移出统计目录；需重审嵌套模块边界，实际代码不减少 |
| `internal/sbcli` | 3,572 | 72+ 资源命令、dev 工具与 Agent skill 命令面 | 移入 `packages/` 只改变归属，公开命令契约与依赖需重审 |

建议全部保留。外移不是等价减码；任何批准后的外移都必须在验收报告单列「外移行数」，不得写成代码简化收益。

用户选择：仅外移 perfbench。已迁至 `bench/perfbench`；外移总行 1,827、有效代码 1,496，其他功能全部保留。
