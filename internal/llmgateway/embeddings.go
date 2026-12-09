// 文件说明：embeddings.go — OpenAI 兼容 embeddings 网关调用与元数据追踪
package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

var (
	// ErrEmbeddingsUnsupported 表示当前供应商没有声明 embeddings 支持。
	ErrEmbeddingsUnsupported = errors.New("llmgateway: embeddings unsupported")
	// ErrEmbeddingsFailed 表示上游 embeddings 调用失败，响应不包含上游正文。
	ErrEmbeddingsFailed = errors.New("llmgateway: embeddings request failed")
)

// EmbeddingsRequest 是 OpenAI embeddings 的网关子集。
type EmbeddingsRequest struct {
	Model string
	Input []string
}

// Embedding 是一条向量结果。
type Embedding struct {
	Index     int
	Embedding []float64
}

// EmbeddingsResponse 是归一化后的 embeddings 结果。
type EmbeddingsResponse struct {
	Model    string
	Provider string
	Data     []Embedding
	Usage    Usage
}

// Embeddings 调用声明支持 OpenAI embeddings 协议的供应商，不改写为 chat。
func (s *service) Embeddings(ctx context.Context, projectID string, req EmbeddingsRequest) (EmbeddingsResponse, error) {
	start := time.Now()
	_, cfg, err := s.getClient(ctx, projectID, "")
	if err != nil {
		return EmbeddingsResponse{}, err
	}
	if !embeddingsProviderSupported(cfg.Name) {
		return EmbeddingsResponse{}, ErrEmbeddingsUnsupported
	}
	model, err := s.resolveModel(projectID, cfg, req.Model)
	if err != nil {
		return EmbeddingsResponse{}, err
	}
	if len(req.Input) == 0 {
		return EmbeddingsResponse{}, fmt.Errorf("%w: input is empty", ErrEmbeddingsUnsupported)
	}
	baseURL := embeddingsBaseURL(cfg)
	if baseURL == "" {
		return EmbeddingsResponse{}, ErrEmbeddingsUnsupported
	}
	payload, err := json.Marshal(map[string]any{"model": model, "input": req.Input})
	if err != nil {
		return EmbeddingsResponse{}, err
	}
	requestCtx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		requestCtx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	httpReq, err := http.NewRequestWithContext(requestCtx, http.MethodPost, baseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return EmbeddingsResponse{}, ErrEmbeddingsFailed
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	client := &http.Client{Timeout: cfg.Timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		s.recordEmbeddingTrace(ctx, projectID, cfg.Name, model, len(req.Input), 0, start, ErrEmbeddingsFailed)
		return EmbeddingsResponse{}, ErrEmbeddingsFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		s.recordEmbeddingTrace(ctx, projectID, cfg.Name, model, len(req.Input), 0, start, ErrEmbeddingsFailed)
		return EmbeddingsResponse{}, ErrEmbeddingsFailed
	}
	var wire struct {
		Model string `json:"model"`
		Data  []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 16<<20))
	if err := decoder.Decode(&wire); err != nil {
		s.recordEmbeddingTrace(ctx, projectID, cfg.Name, model, len(req.Input), 0, start, ErrEmbeddingsFailed)
		return EmbeddingsResponse{}, ErrEmbeddingsFailed
	}
	out := EmbeddingsResponse{Model: wire.Model, Provider: cfg.Name, Usage: Usage{PromptTokens: wire.Usage.PromptTokens, TotalTokens: wire.Usage.TotalTokens}}
	if out.Model == "" {
		out.Model = model
	}
	dimensions := 0
	for _, item := range wire.Data {
		vector := append([]float64(nil), item.Embedding...)
		for _, value := range vector {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return EmbeddingsResponse{}, ErrEmbeddingsFailed
			}
		}
		if dimensions == 0 {
			dimensions = len(vector)
		}
		out.Data = append(out.Data, Embedding{Index: item.Index, Embedding: vector})
	}
	if s.recorder != nil {
		if err := s.recorder.RecordLLM(ctx, projectID, cfg.Name, out.Model, out.Usage); err != nil && s.logger != nil {
			s.logger.Warn("llmgateway: record embedding usage failed")
		}
	}
	s.recordEmbeddingTrace(ctx, projectID, cfg.Name, out.Model, len(req.Input), dimensions, start, nil)
	return out, nil
}

func embeddingsProviderSupported(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "openai", "custom_openai", "azure_openai", "moonshot", "openrouter":
		return true
	default:
		return false
	}
}

func embeddingsBaseURL(cfg ProviderConfig) string {
	if base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"); base != "" {
		return base
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Name)) {
	case "openai":
		return "https://api.openai.com/v1"
	case "openrouter":
		return "https://openrouter.ai/api/v1"
	default:
		return ""
	}
}

func (s *service) recordEmbeddingTrace(ctx context.Context, projectID, provider, model string, inputCount, dimensions int, start time.Time, callErr error) {
	input, _ := json.Marshal(map[string]any{"input_count": inputCount})
	output, _ := json.Marshal(map[string]any{"dimensions": dimensions})
	t := LLMTrace{
		ProjectID: projectID, Provider: provider, Model: model, Status: "ok",
		DurationMs: time.Since(start).Milliseconds(), InputJSON: string(input), OutputJSON: string(output),
	}
	if callErr != nil {
		t.Status = "error"
		t.ErrorCode = "embeddings_failed"
		t.ErrorMessage = callErr.Error()
	}
	fillTraceMeta(ctx, &t)
	s.recordTrace(ctx, t)
}
