// 文件说明：backup_disabled_routes_test.go — 备份未启用时 /backups… 五条路径的稳定契约
//
// 用法
//
//	go test ./internal/api -run TestBackupRoutesWhenDisabled
//
// 调用架构
//
//	[本文件] internal/api/backup_disabled_routes_test.go
//	         │ 经 fullRouterDeps 组装 Dependencies（BackupHandler 为 nil = 备份未启用）
//	         ▼
//	[下游] internal/api（mountBackupRealtimeRoutes）、internal/api/backuphttp（DisabledHandler）
//
// 主要符号
//
//	TestBackupRoutesWhenDisabled   管理员 → 503 backup_disabled；无管理员权限 → 403；写方法无副作用
//	TestBackupRoutesStillMountedWhenEnabled   已启用时仍走真实 handler，不被占位覆盖

package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/internal/api/backuphttp"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/backup"
)

var backupRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/projects/proj-1/backups"},
	{http.MethodPost, "/v1/projects/proj-1/backups"},
	{http.MethodGet, "/v1/projects/proj-1/backups/b1/download"},
	{http.MethodDelete, "/v1/projects/proj-1/backups/b1"},
	{http.MethodPost, "/v1/projects/proj-1/backups/b1/restore"},
}

func backupRouteStatus(t *testing.T, deps Dependencies, key, method, path string) (int, string) {
	t.Helper()
	e := NewRouter(deps)
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var body struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code == http.StatusServiceUnavailable && body.Error.RequestID == "" {
		t.Fatalf("%s %s: 503 响应缺少 request_id: %s", method, path, rec.Body.String())
	}
	return rec.Code, body.Error.Code
}

func TestBackupRoutesWhenDisabled(t *testing.T) {
	deps, key := fullRouterDeps(t)
	if deps.BackupHandler != nil {
		t.Fatal("fullRouterDeps 应不带备份 handler（备份未启用）")
	}
	for _, r := range backupRoutes {
		code, errCode := backupRouteStatus(t, deps, key, r.method, r.path)
		if code != http.StatusServiceUnavailable || errCode != "backup_disabled" {
			t.Errorf("管理员 %s %s = %d %q，want 503 backup_disabled", r.method, r.path, code, errCode)
		}
	}
}

// 无项目管理员权限的调用方不得借 503 探知备份开关：先 403。
func TestBackupRoutesWhenDisabledRequireProjectAdmin(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	rawKey := "sk-readonly-key-abcdef"
	hash := auth.NewService(&memAuthRepo{}, "secret").HashKey(rawKey)
	deps.Auth = auth.NewService(&memAuthRepo{rec: auth.APIKeyRecord{
		ID: "key-ro", TenantID: "tenant-1", ProjectIDs: []string{"proj-1"},
		Permissions: []auth.Permission{auth.DatabaseRead},
		KeyHash:     hash,
	}}, "secret")
	for _, r := range backupRoutes {
		code, errCode := backupRouteStatus(t, deps, rawKey, r.method, r.path)
		if code != http.StatusForbidden {
			t.Errorf("只读 Key %s %s = %d %q，want 403", r.method, r.path, code, errCode)
		}
	}
}

// fakeBackupService 是最小 backuphttp.Service：List 返回空列表，其余不会被本测试触达。
type fakeBackupService struct{}

func (fakeBackupService) Create(context.Context, string, string) (backup.Item, error) {
	return backup.Item{}, nil
}
func (fakeBackupService) List(context.Context, string) ([]backup.Item, error) { return nil, nil }
func (fakeBackupService) Delete(context.Context, string, string) error        { return nil }
func (fakeBackupService) Restore(context.Context, string, string, string) error {
	return nil
}
func (fakeBackupService) OpenDownload(context.Context, string, string) (io.ReadCloser, backup.Item, error) {
	return nil, backup.Item{}, backup.ErrNotFound
}

// 已启用时占位不得覆盖真实 handler：真实 handler 对空列表答 200，且绝不答 backup_disabled。
func TestBackupRoutesStillMountedWhenEnabled(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.BackupHandler = backuphttp.New(fakeBackupService{}, nil, true)
	code, errCode := backupRouteStatus(t, deps, key, http.MethodGet, "/v1/projects/proj-1/backups")
	if code != http.StatusOK || errCode == "backup_disabled" {
		t.Fatalf("备份已启用时 GET /backups = %d %q，want 200", code, errCode)
	}
}
