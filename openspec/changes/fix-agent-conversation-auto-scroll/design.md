# Design

## Context

当前 `MessageScroller`：`stick` 由 `onScroll` 按「距底 < 80px」计算；`followKey` 变化且 `stick` 为 true 时 `nextTick` 后 `scrollToEnd`。`followKey` 由 `ConversationView` 根据最后一条消息的少量字段拼接。

## Decisions

### D1 stick 由用户意图决定
- 记录 `lastTop`。`onScroll` 中：若 `scrollTop < lastTop - 1`（向上）且距底 ≥ 阈值 → `stick=false`；若距底 < 阈值 → `stick=true`；其余（向下或内容增长导致的距底变大但 scrollTop 未变）不改变。
- 程序化滚动期间设置 `programmatic` 标志（rAF 后清除），`onScroll` 在标志内忽略。
- 备选：监听 wheel/touchmove/keydown 判定用户意图。更精确但事件面更大；以 scrollTop 方向判定为主，wheel 向上作为补充。

### D2 ResizeObserver 驱动
- 对 `viewport` 内的内容包裹层（新增一个内部 div）建立 `ResizeObserver`；回调中若 `stick` 为 true，则 rAF 合并后 `scrollToEnd`。
- `followKey` watch 保留，作为 ResizeObserver 不可用环境（jsdom 测试 stub）的兜底。
- 卸载时 `disconnect`。

### D3 followKey 补全
追加最后一条消息各 tool 的 `name/duration_ms/is_error/truncated`、`error`、`iterationLimited`、`canceled`。高度类变化（折叠、markdown 异步渲染）由 D2 覆盖。

### D4 resetKey
新增可选 prop `resetKey`；变化时 `stick=true` + 下一帧滚到底。宿主传入当前线程 ID，并在 `historyLoading` 由 true→false 时同样触发（可将 `historyLoading` 拼入 resetKey）。

## Risks

- ResizeObserver 回调与用户上滑竞争：由 D1 的方向判定保证用户上滑后 `stick=false`，回调不再滚动。
- 触控板惯性滚动期间误判：阈值 80px 保持，向下滚动回到底部即恢复。
