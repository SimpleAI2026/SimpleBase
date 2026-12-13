# Spec Delta

## MODIFIED Requirements

### Requirement: 示例工程清单一致

七个站点示例（`shop`、`jd`、`wechat`、`x-feeds`、`community`、`iot-telemetry`、`ops-assistant`）MUST 显式声明 `data_model`、只声明一个数据库、`once` 任务写死 `run_at`；否则 `simplebase dev` 与 `sbdev.py` 的推断或校验必须失败。示例验证 MUST 在临时副本中执行，不得写入仓库内 `.simplebase/`。每个站点示例的清单 MUST 能通过技能工作区重放（`sbdev.py apply` 或 `simplebase dev apply`）在本地实例上完成初始化，并通过对应站点的冒烟断言。

#### Scenario: 清单缺字段

- **WHEN** 示例清单遗漏 `data_model` 或声明多个数据库
- **THEN** 两种入口均校验失败并给出一致提示

#### Scenario: 运行示例验证

- **WHEN** 执行 `examples/run_all.sh`
- **THEN** 使用参数化端口（默认 18xxx）与临时工作区，不修改仓库内样例目录

#### Scenario: 新增站点示例

- **WHEN** 维护者新增一个站点示例目录并登记到初始化用例集合
- **THEN** 技能工作区重放能在临时副本上完成库、迁移、集合、云函数与定时任务初始化，且冒烟断言覆盖该站点首页与核心接口

## ADDED Requirements

### Requirement: 首页应用样例卡片

控制台首页的「试试这样说」区 SHALL 展示三个应用样例卡片：仿 JD 购物商城、微信聊天网页版、类 X 的 feeds 平台，每个卡片 MUST 带标题、一句能力描述与产出徽标；点击后的行为沿用「数据看板与首页引导」中的首页提示词契约（确认弹窗 → 创建项目 → 自动发送一次种子提示词）。种子提示词 MUST 引导助手使用当前项目内可用的平台能力完成应用搭建，不得要求公开匿名写入接口或把密钥写入前端产物。

#### Scenario: 展示应用样例

- **WHEN** 用户打开控制台首页
- **THEN** 「试试这样说」区展示仿 JD 购物商城、微信聊天网页版、类 X feeds 平台三张卡片，各带产出徽标

#### Scenario: 发送种子提示词

- **WHEN** 用户确认其中一张卡片
- **THEN** 新建项目的助手会话自动收到该样例的种子提示词，提示词包含目标、约束、项目上下文与交付格式，且不含任何密钥
