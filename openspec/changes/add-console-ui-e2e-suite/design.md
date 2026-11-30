# Design

## 0. 目标与非目标

**目标**：在仓库根新增 `tests/e2e/`，一套由 `aiboxtester-cli` 驱动、按侧边栏模块组织的控制台黑盒 E2E 套件，自带数据准备（examples 导入 + 补充造数），一键可重复执行，结果可归档到版本测试报告。

**非目标**：
- 不改任何产品代码（`ui/src`、`internal/`）。发现的 UI 缺陷只记录。
- 不引入 Playwright / Cypress 等新依赖（AGENTS.md §3.4）。
- 不覆盖组件级交互细节（那是 `ui/tests` vitest 的职责）；E2E 只验证「用户在真实浏览器里能完成某件事」。

## 1. 为什么是 bash + aiboxtester-cli，而不是别的

| 选项 | 结论 | 理由 |
| --- | --- | --- |
| Playwright / Cypress | 否 | 新增 npm 依赖 + 需下载浏览器，违反「不新增第三方依赖」；且用户明确要求用 `aiboxtester-cli` |
| Node 脚本 spawn aiboxtester-cli | 可行但否 | 多一层运行时，调试时还得回到 CLI 命令；bash 直接 `"$CLI" --session "$S" click @e12` 与人肉排查时完全一致 |
| **bash 3.2 兼容脚本** | **是** | macOS 自带 `/bin/bash` 3.2，不强制 `brew install bash`；与 `examples/run_all.sh` 风格一致 |

bash 3.2 约束：不用关联数组、不用 `${var,,}`、不用 `mapfile`；用 `python3` 做 JSON 与毫秒计时（沿用 `examples/capabilities/lib/common.sh` 的做法）。

## 2. 目录结构

```
tests/e2e/
├── README.md                 # 用例编写约定（选择器 / 等待 / 断言 / 数据 / i18n）
├── run.sh                    # 入口：解析参数 → fixtures up → 跑 cases → 汇总 → fixtures down
├── lib/
│   ├── harness.sh            # aiboxtester-cli 封装：会话、step/assert、结果 JSONL、截图、错误采集
│   └── fixtures.sh           # 隔离实例启停、登录态、examples 导入、补充造数、普通用户/只读 Key
└── cases/
    ├── 00-global/            # 登录 / 改密 / 侧栏导航 / 项目切换 / 主题 / 语言 / 设置弹窗（连接、存储、备份）
    ├── 01-home/              # 首页营销区、演示控制、Starter 提示词 → 进入工作台
    ├── 02-agents/            # 云助手：标签、群、成员、会话重命名、搜索、@ 点名、发送（fake LLM）
    ├── 03-models/            # 模型页签：模型默认值、MCP 服务器、审批、Trace
    ├── 04-dashboard/         # 监控大盘：四卡、趋势图、延迟分布、资源表、刷新
    ├── 05-databases/         # 数据管理：SQL 库 / 集合库 CRUD、SQL 工作台、集合文档、Schema、视图、导入
    ├── 06-data-browser/      # 数据浏览：数据源切换、过滤、BI 看板 widget、导出、Schema
    ├── 07-key-value/         # KV：String/Hash/List/Set/ZSet 创建与编辑器、TTL、重命名、删除、API 页签
    ├── 08-s3/                # 对象存储：上传/目录上传、文件夹、面包屑、前缀筛选、公开开关、预览、删除
    ├── 09-gofunctions/       # 云函数：新建/编辑/校验/试跑/版本/激活/删除、Monaco 注入
    ├── 10-triggers/          # 触发器：三种 kind 新建、启停 Switch、invoke、删除
    ├── 11-cron-jobs/         # 定时任务：cron/interval/once、目标函数/助手、运行记录、立即运行、启停、编辑
    ├── 12-sandboxes/         # 云沙盒：capabilities、创建、抽屉、终端、启停、筛选、删除
    ├── 13-api-preview/       # API 预览：分组、搜索、参数自动填充、try-it-out、设置页签、代码片段复制
    ├── 14-logs/              # 日志：级别/关键字/时间筛选、自动刷新、导出、保留天数
    └── 15-users/             # 用户管理（超管）：新建/编辑/启停/筛选、普通用户登录后视角差异
```

每个 `cases/<module>/` 下：`NN-<slug>.sh` 一条用例一个文件（便于 `--only` 粒度定位与并行），文件头注释写「前置数据 / 覆盖点 / 对应 spec 场景」。

## 3. 运行模型

### 3.1 生命周期

```
run.sh
 ├─ parse args（--only / --fresh / --headed / --cdp / --report / --keep）
 ├─ fixtures up
 │    ├─ 若 --fresh：清空 $SBUI_DIR（等价 reset，不碰仓库 data/）
 │    ├─ 生成隔离 config.yaml（data/cache/backup → $SBUI_DIR）
 │    ├─ 启动 ./simplebase（:18088，SIMPLEBASE_BACKUP_ENABLED=true，SANDBOX_ENABLED=true，
 │    │   LLM 指向本进程启动的 fakellm-server :8788）
 │    ├─ 等待 health/live & ready
 │    ├─ 首次改密（bootstrap）→ 保存 admin token 到 $SBUI_DIR/admin.token（0600）
 │    ├─ 导入 4 个 examples（sbdev.py apply --seed，复制到临时目录执行）
 │    ├─ 补充造数（curl + admin token）：SQL 库 e2e_sql、KV 五类型、多前缀对象、函数第二版、普通用户、只读 Key
 │    └─ 浏览器会话：登录一次，storage state 保存到 $SBUI_DIR/auth.json（aiboxtester-cli state save）
 ├─ 按 cases 顺序执行（00-global 必跑且最先；其余可 --only）
 │    每条用例：新开 tab（复用 session 与登录态）→ 执行 step → 失败即截图 → 关 tab
 ├─ 汇总 results.jsonl → summary.md
 └─ fixtures down（杀 server / fakellm、关闭浏览器；--keep 保留目录）
```

### 3.2 隔离

| 项 | 值 |
| --- | --- |
| 数据目录 | `.session_tmps/<session>/sbui/{data,.cache,backups,logs}` |
| HTTP 端口 | `18088`（避开 8080 dev、18087 run_all） |
| fake LLM | `go run ./scripts/fakellm-server -addr 127.0.0.1:8788`；`SIMPLEBASE_LLM_PROVIDERS=openai`、`BASE_URL=http://127.0.0.1:8788/v1`、`DEFAULT_MODEL=fake-model` |
| 浏览器会话 | `sbui-<hash>`（`aiboxtester-cli session id --scope worktree --prefix sbui`） |
| 仓库 `data/` | 不触碰；`fixtures.sh` 断言 `SIMPLEBASE_DATA_DIR` 已指到 `$SBUI_DIR` 再启动 |
| examples 的 `.simplebase/` | 复制 `examples/<name>` 到 `$SBUI_DIR/examples/<name>` 后 apply，避免写回仓库（AGENTS.md §4） |

### 3.3 登录态复用

`aiboxtester-cli` 的 `--session` 本身持久化 profile（上一轮 D18 已验证刷新保持登录），所以同一 session 内 `open` 新 URL 即已登录；`00-global/01-login.sh` 作为首条用例负责登录 + 首次改密（若 fixtures 已改密则只验证登录页到工作台）。不额外用 `storage`/`auth` 命令，减少状态来源。

## 4. 数据准备（fixtures.sh）

### 4.1 examples 导入

```bash
for ex in shop community iot-telemetry ops-assistant; do
  cp -R examples/$ex "$SBUI_DIR/examples/$ex"
  (cd "$SBUI_DIR/examples/$ex" && \
     python3 "$ROOT/skills/simplebase/scripts/sbdev.py" apply --seed --yes \
       --url http://127.0.0.1:18088 --project <manifest 里的 id>)
done
```

- 项目 ID 用清单里的 `ex-shop1` / `ex-cmty1` / `ex-iot01` / `ex-ops01`，由 `simplebase project create` 先建（`sbdev apply` 只做一致性检查不建项目），再用 `apikey create` 签一个全权限 Key 供 sbdev 用。
- 导入结果即为 4 个有真实数据的项目：集合表（订单/帖子/设备事件/工单）、KV、对象、2 个函数、3–4 个触发器、定时任务、受限 Key；`ops-assistant` 还带自定义 Agent `ops-daily`。

### 4.2 补充造数（examples 没覆盖的形态）

| 模块 | 补充内容 | 方式 |
| --- | --- | --- |
| 05-databases | SQL 库 `e2e_sql`：3 张表，含中文、NULL、大小写混排、时间、1000 行分页数据（项目 `exe2e001`） | HTTP `/databases/:id/batch`（每批 ≤100 条对象格式 `[{sql,args}]`） |
| 05-databases | 集合库 `e2e_docs`：含嵌套对象 / 数组 / 空文档 / 200 条用于分页（项目 `exe2e002`，SQL 库不支持 collections 需独立项目） | `documents/batch`（每批 ≤100，id 为保留字段） |
| 07-key-value | 五类型各 ≥3 个 key（`e2e:str:*`、`e2e:hash:*`、`e2e:list:*`、`e2e:set:*`、`e2e:zset:*`），一个带 TTL=3600 | `kv exec` |
| 08-s3 | `reports/2026/11/*.csv`、`images/*.{png,txt}`、`docs/README.md`、一个 0 字节文件、一个 2 MB 文件 | `object upload` |
| 09-gofunctions | `e2e_math.go`（导出 Add/Sub）保存 v1 后再更新为 v2（制造「有未发布版本」状态） | `function create/update` |
| 10-triggers | 预置一条停用的 record_change 触发器 | `simplebase` 触发器 API（curl） |
| 11-cron-jobs | cron / interval / once（run_at 过去时间）各一条，一条禁用 | `cron create` |
| 12-sandboxes | 预建 1 个 sandbox 供列表/抽屉/终端用例 | `sandbox create` |
| 15-users | 普通用户 `e2euser`（密码固定）、被禁用用户 `e2edisabled` | `user create / disable` |
| 全局 | 只读 Key `e2e-readonly`（`database:read`） | `apikey create` |

所有名称以 `e2e:` / `e2e_` 前缀，便于 `--fresh` 后肉眼核对与清理。

**架构修正（执行中发现）**：每项目仅允许一个用户库（AGENTS.md §3.8，`catalog.HasDefaultDatabase`），且项目 ID 必须恰好 8 位 `[A-Za-z0-9-]`（`blob.ValidateProjectID`）。因此补充造数拆两个独立项目：`exe2e001`（SQL 库 + KV + 对象 + 函数 + 触发器 + cron + 沙盒）、`exe2e002`（集合库 `e2e_docs`）；原方案「e2e_sql 建在 ex-shop1」不可行。服务端约束备注：SQL batch `statements` 为对象数组且单批 ≤100；KV 类型化参数名为 `value/fields/elems/items`（非 values/members/scores）；KV 列表用 `SCAN 0 MATCH`（无 KEYS 命令）；集合文档列表路由为 `GET .../data/collections/:collection?count=1`；云函数签名约定 `func Name(req T) R`（1 入参 1 返回值）。

## 5. harness.sh 接口（用例作者只需要这些）

```bash
# 必须 source；自动读取 E2E_SESSION / E2E_URL / E2E_RESULT_FILE / E2E_SHOT_DIR
source "$E2E_ROOT/lib/harness.sh"

case_begin "07-key-value" "03-list-set-editor" "List/Set/ZSet 编辑器增删元素"   # module case desc
  nav "key-value"                       # 点侧栏（按 router-link 的 aria-label=i18n 标题，双语自适应）
  expect_text "e2e:list:fruits"         # 页面内出现文本
  ref=$(ref_by_role button --name "新建 Key")   # 取 @eN ref
  click "$ref"
  fill_by_label "Key 名称" "e2e:list:t"
  select_by_label "" "List"
  click_text "创建"
  expect_toast "创建成功"                # sonner listitem
  shot "kv-list-created"                # 截图到 $E2E_SHOT_DIR/<module>-<case>-<name>.png
case_end
```

核心函数：

| 函数 | 职责 |
| --- | --- |
| `cli <args…>` | `"$AIBOX_CLI" --session "$E2E_SESSION" "$@"`，`--json` 时解析 |
| `nav <routeName>` | 点击侧栏 `a[aria-label=<route title>]`；标题由 `routeTitle` 从 i18n 求值，harness 内置 zh/en 两套映射表（从 `ui/src/locales/*.ts` 的 `nav.*` 静态抄录，README 注明「改 nav 文案需同步」） |
| `snap` | `snapshot -i -c`，缓存到 `$E2E_SNAP` |
| `ref_by_role <role> --name <name>` / `ref_by_text <text>` / `ref_by_label <label>` | 从快照里取第一个匹配的 `@eN` |
| `click/fill/select/hover $ref [val]` | 带「ref 失效自动重快照一次」的包装 |
| `fill_by_label <label> <val>` | 组合 `ref_by_role textbox --name <label>` + fill |
| `expect_text / expect_absent / expect_toast / expect_url <path> / expect_count <sel> <n> / expect_disabled` | 断言，失败写 JSONL 并 `case_fail`，不中断后续 step（除非 `set -e` 风格 `must_`） |
| `wait_text <text> [timeout]` / `wait_gone <text>` | 等待 |
| `monaco_set <code>` | 通过 `window.monaco.editor.getEditors()[0].setValue()` 注入；无 monaco 时退回 `textarea.ime-text-area` + input 事件（上一轮 D10 已验证可行） |
| `upload_hidden <css> <file>` | 直接对 `input[type=file]` 用 `upload`（上一轮 D9 的坑） |
| `inject_datetime <inputId> <iso>` | 对 reka DateField 底层 `<input id=cron-run-at>` 用原生 setter + input/change 事件（上一轮 D11 的坑） |
| `collect_page_errors` | 用例结束：`"$CLI" errors` + `eval` 注入的 fetch 拦截汇总 → 断言 0 条（白名单：`/health/`、预期 4xx 用例显式 `allow_requests 404`） |
| `case_begin/case_end` | 记录起止、写 JSONL：`{module,case,desc,ok,steps:[{name,ok,detail,ms}],shot}` |

JSON 行格式与 `examples/results.jsonl` 对齐（`suite:"ui-e2e"`），方便 `docs/testreport` 统一脚本汇总。

### 5.1 选择器策略（写进 README，用例必须遵守）

1. **优先 role + name**（`ref_by_role button --name "…"`），name 用当前语言的 i18n 文案；跨语言用例用 `t_nav`/`t_label` 查表，不硬编码两份。
2. **其次 label**（`fill_by_label`），表单控件在上一轮快照中全部有可访问名称。
3. **最后才 CSS**，且只允许稳定特征：`input[type=file]`、`[data-action=add-widget]`、`#cron-run-at`、`.cm-content`。禁止 class 名含 hash / Tailwind 工具类。
4. ref 只在当前快照内有效；任何弹窗/导航后必须重新 `snap`。

### 5.2 等待策略

- 导航后统一 `wait --load domcontentloaded` + `wait_text <页面标题或空态文案>`。
- 列表刷新：`wait_text <新记录名>`；删除：`wait_gone`。
- 不用固定 `sleep` 作为主要同步手段（允许 ≤500ms 的动画缓冲）。
- Monaco / xterm 等异步组件：`wait "textarea.ime-text-area"` / `wait ".xterm"`。

### 5.3 i18n 双语

`00-global` 用例会切到英文并切回。为避免用例间污染：`case_end` 钩子调用 `reset_locale zh-CN`（若检测到 `document.documentElement.lang !== 'zh-CN'` 则切回）。英文专项用例（每模块 1 条 `NN-en-locale.sh`）只做「导航 + 页面标题 + 关键按钮文案」断言。

## 6. 用例矩阵（≈ 105 条）

图例：L 列表加载 · E 空态 · C 创建 · U 编辑 · D 删除 · V 校验失败 · P 权限差异 · R 刷新持久 · I i18n · X 模块专属

| 模块 | 用例数 | 覆盖点 |
| --- | --- | --- |
| 00-global | 8 | 登录页渲染；错误密码；登录+强制改密；14 个侧栏项可见且高亮正确；项目切换器搜索/切换/新建；深浅主题；中英切换；设置弹窗三页签（连接：Key 签发受限/重置；存储：模式展示；备份：立即备份→列表→下载→恢复→删除） |
| 01-home | 3 | 营销区渲染；演示区 想法/本地/云端/暂停/重播；Starter 提示词 → 登录 → 进入工作台 |
| 02-agents | 8 | 侧栏标签树；新建标签（AgentTagModal）；编辑标签；群成员增删（AgentGroupMembersModal）；新建会话；会话重命名；搜索过滤/清空；@ 点名 + 发送消息（fake LLM 回流 → 消息渲染）；删除会话/标签 |
| 03-models | 5 | 四页签切换；模型默认值面板保存；MCP 内置服务器展示 + 新建/编辑/测试外部 MCP；审批面板（需制造 pending 审批，否则断言空态）；Trace 列表 + 详情弹窗 |
| 04-dashboard | 3 | 四卡数值；趋势图 canvas + 时间范围切换；延迟分布 + 资源表 + 刷新按钮更新时间 |
| 05-databases | 12 | SQL 库列表/新建（空名、重名校验）/展开/删除确认；SQL 工作台 查询/执行/批量/行数上限/错误 SQL 提示；Schema 面板 列表/建表/加列/行浏览/聚合；集合库 新建/集合面板/创建集合/编辑 Schema/访问规则/文档列表查询/批量/导入 CSV/查看集合（视图 dry-run + 保存）；只读 Key 下按钮禁用 |
| 06-data-browser | 5 | 数据源切换（4 个 example 项目 + e2e 库）；过滤与最近过滤；表格 vs 集合视图；添加 widget（指标/维度/图表类型）→ 保存 → 刷新持久；重置看板；导出 CSV/JSON |
| 07-key-value | 10 | 五类型创建（各自编辑器：Hash 字段增删、List push/pop 两端、Set 添加、ZSet score）；列表搜索通配 `e2e:*` + 类型筛选 + 加载更多；详情弹窗；TTL 设置/永久；重命名；删除确认；API 页签 curl 复制 + try 调用 |
| 08-s3 | 9 | 上传文件/多文件/目录；取消上传；文件夹进入/面包屑；前缀筛选；公开开关（继承态禁用）；预览（文本/图片/不支持类型）；复制 URL；删除文件/文件夹；空前缀态 |
| 09-gofunctions | 8 | 新建（Monaco 注入、空名/无导出校验）；试跑（版本/函数切换、Body 校验、复制 URL、发送→响应）；编辑保存→「有未发布版本」角标；版本弹窗 查看源码/激活；删除；列表复制调用路径；只读态 |
| 10-triggers | 6 | 三种 kind 新建（record_change/object_event/http）；Switch 启停 + toast；invoke 二次确认→调用；编辑；删除；筛选 |
| 11-cron-jobs | 8 | 三种调度新建（cron 预设下拉、interval 单位、once datetime 注入）；目标函数/助手切换；运行记录弹窗（触发、复制、日志）；立即运行；启停；编辑；删除；`targetMissing` 态（函数被删后） |
| 12-sandboxes | 6 | capabilities 驱动的表单（模板下拉、超时上下限校验）；创建→列表；抽屉详情；终端 xterm 输入 `echo`；暂停/恢复；按来源/状态筛选；删除 |
| 13-api-preview | 7 | 分组折叠；搜索过滤；选择端点→参数自动填充（含 dependsOn）；路径预览完整替换；try-it-out 发送→响应/状态；非 tryable 端点禁用提示；设置页签保存/重置；代码片段复制 |
| 14-logs | 5 | 级别/关键字/时间范围组合筛选；清除筛选；手动刷新 + 自动刷新开关；导出下载；保留天数保存 toast |
| 15-users | 6 | 超管视角新建（角色下拉、密码强度）；编辑角色/显示名；禁用→登录被拒→启用；角色/状态/关键字筛选；普通用户登录后侧栏无「用户管理」、API Key 面板只读 |

合计 8+3+8+5+3+12+5+10+9+8+6+8+6+7+5+6 = **109 条**。每条用例平均 4–8 个 step。

## 7. fake LLM 与 Agent 用例边界

- `scripts/fakellm-server` 是 Go 单文件（`go run`），返回脚本化回复。`02-agents` 的「发送消息」用例只断言：消息出现在会话、收到 assistant 回复气泡、无错误 toast。不断言回复内容（fake 回复不稳定）。
- 审批 / Plan 确认卡：fakellm 若不支持工具调用脚本，则 `03-models` 的审批面板用例断言空态并在用例头注明；不在本变更里扩展 fakellm。

## 8. 结果与报告

- `results.jsonl`：每条 case 一行（含 steps 数组），与 `examples/results.jsonl` 同字段风格。
- `summary.md`：按模块表格（用例数 / 通过 / 失败 / 跳过）、失败明细（含截图路径）、console error 汇总、缺陷清单模板（级别 / 描述 / 复现步骤 / 截图）。
- 归档：`run.sh --report docs/testreport/<ver>/ui-e2e` 直接写到版本目录；`docs/testreport/README.md` 的表格增加「UI E2E」列。

## 9. 执行顺序与耗时预算

顺序即模块编号；`00-global` 必须最先（登录态）。预估单条 5–20s，总 15–30 分钟；`--only` 用于开发单模块。`fixtures up` ≈ 40–60s（构建产物已存在时）。

## 10. 风险与对策

| 风险 | 对策 |
| --- | --- |
| reka-ui 弹窗 ref 失效频繁 | `click/fill` 包装内置一次重快照重试；用例 README 强调「弹窗后必 `snap`」 |
| Monaco / xterm 无可访问节点 | `monaco_set` / 终端用例改用 `eval` 注入 + `get text` 读回；终端只验证 `echo` 回显 |
| 沙盒本机不可用（无权限/无模板） | `12-sandboxes` 首条 `00-capabilities.sh` 失败则整模块 SKIP 并在 summary 标注，不计 FAIL |
| fakellm 回复超时 | Agent 用例 `wait_text` 超时 60s，超时记 FAIL 但附 server.log 片段 |
| 用例间状态污染（改名/删除后列表变化） | 创建型用例统一用 `e2e:<case>:` 前缀并在用例尾清理；依赖预置数据的用例只读 |
| `--headed` 下人为干预 | 默认 headless；`--headed` 仅调试，README 注明 |
| 上一轮已知：查询路由只认 UUID | fixtures 用 `simplebase database list` 取 UUID 后再造数，不用名称 |

## 11. 实施顺序（对应 tasks.md 分组）

1. 骨架：目录、`harness.sh`、`fixtures.sh`、`run.sh`、README，跑通 `00-global/01`。
2. fixtures 完整：examples 四项目导入 + 补充造数 + 校验脚本（`fixtures.sh verify`）。
3. 用例分三批：批 A（数据面 05/06/07/08）→ 批 B（自动化 09/10/11/12）→ 批 C（工作台与运维 00/01/02/03/04/13/14/15）。
4. 全量跑通一次，修 flaky，产出首份 `summary.md`。
5. 文档：README、AGENTS.md §5 加一行、`docs/testreport/README.md` 列说明。
