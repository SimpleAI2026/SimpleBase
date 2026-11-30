// 文件说明：std_archive.go — ZIP 和 TAR 的流式绑定。
//
// 用法：脚本通过 io.Reader 或 io.Writer 读写归档内容。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdZip、stdTar。

package packages

import (
	"archive/tar"
	"archive/zip"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdZip() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[zip.Reader]()),
		typeObj("Writer", reflect.TypeFor[zip.Writer]()),
		typeObj("File", reflect.TypeFor[zip.File]()),
		typeObj("FileHeader", reflect.TypeFor[zip.FileHeader]()),
		funcObj("NewReader", zip.NewReader),
		funcObj("NewWriter", zip.NewWriter),
		funcObj("FileInfoHeader", zip.FileInfoHeader),
		constObj("Store", zip.Store),
		constObj("Deflate", zip.Deflate),
		varCopyObj("ErrFormat", zip.ErrFormat),
		varCopyObj("ErrAlgorithm", zip.ErrAlgorithm),
		varCopyObj("ErrChecksum", zip.ErrChecksum),
		varCopyObj("ErrInsecurePath", zip.ErrInsecurePath),
	}
}

func stdTar() []*importer.Object {
	return []*importer.Object{
		typeObj("Reader", reflect.TypeFor[tar.Reader]()),
		typeObj("Writer", reflect.TypeFor[tar.Writer]()),
		typeObj("Header", reflect.TypeFor[tar.Header]()),
		typeObj("Format", reflect.TypeFor[tar.Format]()),
		funcObj("NewReader", tar.NewReader),
		funcObj("NewWriter", tar.NewWriter),
		funcObj("FileInfoHeader", tar.FileInfoHeader),
		constObj("TypeReg", byte(tar.TypeReg)),
		constObj("TypeDir", byte(tar.TypeDir)),
		constObj("TypeLink", byte(tar.TypeLink)),
		constObj("TypeSymlink", byte(tar.TypeSymlink)),
		constObj("FormatUnknown", tar.FormatUnknown),
		constObj("FormatUSTAR", tar.FormatUSTAR),
		constObj("FormatPAX", tar.FormatPAX),
		constObj("FormatGNU", tar.FormatGNU),
		varCopyObj("ErrHeader", tar.ErrHeader),
		varCopyObj("ErrWriteTooLong", tar.ErrWriteTooLong),
		varCopyObj("ErrInsecurePath", tar.ErrInsecurePath),
	}
}
