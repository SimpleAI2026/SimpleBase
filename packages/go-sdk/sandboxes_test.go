package gosdk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestSandboxMethods(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-SimpleBase-Project"); got != "project/one" {
			t.Errorf("project header = %q", got)
		}
		switch r.URL.Path {
		case "/e2b/ext/capabilities":
			_, _ = io.WriteString(w, `{"available":false,"reason":"disabled","backend":"local","images":[]}`)
		case "/e2b/v2/sandboxes":
			if r.Method == http.MethodGet {
				if r.URL.RawQuery != "" && (r.URL.Query().Get("state") != "running" || r.URL.Query().Get("limit") != "10") {
					t.Errorf("query=%s", r.URL.RawQuery)
				}
				_, _ = io.WriteString(w, `[]`)
			} else {
				_, _ = io.WriteString(w, `{"sandboxID":"sb-1","templateID":"base"}`)
			}
		case "/e2b/sandboxes/sb-1":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
			} else {
				_, _ = io.WriteString(w, `{"sandboxID":"sb-1"}`)
			}
		case "/e2b/v2/sandboxes/sb-1/connect":
			_, _ = io.WriteString(w, `{"sandboxID":"sb-1","state":"running"}`)
		case "/e2b/sandboxes/sb-1/pause":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	ctx := context.Background()
	if caps, err := c.SandboxCapabilities(ctx); err != nil || caps.Available || caps.Reason != "disabled" {
		t.Fatalf("caps=%+v err=%v", caps, err)
	}
	if boxes, err := c.ListSandboxes(ctx, "running", 10); err != nil || len(boxes) != 0 {
		t.Fatalf("list=%+v err=%v", boxes, err)
	}
	if _, err := c.ListSandboxes(ctx, "", 0); err != nil {
		t.Fatal(err)
	}
	if box, err := c.CreateSandbox(ctx, CreateSandboxInput{Name: "demo", TemplateID: "base", TimeoutS: 60, Metadata: map[string]string{"a": "b"}}); err != nil || box.ID != "sb-1" {
		t.Fatalf("create=%+v err=%v", box, err)
	}
	if _, err := c.CreateSandbox(ctx, CreateSandboxInput{}); err != nil {
		t.Fatal(err)
	}
	if box, err := c.GetSandbox(ctx, "sb-1"); err != nil || box.ID != "sb-1" {
		t.Fatalf("get=%+v err=%v", box, err)
	}
	if box, err := c.ConnectSandbox(ctx, "sb-1", 120); err != nil || box.State != "running" {
		t.Fatalf("connect=%+v err=%v", box, err)
	}
	if _, err := c.ConnectSandbox(ctx, "sb-1", 0); err != nil {
		t.Fatal(err)
	}
	if err := c.PauseSandbox(ctx, "sb-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSandbox(ctx, "sb-1"); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxErrorMapping(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error_code":"sandbox_unavailable","message":"disabled"}`)
	})
	_, err := c.SandboxCapabilities(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "sandbox_unavailable" {
		t.Fatalf("error=%v", err)
	}
}
