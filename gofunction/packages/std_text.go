// 文件说明：std_text.go — 文本、路径与 URL 标准库绑定
//
// 用法：由 packages.go 中的 init 注册，脚本按原标准库路径导入。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdHTML、stdUnicode、stdUTF8、stdPath、stdFilepath、stdURL。

package packages

import (
	"html"
	"net/url"
	"path"
	"path/filepath"
	"reflect"
	"unicode"
	"unicode/utf8"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdHTML() []*importer.Object {
	return []*importer.Object{
		funcObj("EscapeString", html.EscapeString),
		funcObj("UnescapeString", html.UnescapeString),
	}
}

func stdUnicode() []*importer.Object {
	return []*importer.Object{
		funcObj("IsDigit", unicode.IsDigit),
		funcObj("IsLetter", unicode.IsLetter),
		funcObj("IsLower", unicode.IsLower),
		funcObj("IsMark", unicode.IsMark),
		funcObj("IsNumber", unicode.IsNumber),
		funcObj("IsPrint", unicode.IsPrint),
		funcObj("IsPunct", unicode.IsPunct),
		funcObj("IsSpace", unicode.IsSpace),
		funcObj("IsSymbol", unicode.IsSymbol),
		funcObj("IsUpper", unicode.IsUpper),
		funcObj("ToLower", unicode.ToLower),
		funcObj("ToTitle", unicode.ToTitle),
		funcObj("ToUpper", unicode.ToUpper),
	}
}

func stdUTF8() []*importer.Object {
	return []*importer.Object{
		constObj("RuneError", utf8.RuneError),
		constObj("RuneSelf", utf8.RuneSelf),
		constObj("UTFMax", utf8.UTFMax),
		funcObj("AppendRune", utf8.AppendRune),
		funcObj("DecodeRune", utf8.DecodeRune),
		funcObj("DecodeRuneInString", utf8.DecodeRuneInString),
		funcObj("DecodeLastRune", utf8.DecodeLastRune),
		funcObj("DecodeLastRuneInString", utf8.DecodeLastRuneInString),
		funcObj("EncodeRune", utf8.EncodeRune),
		funcObj("RuneCount", utf8.RuneCount),
		funcObj("RuneCountInString", utf8.RuneCountInString),
		funcObj("RuneLen", utf8.RuneLen),
		funcObj("Valid", utf8.Valid),
		funcObj("ValidRune", utf8.ValidRune),
		funcObj("ValidString", utf8.ValidString),
	}
}

func stdPath() []*importer.Object {
	return []*importer.Object{
		funcObj("Base", path.Base),
		funcObj("Clean", path.Clean),
		funcObj("Dir", path.Dir),
		funcObj("Ext", path.Ext),
		funcObj("IsAbs", path.IsAbs),
		funcObj("Join", path.Join),
		funcObj("Match", path.Match),
		funcObj("Split", path.Split),
	}
}

// 只注册路径计算，不注册 Glob、Walk、EvalSymlinks 等会访问宿主文件系统的函数。
func stdFilepath() []*importer.Object {
	return []*importer.Object{
		funcObj("Base", filepath.Base),
		funcObj("Clean", filepath.Clean),
		funcObj("Dir", filepath.Dir),
		funcObj("Ext", filepath.Ext),
		funcObj("FromSlash", filepath.FromSlash),
		funcObj("IsAbs", filepath.IsAbs),
		funcObj("IsLocal", filepath.IsLocal),
		funcObj("Join", filepath.Join),
		funcObj("Match", filepath.Match),
		funcObj("Rel", filepath.Rel),
		funcObj("Split", filepath.Split),
		funcObj("ToSlash", filepath.ToSlash),
		constObj("Separator", filepath.Separator),
		constObj("ListSeparator", filepath.ListSeparator),
	}
}

func stdURL() []*importer.Object {
	return []*importer.Object{
		typeObj("URL", reflect.TypeFor[url.URL]()),
		typeObj("Values", reflect.TypeFor[url.Values]()),
		typeObj("Userinfo", reflect.TypeFor[url.Userinfo]()),
		funcObj("Parse", url.Parse),
		funcObj("ParseRequestURI", url.ParseRequestURI),
		funcObj("ParseQuery", url.ParseQuery),
		funcObj("JoinPath", url.JoinPath),
		funcObj("PathEscape", url.PathEscape),
		funcObj("PathUnescape", url.PathUnescape),
		funcObj("QueryEscape", url.QueryEscape),
		funcObj("QueryUnescape", url.QueryUnescape),
		funcObj("User", url.User),
		funcObj("UserPassword", url.UserPassword),
	}
}
