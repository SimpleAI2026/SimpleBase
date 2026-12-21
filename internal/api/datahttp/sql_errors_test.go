// 文件说明：sql_errors_test.go — sql_errors.go 的单元测试（语句级错误判定、首行截取与截断、已知哨兵优先）
//
// 用法
//
//	go test ./internal/api/datahttp -run 'TestIsSQLStatementError|TestSQLErrorMessage|TestWriteSQLError'
//
// 调用架构
//
//	[本文件] internal/api/datahttp/sql_errors_test.go
//	         │ 测试
//	         ▼
//	[被测] internal/api/datahttp/sql_errors.go
//
// 主要符号
//
//	TestIsSQLStatementError / TestSQLErrorMessage / TestWriteSQLError

package datahttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// 下列消息均取自 DuckDB 1.5 / SQLite 驱动的真实输出（多行 DuckDB 错误保留 LINE 回显与候选清单）。
const (
	duckMissingTable = "Catalog Error: Table with name no_such_table does not exist!\nDid you mean \"pg_tables\"?\n\nLINE 1: select * from no_such_table\n                      ^"
	duckParser       = "Parser Error: syntax error at or near \"t\"\n\nLINE 1: select * form t\n                      ^"
	duckBinder       = "Binder Error: Referenced column \"nope\" not found in FROM clause!\nCandidate bindings: \"n\"\n\nLINE 1: select nope from t\n               ^"
	duckConversion   = "Conversion Error: Could not convert string 'abc' to INT32\n\nLINE 1: select cast('abc' as integer)\n               ^"
)

func TestIsSQLStatementError(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want bool
	}{
		// DuckDB：类型前缀白名单
		{"duckdb catalog", duckMissingTable, true},
		{"duckdb parser", duckParser, true},
		{"duckdb binder", duckBinder, true},
		{"duckdb conversion", duckConversion, true},
		{"duckdb primary key", `Constraint Error: Duplicate key "id: 1" violates primary key constraint.`, true},
		{"duckdb not null", "Constraint Error: NOT NULL constraint failed: t.n", true},
		{"duckdb invalid input", "Invalid Input Error: Attempting to execute an unsuccessful or closed pending query result", true},
		{"duckdb out of range", "Out of Range Error: Overflow in multiplication of INT32", true},
		{"duckdb not implemented", "Not implemented Error: Unsupported feature", true},
		{"duckdb mismatch type", "Mismatch Type Error: Type VARCHAR does not match with INTEGER", true},
		{"duckdb dependency", "Dependency Error: Cannot drop entry \"t\" because there are entries that depend on it.", true},
		{"duckdb leading blank lines", "\n\n  Catalog Error: Table with name x does not exist!", true},

		// SQLite：无类型前缀，按消息判断
		{"sqlite no such table", "no such table: no_such_table", true},
		{"sqlite no such column", "no such column: nope", true},
		{"sqlite syntax", `near "form": syntax error`, true},
		{"sqlite unique", "UNIQUE constraint failed: t.id", true},
		{"sqlite not null", "NOT NULL constraint failed: t.n", true},
		{"sqlite check", "CHECK constraint failed: positive", true},
		{"sqlite foreign key", "FOREIGN KEY constraint failed", true},
		{"sqlite datatype mismatch", "datatype mismatch", true},
		{"sqlite sql logic error", "SQL logic error: no such table: x", true},
		{"sqlite already exists", "table t already exists", true},
		{"sqlite ambiguous column", "ambiguous column name: id", true},
		{"sqlite no column named", "table t has no column named zzz", true},
		{"sqlite incomplete input", "incomplete input", true},
		{"sqlite unrecognized token", `unrecognized token: "@@"`, true},

		// 非语句原因：必须保持原有处理（500 等），不得被误标
		{"duckdb io error", "IO Error: Could not read enough bytes from file", false},
		{"duckdb out of memory", "Out of Memory Error: could not allocate block of size 256.0 KiB", false},
		{"duckdb internal", "INTERNAL Error: Attempted to dereference unique_ptr that is NULL!", false},
		{"duckdb internal mentioning syntax error", "INTERNAL Error: unexpected syntax error in plan", false},
		{"duckdb io mentioning constraint failed", "IO Error: constraint failed while flushing WAL", false},
		{"duckdb fatal", "FATAL Error: Failed: database has been invalidated", false},
		{"duckdb transaction context", "TransactionContext Error: Conflict on tuple deletion!", false},
		{"sqlite locked", "database is locked", false},
		{"sqlite disk io", "disk I/O error", false},
		{"sqlite corrupt", "database disk image is malformed", false},
		{"generic", "boom", false},
		{"empty", "", false},
		{"only blanks", "  \n \n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSQLStatementError(errors.New(tc.msg)); got != tc.want {
				t.Fatalf("isSQLStatementError(%q) = %v, want %v", tc.msg, got, tc.want)
			}
		})
	}
	if isSQLStatementError(nil) {
		t.Fatal("nil error must not be a statement error")
	}
}

func TestSQLErrorMessage(t *testing.T) {
	t.Run("只取首行，不含 LINE 回显与候选清单", func(t *testing.T) {
		for _, raw := range []string{duckMissingTable, duckParser, duckBinder, duckConversion} {
			got := sqlErrorMessage(errors.New(raw))
			if strings.Contains(got, "\n") || strings.Contains(got, "LINE 1:") || strings.Contains(got, "Candidate bindings") || strings.Contains(got, "Did you mean") {
				t.Fatalf("message leaked extra lines: %q", got)
			}
			if got != strings.TrimSpace(strings.SplitN(raw, "\n", 2)[0]) {
				t.Fatalf("message = %q, want first line of %q", got, raw)
			}
		}
		if got := sqlErrorMessage(errors.New(duckBinder)); got != `Binder Error: Referenced column "nope" not found in FROM clause!` {
			t.Fatalf("binder message = %q", got)
		}
	})

	t.Run("首行前的空行被跳过", func(t *testing.T) {
		if got := sqlErrorMessage(errors.New("\n  \nno such table: t\nsecond")); got != "no such table: t" {
			t.Fatalf("message = %q", got)
		}
	})

	t.Run("超长首行按 rune 截断且总长不超过上限", func(t *testing.T) {
		long := "Parser Error: " + strings.Repeat("长", 1000)
		got := sqlErrorMessage(errors.New(long))
		if n := utf8.RuneCountInString(got); n != sqlErrorMaxRunes {
			t.Fatalf("rune count = %d, want %d", n, sqlErrorMaxRunes)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("truncation split a multi-byte rune: %q", got)
		}
		if !strings.HasSuffix(got, "…") {
			t.Fatalf("truncated message should end with an ellipsis: %q", got)
		}
	})

	t.Run("恰好等于上限时不截断", func(t *testing.T) {
		exact := "Parser Error: " + strings.Repeat("x", sqlErrorMaxRunes-len("Parser Error: "))
		if got := sqlErrorMessage(errors.New(exact)); got != exact {
			t.Fatalf("message at the limit must be returned untouched, got %d runes", utf8.RuneCountInString(got))
		}
	})
}

func TestWriteSQLError(t *testing.T) {
	type envelope struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	run := func(t *testing.T, err error) (int, envelope) {
		t.Helper()
		e := echo.New()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		if got := writeSQLError(c, err); got != nil {
			t.Fatalf("writeSQLError returned %v", got)
		}
		var body envelope
		if jerr := json.Unmarshal(rec.Body.Bytes(), &body); jerr != nil {
			t.Fatalf("response is not the error envelope: %v (%s)", jerr, rec.Body.String())
		}
		return rec.Code, body
	}

	t.Run("nil 不写响应", func(t *testing.T) {
		e := echo.New()
		rec := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest(http.MethodPost, "/", nil), rec)
		if err := writeSQLError(c, nil); err != nil || rec.Body.Len() != 0 {
			t.Fatalf("nil error must be a no-op, got err=%v body=%q", err, rec.Body.String())
		}
	})

	t.Run("语句错误 → 400 sql_error 且只含首行", func(t *testing.T) {
		status, body := run(t, errors.New(duckMissingTable))
		if status != http.StatusBadRequest || body.Error.Code != "sql_error" {
			t.Fatalf("status/code = %d/%s", status, body.Error.Code)
		}
		if body.Error.Message != "Catalog Error: Table with name no_such_table does not exist!" {
			t.Fatalf("message = %q", body.Error.Message)
		}
	})

	t.Run("被包装的语句错误同样识别", func(t *testing.T) {
		status, body := run(t, errors.Join(errors.New("Constraint Error: NOT NULL constraint failed: t.n")))
		if status != http.StatusBadRequest || body.Error.Code != "sql_error" {
			t.Fatalf("status/code = %d/%s", status, body.Error.Code)
		}
	})

	// 已知哨兵 / context 语义优先：即使错误文本看起来像语句错误，也沿用既有状态码与错误码。
	priority := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout, "request_timeout"},
		{"canceled", context.Canceled, http.StatusServiceUnavailable, "request_canceled"},
		{"row limit", godatabase.ErrRowLimitExceeded, 422, "row_limit_exceeded"},
		{"write conflict", godatabase.ErrWriteConflict, http.StatusConflict, "write_conflict"},
		{"system protected", catalog.ErrSystemProtected, http.StatusForbidden, "system_database_protected"},
		{"wrapped deadline looks like statement error", fmt.Errorf("Catalog Error: slow: %w", context.DeadlineExceeded), http.StatusGatewayTimeout, "request_timeout"},
		{"wrapped conflict looks like statement error", fmt.Errorf("Constraint Error: retry: %w", godatabase.ErrWriteConflict), http.StatusConflict, "write_conflict"},
	}
	for _, tc := range priority {
		t.Run("哨兵优先："+tc.name, func(t *testing.T) {
			status, body := run(t, tc.err)
			if status != tc.wantStatus || body.Error.Code != tc.wantCode {
				t.Fatalf("status/code = %d/%s, want %d/%s", status, body.Error.Code, tc.wantStatus, tc.wantCode)
			}
		})
	}

	// 非语句原因：保持 500 internal_error，且不泄露引擎文本。
	for _, raw := range []string{
		"IO Error: Could not read enough bytes from file",
		"Out of Memory Error: could not allocate block",
		"INTERNAL Error: Attempted to dereference unique_ptr that is NULL!",
		"boom",
	} {
		t.Run("保持 500："+raw, func(t *testing.T) {
			status, body := run(t, errors.New(raw))
			if status != http.StatusInternalServerError || body.Error.Code != "internal_error" || body.Error.Message != "internal error" {
				t.Fatalf("status/code/message = %d/%s/%q", status, body.Error.Code, body.Error.Message)
			}
		})
	}

	t.Run("已是 APIError 原样透传", func(t *testing.T) {
		status, body := run(t, httpkit.NewAPIError(http.StatusForbidden, "system_column_redacted", "hidden", ""))
		if status != http.StatusForbidden || body.Error.Code != "system_column_redacted" {
			t.Fatalf("status/code = %d/%s", status, body.Error.Code)
		}
	})
}
