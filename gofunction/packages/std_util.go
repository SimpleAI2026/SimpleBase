// 文件说明：std_util.go — 上下文、排序和数值工具的标准库绑定
//
// 用法：由 packages.go 中的 init 注册，脚本按原标准库路径导入。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdContext、stdSort、stdBig、stdRand。

package packages

import (
	"context"
	"math/big"
	"math/rand"
	"reflect"
	"sort"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdContext() []*importer.Object {
	return []*importer.Object{
		typeObj("Context", reflect.TypeFor[context.Context]()),
		typeObj("CancelFunc", reflect.TypeFor[context.CancelFunc]()),
		funcObj("Background", context.Background),
		funcObj("TODO", context.TODO),
		funcObj("WithCancel", context.WithCancel),
		funcObj("WithDeadline", context.WithDeadline),
		funcObj("WithTimeout", context.WithTimeout),
		funcObj("WithValue", context.WithValue),
		funcObj("Cause", context.Cause),
	}
}

func stdSort() []*importer.Object {
	return []*importer.Object{
		typeObj("Interface", reflect.TypeFor[sort.Interface]()),
		typeObj("IntSlice", reflect.TypeFor[sort.IntSlice]()),
		typeObj("Float64Slice", reflect.TypeFor[sort.Float64Slice]()),
		typeObj("StringSlice", reflect.TypeFor[sort.StringSlice]()),
		funcObj("Sort", sort.Sort),
		funcObj("Stable", sort.Stable),
		funcObj("Slice", sort.Slice),
		funcObj("SliceStable", sort.SliceStable),
		funcObj("SliceIsSorted", sort.SliceIsSorted),
		funcObj("Ints", sort.Ints),
		funcObj("Float64s", sort.Float64s),
		funcObj("Strings", sort.Strings),
		funcObj("Search", sort.Search),
		funcObj("SearchInts", sort.SearchInts),
		funcObj("SearchFloat64s", sort.SearchFloat64s),
		funcObj("SearchStrings", sort.SearchStrings),
	}
}

func stdBig() []*importer.Object {
	return []*importer.Object{
		typeObj("Int", reflect.TypeFor[big.Int]()),
		typeObj("Rat", reflect.TypeFor[big.Rat]()),
		typeObj("Float", reflect.TypeFor[big.Float]()),
		funcObj("NewInt", big.NewInt),
		funcObj("NewRat", big.NewRat),
		funcObj("NewFloat", big.NewFloat),
	}
}

func stdRand() []*importer.Object {
	return []*importer.Object{
		typeObj("Rand", reflect.TypeFor[rand.Rand]()),
		typeObj("Source", reflect.TypeFor[rand.Source]()),
		funcObj("New", rand.New),
		funcObj("NewSource", rand.NewSource),
		funcObj("Int", rand.Int),
		funcObj("Intn", rand.Intn),
		funcObj("Int63n", rand.Int63n),
		funcObj("Uint64", rand.Uint64),
		funcObj("Float64", rand.Float64),
		funcObj("Perm", rand.Perm),
		funcObj("Shuffle", rand.Shuffle),
	}
}
