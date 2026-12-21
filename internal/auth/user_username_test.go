// 文件说明：user_username_test.go — 平台账号用户名格式校验（ErrInvalidUsername）的单元测试
//
// 用法
//
//	go test ./internal/auth -run 'TestUserCreate_Username|TestUserUsernameRule'
//
// 调用架构
//
//	[本文件] internal/auth/user_username_test.go
//	         │ 测试
//	         ▼
//	[被测] internal/auth/user.go（UserService.Create / normalizeUsername / usernamePattern）
//	[同包] login_auth_test.go（memUserRepo / newMemUserRepo）
//
// 主要符号
//
//	TestUserCreate_UsernameAccepted / TestUserCreate_UsernameRejected
//	TestUserCreate_RejectedUsernameLeavesNoRecord / TestUserUsernameRule_OnlyOnCreate

package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUserCreate_UsernameAccepted(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"lowercase letters", "alice", "alice"},
		{"uppercase is normalized", "Alice", "alice"},
		{"surrounding spaces are trimmed", "  bob  ", "bob"},
		{"single character", "a", "a"},
		{"starts with a digit", "0abc", "0abc"},
		{"allowed punctuation", "a_b.c-d", "a_b.c-d"},
		{"all digits", "12345", "12345"},
		{"exactly 64 characters", "a" + strings.Repeat("b", 63), "a" + strings.Repeat("b", 63)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users := NewUserService(newMemUserRepo(), "tenant-1")
			u, err := users.Create(context.Background(), CreateUserInput{Username: tc.input, Password: "password123", Role: RoleUser})
			if err != nil {
				t.Fatalf("Create(%q): %v", tc.input, err)
			}
			if u.Username != tc.want {
				t.Fatalf("username = %q, want %q", u.Username, tc.want)
			}
		})
	}
}

func TestUserCreate_UsernameRejected(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"empty", ""},
		{"only spaces", "   "},
		{"inner space", "bad name"},
		{"inner tab", "bad\tname"},
		{"at sign", "a@b.com"},
		{"slash", "a/b"},
		{"semicolon", "a;b"},
		{"quote", `a"b`},
		{"non ascii", "名字"},
		{"non ascii letter", "café"},
		{"leading underscore", "_abc"},
		{"leading dot", ".abc"},
		{"leading dash", "-abc"},
		{"65 characters", "a" + strings.Repeat("b", 64)},
		{"newline", "abc\ndef"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users := NewUserService(newMemUserRepo(), "tenant-1")
			_, err := users.Create(context.Background(), CreateUserInput{Username: tc.input, Password: "password123", Role: RoleUser})
			if !errors.Is(err, ErrInvalidUsername) {
				t.Fatalf("Create(%q) = %v, want ErrInvalidUsername", tc.input, err)
			}
			// 用户名格式错误不得与登录凭据错误混淆（后者在 HTTP 层是 401，会触发前端全局登出）。
			if errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("Create(%q) must not report ErrInvalidCredentials", tc.input)
			}
		})
	}

	t.Run("用户名先于角色与口令校验", func(t *testing.T) {
		users := NewUserService(newMemUserRepo(), "tenant-1")
		_, err := users.Create(context.Background(), CreateUserInput{Username: "bad name", Password: "x", Role: Role("bogus")})
		if !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("err = %v, want ErrInvalidUsername", err)
		}
	})
}

func TestUserCreate_RejectedUsernameLeavesNoRecord(t *testing.T) {
	ctx := context.Background()
	repo := newMemUserRepo()
	users := NewUserService(repo, "tenant-1")
	writes := 0
	users.OnWrite(func(context.Context) { writes++ })

	if _, err := users.Create(ctx, CreateUserInput{Username: "bad name", Password: "password123", Role: RoleUser}); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("err = %v", err)
	}
	if n := len(repo.byID); n != 0 {
		t.Fatalf("rejected username must not be stored, repo has %d users", n)
	}
	if writes != 0 {
		t.Fatalf("rejected username must not trigger a sync write, got %d", writes)
	}

	// 合法用户名仍可创建，且只触发一次写同步。
	if _, err := users.Create(ctx, CreateUserInput{Username: "good-name", Password: "password123", Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Fatalf("valid create should trigger exactly one write, got %d", writes)
	}
}

// 规则只作用于创建：既有账号（可能是历史上以任意字符创建的）仍能登录、被更新，不被误锁。
func TestUserUsernameRule_OnlyOnCreate(t *testing.T) {
	ctx := context.Background()
	repo := newMemUserRepo()
	users := NewUserService(repo, "tenant-1")

	hash, err := HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	legacy := User{ID: "legacy-1", Username: "legacy name@corp", PasswordHash: hash, Role: RoleUser, Status: UserStatusActive}
	if err := repo.Create(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	got, err := users.VerifyCredentials(ctx, "Legacy Name@Corp", "password123")
	if err != nil {
		t.Fatalf("legacy user must still log in: %v", err)
	}
	if got.ID != legacy.ID {
		t.Fatalf("logged in as %q", got.ID)
	}

	// 登录时给出非法格式的用户名，仍是普通的「凭据错误」，而不是 ErrInvalidUsername。
	if _, err := users.VerifyCredentials(ctx, "no such user!", "password123"); !errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("login with unknown/ill-formed username = %v, want ErrInvalidCredentials", err)
	}

	name := "Legacy Display"
	updated, err := users.Update(ctx, legacy.ID, UpdateUserInput{DisplayName: &name})
	if err != nil {
		t.Fatalf("update of a legacy user must not re-validate the username: %v", err)
	}
	if updated.Username != legacy.Username || updated.DisplayName != name {
		t.Fatalf("updated = %+v", updated)
	}
}
