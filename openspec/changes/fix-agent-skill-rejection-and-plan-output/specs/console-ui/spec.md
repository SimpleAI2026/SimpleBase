# Spec Delta

## ADDED Requirements

### Requirement: 协作会话执行期的实时输出

云助手工作台在协作会话执行期间 MUST 实时展示每个任务的正文、思考与工具卡：任务帧携带 `run_id` 时按该 run 续接内容帧并写入对应任务气泡。任务完成后 MUST 把结果写入气泡；轮次结束后 MUST 以落库消息为准刷新当前会话，且不丢失工具卡与「来自 Plan」归属。

#### Scenario: 实时正文
- **WHEN** 某任务的子 run 产生 token 与工具帧
- **THEN** 该任务的气泡实时追加正文与工具卡，不需要刷新页面

#### Scenario: 未收到流时的结果回填
- **WHEN** 任务以 `completed` 结束且气泡正文仍为空
- **THEN** 气泡显示任务帧携带的结果

#### Scenario: 轮次结束刷新
- **WHEN** 轮次以 `end` 帧结束
- **THEN** 当前会话重新拉取落库消息，气泡内容与工具卡和刷新后一致

#### Scenario: 断线续接
- **WHEN** 用户在任务执行中切走再切回
- **THEN** 界面回放该 run 已产生的内容并继续跟随，缺口按既有 `stream_gap` 规则提示

### Requirement: 固定助手会话展示 Plan

固定助手会话（经 `/runs` 执行）收到 `plan` 帧时 MUST 渲染 Plan 卡（目标、步骤、进度、发现），并随 `update` / `complete` 更新；重新打开会话时 MUST 从历史消息里的 `plan` 调用重放当前计划，失败的调用不计入。单助手的 `plan` 帧 MUST NOT 触发整轮确认或暂停界面。

#### Scenario: 首次记录计划
- **WHEN** 助手调用 `plan` 且 `action=create`
- **THEN** 会话区出现 Plan 卡，展示目标与步骤

#### Scenario: 更新进度
- **WHEN** 助手随后以 `action=update` 标记某步骤完成
- **THEN** Plan 卡保留目标与分工，仅更新步骤状态与进度

#### Scenario: 重新打开会话
- **WHEN** 用户离开后重新打开该会话
- **THEN** Plan 卡展示由历史 `plan` 调用重放得到的当前计划

#### Scenario: 失败调用不计入
- **WHEN** 历史里有一次失败的 `plan create`
- **THEN** 重放时跳过该次调用

### Requirement: 计划进度与确认信息完整展示

Plan 卡与确认弹窗 MUST 展示决策中的步骤证据、进度摘要与下一步、需要确认的原因、问题与选项；`progress` 帧到达时 MUST 更新步骤状态与进度，即使助手没有调用 `plan update`。来自任务内助手的 `plan` 帧 MUST NOT 改写任务列表。

#### Scenario: progress 帧
- **WHEN** 轮次流收到 `progress` 帧
- **THEN** Plan 卡的进度条与步骤状态按帧内容更新

#### Scenario: 确认原因
- **WHEN** 计划因包含破坏性操作需要确认
- **THEN** 确认弹窗展示后端给出的原因

#### Scenario: 任务内 plan 帧
- **WHEN** 执行中的助手调用 `plan update`
- **THEN** 只更新进度与步骤，任务列表与状态不变

### Requirement: 计划确认中的编辑生效

在 Plan 确认弹窗中移除任务或修改指令后批准，MUST 按服务端契约字段提交，使被移除的任务不执行；计划声明不可编辑时 MUST 禁用编辑控件。

#### Scenario: 移除任务后批准
- **WHEN** 用户移除某个 dispatch 后批准
- **THEN** 请求体使用契约字段标记移除，该任务不会创建或执行

#### Scenario: 不可编辑的计划
- **WHEN** 决策声明 `editable=false`
- **THEN** 弹窗中的指令输入与移除按钮不可操作，仍可整体批准或拒绝

### Requirement: 迭代上限提示

run 以 `max_iterations` 结束时，界面 MUST 给出本地化提示，说明可以发送「继续」接着完成；该提示 MUST 同时存在于中英文语言包。

#### Scenario: 达到上限
- **WHEN** 助手消息以迭代上限结束
- **THEN** 气泡下方显示本地化的「可发送继续」提示，发送框保持可用
