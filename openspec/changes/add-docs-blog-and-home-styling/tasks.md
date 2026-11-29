# Tasks

## 1. 博客目录与写作约定

- [x] 1.1 将两篇博客草稿重命名为正式 slug，补齐 frontmatter，并在 `docs/_meta.json` 注册第七个「博客」模块；用目录测试确认两篇文章按顺序出现、默认打开首篇且草稿仍被排除。
- [x] 1.2 更新 `docs/README.md` 的模块清单和自动导航约定，并同步 `ui/tests/docs-order.test.ts`、目录与内容测试；运行 `yarn vitest run tests/docs-order.test.ts tests/docs-catalog.test.ts tests/docs-content.test.ts` 验证。

## 2. 文档站视觉统一

- [x] 2.1 对齐 `DocsLayout.vue`、`DocsWiki.vue` 与主页的页眉高度、内容宽度、水平间距和品牌/语言/GitHub 控件，保留搜索及控制台入口；用组件测试和类型检查验证结构有效。
- [x] 2.2 调整文档侧栏、正文、目录、上下篇导航及代码/表格样式，统一语义颜色、字体层级、圆角与间距，并检查窄屏换行；运行 `yarn vitest run tests/docs-components.test.ts tests/docs-render.test.ts tests/docs-search.test.ts` 验证导航与渲染不回归。
- [x] 2.3 将文档图片经 Vite 资源 URL 打包并在 Markdown 渲染时改写相对路径，补充渲染与内容测试，确认所有博客本地图片均可解析。

## 3. 生成物忽略规则

- [x] 3.1 在根 `.gitignore` 增加 `docs/testreport/` 和通用测试输出目录，清理过时的 `.codebuddy` 注释；用 `git check-ignore -v` 验证规则命中。
- [x] 3.2 仅从 Git 索引移除已暂存的 `docs/testreport/`，确认本地报告仍存在且不再出现在未忽略文件中。

## 4. 集成验证与提交

- [x] 4.1 运行 `openspec validate add-docs-blog-and-home-styling --strict`、`yarn typecheck`、完整 `yarn test` 和 `yarn build`，确认全部通过且未产生需入库的构建文件。
- [x] 4.2 检查最终 diff、博客链接和 Git 暂存清单，仅提交本变更及博客依赖的文章/图片到当前 `main`，确认提交后其他工作区修改仍保留。
- [x] 4.3 重新运行类型检查、完整前端测试和生产构建，对构建后的图片 URL 做 HTTP 访问验证，并仅提交图片修复及本变更规划文件。

## Workflow follow-up

- 在实施与验证完成后归档变更，并确认 delta 合入 `console-ui` 基线。
