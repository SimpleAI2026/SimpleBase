// 文件说明：std_encoding.go — gofunction/packages 的内部实现（stdJSON、stdBase64 等）
//
// 用法
//
//	同包调用：stdJSON() → packages.go；stdBase64() → packages.go；stdBinary() → packages.go
//
// 调用架构
//
//	[上游] gofunction/bench, gofunction/cmd, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/packages/std_encoding.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/importer
//	[同包] packages.go, std_fmt.go, std_http.go, std_math.go, std_misc.go 等 7 个
//	[关键引用] stdJSON() ← packages.go
//
// 主要符号
//
//	stdJSON() []*importer.Object
//	stdBase64() []*importer.Object
//	stdBinary() []*importer.Object
//	stdJSONIter() []*importer.Object

package packages

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"reflect"

	jsoniter "github.com/json-iterator/go"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

// stdJSON encoding/json 包注册清单
func stdJSON() []*importer.Object {
	return []*importer.Object{
		typeObj("Decoder", reflect.TypeFor[json.Decoder]()),
		typeObj("Encoder", reflect.TypeFor[json.Encoder]()),
		typeObj("Number", reflect.TypeFor[json.Number]()),
		typeObj("RawMessage", reflect.TypeFor[json.RawMessage]()),
		typeObj("Token", reflect.TypeFor[json.Token]()),
		typeObj("Delim", reflect.TypeFor[json.Delim]()),
		typeObj("SyntaxError", reflect.TypeFor[json.SyntaxError]()),
		typeObj("UnmarshalTypeError", reflect.TypeFor[json.UnmarshalTypeError]()),
		typeObj("InvalidUnmarshalError", reflect.TypeFor[json.InvalidUnmarshalError]()),
		typeObj("MarshalerError", reflect.TypeFor[json.MarshalerError]()),
		typeObj("UnsupportedTypeError", reflect.TypeFor[json.UnsupportedTypeError]()),
		typeObj("UnsupportedValueError", reflect.TypeFor[json.UnsupportedValueError]()),
		typeObj("Marshaler", reflect.TypeFor[json.Marshaler]()),
		typeObj("Unmarshaler", reflect.TypeFor[json.Unmarshaler]()),
		funcObj("Marshal", json.Marshal),
		funcObj("MarshalIndent", json.MarshalIndent),
		funcObj("Unmarshal", json.Unmarshal),
		funcObj("Valid", json.Valid),
		funcObj("NewDecoder", json.NewDecoder),
		funcObj("NewEncoder", json.NewEncoder),
		funcObj("Compact", json.Compact),
		funcObj("Indent", json.Indent),
		funcObj("HTMLEscape", json.HTMLEscape),
	}
}

func stdCSV() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[csv.Reader]()),
		typeObj("Writer", reflect.TypeFor[csv.Writer]()),
		typeObj("ParseError", reflect.TypeFor[csv.ParseError]()),
		funcObj("NewReader", csv.NewReader),
		funcObj("NewWriter", csv.NewWriter),
		varCopyObj("ErrBareQuote", csv.ErrBareQuote),
		varCopyObj("ErrQuote", csv.ErrQuote),
		varCopyObj("ErrFieldCount", csv.ErrFieldCount),
	}
}

func stdHex() []*importer.Object {
	return []*importer.Object{
		typeObj("InvalidByteError", reflect.TypeFor[hex.InvalidByteError]()),
		funcObj("EncodeToString", hex.EncodeToString),
		funcObj("DecodeString", hex.DecodeString),
		funcObj("Encode", hex.Encode),
		funcObj("Decode", hex.Decode),
		funcObj("AppendEncode", hex.AppendEncode),
		funcObj("AppendDecode", hex.AppendDecode),
		funcObj("EncodedLen", hex.EncodedLen),
		funcObj("DecodedLen", hex.DecodedLen),
		funcObj("Dump", hex.Dump),
		funcObj("Dumper", hex.Dumper),
		funcObj("NewEncoder", hex.NewEncoder),
		funcObj("NewDecoder", hex.NewDecoder),
	}
}

func stdXML() []*importer.Object {
	return []*importer.Object{
		typeObj("Name", reflect.TypeFor[xml.Name]()),
		typeObj("Attr", reflect.TypeFor[xml.Attr]()),
		typeObj("Decoder", reflect.TypeFor[xml.Decoder]()),
		typeObj("Encoder", reflect.TypeFor[xml.Encoder]()),
		typeObj("StartElement", reflect.TypeFor[xml.StartElement]()),
		typeObj("EndElement", reflect.TypeFor[xml.EndElement]()),
		typeObj("CharData", reflect.TypeFor[xml.CharData]()),
		typeObj("Comment", reflect.TypeFor[xml.Comment]()),
		typeObj("Directive", reflect.TypeFor[xml.Directive]()),
		typeObj("ProcInst", reflect.TypeFor[xml.ProcInst]()),
		typeObj("Token", reflect.TypeFor[xml.Token]()),
		typeObj("TokenReader", reflect.TypeFor[xml.TokenReader]()),
		typeObj("SyntaxError", reflect.TypeFor[xml.SyntaxError]()),
		typeObj("TagPathError", reflect.TypeFor[xml.TagPathError]()),
		typeObj("UnmarshalError", reflect.TypeFor[xml.UnmarshalError]()),
		typeObj("UnsupportedTypeError", reflect.TypeFor[xml.UnsupportedTypeError]()),
		typeObj("Marshaler", reflect.TypeFor[xml.Marshaler]()),
		typeObj("MarshalerAttr", reflect.TypeFor[xml.MarshalerAttr]()),
		typeObj("Unmarshaler", reflect.TypeFor[xml.Unmarshaler]()),
		typeObj("UnmarshalerAttr", reflect.TypeFor[xml.UnmarshalerAttr]()),
		funcObj("Marshal", xml.Marshal),
		funcObj("MarshalIndent", xml.MarshalIndent),
		funcObj("Unmarshal", xml.Unmarshal),
		funcObj("NewDecoder", xml.NewDecoder),
		funcObj("NewEncoder", xml.NewEncoder),
		funcObj("NewTokenDecoder", xml.NewTokenDecoder),
		funcObj("CopyToken", xml.CopyToken),
		funcObj("EscapeText", xml.EscapeText),
		constObj("Header", xml.Header),
	}
}

// stdBase64 encoding/base64 包注册清单
func stdBase64() []*importer.Object {
	return []*importer.Object{
		typeObj("Encoding", reflect.TypeFor[base64.Encoding]()),
		typeObj("CorruptInputError", reflect.TypeFor[base64.CorruptInputError]()),
		funcObj("NewEncoding", base64.NewEncoding),
		funcObj("NewEncoder", base64.NewEncoder),
		funcObj("NewDecoder", base64.NewDecoder),
		constObj("StdPadding", base64.StdPadding),
		constObj("NoPadding", base64.NoPadding),
		varObj("StdEncoding", &base64.StdEncoding, reflect.TypeOf(base64.StdEncoding)),
		varObj("URLEncoding", &base64.URLEncoding, reflect.TypeOf(base64.URLEncoding)),
		varObj("RawStdEncoding", &base64.RawStdEncoding, reflect.TypeOf(base64.RawStdEncoding)),
		varObj("RawURLEncoding", &base64.RawURLEncoding, reflect.TypeOf(base64.RawURLEncoding)),
	}
}

// stdBinary encoding/binary 包注册清单
func stdBinary() []*importer.Object {
	return []*importer.Object{
		typeObj("ByteOrder", reflect.TypeFor[binary.ByteOrder]()),
		typeObj("AppendByteOrder", reflect.TypeFor[binary.AppendByteOrder]()),
		funcObj("Read", binary.Read),
		funcObj("Write", binary.Write),
		funcObj("Size", binary.Size),
		funcObj("Append", binary.Append),
		funcObj("Decode", binary.Decode),
		funcObj("Encode", binary.Encode),
		funcObj("AppendVarint", binary.AppendVarint),
		funcObj("AppendUvarint", binary.AppendUvarint),
		funcObj("PutVarint", binary.PutVarint),
		funcObj("PutUvarint", binary.PutUvarint),
		funcObj("ReadVarint", binary.ReadVarint),
		funcObj("ReadUvarint", binary.ReadUvarint),
		funcObj("Varint", binary.Varint),
		funcObj("Uvarint", binary.Uvarint),
		constObj("MaxVarintLen16", binary.MaxVarintLen16),
		constObj("MaxVarintLen32", binary.MaxVarintLen32),
		constObj("MaxVarintLen64", binary.MaxVarintLen64),
		varObj("BigEndian", &binary.BigEndian, reflect.TypeOf(binary.BigEndian)),
		varObj("LittleEndian", &binary.LittleEndian, reflect.TypeOf(binary.LittleEndian)),
		varCopyObj("NativeEndian", binary.NativeEndian),
	}
}

// stdJSONIter github.com/json-iterator/go 注册清单
func stdJSONIter() []*importer.Object {
	return []*importer.Object{
		funcObj("Get", jsoniter.Get),
		funcObj("Marshal", jsoniter.Marshal),
		funcObj("Unmarshal", jsoniter.Unmarshal),
		typeObj("API", reflect.TypeOf((*jsoniter.API)(nil)).Elem()),
		typeObj("Any", reflect.TypeOf((*jsoniter.Any)(nil)).Elem()),
	}
}
