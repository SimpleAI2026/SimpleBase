// 文件说明：linefilter_test.go — ACP 行过滤的随机分块与上限属性测试
//
// 用法：GOWORK=off go test -race ./acp -run TestLineFilterChunkProperties
package acp

import (
	"io"
	"math/rand"
	"strings"
	"testing"
)

type randomChunkReader struct {
	source string
	offset int
	rand   *rand.Rand
}

func (r *randomChunkReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.source) {
		return 0, io.EOF
	}
	limit := r.rand.Intn(len(p)) + 1
	if limit > len(p) {
		limit = len(p)
	}
	n := copy(p[:limit], r.source[r.offset:])
	r.offset += n
	return n, nil
}

func TestLineFilterChunkProperties(t *testing.T) {
	for caseID := 0; caseID < 200; caseID++ {
		input := strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"result":{"value":"hello"}}` + "\n",
			`{"jsonrpc":"2.0","method":"session/update","params":{"value":"世界"}}` + "\n",
			`{"jsonrpc":"2.0","id":null,"method":"session/update","params":{}}` + "\n",
		}, "")
		reader := &randomChunkReader{source: input, rand: rand.New(rand.NewSource(int64(caseID + 1)))}
		filter := newLineFilter(reader, nil)
		chunkSize := caseID%17 + 1
		out, err := io.ReadAll(struct{ io.Reader }{Reader: readerFunc(func(p []byte) (int, error) {
			if len(p) > chunkSize {
				p = p[:chunkSize]
			}
			return filter.Read(p)
		})})
		if err != nil || string(out) != input {
			t.Fatalf("case=%d chunk=%d 输出不一致: err=%v\nout=%q\nwant=%q", caseID, chunkSize, err, out, input)
		}
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }
