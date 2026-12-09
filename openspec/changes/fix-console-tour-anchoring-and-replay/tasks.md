# Tasks

## 1. 定位修复（D1 / D2 / D5）

- [ ] 1.1 在 `ui/src/composables/useTour.ts` 为 `resolveTarget` 增加「连续两次 `getBoundingClientRect` 一致」的就绪判定，并把 `sb-fade` 过渡与字体加载纳入等待条件；以 `ui/tests/use-tour.test.ts` 用例验证：过渡中不启动、稳定后启动、超时按不可用跳过
- [ ] 1.2 每步 `drive()` 后做双帧 `refresh()`，`onHighlighted` 中按当前锚点矩形与舞台位置偏差补一次刷新（最多两次）；由单测断言每步刷新次数与偏差阈值
- [ ] 1.3 `startPositionTracking` 扩展为观察 `documentElement` + 当前锚点 + 其祖先链，并在 `main-view` 上监听 `transitionend` 触发刷新；断言停止时全部断开
- [ ] 1.4 `ui/src/components/SbListCard.vue` 增加 `cardAttrs` 透传到 `Card` 根节点；`Databases.vue`、`KeyValue.vue`、`FunctionTriggers.vue`、`CronJobs.vue`、`Sandboxes.vue` 的列表步骤改挂整卡锚点 `<id>-card`，`constants/pageTours.ts` 同步改 target 与 `side`
- [ ] 1.5 全部页面引导 `version` 提升到 2（`consoleTour.version` 不变）；`ui/tests/page-tours.test.ts` 的锚点静态与真实挂载守卫、`page-tour-autostart.test.ts` 的版本断言同步更新
- [x] 1.6 自动启动调度期间并行预取 driver.js，空闲回调与 150ms 兜底竞速并互相清理；单测覆盖空闲先到、持续忙碌兜底与只启动一次

## 2. 引导期间锁定页面（D3）

- [ ] 2.1 `buildConfig` 把 `overlayClickBehavior` 改为空钩子，保留 `allowClose: true`；单测断言点击遮罩不关闭、不推进，`Esc` 仍可关闭
- [ ] 2.2 引导激活期间给 `documentElement` 加 `sb-tour-active`，`ui/src/style.css` 补 `body` 溢出隐藏；在 `window` 上以 capture + `passive: false` 拦截 `wheel` / `touchmove`，气泡内部放行；停止后移除类与监听并由单测断言
- [ ] 2.3 断言高亮元素在引导期间不触发业务回调（`disableActiveInteraction` 生效路径），关闭后立即恢复点击与滚动

## 3. 重放按当前页面（D4）

- [ ] 3.1 `useTour` 新增 `replayCurrent()`：按 `router.currentRoute` 命中 `pageTourFor` 时重放该页引导，否则重放全局引导
- [ ] 3.2 `ui/src/components/UserMenu.vue` 的「重新查看引导」改调 `replayCurrent()`；单测覆盖「在 Key-Value 页重放页面引导」「在监控大盘重放全局引导」「已读状态不变」三条用例

## 4. 文档、E2E 与验收

- [ ] 4.1 更新 `ui/AGENTS.md`「使用引导」的交互约定：遮罩点击不关闭、引导期间锁滚动、重放按当前页面、就绪判定与每步二次校正、列表首步锚点用整卡
- [ ] 4.2 更新 `tests/e2e/cases/00-global/09-console-tour.sh`（点击遮罩不退出、滚动不生效）与 `10-page-tours.sh`（首步标题与位置断言、在页面内重放页面引导、无引导页面重放全局引导）
- [ ] 4.3 运行 `openspec validate fix-console-tour-anchoring-and-replay --strict`、`yarn typecheck`、`yarn test`、`yarn build` 与 `tests/e2e/run.sh --only 00-global`，全部通过后检查工作区改动
