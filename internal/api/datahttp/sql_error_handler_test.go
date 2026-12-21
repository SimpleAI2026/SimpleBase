// 文件说明：sql_error_handler_test.go — SQL handler 语句级错误出口的集成测试（Query / Execute 的 400 sql_error）
//
// 用法
//
//	go test ./internal/api/datahttp -run 'TestSQLQuery_Statement|TestSQLExecute_Statement|TestSQLStatementErrors_RealEngine'
//
// 调用架构
//
//	[本文件] internal/api/datahttp/sql_error_handler_test.go
//	         │ 测试
//	         ▼
//	[被测] internal/api/datahttp/sql_handler.go（Query / Execute）、sql_errors.go（writeSQLError）
//	         │ 依赖
//	         ▼
//	[同包] sql_handler_test.go（fakeSQLLease / fakeSQLService / setupSQLTestRouter）、database_handler_test.go（doRequest）
//
// 主要符号
//
//	type engineLease struct{…}                 // 把真实 *sql.DB 包成 SQLLease，让真实引擎的报错走完整 handler 链路
//	TestSQLQuery_StatementError / TestSQLQuery_NonStatementErrorsKeepStatus
//	TestSQLExecute_StatementError / TestSQLStatementErrors_RealEngine / TestSQLStatementErrors_SystemDatabase

package datahttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// engineLease 把真实 *sql.DB 适配为 SQLLease：Query / Execute 走 godatabase 的真实实现，
// 因此引擎返回什么错误，handler 就收到什么错误。Batch 不在本文件覆盖范围。
type engineLease struct {
	db          *sql.DB
	notifyCount int
}

func (l *engineLease) Release() {}

func (l *engineLease) Query(ctx context.Context, stmt godatabase.Statement, maxRows int) (godatabase.QueryResult, error) {
	return godatabase.Query(ctx, l.db, stmt, maxRows)
}

func (l *engineLease) Execute(ctx context.Context, stmt godatabase.Statement) (godatabase.QueryResult, error) {
	res, err := godatabase.Execute(ctx, l.db, stmt)
	if err == nil {
		l.notifyCount++
	}
	return res, err
}

func (l *engineLease) Batch(context.Context, []godatabase.Statement, bool) ([]godatabase.QueryResult, error) {
	return nil, errors.New("engineLease: batch not supported")
}

func (l *engineLease) Raw() *sql.DB { return l.db }

func (l *engineLease) NotifyWrite(context.Context) { l.notifyCount++ }

// sqlErrorBody 是统一错误信封，只取断言用到的字段。
type sqlErrorBody struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	} `json:"error"`
}

func decodeSQLError(t *testing.T, body []byte) sqlErrorBody {
	t.Helper()
	var out sqlErrorBody
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("response is not the error envelope: %v (%s)", err, body)
	}
	return out
}

func userSQLService(lease *fakeSQLLease) *fakeSQLService {
	return &fakeSQLService{
		db:    catalog.Database{ID: "db-1", ProjectID: "proj-1", Status: catalog.DatabaseReady},
		lease: lease,
	}
}

func TestSQLQuery_StatementError(t *testing.T) {
	cases := []struct {
		name    string
		err     string
		wantMsg string
	}{
		{"duckdb missing table", "Catalog Error: Table with name no_such_table does not exist!\nDid you mean \"pg_tables\"?\n\nLINE 1: select * from no_such_table\n                      ^", "Catalog Error: Table with name no_such_table does not exist!"},
		{"duckdb parser", "Parser Error: syntax error at or near \"t\"\n\nLINE 1: select * form t\n                      ^", `Parser Error: syntax error at or near "t"`},
		{"sqlite missing table", "no such table: no_such_table", "no such table: no_such_table"},
		{"sqlite syntax", `near "form": syntax error`, `near "form": syntax error`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lease := &fakeSQLLease{queryErr: errors.New(tc.err)}
			e := setupSQLTestRouter(t, userSQLService(lease), true)
			rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/query", QueryRequest{
				SQLStatementRequest: SQLStatementRequest{SQL: "SELECT * FROM no_such_table"},
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			body := decodeSQLError(t, rec.Body.Bytes())
			if body.Error.Code != "sql_error" || body.Error.Message != tc.wantMsg {
				t.Fatalf("code/message = %s / %q, want sql_error / %q", body.Error.Code, body.Error.Message, tc.wantMsg)
			}
			for _, leaked := range []string{"LINE 1:", "Did you mean", "Candidate bindings"} {
				if strings.Contains(rec.Body.String(), leaked) {
					t.Fatalf("response leaked %q: %s", leaked, rec.Body.String())
				}
			}
			if !lease.released {
				t.Fatal("lease not released after statement error")
			}
		})
	}
}

func TestSQLQuery_NonStatementErrorsKeepStatus(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"timeout", context.DeadlineExceeded, http.StatusGatewayTimeout, "request_timeout"},
		{"row limit", godatabase.ErrRowLimitExceeded, 422, "row_limit_exceeded"},
		{"write conflict", godatabase.ErrWriteConflict, http.StatusConflict, "write_conflict"},
		{"engine io failure", errors.New("IO Error: Could not read enough bytes from file"), http.StatusInternalServerError, "internal_error"},
		{"engine internal", errors.New("INTERNAL Error: Attempted to dereference unique_ptr that is NULL!"), http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := setupSQLTestRouter(t, userSQLService(&fakeSQLLease{queryErr: tc.err}), true)
			rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/query", QueryRequest{
				SQLStatementRequest: SQLStatementRequest{SQL: "SELECT 1"},
			})
			body := decodeSQLError(t, rec.Body.Bytes())
			if rec.Code != tc.wantStatus || body.Error.Code != tc.wantCode {
				t.Fatalf("status/code = %d/%s, want %d/%s (%s)", rec.Code, body.Error.Code, tc.wantStatus, tc.wantCode, rec.Body.String())
			}
			if tc.wantStatus == http.StatusInternalServerError && strings.Contains(rec.Body.String(), "IO Error") {
				t.Fatalf("500 response must not leak engine text: %s", rec.Body.String())
			}
		})
	}
}

func TestSQLExecute_StatementError(t *testing.T) {
	lease := &fakeSQLLease{executeErr: errors.New(`Constraint Error: Duplicate key "id: 1" violates primary key constraint.`)}
	e := setupSQLTestRouter(t, userSQLService(lease), true)
	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/execute", ExecuteRequest{
		SQLStatementRequest: SQLStatementRequest{SQL: "INSERT INTO t VALUES (1)"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	body := decodeSQLError(t, rec.Body.Bytes())
	if body.Error.Code != "sql_error" || !strings.HasPrefix(body.Error.Message, "Constraint Error: Duplicate key") {
		t.Fatalf("code/message = %s / %q", body.Error.Code, body.Error.Message)
	}
	if strings.Contains(rec.Body.String(), "rows_affected") {
		t.Fatalf("failed execute must not look like a success: %s", rec.Body.String())
	}
	if lease.notifyCount != 0 {
		t.Fatalf("failed execute must not trigger write sync, notify=%d", lease.notifyCount)
	}
	if !lease.released {
		t.Fatal("lease not released after statement error")
	}
}

// 真实引擎：错误文本不是手写的，直接来自 DuckDB / SQLite 驱动。
func TestSQLStatementErrors_RealEngine(t *testing.T) {
	engines := []struct {
		name, driver, dsn string
		missingTableWant  string
		syntaxWant        string
		uniqueWant        string
	}{
		{"duckdb", "duckdb", "", "Catalog Error: Table with name no_such_table does not exist!", "Parser Error: syntax error at or near", "Constraint Error: Duplicate key"},
		{"sqlite", "sqlite3", ":memory:", "no such table: no_such_table", `near "FORM": syntax error`, "UNIQUE constraint failed: t.id"},
	}
	for _, eng := range engines {
		t.Run(eng.name, func(t *testing.T) {
			db, err := sql.Open(eng.driver, eng.dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			db.SetMaxOpenConns(1) // :memory: 每个连接是独立库，固定单连接
			if _, err := db.Exec("CREATE TABLE t (id INTEGER PRIMARY KEY, n VARCHAR NOT NULL)"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO t VALUES (1, 'a')"); err != nil {
				t.Fatal(err)
			}

			// fakeSQLService 只会返回 *fakeSQLLease；真实引擎租约通过 engineService 注入。
			lease := &engineLease{db: db}
			svc := &engineService{fakeSQLService: userSQLService(nil), lease: lease}
			e := setupSQLTestRouter(t, svc, true)

			query := func(sqlText string) (int, sqlErrorBody, string) {
				rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/query", QueryRequest{
					SQLStatementRequest: SQLStatementRequest{SQL: sqlText},
				})
				var body sqlErrorBody
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				return rec.Code, body, rec.Body.String()
			}
			execute := func(sqlText string) (int, sqlErrorBody, string) {
				rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/execute", ExecuteRequest{
					SQLStatementRequest: SQLStatementRequest{SQL: sqlText},
				})
				var body sqlErrorBody
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				return rec.Code, body, rec.Body.String()
			}
			assertStatementError := func(t *testing.T, label string, status int, body sqlErrorBody, raw, wantPrefix string) {
				t.Helper()
				if status != http.StatusBadRequest || body.Error.Code != "sql_error" {
					t.Fatalf("%s: status/code = %d/%s: %s", label, status, body.Error.Code, raw)
				}
				if !strings.HasPrefix(body.Error.Message, wantPrefix) {
					t.Fatalf("%s: message %q does not start with %q", label, body.Error.Message, wantPrefix)
				}
				if strings.ContainsAny(body.Error.Message, "\n") || strings.Contains(raw, "LINE 1:") || strings.Contains(raw, "Candidate bindings") {
					t.Fatalf("%s: response carries more than the first line: %s", label, raw)
				}
			}

			status, body, raw := query("SELECT * FROM no_such_table")
			assertStatementError(t, "missing table", status, body, raw, eng.missingTableWant)

			status, body, raw = query("SELECT * FORM t")
			assertStatementError(t, "syntax", status, body, raw, eng.syntaxWant)

			status, body, raw = query("SELECT nope FROM t")
			assertStatementError(t, "missing column", status, body, raw, map[string]string{"duckdb": "Binder Error:", "sqlite": "no such column: nope"}[eng.name])

			before := lease.notifyCount
			status, body, raw = execute("INSERT INTO t VALUES (1, 'dup')")
			assertStatementError(t, "unique violation", status, body, raw, eng.uniqueWant)
			status, body, raw = execute("INSERT INTO t VALUES (2, NULL)")
			assertStatementError(t, "not null violation", status, body, raw, map[string]string{"duckdb": "Constraint Error: NOT NULL constraint failed", "sqlite": "NOT NULL constraint failed: t.n"}[eng.name])
			if lease.notifyCount != before {
				t.Fatalf("rejected writes must not trigger write sync (before=%d after=%d)", before, lease.notifyCount)
			}

			// 数据不变：失败的写入没有留下任何行。
			var count int
			if err := db.QueryRow("SELECT count(*) FROM t").Scan(&count); err != nil || count != 1 {
				t.Fatalf("row count = %d (err=%v), want 1", count, err)
			}

			// 正常语句不受影响。
			rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/db-1/query", QueryRequest{
				SQLStatementRequest: SQLStatementRequest{SQL: "SELECT id, n FROM t"},
			})
			if rec.Code != http.StatusOK {
				t.Fatalf("valid query after errors: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// 系统库：读路径语句错误同样只返回首行；写路径仍被系统库保护拒绝，不会走到引擎。
func TestSQLStatementErrors_SystemDatabase(t *testing.T) {
	lease := &fakeSQLLease{queryErr: errors.New("Catalog Error: Table with name nope does not exist!\nDid you mean \"sys_users\"?\n\nLINE 1: select * from nope\n                      ^")}
	svc := &fakeSQLService{
		db:    catalog.Database{ID: "sys", ProjectID: "proj-1", Kind: catalog.DatabaseKindSystem, Status: catalog.DatabaseReady},
		lease: lease,
	}
	e := setupSQLTestRouter(t, svc, true)

	rec := doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/sys/query", QueryRequest{
		SQLStatementRequest: SQLStatementRequest{SQL: "SELECT * FROM nope"},
	})
	body := decodeSQLError(t, rec.Body.Bytes())
	if rec.Code != http.StatusBadRequest || body.Error.Code != "sql_error" || body.Error.Message != "Catalog Error: Table with name nope does not exist!" {
		t.Fatalf("system query error: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Did you mean") || strings.Contains(rec.Body.String(), "LINE 1:") {
		t.Fatalf("system database response leaked extra lines: %s", rec.Body.String())
	}

	rec = doRequest(e, http.MethodPost, "/v1/projects/proj-1/databases/sys/execute", ExecuteRequest{
		SQLStatementRequest: SQLStatementRequest{SQL: "INSERT INTO sys_users VALUES (1)"},
	})
	body = decodeSQLError(t, rec.Body.Bytes())
	if rec.Code != http.StatusForbidden || body.Error.Code != "system_database_protected" {
		t.Fatalf("system write must stay refused: %d %s", rec.Code, rec.Body.String())
	}
	if len(lease.execStmts) != 0 {
		t.Fatal("system write must never reach the engine")
	}
}

// engineService 在 fakeSQLService 的目录行为之上，把 Acquire 换成真实引擎租约。
type engineService struct {
	*fakeSQLService
	lease *engineLease
}

func (s *engineService) Acquire(ctx context.Context, db catalog.Database, mode godatabase.AccessMode) (SQLLease, error) {
	if s.acquireErr != nil {
		return nil, s.acquireErr
	}
	s.acquiredMode = mode
	return s.lease, nil
}
