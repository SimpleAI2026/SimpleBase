# Tasks

## 1. 首页样例入口与登录态

- [x] 1.1 `ui/src/composables/useStarterLaunch.ts` 改为跳转工作台路由（`agent-threads` + `starter` query），不再跳到只负责门户的 `agents`；为旧 `/console/agents?starter=` 增加保留参数的兼容重定向
- [x] 1.2 `ui/src/pages/Home.vue` 在本地已有访问令牌但 `user` 未加载时恢复身份（复用 `auth.bootstrap` 或同等恢复入口），恢复期间不弹登录框、不丢 starter 意图；无令牌时保持公开首页
- [x] 1.3 `useStarterThread` 改为只在会话创建成功且首次轮次提交被接受后写 `markStarterSent`；创建/发送失败保留 query 与重试入口，重试不重复建会话；项目切换时清理本次 in-flight 状态
- [x] 1.4 更新 `ui/tests/useStarter.test.ts` 与 `ui/tests/StarterFlow.test.ts`：断言实际跳转目标是工作台，使用真实 router 并挂载 `AgentWorkspace`，验证会话只创建一次、种子发送一次；新增 create/发送失败重试与重复进入用例
- [x] 1.5 新增首页登录态用例：仅有 token 时刷新首页仍可确认 starter 并创建项目、不打开 LoginModal；无 token 行为不变
- [x] 1.6 更新 `tests/e2e/cases/01-home/03-starter-prompts.sh`：使用当前三个模板 id/文案，并断言确认后进入工作台、自动创建会话与发送种子提示词

## 2. 会话深链、路由与项目记忆

- [x] 2.1 `AgentWorkspace` / `useThreadNavigation` 支持 `/console/threads/:threadID`（或由路由把 path 转为 query 规范形式），直接打开时选中并加载目标会话；目标不在当前群时切换群；不得被默认第一条覆盖，也不得把回退选中的第一条写进 `lastThreadId`
- [x] 2.2 启动时恢复 `route.query.tag` 到对应群；切换群/会话后 URL 保留正确的 `tag` 与 `thread`；`?tag=&thread=` 刷新行为有单测
- [x] 2.3 为旧 `/console/agents?thread=` / `?starter=` 深链增加兼容跳转到工作台并保留参数；更新 `tests/e2e/cases/02-agents/` 中 04/06/08/09/10/11 的旧路径
- [x] 2.4 `lastThreadId` 改为项目级存储键（或封装读写工具），读取后校验会话仍属于当前项目；项目切换后按钮隐藏/失效，会话删除后不再跳转；使用命名路由跳转
- [x] 2.5 `AgentRunView` 的「新建会话」不得再只跳 `/console/threads`：实现真正的创建会话流程，或移除该按钮并统一为「进入协作群」；补组件/路由用例
- [x] 2.6 增加路由级测试：直接打开 path、带 tag 刷新、旧地址重定向、目标会话不在当前群、目标不存在、运行页会话跳转

## 3. 控制台布局、队列与时间窗口

- [x] 3.1 从 `AgentFleet.vue` 移除 `RunningNowCard` 与页面级队列状态/展示；删除或停止使用该组件，清理 `useAgentFleet.queue`、相关 i18n（`queueTitle`/`queueEmpty` 等）、注释与单测；后端调度队列、`/agents/insights.queue` 字段与统计接口保持兼容
- [x] 3.2 移除 `AgentFleet.vue` 与页签重复的「进入协作群」按钮；保留页签作为跨页入口
- [x] 3.3 让云助手两页共用一致的页签行/页头顺序，切换时页签行垂直位置不变；页签与内容间距符合 `ui/AGENTS.md`；把页签高度、workbench 视口高度从单一来源（共享布局组件或 CSS 变量）计算，删除硬编码 `3.25rem` 与不存在的 `AGENT_TABS_OFFSET` 注释
- [x] 3.4 `AgentCapabilityNotice` 仅在至少一种提示可见时渲染根节点；移除固定 `mb-4`，由父布局 gap 控制间距；补全为 false 时 DOM 不存在的单测
- [x] 3.5 集群页与 `AgentRuntimeCard` 的窗口选项改为 `7d` / `30d` / `all`；`all` 请求不再 400；日均在 `all` 下隐藏或按实际数据范围计算；补两页切换与旧响应乱序用例
- [x] 3.6 补 375px 和桌面宽度下「无提示 / unknown / blocked」三种状态的工作台输入区可见性回归；补页签切换的布局稳定性断言

## 4. 页面状态、能力门禁与配置完整性

- [x] 4.1 `useAgentFleet.load()` 按实际数据计算是否为空，空项目显示 `SbAsyncRegion` 空态与「新建助手」入口；身份筛选无匹配显示无匹配空态；补对应单测
- [x] 4.2 列表视图的运行按钮与卡片视图一致，对停用助手禁用；补单测
- [x] 4.3 `useAgentCapabilities` 增加 `loading`/`settled` 语义：初始加载不渲染确定性的 unknown；只有请求失败才是 unknown；为重试/挂载补状态用例
- [x] 4.4 修复 `AgentFleet.loadAuxiliary` 在 `default_model` 为空时提前返回导致跳过能力探测的问题；模型下拉逻辑不影响 `capsState.reload()`
- [x] 4.5 统一发起点门禁：集群卡片、详情页、starter 自动发送与工作台共用「是否允许发起运行」判断；明确不可用时全部禁用并展示同一原因，unknown 不阻断；补各入口用例
- [x] 4.6 `useAgentCapabilities`、`useAgentFleet.fetchInsights`、`useAgentWorkspace.refreshTagsAndPrefetch` 增加项目/窗口/请求序号守卫；补延迟响应乱序测试，旧响应不得覆盖当前数据
- [x] 4.7 修复助手配置数据完整性：为前端 API 层补已有 `GET /agents/:agentID` 的调用（或在打开前取得完整快照）；`agent-view.ts` 保留 `system_prompt`、`tool_ids`、`model_override` 所需字段；`useAgentBuilder` 从完整记录回填，`description` 与 `system_prompt` 分离，只向 PATCH 提交实际改动字段，未展示字段不发送
- [x] 4.8 集群页与详情页向 `AgentBuilderModal` 传入 MCP Server 与内置 Server 列表，工具步骤展示真实数据；补向导用例：只改名称/护栏时保留系统提示词、工具、模型、MCP
- [x] 4.9 清理 `AgentFleet` 过时注释（消耗分布/实时队列）、`AgentConsoleTabs` 过时高度常量说明与 `AgentStatTiles` 无消费的 `period` prop

## 5. gocloudagent 运行语义与边界

- [x] 5.1 修复 ACP 错误/结束事件闭环：401、404、`max_tokens` 等终止性事件必须转为 `RunResult` 错误，落 `failed` 与稳定错误码；RPC 错误路径保留并用测试锁住；不得让 run 落 `completed`
- [x] 5.2 `acpExecutor.Run` 对 `Prompt` 返回的错误同样做 `wrapACPError`；`session/new` / `initialize` / 子进程退出 / 队列溢出分别落到 `acp_handshake_failed` / `subprocess_exit` / `queue_overflow`，不再退化为通用上游错误
- [x] 5.3 统一护栏语义：保留与 `systemdb.AgentGuardrails` 一致的「零值取默认」行为，修正 `GuardLimits` 的「`Pause<=0` 只告警」错误注释并补零值用例；赋值或删除 `PromptResult.GuardrailStopped`，同步 README
- [x] 5.4 `agent.acp.workspace_root` 为空时由装配层落到 `<storage.data_dir>/agent-runs`（与配置示例/文档一致），显式配置优先；run 结束清理子目录；补空值/显式值/清理用例
- [x] 5.5 删除 `gocloudagent/acp/conn.go` 中 `acp-go-sdk` 比较等陈旧注释，更新 README/AGENTS 中执行内核与协议客户端口径；明确 `thirdparty/kora` 不在依赖边界内
- [x] 5.6 增加执行内核依赖边界测试：`gocloudagent` 与根模块的 `go.mod`/依赖图不得出现第三方 ACP SDK 或 Eino；生产执行路径仅经外部 `codex-acp`（测试注入的 fake executor 除外）；不把 `codex -acp` 当作可用命令
- [x] 5.7 记录 `MCP Header` 中 run 委托令牌被写入临时 `config.toml` 的现状与决策依据：本变更不改传输，仅澄清文档口径并列为后续安全/兼容评审项
- [x] 5.8 修复 `PromptResult.Text` 在 `endTurn` 清空文本后才读取的问题，保证正常回复正文完整
- [x] 5.9 `session/load` 在关闭回放抑制前先排空通知队列，避免重放文本混入本轮结果
- [x] 5.10 保留 `ToolContent._meta`（diff kind）；修复 `RedactSecrets` 对已脱敏 JSON 的二次改写

## 6. gocloudagent 测试补齐

- [x] 6.1 扩展 `acp/fake_agent_test.go` 脚本：权限请求（`session/request_permission`）、`session/resume`、`session/load`、孙进程树、通知溢出、记录 `session/cancel`、401/404/max_tokens 错误
- [x] 6.2 新增 `acp/conn_test.go`：并发请求 id 匹配、超时、ctx 取消、关闭后的调用、通知与响应顺序/flush、阻塞 handler 下队列溢出、服务端反向请求结果/错误、非法 JSON 行
- [x] 6.3 新增 `acp/runner_lifecycle_test.go`：Start 参数/不存在二进制/Prepare 失败/握手超时/`session/new` 缺失；Prompt 未 Start/Close 后；Close 幂等；Start 失败清理；Resume 优先 `session/resume`、回退 `session/load` 抑制回放、无恢复能力报错
- [x] 6.4 新增进程与取消测试：Cancel 确实写出 `session/cancel`、宽限后整组回收、已退出进程不被宽限 goroutine 误杀、孙进程回收、stderr 截断/脱敏、LiveAgents 恢复基线
- [x] 6.5 新增 `acp/profile_codex_test.go`：render config 快照、TOML 转义、provider/instructions/MCP/headers/环境变量、目录权限与文件权限、`CodexHome`/`TmpDir`、`ClassifyError` 表、`ToolView`（command/file/mcp/subagent、diff、exit code）
- [x] 6.6 新增 `acp/guardrails_test.go` 与事件测试：阈值边界、不同工具/参数重置、只告警模式、warn/pause 事件顺序、`endTurn` 的 stop/error/canceled/max_tokens/RPC 错误路径
- [x] 6.7 新增 `cloudagent/runtime_test.go`：StartRun 成功/失败、prepare 与 Cleanup、无模型/Provider 错误、工作区创建清理、环境白名单、`Capabilities`、`wrapACPError` 全表、collector 事件映射、错误事件驱动终态、线程占用、idle/hard timeout
- [x] 6.8 新增 `agentcore` 测试：`ToolCallGate` 的获取/释放/超时/按 run 清理，`ProcessRunner` 的 argv/环境/输出限幅/超时/非零退出，`ValidateExecutable`、`RedactSecrets`、`Truncate`
- [x] 6.9 扩展 `cli` 测试：配置掩码与 set 校验、`run/resume` 传递 ACP session id、MCP check/allow-private、群定义文件持久化、chatclient 错误与脱敏
- [x] 6.10 扩展 `group` 与 `mcp` 测试：任务/轮次状态迁移表、终态吸收、ConfirmPlan 成功路径、订阅/恢复；MCP 客户端未注入 HTTPClient 时 fail-closed、关闭错误与 stdio 口径
- [x] 6.11 纠正 README 与 fake agent 的虚假覆盖声明（权限/取消/testdata 回放/GuardrailStopped），确保测试文件真实存在
- [x] 6.12 运行 `(cd gocloudagent && GOWORK=off go test -race ./...)`；如需要覆盖数据，使用隔离的 `GOMODCACHE`/`GOCACHE` 运行 `-cover` 并记录，不把工具链权限错误当作代码失败

## 7. 接管旧 OpenSpec 未完成项

- [ ] 7.1 [replace-gocloudagent-runtime-with-codex-acp 9.1] 单助手 direct/gateway 两种模型路径各跑通一次流式 run，token 正确落库，`sys_llm_traces` 形态符合模式
- [ ] 7.2 [replace 9.2] 子代理嵌套与 diff 渲染；护栏告警与暂停
- [ ] 7.3 [replace 9.3] 只读助手 / 委托不足 / headless：三条路径都拒绝写且错误码正确
- [ ] 7.4 [replace 9.4] 协作群：Plan 确认、人工待办、子 run 二级续接
- [ ] 7.5 [replace 9.5] 取消与停机：无孤儿进程，run 落 `canceled`
- [ ] 7.6 [replace 9.6] 前台回归：门户 → 详情 → 运行流 → 工作台；旧路由重定向；375px E2E 夹具（含本变更 §2.3 的路径更新）
- [ ] 7.7 [replace 9.8] reset 全流程演练：空实例 → 启动探活 → 建助手 → direct/gateway 各跑一次 → 重启后 `Converge` 正常
- [ ] 7.8 [replace 9.9] 版本对齐：前后端同版本镜像打包，验证旧 v3 前端连新后端时明确失败；产物或凭据不可得时记录阻塞/SKIP，不编造结论
- [x] 7.9 [refine-agent-console-tabs-and-runtime-monitor 5.4] 手动回归：两张页签切换与深链、375px 工作台输入框可见、大盘卡片空态与有数据态、断网后能力提示可重试
- [x] 7.10 [refresh-home-starters-with-app-examples 6.2] 前端 `yarn typecheck && yarn test && yarn build`
- [x] 7.11 [refresh 6.5] `scripts/examples-verify/verify.sh --only jd,wechat,x-feeds`
- [x] 7.12 [fix-agent-run-timeout-and-replan 5.5] 手工冒烟：制造空闲超时，确认文案与「继续」入口、群轮次不再自动重派
- [x] 7.13 同步删除 `replace` 与 `refine` 增量 spec 中要求「实时队列 / 保留 RunningNowCard」的文本，并在旧 tasks 中注明已由本变更接管；避免归档顺序造成规范冲突
- [x] 7.14 复核 `complete-home-starter-delivery`：标注其 `starter_template`/`starter_stage`/交付卡片方案已过期、不再实施；同时在本变更修正 `docs/workbench/agent.md` 的旧描述
- [x] 7.15 真实模型/真实二进制验收受环境阻塞，已如实记录 SKIP；旧变更对应任务保留原状并记录接管/SKIP 说明；不修改与云助手无关的旧变更范围

## 8. 验证与收尾

- [x] 8.1 `openspec validate fix-cloud-agent-console-integration --strict` 通过
- [x] 8.2 `CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`go test ./internal/app -run TestArchitectureGate`、`TestKernelResidueFiles` 通过
- [x] 8.3 相关根模块测试：`go test ./internal/agentrun ./internal/api/agenthttp ./internal/config ./internal/app`
- [x] 8.4 `(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race ./...)` 通过
- [x] 8.5 `(cd ui && yarn lint && yarn typecheck && yarn test && yarn build)` 通过，覆盖率不低于既有阈值
- [x] 8.6 运行首页 starter、云助手页签/深链、375px 工作台、旧路由重定向相关的 E2E；按 §7 记录真实模型/镜像验收的 PASS/FAIL/SKIP
- [x] 8.7 更新 `ui/AGENTS.md`（页签行/高度与共享布局约定，如实现采用新约定）、`docs/workbench/agent.md`、`docs/ops/acp-runtime.md`、`gocloudagent/README.md`，清理 `acp-go-sdk`/`codex -acp` 等陈旧表述
- [x] 8.8 检查最终 diff 不包含公开 API 路径/错误形状/SSE 帧变化，不新增依赖、不改系统库 schema；旧 OpenSpec 规范冲突已消除

## 实施记录（2026-12-15）

- 进度：64/72；剩余 7.1–7.8。
- 前端：`yarn lint`、`yarn typecheck`、`yarn test`（192 个文件 / 1922 个测试，语句 96.6%、分支 90.13%、函数 90.38%、行 96.6%）、`yarn build` 通过。
- 后端：`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、`go test ./internal/app ./internal/agentrun ./internal/api/agenthttp ./internal/config ./internal/systemdb` 通过；`gocloudagent` 的 `go build` / `go vet` / `go test -race ./...` 通过。
- OpenSpec：`openspec validate fix-cloud-agent-console-integration --strict` 通过。
- E2E：`01-home/03-starter-prompts`、`02-agents/11-mobile-workspace`、`04-dashboard/01-cards` 已用验证用 headless Chrome + `--cdp` 实际执行并 PASS（含能力三态 × 375/1280 视口、unknown 重试恢复、页签位置稳定性、`/console/threads/:threadID` 深链、旧 `/console/agents?thread=` / `?starter=` 重定向、大盘卡片渲染与刷新）。默认浏览器 CLI 自动启动在当前沙箱受限，因此以独立 Chrome 进程连接 CDP 完成；fixtures 与服务已停止。
- examples 冒烟：修复 `scripts/examples-verify/bootstrap.mjs` 的首次登录强制改密（使用确定性派生口令，后续 bootstrap 进程优先复用改密后的口令，避免把口令落盘和反复撞旧口令触发登录限流），并修复 `start_bff` 未向新版示例传递 `JD_PORT` / `WECHAT_PORT` / `FEEDS_PORT` 的端口适配。`verify.sh --only jd,wechat,x-feeds` 三站 A/B 全流程 PASS（fail=0、partial=0）。
- 真实 `codex-acp` / 真实模型 / 旧 v3 镜像验收：环境与凭据未满足，7.1–7.8 保持未完成并如实记录 SKIP，不伪造 PASS；旧 change 的 9.1–9.6 / 9.8 / 9.9 保持未勾选并在其 tasks.md 记录接管与 SKIP。其中 7.6 的旧路由重定向与 375px 部分已由 E2E PASS，门户→详情→运行流→工作台需要真实 run；7.7 需要真实模型/镜像做 reset 演练；7.8 需要旧 v3 产物。
- 7.9 已用自动化等价回归完成：浏览器 E2E 已验证页签切换、会话深链、375px 工作台输入区可见、unknown 重试恢复与大盘卡片渲染/刷新；`AgentRuntimeCard` 的空态/有数据态由 `agent-capabilities-tabs.test.ts` 组件测试覆盖。复核时 `agent-capabilities-tabs`、`AgentWorkspace`、`agent-fleet-page`、`home-starter-workspace-integration` 四个测试文件 87 项全部通过。
- 7.12 已用自动化等价回归完成：`internal/agentrun` 的 `TestCollabGroupRunnerRunTaskRunTimeoutCode` 验证 `run_timeout` 与 end 帧；`gocloudagent/group` 的 `TestEngineTransientFailureFailsTurnWithoutReplan` 验证瞬时超时轮次失败且不重派；前端 5 个测试文件 138 项覆盖超时文案、「继续」入口与轮次恢复。未修改本地 `config.yaml`，不伪造手工实例步骤。
