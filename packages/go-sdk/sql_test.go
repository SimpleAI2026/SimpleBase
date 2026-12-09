package gosdk

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExecuteAndBatchValidation(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/execute"):
			_, _ = io.WriteString(w, `{"rows_affected":2}`)
		case strings.HasSuffix(r.URL.Path, "/batch"):
			_, _ = io.WriteString(w, `{"results":[{"index":0,"error_code":"constraint_failed","error_message":"duplicate"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	result, err := c.Execute(ctx, "UPDATE t SET a=1", nil)
	if err != nil || result.RowsAffected != 2 {
		t.Fatalf("execute=%+v err=%v", result, err)
	}
	if _, err := c.Execute(ctx, " ", nil); err == nil || !strings.Contains(err.Error(), "SQL is required") {
		t.Fatalf("empty execute error=%v", err)
	}
	if _, err := c.Query(ctx, "", nil, 0); err == nil {
		t.Fatal("empty query accepted")
	}
	if _, err := c.Batch(ctx, nil, true); err == nil {
		t.Fatal("empty batch accepted")
	}
	if _, err := c.Batch(ctx, []SQLStatement{{SQL: ""}}, true); err == nil {
		t.Fatal("empty batch statement accepted")
	}
	batch, err := c.Batch(ctx, []SQLStatement{{SQL: "INSERT INTO t VALUES (1)"}}, false)
	if err != nil || len(batch.Results) != 1 || batch.Results[0].ErrorCode != "constraint_failed" {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
}
