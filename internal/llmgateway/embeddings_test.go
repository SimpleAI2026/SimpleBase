// 文件说明：embeddings_test.go — OpenAI 兼容 embeddings 的真实 HTTP 与脱敏追踪测试
package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddingsOpenAICompatible(t *testing.T) {
	const inputText = "text-that-must-not-be-traced"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "text-embedding-3-small" || len(body.Input) != 1 || body.Input[0] != inputText {
			t.Errorf("unexpected body: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"text-embedding-3-small","data":[{"index":0,"embedding":[0.125,0.25]}],"usage":{"prompt_tokens":2,"total_tokens":2}}`))
	}))
	defer server.Close()
	tracer := &fakeTracer{}
	svc := NewService(&fakeResolver{providers: ProjectProviders{Default: "openai", Providers: []ProviderConfig{{
		Name: "openai", APIKey: "test-key", BaseURL: server.URL + "/v1", Model: "text-embedding-3-small",
	}}}}, nil, tracer, nil)
	resp, err := svc.Embeddings(context.Background(), "p1", EmbeddingsRequest{Input: []string{inputText}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 1 || len(resp.Data[0].Embedding) != 2 || resp.Usage.TotalTokens != 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	traces := tracer.snapshot()
	if len(traces) != 1 {
		t.Fatalf("traces=%d", len(traces))
	}
	serialized := traces[0].InputJSON + traces[0].OutputJSON
	if strings.Contains(serialized, inputText) || strings.Contains(serialized, "0.125") || !strings.Contains(serialized, `"dimensions":2`) {
		t.Fatalf("embedding trace leaked content: %s", serialized)
	}
}

func TestEmbeddingsUnsupportedProvider(t *testing.T) {
	svc := NewService(&fakeResolver{providers: ProjectProviders{Default: "anthropic", Providers: []ProviderConfig{{
		Name: "anthropic", APIKey: "test-key", Model: "claude",
	}}}}, nil, nil, nil)
	_, err := svc.Embeddings(context.Background(), "p1", EmbeddingsRequest{Input: []string{"hello"}})
	if !errors.Is(err, ErrEmbeddingsUnsupported) {
		t.Fatalf("want ErrEmbeddingsUnsupported, got %v", err)
	}
}

func TestEmbeddingsUpstreamFailureIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("provider-secret-in-body"))
	}))
	defer server.Close()
	tracer := &fakeTracer{}
	svc := NewService(&fakeResolver{providers: ProjectProviders{Default: "openai", Providers: []ProviderConfig{{
		Name: "openai", APIKey: "test-key", BaseURL: server.URL + "/v1", Model: "embedding",
	}}}}, nil, tracer, nil)
	_, err := svc.Embeddings(context.Background(), "p1", EmbeddingsRequest{Input: []string{"hello"}})
	if !errors.Is(err, ErrEmbeddingsFailed) || strings.Contains(err.Error(), "provider-secret") {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, trace := range tracer.snapshot() {
		if strings.Contains(trace.ErrorMessage+trace.InputJSON+trace.OutputJSON, "provider-secret") {
			t.Fatal("trace leaked upstream body")
		}
	}
}
