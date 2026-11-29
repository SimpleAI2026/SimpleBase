# Proposal

## Why

`docs/blog/` 中的文章因文件名以 `_` 开头而被目录生成器排除，文档站也没有博客入口，已写内容无法从界面访问。同时文档站的页眉尺寸、内容宽度与排版细节和主页不一致；测试报告及本地生成目录也需要明确的忽略规则，避免误入版本库。

## What Changes

- 新增「博客」文档 Tab，复用现有 Markdown 目录扫描，将 `docs/blog/` 下的正式文章自动加入左侧导航。
- 将现有博客草稿改为正式文章路径，补齐标题、顺序与摘要元数据，并保留现有正文和图片。
- 统一文档站与主页的页眉、内容宽度、字体层级、表面颜色、圆角和间距，保留文档搜索、侧栏、本页目录及移动端导航。
- 忽略 `docs/testreport/` 及确认属于本地生成物的目录；已从暂存区排除测试报告，不删除本地文件。
- 更新文档写作约定、相关测试与 OpenSpec 基线。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `console-ui`: 增加博客内容自动进入文档导航的契约，并明确文档站与主页共享视觉语言。

## Impact

- 文档内容与约定：`docs/blog/`、`docs/_meta.json`、`docs/README.md`。
- 前端文档目录与展示：`ui/src/docs/`、`ui/src/components/docs/`、`ui/src/layouts/DocsLayout.vue`、`ui/src/pages/DocsWiki.vue` 及相关测试。
- 版本控制：根目录 `.gitignore`；不改变公开 API、路由结构、依赖或构建配置。
