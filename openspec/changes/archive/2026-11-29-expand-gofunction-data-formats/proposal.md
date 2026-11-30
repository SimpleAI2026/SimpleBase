## Why

云函数已有 JSON、XML、CSV 的基本编解码，但流式 token 和错误分类不完整，也缺少同类常用数据格式。

## What Changes

- 补齐 JSON、XML、CSV 的流式接口、常用类型和错误诊断。
- 新增 Base32、Ascii85、PEM、ASN.1、Gob、MIME 及内存 ZIP/TAR 的常用接口，补齐 Base64 和二进制编码。
- 不开放宿主文件访问、全局注册操作，不添加第三方依赖。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `automation`：明确云函数的常用数据编码与内存归档支持。

## Impact

仅影响 `gofunction` 的标准库白名单和对应文档，不改变云函数请求或响应协议。
