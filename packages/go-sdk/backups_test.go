package gosdk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestBackupMethods(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"items":[{"id":"backup-1","status":"ready"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/projects/project/one/backups":
			_, _ = io.WriteString(w, `{"id":"backup-1","status":"ready"}`)
		case r.URL.Query().Get("fail") == "1":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	ctx := context.Background()
	if backups, err := c.ListBackups(ctx); err != nil || len(backups) != 1 {
		t.Fatalf("list=%+v err=%v", backups, err)
	}
	if backup, err := c.CreateBackup(ctx); err != nil || backup.ID != "backup-1" {
		t.Fatalf("create=%+v err=%v", backup, err)
	}
	if err := c.DeleteBackup(ctx, "backup-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.RestoreBackup(ctx, "backup-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteBackup(ctx, ""); err == nil {
		t.Fatal("empty delete id accepted")
	}
	if err := c.RestoreBackup(ctx, ""); err == nil {
		t.Fatal("empty restore id accepted")
	}
}

func TestBackupErrorMapping(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":"forbidden","message":"denied"}}`)
	})
	_, err := c.ListBackups(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "forbidden" {
		t.Fatalf("error=%v", err)
	}
}
