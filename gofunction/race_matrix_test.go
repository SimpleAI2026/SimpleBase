// 文件说明：race_matrix_test.go — 同源码并发共享编译产物的竞争矩阵（accelerate-gofunction-interpreter 任务 4.7）
//
// 用法
//
//	go test -race -count=3 -run TestConcurrentSharedCompiledArtifacts .
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API（RunJSONWithOptions）
//	         ▼
//	[本文件] gofunction/race_matrix_test.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host, gofunction/internal/interp（经门面）
//	[同包] sdk_binding_test.go（stubHost）
//
// 主要符号
//
//	TestConcurrentSharedCompiledArtifacts(t *testing.T)
//	raceMatrixSource
//	raceMatrixNative(n int) (acc, calls int)

package gofunction

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

// raceMatrixSource 同时覆盖寄存器热循环、叶子内联、闭包、递归、全局读写与宿主调用，
// 使缓存命中后各请求共享的编译产物（布局 / 步骤闭包 / 内联体 / 调用点绑定）都被并发读取。
const raceMatrixSource = `package main

import "simplebase/sdk"

var calls int
var hist []int
var scale = 3

func mix(a, b int) int { return (a*31 + b) ^ (a >> 3) }

func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func Handler(req struct{ N int }) map[string]interface{} {
	calls++
	hist = append(hist, req.N)
	bump := func(x int) int { calls += x; return calls }
	acc := 0
	for i := 0; i < req.N; i++ {
		acc = mix(acc, i)
		if i%7 == 0 {
			bump(1)
		}
	}
	rows, _ := sdk.Query("SELECT id", nil)
	return map[string]interface{}{
		"acc": acc, "fib": fib(10), "calls": calls,
		"hist": len(hist), "scale": scale, "who": rows[0]["id"],
	}
}

func Spin(req struct{}) int {
	n := 0
	for {
		n = mix(n, 1)
	}
}
`

// raceMatrixNative 是 Handler 的原生孪生实现：返回 acc 与最终 calls。
func raceMatrixNative(n int) (acc, calls int) {
	mix := func(a, b int) int { return (a*31 + b) ^ (a >> 3) }
	calls = 1
	for i := 0; i < n; i++ {
		acc = mix(acc, i)
		if i%7 == 0 {
			calls++
		}
	}
	return acc, calls
}

// TestConcurrentSharedCompiledArtifacts 多协程以同一源码、不同 Host 并发 RunJSON，
// 其间穿插被取消的死循环调用：每次结果必须与原生孪生一致、全局变量不跨请求泄漏、
// Host 不串项目，且取消不污染后续复用（-race 下无竞态）。
func TestConcurrentSharedCompiledArtifacts(t *testing.T) {
	const (
		workers = 12
		rounds  = 15
	)
	projects := []string{"proj-a", "proj-b", "proj-c"}
	hosts := make([]*stubHost, len(projects))
	for i, p := range projects {
		hosts[i] = newStubHost(p)
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			h := hosts[w%len(hosts)]
			for r := 0; r < rounds; r++ {
				// 每 4 轮插入一次取消调用，复用同一份编译产物。
				if r%4 == 3 {
					cctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
					start := time.Now()
					_, err := RunJSONWithOptions(cctx, "spin", "main", raceMatrixSource, "Spin", []byte(`{}`), Options{Host: h})
					cancel()
					if err == nil {
						t.Errorf("worker %d round %d: Spin returned nil error", w, r)
					}
					if d := time.Since(start); d > 5*time.Second {
						t.Errorf("worker %d round %d: cancel took %v", w, r, d)
					}
					continue
				}
				n := 40 + w*13 + r*5
				body := fmt.Sprintf(`{"N": %d}`, n)
				out, err := RunJSONWithOptions(context.Background(), "race", "main", raceMatrixSource, "Handler", []byte(body), Options{Host: h})
				if err != nil {
					t.Errorf("worker %d round %d: %v", w, r, err)
					continue
				}
				var got struct {
					Acc   int    `json:"acc"`
					Fib   int    `json:"fib"`
					Calls int    `json:"calls"`
					Hist  int    `json:"hist"`
					Scale int    `json:"scale"`
					Who   string `json:"who"`
				}
				if err := json.Unmarshal(out, &got); err != nil {
					t.Errorf("worker %d round %d: unmarshal %s: %v", w, r, out, err)
					continue
				}
				wantAcc, wantCalls := raceMatrixNative(n)
				if got.Acc != wantAcc || got.Calls != wantCalls || got.Fib != 55 || got.Hist != 1 || got.Scale != 3 {
					t.Errorf("worker %d round %d (n=%d): got %+v, want acc=%d calls=%d fib=55 hist=1 scale=3",
						w, r, n, got, wantAcc, wantCalls)
				}
				if want := "row-" + h.project; got.Who != want {
					t.Errorf("worker %d round %d: who=%q want %q（Host 串项目）", w, r, got.Who, want)
				}
			}
		}(w)
	}
	wg.Wait()

	// 取消后复用：并发风暴结束后同一源码仍然产出正确结果。
	out, err := RunJSONWithOptions(context.Background(), "after", "main", raceMatrixSource, "Handler", []byte(`{"N": 100}`), Options{Host: hosts[0]})
	if err != nil {
		t.Fatalf("reuse after storm: %v", err)
	}
	var got struct {
		Acc   int `json:"acc"`
		Calls int `json:"calls"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal %s: %v", out, err)
	}
	wantAcc, wantCalls := raceMatrixNative(100)
	if got.Acc != wantAcc || got.Calls != wantCalls {
		t.Fatalf("reuse after storm: got %+v, want acc=%d calls=%d", got, wantAcc, wantCalls)
	}
}
