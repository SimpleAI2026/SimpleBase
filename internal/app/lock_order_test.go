// 文件说明：lock_order_test.go — INV-1 锁获取偏序静态分析与并发交错模型
//
// 用法：go test ./internal/app -run 'TestLockOrderDAG|TestLockOrderInterleavings' -v
//
// 调用架构：本文件 → go/parser 扫描生产代码 → 锁序 DAG；独立 BFS 模型验证调度。
//
// 主要符号：TestLockOrderDAG、TestLockOrderInterleavings、lockAnalyze、lockModelCheck。
package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const lockConnectionPool = "connection_pool"

var lockRequiredNodes = []string{
	lockConnectionPool,
	"ducklake.writeGate.mu",
	"registry.Registry.mu",
	"ducklake.CatalogSyncer.mu",
	"filedb.FileSyncer.mu",
	"systemdb.Store.seedLocks",
	"systemdb.Store.tagLocks",
	"systemdb.Store.turnEventLocks",
}

type lockFunction struct {
	key      string
	dir      string
	recv     string
	recvName string
	events   []lockEvent
	imports  map[string]string
}

type lockEvent struct {
	pos   token.Pos
	kind  int
	label string
	call  string
}

const (
	lockEventAcquire = iota + 1
	lockEventRelease
	lockEventCall
)

type lockGraph map[string]map[string]bool

func TestLockOrderDAG(t *testing.T) {
	functions := lockAnalyze(t)
	graph, origins := lockBuildGraph(functions)
	for _, node := range lockRequiredNodes {
		if _, ok := functions.lockNodes[node]; !ok {
			t.Errorf("锁序分析未覆盖 %s", node)
		}
	}
	if cycle := lockCycle(graph); len(cycle) > 0 {
		for i := 1; i < len(cycle); i++ {
			t.Logf("边来源 %s -> %s: %s", cycle[i-1], cycle[i], origins[cycle[i-1]+"\x00"+cycle[i]])
		}
		t.Fatalf("锁序 DAG 存在环: %s", strings.Join(cycle, " -> "))
	}
	if !graph[lockConnectionPool]["ducklake.writeGate.mu"] {
		t.Error("captureCatalog 缺少 connection_pool -> writeGate 偏序边")
	}
	edges := make([]string, 0)
	for from, targets := range graph {
		for to := range targets {
			edges = append(edges, from+" -> "+to)
		}
	}
	sort.Strings(edges)
	t.Logf("锁序 DAG 零环；节点=%d 边=%d\n%s", len(functions.lockNodes), len(edges), strings.Join(edges, "\n"))

	cyclic := lockGraph{"a": {"b": true}, "b": {"c": true}, "c": {"a": true}}
	if cycle := lockCycle(cyclic); len(cycle) == 0 {
		t.Fatal("环检测器未识别故意构造的 a -> b -> c -> a")
	}
}

type lockAnalysis struct {
	functions map[string]*lockFunction
	lockNodes map[string]bool
}

func lockAnalyze(t *testing.T) lockAnalysis {
	t.Helper()
	roots := []string{"godatabase/ducklake", "godatabase/filedb", "godatabase/registry", "internal/systemdb"}
	analysis := lockAnalysis{functions: map[string]*lockFunction{}, lockNodes: map[string]bool{}}
	fset := token.NewFileSet()
	for _, root := range roots {
		base := filepath.Join("..", "..", filepath.FromSlash(root))
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" {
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
			imports := map[string]string{}
			for _, item := range file.Imports {
				importPath, _ := strconv.Unquote(item.Path.Value)
				name := filepath.Base(importPath)
				if item.Name != nil {
					name = item.Name.Name
				}
				imports[name] = importPath
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				recv, recvName := lockReceiver(fn)
				key := root + "." + fn.Name.Name
				if recv != "" {
					key = root + "." + recv + "." + fn.Name.Name
				}
				current := &lockFunction{key: key, dir: root, recv: recv, recvName: recvName, imports: imports}
				current.events = lockEvents(fn, current)
				analysis.functions[key] = current
				for _, event := range current.events {
					if event.kind == lockEventAcquire {
						analysis.lockNodes[event.label] = true
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("扫描 %s: %v", root, err)
		}
	}
	return analysis
}

func lockReceiver(fn *ast.FuncDecl) (string, string) {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return "", ""
	}
	field := fn.Recv.List[0]
	expr := field.Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	name := ""
	if len(field.Names) > 0 {
		name = field.Names[0].Name
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name, name
	}
	return "", name
}

func lockEvents(fn *ast.FuncDecl, current *lockFunction) []lockEvent {
	deferred := map[*ast.CallExpr]bool{}
	async := map[*ast.FuncLit]bool{}
	inlineCalls := map[string]bool{"onConn": true, "RetryOnConflict": true, "updateProject": true}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.DeferStmt:
			deferred[value.Call] = true
		case *ast.GoStmt:
			if literal, ok := value.Call.Fun.(*ast.FuncLit); ok {
				async[literal] = true
			}
		case *ast.CallExpr:
			if !inlineCalls[lockCallName(value)] {
				for _, arg := range value.Args {
					if literal, ok := arg.(*ast.FuncLit); ok {
						async[literal] = true
					}
				}
			}
		}
		return true
	})
	var events []lockEvent
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if literal, ok := node.(*ast.FuncLit); ok && async[literal] {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := lockCallName(call)
		events = append(events, lockEvent{pos: call.Pos(), kind: lockEventCall, call: lockResolveCall(call, current)})
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if name == "holdWriteGate" {
			events = append(events, lockEvent{pos: call.Pos(), kind: lockEventAcquire, label: "ducklake.writeGate.mu"})
			return true
		}
		if !ok {
			return true
		}
		if selector.Sel.Name == "Conn" {
			events = append(events, lockEvent{pos: call.Pos(), kind: lockEventAcquire, label: lockConnectionPool})
			return true
		}
		if selector.Sel.Name != "Lock" && selector.Sel.Name != "Unlock" {
			return true
		}
		if deferred[call] && selector.Sel.Name == "Unlock" {
			return true
		}
		label := lockLabel(selector, current)
		if label == "" {
			return true
		}
		kind := lockEventAcquire
		if selector.Sel.Name == "Unlock" {
			kind = lockEventRelease
		}
		events = append(events, lockEvent{pos: call.Pos(), kind: kind, label: label})
		return true
	})
	sort.SliceStable(events, func(i, j int) bool { return events[i].pos < events[j].pos })
	return events
}

func lockCallName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	}
	return ""
}

func lockResolveCall(call *ast.CallExpr, current *lockFunction) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return current.dir + "." + fun.Name
	case *ast.SelectorExpr:
		if id, ok := fun.X.(*ast.Ident); ok {
			if importPath := current.imports[id.Name]; importPath != "" {
				const module = "github.com/linkxzhou/SimpleBase/"
				if strings.HasPrefix(importPath, module) {
					return strings.TrimPrefix(importPath, module) + "." + fun.Sel.Name
				}
				return ""
			}
			if current.recv != "" && id.Name == current.recvName {
				return current.dir + "." + current.recv + "." + fun.Sel.Name
			}
		}
	}
	return ""
}

func lockLabel(call *ast.SelectorExpr, current *lockFunction) string {
	field, ok := call.X.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if field.Sel.Name != "mu" && current.recv != "Store" {
		return ""
	}
	switch current.dir + "." + current.recv {
	case "godatabase/registry.Registry":
		return "registry.Registry." + field.Sel.Name
	case "godatabase/ducklake.CatalogSyncer":
		return "ducklake.CatalogSyncer." + field.Sel.Name
	case "godatabase/ducklake.writeGate":
		return "ducklake.writeGate." + field.Sel.Name
	case "godatabase/filedb.FileSyncer":
		return "filedb.FileSyncer." + field.Sel.Name
	case "internal/systemdb.Store":
		switch field.Sel.Name {
		case "mu", "seedLocks", "tagLocks", "turnEventLocks":
			return "systemdb.Store." + field.Sel.Name
		}
	}
	return ""
}

func lockBuildGraph(analysis lockAnalysis) (lockGraph, map[string]string) {
	graph := lockGraph{}
	origins := map[string]string{}
	summaries := map[string]map[string]bool{}
	for key, fn := range analysis.functions {
		summaries[key] = map[string]bool{}
		for _, event := range fn.events {
			if event.kind == lockEventAcquire {
				summaries[key][event.label] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, fn := range analysis.functions {
			for _, event := range fn.events {
				if event.kind != lockEventCall {
					continue
				}
				for label := range summaries[event.call] {
					if !summaries[fn.key][label] {
						summaries[fn.key][label] = true
						changed = true
					}
				}
			}
		}
	}
	for _, fn := range analysis.functions {
		held := map[string]bool{}
		for _, event := range fn.events {
			switch event.kind {
			case lockEventAcquire:
				for from := range held {
					lockAddEdge(graph, origins, from, event.label, fn.key)
				}
				held[event.label] = true
			case lockEventRelease:
				delete(held, event.label)
			case lockEventCall:
				for from := range held {
					for to := range summaries[event.call] {
						lockAddEdge(graph, origins, from, to, fn.key+" -> "+event.call)
					}
				}
			}
		}
	}
	return graph, origins
}

func lockAddEdge(graph lockGraph, origins map[string]string, from, to, source string) {
	if from == "" || to == "" || from == to {
		return
	}
	if graph[from] == nil {
		graph[from] = map[string]bool{}
	}
	if !graph[from][to] {
		origins[from+"\x00"+to] = source
	}
	graph[from][to] = true
}

func lockCycle(graph lockGraph) []string {
	nodes := map[string]bool{}
	for from, targets := range graph {
		nodes[from] = true
		for to := range targets {
			nodes[to] = true
		}
	}
	ordered := make([]string, 0, len(nodes))
	for node := range nodes {
		ordered = append(ordered, node)
	}
	sort.Strings(ordered)
	state := map[string]int{}
	stack := []string{}
	var visit func(string) []string
	visit = func(node string) []string {
		state[node] = 1
		stack = append(stack, node)
		targets := make([]string, 0, len(graph[node]))
		for target := range graph[node] {
			targets = append(targets, target)
		}
		sort.Strings(targets)
		for _, target := range targets {
			if state[target] == 1 {
				start := 0
				for stack[start] != target {
					start++
				}
				return append(append([]string(nil), stack[start:]...), target)
			}
			if state[target] == 0 {
				if cycle := visit(target); len(cycle) > 0 {
					return cycle
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[node] = 2
		return nil
	}
	for _, node := range ordered {
		if state[node] == 0 {
			if cycle := visit(node); len(cycle) > 0 {
				return cycle
			}
		}
	}
	return nil
}

type lockModelOp struct {
	resource int
	acquire  bool
}

type lockModelState struct {
	pcs    string
	owners string
}

func TestLockOrderInterleavings(t *testing.T) {
	const (
		pool = iota + 1
		gate
		registryMU
		catalogMU
		fileMU
		seedLock
		tagLock
		turnLock
	)
	acquire := func(resources ...int) []lockModelOp {
		ops := make([]lockModelOp, 0, len(resources)*2)
		for _, resource := range resources {
			ops = append(ops, lockModelOp{resource: resource, acquire: true})
		}
		for i := len(resources) - 1; i >= 0; i-- {
			ops = append(ops, lockModelOp{resource: resources[i]})
		}
		return ops
	}
	scenarios := []struct {
		name      string
		processes [][]lockModelOp
	}{
		{name: "writer-sync-prune", processes: [][]lockModelOp{
			acquire(pool, gate), acquire(pool, gate, catalogMU), acquire(catalogMU), acquire(registryMU),
		}},
		{name: "file-and-registry", processes: [][]lockModelOp{acquire(fileMU), acquire(registryMU), acquire(fileMU)}},
		{name: "systemdb-keyed", processes: [][]lockModelOp{acquire(seedLock), acquire(tagLock), acquire(turnLock)}},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			states, err := lockModelCheck(scenario.processes, 200000)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("已探索 %d 个交错状态", states)
		})
	}
	_, err := lockModelCheck([][]lockModelOp{
		{{resource: pool, acquire: true}, {resource: gate, acquire: true}},
		{{resource: gate, acquire: true}, {resource: pool, acquire: true}},
	}, 1000)
	if err == nil || !strings.Contains(err.Error(), "deadlock") {
		t.Fatalf("交错模型未识别故意反转的锁序: %v", err)
	}
}

func lockModelCheck(processes [][]lockModelOp, limit int) (int, error) {
	initial := lockModelState{pcs: string(make([]byte, len(processes))), owners: string(make([]byte, 16))}
	queue := []lockModelState{initial}
	seen := map[lockModelState]bool{initial: true}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		progressed := false
		done := true
		for process, ops := range processes {
			pc := int(state.pcs[process])
			if pc == len(ops) {
				continue
			}
			done = false
			op := ops[pc]
			owner := int(state.owners[op.resource])
			if op.acquire && owner != 0 {
				continue
			}
			if !op.acquire && owner != process+1 {
				return len(seen), fmt.Errorf("invalid release by process %d", process+1)
			}
			progressed = true
			nextPcs := []byte(state.pcs)
			nextOwners := []byte(state.owners)
			nextPcs[process]++
			if op.acquire {
				nextOwners[op.resource] = byte(process + 1)
			} else {
				nextOwners[op.resource] = 0
			}
			next := lockModelState{pcs: string(nextPcs), owners: string(nextOwners)}
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
		if done {
			continue
		}
		if !progressed {
			return len(seen), fmt.Errorf("deadlock reachable: pcs=%v owners=%v", []byte(state.pcs), []byte(state.owners))
		}
		if len(seen) > limit {
			return len(seen), fmt.Errorf("model state limit %d exceeded", limit)
		}
	}
	return len(seen), nil
}
