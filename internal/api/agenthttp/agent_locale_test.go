// 文件说明：agent_locale_test.go — 发起运行的入口把 Accept-Language 归一后透传到 RunContext
//
// 用法
//
//	go test ./internal/api/agenthttp/ -run TestRunEntrypointsCarryLocale

package agenthttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// localeCaptureProvider 记录每次 Prepare 看到的 RunContext.Locale。
type localeCaptureProvider struct {
	mu      sync.Mutex
	locales []string
}

func (p *localeCaptureProvider) Prepare(_ context.Context, req cloudagent.RunRequest, _ func(cloudagent.Event)) (cloudagent.RunPreparation, error) {
	rc, ok := req.Context.(agentbridge.RunContext)
	if !ok {
		return cloudagent.RunPreparation{}, errors.New("missing agentbridge run context")
	}
	p.mu.Lock()
	p.locales = append(p.locales, rc.Locale)
	p.mu.Unlock()
	return cloudagent.RunPreparation{
		Model: "test-model", Instruction: "test",
		Endpoint: cloudagent.ModelEndpoint{Mode: "direct", BaseURL: "https://api.example.com/v1", Model: "test-model", EnvKey: "OPENAI_API_KEY"},
	}, nil
}

func (p *localeCaptureProvider) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.locales) == 0 {
		return "<none>"
	}
	return p.locales[len(p.locales)-1]
}

type localeNoopExecutor struct{}

func (localeNoopExecutor) Run(context.Context, cloudagent.ExecutorInput, acp.EmitFunc) (cloudagent.ExecutorResult, error) {
	return cloudagent.ExecutorResult{Content: "ok", Model: "test-model"}, nil
}

func localeReq(e *echo.Echo, path, acceptLanguage string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if acceptLanguage != "" {
		r.Header.Set("Accept-Language", acceptLanguage)
	}
	ctx := httpkit.WithProjectContext(r.Context(), httpkit.ProjectContext{ID: "testprj1", TenantID: catalog.ReservedTenantID})
	ctx = httpkit.WithPrincipal(ctx, auth.Principal{APIKeyID: "k1", TenantID: catalog.ReservedTenantID})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r.WithContext(ctx))
	return rec
}

func TestRunEntrypointsCarryLocale(t *testing.T) {
	store := openAgentStore(t)
	if err := store.SeedDefaultCloudAgents(context.Background(), "testprj1"); err != nil {
		t.Fatal(err)
	}
	agents, err := store.ListCloudAgents(context.Background(), "testprj1")
	if err != nil || len(agents) == 0 {
		t.Fatalf("agents=%d err=%v", len(agents), err)
	}
	agentID := agents[0].ID

	provider := &localeCaptureProvider{}
	rt := &cloudagent.Runtime{RunTimeout: 30 * time.Second, Provider: provider, Executor: localeNoopExecutor{}}
	svc := agentrun.NewServiceWithStore(agentrun.Config{LLMConfigured: true}, store, rt, nil)
	t.Cleanup(func() { _ = svc.Close(context.Background()) })
	h := &CloudAgentHandler{store: store, svc: svc, writable: true}
	e := echo.New()
	e.HTTPErrorHandler = httpkit.ErrorHandler(nil)
	e.POST("/agent-threads", h.CreateThread)
	e.POST("/agent-threads/:threadID/runs", h.CreateRun)
	e.POST("/agents/:agentID/runs", h.StartAgentRun)

	newThread := func() string {
		rec := localeReq(e, "/agent-threads", "", `{"agent_id":"`+agentID+`"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create thread %d %s", rec.Code, rec.Body.String())
		}
		i := strings.Index(rec.Body.String(), `"id":"`)
		rest := rec.Body.String()[i+len(`"id":"`):]
		return rest[:strings.IndexByte(rest, '"')]
	}

	for _, tc := range []struct {
		name, header, want string
	}{
		{"zh browser header", "zh-CN,zh;q=0.9,en;q=0.8", "zh-CN"},
		{"en browser header", "en-US,en;q=0.9", "en-US"},
		{"unsupported language is dropped", "fr-FR,de;q=0.9", ""},
		{"missing header", "", ""},
	} {
		t.Run("runs/"+tc.name, func(t *testing.T) {
			rec := localeReq(e, "/agent-threads/"+newThread()+"/runs", tc.header, `{"content":"hi","stream":false}`)
			if rec.Code >= 500 {
				t.Fatalf("run status=%d body=%s", rec.Code, rec.Body.String())
			}
			if got := provider.last(); got != tc.want {
				t.Fatalf("RunContext.Locale = %q, want %q", got, tc.want)
			}
		})
		t.Run("agent-runs/"+tc.name, func(t *testing.T) {
			rec := localeReq(e, "/agents/"+agentID+"/runs", tc.header, `{"content":"hi","stream":false}`)
			if rec.Code >= 500 {
				t.Fatalf("one-click run status=%d body=%s", rec.Code, rec.Body.String())
			}
			if got := provider.last(); got != tc.want {
				t.Fatalf("RunContext.Locale = %q, want %q", got, tc.want)
			}
		})
	}
}
