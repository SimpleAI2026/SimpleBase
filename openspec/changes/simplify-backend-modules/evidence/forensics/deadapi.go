//go:build ignore

// 文件说明：只读分析工具，按 import 关系统计 internal 中被引用的导出符号与零引用包。
// 用法：go run deadapi.go <repo-root>
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type sym struct {
	pkg    string
	name   string
	kind   string
	file   string
	line   int
	lines  int
	method bool
}

var skipDirs = map[string]bool{"vendor": true, "node_modules": true, "testdata": true, ".git": true, ".session_tmps": true, "ui": true, "data": true}

func main() {
	root := os.Args[1]
	fset := token.NewFileSet()

	// 1. 收集所有 .go 文件的 import 别名与 selector 使用
	modulePath := "github.com/linkxzhou/SimpleBase"

	// 先解析所有文件，建立 dir -> import path
	dirPath := map[string]string{}
	var allFiles []struct {
		path string
		af   *ast.File
	}
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		af, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return nil
		}
		allFiles = append(allFiles, struct {
			path string
			af   *ast.File
		}{path, af})
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		dirPath[filepath.Dir(path)] = modulePath + "/" + filepath.ToSlash(rel)
		return nil
	})

	// 2. 建 import path -> 导出符号声明
	decls := map[string][]sym{} // importpath -> symbols
	for _, f := range allFiles {
		if strings.HasSuffix(f.path, "_test.go") {
			continue
		}
		dir := filepath.Dir(f.path)
		ip := dirPath[dir]
		if !strings.HasPrefix(ip, modulePath+"/internal") {
			continue
		}
		for _, decl := range f.af.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				s := sym{pkg: ip, name: d.Name.Name, kind: "func", file: f.path,
					line: fset.Position(d.Pos()).Line}
				if d.Body != nil {
					s.lines = fset.Position(d.End()).Line - s.line + 1
				}
				if d.Recv != nil {
					s.kind = "method"
					s.method = true
					s.name = recvType(d.Recv.List[0].Type) + "." + d.Name.Name
				}
				decls[ip] = append(decls[ip], s)
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch spec := sp.(type) {
					case *ast.TypeSpec:
						if spec.Name.IsExported() {
							decls[ip] = append(decls[ip], sym{pkg: ip, name: spec.Name.Name, kind: "type",
								file: f.path, line: fset.Position(spec.Pos()).Line})
						}
					case *ast.ValueSpec:
						for _, n := range spec.Names {
							if n.IsExported() {
								decls[ip] = append(decls[ip], sym{pkg: ip, name: n.Name, kind: strings.ToLower(d.Tok.String()),
									file: f.path, line: fset.Position(n.Pos()).Line})
							}
						}
					}
				}
			}
		}
	}

	// 3. 统计引用：谁的 import 别名指向 ip，就在该文件的 selector 里找
	impNames := map[string][]string{} // importpath -> 本地包名
	for _, f := range allFiles {
		for _, imp := range f.af.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			name := filepath.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || name == "." {
				continue
			}
			impNames[p] = append(impNames[p], name)
		}
	}

	nameSet := map[string]map[string]bool{}
	for p, names := range impNames {
		if nameSet[p] == nil {
			nameSet[p] = map[string]bool{}
		}
		for _, n := range names {
			nameSet[p][n] = true
		}
	}

	used := map[string]bool{} // importpath + "|" + symbol
	for _, f := range allFiles {
		local := map[string]string{} // alias -> importpath
		for _, imp := range f.af.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			name := filepath.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || name == "." {
				continue
			}
			local[name] = p
		}
		ast.Inspect(f.af, func(n ast.Node) bool {
			se, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := se.X.(*ast.Ident)
			if !ok {
				return true
			}
			if p, ok := local[id.Name]; ok {
				used[p+"|"+se.Sel.Name] = true
			}
			return true
		})
		// 方法：按 "Type.Method" 形式，任何 selector 的 Sel 名与类型名组合无法精确判断，退化处理
		ast.Inspect(f.af, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok {
				used["*|"+se.Sel.Name] = true
			}
			return true
		})
	}

	var dead []sym
	totalLines := 0
	for p, syms := range decls {
		for _, s := range syms {
			key := p + "|" + s.name
			if s.method {
				// 方法：只按名字判断（保守，避免误报）
				base := s.name[strings.LastIndex(s.name, ".")+1:]
				if used["*|"+base] {
					continue
				}
				dead = append(dead, s)
				continue
			}
			if used[key] {
				continue
			}
			dead = append(dead, s)
			totalLines += s.lines
		}
	}

	sort.Slice(dead, func(i, j int) bool {
		if dead[i].pkg != dead[j].pkg {
			return dead[i].pkg < dead[j].pkg
		}
		return dead[i].name < dead[j].name
	})

	fmt.Printf("=== internal 未被任何 selector 引用的导出符号（含方法，方法为保守判定）共 %d 个，函数体 ≈%d 行 ===\n", len(dead), totalLines)
	for _, s := range dead {
		rel := strings.TrimPrefix(s.file, root+"/")
		fmt.Printf("%-10s %s:%d %s\n", s.kind, rel, s.line, s.name)
	}
}

func recvType(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvType(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return recvType(t.X)
	}
	return "?"
}
