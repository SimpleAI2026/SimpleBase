## Why

云函数目前只能导入少量标准库符号，处理 CSV/XML、URL、压缩数据或常见文本操作时往往需要手写替代逻辑。

## What Changes

- 白名单新增常用的编码、文本、排序、缓冲、压缩、摘要、随机数、数值及上下文包。
- 补齐现有 `strings`、`bytes`、`encoding/json`、`fmt`、`io` 等包中常用的类型和函数。
- 保留现有符号和导入方式，不新增直接访问宿主文件、环境、进程或网络的 API。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `automation`：明确云函数可导入的常用标准库子集与新增能力边界。

## Impact

影响 `gofunction` 默认宿主绑定和云函数可用的标准库清单；不新增第三方依赖，不改动云函数签名和 HTTP 接口。
