# Proposal

## Why

云助手运行期间（流式输出、工具调用、工具心跳），对话区经常不再自动滚动到底部，用户必须手动拖动或点击「跳到最新」才能看到新内容。通过代码分析，根因集中在 `MessageScroller.vue` 的跟随判定与 `ConversationView.vue` 的 `followKey` 构造：

1. **stick 被程序化滚动误判为 false（主因）**：`scrollToEnd()` 设置 `scrollTop` 后异步触发 `scroll` 事件；若此时内容又增长（流式 token、工具卡展开），`scrollHeight - scrollTop - clientHeight` 超过 80px，`onScroll` 把 `stick` 置为 false，之后所有 `followKey` 变化都被 `if (!stick.value) return` 直接丢弃，页面再也不跟随。该判定无法区分「用户上滑」与「内容增长」。
2. **followKey 只覆盖最后一条消息的部分字段**：未包含工具卡 `name/duration_ms/truncated/is_error`、工具心跳（`progressSecs` 秒数文案）、`error`/`iterationLimited`/`canceled` 状态、typing dots 出现与消失；群协作轮次中并行更新的非末尾消息也不会触发跟随。
3. **高度变化不一定伴随数据变化**：`AgentToolCard` 完成后由展开自动折叠、`details` 自动打开、`AgentMarkdown` 异步渲染代码块/图表，都会改变 `scrollHeight`，但 `followKey` 不变，因此不滚动。
4. **切换会话/历史加载后 stick 状态残留**：上一会话遗留的 `stick=false` 带入新线程，历史加载完成后不会回到底部。

## What Changes

- `MessageScroller` 以内容高度观察（`ResizeObserver` 监听内容容器）驱动跟随，不再仅依赖 `followKey`；`followKey` 保留作为兜底触发。
- `stick` 判定改为基于「用户意图」：仅当 `scrollTop` 相对上一次位置**向上**移动，或用户通过 wheel/touch/键盘主动上滚且距底部超过阈值时置为 false；程序化滚动与内容增长不改变 `stick`。用户滚回底部（距离 < 阈值）时恢复 `stick`。
- 滚动使用 `requestAnimationFrame` 合并，同一帧多次增长只滚动一次，避免抖动。
- `ConversationView` 的 `followKey` 补全：最后一条消息的 tool 的 `name/duration_ms/is_error/truncated`、`error/iterationLimited/canceled`；不再依赖单点字段。
- 增加 `resetKey`（线程 ID）：切换线程或历史加载完成时强制 `stick=true` 并滚动到底部。
- 「跳到最新」按钮保持原行为；上滚时运行中的新内容不再强制拉回。

不在本次范围：消息列表虚拟化、工具卡折叠策略调整、后端流式协议修改。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `console-ui`: 补充云助手对话区自动跟随滚动的契约。

## Impact

- 影响 `ui/src/components/agent/MessageScroller.vue`、`ui/src/components/agent/ConversationView.vue`，以及传入 `resetKey` 的云助手页面宿主。
- 需更新 `ui/tests/chat-components.test.ts`、`ui/tests/simple-components.test.ts`、`ui/tests/agent-toolcard-variants.test.ts`。
- 不涉及后端、API、数据格式、路由、依赖。
