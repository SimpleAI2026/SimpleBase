// 文件说明：race_on_test.go — 竞态检测构建下的标记
//
// 用法
//
//	go test -race 时 raceEnabled 为 true；分配数断言在竞态构建下不成立
//	（race 插桩与 sync.Pool 的随机丢弃会改变分配计数），相关测试据此跳过
//
// 主要符号
//
//	const raceEnabled = true

//go:build race

package interp

const raceEnabled = true
