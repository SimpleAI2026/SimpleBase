# Proposal

## Why

SimpleBase 已完成多轮重构（`refactor-module-simplification`、`refactor-ui-simplification`、`simplify-backend-modules`）以及执行内核向 `codex-acp` 的迁移，但 `scripts/loc.sh` 最新实测显示，目标四域的代码体积不降反升，距离 `-20%` 目标仍有较大缺口：

| 区域 | 生产文件 | 注释 | 空行 | 当前代码行 | 相对此前基线 | -20% 目标削减量 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `gocloudagent/` | 69 | 2,844 | 1,164 | **11,716** | +886 | **-2,343** |
| `internal/` | 383 | 12,939 | 5,979 | **63,534** | +978 | **-12,707** |
| `godatabase/` | 74 | 3,202 | 1,093 | **10,302** | +409 | **-2,060** |
| `ui/src/` | 436 | 3,192 | 3,838 | **47,432** | +589 | **-9,486** |
| **四域合计** | **962** | **22,177** | **12,074** | **132,984** | **+2,862** | **-26,597** |

本变更作为**第 4 轮代码简化与优化（Round 4）**，依据 `simplify-code-v2` 技能规范，综合采用**跨模块 `go/packages` + `go/types` 类型精确引用图、AST Type-2 归一化克隆检测、McCabe 圈复杂度热点统计、恒定返回值/未读字段追踪，以及 TypeScript Compiler API + `@vue/compiler-sfc` 模板编译期分析 + i18n 死键扫描**，按「**区分等价 `apply` 与需批准的 `propose` → 保留护栏（`comment_guard.sh`、`TestArchitectureGate`、契约与测试）**」分批写入与实施：

1. **编译器级死代码与残留清理**：消除被同名标识符掩盖的死方法/死函数（如 `(*proc).signal`、`(*Tools).Invoke`、`MCPToolSet.{Names,Remove}`、`(*SSEWriter).write`、`CatalogSyncer.IsSplitBrain`）、只写不读/未使用的 struct 字段（如 `audit.Query.{Kind,Since}`、`PutOptions.IfNotMatch`、`Policy.Concurrency`、`Lease.ProjectID`）、恒定 `nil`/`false` 返回值（`toolOutput`、`answerPermissionQuestion`、`RuntimeProvider.mcpServers`、`gatedConn.acquire`、`decodeJSON`）、Vue SFC 死 props/emits（9 个零传参 prop + `NavMenu` `@navigate` 死 emit）及 **127 个全仓零引用死 i18n key**（`zh-CN.ts` + `en-US.ts` 共 -254+ 行）。
2. **AST Type-2 去重与圈复杂度拆解**：消除跨文件结构同构克隆（`systemdb` 三连 `Create*`、`iamhttp/api_keys_handler` 三连守卫、`datahttp/sql_handler` 三连会话前置、`collection/query` 双解析器、`filedb`+`ducklake` 同步状态机、`AgentDetail`/`AgentFleet` 弹窗、`useTour` 双自动启动器），重点降维高圈复杂度热点（如后端 `ValidateField` CYC=50、`StartDirectRun` CYC=34、`RetryTask` CYC=31、`SerializeValue` CYC=37；前端 `openAgentRunStream` CYC=95、`useAgentCollaboration` CYC=82、`useAgentConversation` CYC=73）。
3. **诚实度量 `-20%` 可行性**：不靠删注释、不压缩单行、不弱化测试凑指标；将「纯等价重构（Apply）」与「需要架构/产品确认的边界或功能裁剪（Propose）」严格分开计算。

## What Changes

- **模式与纪律**：只做源码级可核验的优化，先补齐/确认基线与特征测试再编辑；每个检查点只处理一个模块域或一类职责，独立验证、独立可回滚。
- **第 1 域：`gocloudagent/`**（当前 **11,716** 代码行，-20% 目标 **-2,343** 行）：
  - **Apply（等价精简，预计 -560 ~ -780 行，-4.8% ~ -6.7%）**：清理编译器级实锤死代码（`(*proc).signal`、`(*ToolCall).StartedAt`、`(*Tools).Invoke`、`var _ = strconv.Itoa`、`isTransientRunCode`、`transientRunError`、`registry.activeCount`）、死字段（`Policy.Concurrency`）与恒 `nil`/`false` 返回值（`toolOutput`、`answerPermissionQuestion`）；收敛 `question.go`/`confirmation.go`、消除 `group/engine_exec.go` 五重 `failTurn` 重复、`acp/profile_codex.go` 合并重复 TOML key 函数与用 `slices.Sorted(maps.Keys(...))` 替换手写排序；降维高圈复杂度函数（`RetryTask` CYC=31、`step`/`replan` CYC=27、`StartRun` CYC=21、`Normalize` CYC=24）。
  - **Propose（需批准的边界/功能裁剪以达成 -20%，合计可达 -2,050 ~ -4,150 行）**：裁剪 `gocloudagent/cli/group_*` + `chatclient.go` 本地群模式（-1,234 行）或整体剥离 `gocloudagent/cli`（-3,139 行）；合并单实现 `acp.Profile` 接口（8 方法仅 `codexProfile` 1 实现，~-200 行）；清理零生产引用导出符号。
- **第 2 域：`internal/`**（当前 **63,534** 代码行，-20% 目标 **-12,707** 行）：
  - **Apply（等价精简，预计 -5,800 ~ -7,900 行，-9.1% ~ -12.4%）**：清理实锤死符号/字段/恒 `nil` 返回（`data_handler.go` 死方法与重复 `loadDocumentWithMode`、`MCPToolSet.{Names,Remove}`、`(*SSEWriter).write`、`UserService.WithClock`、`audit.Query.{Kind,Since}`、`PutOptions.IfNotMatch`、`GoFunc.ArchivedAt`、`RuntimeProvider.mcpServers` 恒 `nil` error）；合并 AST Type-2 跨文件克隆（`systemdb` 三连 `Create*`、`iamhttp/api_keys_handler` 三连守卫、`datahttp/sql_handler` 三连会话前置、`collection_aggregate`+`schema_aggregate`、`agentbridge/access_llm`+`httpkit/audit`、`auth/oauth2` 双请求体、`catalog/sql_repository` 列表查询、`collection/query` 双递归解析器）；推进 `systemdb`（65 处 `s.conn()` / 58 处 `Scan`）、`config` tag 表驱动化、`datahttp/kv_cmd_*` 与 `sbcli` 收敛；降维高复杂度热点（`ValidateField` CYC=50、`VectorSearch` CYC=38、`StartDirectRun` CYC=34）。
  - **Propose（需批准的范围/功能裁剪以达成 -20%，合计可达 -10,550 ~ -15,350 行）**：外移/裁剪 `sbcli/dev_*`（-1,628 行）或整体外移 `internal/sbcli`（-3,495 行）；裁剪 E2B 兼容层（~-1,800 行）；裁剪内置 HTTP MCP 桥或 `oai_responses.go`（-950~-1,700 行）；评估冗余单实现内部接口（`internal/` 实测 101 个 0/1 实现接口中非 `ports` 边界的薄抽象）与清理零生产引用导出符号（~-450 行）。
- **第 3 域：`godatabase/`**（当前 **10,302** 代码行，-20% 目标 **-2,060** 行）：
  - **Apply（等价精简，预计 -1,220 ~ -1,650 行，-11.8% ~ -16.0%）**：清理 `IsSplitBrain` 死方法、`Lease.ProjectID` 未读字段，消除 `gatedConn.acquire` 与 `decodeJSON` 恒 `nil` error 返回；抽取 `godatabase/internal/syncx` 合并 `filedb/remote*` 与 `ducklake/syncer_*` 状态机（~-550~-750 行）；收敛 `kv` 5 类仓库重复骨架构件（~-350~-450 行）；消除 `ducklake/inspect.go` 重复扫描并降维高圈复杂度热点（`SerializeValue` CYC=37、`EnsureLocalCatalog` CYC=31、`Flush` CYC=29、`Open` CYC=27、`EnsureInstanceFormat` CYC=26）。
  - **Propose（需批准的范围/导出决策项以达成 -20%，合计可达 -2,040 ~ -2,550 行）**：外移/移除 `godatabase/cmd` 本地运维 CLI（-660 行）；清理零生产引用导出/仅测符号（~-160 行）。
- **第 4 域：`ui/`**（`ui/src/` 当前 **47,432** 代码行，-20% 目标 **-9,486** 行）：
  - **Apply（等价精简，预计 -5,200 ~ -7,250 行，-11.0% ~ -15.3%）**：清理零引用 `components/ui/avatar/` 及 14 个零引用 shadcn 子组件、清理 **127 个实锤全仓零引用死 i18n key**（`zh-CN.ts` + `en-US.ts` 双树共 **~-260 行**）、清理 **9 个死组件 prop + 1 个死 emit**（`NavMenu` `@navigate`、`BrandLogo.markOnly`、`TrendChart.hideControls` 等）及死导出类型（`LlmMessage`/`LlmTokenUsage`、`tourById` 等）；收敛 `services/converters`、`http-api`、`AgentLaunchModal`、`AgentRunsTable`、`KvEditorShell`、`useTour`；按 McCabe 复杂度拆解 `openAgentRunStream`（CYC=95）、`useAgentCollaboration`（CYC=82）、`useAgentConversation`（CYC=73）、`useAgentSender`（CYC=63）、`useThreadNavigation`（CYC=52）。
  - **Propose（需批准的边界/契约裁剪以达成 -20%，合计可达 -8,400 ~ -11,550 行）**：收敛仅单次使用的 `*Wire` 镜像类型（-900~-1,300 行）；随后端裁剪联动下线对应 UI 模块及剩余 `locales` 条目。

### 四域总账（2026-12-19 编译器级深扫更新口径）

| 区域 | 当前代码行 | -20% 目标 | Apply 等价可减 | Propose 批准可减 | 合计潜力 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `gocloudagent/` | 11,716 | -2,343 | -560 ~ -780 (-5.7%) | -1,500 ~ -3,470 | -2,060 ~ -4,250 (-17.6%~-36.3%) |
| `internal/` | 63,534 | -12,707 | -5,800 ~ -7,900 (-10.8%) | -4,750 ~ -7,450 | -10,550 ~ -15,350 (-16.6%~-24.2%) |
| `godatabase/` | 10,302 | -2,060 | -1,220 ~ -1,650 (-13.9%) | -820 ~ -900 | -2,040 ~ -2,550 (-19.8%~-24.8%) |
| `ui/src/` | 47,432 | -9,486 | -5,200 ~ -7,250 (-13.1%) | -3,000 ~ -4,300 | -8,200 ~ -11,550 (-17.3%~-24.4%) |
| **合计** | **132,984** | **-26,597** | **-12,780 ~ -17,580 (-11.4%)** | **-10,070 ~ -16,120** | **-22,850 ~ -33,700 (-17.2%~-25.3%)** |

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `automation`：REMOVED「本地重放与 dev 一致」（Go 端 `simplebase dev` 删除，双端 expect.json 对账不再存在）+ ADDED「本地重放唯一实现」。
- `dev-experience`：MODIFIED「示例工程清单一致」（`simplebase dev` 入口改为 `sbdev.py`）。

实施前已批准四项 `propose`（GCA-P01 方案 A、INT-P01、GDB-P01+P02/P03、UI-P01），因此已移除 `.openspec.yaml` 的 `skip_specs: true` 并补充上述 delta spec。GCA-P02/P03、INT-P02/P03/P04、UI-P02/P03 未批准，保持现状。

## Impact

- **第 1 域 `gocloudagent/`**：`gocloudagent/{acp,agentcore,cloudagent,group,plan,mcp,cli}`。
- **第 2 域 `internal/`**：`internal/{systemdb,api/*http,api/httpkit,config,catalog,collection/query,agentrun,agentbridge,sbcli,sandbox,auth,app,datasource,e2bproto,objectstore}`。
- **第 3 域 `godatabase/`**：`godatabase/{ducklake,filedb,kv,registry,cache,lease,blob,cmd,dialect.go}` 及新增内部包 `godatabase/internal/syncx`。
- **第 4 域 `ui/`**：`ui/src/{components,pages,services,composables,utils,constants}`（`components/ui/**` 仅删零引用死组件，不改风格）。
- **不变量与边界**：遵守 `TestArchitectureGate` R1–R10（`gocloudagent` 只允许依赖 `gosandbox`，`godatabase` 只依赖自身且根包不 import 子包，禁止反向 import 根模块）、`TestKernelResidueFiles`（25 个 `internal/api` 顶层文件锁）、`group/state.go` 唯一状态机权威、S3 磁盘契约与 `keys.golden`、系统库只走 `ducklake` / 用户库只走 `filedb`、密钥不落盘与脱敏契约、`scripts/comment_guard.sh` 注释保护门禁；前端遵守 `ui/AGENTS.md`（不写 `any`、对象用 `interface`、`data-[state=…]`、`zh-CN.ts` ≡ `en-US.ts`、coverage ≥90% 阈值、不改 `package.json`/`vite.config.ts`/`tsconfig.json`）。
