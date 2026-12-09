# Proposal

## Why

页面引导（数据管理 / 数据浏览 / Key-Value / 对象存储 / 云函数 / 触发器 / 定时任务 / 云沙盒）在真实使用中首步气泡就偏离锚点，后续步骤沿用同一偏差，引导指向错误位置；引导播放期间遮罩点击即退出、页面仍可滚动，用户以为「卡住页面」没有生效；账号菜单的「重新查看引导」无论用户在哪一页都重放全局引导，与用户想再看当前所在页说明的预期不符。

## What Changes

- 缩短自动引导的空闲调度等待，并在等待期间并行预取 driver.js，避免持续忙碌时长期不启动以及启动后才下载资源。
- 引导启动改为「就绪判定」：锚点必须连续两次采样位置一致、且页面过渡与容器尺寸稳定后才开始，不再在路由淡入、项目重挂载或数据回填过程中抢先定位。
- 每步展示后重新测量并二次刷新高亮与气泡，覆盖 driver.js 自身施加的布局副作用（锚点父级 `overflow:hidden`、`scrollIntoView`）与 `transform` 位移（`ResizeObserver` 观察不到的情况）。
- 引导期间锁定页面：点击遮罩既不关闭也不推进，高亮区域不可交互，滚轮 / 触摸滚动 / 拖拽不改变页面位置；只有「关闭」「完成」与 `Esc` 能结束引导。
- 「重新查看引导」按当前路由决定内容：当前页有页面引导则重放该页引导，没有则重放全局引导。
- 提升受影响页面引导的 `version`，让已看过旧版错误的用户能重新看到修正后的引导。
- 同步更新单测、页面引导 E2E 与 `ui/AGENTS.md` 的引导交互约定。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`：修改「页面级使用引导」的定位要求、修改「引导进度持久化与重放」的手动重放入口语义，并新增引导就绪判定与引导期间页面锁定的行为约束。

## Impact

- 前端：`ui/src/composables/useTour.ts`、`ui/src/constants/pageTours.ts`、`ui/src/components/UserMenu.vue`、`ui/src/style.css`。
- 测试：`ui/tests/use-tour.test.ts`、`ui/tests/page-tours.test.ts`、`ui/tests/page-tour-autostart.test.ts`、用户菜单相关用例、`tests/e2e/cases/00-global/09-console-tour.sh` 与 `10-page-tours.sh`。
- 文档：`ui/AGENTS.md`「使用引导」一节。
- 不改后端 API、路由、依赖与构建配置；引导库仍为 driver.js `~1.5.0`。
