# Spec Delta

## ADDED Requirements

### Requirement: 已加载技能的文档完整注入

助手本轮加载的每个技能模块，其参考文档与顶层索引（调用约定、结果协议、模块→命令对照）MUST 完整进入模型提示词，不得因长度上限被截断。已登记文档总量超过注入上限时 MUST 由技能包单测拦住，而不是静默截断。

#### Scenario: 通用助手加载全部模块
- **WHEN** module=general 的助手发起 run
- **THEN** 提示词包含顶层索引与全部已注册模块参考文档的全文，且不含截断标记

#### Scenario: 专用助手只注入本模块
- **WHEN** module=database 的助手发起 run
- **THEN** 提示词包含顶层索引与 database 参考文档全文，不含其它模块的参考文档

#### Scenario: 文档总量超限
- **WHEN** 已登记文档的字符总量超过注入上限
- **THEN** 技能包单测失败并指出超限，而不是让线上提示词被截断

### Requirement: 命令被拒时给出可用命令

宿主拒绝 CLI 命令时 MUST 区分「模块未加载」与「命令名不存在」：模块未加载返回 `skill_not_loaded` 并列出本助手已加载的模块；命令名不存在返回 `usage` 并列出本轮放行的命令名。MUST NOT 把「模块已加载但命令名写错」报告为未加载。

#### Scenario: 命令名写错
- **WHEN** 已加载 s3 模块的助手执行 `s3 list`
- **THEN** 工具返回 `usage`，消息列出 `object` 等本轮可用命令，且不产生 CLI 子进程

#### Scenario: 模块未加载
- **WHEN** 仅加载 database 模块的助手执行 `kv get k`
- **THEN** 工具返回 `skill_not_loaded`，消息列出已加载的 database 模块及其命令

#### Scenario: 模型按提示自纠
- **WHEN** 模型把被拒的 `s3 list` 改为 `object list` 后重试
- **THEN** 命令正常执行并返回结果

#### Scenario: CLI 自描述
- **WHEN** 执行 `simplebase --help`、`simplebase help` 或不带子命令
- **THEN** CLI 输出资源与子命令清单，`--help` / `help` 退出码为 0，缺少子命令退出码为 usage

### Requirement: 迭代预算耗尽时的收尾

run 的模型调用轮数达到上限时，系统 MUST 追加一次不带工具的收尾调用，基于已获得的工具结果给出当前结论、未完成事项与下一步；`end` 帧的 reason 仍为 `max_iterations`。提示文案 MUST 表述为「模型调用轮数」而非「工具调用次数」。run 已取消或超时 MUST NOT 发起收尾调用。

#### Scenario: 预算耗尽
- **WHEN** run 在第 N 轮后仍需调用工具
- **THEN** 助手消息以一段完整的结论收尾（含未完成事项与下一步），`end.reason=max_iterations`

#### Scenario: 达到上限前取消
- **WHEN** 用户在 run 达到上限前取消
- **THEN** 不发起收尾调用，`end.reason=canceled`

#### Scenario: 群轮次子 run 达到上限
- **WHEN** 群轮次里某任务的子 run 以 `max_iterations` 结束且再规划预算未用完
- **THEN** 引擎回到栅栏再规划一次；预算已用完时该任务按完成处理，轮次不因此被判失败

### Requirement: 单助手会话的 plan 调用容错

无群约束的单助手会话里，`plan` 工具 MUST 接受常见等价写法：步骤状态的常见同义词归一为标准状态；缺少 id 的步骤自动编号；`name` / `description` 可代替 `title`；缺少目标的活动分派被忽略而不报错。有群约束时的校验口径不变。

#### Scenario: 状态同义词
- **WHEN** 模型以 `status: "completed"` / `"in-progress"` / `"todo"` 提交步骤
- **THEN** 计划被记录，步骤状态分别为 `done` / `in_progress` / `pending`，并产生 `plan` 帧

#### Scenario: 步骤缺少 id 或用 name 代替 title
- **WHEN** 模型提交的步骤没有 id，或以 `name` 描述步骤
- **THEN** 计划被记录，步骤获得 `s1`、`s2`… 编号，标题取自 `name`

#### Scenario: 分派缺少目标
- **WHEN** 单助手会话的模型提交了没有 `target_id` 的 dispatch
- **THEN** 该 dispatch 被忽略，计划其余部分正常记录

#### Scenario: 群约束保持严格
- **WHEN** 群轮次里的助手提交没有 `target_id` 的 dispatch
- **THEN** 仍返回 `invalid_plan`

### Requirement: plan 校验失败消息可操作

`plan` 工具校验失败时，错误消息 MUST 列出允许的取值或应改用的动作；已有计划时再次 `create` MUST 在群约束下提示改用 `update` / `replan`。从会话历史重放当前计划时 MUST 跳过失败的 `plan` 调用。

#### Scenario: 非法状态值
- **WHEN** 模型提交了无法归一的步骤状态
- **THEN** 返回 `invalid_plan`，消息列出 `pending / in_progress / done / blocked / skipped`

#### Scenario: 已有计划时重复 create
- **WHEN** 群轮次任务里的助手在已有计划上调用 `action=create`
- **THEN** 返回 `invalid_plan`，消息提示改用 `update` 或 `replan`

#### Scenario: 重放跳过失败调用
- **WHEN** 会话历史里有一次失败的 `plan create` 与其后一次成功的 `plan create`
- **THEN** 当前计划取自成功的那次，失败调用的参数不参与

### Requirement: 文本工具协议下的说明文字与调用解析

模型走文本工具协议时，回复中 `TOOL_CALL` 之前的说明文字 MUST 作为助手正文输出，`TOOL_CALL` 行 MUST 被解析为工具调用而非正文；流式与非流式行为一致。回放给模型的历史助手消息 MUST 使用协议规定的单行 `{"name","arguments"}` 形状。

#### Scenario: 流式回复先说明后调用
- **WHEN** 模型流式返回「我先看一下项目里有哪些库。」并紧跟一行 `TOOL_CALL {...}`
- **THEN** 界面先收到说明文字的 token，随后产生对应工具调用，正文不含 `TOOL_CALL` 原文

#### Scenario: 标记跨帧
- **WHEN** `TOOL_CALL` 标记被拆在两个增量帧里到达
- **THEN** 仍被识别为一次工具调用，不产生含半截标记的正文

#### Scenario: 历史回放形状
- **WHEN** 下一轮请求携带上一轮的工具调用
- **THEN** 历史中的助手消息是每行一个 `TOOL_CALL {"name":...,"arguments":{...}}`，而非供应商原生嵌套形状

### Requirement: 群轮次执行期的实时输出

群轮次中每个助手子 run 的 `token` / `thinking` / `tool_call` / `tool_result` 等内容帧 MUST 实时可被界面获取：子 run 事件写入该 run 的事件缓存（首帧 `run`、末帧 `end`），`task` 帧携带 `run_id` 供界面续接。审批帧继续经轮次流下发。

#### Scenario: 执行中可续接
- **WHEN** 群轮次某任务开始执行后，客户端读取该子 run 的事件流
- **THEN** 依次收到 `run`、内容帧与工具帧，顺序与产生顺序一致

#### Scenario: 任务帧先于内容
- **WHEN** 客户端在任务执行中订阅轮次事件流
- **THEN** 先收到带 `run_id` 的 `task` 帧，之后才可能读到该 run 的内容帧

#### Scenario: 子 run 结束
- **WHEN** 子 run 结束
- **THEN** 其事件流以 `usage` 与 `end` 帧收尾，缓存按既有时效回收

### Requirement: 确认超时与拒绝可区分

破坏性命令的确认等待超时时，工具结果 MUST 返回 `confirmation_timeout` 并说明命令未执行；用户明确拒绝仍返回 `confirmation_denied`。两种情况都 MUST 发出 `approve=false` 的 `confirmation_resolved` 帧。

#### Scenario: 超时
- **WHEN** 确认窗口内没有任何人处理待确认调用
- **THEN** 工具结果为 `confirmation_timeout`，命令未执行

#### Scenario: 拒绝
- **WHEN** 用户点击拒绝
- **THEN** 工具结果为 `confirmation_denied`，命令未执行
