package gosdk

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDocumentAndSchemaMethods(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/documents/doc/one") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"doc/one","data":{"title":"one"}}`)
		case strings.HasSuffix(path, "/documents/doc/one") && r.Method == http.MethodPatch:
			_, _ = io.WriteString(w, `{"id":"doc/one","title":"patched"}`)
		case strings.HasSuffix(path, "/documents/batch"):
			_, _ = io.WriteString(w, `{"items":[{"id":"one","data":{}}]}`)
		case strings.HasSuffix(path, "/meta/dry-run-view"):
			_, _ = io.WriteString(w, `{"columns":["id"],"fields":[],"items":[],"scanned":1}`)
		case strings.HasSuffix(path, "/meta") && r.URL.Query().Get("dry_run") == "1":
			_, _ = io.WriteString(w, `{"invalid":[],"scanned":2,"truncated":true}`)
		case strings.HasSuffix(path, "/meta") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"name":"tasks","fields":[]}`)
		case strings.HasSuffix(path, "/meta") && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"name":"tasks","fields":[]}`)
		case strings.HasSuffix(path, "/meta") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(path, "/collections/tasks") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
		}
	})
	ctx := context.Background()
	if doc, err := c.GetDocument(ctx, "tasks", "doc/one"); err != nil || doc.ID != "doc/one" {
		t.Fatalf("get=%+v err=%v", doc, err)
	}
	if doc, err := c.PatchDocument(ctx, "tasks", "doc/one", Document{"title": "patched"}); err != nil || doc["title"] != "patched" {
		t.Fatalf("patch=%+v err=%v", doc, err)
	}
	if docs, err := c.BatchDocuments(ctx, "tasks", []Document{{"title": "one"}}); err != nil || len(docs) != 1 {
		t.Fatalf("batch=%+v err=%v", docs, err)
	}
	if err := c.TruncateCollection(ctx, "tasks"); err != nil {
		t.Fatal(err)
	}
	if schema, err := c.GetCollectionSchema(ctx, "tasks"); err != nil || schema.Name != "tasks" {
		t.Fatalf("get schema=%+v err=%v", schema, err)
	}
	schema := CollectionSchema{Name: "tasks", Fields: []CollectionField{}}
	if _, err := c.PutCollectionSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}
	if result, err := c.DryRunCollectionSchema(ctx, schema); err != nil || !result.Truncated {
		t.Fatalf("dry schema=%+v err=%v", result, err)
	}
	if result, err := c.DryRunView(ctx, "tasks", "SELECT 1"); err != nil || result.Scanned != 1 {
		t.Fatalf("dry view=%+v err=%v", result, err)
	}
	if err := c.DeleteCollectionSchema(ctx, "tasks"); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionNamesRejectedLocally(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request should not reach server: %s", r.URL.Path)
	})
	ctx := context.Background()
	for _, name := range []string{"_x", "1x", strings.Repeat("a", 64)} {
		if _, err := c.GetDocument(ctx, name, "id"); err == nil {
			t.Errorf("GetDocument accepted %q", name)
		}
		if _, err := c.PatchDocument(ctx, name, "id", Document{}); err == nil {
			t.Errorf("PatchDocument accepted %q", name)
		}
		if _, err := c.BatchDocuments(ctx, name, nil); err == nil {
			t.Errorf("BatchDocuments accepted %q", name)
		}
		if err := c.TruncateCollection(ctx, name); err == nil {
			t.Errorf("TruncateCollection accepted %q", name)
		}
		if _, err := c.GetCollectionSchema(ctx, name); err == nil {
			t.Errorf("GetCollectionSchema accepted %q", name)
		}
		if _, err := c.PutCollectionSchema(ctx, CollectionSchema{Name: name}); err == nil {
			t.Errorf("PutCollectionSchema accepted %q", name)
		}
		if _, err := c.DryRunCollectionSchema(ctx, CollectionSchema{Name: name}); err == nil {
			t.Errorf("DryRunCollectionSchema accepted %q", name)
		}
		if _, err := c.DryRunView(ctx, name, "SELECT 1"); err == nil {
			t.Errorf("DryRunView accepted %q", name)
		}
		if err := c.DeleteCollectionSchema(ctx, name); err == nil {
			t.Errorf("DeleteCollectionSchema accepted %q", name)
		}
	}
}
