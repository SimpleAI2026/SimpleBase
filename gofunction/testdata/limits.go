// 文件说明：limits.go — gofunction/testdata 中执行限制场景的脚本级用例
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestTestdataScripts/limits'
//
// 调用架构
//
//	[上游] 仅测试引用：gofunction/internal/interp
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/testdata/limits.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] sdk.go, sqlguard.go
//
// 主要符号
//
//	func TimeoutLoop(req map[string]any) interface{}
//	func PrintFlood(req map[string]any) interface{}

//go:build ignore

package main

// TimeoutLoop 无限循环：用于验证执行超时会在块边界中断（GF-RUN-01）。
// 不用 time.Sleep——包级 for 循环在块边界检查 context，已能验证停靠。
func TimeoutLoop(req map[string]any) interface{} {
	n := 0
	for {
		n++
	}
}

// PrintFlood 持续 print：用于验证输出缓冲上限（GF-RUN-03）。
func PrintFlood(req map[string]any) interface{} {
	for i := 0; i < 200000; i++ {
		println("flood", i)
	}
	return "done"
}

// ConcurrencySlot 是并发槽位场景的脚本入口；槽位门禁由 functionrun.Runner 执行。
func ConcurrencySlot(req map[string]any) interface{} {
	return "slot"
}
