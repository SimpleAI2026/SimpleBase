// 文件说明：oai_embeddings.go — OpenAI 兼容 POST /v1/embeddings 的 HTTP 适配
package llmhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
)

type embeddingsService interface {
	Embeddings(ctx context.Context, projectID string, req llmgateway.EmbeddingsRequest) (llmgateway.EmbeddingsResponse, error)
}

type oaiEmbeddingsRequest struct {
	Model string          `json:"model"`
	Input json.RawMessage `json:"input"`
}

func (r oaiEmbeddingsRequest) inputs() ([]string, error) {
	var single string
	if err := json.Unmarshal(r.Input, &single); err == nil {
		if strings.TrimSpace(single) == "" {
			return nil, errors.New("input must not be empty")
		}
		return []string{single}, nil
	}
	var many []string
	if err := json.Unmarshal(r.Input, &many); err != nil || len(many) == 0 || len(many) > 100 {
		return nil, errors.New("input must be a string or an array of 1..100 strings")
	}
	for _, input := range many {
		if strings.TrimSpace(input) == "" {
			return nil, errors.New("input items must not be empty")
		}
	}
	return many, nil
}

type oaiEmbedding struct {
	Object    string    `json:"object"`
	Index     int       `json:"index"`
	Embedding []float64 `json:"embedding"`
}

type oaiEmbeddingList struct {
	Object string         `json:"object"`
	Data   []oaiEmbedding `json:"data"`
	Model  string         `json:"model"`
	Usage  oaiUsage       `json:"usage"`
}

// Embeddings 处理 POST /v1/projects/:projectID/v1/embeddings。
func (h *LLMHandler) Embeddings(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return writeOAIError(c, http.StatusInternalServerError, "internal_error", "project context missing")
	}
	var req oaiEmbeddingsRequest
	if err := c.Bind(&req); err != nil {
		return writeOAIError(c, http.StatusBadRequest, "invalid_request", "invalid json body")
	}
	inputs, err := req.inputs()
	if err != nil {
		return writeOAIError(c, http.StatusBadRequest, "invalid_request", err.Error())
	}
	if h.usage != nil {
		if err := h.usage.CheckQuota(c.Request().Context(), pc.ID, "llm"); err != nil {
			return writeOAIErrorFrom(c, err)
		}
	}
	svc, ok := h.svc.(embeddingsService)
	if !ok {
		return writeOAIError(c, http.StatusBadRequest, "embeddings_not_supported", "the configured provider does not support embeddings")
	}
	resp, err := svc.Embeddings(c.Request().Context(), pc.ID, llmgateway.EmbeddingsRequest{Model: req.Model, Input: inputs})
	if err != nil {
		return writeOAIErrorFrom(c, err)
	}
	out := oaiEmbeddingList{Object: "list", Model: resp.Model, Data: make([]oaiEmbedding, 0, len(resp.Data))}
	for _, item := range resp.Data {
		out.Data = append(out.Data, oaiEmbedding{Object: "embedding", Index: item.Index, Embedding: item.Embedding})
	}
	out.Usage = oaiUsage{PromptTokens: resp.Usage.PromptTokens, TotalTokens: resp.Usage.TotalTokens}
	dimensions := 0
	if len(resp.Data) > 0 {
		dimensions = len(resp.Data[0].Embedding)
	}
	httpkit.RecordAudit(c, h.audit, "llm_embeddings", pc.ID, "ok", fmt.Sprintf("model=%s inputs=%d dimensions=%d", resp.Model, len(inputs), dimensions))
	return c.JSON(http.StatusOK, out)
}
