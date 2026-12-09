# 取证工具与输出

这些只读工具从开工时的 `.session_tmps/1a9bd673-3866-4a22-a16e-06c83a415f64/` 原样归档。

- `ultra.go`：顶层符号生产/测试/零引用分类、纯转发函数、同包单实现接口。
- `deadapi.go`：`internal` 导出符号的跨包 selector 引用辅助检查；漏算同包直接引用，必须结合 `ultra.go` 与 Grep 人工复核。
- `scan_ast.go`：生产函数长度、同包未引用函数和归一化函数体重复。
- `dupvol.py`：8 行归一化滑动窗口重复体量。
- `scan_blocks.py`：12 行窗口的跨文件重复位置。
- `scan_funcs.py`：轻量函数长度与近似重复辅助检查。
- `ultra.txt`、`deadapi.txt`、`scan.txt`、`scan2.txt`：开工基线输出，不代表当前代码。

在仓库根目录重放当前结果：

```bash
go run openspec/changes/simplify-backend-modules/evidence/forensics/ultra.go . internal gosandbox gocloudagent godatabase
python3 openspec/changes/simplify-backend-modules/evidence/forensics/dupvol.py internal
python3 openspec/changes/simplify-backend-modules/evidence/forensics/dupvol.py gosandbox
python3 openspec/changes/simplify-backend-modules/evidence/forensics/dupvol.py gocloudagent
python3 openspec/changes/simplify-backend-modules/evidence/forensics/dupvol.py godatabase
go run openspec/changes/simplify-backend-modules/evidence/forensics/scan_ast.go internal gosandbox gocloudagent godatabase
```

所有“零引用”结论都只是候选。删除前仍需查反射、字符串路由、接口动态满足、构建标签和架构门禁基线；嵌套模块公开导出不得据此直接删除。
