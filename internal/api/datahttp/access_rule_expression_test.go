// 文件说明：access_rule_expression_test.go — 列表、聚合、导出共用表达式过滤及落库校验测试
package datahttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/godatabase/filedb"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/collection"
)

func TestExpressionRuleFiltersListAggregateAndExport(t *testing.T) {
	for _, engine := range []string{catalog.EngineDuckDB, catalog.EngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			dir := t.TempDir()
			path, err := catalog.DatabasePathForProject("prj00001", engine)
			if err != nil {
				t.Fatal(err)
			}
			db := catalog.Database{ID: "db-1", ProjectID: "prj00001", DatabasePath: path, DataModel: catalog.DataModelCollection}
			svc := realDataService{db: db, factory: &filedb.Factory{DataRoot: dir, CacheDir: dir, Syncer: filedb.NewLocalSyncer()}}
			schema := &collection.Collection{Name: "tasks", Fields: []collection.Field{{Name: "title", Type: "text"}, {Name: "owner_id", Type: "text"}}}
			rule := ""
			h := NewDataHandler(svc, true).WithCollections(staticSchemas{schema}, 50000).WithAccessRules(func(context.Context, string, string) (string, error) { return rule, nil }, nil)
			admin := false
			actor := "test"
			e := echo.New()
			e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c echo.Context) error {
					permissions := map[auth.Permission]struct{}{}
					if admin {
						permissions[auth.DatabaseAdmin] = struct{}{}
					}
					ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{UserID: actor, Role: auth.Role("user"), Permissions: permissions})
					ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "prj00001"})
					c.SetRequest(c.Request().WithContext(ctx))
					return next(c)
				}
			})
			base := "/databases/:databaseID/data/collections/:collection"
			e.POST(base+"/documents", h.CreateDocument)
			e.GET(base, h.ListDocuments)
			e.GET(base+"/aggregate", h.Aggregate)
			e.GET(base+"/export", h.Export)
			sqlHandler := NewSQLHandler(svc, testSQLLimits(), true)
			e.POST("/databases/:databaseID/query", sqlHandler.Query)
			request := func(method, target, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, target, strings.NewReader(body))
				req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				return rec
			}
			for _, doc := range []string{`{"title":"mine","owner_id":"user:test"}`, `{"title":"other","owner_id":"user:other"}`} {
				if rec := request(http.MethodPost, "/databases/db-1/data/collections/tasks/documents", doc); rec.Code != http.StatusCreated {
					t.Fatalf("seed: %d %s", rec.Code, rec.Body.String())
				}
			}
			rule = `{"mode":"owner_write","rules":{"list":"owner_id = @request.auth.id"}}`
			rec := request(http.MethodGet, "/databases/db-1/data/collections/tasks?count=1", "")
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) || strings.Contains(rec.Body.String(), `"other"`) {
				t.Fatalf("list expression: %d %s", rec.Code, rec.Body.String())
			}
			rec = request(http.MethodGet, "/databases/db-1/data/collections/tasks/aggregate?metrics=count", "")
			var aggregate aggResult
			_ = json.Unmarshal(rec.Body.Bytes(), &aggregate)
			if rec.Code != http.StatusOK || len(aggregate.Rows) != 1 || num(aggregate.Rows[0][0]) != 1 || aggregate.Scanned != 1 {
				t.Fatalf("aggregate expression: %d %+v %s", rec.Code, aggregate, rec.Body.String())
			}
			rec = request(http.MethodGet, "/databases/db-1/data/collections/tasks/export?format=json", "")
			var exported []map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK || len(exported) != 1 || exported[0]["title"] != "mine" {
				t.Fatalf("export expression: %d %s", rec.Code, rec.Body.String())
			}
			actor = "other"
			rec = request(http.MethodGet, "/databases/db-1/data/collections/tasks?count=1", "")
			if !strings.Contains(rec.Body.String(), `"total":1`) || !strings.Contains(rec.Body.String(), `"other"`) || strings.Contains(rec.Body.String(), `"mine"`) {
				t.Fatalf("second member must see only their row: %d %s", rec.Code, rec.Body.String())
			}
			actor = "test"
			rec = request(http.MethodPost, "/databases/db-1/query", `{"sql":"SELECT data FROM tasks"}`)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"row_count":2`) || !strings.Contains(rec.Body.String(), "other") {
				t.Fatalf("SQL must remain unfiltered by collection rules: %d %s", rec.Code, rec.Body.String())
			}
			admin = true
			rec = request(http.MethodGet, "/databases/db-1/data/collections/tasks?count=1", "")
			if !strings.Contains(rec.Body.String(), `"total":2`) {
				t.Fatalf("admin must bypass expression: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPutAccessRuleRejectsInvalidExpressionBeforeSave(t *testing.T) {
	schema := &collection.Collection{Name: "tasks", Fields: []collection.Field{{Name: "owner_id", Type: "text"}}}
	saved := false
	h := NewDataHandler(nil, true).WithCollections(staticSchemas{schema}, 100).WithAccessRules(nil, func(context.Context, string, string, string) error {
		saved = true
		return nil
	})
	e := echo.New()
	e.PUT("/v1/projects/:projectID/databases/:databaseID/data/collections/:collection/access", h.PutAccessRule)
	req := httptest.NewRequest(http.MethodPut, "/v1/projects/p1/databases/db1/data/collections/tasks/access", strings.NewReader(`{"mode":"off","rules":{"list":"owner_id ="}}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || saved {
		t.Fatalf("invalid expression must not be saved: %d %s saved=%v", rec.Code, rec.Body.String(), saved)
	}
}
