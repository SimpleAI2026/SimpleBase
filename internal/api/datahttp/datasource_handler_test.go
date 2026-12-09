// 文件说明：datasource_handler_test.go — 外部数据源挂接响应的凭据脱敏与默认只读测试
package datahttp

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/filedb"
	"github.com/linkxzhou/SimpleBase/godatabase/kv"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/collection"
	"github.com/linkxzhou/SimpleBase/internal/datasource"
)

type dataSourceHandlerRepo struct{ stored datasource.DataSource }

func (r *dataSourceHandlerRepo) List(context.Context, string) ([]datasource.DataSource, error) {
	if r.stored.ID == "" {
		return []datasource.DataSource{}, nil
	}
	return []datasource.DataSource{r.stored}, nil
}
func (r *dataSourceHandlerRepo) Get(_ context.Context, _, id string) (datasource.DataSource, error) {
	if r.stored.ID != id {
		return datasource.DataSource{}, datasource.ErrNotFound
	}
	return r.stored, nil
}
func (r *dataSourceHandlerRepo) Upsert(_ context.Context, ds datasource.DataSource) error {
	r.stored = ds
	return nil
}
func (r *dataSourceHandlerRepo) Delete(context.Context, string, string) error { return nil }
func (r *dataSourceHandlerRepo) ResolveCredential(context.Context, string, string) (string, error) {
	return "", datasource.ErrMissingSecret
}

type dataSourcePingDriver struct{}
type dataSourcePingConn struct{}

func (dataSourcePingDriver) Open(string) (driver.Conn, error) { return dataSourcePingConn{}, nil }
func (dataSourcePingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not implemented")
}
func (dataSourcePingConn) Close() error                      { return nil }
func (dataSourcePingConn) Begin() (driver.Tx, error)         { return nil, errors.New("not implemented") }
func (dataSourcePingConn) PingContext(context.Context) error { return nil }
func (dataSourcePingConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &dataSourceDatabaseRows{}, nil
}

type dataSourceDatabaseRows struct{ done bool }

func (*dataSourceDatabaseRows) Columns() []string { return []string{"name"} }
func (*dataSourceDatabaseRows) Close() error      { return nil }
func (r *dataSourceDatabaseRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	dest[0] = "app"
	r.done = true
	return nil
}

var registerDataSourcePingDriver = sync.OnceFunc(func() { sql.Register("datasource-handler-ping", dataSourcePingDriver{}) })

func TestAttachDataSourceResponseOmitsCredentials(t *testing.T) {
	registerDataSourcePingDriver()
	repo := &dataSourceHandlerRepo{}
	svc := datasource.NewService(repo, func(_, _ string) (*sql.DB, error) {
		return sql.Open("datasource-handler-ping", "")
	})
	h := NewDataSourceHandler(svc, DefaultDataSourceLimits())
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/p1/data-sources", strings.NewReader(`{
		"kind":"postgres","host":"203.0.113.10","database":"app","username":"app","password":"top-secret"
	}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req = req.WithContext(httpkit.WithProjectContext(req.Context(), httpkit.ProjectContext{ID: "p1"}))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if err := h.Attach(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, forbidden := range []string{"top-secret", "credential_ref", "postgres://", "password"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaks %q: %s", forbidden, body)
		}
	}
	if !strings.Contains(body, `"read_only":true`) || repo.stored.CredentialRef == "" {
		t.Fatalf("default read_only or credential ref missing: %s %+v", body, repo.stored)
	}
}

func TestProbeDataSourceListsDatabasesWithoutSaving(t *testing.T) {
	registerDataSourcePingDriver()
	repo := &dataSourceHandlerRepo{}
	svc := datasource.NewService(repo, func(_, _ string) (*sql.DB, error) {
		return sql.Open("datasource-handler-ping", "")
	})
	h := NewDataSourceHandler(svc, DefaultDataSourceLimits())
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/p1/data-sources/probe", strings.NewReader(`{
		"kind":"postgres","host":"203.0.113.10","username":"app","password":"top-secret"
	}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req = req.WithContext(httpkit.WithProjectContext(req.Context(), httpkit.ProjectContext{ID: "p1"}))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if err := h.Probe(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"databases":["app"]`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "top-secret") || repo.stored.ID != "" {
		t.Fatalf("probe leaked credentials or saved data: %s %+v", rec.Body.String(), repo.stored)
	}
}

func TestExternalDataSourceLeavesLocalCollectionKVAndSnapshotUsable(t *testing.T) {
	registerDataSourcePingDriver()
	dir := t.TempDir()
	path, err := catalog.DatabasePathForProject("prj00001", catalog.EngineSQLite)
	if err != nil {
		t.Fatal(err)
	}
	db := catalog.Database{ID: "db-1", ProjectID: "prj00001", DatabasePath: path, DataModel: catalog.DataModelCollection}
	svc := realDataService{db: db, factory: &filedb.Factory{DataRoot: dir, CacheDir: dir, Syncer: filedb.NewLocalSyncer()}}
	schema := &collection.Collection{Name: "notes", Fields: []collection.Field{{Name: "title", Type: "text"}}}
	h := NewDataHandler(svc, true).WithCollections(staticSchemas{schema}, 100)
	e := echo.New()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{APIKeyID: "admin", Permissions: map[auth.Permission]struct{}{auth.DatabaseAdmin: {}}})
			ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "prj00001"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	e.POST("/databases/:databaseID/data/collections/:collection/documents", h.CreateDocument)
	e.GET("/databases/:databaseID/data/collections/:collection", h.ListDocuments)
	request := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	create := func(title string) {
		t.Helper()
		if rec := request(http.MethodPost, "/databases/db-1/data/collections/notes/documents", `{"title":"`+title+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", title, rec.Code, rec.Body.String())
		}
	}
	snapshot := func(name string) {
		t.Helper()
		lease, err := svc.Acquire(context.Background(), db, godatabase.ReadWrite)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		store := kv.New(lease.Raw())
		if err := store.Update(context.Background(), func(tx *kv.Tx) error { return tx.Str().Set(context.Background(), "local:"+name, []byte(name)) }); err != nil {
			t.Fatal(err)
		}
		var value []byte
		if err := store.View(context.Background(), func(tx *kv.Tx) error {
			var err error
			value, err = tx.Str().Get(context.Background(), "local:"+name)
			return err
		}); err != nil || string(value) != name {
			t.Fatalf("KV round trip %s: value=%q err=%v", name, value, err)
		}
		info, err := filedb.SnapshotFile(context.Background(), lease.Raw(), path, catalog.EngineSQLite, filepath.Join(dir, name+".snapshot.sqlite"))
		if err != nil || info.SizeBytes <= 0 || info.SHA256 == "" {
			t.Fatalf("snapshot %s: %+v err=%v", name, info, err)
		}
	}
	create("before")
	snapshot("before")
	externalRepo := &dataSourceHandlerRepo{}
	external := datasource.NewService(externalRepo, func(_, _ string) (*sql.DB, error) { return sql.Open("datasource-handler-ping", "") })
	input := datasource.AttachInput{Kind: datasource.KindPostgres, Host: "203.0.113.10", Database: "app", Username: "app", Password: "secret"}
	attached, err := external.Attach(context.Background(), "prj00001", input)
	if err != nil {
		t.Fatal(err)
	}
	if attached.ID == "" || externalRepo.stored.ID != attached.ID {
		t.Fatal("external data source was not attached")
	}
	create("after")
	snapshot("after")
	rec := request(http.MethodGet, "/databases/db-1/data/collections/notes?count=1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":2`) || !strings.Contains(rec.Body.String(), "before") || !strings.Contains(rec.Body.String(), "after") {
		t.Fatalf("local collection changed after attach: %d %s", rec.Code, rec.Body.String())
	}
}
