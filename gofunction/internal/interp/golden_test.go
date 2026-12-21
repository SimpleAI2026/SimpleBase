// 文件说明：golden_test.go — 旧引擎金标对拍（accelerate-gofunction-interpreter 任务 7.1）
//
// 用法
//
//	go test ./internal/interp -run TestGolden -v                       // 比对当前引擎与金标
//	GF_GOLDEN_UPDATE=1 go test ./internal/interp -run TestGolden       // 重新生成金标（须在「旧引擎」源码树上执行）
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 7.1：在删除旧路径之前，用改造前的引擎（git HEAD 的 gofunction）
//	         │ 跑同一批脚本，把「运行结果 / 错误文案 / print 输出」固化成金标
//	         ▼
//	[本文件] gofunction/internal/interp/golden_test.go
//	         │ 只用 BuildProgram / Program.RunWithContext / Context.Output，这三个 API 在新旧两棵树上都存在，
//	         │ 因此同一个文件可以先在旧树生成金标，再在新树比对
//	         ▼
//	[数据] gofunction/internal/interp/testdata/golden/golden.json（键 = 用例名）
//
// 金标与原生对拍（diff_*_test.go）互补：原生对拍保证「值」正确，金标保证「错误文案、print 输出、
// fmt 格式化脚本值的结果、编译期报错」这些原生孪生无法表达的外部可见行为不被改动。
// 新旧引擎有意不同的用例登记在 goldenDeviations，必须写明原因与新引擎的期望记录，
// 不允许用「放宽比较」的方式掩盖差异。
//
// 主要符号
//
//	type goldenCase / goldenRecord
//	goldenCases() []goldenCase
//	goldenDeviations map[string]goldenDeviation
//	runGolden(c goldenCase) goldenRecord
//	TestGolden(t *testing.T)

package interp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type goldenCase struct {
	name string
	src  string
	args []any
}

// goldenRecord 一次执行的外部可见结果。
type goldenRecord struct {
	Build  string `json:"build,omitempty"`  // 编译期错误（非空时不再执行）
	Result string `json:"result,omitempty"` // 返回值：类型 + 值
	Err    string `json:"err,omitempty"`    // 运行期错误文案
	Output string `json:"output,omitempty"` // print / println 输出
}

// goldenDeviation 新引擎有意与旧引擎不同的用例。
type goldenDeviation struct {
	reason string
	want   goldenRecord
}

const goldenFile = "testdata/golden/golden.json"

func runGolden(c goldenCase) goldenRecord {
	var rec goldenRecord
	p, err := BuildProgram("golden", "main.go", c.src)
	if err != nil {
		rec.Build = err.Error()
		return rec
	}
	res, ctx, err := p.RunWithContext("golden", "F", c.args...)
	if ctx != nil {
		rec.Output = ctx.Output()
	}
	if err != nil {
		rec.Err = err.Error()
		return rec
	}
	rec.Result = fmt.Sprintf("%T %v", res, res)
	return rec
}

func TestGolden(t *testing.T) {
	cases := goldenCases()
	got := make(map[string]goldenRecord, len(cases))
	for _, c := range cases {
		if _, dup := got[c.name]; dup {
			t.Fatalf("重复的用例名 %s", c.name)
		}
		got[c.name] = runGolden(c)
	}

	if os.Getenv("GF_GOLDEN_UPDATE") != "" {
		if err := os.MkdirAll(filepath.Dir(goldenFile), 0o755); err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenFile, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("已写入 %d 条金标 → %s", len(got), goldenFile)
		return
	}

	raw, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatalf("读取金标失败（需先在旧引擎树上 GF_GOLDEN_UPDATE=1 生成）: %v", err)
	}
	var want map[string]goldenRecord
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(got))
	for n := range got {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		t.Run(n, func(t *testing.T) {
			exp, ok := want[n]
			if !ok {
				t.Fatalf("金标缺少用例 %s", n)
			}
			if dev, isDev := goldenDeviations[n]; isDev {
				if got[n] != dev.want {
					t.Errorf("偏差用例（%s）新引擎记录不符\n 期望 %+v\n 实际 %+v", dev.reason, dev.want, got[n])
				}
				if got[n] == exp {
					t.Errorf("用例已与旧引擎一致，应从 goldenDeviations 移除（原因：%s）", dev.reason)
				}
				return
			}
			if got[n] != exp {
				t.Errorf("与旧引擎金标不一致\n 金标 %+v\n 当前 %+v", exp, got[n])
			}
		})
	}
	for n := range want {
		if _, ok := got[n]; !ok {
			t.Errorf("金标里的用例 %s 不在当前用例表中", n)
		}
	}
	for n := range goldenDeviations {
		if _, ok := got[n]; !ok {
			t.Errorf("goldenDeviations 里的用例 %s 不在当前用例表中", n)
		}
	}
}

// src 把函数体包装成 package main 源码，便于紧凑书写用例。
func gsrc(body string) string {
	return "package main\n" + strings.TrimSpace(body) + "\n"
}
