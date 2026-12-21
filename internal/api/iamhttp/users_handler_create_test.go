// 文件说明：users_handler_create_test.go — 平台账号创建接口的用户名格式校验测试（400 invalid_username）
//
// 用法
//
//	go test ./internal/api/iamhttp -run TestUsersHandlerCreate
//
// 调用架构
//
//	[上游] Echo POST /v1/users
//	         │ 调用 UsersHandler.Create
//	         ▼
//	[本文件] 以记录式内存 UserRepository 验证状态码、错误码与是否落库
//
// 主要符号
//
//	type createUsersRepo struct{…}
//	TestUsersHandlerCreateRejectsInvalidUsername / TestUsersHandlerCreateAcceptsValidUsername

package iamhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// createUsersRepo 复用 listUsersRepo 的空实现，只额外记录 Create 落库的账号。
type createUsersRepo struct {
	listUsersRepo
	created []auth.User
}

func (r *createUsersRepo) Create(_ context.Context, u auth.User) error {
	r.created = append(r.created, u)
	return nil
}

func newUsersCreateRouter(repo *createUsersRepo) *echo.Echo {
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
	e.POST("/v1/users", h.Create)
	return e
}

func TestUsersHandlerCreateRejectsInvalidUsername(t *testing.T) {
	for name, username := range map[string]string{
		"inner space":        "bad name",
		"at sign":            "a@b.com",
		"non ascii":          "名字",
		"leading underscore": "_x",
		"leading dot":        ".x",
		"too long":           "a" + strings.Repeat("b", 64),
		"empty":              "",
		"only spaces":        "   ",
	} {
		t.Run(name, func(t *testing.T) {
			repo := &createUsersRepo{}
			rec := doRequest(newUsersCreateRouter(repo), http.MethodPost, "/v1/users", map[string]string{
				"username": username, "password": "password123", "role": "user",
			})
			// 必须是 400 而非 401：401 会被控制台当作会话失效。
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != "invalid_username" || !strings.Contains(body.Error.Message, "1-64") {
				t.Fatalf("error = %+v", body.Error)
			}
			if len(repo.created) != 0 {
				t.Fatalf("invalid username must not be stored: %+v", repo.created)
			}
		})
	}
}

func TestUsersHandlerCreateAcceptsValidUsername(t *testing.T) {
	repo := &createUsersRepo{}
	rec := doRequest(newUsersCreateRouter(repo), http.MethodPost, "/v1/users", map[string]string{
		"username": "Alice.Dev-1", "password": "password123", "role": "user",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(repo.created) != 1 || repo.created[0].Username != "alice.dev-1" {
		t.Fatalf("stored = %+v", repo.created)
	}
}
