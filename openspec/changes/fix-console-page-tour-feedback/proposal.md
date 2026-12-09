# Proposal

## Why

页面引导在数据异步渲染、滚动或布局变化后仍可能出现气泡与锚点错位；部分依赖数据的步骤在空数据时不应展示。账号菜单的引导开关图标尺寸不一致，且重新开启自动播放时仍保留历史已读记录，无法按用户预期重新查看各页引导。

## What Changes

- 修复引导气泡定位刷新，并确保空数据或不可见锚点对应的步骤被过滤。
- 统一「显示页面引导」与其他账号菜单项的图标尺寸。
- 调整重新开启「显示页面引导」的行为：清空全部页面引导已读记录，保留全局引导记录，并允许当前页重新自动展示。
- 更新相关单元测试、页面引导 E2E 与前端约束说明。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`：调整页面引导总开关重新开启时的已读重置行为，并明确定位与空数据步骤要求。

## Impact

影响 `ui/src/composables/useTour.ts`、`ui/src/stores/tour.ts`、`ui/src/components/UserMenu.vue`、相关测试与 `ui/AGENTS.md`；不改 API、路由或依赖。
