// 文件说明：write_conflict_test.go — godatabase.ErrWriteConflict 映射为 409 write_conflict
//
// 用法
//
//	go test ./internal/api/httpkit -run 'TestWriteConflictMapsTo409'
//
// 主要符号
//
//	TestWriteConflictMapsTo409

package httpkit

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase"
)

func TestWriteConflictMapsTo409(t *testing.T) {
	err := fmt.Errorf("%w: TransactionContext Error: Conflict on update!", godatabase.ErrWriteConflict)
	ae := Error(err, "rid-1")
	if ae == nil || ae.HTTPStatus != http.StatusConflict || ae.Body.Error.Code != "write_conflict" {
		t.Fatalf("mapped = %#v, want 409 write_conflict", ae)
	}
	// 响应只带固定文案，不透出引擎原文。
	if msg := ae.Body.Error.Message; strings.Contains(msg, "TransactionContext") || strings.Contains(msg, "Conflict on") {
		t.Fatalf("response message leaks engine text: %q", msg)
	}
}
