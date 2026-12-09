// 文件说明：enduser_access_rule_test.go — 终端用户的 owner 读写矩阵与归属防伪造测试
package datahttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/collection"
)

func endUserRuleRouter(t *testing.T, svc *fakeDataService, rule string) *echo.Echo {
	t.Helper()
	h := NewDataHandler(svc, true).WithAccessRules(func(context.Context, string, string) (string, error) { return rule, nil }, nil)
	e := echo.New()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			principal := auth.Principal{
				UserID: "eu-1", Role: auth.Role("enduser"),
				ProjectIDs: map[string]struct{}{"proj-1": {}},
			}
			ctx := httpkit.WithPrincipal(c.Request().Context(), principal)
			ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "proj-1", TenantID: "tenant-1"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	e.GET("/v1/projects/:projectID/databases/:databaseID/data/collections/:collection", h.ListDocuments)
	e.POST("/v1/projects/:projectID/databases/:databaseID/data/collections/:collection/documents", h.CreateDocument)
	e.PUT("/v1/projects/:projectID/databases/:databaseID/data/collections/:collection/documents/:id", h.UpdateDocument)
	return e
}

func TestEndUserOwnerRuleReadWriteMatrix(t *testing.T) {
	for _, test := range []struct {
		mode        string
		readStatus  int
		writeStatus int
	}{
		{mode: "off", readStatus: http.StatusForbidden, writeStatus: http.StatusForbidden},
		{mode: "owner_read", readStatus: http.StatusOK, writeStatus: http.StatusForbidden},
		{mode: "owner_write", readStatus: http.StatusOK, writeStatus: http.StatusCreated},
	} {
		t.Run(test.mode, func(t *testing.T) {
			svc := newRuleWriteService()
			e := endUserRuleRouter(t, svc, `{"mode":"`+test.mode+`"}`)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/projects/proj-1/databases/db-1/data/collections/todos", nil))
			if rec.Code != test.readStatus {
				t.Fatalf("read status=%d body=%s", rec.Code, rec.Body.String())
			}
			req := httptest.NewRequest(http.MethodPost, "/v1/projects/proj-1/databases/db-1/data/collections/todos/documents", strings.NewReader(`{"name":"a","owner_id":"user:forged"}`))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rec = httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != test.writeStatus {
				t.Fatalf("write status=%d body=%s", rec.Code, rec.Body.String())
			}
			if test.mode == "owner_write" && !strings.Contains(rec.Body.String(), `"owner_id":"enduser:eu-1"`) {
				t.Fatalf("forged owner must be overwritten: %s", rec.Body.String())
			}
		})
	}
}

func TestEndUserExpressionRequiresAuthID(t *testing.T) {
	for _, test := range []struct {
		expr    string
		allowed bool
	}{
		{expr: `owner_id = @request.auth.id`, allowed: true},
		{expr: `@request.auth.role = "enduser"`, allowed: false},
	} {
		rule := collection.AccessRule{Mode: collection.AccessOff, Rules: collection.AccessRuleExpressions{
			collection.AccessOpList:   test.expr,
			collection.AccessOpCreate: `@request.auth.id != ""`,
		}}
		if got := endUserCanRead(rule, collection.AccessOpList); got != test.allowed {
			t.Fatalf("read expression %q: got %v", test.expr, got)
		}
		if !endUserCanWrite(rule, collection.AccessOpCreate) {
			t.Fatal("create auth.id expression must satisfy owner restriction")
		}
	}
}

func TestEndUserCannotChangeOwnerOnUpdate(t *testing.T) {
	svc := newRuleWriteService()
	svc.lease.queryResult = mustQueryResult(t, []any{"d1", `{"name":"a","owner_id":"enduser:eu-1"}`, "2026-11-26T00:00:00Z", "2026-11-26T00:00:00Z"})
	e := endUserRuleRouter(t, svc, `{"mode":"owner_write"}`)
	req := httptest.NewRequest(http.MethodPut, "/v1/projects/proj-1/databases/db-1/data/collections/todos/documents/d1", strings.NewReader(`{"name":"b","owner_id":"enduser:other"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "forbidden_row") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
