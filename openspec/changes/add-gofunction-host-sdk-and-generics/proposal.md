## Why

云函数目前只能做纯计算：脚本无法读写本项目的数据库、KV 或对象存储，任何需要落库的场景都要绕出去再调 HTTP，而 `net/http` 又只能对公网地址发请求。同时，解释器对泛型的支持是不完整的——实测同一个进程里对同名泛型函数做两次不同类型的实例化会直接崩在 `reflect.Value.Convert`，约束接口上的方法调用也会失败。

这两点合起来限制了云函数的实际用途：想写 `Map/Filter/Reduce`、泛型容器或带类型的 DTO 都会踩坑。

## What Changes

- **宿主 SDK 绑定**：新增 `simplebase/sdk` 宿主包，按「本次调用」注入（项目、数据库、权限、请求上下文全部由宿主绑定），脚本可直接调用 `sdk.Query/Execute/Exec/Doc/Get/Put/Object` 读写本项目数据。绑定 MUST 走与 HTTP 通道相同的 SQL 守卫与权限判定，MUST NOT 暴露 API Key 原文，MUST NOT 跨项目。
- **补齐泛型支持**：编译期启用 `ssa.InstantiateGenerics`，让每次实例化都产出具体类型；修正解释器对脚本自定义类型的反射方法查找路径，使泛型结构体的方法在含未导出字段时也能正确分派；`ValidateHTTPFuncs` 与保存校验提前拒绝真正不支持的类型，而不是留到运行期 panic。
- **扩展 testdata**：新增泛型、宿主 SDK、SQL 守卫拒绝、权限不足、并发与超时等场景样本，并把「双执行对照」的约定延伸到泛型用例。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `automation`：新增「云函数数据 SDK 绑定」与「泛型支持」两条要求，并改写「云函数标准库导入」中对新增绑定边界的描述，明确宿主数据绑定不是标准库导入、且必须按调用注入与鉴权。

## Impact

`gofunction`（`importer` 增加按 Program 的叠加注册表、`internal/interp` 的泛型与反射分派、`packages` 之外新增宿主绑定入口）、`internal/app` 的云函数装配（为每次调用构造绑定）、`internal/functionrun`（请求携带项目/权限信息）。不改 HTTP 路由与错误形状；不新增第三方依赖；`gofunction` 仍然不 import 根模块——绑定值由宿主进程注入，模块方向不变。
