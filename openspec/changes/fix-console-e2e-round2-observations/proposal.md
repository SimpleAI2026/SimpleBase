# Proposal

## Why

browser-cli 控制台 E2E 第二轮（批次 `run-20261220-2232`，172 条用例）结论为 0 FAIL、168 PASS、4 BLOCKED，上一轮 11 条缺陷全部复验通过。但报告把 83 条 observation 与 4 条 BLOCKED 一并标成「非缺陷」，而逐条对照当前源码后，其中 12 项问题成立：它们或违背 `tests/browser-cli-e2e/REQUIREMENTS.md` 的验收口径（S3-03 要求可取消上传、LG-05 要求时间校验、TR-01 要求筛选、G-27 要求兜底页），或让用户看到英文内部错误 / 裸 `Not Found` / 空白页，或把外部内核的告警文本拼进了助手回复。这些问题单个都不大，但会直接被用户撞见，适合作为同一批控制台质量修复处理。上一轮变更 `fix-browser-cli-e2e-defects` 的「不在范围」明确把这批项排除在外，本变更补上。

## What Changes

按优先级分三组；每项都已对照源码复核，根因与报告归因有出入处在 `design.md` 说明。

**一、用户可见的错误与空白（P1）**

- **G-27** 路由表追加兜底：未知的 `/console/*` 路径显示「页面不存在」空态并给出返回入口，不再渲染空白布局。
- **G-18** 备份未启用时，后端仍挂载 `/backups*` 路由并统一返回既有错误码 `backup_disabled`（503，信封不变）；设置 → 备份面板识别该码，显示「备份未启用」说明而不是 `Not Found` + 重试。
- **A-17** MCP 运行时未启用时，`POST …/mcp-servers/:id/test` 返回稳定错误码 `mcp_disabled`（仍为 503，文案不变）；控制台把它映射为本地化提示，不再把英文 `mcp is not enabled` 直接弹给用户。
- **S3-02 / S3-03** 对象存储单文件上传改为可多选，并与目录上传共用同一条带 `AbortController` 的上传流水线，进行中显示进度与「取消上传」；取消后已完成对象保留、未开始的不再上传、中断中的不残留。
- **A-08** 外部 codex 内核对未收录模型的告警（`Model metadata for … not found. Defaulting to fallback metadata…`）会以 `agent_message_chunk` 进入助手回复，并与正文无分隔地拼成 `…cause issues.OK`。把这类内核告警从助手正文中剥离（落到 zap 日志），不进入消息流与持久化的助手内容。

**二、交互缺口（P2）**

- **SB-01 / SB-02** 新建沙盒的默认模板取值必须落在可选项内：`default_template`（别名 `base`）不在 `images` 中时回退 `default_image`（`host`），下拉不再初始为空；列表与弹窗对同一镜像的展示保持一致。
- **A-18 / KV-09** Trace 列表与 KV 列表的状态 / 来源 / 类型筛选变更后自动重新查询；Trace 两个下拉补「全部」选项，不再只能靠空态里的「清除筛选」复位。
- **LG-05** 日志起止时间倒置时前端即时提示并禁用查询，不再静默返回 0 条。
- **CR-06** 运行记录弹窗的「已执行 N 次」随执行结果刷新，不再停在打开时的快照。
- **TR-01** 触发器列表增加按事件类型与启停状态的筛选（客户端筛选，沿用现有分页）。

**三、轻量修正（P3）**

- **A-16** 设置 → 模型的 Max Tokens 输入越界或为 0 时钳制到 1–128000 并立即回填，不再暂显非法值。
- **DB-04（行数上限文案）** SQL 工作台把 `row_limit_exceeded` 映射为本地化且可操作的提示（说明如何调大行数上限）；实施第一步先复现并定位报告中「`internal error` 前缀」的来源。

**不改**（复核后归为设计差异或脚本问题，详见 `design.md`）：US-01（项目 owner 可见终端用户页，是个人项目设计的结果，应更新 E2E 需求基线）、G-04（引导账号强制改密已实现，E2E 实例的标志位已被 G-20 用例清除）、DW-05（`chart_needs_group_by` 是有意的兼容判定）、DB-12 的 401（脚本用了不被接受的 `X-API-Key` 头）、S3-07 的 Vite 未代理 `/files`（仅开发环境，需改 `vite.config.ts`，按仓库约束需用户明确授权）、FN-09 Monaco 无语言服务、FN-04 / KV-04 / DOC-06 等设计呈现。

不新增依赖，不新增公开路由，不改公开 API 路径与响应信封；仅「未启用」状态下的错误码由裸 404 / 通用 503 变为稳定码。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `console-ui`: 新增未知路由兜底、筛选即时生效与「全部」复位、日志时间范围校验、运行记录次数刷新、触发器列表筛选、沙盒默认模板可见、Max Tokens 钳制回填、未启用能力与行数上限的本地化提示。
- `file-sites`: 新增控制台对象上传支持多选与可取消。
- `ops-governance`: 新增备份未启用时的稳定错误契约。
- `agent-collaboration`: 新增 MCP 运行时未启用的稳定错误码，以及外部内核告警不得进入助手正文。

## Impact

- 前端：`router/index.ts`、`pages/{NotFound(新增),S3Manager,Logs,CronJobs,FunctionTriggers}.vue`、`components/models/ModelTraceList.vue`、`components/databases/kv/{KvPanel,KvKeyListPanel}.vue`、`components/settings/{BackupPanel,McpServersPanel,ModelDefaultsPanel}.vue`、`components/sandbox/SandboxCreateModal.vue`、`components/cronjob/CronJobRunsModal.vue`、`utils/api-errors.ts`、SQL 工作台错误展示、`locales/{zh-CN,en-US}.ts`。
- 后端：`internal/api/routes_v1.go`（备份未启用时挂载占位处理器）、`internal/api/mcp_handler.go` 与 `internal/api/httpkit/errors.go`（登记 `mcp_disabled`）、`gocloudagent/acp/events.go`（内核告警分流；位置以 design 的定位结论为准）。
- 公开接口：不新增路由；`route_docs.json` 补全五条备份接口的中英文 summary / description（它们此前只有模块归类、没有 `operations` 条目，因测试夹具不挂载备份路由而未暴露）；`GET/POST/DELETE /v1/projects/:id/backups*` 在备份关闭时由 404 变 503 `backup_disabled`（**BREAKING 仅限错误形状**，与备份已启用但服务禁用时的既有行为对齐）；`POST …/mcp-servers/:id/test` 未启用时 `code` 由 `service_unavailable` 变 `mcp_disabled`，状态码与文案不变。需核查 `packages/go-sdk`、`packages/js-sdk` 与 `docs/ops/backups.md` 对 404 的假设。
- 测试：对应 Vitest 与 Go 单测；`tests/browser-cli-e2e` 追加 `retest-round3-*.py` 复测；`TestArchitectureGate` 与 `TestKernelResidueFiles` 必须保持通过（`internal/api` 顶层生产文件数不增加）。
- 不在范围：4 条环境 BLOCKED 的补测前提（A-10 plan 帧、A-15 待审批项、MCP 运行时与备份的开启）、遗留 `bcli_` 测试数据清理、`tests/browser-cli-e2e/lib/ui.py` 迁移到新版 browser-cli 能力。
