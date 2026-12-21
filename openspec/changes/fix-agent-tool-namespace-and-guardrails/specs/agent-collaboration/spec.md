# Spec Delta

## MODIFIED Requirements

### Requirement: 安全边界与 fail-closed

Agent 提示词 MUST 按固定段落组装，且 MUST NOT 包含 S3 对象键、provider 密钥、`credential_ref` 原文、DSN 或存储前缀；敏感内容只做一次脱敏。命令策略或 MCP 策略缺失、分类出错时 MUST 拒绝执行并返回 `command_policy_unavailable`。cron 触发的 run SHALL 使用只读内置主体；委托令牌 MUST 只携带降权后的权限。

写命令被拒绝或未获确认时（`write_not_allowed`、`confirmation_denied`、确认超时、客户端取消），能力段提示词 MUST 明确要求助手不得重试、不得换工具名或换路径绕过，只向用户报告一次并说明原因；MUST NOT 以「换一种写法再试」的形式连续重复同一调用。

#### Scenario: 策略不可用
- **WHEN** `RuntimeProvider.Policy` 缺失或 `Classify` 报错
- **THEN** CLI 工具不确认、不执行，返回 `command_policy_unavailable`

#### Scenario: 定时任务越权
- **WHEN** cron 触发的 Agent 尝试写数据库
- **THEN** 因只读主体被拒绝，run 记录失败原因

#### Scenario: 写操作被取消后不再重试
- **WHEN** 一次写命令返回 `confirmation_denied`、确认超时或客户端取消
- **THEN** 助手当轮不再发起同一写调用，也不以改名、分批或换工具的方式重试，只报告失败事实

## ADDED Requirements

### Requirement: 重复调用护栏

同一轮内连续出现「工具名 + 规范化入参」完全相同的调用时，运行时 SHALL 按助手配置的 `guardrails.repeat_warn` 与 `guardrails.repeat_pause` 依次告警与暂停；零值 MUST 归一为默认 4 / 8，`repeat_pause` 小于 `repeat_warn` 时 SHALL 抬到告警阈值。阈值 MUST 来自助手记录并实际传入运行时的护栏配置，控制台可改、服务端落库但运行时不生效 MUST 视为缺陷。调用指纹变化即 SHALL 清零计数。

达到暂停阈值时，本轮 SHALL 结束为失败并下发 `guardrail_paused`；错误 message MUST 追加结构化诊断「重复调用 `<tool>` `<n>` 次」，便于用户定位被拦的调用，且 MUST NOT 携带工具入参、文件内容或密钥。

run 结束日志 SHALL 记录触发护栏的类别、工具名与次数，使「因护栏暂停」可在服务端归因。

#### Scenario: 阈值来自助手配置
- **WHEN** 助手配置 `repeat_warn=2`、`repeat_pause=3`
- **THEN** 第 2 次相同调用产生告警事件，第 3 次中止本轮

#### Scenario: 未配置时使用默认值
- **WHEN** 助手 `guardrails_json` 为空或阈值为 0
- **THEN** 实际阈值为 4 / 8，行为与改动前一致

#### Scenario: 暂停信息可定位
- **WHEN** 本轮因第 8 次相同调用被暂停
- **THEN** `guardrail_paused` 的 message 含该工具名与次数，界面提示里能看到是哪个调用被拦

#### Scenario: 不同调用打断计数
- **WHEN** 连续相同调用之间穿插了任一不同工具或不同入参的调用
- **THEN** 计数从 1 重新开始，不累计到暂停
