// 文件说明：commit_causality_test.go — INV-5 Data 导入提交、同步通知与事件发布顺序测试
//
// 用法：go test -race ./internal/api/datahttp -run TestCommitEventCausality
//
// 调用架构：本文件 → DataHandler.Import / ListDocuments → 真实 SQLite 用户库。
package datahttp

import (
	"context"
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
)

type causalLease struct {
	SQLLease
	notify func()
}

func (l *causalLease) NotifyWrite(context.Context) { l.notify() }

type causalDataService struct {
	realDataService
	notify *int
}

func (s *causalDataService) Acquire(ctx context.Context, db catalog.Database, mode godatabase.AccessMode) (SQLLease, error) {
	lease, err := s.realDataService.Acquire(ctx, db, mode)
	if err != nil {
		return nil, err
	}
	return &causalLease{SQLLease: lease, notify: func() { *s.notify = *s.notify + 1 }}, nil
}

type causalPublisher struct {
	calls     int
	delivered []collection.RecordEvent
	panic     bool
}

func (p *causalPublisher) PublishRecord(event collection.RecordEvent) {
	p.calls++
	if p.panic {
		panic("publish")
	}
	p.delivered = append(p.delivered, event)
}

func TestCommitEventCausality(t *testing.T) {
	dir := t.TempDir()
	path, err := catalog.DatabasePathForProject("prj00001", catalog.EngineSQLite)
	if err != nil {
		t.Fatal(err)
	}
	database := catalog.Database{ID: "db-1", ProjectID: "prj00001", DatabasePath: path, DataModel: catalog.DataModelCollection}
	notifies := 0
	svc := &causalDataService{
		realDataService: realDataService{db: database, factory: &filedb.Factory{DataRoot: dir, CacheDir: dir, Syncer: filedb.NewLocalSyncer()}},
		notify:          &notifies,
	}
	publisher := &causalPublisher{}
	schema := &collection.Collection{Name: "tasks", Fields: []collection.Field{{Name: "title", Type: "text", Required: true, Unique: true}}}
	h := NewDataHandler(svc, true).WithCollections(staticSchemas{schema}, 100).WithEvents(publisher)
	e := echo.New()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{APIKeyID: "test"})
			ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "prj00001"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	base := "/databases/:databaseID/data/collections/:collection"
	e.POST(base+"/import", h.Import)
	e.GET(base, h.ListDocuments)
	request := func(method, target, body string) (*httptest.ResponseRecorder, any) {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, "application/x-ndjson")
		rec := httptest.NewRecorder()
		var panicValue any
		func() {
			defer func() { panicValue = recover() }()
			e.ServeHTTP(rec, req)
		}()
		return rec, panicValue
	}

	rec, panicValue := request(http.MethodPost, "/databases/db-1/data/collections/tasks/import", "{\"title\":\"duplicate\"}\n{\"title\":\"duplicate\"}\n")
	if rec.Code != http.StatusConflict || panicValue != nil {
		t.Fatalf("重复键导入: code=%d panic=%v body=%s", rec.Code, panicValue, rec.Body.String())
	}
	if notifies != 0 || publisher.calls != 0 {
		t.Fatalf("回滚产生通知/发布: notifies=%d publishes=%d", notifies, publisher.calls)
	}
	rec, _ = request(http.MethodGet, "/databases/db-1/data/collections/tasks?count=1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("回滚后行数非零: %d %s", rec.Code, rec.Body.String())
	}

	publisher.panic = true
	_, panicValue = request(http.MethodPost, "/databases/db-1/data/collections/tasks/import", "{\"title\":\"committed\"}\n")
	if panicValue == nil {
		t.Fatal("发布前注入的 panic 必须传播")
	}
	if notifies != 1 || publisher.calls != 1 || len(publisher.delivered) != 0 {
		t.Fatalf("提交后事件顺序错误: notifies=%d calls=%d delivered=%d", notifies, publisher.calls, len(publisher.delivered))
	}
	rec, _ = request(http.MethodGet, "/databases/db-1/data/collections/tasks?count=1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("已提交数据不可读取: %d %s", rec.Code, rec.Body.String())
	}
}
