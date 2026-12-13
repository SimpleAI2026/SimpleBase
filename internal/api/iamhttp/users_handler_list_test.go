// 文件说明：users_handler_list_test.go — 平台用户列表筛选参数、精确总数与兼容性测试
//
// 用法
//
//	go test ./internal/api/iamhttp -run TestUsersHandlerList
//
// 调用架构
//
//	[上游] Echo GET /v1/users
//	         │ 调用 UsersHandler.List
//	         ▼
//	[本文件] 以内存 UserRepository 验证查询参数和响应
//
// 主要符号
//
//	TestUsersHandlerListFilters
//	TestUsersHandlerListRejectsInvalidFilters

package iamhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

type listUsersRepo struct {
	page   auth.UserListPage
	filter auth.UserListFilter
	limit  int
	cursor string
	calls  int
}

func (r *listUsersRepo) Create(context.Context, auth.User) error { return nil }
func (r *listUsersRepo) GetByID(context.Context, string) (auth.User, error) {
	return auth.User{}, nil
}
func (r *listUsersRepo) GetByUsername(context.Context, string) (auth.User, error) {
	return auth.User{}, nil
}
func (r *listUsersRepo) List(_ context.Context, limit int, cursor string, filter auth.UserListFilter) (auth.UserListPage, error) {
	r.limit, r.cursor, r.filter = limit, cursor, filter
	r.calls++
	return r.page, nil
}
func (r *listUsersRepo) Update(context.Context, auth.User) error { return nil }
func (r *listUsersRepo) CountByUsername(context.Context, string) (int, error) {
	return 0, nil
}
func (r *listUsersRepo) SetProjectOwner(context.Context, string, string, time.Time) error {
	return nil
}
func (r *listUsersRepo) GetProjectOwner(context.Context, string) (string, error) {
	return "", nil
}
func (r *listUsersRepo) ListProjectIDsByUser(context.Context, string) ([]string, error) {
	return nil, nil
}
func (r *listUsersRepo) ListAllProjectIDs(context.Context) ([]string, error) {
	return nil, nil
}

func newUsersListRouter(repo *listUsersRepo) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = httpkit.ErrorHandler(nil)
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{Role: auth.RoleSuperAdmin})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	h := NewUsersHandler(auth.NewUserService(repo, "t"), nil)
	e.GET("/v1/users", h.List)
	return e
}

func TestUsersHandlerListFilters(t *testing.T) {
	repo := &listUsersRepo{page: auth.UserListPage{
		Users:      []auth.User{{ID: "u1", Username: "needle", Role: auth.RoleUser, Status: auth.UserStatusActive}},
		NextCursor: "needle",
		Total:      23,
	}}
	e := newUsersListRouter(repo)
	rec := doRequest(e, http.MethodGet, "/v1/users?limit=20&cursor=prev&q=needle&role=user&status=active", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if repo.limit != 20 || repo.cursor != "prev" || repo.filter.Keyword != "needle" || repo.filter.Role != auth.RoleUser || repo.filter.Status != auth.UserStatusActive {
		t.Fatalf("query: limit=%d cursor=%q filter=%+v", repo.limit, repo.cursor, repo.filter)
	}
	var body struct {
		Users      []map[string]any `json:"users"`
		NextCursor string           `json:"next_cursor"`
		Total      int64            `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 23 || body.NextCursor != "needle" || len(body.Users) != 1 {
		t.Fatalf("response: %+v", body)
	}

	legacy := &listUsersRepo{page: auth.UserListPage{Total: 0}}
	rec = doRequest(newUsersListRouter(legacy), http.MethodGet, "/v1/users", nil)
	if rec.Code != http.StatusOK || legacy.limit != 20 || legacy.cursor != "" || legacy.filter != (auth.UserListFilter{}) {
		t.Fatalf("legacy request: status=%d limit=%d cursor=%q filter=%+v", rec.Code, legacy.limit, legacy.cursor, legacy.filter)
	}
}

func TestUsersHandlerListRejectsInvalidFilters(t *testing.T) {
	for _, path := range []string{"/v1/users?role=unknown", "/v1/users?status=unknown"} {
		repo := &listUsersRepo{}
		rec := doRequest(newUsersListRouter(repo), http.MethodGet, path, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		if repo.calls != 0 {
			t.Errorf("%s called repository", path)
		}
	}
}
