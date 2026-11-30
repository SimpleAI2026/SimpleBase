# Spec Delta

## ADDED Requirements

### Requirement: 按 API 与令牌限频

系统 SHALL 在认证之后，对 `/v1` 和 `/go` 下的每个请求按「项目 + API（method + 路由模板）+ 调用令牌」计数，同时检查每秒和每分钟两个窗口，任一窗口超限 MUST 返回 429 `rate_limited`，并带 `Retry-After`，错误形状与现有限流一致。调用令牌 MUST 取 API Key ID；没有 API Key 时取登录用户 ID；都没有时退化为客户端 IP。云助手的委托令牌 MUST 豁免 API 限频，既不计数也不拒绝。SSE 长连接在 `exempt_sse` 开启时 MUST 豁免。原有按路径规则（`limits.rate_limit.rules`）的限流 MUST 保持原语义，两者独立判定，任一拒绝即拒绝。

#### Scenario: 每秒超限
- **WHEN** 同一 API Key 在 1 秒内调用同一个 API 的次数超过该 API 的每秒上限
- **THEN** 超出的请求返回 429 `rate_limited` 和 `Retry-After`，其他 API 和其他令牌不受影响

#### Scenario: 每分钟超限
- **WHEN** 同一令牌每秒都没超限，但 1 分钟内累计超过每分钟上限
- **THEN** 后续请求返回 429，直到分钟窗口恢复额度

#### Scenario: 不同令牌独立计数
- **WHEN** 两个不同的 API Key 调用同一个 API
- **THEN** 各自独立计数，互不影响

#### Scenario: 云助手委托令牌豁免
- **WHEN** 云助手用委托令牌高频调用同一个 API，次数超过每秒上限
- **THEN** 请求全部放行，也不占用其他令牌的额度

### Requirement: 限频全局默认值

API 限频 SHALL 默认不开启，需要通过配置显式开启。开启后 SHALL 使用全局默认值：每个令牌每个 API 每秒 60 次、每分钟 300 次。开关和默认值 MUST 可以通过 `config.yaml` 或环境变量（`.env`）设置，环境变量优先。配置值非法（不是正数，或每分钟值小于每秒值）时 MUST 拒绝启动并给出明确的配置键。限频关闭时，项目规则 MUST 仍然可以查看和编辑，但不参与判定。

#### Scenario: 默认关闭
- **WHEN** 没有任何限频配置
- **THEN** API 限频不生效，请求行为与升级前一致

#### Scenario: 开启后使用默认值
- **WHEN** 设置 `SIMPLEBASE_RATE_LIMIT_API_ENABLED=true`，且没有项目规则
- **THEN** 每个 API 按每秒 60 次、每分钟 300 次限频

#### Scenario: 环境变量覆盖
- **WHEN** `.env` 设置 `SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND=100`
- **THEN** 没有项目规则的 API 按每秒 100 次限频

#### Scenario: 非法配置
- **WHEN** 每分钟默认值配置为小于每秒默认值，或任一默认值被显式配置为 `0`
- **THEN** 启动失败，错误信息指出 `limits.rate_limit.api` 的具体键

### Requirement: 限频规则持久化与热加载

项目级单 API 限频规则 SHALL 保存在系统库的限频规则表中，由「项目 + method + 路由模板」唯一确定。写入和删除 MUST 需要项目管理员权限，MUST 经过写入门禁，并记审计（只记 API 标识和数值，不记请求内容）。规则变更 MUST 在当前实例上立即生效，不需要重启；限频判定 MUST 只读进程内缓存，不得在请求路径上查询系统库。规则加载失败时 MUST 回退到全局默认值并记录告警，不得放开为不限频，也不得拒绝全部请求。

#### Scenario: 规则即时生效
- **WHEN** 管理员通过 API 写入某个 API 的规则
- **THEN** 后续请求按新规则判定，不需要重启

#### Scenario: 并发修改与后台刷新
- **WHEN** 多个规则写入、删除与后台刷新并发执行
- **THEN** 每次成功变更都保留在当前实例缓存中，不得因旧快照覆盖而丢失

#### Scenario: 孤儿规则
- **WHEN** 系统库中存在已不存在项目的限频规则
- **THEN** 全量加载时过滤该规则，不进入当前实例缓存

#### Scenario: 非项目 API 规则
- **WHEN** 管理员尝试为鉴权、健康检查或其他非项目路由写入或删除规则
- **THEN** 返回 400，只允许 `/v1/projects/{projectID}/...` 和 `/go/{projectID}/...` 的真实路由模板

#### Scenario: 系统库不可用
- **WHEN** 启动时读取限频规则失败
- **THEN** 服务正常启动，所有 API 按全局默认值限频，并输出告警日志

#### Scenario: 只读实例
- **WHEN** 在只读实例上写入限频规则
- **THEN** 返回 503 `ErrWriterUnavailable`，规则不变
