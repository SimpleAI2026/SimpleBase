# Tasks

> 每个检查点必须贴出 `./scripts/loc.sh` 与 `./scripts/comment_guard.sh` 的真实输出。删注释不算进度；数字不动就回退该批。
> 分级见 `design.md`：A 类等价可直接做，B 类需批准，C 类是范围决策不计入简化收益。

## 1. P0：基线与护栏

- [x] 1.1 记录 `git status --porcelain`、HEAD、未提交改动清单；确认不动用户改动
- [x] 1.2 跑 `./scripts/loc.sh` 存档：`internal 76,741 / gosandbox 20,634 / gocloudagent 16,934 / godatabase 14,321`
- [x] 1.3 生成 `COMMENT_GUARD_BASELINE` 基线（当前为 `gocloudagent/group/fence.go`、`internal/api/cataloghttp/projects.go`），并让 `./scripts/comment_guard.sh` 退出 0
- [x] 1.4 采集测试基线：根模块 `go build ./internal/... ./cmd/...`、`go vet`、`go test ./internal/...`；四个嵌套模块各自的 build/vet/test；`TestArchitectureGate`、`TestKernelResidueFiles`、`gofmt -l`
- [x] 1.5 归档取证脚本与输出（`go/ast` 引用分类、纯转发、单实现接口、8 行窗口重复），供 B 类逐项复核
- [x] 1.6 补 A-5 需要的特征测试：`NewMetrics` 注册集合、`DoctorReport` 快照、`Import` 分批/dry_run、`Factory.Open` 五条失败路径的 release/close 次数、`evict` 顺序

## 2. P1：死代码与未引用导出（A-1、A-2）

- [x] 2.1 删除 `terminalTurn`（`agenthttp/collab_query_handler.go`）、`scopedPolicy`（`api/policy_gate.go`，连带 `auth` import 与文件头索引）、`invalidf`（`agentrun/errors.go`，连带 `fmt` import）
- [x] 2.2 删除 `turnContext`（`agenthttp/collab_coordinator.go`）、`traceToolOutputMax` / `traceToolCardMaxChars`（`systemdb/traces.go`）
- [x] 2.3 逐项复核并删除 `internal/` 内其余零引用导出（实测 85 个 / 185 行类别）：反射、字符串引用、门禁基线需先查
- [x] 2.4 删除 `observability` 的 zap 别名块（75 个别名 + 52 个日志方法变量，全仓仅 1 处测试引用），调用方改用 `zap` 直接调用；保留 `Level`、`Field`、`Option`、`newZapLogger`
- [x] 2.5 删除 `httpkit.FieldString` / `FieldDuration`（纯转发 `zap.String` / `zap.Duration`），8 处调用改直连
- [x] 2.6 `objectstore.KeyBuilder` 的 16 个转发方法：改用 `blob.KeyBuilder`，只在 `objectstore` 保留平台自有 key（descriptor / files / `_system`）；25 处字面量同步改
- [x] 2.7 检查点：预期 `internal −300…−450`；`comment_guard` 通过（这些删除都带同文件代码删除）

## 3. P2：纯转发层与适配器（A-3、B-6）

- [x] 3.1 按文件处理 164 个单行转发：先 `datahttp/adapter.go`（13 个）与 `kv_init.go`（6 个）——`sqlLeaseAdapter` 与 `kvLeaseAdapter` 除声明格式外逐字相同，合并为一个
- [x] 3.2 `httpkit/audit.go`（6 个）、`app/sandbox_store.go`、`app/project_purger.go` 的转发确认「适配器是否真有第二个实现」：有 fake 的保留（Cache/Usage/Audit/LLM 都有测试 fake），无 fake 的内联
- [x] 3.3 `gosandbox/vm/applevm/vmm_darwin.go`、`vm/local/exec.go`、`box/relay.go` 的转发：属于 `net.Conn` 接口实现，保留（接口要求），不内联
- [x] 3.4 `godatabase/dialect.go`、`query.go:Execute`、`filedb/factory.go` 的转发：确认调用点后内联或保留
- [x] 3.5 检查点：预期 `internal −60…−120`、`gosandbox −0`（接口实现保留）、`godatabase −40`；`go vet` 通过

## 4. P3：样板族收敛（A-4）

- [x] 4.1 `systemdb`：把 124 处 `s.conn()` + `if connErr != nil` 收敛为 `onConn(func(*sql.DB) error)`；保留 54 个短函数的返回零值形态
- [x] 4.2 `systemdb`：73 处 `errors.Is(err, sql.ErrNoRows)` 映射收敛到 `queryOne` 已有泛型或 `mapNoRows`，哨兵与文案不变
- [x] 4.3 `internal/api/*http`：85 处 `RequireProject + WriteError` 收敛为 `httpkit.WithProject`，8 个包内保持同一错误映射
- [x] 4.4 `sbcli`：93 处 `need(f, …)` / `mustFlags` 改为参数结构体解码，先补命令输出快照
- [x] 4.5 检查点：预期 `internal −700…−1,000`；逐包 `go test`，`gofmt -l` 无输出

## 5. P4：重复族与长函数（A-5、A-6）

- [x] 5.1 `gosandbox`：`resolveCwd` / `kindOf` / `isNotExist` 收敛到 `vm.ResolveCwd`、`vm.IsNotExist`、`proto.KindName`；`GOOS=linux go vet ./...` 必须过
- [x] 5.2 `internal/config`：`applyYAML` 的 Agent / LLM 内联段抽为 `applyYAMLAgent` / `applyYAMLLLM`
- [x] 5.3 `internal/observability`：`NewMetrics` 按域拆构造，注册集合用例不变
- [x] 5.4 `internal/app`：`RunDoctor` 抽 `doctorChecks`，快照不变
- [x] 5.5 `internal/api/datahttp`：`Import` 抽 `streamImport` / `flushImportBatch`，事务与 `dry_run` 语义留在原位
- [x] 5.6 `godatabase`：`Factory.Open` 抽阶段函数，用 1.6 的计数用例核对五条路径；`cache.evict` 拆 size/age 两 pass
- [ ] 5.7 语义重复族（实测 `internal` 17,270 行重复）按「同一知识」筛选后合并，目标每区域重复率降 8pp；不为相似文本合并（例如 `kv_cmd_*.go` 的显式命令表保留）
- [ ] 5.8 检查点：预期 `internal −1,500…−2,500`、`gosandbox −300`、`gocloudagent −200`、`godatabase −200`；≥100 行函数数 `internal 21→≤12`

## 6. P5：纯搬移（不减少代码，只为可读性）

- [x] 6.1 `filedb/remote.go`、`tools/tools.go`、`cli/repl.go`、`godb-cli.go`、`box/session.go` 拆分
- [x] 6.2 检查点：`loc.sh` 数字预计只小幅变化（±20）；函数体逐字未变，diff 只含搬移与文件头

## 7. P6：需批准项（B 类，逐项单独立项）

- [x] 7.1 `B-1` `proto` 表驱动编解码：先提交 30 种 Kind 的往返 + 字节快照证明，再改实现
- [x] 7.2 `B-2` `kv` 五类型泛型骨架：先补每命令的输出/错误用例，SQL 文本逐字保持
- [x] 7.3 `B-3` `sbcli` 命令表；`B-4` `gocloudagent/cli` 注册表
- [x] 7.4 `B-5` 收缩「同包唯一实现且无 fake」的接口，逐个给实现者清单
- [x] 7.5 每项落地前移除 `skip_specs` 并补 delta spec（签名/输出/字节布局任一变化都要覆盖）

## 8. P7：范围决策（C 类，不计入简化收益）

- [x] 8.1 给用户一张决策表：`perfbench 1,496`、`sbcli/dev_* 1,701`、`e2b_* + e2bproto 1,884`、`mcp_* 1,175`、`cli 4,403`、`sbcli 3,572`，各自的功能代价
- [x] 8.2 批准后才执行外移，并在报告里单列「外移行数」，不写成简化成果

## 9. P8：验收与回填

- [x] 9.1 `./scripts/loc.sh`：贴四区域当前值与目标差额；未达标按 `design.md` 第四节写「A 已做 / B 待批 / C 待决策」
- [x] 9.2 `./scripts/comment_guard.sh` 退出 0，且基线文件之外没有孤儿注释删除
- [x] 9.3 重跑 1.4 全部命令；新增失败必须修复或明确标注；`gofmt -l` 无输出
- [x] 9.4 检查 diff：无无关编辑、无残留包装/未使用 import、无 API 漂移、文件头索引与代码一致
- [x] 9.5 文档回填：`internal/README.md`、`internal/AGENTS.md`、`godatabase/AGENTS.md`、`gosandbox/README.md`、`gocloudagent/README.md`；`AGENTS.md` 只在门禁/脚本变化时改
- [x] 9.6 `openspec validate simplify-backend-modules --strict`；`skip_specs` 与实际落地一致
