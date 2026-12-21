# Spec Delta

## ADDED Requirements

### Requirement: 提问的暂停与恢复

执行内核请求用户输入时，系统 SHALL 产生 `question_required` 事件并暂停本轮推进，等待回答；MUST NOT 因此判定 run 或轮次失败，也 MUST NOT 消耗再规划预算。回答 SHALL 在同一个 run 内继续执行并产生 `question_resolved`，MUST NOT 新建 run 或重跑已完成的工具调用。

#### Scenario: 执行内核主动提问
- **WHEN** codex 在 run 中需要用户选择方案
- **THEN** 产生 `question_required` 事件（含 run_id、call_id、问题正文、选项与是否允许自由文本），run 保持运行态并暂停推进

#### Scenario: 用户回答后继续
- **WHEN** 发起人通过回答接口提交答案
- **THEN** 同一 run 继续执行并产生 `question_resolved`，不新建 run、不重跑已完成的工具调用

#### Scenario: 用户无法回答
- **WHEN** 用户选择「无法处理」
- **THEN** 执行内核收到拒绝结果并可据此收尾或改走别的路径；run 的终态由模型决定，拒绝本身不构成失败

#### Scenario: 群轮次中的提问
- **WHEN** 轮次内某个子 run 需要用户补充信息
- **THEN** 轮次下发提问帧并停在待答状态，回答后同一 run 继续执行

#### Scenario: 服务重启
- **WHEN** 进程重启时存在等待回答的 run
- **THEN** 该 run 与所属轮次按既有规则收敛为 `interrupted`，重启后的问题帧标记过期，客户端不再展示可提交的提问卡

### Requirement: 提问的通道与时效

提问 MUST 支持两类同形通道：ACP 原生提问（`elicitation/create` 与带提问语义的权限请求）与宿主 `ask_user` 工具；两者对事件、接口与界面 MUST 一致，原生能力缺失时 MUST 由 `ask_user` 兜底。无人值守运行 MUST 立即答复「不可用」，不产生待办问题。等待期间 MUST NOT 计入 run 的空闲超时；超过 `agent.question_timeout`（默认 30 分钟）SHALL 以 `question_timeout` 答复执行内核，run 不因此失败。回答 MUST 校验主体与时效：只有 run 发起人或项目管理员可回答，未知、重复或过期问题 MUST 返回 404 或 409 并给出稳定错误码，MUST NOT 静默成功。

#### Scenario: 定时任务不能提问
- **WHEN** headless 运行中执行内核请求用户输入
- **THEN** 立即返回不可用，不产生待办问题，run 不为等待而阻塞

#### Scenario: 等待超时
- **WHEN** 问题在 `agent.question_timeout` 内无人回答
- **THEN** 执行内核收到 `question_timeout`，run 继续或按模型决定结束，错误码不落成 run 失败

#### Scenario: 非发起人回答
- **WHEN** 同项目其他成员对不属于自己发起的 run 提交答案
- **THEN** 返回 403，不改变等待状态

#### Scenario: 重复回答
- **WHEN** 同一个问题已经被回答后再次提交答案
- **THEN** 返回稳定错误码（409），不产生第二次放行

### Requirement: ACP 协议一致性与能力协商

客户端 MUST 按 ACP 规范完成 `initialize` 能力协商，并实现其声明支持的能力：声明 `elicitation` 时必须应答 `elicitation/create`，MUST NOT 只声明不处理。`session/update` 的未知变体与未知扩展方法 MUST 被忽略或转入扩展处理，MUST NOT 中断当前会话；协议实现 SHALL 由维护中的 ACP 实现承载，新增协议能力不得依赖手写线格式自行追赶。执行内核入口 MUST 是本机 ACP 适配器（如 `codex-acp`），MUST NOT 依赖 npm 包或在运行期调用 `npx`。

#### Scenario: 声明的能力可用
- **WHEN** `initialize` 声明了 `elicitation.form`
- **THEN** 适配器发出 `elicitation/create` 时客户端能给出 accept / decline / cancel 三种规范应答，不会返回空结果

#### Scenario: 未知扩展通知
- **WHEN** 适配器发来协议未定义的通知或未知的 `session/update` 变体
- **THEN** 客户端忽略或按扩展处理，会话继续，不产生错误帧

#### Scenario: 自定义子代理更新
- **WHEN** 适配器发来 `subagent_update` 这类尚未类型化的更新
- **THEN** 子代理调用仍按 `parent_call_id` 归属展示，事件不丢失

#### Scenario: codex CLI 本身不是 ACP 入口
- **WHEN** 实例把 `agent.acp.command` 指向没有 ACP 模式的 `codex`
- **THEN** 握手失败并按 `acp_unavailable` / `acp_handshake_failed` 报错，不伪装成可用

### Requirement: 内核不可用与框架标识

内核未安装、无 ACP 入口或握手失败时，发起 run MUST 返回 `acp_unavailable` 或 `acp_handshake_failed`，并附可操作的探活原因；MUST NOT 静默回退到其他执行路径。执行内核的框架标识 SHALL 反映实际内核，不写死适配器名。

#### Scenario: 内核缺失
- **WHEN** 配置的命令在本机不存在
- **THEN** 能力探测报告不可用并给出命令与原因，发起 run 返回 `acp_unavailable`，控制台提示运行引擎不可用

#### Scenario: 配置了 npm 中转
- **WHEN** `agent.acp.command` 指向 `npx` 或 `npm`
- **THEN** 探活判定配置无效并返回 `acp_unavailable`，说明执行内核必须是本机二进制

### Requirement: 失败分类与再规划预算

子 run 以任何已登记错误码失败时，轮次 SHALL 直接落 `failed` 并携带该码，MUST NOT 自动回到栅栏重新派发任务；已完成任务在恢复时 MUST 保持完成。再规划预算 SHALL 只服务计划级缺陷：助手显式 `replan`、计划不可执行、依赖失败且存在可行新计划。预算耗尽转人工时，人工待办 MUST 携带失败任务的错误码与可读原因，MUST NOT 只显示「再规划次数已用完」。等待用户回答期间 MUST NOT 消耗再规划次数，也 MUST NOT 判定轮次失败。

#### Scenario: 子 run 报错不再回栅栏
- **WHEN** 子 run 以 `acp_handshake_failed` 失败，且轮次仍有再规划预算
- **THEN** 轮次直接落 `failed` 并携带 `acp_handshake_failed`，不调用 Planner、不重新派发同一任务

#### Scenario: 计划级缺陷仍可再规划
- **WHEN** 助手显式请求再规划，或计划引用了不存在的依赖
- **THEN** 在预算内回到栅栏重新产出计划，行为与现状一致

#### Scenario: 预算耗尽转人工
- **WHEN** 再规划预算耗尽且群配置了可指派的人
- **THEN** 产生人工待办，内容包含失败任务及其错误码与原因，而不是只显示「再规划次数已用完」

## MODIFIED Requirements

### Requirement: 协作群轮次

群会话（`dispatch_mode=collaborative`）的消息 MUST 只经 `POST /agent-threads/:id/turns` 提交；在群会话上调用 `/runs` MUST 返回 400 `turns_required`。一轮内可点名多个助手，系统 SHALL 按依赖串行执行全部被点名助手，不得替换或丢弃。需要人工参与时 SHALL 生成有对象、有状态的人工任务，人工回复后在同一轮继续。子 run 需要用户补充信息时，轮次 SHALL 以提问帧暴露待答问题并暂停该任务推进，MUST NOT 判定失败或消耗再规划预算；回答后在同一轮、同一 run 内继续，任务状态与内容帧不得丢失。

#### Scenario: 群会话上直接发起 run
- **WHEN** 客户端对 `dispatch_mode=collaborative` 的会话调用 `/runs`
- **THEN** 返回 400 `turns_required`，不创建 run

#### Scenario: 多助手分工
- **WHEN** 用户在一轮中 `@` 两个存在依赖关系的助手
- **THEN** 被依赖的助手先执行，依赖满足后另一个助手执行，两者结果都保留在轮次中

#### Scenario: 人工待办
- **WHEN** 助手请求当前人处理
- **THEN** 轮次产生人工任务并等待；人工回复后轮次恢复执行

#### Scenario: 助手向用户提问
- **WHEN** 轮次内某个子 run 需要用户补充信息
- **THEN** 轮次下发提问帧并停在待答状态，其他任务不越过依赖继续，回答后同一 run 继续执行

#### Scenario: 一个子 run 失败
- **WHEN** 轮次内某个子 run 以错误码失败
- **THEN** 轮次落 `failed` 并携带该错误码，不自动再规划，已完成任务保留
