package gosdk

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStorageSiteAndPublicMethods(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/projects/project/one/s3/site":
			_, _ = io.WriteString(w, `{"publishable":true,"mode":"path"}`)
		case "/v1/projects/project/one/s3/public":
			_, _ = io.WriteString(w, `{"public":true,"publicUrl":"https://example.test/site"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	if site, err := c.GetSite(ctx); err != nil || !site.Publishable {
		t.Fatalf("site=%+v err=%v", site, err)
	}
	if _, err := c.SetPublic(ctx, "web/", "folder", true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetPublicFolder(ctx, "web/", true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetPublic(ctx, "web/", "invalid", true); err == nil {
		t.Fatal("invalid public kind accepted")
	}
}

func TestUploadContentTypeInference(t *testing.T) {
	var gotTypes []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = reader.NextPart()
		part, err := reader.NextPart()
		if err != nil {
			t.Error(err)
			return
		}
		gotTypes = append(gotTypes, part.Header.Get("Content-Type"))
		_, _ = io.WriteString(w, `{"key":"file","size":1}`)
	})
	ctx := context.Background()
	for _, tc := range []struct{ filename, contentType string }{
		{"file.txt", "application/custom"},
		{"file.txt", ""},
		{"file.unknown-extension", ""},
	} {
		if _, err := c.UploadObject(ctx, "file", strings.NewReader("x"), tc.filename, tc.contentType); err != nil {
			t.Fatal(err)
		}
	}
	if len(gotTypes) != 3 || gotTypes[0] != "application/custom" || !strings.HasPrefix(gotTypes[1], "text/plain") || gotTypes[2] != "application/octet-stream" {
		t.Fatalf("content types = %v", gotTypes)
	}
	if _, err := c.UploadObject(ctx, "file", nil, "", ""); err == nil {
		t.Fatal("nil upload body accepted")
	}
	if _, err := c.UploadObject(ctx, "../file", strings.NewReader("x"), "", ""); err == nil {
		t.Fatal("invalid upload key accepted")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write full") }

func TestExportCollectionWritesAndErrors(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "id,title\n1,one\n")
	})
	ctx := context.Background()
	var output bytes.Buffer
	if err := c.ExportCollection(ctx, "tasks", ExportQuery{}, &output); err != nil || output.String() != "id,title\n1,one\n" {
		t.Fatalf("export=%q err=%v", output.String(), err)
	}
	if err := c.ExportCollection(ctx, "tasks", ExportQuery{}, nil); err == nil {
		t.Fatal("nil export writer accepted")
	}
	if err := c.ExportCollection(ctx, "tasks", ExportQuery{}, failingWriter{}); err == nil || !strings.Contains(err.Error(), "write full") {
		t.Fatalf("writer error=%v", err)
	}
}
