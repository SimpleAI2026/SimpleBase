# Spec Delta

## ADDED Requirements

### Requirement: 失败文案按错误码本地化

控制台的失败文案 SHALL 以错误码为第一来源：错误码在映射表中时 MUST 使用对应语言的 i18n 文案；只有未知码才回退后端 message（自由文本不翻译）。`run_timeout` MUST 有中英文案，并 MUST 计入「可续跑 / 可重试」集合。收到 run 或子 run 的结束事件时，界面 MUST 使用该帧携带的错误码决定失败类别，MUST NOT 对 `timeout` 一律按 `llm_timeout` 渲染。

#### Scenario: run 级超时
- **WHEN** run 以 `end(reason=timeout, code=run_timeout)` 结束
- **THEN** 气泡显示「运行失败: 任务运行超时，可继续」，并给出「继续」「重试」入口

#### Scenario: 上游模型超时
- **WHEN** run 以 `end(reason=timeout, code=llm_timeout)` 结束
- **THEN** 气泡显示「运行失败: 模型响应超时，请稍后重试」，与 run 级超时区分

#### Scenario: 未知错误码
- **WHEN** 运行失败带一个前端未映射的错误码与可读 message
- **THEN** 界面回退显示该 message，而不是笼统的「运行失败」
