// 文件说明：doc_drift_test.go — 锁定 routes_v1.go 头部注释与真实挂载序列一致
//
// 用法
//
//	go test ./internal/api -run TestMountOrderDocMatchesCode
//
// 调用架构
//
//	[上游] 无（单元测试）
//	         │
//	         ▼
//	[本文件] internal/api/doc_drift_test.go
//	         │ 读取
//	         ▼
//	[下游] internal/api/routes_v1.go
//	[同包] routes_v1.go, router.go
//	[关键引用] mountV1Routes() ← routes_v1.go
//
// 主要符号
//
//	TestMountOrderDocMatchesCode(t *testing.T)

package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"strings"
	"testing"
)

// mountOrderDocRegexp 提取头部「按序调用」段落里的 mount*Routes 名称。
var mountOrderDocRegexp = regexp.MustCompile(`mount[A-Z]\w*Routes`)

func TestMountOrderDocMatchesCode(t *testing.T) {
	const srcPath = "routes_v1.go"
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}

	// 头部注释：取第一个 package 声明之前的块注释。
	comment := raw
	if idx := strings.Index(string(raw), "\npackage "); idx > 0 {
		comment = raw[:idx]
	}
	// 只取「按序调用」到「内再调」之间的有序段落，避免把「主要符号」清单算进来。
	section := string(comment)
	if start := strings.Index(section, "按序调用"); start >= 0 {
		section = section[start:]
	}
	if end := strings.Index(section, "内再调"); end >= 0 {
		section = section[:end]
	}
	var docMounts []string
	for _, name := range mountOrderDocRegexp.FindAllString(section, -1) {
		if name != "mountV1Routes" {
			docMounts = append(docMounts, name)
		}
	}
	docMounts = uniqueStrings(docMounts)
	if len(docMounts) == 0 {
		t.Fatalf("%s 头部缺少 mount*Routes 调用说明", srcPath)
	}

	// 代码真值：mountV1Routes 函数体内按出现顺序的挂载调用。
	file, err := parser.ParseFile(token.NewFileSet(), srcPath, raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	var codeMounts []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "mountV1Routes" {
			continue
		}
		for _, ident := range mountOrderDocRegexp.FindAllString(string(raw[fn.Pos()-1:fn.End()-1]), -1) {
			// 函数自身的声明名不算调用。
			if ident == "mountV1Routes" {
				continue
			}
			codeMounts = append(codeMounts, ident)
		}
	}
	codeMounts = uniqueStrings(codeMounts)
	if len(codeMounts) == 0 {
		t.Fatalf("mountV1Routes 函数体内未找到挂载调用")
	}

	if strings.Join(docMounts, ",") != strings.Join(codeMounts, ",") {
		t.Fatalf("routes_v1.go 头部挂载顺序与代码不一致：\n  文档: %v\n  代码: %v\n"+
			"调整 mountV1Routes 时同步更新头部注释（注册顺序影响路由匹配与 OpenAPI 输出顺序）。",
			docMounts, codeMounts)
	}
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
