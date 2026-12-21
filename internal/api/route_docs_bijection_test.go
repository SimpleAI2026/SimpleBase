// 文件说明：route_docs_bijection_test.go — INV-7 route_docs.json 与生产路由 AST 的静态双射
//
// 用法：go test ./internal/api -run TestRouteDocsStaticBijection
//
// 调用架构：本文件 → Echo 动态路由表 + internal/api 生产 Go AST + route_docs.json。
package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type routeASTKey struct {
	method string
	path   string
}

func TestRouteDocsStaticBijection(t *testing.T) {
	mounted := map[string]bool{}
	for _, key := range publicRouteKeys(t) {
		mounted[key] = true
	}
	evidence := routeASTEvidence(t)
	for key := range routeDocsData.Operations {
		if mounted[key] {
			continue
		}
		parts := strings.SplitN(key, " ", 2)
		if len(parts) != 2 || !routeASTHasPath(evidence, parts[0], parts[1]) {
			t.Errorf("陈旧 route_docs 键，无动态路由或生产 AST 注册证据: %s", key)
		}
	}
	if routeASTHasPath(evidence, "DELETE", "/v1/definitely-not-a-route") {
		t.Fatal("静态路由证据包含不存在的负例")
	}
	t.Logf("动态路由=%d，AST 注册点=%d，文档操作=%d", len(mounted), len(evidence), len(routeDocsData.Operations))
}

func routeASTEvidence(t *testing.T) map[routeASTKey]bool {
	t.Helper()
	out := map[routeASTKey]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" || (entry.Name() != "." && strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch selector.Sel.Name {
			case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
			default:
				return true
			}
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			path, err := strconv.Unquote(literal.Value)
			if err == nil {
				out[routeASTKey{method: selector.Sel.Name, path: path}] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 50 {
		t.Fatalf("生产 AST 路由样本异常: %d", len(out))
	}
	return out
}

func routeASTHasPath(evidence map[routeASTKey]bool, method, openAPIPath string) bool {
	path := strings.ReplaceAll(openAPIPath, "{", ":")
	path = strings.ReplaceAll(path, "}", "")
	for item := range evidence {
		if item.method != method {
			continue
		}
		if item.path == path || strings.HasSuffix(path, item.path) {
			return true
		}
	}
	return false
}
