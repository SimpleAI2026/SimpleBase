// 文件说明：race_off_test.go — 非竞态构建下的标记（与 race_on_test.go 配对）
//
// 用法
//
//	普通 go test 时 raceEnabled 为 false，分配数断言照常执行
//
// 主要符号
//
//	const raceEnabled = false

//go:build !race

package interp

const raceEnabled = false
