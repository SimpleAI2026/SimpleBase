# Spec Delta

## ADDED Requirements

### Requirement: 运行失败保留结构化诊断

运行失败提示 SHALL 由「固定文案 + 后端诊断片段」组成：固定文案仍按错误码取本地化文本，诊断片段 ONLY 从后端约定的结构化 message 中提取，MUST NOT 直接回显任意后端自由文本。当前适用两种错误码：

- `acp_handshake_failed`：取握手阶段与上游原因（既有行为）。
- `guardrail_paused`：取被拦的触发工具与次数。

实时流与历史消息（`error_code` + `error_message`）MUST 使用同一入口，刷新后提示保持一致。后端 message 与固定文案重复的前半句 SHALL 在展示前剥离，同一句话不出现两遍。

#### Scenario: 护栏暂停提示
- **WHEN** 运行以 `guardrail_paused` 结束且 message 含「重复调用 `mcp__runtime__get_goal` 8 次」
- **THEN** 提示为「运行失败: 已因护栏暂停：重复调用 `mcp__runtime__get_goal` 8 次」，中英文都带该片段

#### Scenario: 缺诊断的旧记录
- **WHEN** 历史 run 的 message 只有固定的「连续重复调用触发护栏，本轮已中止」
- **THEN** 仅展示固定文案，不出现空的冒号或重复句子

#### Scenario: 未知错误码
- **WHEN** 错误码不在映射表内
- **THEN** 回退后端 message，不套用诊断片段规则
