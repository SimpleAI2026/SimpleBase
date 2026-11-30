// 文件说明：std_time.go — gofunction/packages 的内部实现（stdTime、stdRegexp 等）
//
// 用法
//
//	同包调用：stdTime() → packages.go；stdRegexp() → packages.go
//
// 调用架构
//
//	[上游] gofunction/bench, gofunction/cmd, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/packages/std_time.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/importer
//	[同包] packages.go, std_encoding.go, std_fmt.go, std_http.go, std_math.go 等 7 个
//	[关键引用] stdTime() ← packages.go
//
// 主要符号
//
//	stdTime() []*importer.Object
//	stdRegexp() []*importer.Object

package packages

import (
	"reflect"
	"regexp"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

// stdTime time 包注册清单
func stdTime() []*importer.Object {
	return []*importer.Object{
		typeObj("Time", reflect.TypeOf(time.Time{})),
		typeObj("Duration", reflect.TypeOf(time.Duration(0))),
		typeObj("Location", reflect.TypeOf((*time.Location)(nil)).Elem()),
		typeObj("Weekday", reflect.TypeOf(time.Sunday)),
		funcObj("Now", time.Now),
		funcObj("LoadLocation", time.LoadLocation),
		funcObj("Date", time.Date),
		funcObj("Parse", time.Parse),
		funcObj("ParseInLocation", time.ParseInLocation),
		funcObj("ParseDuration", time.ParseDuration),
		funcObj("Since", time.Since),
		funcObj("Until", time.Until),
		funcObj("Unix", time.Unix),
		funcObj("UnixMilli", time.UnixMilli),
		funcObj("UnixMicro", time.UnixMicro),
		funcObj("FixedZone", time.FixedZone),
		constObj("RFC3339", time.RFC3339),
		constObj("RFC3339Nano", time.RFC3339Nano),
		constObj("DateTime", time.DateTime),
		constObj("DateOnly", time.DateOnly),
		constObj("TimeOnly", time.TimeOnly),
		constObj("Second", time.Second),
		constObj("Millisecond", time.Millisecond),
		constObj("Microsecond", time.Microsecond),
		constObj("Nanosecond", time.Nanosecond),
		constObj("Minute", time.Minute),
		constObj("Hour", time.Hour),
		constObj("Saturday", time.Saturday),
		constObj("Sunday", time.Sunday),
		constObj("Monday", time.Monday),
	}
}

// stdRegexp regexp 包注册清单。
// Regexp 类型供 var r *regexp.Regexp 声明解析，
// Compile/MustCompile 返回 *Regexp，其方法通过反射自动可用。
func stdRegexp() []*importer.Object {
	return []*importer.Object{
		typeObj("Regexp", reflect.TypeOf((*regexp.Regexp)(nil)).Elem()),
		funcObj("MatchString", regexp.MatchString),
		funcObj("QuoteMeta", regexp.QuoteMeta),
		funcObj("Compile", regexp.Compile),
		funcObj("MustCompile", regexp.MustCompile),
	}
}
