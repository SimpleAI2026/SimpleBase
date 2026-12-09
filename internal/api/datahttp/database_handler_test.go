// 文件说明：database_handler_test.go — internal/api 的单元测试（TestCreateDatabase_Success、TestCreateDatabase_EmptyName 等）
//
// 用法
//
//	go test ./internal/api -run 'TestCreateDatabase_Success|TestCreateDatabase_EmptyName|TestCreateDatabase_NotWritable|TestCreateDatabase_UnknownField'
//	同包调用：newFakeDBService() → agent_skills_router_e2e_test.go, handler_validation_test.go；doRequest() → api_keys_handler_test.go, api_keys_issue_security_test.go
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/database_handler_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//	[关键引用] newFakeDBService ← agent_skills_router_e2e_test.go, handler_validation_test.go；doRequest ← api_keys_handler_test.go, api_keys_issue_security_test.go
//
// 主要符号
//
//	type fakeDBService struct{…}
//	newFakeDBService() *fakeDBService
//	(f *fakeDBService) CreateDatabase(ctx context.Context, in catalog.CreateDatabaseInput) (catalog.Database, erro...
//	(f *fakeDBService) GetDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (c...
//	(f *fakeDBService) ListDatabases(ctx context.Context, principal auth.Principal, projectID string, page catalog...
//	(f *fakeDBService) BeginDeleteDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID st...
//	(f *fakeDBService) DeleteDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string)...
//	setupTestRouter(t *testing.T, svc *fakeDBService, writable bool) *echo.Echo
//	... 另有 20 个顶层符号

package datahttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// fakeDBService 是 DatabaseService 的内存假实现，用于 handler 测试。
type fakeDBService struct {
	dbs map[string]catalog.Database // key = databaseID

	createErr error
	getErr    error
	listErr   error
	deleteErr error
}

func newFakeDBService() *fakeDBService {
	return &fakeDBService{dbs: make(map[string]catalog.Database)}
}

func (f *fakeDBService) CreateDatabase(ctx context.Context, in catalog.CreateDatabaseInput) (catalog.Database, error) {
	if f.createErr != nil {
		return catalog.Database{}, f.createErr
	}
	db := catalog.Database{
		ID:        "db-" + in.Name,
		TenantID:  in.TenantID,
		ProjectID: in.ProjectID,
		Name:      in.Name,
		DataModel: in.DataModel,
		Status:    catalog.DatabaseReady,
	}
	f.dbs[db.ID] = db
	return db, nil
}

func (f *fakeDBService) GetDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (catalog.Database, error) {
	if f.getErr != nil {
		return catalog.Database{}, f.getErr
	}
	db, ok := f.dbs[databaseID]
	if !ok {
		return catalog.Database{}, catalog.ErrNotFound
	}
	return db, nil
}

func (f *fakeDBService) ListDatabases(ctx context.Context, principal auth.Principal, projectID string, page catalog.Page) ([]catalog.Database, string, error) {
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	var out []catalog.Database
	for _, db := range f.dbs {
		if db.ProjectID == projectID {
			out = append(out, db)
		}
	}
	return out, "", nil
}

func (f *fakeDBService) BeginDeleteDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (catalog.Database, error) {
	if f.deleteErr != nil {
		return catalog.Database{}, f.deleteErr
	}
	db, ok := f.dbs[databaseID]
	if !ok {
		return catalog.Database{}, catalog.ErrNotFound
	}
	db.Status = catalog.DatabaseDeleting
	f.dbs[databaseID] = db
	return db, nil
}

func (f *fakeDBService) DeleteDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (catalog.Database, error) {
	db, err := f.BeginDeleteDatabase(ctx, principal, projectID, databaseID)
	if err != nil {
		return catalog.Database{}, err
	}
	db.Status = catalog.DatabaseDeleted
	if f.dbs != nil {
		f.dbs[databaseID] = db
	}
	return db, nil
}

// setupTestRouter 构造一个带 auth + project context 中间件的测试路由。
// 使用固定 principal 注入，跳过真实 API key 认证。
func setupTestRouter(t *testing.T, svc *fakeDBService, writable bool) *echo.Echo {
	return setupTestRouterSQL(t, svc, writable, nil)
}

func setupTestRouterSQL(t *testing.T, svc *fakeDBService, writable bool, init SQLService) *echo.Echo {
	t.Helper()
	e := echo.New()
	e.HideBanner = true

	h := NewDatabaseHandler(svc, writable)
	h.InitSQL = init

	// 注入固定 principal 和 project context 的中间件
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			p := auth.Principal{
				APIKeyID:   "key-test",
				TenantID:   "tenant-1",
				ProjectIDs: map[string]struct{}{"proj-1": {}},
				Permissions: map[auth.Permission]struct{}{
					auth.DatabaseRead:  {},
					auth.DatabaseAdmin: {},
				},
			}
			ctx := httpkit.WithPrincipal(c.Request().Context(), p)
			ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "proj-1", TenantID: "tenant-1"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})

	v1 := e.Group("/v1")
	p := v1.Group("/projects/:projectID")
	p.POST("/databases", h.CreateDatabase)
	p.GET("/databases", h.ListDatabases)
	p.GET("/databases/:databaseID", h.GetDatabase)
	p.DELETE("/databases/:databaseID", h.DeleteDatabase)

	return e
}

// doRequest 执行 HTTP 请求并返回 recorder。
func doRequest(e *echo.Echo, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestCreateDatabase_Success(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{Name: "mydb"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp DatabaseResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Name != "mydb" {
		t.Errorf("expected name mydb, got %s", resp.Name)
	}
	// 响应不得包含 StoragePrefix
	if bytes.Contains(rec.Body.Bytes(), []byte("storage_prefix")) {
		t.Error("response leaked storage_prefix")
	}
}

func TestCreateDatabase_EmptyName(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{Name: ""})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCreateDatabase_NotWritable(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, false)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{Name: "mydb"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
}

func TestCreateDatabase_UnknownField(t *testing.T) {
	e := setupTestRouter(t, newFakeDBService(), true)
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/proj-1/databases",
		bytes.NewBufferString(`{"name":"x","evil":"leak"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGetDatabase_NotFound(t *testing.T) {
	e := setupTestRouter(t, newFakeDBService(), true)
	rec := doRequest(e, http.MethodGet, "/v1/projects/proj-1/databases/nonexistent", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	var body httpkit.APIErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "database_not_found" {
		t.Errorf("expected code database_not_found, got %s", body.Error.Code)
	}
}

func TestDeleteDatabase_Returns202(t *testing.T) {
	svc := newFakeDBService()
	svc.dbs["db-1"] = catalog.Database{ID: "db-1", ProjectID: "proj-1", Status: catalog.DatabaseReady}
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodDelete, "/v1/projects/proj-1/databases/db-1", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDeleteDatabase_NotFound(t *testing.T) {
	e := setupTestRouter(t, newFakeDBService(), true)
	rec := doRequest(e, http.MethodDelete, "/v1/projects/proj-1/databases/missing", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestDeleteDatabase_StateConflict(t *testing.T) {
	svc := newFakeDBService()
	svc.dbs["db-1"] = catalog.Database{ID: "db-1", ProjectID: "proj-1", Status: catalog.DatabaseDeleting}
	svc.deleteErr = catalog.ErrInvalidState
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodDelete, "/v1/projects/proj-1/databases/db-1", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestListDatabases_Success(t *testing.T) {
	svc := newFakeDBService()
	svc.dbs["db-1"] = catalog.Database{ID: "db-1", ProjectID: "proj-1", Name: "a", Status: catalog.DatabaseReady}
	svc.dbs["db-2"] = catalog.Database{ID: "db-2", ProjectID: "proj-1", Name: "b", Status: catalog.DatabaseReady}
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodGet, "/v1/projects/proj-1/databases", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp DatabaseListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Databases) != 2 {
		t.Errorf("expected 2 databases, got %d", len(resp.Databases))
	}
}

func TestErrorJSONFormat(t *testing.T) {
	e := setupTestRouter(t, newFakeDBService(), true)
	rec := doRequest(e, http.MethodGet, "/v1/projects/proj-1/databases/missing", nil)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatal("missing error object in response")
	}
	for _, k := range []string{"code", "message", "request_id"} {
		if _, ok := errObj[k]; !ok {
			t.Errorf("error object missing field %s", k)
		}
	}
}

// 确保错误不泄露内部细节
func TestErrorNoInternalLeak(t *testing.T) {
	svc := newFakeDBService()
	svc.getErr = errors.New("internal: dsn=libsql://s3.amazonaws.com/bucket/key token=secret123")
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodGet, "/v1/projects/proj-1/databases/db-1", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("secret123")) {
		t.Error("internal error leaked secret in response")
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("dsn=")) {
		t.Error("internal error leaked dsn in response")
	}
}

func TestPlan_CreateDatabaseHTTPReturnsReady(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", map[string]any{"name": "plan_db"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var body DatabaseResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ready" {
		t.Fatalf("plan: create response status=%q want ready", body.Status)
	}
}

func TestPlan_DeleteDatabaseHTTPReturnsDeleted(t *testing.T) {
	svc := newFakeDBService()
	svc.dbs["db-1"] = catalog.Database{ID: "db-1", ProjectID: "proj-1", Status: catalog.DatabaseReady}
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodDelete, "/v1/projects/proj-1/databases/db-1", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var body DeleteDatabaseResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "deleted" {
		t.Fatalf("plan: delete response status=%q want deleted", body.Status)
	}
	if svc.dbs["db-1"].Status != catalog.DatabaseDeleted {
		t.Fatalf("fake store status=%s want deleted", svc.dbs["db-1"].Status)
	}
}

func TestCreateDatabase_SQLWithInitSQL(t *testing.T) {
	svc := newFakeDBService()
	lease := &fakeSQLLease{}
	init := &fakeSQLService{lease: lease}
	e := setupTestRouterSQL(t, svc, true, init)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{
		Name: "shop", DataModel: "sql", InitSQL: "CREATE TABLE users (id INTEGER); INSERT INTO users VALUES (1)",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp DatabaseResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.DataModel != catalog.DataModelSQL || resp.Name != "shop" {
		t.Fatalf("resp=%+v", resp)
	}
	if len(lease.execStmts) != 2 || lease.execStmts[0].SQL != "CREATE TABLE users (id INTEGER)" {
		t.Fatalf("stmts=%+v", lease.execStmts)
	}
	if svc.dbs["db-shop"].Status != catalog.DatabaseReady {
		t.Fatalf("status=%s", svc.dbs["db-shop"].Status)
	}
}

func TestCreateDatabase_InitSQLRejectedForCollection(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{
		Name: "docs", InitSQL: "CREATE TABLE t (id INTEGER)",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(svc.dbs) != 0 {
		t.Fatalf("created despite rejection: %+v", svc.dbs)
	}
}

func TestCreateDatabase_InvalidDataModel(t *testing.T) {
	svc := newFakeDBService()
	e := setupTestRouter(t, svc, true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{
		Name: "docs", DataModel: "graph",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(svc.dbs) != 0 {
		t.Fatal("database was created")
	}
}

func TestCreateDatabase_InitSQLExecutionRollsBack(t *testing.T) {
	svc := newFakeDBService()
	lease := &fakeSQLLease{executeErr: errors.New("parser error")}
	e := setupTestRouterSQL(t, svc, true, &fakeSQLService{lease: lease})
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases", CreateDatabaseRequest{
		Name: "shop", DataModel: "sql", InitSQL: "CREATE TABLE users (id INTEGER)",
	})
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("init_sql_failed")) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if svc.dbs["db-shop"].Status != catalog.DatabaseDeleted {
		t.Fatalf("rollback status=%s", svc.dbs["db-shop"].Status)
	}
}

func TestPlan_OpenCloseRoutesNotFound(t *testing.T) {
	// open/close 路由已整体删除：POST 到这些路径应回落 Echo 默认 404/405。
	e := setupTestRouter(t, newFakeDBService(), true)
	e.HTTPErrorHandler = httpkit.ErrorHandler(nil)
	for _, path := range []string{
		"/v1/projects/proj-1/databases/db-1/open",
		"/v1/projects/proj-1/databases/db-1/close",
	} {
		rec := doRequest(e, http.MethodPost, path, nil)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: expected 404/405, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}
}
