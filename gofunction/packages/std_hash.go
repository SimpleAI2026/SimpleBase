// 文件说明：std_hash.go — 摘要、校验和与 HMAC 标准库绑定
//
// 用法：由 packages.go 中的 init 注册，脚本按原标准库路径导入。
// 调用架构：packages.go → 本文件 → importer 与 Go 标准库。
// 主要符号：stdHash、stdCRC32、stdMD5、stdSHA1、stdSHA256、stdSHA512、stdHMAC。

package packages

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"hash"
	"hash/crc32"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

func stdHash() []*importer.Object {
	return []*importer.Object{
		typeObj("Hash", reflect.TypeFor[hash.Hash]()),
		typeObj("Hash32", reflect.TypeFor[hash.Hash32]()),
		typeObj("Hash64", reflect.TypeFor[hash.Hash64]()),
	}
}

func stdCRC32() []*importer.Object {
	return []*importer.Object{
		typeObj("Table", reflect.TypeFor[crc32.Table]()),
		funcObj("MakeTable", crc32.MakeTable),
		funcObj("New", crc32.New),
		funcObj("NewIEEE", crc32.NewIEEE),
		funcObj("Checksum", crc32.Checksum),
		funcObj("ChecksumIEEE", crc32.ChecksumIEEE),
		funcObj("Update", crc32.Update),
		constObj("Size", crc32.Size),
		constObj("IEEE", uint32(crc32.IEEE)),
		constObj("Castagnoli", uint32(crc32.Castagnoli)),
		constObj("Koopman", uint32(crc32.Koopman)),
	}
}

func stdMD5() []*importer.Object {
	return []*importer.Object{
		funcObj("New", md5.New),
		funcObj("Sum", md5.Sum),
		constObj("Size", md5.Size),
		constObj("BlockSize", md5.BlockSize),
	}
}

func stdSHA1() []*importer.Object {
	return []*importer.Object{
		funcObj("New", sha1.New),
		funcObj("Sum", sha1.Sum),
		constObj("Size", sha1.Size),
		constObj("BlockSize", sha1.BlockSize),
	}
}

func stdSHA256() []*importer.Object {
	return []*importer.Object{
		funcObj("New", sha256.New),
		funcObj("New224", sha256.New224),
		funcObj("Sum256", sha256.Sum256),
		funcObj("Sum224", sha256.Sum224),
		constObj("Size", sha256.Size),
		constObj("Size224", sha256.Size224),
		constObj("BlockSize", sha256.BlockSize),
	}
}

func stdSHA512() []*importer.Object {
	return []*importer.Object{
		funcObj("New", sha512.New),
		funcObj("New384", sha512.New384),
		funcObj("New512_224", sha512.New512_224),
		funcObj("New512_256", sha512.New512_256),
		funcObj("Sum512", sha512.Sum512),
		funcObj("Sum384", sha512.Sum384),
		funcObj("Sum512_224", sha512.Sum512_224),
		funcObj("Sum512_256", sha512.Sum512_256),
		constObj("Size", sha512.Size),
		constObj("Size384", sha512.Size384),
		constObj("Size224", sha512.Size224),
		constObj("Size256", sha512.Size256),
		constObj("BlockSize", sha512.BlockSize),
	}
}

func stdHMAC() []*importer.Object {
	return []*importer.Object{
		funcObj("New", hmac.New),
		funcObj("Equal", hmac.Equal),
	}
}
