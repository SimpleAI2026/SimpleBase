# Spec Delta

## ADDED Requirements

### Requirement: 云助手胶囊页签的完整功能集合

云助手页面 SHALL 以统一胶囊页签承载全部工作台功能，页签顺序 MUST 固定为：协作群、助手、审批队列、模型、MCP、Trace 日志。模型 / MCP / 审批队列 / Trace 日志四个功能区 MUST 作为页签内容在同一页面外壳内切换，MUST NOT 再作为独立侧栏入口或独立页面呈现。侧栏 MUST NOT 再出现「模型」菜单项。每个页签 MUST 有可分享的路由深链，深链直达时 MUST 选中对应页签；切换页签 MUST 更新地址且不整页刷新。

#### Scenario: 页签顺序与切换
- **WHEN** 用户进入云助手页面
- **THEN** 胶囊页签依次显示「协作群」「助手」「审批队列」「模型」「MCP」「Trace 日志」，点击任一页签后页面只展示该页签内容，地址栏同步更新

#### Scenario: 侧栏不再有模型入口
- **WHEN** 用户查看侧栏工作台分组
- **THEN** 分组内不再出现「模型」菜单项；模型配置、MCP、审批队列与 Trace 只能从云助手胶囊页签进入

#### Scenario: 旧路径直达
- **WHEN** 用户打开 `/console/models`、`/console/approvals`、`/console/traces` 或 `/?settings=models`
- **THEN** 重定向到云助手页面的对应页签（模型 / 审批队列 / Trace 日志），并显示该页签为选中态

### Requirement: 助手页签头部单行排布

云助手「助手」页签顶部的说明文字、统计窗口选择与「新建助手」按钮 MUST 排布在同一行，元素之间 MUST NOT 使用把操作区推到最右侧的自动外边距或等价的拉开间距写法；窄屏 MUST 允许自然折行且不出现横向溢出。说明文字 MUST 使用现有的页面副标题文案，不新增重复文案。

#### Scenario: 宽屏单行
- **WHEN** 用户在桌面宽度打开「助手」页签
- **THEN** 说明文字、统计窗口下拉与「新建助手」按钮位于同一行并紧邻排布

#### Scenario: 窄屏折行
- **WHEN** 用户在 375px 宽度打开「助手」页签
- **THEN** 三者按顺序自然折行，页面无横向滚动

### Requirement: 助手名称的通用映射

系统 MUST 定义一份前后端一致的助手名称映射：内置助手按内置标识解析为当前界面语言的显示名，用户改过名的助手 MUST 保留用户名称；未指定自定义名称的新建助手 SHALL 按所属模块 / 身份从同一映射表取默认名。协作群成员、@ 候选、助手卡片、运行监控与 Trace 日志中展示的同一助手 MUST 显示同一名称。两种界面语言的名称 MUST 均来自 i18n 文案树，MUST NOT 在组件内硬编码。

#### Scenario: 内置助手名称一致
- **WHEN** 用户在中文界面分别查看助手页签卡片与协作群成员列表中的「数据库助手」
- **THEN** 两处均显示同一个本地化名称；切换到英文界面后两处同时显示英文名称

#### Scenario: 改名后尊重用户输入
- **WHEN** 用户把某内置助手改名为「巡检助手」
- **THEN** 所有展示位置均显示「巡检助手」，切换语言也不回退为种子名

### Requirement: 助手卡片只保留标签、描述与操作

云助手「助手」页签的助手卡片 MUST 只展示：助手身份 / 执行内核 / 就绪状态类标签、描述信息，以及「运行」与「设置」两个按钮。卡片与列表 MUST NOT 再展示 token 占比进度条、占比百分比、活跃数、运行数或其他进度型指标。停用助手 MUST 禁用「运行」按钮；执行能力已确认不可用时 MUST 禁用运行入口。卡片布局 MUST 在无描述时不出现空白占位造成的明显空洞。

#### Scenario: 卡片内容
- **WHEN** 用户查看任一助手卡片
- **THEN** 卡片内只有标签、描述、「运行」与「设置」，没有任何进度条、百分比或活跃 / 运行计数

#### Scenario: 停用与阻断
- **WHEN** 助手已停用或运行能力已确认不可用
- **THEN** 卡片的「运行」按钮禁用，「设置」按钮仍可用

## MODIFIED Requirements

### Requirement: 路由与只读体验

路由 redirect MUST 保持既有映射（`/sql`→`/databases`、`/llm`→`/agents`、`/settings`→`/?settings=1` 等）。新页面 MUST 在 `router/index.ts` 注册并配置 `meta.titleKey`，需要角色控制时配置 `meta.requiresRole`。系统项目的只读判定 MUST 只经 `stores/project.ts` 的 `isAdmin`，且前端只读只是体验层。旧模型设置入口（`/console/models`、`/console/approvals`、`/console/traces` 与 `?settings=models`）的 redirect MUST 改为指向云助手页面对应页签（模型 / 审批队列 / Trace 日志），MUST NOT 再指向独立的模型设置页。

#### Scenario: 访问旧路径
- **WHEN** 用户打开 `/sql`
- **THEN** 重定向到 `/databases`，页面标题正确

#### Scenario: 系统项目
- **WHEN** 用户进入 admin 项目
- **THEN** 写按钮隐藏、SQL 进入只读查询模式，后端仍独立校验

#### Scenario: 访问旧模型入口
- **WHEN** 用户打开 `/console/models` 或 `/settings?settings=models`
- **THEN** 重定向到云助手页面的模型页签，不再存在独立的模型设置页
