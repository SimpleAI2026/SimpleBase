# add-agent-askuser-protocol-and-acp-kernel

支持 codex 通过 ACP 或宿主 `ask_user` 工具向用户提问，并在等待时停住 run / 轮次；回答后同一 run 继续。同时把 ACP 客户端迁移到 Go SDK（`coder/acp-go-sdk v0.20.0`，入口仍是本机 `codex-acp`，不引入 npm 包），并让子 run 失败不再被再规划预算掩盖。

## 结构

- `proposal.md`：为什么（提问通道为空、失败被再规划吞掉、手写 ACP 客户端协议面落后）与改动清单
- `specs/agent-collaboration/spec.md`：提问的暂停与恢复、提问的通道与时效、ACP 协议一致性与能力协商、内核不可用与框架标识、失败分类与再规划预算；修改协作群轮次
- `specs/console-ui/spec.md`：工作台提问卡与失败提示
- `design.md`：D1–D9（双通道、ACP 应答形状、事件与计时、等待表、API、群轮次、SDK 迁移、UI、测试矩阵）
- `tasks.md`：按层拆分的实施与验证清单

## 关键取舍

- 提问不新增 run / 轮次状态：等待中的轮次仍是 `running`，因为 ACP 子进程不能跨重启恢复，用 `waiting_human` 会让停机语义撒谎
- 提问等待不占空闲超时，但有独立的 `agent.question_timeout`（默认 30m）
- 所有带错误码的子 run 失败都直接判轮次失败；再规划只服务计划级缺陷
- ACP 入口仍是 `codex-acp`（codex CLI 0.177.4 没有 ACP 模式）；本次只把手写协议层换成固定版本的 Go SDK，并同步依赖门禁
