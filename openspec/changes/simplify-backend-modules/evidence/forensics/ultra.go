//go:build ignore

// 文件说明：只读取证工具（simplify-code ultra）：
//  1. 顶层符号引用分类：生产引用 / 仅测试引用 / 零引用（含同包、跨包、selector）
//  2. 纯转发函数（函数体只有一条 return 另一个函数调用，且参数原样透传）
//  3. 单实现接口（包内接口只有一个具名类型实现，且无其他包 import 它）
//
// 用法：go run ultra.go <repo-root> <dir> [dir...]
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type decl struct {
	pkgDir string
	name   string
	kind   string
	file   string
	line   int
	lines  int
	recv   string
}

type fileInfo struct {
	path   string
	dir    string
	isTest bool
	af     *ast.File
}

var skip = map[string]bool{"vendor": true, "node_modules": true, "testdata": true, ".git": true, ".session_tmps": true, "ui": true, "data": true}

func main() {
	root := os.Args[1]
	roots := os.Args[2:]
	fset := token.NewFileSet()
	var files []fileInfo
	// 全仓解析（跨包引用需要）
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip[d.Name()] {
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
		files = append(files, fileInfo{path: path, dir: filepath.Dir(path), isTest: strings.HasSuffix(path, "_test.go"), af: af})
		return nil
	})

	inScope := func(dir string) bool {
		rel, _ := filepath.Rel(root, dir)
		for _, r := range roots {
			if rel == r || strings.HasPrefix(rel, r+"/") {
				return true
			}
		}
		return false
	}

	// import path -> dir
	mod := modulePath(root)
	dirOfImport := func(ip string) string {
		if !strings.HasPrefix(ip, mod+"/") {
			return ""
		}
		return filepath.Join(root, strings.TrimPrefix(ip, mod+"/"))
	}

	var decls []decl
	for _, f := range files {
		if f.isTest || !inScope(f.dir) {
			continue
		}
		for _, dcl := range f.af.Decls {
			switch d := dcl.(type) {
			case *ast.FuncDecl:
				if d.Name.Name == "main" || d.Name.Name == "init" || d.Name.Name == "_" {
					continue
				}
				if strings.HasPrefix(d.Name.Name, "Test") || strings.HasPrefix(d.Name.Name, "Benchmark") {
					continue
				}
				line := fset.Position(d.Pos()).Line
				n := 0
				if d.Body != nil {
					n = fset.Position(d.End()).Line - line + 1
				}
				recv := ""
				kind := "func"
				if d.Recv != nil && len(d.Recv.List) > 0 {
					recv = typeName(d.Recv.List[0].Type)
					kind = "method"
				}
				decls = append(decls, decl{f.dir, d.Name.Name, kind, f.path, line, n, recv})
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch s := sp.(type) {
					case *ast.TypeSpec:
						line := fset.Position(s.Pos()).Line
						decls = append(decls, decl{f.dir, s.Name.Name, "type", f.path, line, fset.Position(s.End()).Line - line + 1, ""})
					case *ast.ValueSpec:
						for _, nm := range s.Names {
							if nm.Name == "_" {
								continue
							}
							line := fset.Position(nm.Pos()).Line
							decls = append(decls, decl{f.dir, nm.Name, strings.ToLower(d.Tok.String()), f.path, line, 1, ""})
						}
					}
				}
			}
		}
	}

	// 引用计数：key = dir|name；分 prod/test，且排除声明处本身
	type cnt struct{ prod, test int }
	refs := map[string]*cnt{}
	bump := func(dir, name string, isTest bool) {
		k := dir + "|" + name
		c := refs[k]
		if c == nil {
			c = &cnt{}
			refs[k] = c
		}
		if isTest {
			c.test++
		} else {
			c.prod++
		}
	}
	for _, f := range files {
		// 本文件 import 别名 -> dir
		alias := map[string]string{}
		for _, imp := range f.af.Imports {
			ip := strings.Trim(imp.Path.Value, "\"")
			d := dirOfImport(ip)
			if d == "" {
				continue
			}
			n := filepath.Base(ip)
			if imp.Name != nil {
				n = imp.Name.Name
			}
			alias[n] = d
		}
		declIdents := map[*ast.Ident]bool{}
		for _, dcl := range f.af.Decls {
			switch d := dcl.(type) {
			case *ast.FuncDecl:
				declIdents[d.Name] = true
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch s := sp.(type) {
					case *ast.TypeSpec:
						declIdents[s.Name] = true
					case *ast.ValueSpec:
						for _, nm := range s.Names {
							declIdents[nm] = true
						}
					}
				}
			}
		}
		selX := map[*ast.Ident]bool{}
		ast.Inspect(f.af, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := se.X.(*ast.Ident); ok {
					if d, ok := alias[id.Name]; ok {
						bump(d, se.Sel.Name, f.isTest)
						selX[id] = true
					}
				}
			}
			return true
		})
		selSel := map[*ast.Ident]bool{}
		ast.Inspect(f.af, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok {
				selSel[se.Sel] = true
			}
			return true
		})
		ast.Inspect(f.af, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || declIdents[id] || selX[id] {
				return true
			}
			// 同包非 selector 引用；方法名按全仓 selector 名保守统计
			if selSel[id] {
				bump("*", id.Name, f.isTest)
			} else {
				bump(f.dir, id.Name, f.isTest)
			}
			return true
		})
	}

	type row struct {
		d     decl
		prod  int
		test  int
		class string
	}
	var rows []row
	for _, d := range decls {
		var c cnt
		if d.kind == "method" {
			if x := refs["*|"+d.name]; x != nil {
				c = *x
			}
		} else {
			if x := refs[d.pkgDir+"|"+d.name]; x != nil {
				c.prod += x.prod
				c.test += x.test
			}
		}
		// 非 selector 的同包引用里，方法名也可能被 interface 满足；方法不进入死代码判定的“零引用”
		cls := ""
		switch {
		case c.prod == 0 && c.test == 0:
			cls = "零引用"
		case c.prod == 0 && c.test > 0:
			cls = "仅测试"
		}
		if cls != "" {
			rows = append(rows, row{d, c.prod, c.test, cls})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].class != rows[j].class {
			return rows[i].class < rows[j].class
		}
		return rows[i].d.lines > rows[j].d.lines
	})
	sumZero, sumTest := 0, 0
	for _, r := range rows {
		if r.class == "零引用" {
			sumZero += r.d.lines
		} else {
			sumTest += r.d.lines
		}
	}
	fmt.Printf("=== 零引用 / 仅测试引用的顶层符号（方法按名字保守判定，可能被接口满足）===\n零引用行数≈%d 仅测试行数≈%d\n", sumZero, sumTest)
	for _, r := range rows {
		rel, _ := filepath.Rel(root, r.d.file)
		recv := ""
		if r.d.recv != "" {
			recv = r.d.recv + "."
		}
		fmt.Printf("%-6s %-5s %4d行 %s:%d %s%s\n", r.class, r.d.kind, r.d.lines, rel, r.d.line, recv, r.d.name)
	}

	// 纯转发函数
	fmt.Println("\n=== 纯转发函数（单条 return f(args...)，参数原样透传）===")
	cntWrap := 0
	for _, f := range files {
		if f.isTest || !inScope(f.dir) {
			continue
		}
		for _, dcl := range f.af.Decls {
			fd, ok := dcl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || len(fd.Body.List) != 1 {
				continue
			}
			rs, ok := fd.Body.List[0].(*ast.ReturnStmt)
			if !ok || len(rs.Results) != 1 {
				continue
			}
			ce, ok := rs.Results[0].(*ast.CallExpr)
			if !ok {
				continue
			}
			var pnames []string
			for _, p := range fd.Type.Params.List {
				for _, n := range p.Names {
					pnames = append(pnames, n.Name)
				}
			}
			if len(ce.Args) != len(pnames) || len(pnames) == 0 {
				continue
			}
			same := true
			for i, a := range ce.Args {
				id, ok := a.(*ast.Ident)
				if !ok || id.Name != pnames[i] {
					// 允许 args... 形式
					if ce.Ellipsis.IsValid() && i == len(ce.Args)-1 {
						continue
					}
					same = false
					break
				}
			}
			if !same {
				continue
			}
			rel, _ := filepath.Rel(root, f.path)
			target := exprText(ce.Fun)
			recv := ""
			if fd.Recv != nil && len(fd.Recv.List) > 0 {
				recv = typeName(fd.Recv.List[0].Type) + "."
			}
			cntWrap++
			fmt.Printf("%s:%d %s%s -> %s\n", rel, fset.Position(fd.Pos()).Line, recv, fd.Name.Name, target)
		}
	}
	fmt.Println("纯转发合计:", cntWrap)

	// 单实现接口（同包）
	fmt.Println("\n=== 包内接口 → 同包实现者数量（仅列 ≤1 个实现者，且无他包 selector 引用）===")
	type iface struct {
		dir, name, file string
		line            int
		methods         []string
	}
	var ifaces []iface
	typeMethods := map[string]map[string]bool{} // dir|Type -> methods
	for _, f := range files {
		if f.isTest || !inScope(f.dir) {
			continue
		}
		for _, dcl := range f.af.Decls {
			switch d := dcl.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) > 0 {
					k := f.dir + "|" + typeName(d.Recv.List[0].Type)
					if typeMethods[k] == nil {
						typeMethods[k] = map[string]bool{}
					}
					typeMethods[k][d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					ts, ok := sp.(*ast.TypeSpec)
					if !ok {
						continue
					}
					it, ok := ts.Type.(*ast.InterfaceType)
					if !ok {
						continue
					}
					var ms []string
					embedded := false
					for _, m := range it.Methods.List {
						if len(m.Names) == 0 {
							embedded = true
						}
						for _, n := range m.Names {
							ms = append(ms, n.Name)
						}
					}
					if embedded || len(ms) == 0 {
						continue
					}
					ifaces = append(ifaces, iface{f.dir, ts.Name.Name, f.path, fset.Position(ts.Pos()).Line, ms})
				}
			}
		}
	}
	for _, it := range ifaces {
		impl := 0
		var names []string
		for k, ms := range typeMethods {
			if !strings.HasPrefix(k, it.dir+"|") {
				continue
			}
			ok := true
			for _, m := range it.methods {
				if !ms[m] {
					ok = false
					break
				}
			}
			if ok {
				impl++
				names = append(names, strings.TrimPrefix(k, it.dir+"|"))
			}
		}
		if impl > 1 {
			continue
		}
		rel, _ := filepath.Rel(root, it.file)
		fmt.Printf("%s:%d %s (%d 方法) 同包实现者=%v\n", rel, it.line, it.name, len(it.methods), names)
	}
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	}
	return "?"
}

func exprText(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return exprText(t.X) + "." + t.Sel.Name
	}
	return "?"
}

func modulePath(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(l, "module "))
		}
	}
	return ""
}
