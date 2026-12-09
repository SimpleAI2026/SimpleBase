package gosdk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestFunctionTriggerMethods(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"items":[{"id":"tr-1","kind":"http"}]}`)
			return
		}
		if r.Method == http.MethodDelete || r.Method == http.MethodPost && r.URL.Path == "/v1/projects/project/one/function-triggers/tr-1/invoke" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{"id":"tr-1","kind":"http"}`)
	})
	ctx := context.Background()
	if triggers, err := c.ListFunctionTriggers(ctx); err != nil || len(triggers) != 1 {
		t.Fatalf("list=%+v err=%v", triggers, err)
	}
	trigger := FunctionTrigger{Kind: "http", Target: "hook", Events: []string{"invoke"}, Enabled: true}
	if _, err := c.CreateFunctionTrigger(ctx, trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateFunctionTrigger(ctx, "tr-1", map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := c.InvokeFunctionTrigger(ctx, "tr-1", map[string]any{"source": "test"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteFunctionTrigger(ctx, "tr-1"); err != nil {
		t.Fatal(err)
	}
}

func TestFunctionTriggerErrorMapping(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"missing"}}`)
	})
	_, err := c.ListFunctionTriggers(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
		t.Fatalf("error=%v", err)
	}
}
