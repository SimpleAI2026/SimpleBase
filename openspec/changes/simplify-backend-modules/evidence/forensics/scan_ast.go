//go:build ignore

// 文件说明：只读代码度量工具（v2），排除测试文件，统计函数长度、未引用私有符号、跨包同名与近似重复。
// 用法：go run scan_ast.go <dir> [dir...]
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

type fn struct {
	pkg    string
	file   string
	name   string
	recv   string
	start  int
	end    int
	lines  int
	export bool
	body   string
	cases  int
}

var skipDirs = map[string]bool{"vendor": true, "node_modules": true, "testdata": true, ".git": true, ".session_tmps": true}

func main() {
	roots := os.Args[1:]
	fset := token.NewFileSet()
	var all []fn
	pkgFiles := map[string][]*ast.File{}
	pkgNames := map[string]map[string]bool{} // pkgdir -> 标识符 -> 是否在声明位置被引用

	for _, root := range roots {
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
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			af, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				fmt.Fprintf(os.Stderr, "parse %s: %v\n", path, perr)
				return nil
			}
			dir := filepath.Dir(path)
			pkgFiles[dir] = append(pkgFiles[dir], af)
			if pkgNames[dir] == nil {
				pkgNames[dir] = map[string]bool{}
			}
			for _, decl := range af.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				recv := ""
				if fd.Recv != nil && len(fd.Recv.List) > 0 {
					recv = typeStr(fd.Recv.List[0].Type) + "."
				}
				start := fset.Position(fd.Pos()).Line
				end := fset.Position(fd.End()).Line
				all = append(all, fn{
					pkg: dir, file: path, name: fd.Name.Name, recv: recv,
					start: start, end: end, lines: end - start + 1,
					export: fd.Name.IsExported(),
					body:   normBody(fd.Body), cases: countCases(fd.Body),
				})
			}
			return nil
		})
	}

	// 引用统计：名字出现在“非声明位置”即算被引用
	refs := map[string]map[string]int{}
	for dir, files := range pkgFiles {
		if refs[dir] == nil {
			refs[dir] = map[string]int{}
		}
		for _, af := range files {
			declNodes := map[*ast.Ident]bool{}
			ast.Inspect(af, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.FuncDecl:
					if x.Recv == nil {
						declNodes[x.Name] = true
					}
				case *ast.Field:
					for _, nm := range x.Names {
						declNodes[nm] = true
					}
				case *ast.ValueSpec:
					for _, nm := range x.Names {
						declNodes[nm] = true
					}
				case *ast.AssignStmt:
					for _, e := range x.Lhs {
						if id, ok := e.(*ast.Ident); ok {
							declNodes[id] = true
						}
					}
				}
				return true
			})
			ast.Inspect(af, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && !declNodes[id] {
					refs[dir][id.Name]++
				}
				return true
			})
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].lines > all[j].lines })
	fmt.Println("=== 生产代码函数长度 >=100 行 ===")
	for _, f := range all {
		if f.lines < 100 {
			break
		}
		fmt.Printf("%4d  %s:%d  %s%s  switch/case=%d\n", f.lines, f.file, f.start, f.recv, f.name, f.cases)
	}

	fmt.Println("\n=== 未引用私有顶层函数（同包无引用）===")
	for _, f := range all {
		if f.export || f.recv != "" || f.name == "main" || f.name == "init" {
			continue
		}
		if refs[f.pkg][f.name] == 0 {
			fmt.Printf("%s:%d %s (%d 行)\n", f.file, f.start, f.name, f.lines)
		}
	}

	fmt.Println("\n=== 未引用导出符号（internal 内可考虑收窄；嵌套模块慎用）===")
	seen := map[string]bool{}
	for _, f := range all {
		if !f.export || seen[f.pkg+"."+f.name] {
			continue
		}
		seen[f.pkg+"."+f.name] = true
		if refs[f.pkg][f.name] == 0 {
			fmt.Printf("%s:%d %s%s (%d 行)\n", f.file, f.start, f.recv, f.name, f.lines)
		}
	}

	fmt.Println("\n=== 跨包同名私有函数 (>=4 包) ===")
	byname := map[string]map[string][]string{}
	for _, f := range all {
		if f.export {
			continue
		}
		if byname[f.name] == nil {
			byname[f.name] = map[string][]string{}
		}
		byname[f.name][f.pkg] = append(byname[f.name][f.pkg], fmt.Sprintf("%s:%d", f.file, f.start))
	}
	type pair struct {
		name string
		pkgs int
	}
	var pairs []pair
	for k, v := range byname {
		if len(v) >= 4 {
			pairs = append(pairs, pair{k, len(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].pkgs > pairs[j].pkgs })
	for _, p := range pairs {
		var locs []string
		for pkg, ls := range byname[p.name] {
			locs = append(locs, pkg+"("+strings.Join(ls, ",")+")")
		}
		sort.Strings(locs)
		fmt.Printf("%s: %d 包 -> %s\n", p.name, p.pkgs, strings.Join(locs, " "))
	}

	fmt.Println("\n=== 函数体近似重复 (归一化后 >=30 行, 跨文件) ===")
	seen2 := map[string][]fn{}
	for _, f := range all {
		if f.lines < 30 || len(f.body) < 40 {
			continue
		}
		seen2[f.body] = append(seen2[f.body], f)
	}
	var dup [][]fn
	for _, fs := range seen2 {
		if len(fs) < 2 {
			continue
		}
		uniq := map[string]bool{}
		for _, f := range fs {
			uniq[f.file] = true
		}
		if len(uniq) > 1 {
			dup = append(dup, fs)
		}
	}
	sort.Slice(dup, func(i, j int) bool { return dup[i][0].lines > dup[j][0].lines })
	for i, d := range dup {
		if i >= 20 {
			break
		}
		var locs []string
		for _, f := range d {
			locs = append(locs, fmt.Sprintf("%s:%d %s%s(%d行)", f.file, f.start, f.recv, f.name, f.lines))
		}
		fmt.Printf("- %s\n", strings.Join(locs, " == "))
	}
}

func typeStr(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return "*" + typeStr(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return typeStr(t.X)
	}
	return "?"
}

func countCases(b *ast.BlockStmt) int {
	n := 0
	ast.Inspect(b, func(x ast.Node) bool {
		if cc, ok := x.(*ast.CaseClause); ok && cc.List != nil {
			n++
		}
		return true
	})
	return n
}

func normBody(b *ast.BlockStmt) string {
	var sb strings.Builder
	ast.Inspect(b, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if token.IsExported(x.Name) {
				sb.WriteString("E")
			} else {
				sb.WriteString("i")
			}
		case *ast.BasicLit:
			sb.WriteString("L")
		case *ast.ReturnStmt:
			sb.WriteString("ret;")
		case *ast.IfStmt:
			sb.WriteString("if;")
		case *ast.ForStmt, *ast.RangeStmt:
			sb.WriteString("for;")
		case *ast.AssignStmt:
			sb.WriteString("=;")
		case *ast.BinaryExpr:
			sb.WriteString("b;")
		case *ast.SelectorExpr:
			sb.WriteString(".")
		case *ast.SwitchStmt, *ast.TypeSwitchStmt:
			sb.WriteString("switch;")
		case *ast.GoStmt:
			sb.WriteString("go;")
		case *ast.DeferStmt:
			sb.WriteString("defer;")
		}
		return true
	})
	return sb.String()
}
