# 控制台 UI E2E 套件（tests/e2e）

由 `aiboxtester-cli` 驱动的 SimpleBase 控制台黑盒 E2E，按侧边栏模块组织用例，自带数据准备（examples 导入 + 补充造数），一键可重复执行。

## 运行

```bash
# 首次（自动 build --skip-ui + 起隔离实例 + 导入 examples + 造数）
tests/e2e/run.sh

# 全量重建（清空 .session_tmps/sbui 数据，不碰仓库 data/）
tests/e2e/run.sh --fresh

# 只跑一个模块 / 一条用例
tests/e2e/run.sh --only 07-key-value
tests/e2e/run.sh --only 07-key-value/01-string-create

# 调试：显示浏览器、保留环境（结束后不杀 server / 浏览器）
tests/e2e/run.sh --only 05-databases --headed --keep

# 归档到版本测试报告
tests/e2e/run.sh --report docs/testreport/v1.1.5-23-g14d2283/ui-e2e
```

退出码 = 失败用例数。产物：`.session_tmps/sbui/report/<run-id>/`（`results.jsonl` + `summary.md` + `screenshots/`）。

### applevm 沙盒运行

```bash
SIMPLEBASE_SANDBOX_APPLEVM_KERNEL=/abs/Image \
SIMPLEBASE_SANDBOX_APPLEVM_INITRD=/abs/initrd.img \
SIMPLEBASE_SANDBOX_APPLEVM_ROOTFS=/abs/rootfs.img \
SANDBOX_SIMPLEBASE_BIN=/abs/simplebase-linux-arm64 \
SANDBOX_AIBOXTESTER_CLI=/abs/aiboxtester-cli-linux-aarch64 \
tests/e2e/sandbox-run.sh --fresh --shards 4 --report docs/testreport/<ver>/ui-e2e
```

宿主 `SIMPLEBASE_HOST_BIN`（默认 `./simplebase`）必须带 `com.apple.security.virtualization` 签名 entitlement。仓库、Linux arm64 服务端和 tester 都以只读 virtiofs 共享；写入只落虚拟机磁盘。guest 需预装 Chromium、Go、Python 3，Chromium 由脚本包装为 `--no-sandbox`，隔离由虚拟机而非浏览器沙箱提供。分片失败后仍会合并并取回已有结果，截图 tar 包按 512KiB 分块下载；结束清理沙盒与宿主进程。

## 目录

```
tests/e2e/
├── run.sh            # 入口：解析参数 → fixtures up → 跑 cases → 汇总 → down
├── lib/harness.sh    # aiboxtester-cli 封装（snap/ref/assert/shot）
├── lib/fixtures.sh   # 隔离实例启停、examples 导入、补充造数、verify
└── cases/<NN-module>/NN-<slug>.sh   # 一条用例一个脚本
```

隔离约定：数据目录 `.session_tmps/sbui/`、server `:18088`、fakellm `:8788`、浏览器会话 `sbui-*`；不触碰仓库 `data/`、`8080`、`18087`。

## 用例编写约定

1. **开头固定**：`source "$(dirname "$0")/../../lib/harness.sh"`，然后 `case_begin <module> <case> "<描述>"`，结尾 `case_end`（返回 0/1 由 run.sh 记录）。
2. **选择器策略**（优先级从高到低）：
   - role + name：`ref_by_role button --name "新建 Key"` / `click "新建 Key"`
   - label：`fill_by_label "Key 名称" "e2e:test"`
   - 稳定 CSS 白名单：`#cron-run-at`、`#cron-name` 等表单 id、`input[type=file]`、`[data-action=add-widget]`、`.ime-text-area`
   - **禁止**使用 Tailwind 工具类、含 hash 的 class 名
3. **等待策略**：导航后 `wait_load` + `wait_text <预期文本>`；删除用 `wait_gone`；不用固定 sleep 做主要同步。
4. **ref 时效**：任何弹窗打开/关闭/导航后必须重新 `snap`（交互函数内置一次重试，但断言前手动 snap 更稳）。
5. **i18n**：用例默认中文文案；切英文的用例结尾必须恢复（`reset_locale` 或切回）。改 `ui/src/locales/*.ts` 的 `nav.*` / 按钮文案时需同步受影响用例。
6. **数据命名**：用例内自建数据一律 `e2e:`（KV/对象）或 `e2e_`（库名/函数名）前缀，且用例尾清理；依赖预置数据的用例只读。
7. **Monaco**：`monaco_set "<code>"`（自动回退 ime textarea）。
8. **每条用例收尾**：`collect_page_errors`（console error 零容忍）+ `case_end`。

## harness.sh 核心接口

| 函数 | 说明 |
| --- | --- |
| `cli <args…>` | 原样调用 aiboxtester-cli（`--session` 自动注入） |
| `snap` | interactive 快照，缓存后可用 grep 找 ref |
| `ref_by_role <role> [--name <n>]` / `ref_by_text <t>` / `ref_by_label <l>` | 取 `@eN` |
| `click <btn名>` / `click_text <文本>` / `fill_by_label <l> <v>` / `fill_id <id> <v>` / `select_by_label <触发> <选项>` | 交互（带失效重试） |
| `nav <route>` | 打开 `$E2E_URL/console/<route>` |
| `wait_text <t> [ms]` / `wait_gone <t>` / `wait_load` / `wait_css <sel>` | 等待 |
| `expect_text <t>` / `expect_absent <t>` / `expect_toast <t>` / `expect_url <u>` / `expect_count <css> <n>` / `expect_disabled <btn名>` / `expect_enabled <btn名>` | 断言（失败记 step 不中断） |
| `shot <name>` | 截图到 screenshots/ |
| `monaco_set <code>` / `upload_hidden <css> <file>` / `inject_datetime <id> <val>` / `eval_js <js>` | 特殊场景 |
| `collect_page_errors` | console errors 断言 0 条 |
| `case_begin <m> <c> <desc>` / `case_end` | 生命周期（JSONL 输出） |
| `api_get/api_post/api_put/api_patch/api_del <path> [body]` | 管理员 token 直调服务端 API |

## fixtures（lib/fixtures.sh）

- `up [--fresh]`：起 server（`:18088`，备份+沙盒开启，LLM 指 fakellm）→ bootstrap 改密（管理员 `SbuiAdmin!2026`）→ 建 4 个 example 项目并 `sbdev.py apply --seed`（复制到隔离目录，不写回仓库）→ 补充造数（项目 `exe2e001`：SQL 库 3 表 1009 行 + KV 五类型 + 多前缀对象 + `e2e_math` 函数 v1/v2 + 停用触发器 + 4 条定时任务 + 沙盒；项目 `exe2e002`：集合库 `e2e_docs` 204 条文档；普通用户 `e2euser` / 禁用用户 `e2edisabled`、只读 Key）→ `verify`。每项目仅一个用户库，故 SQL 与集合分两个项目。
- `verify`：逐项断言前置数据，缺失即非零退出。
- `down`：杀 server / fakellm，释放端口。

固定账号（仅隔离实例）：管理员 `simplebase2026 / SbuiAdmin!2026`；普通用户 `e2euser / SbuiUser!2026`；禁用用户 `e2edisabled`。

## 新增用例

1. 在对应 `cases/<NN-module>/` 建 `NN-<slug>.sh`（文件头注释写前置数据 / 覆盖点）。
2. 遵循上面「编写约定」，自建数据带 `e2e:` 前缀并清理。
3. `tests/e2e/run.sh --only <module>/<case>` 验证，通过后全模块连跑一次防污染。
