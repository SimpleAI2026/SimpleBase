# Spec Delta

## ADDED Requirements

### Requirement: 运行请求携带界面语言

控制台发起运行的请求（会话发消息、群轮次、门户一键运行）SHALL 携带 `Accept-Language`，值为当前界面语言（`zh-CN` 或 `en-US`），并 MUST 跟随语言切换即时变化。该头 MUST NOT 由用户内容或历史消息推断，也 MUST NOT 影响控制台自身的本地化渲染。

语言值取界面语言白名单内的标识原样发送；切换语言只影响后续发起的运行，已发出的请求与已生成的消息 MUST NOT 变更。

#### Scenario: 切换语言后发消息
- **WHEN** 用户把界面从中文切到英文，随后在会话里发一条消息
- **THEN** 该次运行请求的 `Accept-Language` 为 `en-US`

#### Scenario: 三个发起入口一致
- **WHEN** 分别通过会话发消息、群轮次、门户一键运行发起运行
- **THEN** 三处请求都带同名同值的 `Accept-Language`

#### Scenario: 语言头不被 CORS 拦截
- **WHEN** 前端从与 API 不同源的控制台地址发起运行
- **THEN** 预检通过，不需要运维额外修改 `http.allowed_headers`
