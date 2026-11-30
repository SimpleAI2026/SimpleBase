# Spec Delta

## ADDED Requirements

### Requirement: 本地重置清理构建产物与编译缓存

`./build.sh reset` SHALL 在现有本地数据清理之外清理 UI 构建产物与缓存、后端编译产物及 Go 构建/测试缓存。重置 MUST 保留源码、依赖、配置和前端 embed 占位文件，且 MUST 沿用现有确认与安全检查。

#### Scenario: 确认执行完整重置
- **WHEN** 用户确认执行 `./build.sh reset`
- **THEN** 命令删除现有本地数据、`ui/dist`、UI 的 Vite 缓存、仓库内后端编译产物，并清理 Go 构建缓存与测试缓存

#### Scenario: 保留重置后所需文件
- **WHEN** 完整重置清理前端同步产物
- **THEN** 命令保留 `internal/web/dist/.keep`、`node_modules`、Go 模块下载缓存、`config.yaml` 与 `.env`

#### Scenario: 用户取消或安全检查失败
- **WHEN** 用户未确认重置，或现有路径安全检查、占用检测拒绝执行
- **THEN** 命令不删除本地数据，也不清理任何构建产物或编译缓存

#### Scenario: 帮助与确认提示
- **WHEN** 用户查看重置帮助或执行确认流程
- **THEN** 输出明确说明本地数据、UI 构建产物与缓存、后端编译产物及 Go 构建/测试缓存均在清理范围内
