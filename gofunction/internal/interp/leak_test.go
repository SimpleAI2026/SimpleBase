// 文件说明：leak_test.go — 编译产物不被进程级全局表持有的回归测试
//
// 用法
//
//	TestBuildProgramDoesNotRetainPrograms：反复 BuildProgram + Run，GC 后堆增长必须有界
//
// 调用架构
//
//	[本文件] leak_test.go → BuildProgram / Program.Run（同包）
//
// 主要符号
//
//	TestBuildProgramDoesNotRetainPrograms(t *testing.T)

package interp

import (
	"runtime"
	"testing"
)

// 背景：旧实现用进程级 programRegistry（*ssa.Package → *Program，只增不删）
// 反查布局，导致每次 BuildProgram 的 SSA / Program 永久驻留（实测约 27 KB/次）。
// compileEnv 把解析上下文显式传入编译期后该表已删除；本测试守住「构建后丢弃」
// 的程序可被回收。阈值取旧泄漏量（2000 次 ≈ 54 MB）的约七分之一，留足噪声余量。
func TestBuildProgramDoesNotRetainPrograms(t *testing.T) {
	const src = `package main
func F(n int) int { s := 0; for i := 0; i < n; i++ { s += i }; return s }
`
	heap := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	build := func(n int) {
		for i := 0; i < n; i++ {
			p, err := BuildProgram("leak", "leak.go", src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Run("leak", "F", 10); err != nil {
				t.Fatal(err)
			}
		}
	}
	build(200) // 预热：触发一次性初始化（类型缓存、sync.Pool 等）
	before := heap()
	build(2000)
	growth := heap() - before
	const limit = 8 << 20
	if growth > limit {
		t.Fatalf("2000 次 BuildProgram 后堆增长 %.1f MB，超过 %d MB：编译产物疑似被全局表持有",
			float64(growth)/(1<<20), limit>>20)
	}
}
