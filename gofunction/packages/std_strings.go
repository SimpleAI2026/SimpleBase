// 文件说明：std_strings.go — gofunction/packages 的内部实现（stdStrings 等）
//
// 用法
//
//	同包调用：stdStrings() → packages.go
//
// 调用架构
//
//	[上游] gofunction/bench, gofunction/cmd, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/packages/std_strings.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/importer
//	[同包] packages.go, std_encoding.go, std_fmt.go, std_http.go, std_math.go 等 7 个
//	[关键引用] stdStrings() ← packages.go
//
// 主要符号
//
//	stdStrings() []*importer.Object

package packages

import (
	"reflect"
	"strings"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

// stdStrings strings 包注册清单
func stdStrings() []*importer.Object {
	return []*importer.Object{
		typeObj("Builder", reflect.TypeFor[strings.Builder]()),
		typeObj("Reader", reflect.TypeFor[strings.Reader]()),
		typeObj("Replacer", reflect.TypeFor[strings.Replacer]()),
		funcObj("NewReader", strings.NewReader),
		funcObj("NewReplacer", strings.NewReplacer),
		funcObj("ToUpper", strings.ToUpper),
		funcObj("ToLower", strings.ToLower),
		funcObj("Contains", strings.Contains),
		funcObj("ContainsAny", strings.ContainsAny),
		funcObj("ContainsRune", strings.ContainsRune),
		funcObj("HasPrefix", strings.HasPrefix),
		funcObj("HasSuffix", strings.HasSuffix),
		funcObj("Split", strings.Split),
		funcObj("SplitN", strings.SplitN),
		funcObj("Fields", strings.Fields),
		funcObj("Join", strings.Join),
		funcObj("Replace", strings.Replace),
		funcObj("ReplaceAll", strings.ReplaceAll),
		funcObj("TrimSpace", strings.TrimSpace),
		funcObj("Trim", strings.Trim),
		funcObj("TrimLeft", strings.TrimLeft),
		funcObj("TrimRight", strings.TrimRight),
		funcObj("TrimPrefix", strings.TrimPrefix),
		funcObj("TrimSuffix", strings.TrimSuffix),
		funcObj("Index", strings.Index),
		funcObj("IndexByte", strings.IndexByte),
		funcObj("IndexRune", strings.IndexRune),
		funcObj("LastIndex", strings.LastIndex),
		funcObj("Count", strings.Count),
		funcObj("Repeat", strings.Repeat),
		funcObj("Compare", strings.Compare),
		funcObj("EqualFold", strings.EqualFold),
		funcObj("Cut", strings.Cut),
		funcObj("CutPrefix", strings.CutPrefix),
		funcObj("CutSuffix", strings.CutSuffix),
	}
}
