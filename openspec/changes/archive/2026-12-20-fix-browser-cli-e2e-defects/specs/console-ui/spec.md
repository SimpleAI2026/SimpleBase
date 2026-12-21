# Spec Delta

## ADDED Requirements

### Requirement: 删除会话后同步地址栏

云助手工作台删除当前选中的会话后，地址栏的 `thread` 参数 MUST 与界面选中状态一致：分区内仍有会话时指向新选中的会话；分区内已无会话时 MUST 移除 `thread` 参数。`tag` 等其余查询参数 MUST 保留。刷新页面 MUST NOT 再次请求已删除的会话。

#### Scenario: 删除分区内最后一个会话
- **WHEN** 用户删除当前分区的最后一个会话并确认
- **THEN** 侧栏移除该会话，地址栏不再含 `thread` 参数且保留 `tag`，工作台显示总览空态

#### Scenario: 删除后仍有其他会话
- **WHEN** 用户删除当前会话，而分区内还有其他会话
- **THEN** 自动选中分区首条会话，地址栏 `thread` 指向该会话

### Requirement: 列表搜索与筛选无结果时显示空态

列表类页面 MUST 以实际返回的记录数判定是否有数据；请求成功但结果为空时 SHALL 呈现统一空态组件，而不是只剩表头的空表格。运行监控页在搜索关键字或筛选条件下无匹配时 MUST 显示空态并保留搜索与筛选控件，清空条件后恢复列表。带自动刷新的列表在空态下轮询 MUST NOT 使空态闪烁成占位或骨架。

#### Scenario: 搜索不存在的关键字
- **WHEN** 用户在运行监控搜索框输入没有任何匹配的关键字
- **THEN** 页面显示空态标题与说明，不渲染空表头，搜索框内容与焦点保持不变

#### Scenario: 清空搜索条件
- **WHEN** 用户清空搜索框
- **THEN** 列表恢复显示全部记录

#### Scenario: 空态下自动刷新
- **WHEN** 列表当前为空态且自动刷新周期触发
- **THEN** 空态持续可见，直到新结果非空才切换为列表

#### Scenario: 空态下出现新记录
- **WHEN** 自动刷新取回至少一条记录
- **THEN** 页面从空态切换为列表

### Requirement: API 预览调用示例可复制

API 预览为选中端点生成的每个调用示例（cURL、JavaScript、Go）MUST 提供复制按钮；点击后 SHALL 把示例原文写入剪贴板并给出成功提示，剪贴板不可用且降级也失败时 MUST 提示复制失败。复制内容 MUST 与当前展示一致，包含已替换并编码的路径参数。

#### Scenario: 复制 cURL 示例
- **WHEN** 用户在填好路径参数后点击 cURL 示例的复制按钮
- **THEN** 剪贴板内容等于展示的 cURL 文本，路径中的占位符已全部替换，并出现成功提示

#### Scenario: 剪贴板不可用
- **WHEN** 浏览器拒绝剪贴板写入且降级复制也失败
- **THEN** 显示复制失败提示，页面不报错

### Requirement: 口令错误不终止登录会话

控制台 MUST 区分「会话失效」与「提交的口令错误」。接口返回 401 且错误码为 `invalid_credentials` 时，前端 SHALL 只在发起处回显错误，MUST NOT 尝试刷新令牌、清除登录态或弹出登录框。其他 401（令牌无效或过期）MUST 保持既有行为：先尝试刷新并重放，刷新失败再回到登录态。

#### Scenario: 修改密码时当前密码错误
- **WHEN** 已登录用户在修改密码表单提交错误的当前密码
- **THEN** 表单显示口令错误提示，登录态保持，页面不弹出登录框，用户可立即重新输入

#### Scenario: 访问令牌过期时修改密码
- **WHEN** 访问令牌已过期而 refresh token 有效，用户提交修改密码
- **THEN** 前端静默刷新令牌并重放请求，不要求重新登录

### Requirement: 旧根路径兼容重定向

控制台 MUST 对旧版不带 `/console` 前缀的根路径提供重定向，保留查询串与 hash：`/databases`、`/key-value`、`/s3`、`/gofunctions`、`/cron-jobs`、`/sandboxes`、`/agents`、`/logs`、`/users` 落到 `/console` 下同名页面；`/runs` 落到运行监控 `/console/agent-runs`。开发服务器与生产构建 MUST 表现一致，开发代理 MUST NOT 把 `/gofunctions` 等以 API 前缀开头的前端路径转发给后端。

#### Scenario: 访问旧运行监控路径
- **WHEN** 用户打开 `/runs?status=failed`
- **THEN** 重定向到 `/console/agent-runs?status=failed` 并正常渲染页面

#### Scenario: 开发服务器访问云函数旧路径
- **WHEN** 开发者通过 Vite 开发服务器打开 `/gofunctions`
- **THEN** 由前端路由重定向到 `/console/gofunctions`，请求不被代理到后端

#### Scenario: 云函数调用面保持可代理
- **WHEN** 开发者通过开发服务器请求 `/go/<项目>/<函数>/<导出>`
- **THEN** 请求仍被代理到后端

### Requirement: 新建 Key 拒绝重名

KV 控制台的新建 Key 流程 MUST 在写入前拒绝已存在的 Key（任意数据类型），提示该 Key 已存在，弹窗保持打开且已填内容不丢失，MUST NOT 覆盖或向已有结构追加数据。String 类型 MUST 以原子的「仅当不存在才写入」完成，避免预检与写入之间被并发创建。修改既有 Key 的值不受影响。

#### Scenario: 新建与已有 String 同名的 Key
- **WHEN** 用户新建一个已存在的 String Key
- **THEN** 提示 Key 已存在，原值保持不变，弹窗保持打开

#### Scenario: 新建与已有 Hash 同名的 Key
- **WHEN** 用户以 Hash 类型新建一个已存在的 Key
- **THEN** 提示 Key 已存在，已有字段不被合并或改写

#### Scenario: 新建全新的 Key
- **WHEN** 用户新建一个不存在的 Key
- **THEN** 创建成功、弹窗关闭并刷新列表

### Requirement: 触发器可编辑

触发器页 SHALL 为有写权限的用户在每条触发器上提供「编辑」入口，打开预填当前配置的表单；用户可修改目标、事件、云函数与导出、过滤条件和启用状态，保存后列表 MUST 立即反映并在刷新后保持。触发器类型在编辑时 MUST 保持不变。只读用户 MUST NOT 看到编辑入口。

#### Scenario: 修改过滤条件
- **WHEN** 用户点击某触发器的编辑，修改过滤条件并保存
- **THEN** 弹窗关闭，列表该行显示新过滤条件，刷新页面后仍为新值

#### Scenario: 编辑表单预填
- **WHEN** 用户打开某触发器的编辑表单
- **THEN** 目标、事件、云函数、导出、过滤条件与启用状态均为该触发器当前值

#### Scenario: 原云函数已不可用
- **WHEN** 被编辑触发器引用的云函数已删除或没有生效版本
- **THEN** 表单提示需重新选择云函数，在选择有效函数前不可保存

#### Scenario: 只读角色
- **WHEN** 只读管理员打开触发器页
- **THEN** 行内不出现编辑入口
