// 文件说明：std_stream.go — 流式缓冲与压缩标准库绑定
//
// 用法：由 packages.go 中的 init 注册，脚本按原标准库路径导入。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdBufio、stdGzip、stdZlib。

package packages

import (
	"bufio"
	"compress/gzip"
	"compress/zlib"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdBufio() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[bufio.Reader]()),
		typeObj("Writer", reflect.TypeFor[bufio.Writer]()),
		typeObj("ReadWriter", reflect.TypeFor[bufio.ReadWriter]()),
		typeObj("Scanner", reflect.TypeFor[bufio.Scanner]()),
		typeObj("SplitFunc", reflect.TypeFor[bufio.SplitFunc]()),
		funcObj("NewReader", bufio.NewReader),
		funcObj("NewReaderSize", bufio.NewReaderSize),
		funcObj("NewWriter", bufio.NewWriter),
		funcObj("NewWriterSize", bufio.NewWriterSize),
		funcObj("NewReadWriter", bufio.NewReadWriter),
		funcObj("NewScanner", bufio.NewScanner),
		funcObj("ScanBytes", bufio.ScanBytes),
		funcObj("ScanLines", bufio.ScanLines),
		funcObj("ScanRunes", bufio.ScanRunes),
		funcObj("ScanWords", bufio.ScanWords),
		constObj("MaxScanTokenSize", bufio.MaxScanTokenSize),
	}
}

func stdGzip() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[gzip.Reader]()),
		typeObj("Writer", reflect.TypeFor[gzip.Writer]()),
		typeObj("Header", reflect.TypeFor[gzip.Header]()),
		funcObj("NewReader", gzip.NewReader),
		funcObj("NewWriter", gzip.NewWriter),
		funcObj("NewWriterLevel", gzip.NewWriterLevel),
		constObj("DefaultCompression", gzip.DefaultCompression),
		constObj("NoCompression", gzip.NoCompression),
		constObj("BestSpeed", gzip.BestSpeed),
		constObj("BestCompression", gzip.BestCompression),
		constObj("HuffmanOnly", gzip.HuffmanOnly),
	}
}

func stdZlib() []*importer.Object {
	return []*importer.Object{
		typeObj("Writer", reflect.TypeFor[zlib.Writer]()),
		funcObj("NewReader", zlib.NewReader),
		funcObj("NewReaderDict", zlib.NewReaderDict),
		funcObj("NewWriter", zlib.NewWriter),
		funcObj("NewWriterLevel", zlib.NewWriterLevel),
		funcObj("NewWriterLevelDict", zlib.NewWriterLevelDict),
		constObj("DefaultCompression", zlib.DefaultCompression),
		constObj("NoCompression", zlib.NoCompression),
		constObj("BestSpeed", zlib.BestSpeed),
		constObj("BestCompression", zlib.BestCompression),
		constObj("HuffmanOnly", zlib.HuffmanOnly),
	}
}
