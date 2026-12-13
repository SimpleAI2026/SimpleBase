// 文件说明：cli_entry.go — 模块根包的命令行门面（只转发，不含逻辑）
//
// 用法
//
//	code := gocloudagent.RunCLI(os.Environ(), os.Args[1:], os.Stdout, os.Stderr)
//	gocloudagent.SetCLIVersion(version)
//
// 调用架构
//
//	[上游] gocloudagent/cmd
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli_entry.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cli
//	[关键引用] cli.RunCommand ← cli/command.go
//
// 主要符号
//
//	func RunCLI(env []string, args []string, stdout, stderr *os.File) int
//	func SetCLIVersion(v string)
//
// 为什么需要这层薄门面：CLI 的实现拆在子包里，但 cmd 只应该认识 gocloudagent
// 这一个包——否则「入口依赖哪个子包」就成了实现细节，将来子包重组会牵动 cmd。

package gocloudagent

import (
	"os"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cli"
)

// RunCLI 执行 gocloudagent 命令行，返回进程退出码。
func RunCLI(env []string, args []string, stdout, stderr *os.File) int {
	return cli.RunCommand(env, args, stdout, stderr)
}

// SetCLIVersion 注入版本号（由 cmd 通过 -ldflags 提供）。
func SetCLIVersion(v string) { cli.SetVersion(v) }
