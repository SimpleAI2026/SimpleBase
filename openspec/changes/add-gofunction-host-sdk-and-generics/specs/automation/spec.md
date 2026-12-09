# Spec Delta

## ADDED Requirements

### Requirement: 云函数数据 SDK 绑定

云函数 SHALL 可通过宿主提供的 `simplebase/sdk` 访问**本次调用所属项目**的数据：SQL 查询与执行、KV 读写、对象存储读写。绑定 MUST 按调用注入，MUST NOT 在同一进程的两次调用之间共享，也 MUST NOT 让脚本指定其他项目。绑定执行 MUST 复用 HTTP 通道相同的 SQL 守卫、数据库租约与权限判定：只读主体调用写入口 MUST 返回权限错误而不是降级执行；经绑定提交的 SQL MUST 与 HTTP 通道一样拒绝多语句与 NUL 字节。

绑定 MUST NOT 向脚本暴露 API Key、JWT 或其他密钥原文；脚本可 `print` 到的任何值都不得包含密钥。定时任务与事件触发器执行时 SHALL 以各自系统主体（`system:cron`、`system:trigger`）按现有规则取得项目内权限。绑定不可用（宿主未注入）时，调用相关函数 MUST 返回明确的「绑定不可用」错误，而不是空值成功。

#### Scenario: 云函数内查询本项目数据
- **WHEN** 函数调用 `sdk.Query("SELECT id FROM tasks WHERE done = ?", false)`
- **THEN** 返回本项目该数据库的行数据，行为与同参数调用 HTTP 查询接口一致

#### Scenario: 越权写入
- **WHEN** 以只读权限调用的函数执行 `sdk.Exec` 写入语句
- **THEN** 返回权限错误，语句不执行，数据不变

#### Scenario: 多语句注入
- **WHEN** 函数把 `SELECT 1; DROP TABLE tasks` 传给 `sdk.Query`
- **THEN** 绑定拒绝该语句并返回可定位错误，第二条语句不执行

#### Scenario: 跨项目访问
- **WHEN** 函数尝试通过绑定访问非本次调用所属项目的数据
- **THEN** 请求被拒绝，绑定不提供指定其他项目的能力

#### Scenario: 绑定未注入
- **WHEN** 宿主以未提供数据绑定的方式执行函数，而函数调用了 `sdk.Query`
- **THEN** 返回「数据绑定不可用」错误，不返回空结果冒充成功

#### Scenario: 缓存命中不串项目
- **WHEN** 同一份源码先后在项目 A 与项目 B 中被调用
- **THEN** 两次调用各自只能看到自己项目的数据，第二次不继承第一次的绑定

### Requirement: 云函数泛型支持

云函数源码 SHALL 支持 Go 泛型：泛型函数、泛型结构体与泛型方法，包含类型约束（含 `~T` 形式与接口约束）与同一泛型的多组类型实参。使用泛型的导出函数 MUST 与等价非泛型函数产生相同结果。保存或校验时，对无法在解释器中执行的类型 MUST 在编译阶段返回可定位错误，MUST NOT 延迟到运行期以 panic 形式失败。

#### Scenario: 约束方法调用
- **WHEN** 函数以接口约束 `T Stringer` 定义并在实例化后调用 `v.String()`
- **THEN** 调用成功并返回该方法的实际结果

#### Scenario: 同一泛型多组实参
- **WHEN** 同一函数在同一脚本中以 `int` 与 `string` 各实例化一次
- **THEN** 两次调用分别返回对应类型的结果，互不覆盖，也不因类型不同而 panic

#### Scenario: 近似类型约束
- **WHEN** 泛型函数以 `interface{ ~int | ~float64 }` 为约束并对 `[]int` 求和
- **THEN** 返回正确的和，不返回零值或空值

#### Scenario: 保存不受支持的泛型形态
- **WHEN** 导出函数的参数或返回值是未实例化的泛型命名类型
- **THEN** 保存或校验失败并提示需要实例化，而不是保存成功后在运行期失败

## MODIFIED Requirements

### Requirement: 云函数标准库导入

云函数 SHALL 支持导入常用的 Go 标准库子集，用于内存缓冲、文本处理、排序、编码、URL 解析、压缩、摘要、随机数和上下文管理。数据格式 SHALL 支持以字节或流处理 JSON、XML、CSV 与常用文本编码、二进制编码及内存归档。标准库以文档列出的符号为准，不开放任意标准库导入；新增绑定 MUST NOT 引入直接访问宿主文件系统、环境、进程或网络连接的 API。

数据 SDK（`simplebase/sdk`）MUST NOT 计为「标准库导入」：它是宿主按调用注入的项目内数据通道，受本项目权限与 SQL 守卫约束，不提供文件系统、进程或任意网络访问能力，也不暴露密钥。文档 MUST 分别说明「可导入的标准库子集」与「可用的数据 SDK 方法及其权限含义」。

#### Scenario: 在云函数中使用新增标准库
- **WHEN** 脚本导入受支持的标准库符号，例如 `encoding/csv` 的 `NewReader` 或 `net/url` 的 `Parse`
- **THEN** 脚本可编译并用这些符号处理请求数据，无需额外注册

#### Scenario: 在内存中处理数据格式
- **WHEN** 脚本遍历 JSON 或 XML token，解析 CSV 错误，或将内存中的数据写入并读出 ZIP 或 TAR
- **THEN** 脚本可使用标准库接口完成处理，无需访问宿主文件

#### Scenario: 请求未公开的宿主能力
- **WHEN** 脚本引用未公开的宿主文件或进程 API（例如 `os.Open` 或 `os/exec.Command`），或尝试经数据 SDK 访问文件系统与任意网络
- **THEN** 云函数拒绝该符号或调用，不执行宿主操作

#### Scenario: 区分标准库与数据 SDK
- **WHEN** 用户查阅云函数能力文档
- **THEN** 文档分别列出可导入的标准库符号、数据 SDK 方法、各自所需的项目权限，以及两者都不提供的能力
