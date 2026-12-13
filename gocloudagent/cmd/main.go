// 文件说明：main.go — Command gocloudagent：本地编码助手命令行（执行内核为 codex-acp）
//
// 用法
//
//	gocloudagent                      进入交互式 REPL
//	gocloudagent -p "帮我看看这个仓库" 跑一轮 headless
//
// 调用架构
//
//	[上游] （无，本包为入口）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cmd/main.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent
//	[关键引用] gocloudagent.RunCLI ← cli_entry.go
//
// 主要符号
//
//	var version
//	func main()

package main

import (
	"os"

	"github.com/linkxzhou/SimpleBase/gocloudagent"
)

// version 由 build.sh 通过 -ldflags -X 注入。
var version = "dev"

func main() {
	gocloudagent.SetCLIVersion(version)
	os.Exit(gocloudagent.RunCLI(os.Environ(), os.Args[1:], os.Stdout, os.Stderr))
}
