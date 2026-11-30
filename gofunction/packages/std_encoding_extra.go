// 文件说明：std_encoding_extra.go — 通用编码与 MIME 格式绑定。
//
// 用法：由 packages.go 注册，脚本按标准库路径导入。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdEncoding、stdASCII85、stdASN1、stdBase32、stdGob、stdPEM、stdMIME、stdQuotedPrintable。

package packages

import (
	"encoding"
	"encoding/ascii85"
	"encoding/asn1"
	"encoding/base32"
	"encoding/gob"
	"encoding/pem"
	"mime"
	"mime/quotedprintable"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdEncoding() []*importer.Object {
	return []*importer.Object{
		typeObj("BinaryAppender", reflect.TypeFor[encoding.BinaryAppender]()),
		typeObj("BinaryMarshaler", reflect.TypeFor[encoding.BinaryMarshaler]()),
		typeObj("BinaryUnmarshaler", reflect.TypeFor[encoding.BinaryUnmarshaler]()),
		typeObj("TextAppender", reflect.TypeFor[encoding.TextAppender]()),
		typeObj("TextMarshaler", reflect.TypeFor[encoding.TextMarshaler]()),
		typeObj("TextUnmarshaler", reflect.TypeFor[encoding.TextUnmarshaler]()),
	}
}

func stdASCII85() []*importer.Object {
	return []*importer.Object{
		typeObj("CorruptInputError", reflect.TypeFor[ascii85.CorruptInputError]()),
		funcObj("Encode", ascii85.Encode),
		funcObj("Decode", ascii85.Decode),
		funcObj("MaxEncodedLen", ascii85.MaxEncodedLen),
		funcObj("NewEncoder", ascii85.NewEncoder),
		funcObj("NewDecoder", ascii85.NewDecoder),
	}
}

func stdASN1() []*importer.Object {
	return []*importer.Object{
		typeObj("BitString", reflect.TypeFor[asn1.BitString]()),
		typeObj("Enumerated", reflect.TypeFor[asn1.Enumerated]()),
		typeObj("Flag", reflect.TypeFor[asn1.Flag]()),
		typeObj("ObjectIdentifier", reflect.TypeFor[asn1.ObjectIdentifier]()),
		typeObj("RawContent", reflect.TypeFor[asn1.RawContent]()),
		typeObj("RawValue", reflect.TypeFor[asn1.RawValue]()),
		typeObj("StructuralError", reflect.TypeFor[asn1.StructuralError]()),
		typeObj("SyntaxError", reflect.TypeFor[asn1.SyntaxError]()),
		funcObj("Marshal", asn1.Marshal),
		funcObj("MarshalWithParams", asn1.MarshalWithParams),
		funcObj("Unmarshal", asn1.Unmarshal),
		funcObj("UnmarshalWithParams", asn1.UnmarshalWithParams),
		constObj("ClassUniversal", asn1.ClassUniversal),
		constObj("ClassApplication", asn1.ClassApplication),
		constObj("ClassContextSpecific", asn1.ClassContextSpecific),
		constObj("ClassPrivate", asn1.ClassPrivate),
		constObj("TagBoolean", asn1.TagBoolean),
		constObj("TagInteger", asn1.TagInteger),
		constObj("TagBitString", asn1.TagBitString),
		constObj("TagOctetString", asn1.TagOctetString),
		constObj("TagNull", asn1.TagNull),
		constObj("TagOID", asn1.TagOID),
		constObj("TagSequence", asn1.TagSequence),
		constObj("TagSet", asn1.TagSet),
	}
}

func stdBase32() []*importer.Object {
	return []*importer.Object{
		typeObj("Encoding", reflect.TypeFor[base32.Encoding]()),
		typeObj("CorruptInputError", reflect.TypeFor[base32.CorruptInputError]()),
		funcObj("NewEncoding", base32.NewEncoding),
		funcObj("NewEncoder", base32.NewEncoder),
		funcObj("NewDecoder", base32.NewDecoder),
		constObj("StdPadding", base32.StdPadding),
		constObj("NoPadding", base32.NoPadding),
		varCopyObj("StdEncoding", base32.StdEncoding),
		varCopyObj("HexEncoding", base32.HexEncoding),
	}
}

func stdGob() []*importer.Object {
	return []*importer.Object{
		typeObj("Encoder", reflect.TypeFor[gob.Encoder]()),
		typeObj("Decoder", reflect.TypeFor[gob.Decoder]()),
		typeObj("GobEncoder", reflect.TypeFor[gob.GobEncoder]()),
		typeObj("GobDecoder", reflect.TypeFor[gob.GobDecoder]()),
		funcObj("NewEncoder", gob.NewEncoder),
		funcObj("NewDecoder", gob.NewDecoder),
	}
}

func stdPEM() []*importer.Object {
	return []*importer.Object{
		typeObj("Block", reflect.TypeFor[pem.Block]()),
		funcObj("Decode", pem.Decode),
		funcObj("Encode", pem.Encode),
		funcObj("EncodeToMemory", pem.EncodeToMemory),
	}
}

func stdMIME() []*importer.Object {
	return []*importer.Object{
		typeObj("WordDecoder", reflect.TypeFor[mime.WordDecoder]()),
		typeObj("WordEncoder", reflect.TypeFor[mime.WordEncoder]()),
		funcObj("FormatMediaType", mime.FormatMediaType),
		funcObj("ParseMediaType", mime.ParseMediaType),
		constObj("BEncoding", mime.BEncoding),
		constObj("QEncoding", mime.QEncoding),
		varCopyObj("ErrInvalidMediaParameter", mime.ErrInvalidMediaParameter),
	}
}

func stdQuotedPrintable() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[quotedprintable.Reader]()),
		typeObj("Writer", reflect.TypeFor[quotedprintable.Writer]()),
		funcObj("NewReader", quotedprintable.NewReader),
		funcObj("NewWriter", quotedprintable.NewWriter),
	}
}
