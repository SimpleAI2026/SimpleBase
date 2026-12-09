// 文件说明：oai_embeddings_test.go — OpenAI embeddings 请求、响应与错误信封测试
package llmhttp

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
)

func TestEmbeddingsEndpoint(t *testing.T) {
	svc := &fakeLLMSvc{embeddingResp: llmgateway.EmbeddingsResponse{
		Model: "text-embedding-3-small", Provider: "openai",
		Data:  []llmgateway.Embedding{{Index: 0, Embedding: []float64{0.1, 0.2}}},
		Usage: llmgateway.Usage{PromptTokens: 3, TotalTokens: 3},
	}}
	audit := &fakeAudit{}
	h := NewLLMHandler(svc, &fakeUsage{}, audit, nil)
	e := setupLLMRouter(t, h, true, true)
	rec := doRequest(e, http.MethodPost, "/v1/embeddings", map[string]any{"model": "text-embedding-3-small", "input": []string{"hello"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.lastEmbeddingReq.Model != "text-embedding-3-small" || len(svc.lastEmbeddingReq.Input) != 1 {
		t.Fatalf("unexpected request: %+v", svc.lastEmbeddingReq)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"object":"list"`) || !strings.Contains(body, `"embedding":[0.1,0.2]`) || !strings.Contains(body, `"total_tokens":3`) {
		t.Fatalf("unexpected response: %s", body)
	}
	if strings.Contains(audit.last.Detail, "hello") {
		t.Fatal("audit must not contain embedding input text")
	}
}

func TestEmbeddingsEndpointErrors(t *testing.T) {
	svc := &fakeLLMSvc{embeddingErr: llmgateway.ErrEmbeddingsUnsupported}
	h := NewLLMHandler(svc, nil, nil, nil)
	e := setupLLMRouter(t, h, true, true)
	rec := doRequest(e, http.MethodPost, "/v1/embeddings", map[string]any{"model": "m", "input": "hello"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"embeddings_not_supported"`) {
		t.Fatalf("unsupported: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(e, http.MethodPost, "/v1/embeddings", map[string]any{"model": "m", "input": []string{}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty input: %d %s", rec.Code, rec.Body.String())
	}
	svc.embeddingErr = errors.Join(llmgateway.ErrEmbeddingsFailed, errors.New("upstream body must not leak"))
	rec = doRequest(e, http.MethodPost, "/v1/embeddings", map[string]any{"model": "m", "input": "hello"})
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "upstream body") {
		t.Fatalf("upstream failure leaked: %d %s", rec.Code, rec.Body.String())
	}
}
