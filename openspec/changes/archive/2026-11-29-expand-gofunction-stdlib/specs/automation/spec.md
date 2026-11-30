## ADDED Requirements

### Requirement: 云函数标准库导入

云函数 SHALL 支持导入常用的 Go 标准库子集，用于内存缓冲、文本处理、排序、编码、URL 解析、压缩、摘要、随机数和上下文管理。标准库以文档列出的符号为准，不开放任意标准库导入；新增绑定 MUST NOT 引入直接访问宿主文件系统、环境、进程或网络连接的 API。

#### Scenario: 在云函数中使用新增标准库
- **WHEN** 脚本导入受支持的标准库符号，例如 `encoding/csv` 的 `NewReader` 或 `net/url` 的 `Parse`
- **THEN** 脚本可编译并用这些符号处理请求数据，无需额外注册。

#### Scenario: 请求未公开的宿主能力
- **WHEN** 脚本引用未公开的宿主文件或进程 API（例如 `os.Open` 或 `os/exec.Command`）
- **THEN** 云函数拒绝该符号，不调用宿主 API。
