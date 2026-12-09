// 文件说明：vector_search_test.go — 向量相似度检索的 SQL 形状与边界测试。
package datahttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/filedb"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/collection"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
)

type vectorSchemaReader struct {
	schema *collection.Collection
}

func (r vectorSchemaReader) Get(context.Context, string, string) (*collection.Collection, error) {
	return r.schema, nil
}

func (r vectorSchemaReader) List(context.Context, string) ([]collection.Collection, error) {
	return []collection.Collection{}, nil
}

func vectorContext(t *testing.T, actor string, body string) echo.Context {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/proj-1/databases/db-1/data/collections/notes/vector-search", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	p := auth.Principal{
		APIKeyID:    actor,
		TenantID:    "tenant-1",
		ProjectIDs:  map[string]struct{}{"proj-1": {}},
		Permissions: map[auth.Permission]struct{}{auth.DatabaseRead: {}},
	}
	ctx := httpkit.WithPrincipal(req.Context(), p)
	ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "proj-1", TenantID: "tenant-1"})
	c := e.NewContext(req.WithContext(ctx), httptest.NewRecorder())
	c.SetParamNames("projectID", "databaseID", "collection")
	c.SetParamValues("proj-1", "db-1", "notes")
	return c
}

func TestVectorSearchFiltersBeforeTopK(t *testing.T) {
	schema := &collection.Collection{Name: "notes", Fields: []collection.Field{
		{Name: "owner_id", Type: "text"},
		{Name: "embedding", Type: "vector", Options: collection.FieldOptions{Dimensions: 3}},
	}}
	lease := &fakeSQLLease{queryResult: godatabase.QueryResult{Rows: [][]any{}}}
	svc := &fakeDataService{
		dbs:   []catalog.Database{{ID: "db-1", Name: "main", ProjectID: "proj-1", DatabasePath: "projtest/database.duckdb"}},
		lease: lease,
	}
	h := NewDataHandler(svc, true).
		WithCollections(vectorSchemaReader{schema: schema}, 50000).
		WithAccessRules(func(context.Context, string, string) (string, error) {
			return `{"mode":"owner_read"}`, nil
		}, nil)
	body := `{"field":"embedding","vector":[0.1,0.2,0.3],"top_k":5}`
	if err := h.VectorSearch(vectorContext(t, "key-test", body)); err != nil {
		t.Fatalf("VectorSearch: %v", err)
	}
	stmt := lease.lastQueryStmt
	if !strings.Contains(stmt.SQL, "WHERE") || !strings.Contains(stmt.SQL, "owner_id") {
		t.Fatalf("row filter must be in WHERE before ordering: %s", stmt.SQL)
	}
	if !strings.Contains(stmt.SQL, "ORDER BY score ASC LIMIT ?") {
		t.Fatalf("must order by distance and limit: %s", stmt.SQL)
	}
	if len(stmt.Args) != 3 {
		t.Fatalf("unexpected args: %+v", stmt.Args)
	}
	var vectorArg []float64
	if err := json.Unmarshal([]byte(stmt.Args[0].(string)), &vectorArg); err != nil || len(vectorArg) != 3 {
		t.Fatalf("first arg must be the query vector, got %+v", stmt.Args[0])
	}
	if stmt.Args[1] != "key:key-test" || stmt.Args[2] != 5 {
		t.Fatalf("args must be [vector, owner, top_k], got %+v", stmt.Args)
	}
}

func assertVectorError(t *testing.T, c echo.Context, err error, code string) {
	t.Helper()
	if err != nil {
		t.Fatalf("VectorSearch returned error: %v", err)
	}
	body := c.Response().Writer.(*httptest.ResponseRecorder).Body.String()
	if !strings.Contains(body, code) {
		t.Fatalf("expected error code %s, got %s", code, body)
	}
}

func TestVectorSearchRejectsSQLite(t *testing.T) {
	schema := &collection.Collection{Name: "notes", Fields: []collection.Field{
		{Name: "embedding", Type: "vector", Options: collection.FieldOptions{Dimensions: 2}},
	}}
	svc := &fakeDataService{
		dbs:   []catalog.Database{{ID: "db-1", Name: "main", ProjectID: "proj-1", DatabasePath: "projtest/database.sqlite"}},
		lease: &fakeSQLLease{},
	}
	h := NewDataHandler(svc, true).WithCollections(vectorSchemaReader{schema: schema}, 50000)
	body := `{"field":"embedding","vector":[0.1,0.2]}`
	c := vectorContext(t, "key-test", body)
	assertVectorError(t, c, h.VectorSearch(c), "engine_capability_unsupported")
}

func TestVectorSearchRejectsDimensionMismatch(t *testing.T) {
	schema := &collection.Collection{Name: "notes", Fields: []collection.Field{
		{Name: "embedding", Type: "vector", Options: collection.FieldOptions{Dimensions: 3}},
	}}
	svc := &fakeDataService{
		dbs:   []catalog.Database{{ID: "db-1", Name: "main", ProjectID: "proj-1", DatabasePath: "projtest/database.duckdb"}},
		lease: &fakeSQLLease{},
	}
	h := NewDataHandler(svc, true).WithCollections(vectorSchemaReader{schema: schema}, 50000)
	body := `{"field":"embedding","vector":[0.1,0.2]}`
	c := vectorContext(t, "key-test", body)
	assertVectorError(t, c, h.VectorSearch(c), "vector_dimension_mismatch")
}

type vectorEmbeddingResolver struct{ baseURL string }

func (r vectorEmbeddingResolver) Resolve(context.Context, string) (llmgateway.ProjectProviders, error) {
	return llmgateway.ProjectProviders{Default: "openai", Providers: []llmgateway.ProviderConfig{{
		Name: "openai", APIKey: "test-key", BaseURL: r.baseURL, Model: "embedding-test",
	}}}, nil
}

func TestVectorSearchRealEngines(t *testing.T) {
	for _, engine := range []string{catalog.EngineDuckDB, catalog.EngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			dir := t.TempDir()
			path, err := catalog.DatabasePathForProject("prj00001", engine)
			if err != nil {
				t.Fatal(err)
			}
			db := catalog.Database{ID: "db-1", ProjectID: "prj00001", DatabasePath: path, DataModel: catalog.DataModelCollection}
			svc := realDataService{db: db, factory: &filedb.Factory{DataRoot: dir, CacheDir: dir, Syncer: filedb.NewLocalSyncer()}}
			schema := &collection.Collection{Name: "notes", Fields: []collection.Field{
				{Name: "title", Type: "text"}, {Name: "owner_id", Type: "text"},
				{Name: "embedding", Type: "vector", Options: collection.FieldOptions{Dimensions: 2}},
			}}
			rule := ""
			h := NewDataHandler(svc, true).WithCollections(staticSchemas{schema}, 50000).WithAccessRules(func(context.Context, string, string) (string, error) { return rule, nil }, nil)
			e := echo.New()
			e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c echo.Context) error {
					ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{APIKeyID: "test", Permissions: map[auth.Permission]struct{}{auth.DatabaseRead: {}, auth.DatabaseWrite: {}}})
					ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "prj00001"})
					c.SetRequest(c.Request().WithContext(ctx))
					return next(c)
				}
			})
			base := "/databases/:databaseID/data/collections/:collection"
			e.POST(base+"/documents", h.CreateDocument)
			e.POST(base+"/vector-search", h.VectorSearch)
			request := func(target, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
				req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				return rec
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
				_, _ = w.Write([]byte(`{"model":"embedding-test","data":[{"index":0,"embedding":[1,0]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`))
			}))
			gateway := llmgateway.NewService(vectorEmbeddingResolver{baseURL: upstream.URL + "/v1"}, nil, nil, nil)
			embedded, err := gateway.Embeddings(context.Background(), "prj00001", llmgateway.EmbeddingsRequest{Input: []string{"mine"}})
			upstream.Close()
			if err != nil || len(embedded.Data) != 1 {
				t.Fatalf("generate embedding: %+v err=%v", embedded, err)
			}
			vectorJSON, _ := json.Marshal(embedded.Data[0].Embedding)
			for _, doc := range []string{
				`{"title":"mine","owner_id":"key:test","embedding":` + string(vectorJSON) + `}`,
				`{"title":"other-closer","owner_id":"key:other","embedding":[0.99,0.01]}`,
			} {
				if rec := request("/databases/db-1/data/collections/notes/documents", doc); rec.Code != http.StatusCreated {
					t.Fatalf("vector write: %d %s", rec.Code, rec.Body.String())
				}
			}
			rule = `{"mode":"owner_read"}`
			rec := request("/databases/db-1/data/collections/notes/vector-search", `{"field":"embedding","vector":[1,0],"top_k":1}`)
			if engine == catalog.EngineSQLite {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "engine_capability_unsupported") {
					t.Fatalf("SQLite search must be explicitly unsupported: %d %s", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"mine"`) || strings.Contains(rec.Body.String(), "other-closer") || strings.Contains(rec.Body.String(), `"embedding"`) {
				t.Fatalf("DuckDB search must filter before top_k and omit vectors: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
