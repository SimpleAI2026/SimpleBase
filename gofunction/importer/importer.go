// 文件说明：importer.go — gofunction/importer 中 Importer、NewImporter 等符号的实现
//
// 用法
//
//	NewImporter(importPackage ...*ssa.Package) *Importer
//	(p *Importer) Import(path string) (*types.Package, error)  // Import 引入package
//	(p *Importer) Package(path string) *types.Package  // Package 获取package类型信息
//	同包调用：Package() → registry.go, types.go
//
// 调用架构
//
//	[上游] gofunction/cmd, gofunction/internal/interp, gofunction/packages 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/importer/importer.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] registry.go, types.go
//	[关键引用] Package() ← registry.go, types.go
//
// 主要符号
//
//	type Importer struct {…}
//	NewImporter(importPackage ...*ssa.Package) *Importer
//	NewImporterWithRegistry(registry *Registry, importPackage ...*ssa.Package) *Importer
//	(p *Importer) Import(path string) (*types.Package, error)
//	(p *Importer) Package(path string) *types.Package
//	(p *Importer) SsaPackage(name string) *ssa.Package
//	... 另有 8 个顶层符号

package importer

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Importer 包导入器
type Importer struct {
	typeCache map[reflect.Type]types.Type
	types.Importer

	registry        *Registry
	ssaPackages     map[string]*ssa.Package
	packageCache    map[string]*types.Package
	externalObjects map[string]*Object
}

// NewImporter 创建包导入器
func NewImporter(importPackage ...*ssa.Package) *Importer {
	i := &Importer{
		typeCache: map[reflect.Type]types.Type{
			reflect.TypeOf(func(bool) {}).In(0):       types.Typ[types.Bool],
			reflect.TypeOf(func(int) {}).In(0):        types.Typ[types.Int],
			reflect.TypeOf(func(int8) {}).In(0):       types.Typ[types.Int8],
			reflect.TypeOf(func(int16) {}).In(0):      types.Typ[types.Int16],
			reflect.TypeOf(func(int32) {}).In(0):      types.Typ[types.Int32],
			reflect.TypeOf(func(int64) {}).In(0):      types.Typ[types.Int64],
			reflect.TypeOf(func(uint) {}).In(0):       types.Typ[types.Uint],
			reflect.TypeOf(func(uint8) {}).In(0):      types.Typ[types.Uint8],
			reflect.TypeOf(func(uint16) {}).In(0):     types.Typ[types.Uint16],
			reflect.TypeOf(func(uint32) {}).In(0):     types.Typ[types.Uint32],
			reflect.TypeOf(func(uint64) {}).In(0):     types.Typ[types.Uint64],
			reflect.TypeOf(func(uintptr) {}).In(0):    types.Typ[types.Uintptr],
			reflect.TypeOf(func(float32) {}).In(0):    types.Typ[types.Float32],
			reflect.TypeOf(func(float64) {}).In(0):    types.Typ[types.Float64],
			reflect.TypeOf(func(complex64) {}).In(0):  types.Typ[types.Complex64],
			reflect.TypeOf(func(complex128) {}).In(0): types.Typ[types.Complex128],
			reflect.TypeOf(func(string) {}).In(0):     types.Typ[types.String],
		},
		registry:        GlobalRegistry,
		externalObjects: make(map[string]*Object),
		ssaPackages:     make(map[string]*ssa.Package),
		packageCache:    make(map[string]*types.Package),
	}
	for _, pkg := range importPackage {
		i.ssaPackages[pkg.Pkg.Name()] = pkg
		if path := pkg.Pkg.Path(); path != "" {
			i.ssaPackages[path] = pkg
		}
	}

	return i
}

// NewImporterWithRegistry 创建带自定义注册器的包导入器
func NewImporterWithRegistry(registry *Registry, importPackage ...*ssa.Package) *Importer {
	importer := NewImporter(importPackage...)
	importer.registry = registry
	return importer
}

// Import 引入package
func (p *Importer) Import(path string) (*types.Package, error) {
	if pkg := p.ssaPackages[path]; pkg != nil {
		return pkg.Pkg, nil
	}
	if pkg := p.packageCache[path]; pkg != nil {
		return pkg, nil
	}

	pkg := p.Package(path)
	importList := make([]*types.Package, 0)
	for _, importPkg := range p.packageCache {
		importList = append(importList, importPkg)
	}
	pkg.SetImports(importList)
	return pkg, nil
}

func (p *Importer) newObject(pkg *types.Package, obj *Object) (object types.Object) {
	name := obj.Name
	switch obj.Kind {
	case TypeKind:
		typ := p.typeOf(obj.Type, pkg)
		object = types.NewTypeName(token.NoPos, pkg, name, typ)
	case VariableKind:
		typ := p.typeOf(obj.Type, pkg)
		object = types.NewVar(token.NoPos, pkg, name, typ)
		pkg.Scope().Insert(object)
	case ConstantKind:
		v := obj.Value
		var constValue constant.Value
		switch obj.Type.Kind() {
		case reflect.Bool:
			constValue = constant.MakeBool(v.Bool())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			constValue = constant.MakeInt64(v.Int())
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			constValue = constant.MakeUint64(v.Uint())
		case reflect.Float32, reflect.Float64:
			constValue = constant.MakeFloat64(v.Float())
		case reflect.String:
			constValue = constant.MakeString(v.String())
		case reflect.Complex64, reflect.Complex128:
			// TODO 目前暂未对Complex做支持
		}
		object = types.NewConst(token.NoPos, pkg, name, p.typeOf(obj.Type, pkg), constValue)
		pkg.Scope().Insert(object)
	case FunctionKind, BuiltinFunctionKind:
		typ := p.typeOf(obj.Type, pkg)
		object = types.NewFunc(token.NoPos, pkg, name, typ.(*types.Signature))
		pkg.Scope().Insert(object)
	}
	return object
}

func pathToName(src string) string {
	if i := strings.LastIndexAny(src, "/"); i > 0 {
		return src[i+1:]
	}
	return src
}

// Package 获取package类型信息
func (p *Importer) Package(path string) *types.Package {
	const vendorPath = "/vendor/"
	if path == "" {
		return nil
	}
	if index := strings.LastIndex(path, vendorPath); index >= 0 {
		path = path[index+len(vendorPath):]
	}
	pkg := p.packageCache[path]
	if pkg == nil {
		if externalPkg, exists := p.registry.GetPackage(path); exists {
			pkg = types.NewPackage(path, externalPkg.Name)
			p.packageCache[path] = pkg
			for _, object := range externalPkg.Objects {
				name := fmt.Sprintf("%s.%s", pkg.Path(), object.Name)
				p.externalObjects[name] = object
				p.newObject(pkg, object)
			}
		} else {
			pkg = types.NewPackage(path, pathToName(path))
			p.packageCache[path] = pkg
		}
		pkg.MarkComplete()
	}
	return pkg
}

func (p *Importer) funcSignature(fun reflect.Type, recv *types.Var, pkg *types.Package) *types.Signature {
	in := make([]*types.Var, fun.NumIn())
	for i := range in {
		param := fun.In(i)
		in[i] = types.NewParam(token.NoPos, p.Package(param.PkgPath()), param.Name(), p.typeOf(param, pkg))
	}
	if recv != nil {
		in = in[1:]
	}
	out := make([]*types.Var, fun.NumOut())
	for i := range out {
		param := fun.Out(i)
		out[i] = types.NewParam(token.NoPos, p.Package(param.PkgPath()), param.Name(), p.typeOf(param, pkg))
	}
	sig := types.NewSignatureType(recv, nil, nil, types.NewTuple(in...), types.NewTuple(out...), fun.IsVariadic())
	return sig
}

var builtinTypes = map[reflect.Kind]types.BasicKind{
	reflect.Bool:          types.Bool,
	reflect.Int:           types.Int,
	reflect.Int8:          types.Int8,
	reflect.Int16:         types.Int16,
	reflect.Int32:         types.Int32,
	reflect.Int64:         types.Int64,
	reflect.Uint:          types.Uint,
	reflect.Uint8:         types.Uint8,
	reflect.Uint16:        types.Uint16,
	reflect.Uint32:        types.Uint32,
	reflect.Uint64:        types.Uint64,
	reflect.Uintptr:       types.Uintptr,
	reflect.Float32:       types.Float32,
	reflect.Float64:       types.Float64,
	reflect.Complex64:     types.Complex64,
	reflect.Complex128:    types.Complex128,
	reflect.String:        types.String,
	reflect.UnsafePointer: types.UnsafePointer,
}

func (p *Importer) typeOf(t reflect.Type, _ *types.Package) (ttype types.Type) {
	if ttype = p.typeCache[t]; ttype != nil {
		return ttype
	}
	pkg := p.Package(t.PkgPath())
	var namedType *types.Named
	if t.Name() != "" {
		namedType = p.parseNameType(t)
		p.addMethod(t, namedType, pkg)
		SetExternalType(namedType, t)
	}

	switch t.Kind() {
	case reflect.Array:
		ttype = types.NewArray(p.typeOf(t.Elem(), pkg), int64(t.Len()))
	case reflect.Chan:
		var dir types.ChanDir
		switch t.ChanDir() {
		case reflect.RecvDir:
			dir = types.RecvOnly
		case reflect.SendDir:
			dir = types.SendOnly
		case reflect.BothDir:
			dir = types.SendRecv
		}
		ttype = types.NewChan(dir, p.typeOf(t.Elem(), pkg))
	case reflect.Func:
		ttype = p.funcSignature(t, nil, pkg)
	case reflect.Interface:
		methods := make([]*types.Func, t.NumMethod())
		for i := range methods {
			methods[i] = types.NewFunc(token.NoPos, pkg, t.Method(i).Name, p.funcSignature(t.Method(i).Type, nil, pkg))
		}
		ttype = types.NewInterfaceType(methods, nil).Complete()
	case reflect.Map:
		ttype = types.NewMap(p.typeOf(t.Key(), pkg), p.typeOf(t.Elem(), pkg))
	case reflect.Ptr:
		ttype = types.NewPointer(p.typeOf(t.Elem(), pkg))
	case reflect.Slice:
		ttype = types.NewSlice(p.typeOf(t.Elem(), pkg))
	case reflect.Struct:
		fields := make([]*types.Var, 0)
		tags := make([]string, 0)
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			if !ast.IsExported(field.Name) {
				continue
			}
			fields = append(fields, types.NewField(token.NoPos, p.Package(field.PkgPath), field.Name, p.typeOf(field.Type, pkg), field.Anonymous))
			tags = append(tags, string(field.Tag))
		}
		ttype = types.NewStruct(fields, tags)
	case reflect.UnsafePointer:
		ttype = types.Typ[types.UnsafePointer]
	default:
		buildinType, ok := builtinTypes[t.Kind()]
		if ok {
			ttype = types.Typ[buildinType]
		} else {
			ttype = types.Typ[types.Invalid]
		}
	}
	if t.Name() != "" {
		namedType.SetUnderlying(ttype)
		return namedType
	}
	p.typeCache[t] = ttype
	return ttype
}

func (p *Importer) addMethod(t reflect.Type, namedType *types.Named, pkg *types.Package) {
	if t.Kind() != reflect.Interface && t.NumMethod() > 0 {
		recv := types.NewParam(token.NoPos, pkg, "t", namedType)
		for i := 0; i < t.NumMethod(); i++ {
			name := t.Method(i).Name
			sig := p.funcSignature(t.Method(i).Type, recv, pkg)
			fun := types.NewFunc(token.NoPos, pkg, name, sig)
			namedType.AddMethod(fun)
		}
	}
	t = reflect.PointerTo(t)
	if t.NumMethod() > 0 {
		recv := types.NewParam(token.NoPos, pkg, "t", types.NewPointer(namedType))
		for i := 0; i < t.NumMethod(); i++ {
			name := t.Method(i).Name
			sig := p.funcSignature(t.Method(i).Type, recv, pkg)
			fun := types.NewFunc(token.NoPos, pkg, name, sig)
			namedType.AddMethod(fun)
		}
	}
}

// SsaPackage 根据包名返回经过gofun编译的包
func (p *Importer) SsaPackage(name string) *ssa.Package {
	return p.ssaPackages[name]
}

// LoadedSSAPackages 返回已加载的全部 SSA 包（含按名与按路径两种键的
// 去重结果）。供 interp 编译期建立 ssa.Package → Program 反查表。
func (p *Importer) LoadedSSAPackages() []*ssa.Package {
	seen := make(map[*ssa.Package]bool, len(p.ssaPackages))
	out := make([]*ssa.Package, 0, len(p.ssaPackages))
	for _, pkg := range p.ssaPackages {
		if pkg != nil && !seen[pkg] {
			seen[pkg] = true
			out = append(out, pkg)
		}
	}
	return out
}

// ExternalObjects 返回已加载的外部对象映射（key 为 "pkgPath.ObjectName"）
func (p *Importer) ExternalObjects() map[string]*Object {
	return p.externalObjects
}

func (p *Importer) parseNameType(t reflect.Type) (named *types.Named) {
	// 首先检查缓存
	if cached, exists := p.typeCache[t]; exists {
		if namedType, ok := cached.(*types.Named); ok {
			return namedType
		}
	}

	pkg := p.Package(t.PkgPath())
	name := t.Name()
	if pkg != nil {
		scope := pkg.Scope()
		obj := scope.Lookup(name)
		if obj == nil {
			typeName := types.NewTypeName(token.NoPos, pkg, name, nil)
			named = types.NewNamed(typeName, nil, nil)
			scope.Insert(typeName)
			obj = typeName
		} else {
			named = obj.Type().(*types.Named)
		}
	} else {
		typeName := types.NewTypeName(token.NoPos, pkg, name, nil)
		named = types.NewNamed(typeName, nil, nil)
	}

	// 将结果存储到缓存中
	p.typeCache[t] = named
	return named
}
