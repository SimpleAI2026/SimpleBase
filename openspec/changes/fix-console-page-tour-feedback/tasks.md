# Tasks

## 1. 定位与空数据

- [x] 1.1 在 `useTour.ts` 增加嵌套滚动与布局变化后的定位刷新，并在停止时释放观察者；以 `use-tour.test.ts` 的刷新与清理用例验证
- [x] 1.2 修正无实际内容的数据锚点并补空数据测试；以 `page-tours.test.ts` 验证空列表或无导出函数时对应步骤不展示

## 2. 设置项与记录重置

- [x] 2.1 统一 `UserMenu.vue` 的开关图标尺寸，并调整 `setAutoPage` 仅在关闭后重开时清空全部页面记录；以 store、自动触发和菜单组件测试验证全局记录不变且当前页可重播
- [x] 2.2 更新 `ui/AGENTS.md` 的开关与定位约定，并扩展 `10-page-tours.sh` 覆盖重开重置；通过静态检查和 E2E 用例验证

## 3. 集成验证

- [x] 3.1 运行 `openspec validate fix-console-page-tour-feedback --strict`、`yarn typecheck`、相关单测及 `yarn build`，全部通过后检查工作区改动
