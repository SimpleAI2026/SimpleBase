// 文件说明：program.go — gofunction/internal/interp 中 Program、BuildProgram 等符号的实现
//
// 用法
//
//	BuildProgram(seqid, fname, sourceCode string, packages ...*ssa.Package) (*Program ...  // BuildProgram 编译代码
//	(p *Program) Run(seqid, funcName string, params ...interface{}) (interface{}, error)  // Run 执行函数
//	同包调用：Program → compile.go, executor.go 等；BuildProgram() → compile.go, executor.go 等；Run() → compile.go, gofunction.go 等
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/program.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/importer, gofunction/value
//	[同包] call.go, compile.go, eval.go, executor.go, frame.go 等 13 个
//	[关键引用] Program ← compile.go, executor.go, frame.go
//
// 主要符号
//
//	type Program struct {…}
//	BuildProgram(seqid, fname, sourceCode string, packages ...*ssa.Package) (*Program ...
//	(p *Program) Run(seqid, funcName string, params ...interface{}) (interface{}, error)
//	(p *Program) RunWithContext(seqid, funcName string, params ...interface{}) (result ...
//	(p *Program) RunInParentContext(parent context.Context, seqid, funcName string ...
//	(p *Program) SetGlobalValue(name string, val interface{}) error
//	... 另有 9 个顶层符号

package interp

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/gofunction/importer"
	"github.com/linkxzhou/SimpleBase/gofunction/value"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Program 代码编译后生成的结构体
type Program struct {
	mainPkg   *ssa.Package
	globals   map[ssa.Value]*value.Value // 全局变量地址（不可变映射）
	importPkg []string                   // 导入的包信息
	importer  *importer.Importer         // 包导入器（解析外部对象）
	// globalsMu 保护 globals 的并发读写（B1）：
	// 同一 Program 可被并发 Run，脚本对包级变量的 Store 直接写此表。
	globalsMu sync.RWMutex
	// constCache *ssa.Const -> value.Value 求值缓存（SSA 常量为稳定单例，值恒定）。
	// 仅缓存基础类型；复合零值保持每次新建，避免共享可变结构。
	// 并发 Run 同一 Program 时懒填充，须并发安全。
	// B2：指针字段——fork 共享同一实例（只增不改），避免 sync.Map 值复制。
	constCache *sync.Map
	// funcs *ssa.Function -> *compiledFunc 函数级编译产物（槽位布局 + 预编译块表）。
	// SSA 构建后函数结构不变，产物一经编译不可变；BuildProgram 后预热主包函数，
	// 漏网函数由 compiledFunc.ready 惰性编译（sync.Once）。
	// B2：指针字段，fork 共享（同 constCache）。
	funcs *funcTable
}

// initCaches 惰性初始化指针缓存（零值 Program 兼容手工构造场景）。
func (p *Program) initCaches() {
	if p.constCache == nil {
		p.constCache = &sync.Map{}
	}
	if p.funcs == nil {
		p.funcs = &funcTable{imp: p.importer}
	}
}

// autoImport 自动添加import语句
func autoImport(f *ast.File) []string {
	var importPkg []string
	imported := make(map[string]bool)
	for _, i := range f.Imports {
		imported[i.Path.Value] = true
		importPkg = append(importPkg, i.Path.Value)
	}
	for _, unresolved := range f.Unresolved {
		if doc.IsPredeclared(unresolved.Name) {
			continue
		}
		if importSpec := importer.GetPackageByName(unresolved.Name); importSpec != nil {
			if imported[importSpec.Path.Value] {
				continue
			}
			imported[importSpec.Path.Value] = true
			f.Imports = append(f.Imports, importSpec)
			f.Decls = append(f.Decls, &ast.GenDecl{
				Specs: []ast.Spec{importSpec},
			})
		}
	}
	return importPkg
}

// BuildProgram 编译代码。packages 为可选的已编译包（供脚本 import）
func BuildProgram(seqid, fname, sourceCode string, packages ...*ssa.Package) (*Program, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, fname+".go", sourceCode, parser.AllErrors)
	if err != nil {
		return nil, err
	}
	files := []*ast.File{f}

	importPkg := autoImport(f)
	pkg := types.NewPackage(f.Name.Name, f.Name.Name)

	packageImporter := importer.NewImporter(packages...)
	// InstantiateGenerics：为每组类型实参生成具体函数体，使约束方法调用、
	// 同名多实例化与 ~T 约束在运行期按具体类型执行（否则类型参数折叠为
	// interface{}，约束方法找不到、多实例化互相覆盖）。
	mode := ssa.SanityCheckFunctions | ssa.BareInits | ssa.InstantiateGenerics
	mainPkg, _, err := ssautil.BuildPackage(
		&types.Config{Importer: packageImporter}, fset, pkg, files, mode)
	if err != nil {
		return nil, err
	}
	// B1 修复：init 阶段 frame 用不可取消的裸 Context。
	// 此前用 newCallContext() 且 BuildProgram 结束即 cancelFunc()——
	// 包级初始化中构造的函数值/全局闭包捕获该 context，随后的任意
	// Run 调用它们必然 panic "context canceled"（探针 TestProbeStaleContext
	// 复现，属既有 bug）。裸 Context 无截止时间，闭包语义随 Program 存续。
	// 注意：经此 Context 执行的代码不受超时/中断约束——init 阶段本就预期
	// 短小且可信；运行期超时由每次 Run 的 callContext 负责。
	context := &Context{Context: context.Background()}
	program := &Program{
		mainPkg:   mainPkg,
		globals:   make(map[ssa.Value]*value.Value),
		importPkg: importPkg,
		importer:  packageImporter,
	}
	program.initCaches()
	value.ExternalValueWrap(packageImporter, mainPkg)
	program.initGlobal()
	st := acquireStack()
	defer releaseStack(st)
	fr := &frame{
		program: program,
		context: context,
		seqid:   seqid,
		stack:   st,
	}
	if init := mainPkg.Func("init"); init != nil {
		for _, pkg := range packages {
			if dependInit := pkg.Func("init"); dependInit != nil {
				callSSA(fr, dependInit, nil, nil)
			}
		}
		// init初始化函数
		callSSA(fr, init, nil, nil)
	}
	// 预编译全部基本块（P2-1）：消除运行期类型 switch 分发开销
	compileProgram(program)
	return program, nil
}

// compileOnly 编译源码但不执行 init、不初始化 globals（B2 两阶段编译）。
// 产物不可变部分（SSA、布局、块缓存）可被复用 Program 共享；
// 每次 Run 前由 replayInit 重建可变状态，语义与 BuildProgram 一致。
func compileOnly(seqid, fname, sourceCode string, packages ...*ssa.Package) (*Program, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, fname+".go", sourceCode, parser.AllErrors)
	if err != nil {
		return nil, err
	}
	files := []*ast.File{f}

	importPkg := autoImport(f)
	pkg := types.NewPackage(f.Name.Name, f.Name.Name)

	packageImporter := importer.NewImporter(packages...)
	// 与 BuildProgram 保持一致：编译缓存产物必须是已实例化的 SSA。
	mode := ssa.SanityCheckFunctions | ssa.BareInits | ssa.InstantiateGenerics
	mainPkg, _, err := ssautil.BuildPackage(
		&types.Config{Importer: packageImporter}, fset, pkg, files, mode)
	if err != nil {
		return nil, err
	}
	program := &Program{
		mainPkg:   mainPkg,
		globals:   make(map[ssa.Value]*value.Value),
		importPkg: importPkg,
		importer:  packageImporter,
	}
	program.initCaches()
	value.ExternalValueWrap(packageImporter, mainPkg)
	compileProgram(program)
	return program, nil
}

// fork 从缓存的编译产物派生一个可独立运行的 Program 实例（B2）。
// 共享不可变部分（SSA、importer、布局/块/常量缓存——均只读或
// sync.Map 并发安全），复制可变的 globals 容器；随后由调用方执行
// replayInit 重建全局状态。每次 RunJSON 命中缓存 fork 一个，
// 并发请求之间互不干扰，语义与全量 BuildProgram 一致。
func (p *Program) fork() *Program {
	return &Program{
		mainPkg:    p.mainPkg,
		globals:    make(map[ssa.Value]*value.Value),
		importPkg:  p.importPkg,
		importer:   p.importer,
		constCache: p.constCache, // *sync.Map：共享同一实例（只增不改）
		funcs:      p.funcs,      // 同上
	}
}

// replayInit 为派生实例重放包级初始化（与 BuildProgram 执行序一致）。
// 依赖包 init 参数仅 BuildProgram 显式传入 packages 时有意义；RunJSON
// 缓存路径恒为 nil（宿主不传预编译包）。
func (p *Program) replayInit(seqid string) {
	p.initGlobal()
	st := acquireStack()
	defer releaseStack(st)
	fr := &frame{
		program: p,
		context: &Context{Context: context.Background()},
		seqid:   seqid,
		stack:   st,
	}
	if init := p.mainPkg.Func("init"); init != nil {
		callSSA(fr, init, nil, nil)
	}
}

// Run 执行函数
func (p *Program) Run(seqid, funcName string, params ...interface{}) (interface{}, error) {
	val, _, err := p.RunWithContext(seqid, funcName, params...)
	return val, err
}

// RunWithContext 执行函数并返回上下文
func (p *Program) RunWithContext(seqid, funcName string, params ...interface{}) (result interface{}, ctx *Context, err error) {
	ctx = newCallContext()
	result, err = p.runWithContext(seqid, funcName, ctx, params...)
	return result, ctx, err
}

// RunInParentContext 在父 ctx 控制下执行函数（GF-RUN-01）：
// 内部截止时间取 defaultTimeout 与父 ctx 剩余时间的较小者，
// 父 ctx 取消时脚本在块边界中断；waitGoroutines 同样受该截止时间约束（GF-RUN-02）。
// 公开 API Run/RunWithContext 行为不变，仍使用独立的内部 10s 超时。
func (p *Program) RunInParentContext(parent context.Context, seqid, funcName string, params ...interface{}) (result interface{}, err error) {
	return p.RunInParentContextWithOptions(parent, seqid, funcName, RunOptions{}, params...)
}

// RunOptions 配置一次执行的可选宿主绑定。
type RunOptions struct {
	// Host 是本次调用的宿主数据绑定（simplebase/sdk 的后端），可为 nil。
	Host host.Host
}

// RunInParentContextWithOptions 在父 ctx 控制下执行函数并注入宿主绑定。
// 绑定只存在于本次 Context，不进入 Program，因此编译缓存命中时不会跨请求共享。
func (p *Program) RunInParentContextWithOptions(parent context.Context, seqid, funcName string, opts RunOptions, params ...interface{}) (result interface{}, err error) {
	ctx := newChildCallContext(parent)
	ctx.Host = opts.Host
	return p.runWithContext(seqid, funcName, ctx, params...)
}

// runWithContext 在给定上下文中执行函数。
// 拆分自 RunWithContext：Executor 需要先创建 ctx 注册取消函数
// （超时定时器经 Interrupt 真正取消执行，见 P2-4），再进入执行。
func (p *Program) runWithContext(seqid, funcName string, ctx *Context, params ...interface{}) (result interface{}, err error) {
	defer func() {
		if re := recover(); re != nil {
			err = fmt.Errorf("recover: %v", re)
		}
	}()

	mainFn := p.mainPkg.Func(funcName)
	if mainFn == nil {
		return nil, errors.New("function not found")
	}
	if debugging {
		_, _ = mainFn.WriteTo(stderrWriter)
	}
	args := make([]value.Value, len(params))
	for i := range args {
		args[i] = value.ValueOf(params[i])
	}
	st := acquireStack()
	defer releaseStack(st)
	fr := &frame{
		program: p,
		context: ctx,
		seqid:   seqid,
		stack:   st,
	}
	ret := callSSA(fr, mainFn, args, nil)
	if fr.panic != nil {
		err = fmt.Errorf("err: %v", fr.panic)
	}
	// GF-RUN-02：等待 goroutine 的时间纳入同一截止时间——ctx 取消（父取消或
	// 内部超时）后立即返回，不再固定额外等待 defaultTimeout。
	ctx.waitGoroutines(time.Until(deadlineOf(ctx)))
	if ret != nil {
		result = ret.Interface()
	}
	ctx.finish()
	return result, err
}

// deadlineOf 返回 ctx 的截止时间；无截止时间时按 defaultTimeout 估算。
func deadlineOf(ctx *Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(defaultTimeout)
}

func (p *Program) initGlobal() {
	p.globalsMu.Lock()
	defer p.globalsMu.Unlock()
	for _, v := range p.mainPkg.Members {
		if g, ok := v.(*ssa.Global); ok {
			// 与 SSA 一致：全局符号类型为 *T，存储指向单元的指针
			cell := zero(g.Type().(*types.Pointer).Elem())
			p.globals[g] = &cell
		}
	}
}

// SetGlobalValue 修改全局变量的值
func (p *Program) SetGlobalValue(name string, val interface{}) error {
	v := p.mainPkg.Members[name]
	g, ok := v.(*ssa.Global)
	if !ok {
		return fmt.Errorf("global Value %s not found", name)
	}
	src := reflect.ValueOf(val)
	p.globalsMu.Lock()
	defer p.globalsMu.Unlock()
	if cell, exists := p.globals[g]; exists && cell != nil {
		rv := (*cell).RValue()
		if rv.Kind() == reflect.Ptr && rv.Elem().IsValid() {
			dst := rv.Elem()
			if src.Type().AssignableTo(dst.Type()) {
				dst.Set(src)
			} else if src.CanConvert(dst.Type()) {
				dst.Set(src.Convert(dst.Type()))
			} else {
				return fmt.Errorf("cannot assign %s to global %s (%s)", src.Type(), name, dst.Type())
			}
			return nil
		}
	}
	nv := value.ValueOf(val)
	p.globals[g] = &nv
	return nil
}

// GetGlobalValue 获取全局变量的值
func (p *Program) GetGlobalValue(name string) (interface{}, error) {
	v := p.mainPkg.Members[name]
	g, ok := v.(*ssa.Global)
	if !ok {
		return nil, fmt.Errorf("global Value %s not found", name)
	}
	p.globalsMu.RLock()
	gv, ok := p.globals[g]
	p.globalsMu.RUnlock()
	if ok && gv != nil && *gv != nil {
		rv := (*gv).RValue()
		if rv.Kind() == reflect.Ptr {
			if rv.IsNil() {
				return nil, nil
			}
			return rv.Elem().Interface(), nil
		}
		return (*gv).Interface(), nil
	}
	// 未初始化的全局变量返回其零值
	return zero(g.Type().(*types.Pointer).Elem()).Elem().Interface(), nil
}

// Package 获取package，用于导入到其他package
func (p *Program) Package() *ssa.Package {
	return p.mainPkg
}

// externalValue 根据外部全局变量解析其宿主对象。
// 通过 Global 所属 ssa.Package 的 types.Package 路径 + 变量名，
// 从 importer 的外部对象映射中找到 reflect.Value。
func (p *Program) externalValue(g *ssa.Global) value.Value {
	pkgPath := ""
	if g.Pkg != nil {
		pkgPath = g.Pkg.Pkg.Path()
	}
	name := g.Name()
	imp := p.importer
	if imp == nil {
		panic(fmt.Sprintf("get: external global %s.%s but no importer", pkgPath, name))
	}
	key := fmt.Sprintf("%s.%s", pkgPath, name)
	obj, ok := imp.ExternalObjects()[key]
	if !ok || !obj.Value.IsValid() {
		panic(fmt.Sprintf("get: external object %s not registered", key))
	}
	// 函数直接可调用；变量返回包装以便读写
	return value.NewExternalValue(obj.Value)
}

// externalFunction 根据外部 SSA 函数（无函数体）解析其宿主实现。
// fn.String() 形如 "fmt.Sprint"，与注册表的 "pkgPath.Name" 键一致。
func (p *Program) externalFunction(fn *ssa.Function) *reflect.Value {
	return externalFunctionOf(p.importer, fn)
}

// externalFunctionOf 同 Program.externalFunction，但只依赖 importer——
// 编译期调用点预绑定（compileCall）也经由它解析宿主实现。
func externalFunctionOf(imp *importer.Importer, fn *ssa.Function) *reflect.Value {
	if imp == nil {
		return nil
	}
	obj, ok := imp.ExternalObjects()[fn.String()]
	if !ok || !obj.Value.IsValid() || obj.Value.Kind() != reflect.Func {
		return nil
	}
	return &obj.Value
}

// importedFunction 从已导入的 SSA 包中查找同名函数（跨 Program 调用）
func (p *Program) importedFunction(fn *ssa.Function) *ssa.Function {
	return importedFunctionOf(p.importer, fn)
}

// importedFunctionOf 同 Program.importedFunction，只依赖 importer。
func importedFunctionOf(imp *importer.Importer, fn *ssa.Function) *ssa.Function {
	if imp == nil || fn == nil {
		return nil
	}
	keys := make([]string, 0, 2)
	if fn.Pkg != nil && fn.Pkg.Pkg != nil {
		keys = append(keys, fn.Pkg.Pkg.Path(), fn.Pkg.Pkg.Name())
	}
	for _, key := range keys {
		if pkg := imp.SsaPackage(key); pkg != nil {
			if found := pkg.Func(fn.Name()); found != nil && len(found.Blocks) > 0 {
				return found
			}
		}
	}
	return nil
}
