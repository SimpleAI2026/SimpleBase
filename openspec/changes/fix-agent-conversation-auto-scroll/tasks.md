# Tasks

## 1. MessageScroller 跟随逻辑

- [x] 1.1 修改 `ui/src/components/agent/MessageScroller.vue`：增加内容包裹层与 `ResizeObserver`，stick 时 rAF 合并滚动；`onScroll` 按 scrollTop 方向与距底阈值判定，程序化滚动期间忽略；卸载时 disconnect。运行 `cd ui && yarn test --run tests/chat-components.test.ts tests/simple-components.test.ts`。
- [x] 1.2 新增可选 prop `resetKey`，变化时 `stick=true` 并滚到底；保留 `followKey` 兜底与 `scrollToEnd` 暴露接口。补充测试：内容单帧增长 >80px 后仍 stick、用户上滚后不被拉回、滚回底部恢复、resetKey 复位。

## 2. ConversationView 与宿主

- [x] 2.1 补全 `ConversationView.vue` 的 `followKey`（tool 的 name/duration_ms/is_error/truncated，error/iterationLimited/canceled），并增加 `resetKey` 透传；更新 `tests/agent-toolcard-variants.test.ts`。
- [x] 2.2 在云助手页面宿主传入线程 ID 与 `historyLoading` 作为 `resetKey`；用 `rg "ConversationView" ui/src` 确认所有调用点，并跑相关页面测试。

## 3. 验证

- [x] 3.1 `cd ui && yarn typecheck && yarn test`，确认通过且覆盖率达标。
- [x] 3.2 `cd ui && yarn build` 成功。
- [x] 3.3 浏览器验收：启动长任务，观察流式输出、多个工具调用与心跳、工具卡完成折叠、markdown 代码块渲染时均自动到底；上滚后不被拉回；滚回底部/点击按钮恢复；切换会话回到底部。
- [x] 3.4 `openspec validate fix-agent-conversation-auto-scroll --strict` 通过。
