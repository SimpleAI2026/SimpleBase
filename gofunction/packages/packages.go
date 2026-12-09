// 文件说明：packages.go — 向 importer 注册脚本可用的宿主包
//
// 用法
//
//	同包调用：funcObj() → std_encoding.go, std_fmt.go 等；typeObj() → std_encoding.go, std_http.go 等；constObj() → std_http.go, std_math.go 等
//
// 调用架构
//
//	[上游] gofunction/bench, gofunction/cmd, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/packages/packages.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/importer
//	[同包] std_encoding.go, std_fmt.go, std_http.go, std_math.go, std_misc.go 等
//	[关键引用] funcObj() ← std_encoding.go, std_fmt.go, std_http.go
//
// 主要符号
//
//	init()
//	mustRegister(path, name string, objects ...*importer.Object)
//	funcObj(name string, fn interface{}) *importer.Object
//	constObj(name string, value interface{}) *importer.Object
//	varObj(name string, addr interface{}, typ reflect.Type) *importer.Object
//	typeObj(name string, typ reflect.Type) *importer.Object

package packages

import (
	"fmt"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func init() {
	mustRegister("fmt", "fmt", stdFmt()...)
	mustRegister("strings", "strings", stdStrings()...)
	mustRegister("math", "math", stdMath()...)
	mustRegister("time", "time", stdTime()...)
	mustRegister("regexp", "regexp", stdRegexp()...)
	mustRegister("encoding/json", "json", stdJSON()...)
	mustRegister("encoding/base64", "base64", stdBase64()...)
	mustRegister("encoding/binary", "binary", stdBinary()...)
	mustRegister("bytes", "bytes", stdBytes()...)
	mustRegister("net/http", "http", stdHTTP()...)
	mustRegister("errors", "errors", stdErrors()...)
	mustRegister("strconv", "strconv", stdStrconv()...)
	mustRegister("sync/atomic", "atomic", stdAtomic()...)
	mustRegister("io", "io", stdIO()...)
	mustRegister("io/ioutil", "ioutil", stdIoutil()...)
	mustRegister("github.com/json-iterator/go", "jsoniter", stdJSONIter()...)

	mustRegister("bufio", "bufio", stdBufio()...)
	mustRegister("compress/gzip", "gzip", stdGzip()...)
	mustRegister("compress/zlib", "zlib", stdZlib()...)
	mustRegister("context", "context", stdContext()...)
	mustRegister("crypto/hmac", "hmac", stdHMAC()...)
	mustRegister("crypto/md5", "md5", stdMD5()...)
	mustRegister("crypto/sha1", "sha1", stdSHA1()...)
	mustRegister("crypto/sha256", "sha256", stdSHA256()...)
	mustRegister("crypto/sha512", "sha512", stdSHA512()...)
	mustRegister("encoding/csv", "csv", stdCSV()...)
	mustRegister("encoding/hex", "hex", stdHex()...)
	mustRegister("encoding/xml", "xml", stdXML()...)
	mustRegister("hash", "hash", stdHash()...)
	mustRegister("hash/crc32", "crc32", stdCRC32()...)
	mustRegister("html", "html", stdHTML()...)
	mustRegister("math/big", "big", stdBig()...)
	mustRegister("math/rand", "rand", stdRand()...)
	mustRegister("net/url", "url", stdURL()...)
	mustRegister("path", "path", stdPath()...)
	mustRegister("path/filepath", "filepath", stdFilepath()...)
	mustRegister("sort", "sort", stdSort()...)
	mustRegister("unicode", "unicode", stdUnicode()...)
	mustRegister("unicode/utf8", "utf8", stdUTF8()...)

	mustRegister("archive/tar", "tar", stdTar()...)
	mustRegister("archive/zip", "zip", stdZip()...)
	mustRegister("encoding", "encoding", stdEncoding()...)
	mustRegister("encoding/ascii85", "ascii85", stdASCII85()...)
	mustRegister("encoding/asn1", "asn1", stdASN1()...)
	mustRegister("encoding/base32", "base32", stdBase32()...)
	mustRegister("encoding/gob", "gob", stdGob()...)
	mustRegister("encoding/pem", "pem", stdPEM()...)
	mustRegister("mime", "mime", stdMIME()...)
	mustRegister("mime/quotedprintable", "quotedprintable", stdQuotedPrintable()...)

	// 宿主数据 SDK：函数首参为 host.Host，由 interp 按本次调用注入。
	mustRegister(sdkPath, "sdk", stdSDK()...)
}

// mustRegister 注册包，失败时 panic（注册发生在启动期，属编程错误）
func mustRegister(path, name string, objects ...*importer.Object) {
	if err := importer.RegisterPackage(path, name, objects...); err != nil {
		panic(fmt.Sprintf("gofunction/packages: register %s: %v", path, err))
	}
}

// funcObj 注册函数
func funcObj(name string, fn interface{}) *importer.Object {
	return importer.CreateFunction(name, fn, "")
}

// hostedFuncObj 注册「实现带宿主绑定首参、声明签名不含该参数」的函数。
//
// 脚本按声明签名调用（如 sdk.Query(sql, args)），interp 在运行期把本次
// Context 的绑定注入到实现的首参（见 callExternalHost 的 takesHost 判定）。
// declared 是脚本侧可见的函数类型，必须与 fn 去掉首参后的形状一致。
func hostedFuncObj(name string, fn, declared interface{}) *importer.Object {
	return &importer.Object{
		Name:  name,
		Kind:  importer.FunctionKind,
		Value: reflect.ValueOf(fn),
		Type:  reflect.TypeOf(declared),
	}
}

// constObj 注册常量
func constObj(name string, value interface{}) *importer.Object {
	return importer.CreateConstant(name, value, "")
}

// varObj 注册变量
func varObj(name string, addr interface{}, typ reflect.Type) *importer.Object {
	return importer.CreateVariable(name, addr, typ, "")
}

// varCopyObj 保留初始值的 Go 类型，不直接暴露标准库全局变量的地址。
func varCopyObj[T any](name string, v T) *importer.Object {
	return varObj(name, &v, reflect.TypeFor[T]())
}

// typeObj 注册类型
func typeObj(name string, typ reflect.Type) *importer.Object {
	return importer.CreateType(name, typ, "")
}
