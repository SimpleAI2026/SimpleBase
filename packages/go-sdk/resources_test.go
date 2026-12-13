package gosdk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestResourceDefaultsAndValidation(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/test"):
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if nested, ok := body["body"].(map[string]any); !ok || len(nested) != 0 {
				t.Errorf("default test body=%v", body["body"])
			}
			_, _ = io.WriteString(w, `{"ok":true,"data":{}}`)
		case strings.HasPrefix(r.URL.Path, "/go/"):
			_, _ = io.WriteString(w, `{"answer":42}`)
		case strings.HasSuffix(r.URL.Path, "/settings"):
			_, _ = io.WriteString(w, `{}`)
		case strings.HasSuffix(r.URL.Path, "/gofunctions"):
			_, _ = io.WriteString(w, `{"id":"fn","name":"hello"}`)
		case strings.HasSuffix(r.URL.Path, "/users"):
			_, _ = io.WriteString(w, `{"users":[],"total":2}`)
		case strings.HasSuffix(r.URL.Path, "/audit"):
			_, _ = io.WriteString(w, `{"operations":[],"limit":50}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	if _, err := c.CreateFunction(ctx, "hello", "package main", "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.TestFunction(ctx, "hello", "1", "Handler", nil); err != nil {
		t.Fatal(err)
	}
	result, err := c.InvokeFunction(ctx, "hello", "Handler", nil)
	if err != nil || string(result.Data) != `{"answer":42}` {
		t.Fatalf("invoke=%+v err=%v", result, err)
	}
	if _, err := c.PutSettings(ctx, nil); err != nil {
		t.Fatal(err)
	}
	users, err := c.ListUsers(ctx, 0, "")
	if err != nil || users.Total != 2 {
		t.Fatalf("users=%+v err=%v", users, err)
	}
	if _, err := c.ListAudit(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.KVExec(ctx, nil); err == nil {
		t.Fatal("empty KV command accepted")
	}
	if _, err := c.GetFunction(ctx, ""); err == nil {
		t.Fatal("empty function name accepted")
	}
	if _, err := c.InvokeFunction(ctx, "", "Handler", nil); err == nil {
		t.Fatal("empty invoke name accepted")
	}
	if _, err := c.GetDatabase(ctx, ""); err == nil {
		t.Fatal("empty database id accepted")
	}
	if _, err := c.DeleteDatabase(ctx, ""); err == nil {
		t.Fatal("empty delete database id accepted")
	}
}

func TestDocumentQueryAllParameters(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		for key, want := range map[string]string{
			"limit": "10", "cursor": "next", "offset": "2", "sort": "-created",
			"filter": "active=true", "fields": "id,title", "count": "1",
		} {
			if q.Get(key) != want {
				t.Errorf("%s=%q want %q", key, q.Get(key), want)
			}
		}
		_, _ = io.WriteString(w, `{"rows":[],"items":[]}`)
	})
	_, err := c.ListDocumentsWithOptions(context.Background(), "tasks", DocumentQuery{
		Limit: 10, Cursor: "next", Offset: 2, Sort: "-created", Filter: "active=true", Fields: []string{"id", "title"}, Count: true,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCollectionImportValidationAndDecodeError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "text/csv" {
			t.Errorf("Content-Type=%q", r.Header.Get("Content-Type"))
		}
		_, _ = io.WriteString(w, "not-json")
	})
	ctx := context.Background()
	if _, err := c.ImportCollection(ctx, "tasks", "xml", false, strings.NewReader("x")); err == nil {
		t.Fatal("unsupported import format accepted")
	}
	if _, err := c.ImportCollection(ctx, "tasks", "csv", false, strings.NewReader("id\n1\n")); err == nil || !strings.Contains(err.Error(), "decode import") {
		t.Fatalf("decode error=%v", err)
	}
}
