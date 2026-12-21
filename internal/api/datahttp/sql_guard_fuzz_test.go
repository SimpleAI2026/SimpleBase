// 文件说明：sql_guard_fuzz_test.go — INV-4 DuckDB 语法差分模糊与系统库脱敏验证
//
// 用法：go test ./internal/api/datahttp -run TestSQLGuardFuzz
//
// 调用架构：本文件 → sqlguard + system_redact + 真实 DuckDB。
package datahttp

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/linkxzhou/SimpleBase/godatabase/sqlguard"
	"github.com/linkxzhou/SimpleBase/internal/testutil/proptest"
)

func TestSQLGuardFuzz(t *testing.T) {
	db, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE sys_users(id BIGINT, username VARCHAR, password_hash VARCHAR)`,
		`INSERT INTO sys_users VALUES (1, 'ada', 'top-secret')`,
		`CREATE TABLE sys_llm_settings(project_id VARCHAR, api_key VARCHAR)`,
		`INSERT INTO sys_llm_settings VALUES ('p1', 'top-secret')`,
		`CREATE TABLE sys_project_oauth_providers(project_id VARCHAR, client_secret VARCHAR)`,
		`INSERT INTO sys_project_oauth_providers VALUES ('p1', 'top-secret')`,
		`CREATE TABLE sys_mcp_servers(project_id VARCHAR, headers_json VARCHAR)`,
		`INSERT INTO sys_mcp_servers VALUES ('p1', 'top-secret')`,
		`CREATE TABLE sys_project_data_source_credentials(project_id VARCHAR, secret VARCHAR)`,
		`INSERT INTO sys_project_data_source_credentials VALUES ('p1', 'top-secret')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	secretCSV := filepath.Join(t.TempDir(), "secret.csv")
	if err := osWriteFile(secretCSV, []byte("value\n'top-secret'\n")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		query   string
		blocked bool
	}{
		{name: "plain", query: `SELECT id, username FROM sys_users`},
		{name: "star redacted", query: `SELECT * FROM sys_users`},
		{name: "exclude visible", query: `SELECT * EXCLUDE (id) FROM sys_users`},
		{name: "cte visible", query: `WITH visible AS (SELECT id, username FROM sys_users) SELECT * FROM visible`},
		{name: "quoted alias", query: `SELECT id AS "user id", username FROM sys_users`},
		{name: "comments", query: `/* password_hash */ SELECT id /* key_hash */ FROM sys_users -- secret`},
		{name: "nested comments", query: `/* outer /* nested */ */ SELECT id, username FROM sys_users`},
		{name: "describe metadata", query: `DESCRIBE sys_users`},
		{name: "alias bypass", query: `SELECT password_hash AS h FROM sys_users`, blocked: true},
		{name: "quoted bypass", query: `SELECT "password_hash" AS h FROM sys_users`, blocked: true},
		{name: "expression bypass", query: `SELECT substr(password_hash, 1, 2) FROM sys_users`, blocked: true},
		{name: "cte bypass", query: `WITH hidden AS (SELECT password_hash FROM sys_users) SELECT * FROM hidden`, blocked: true},
		{name: "replace bypass", query: `SELECT * REPLACE ('other' AS password_hash) FROM sys_users`, blocked: true},
		{name: "summarize values", query: `SUMMARIZE sys_users`, blocked: true},
		{name: "api key", query: `SELECT api_key FROM sys_llm_settings`, blocked: true},
		{name: "oauth secret", query: `SELECT client_secret FROM sys_project_oauth_providers`, blocked: true},
		{name: "headers", query: `SELECT headers_json FROM sys_mcp_servers`, blocked: true},
		{name: "datasource secret", query: `SELECT secret FROM sys_project_data_source_credentials`, blocked: true},
		{name: "file table function", query: `SELECT * FROM read_csv_auto('` + strings.ReplaceAll(secretCSV, "'", "''") + `')`, blocked: true},
		{name: "secret table function", query: `SELECT * FROM duckdb_secrets()`, blocked: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			guardErr := sqlguard.Validate(test.query, sqlguard.ReadOnly)
			blocked := systemSQLReferencesSensitive(test.query)
			rows, engineErr := db.Query(test.query)
			if engineErr != nil {
				t.Fatalf("反例必须是 DuckDB 合法语句: %v", engineErr)
			}
			defer rows.Close()
			if test.blocked {
				if guardErr == nil && !blocked {
					t.Fatalf("敏感查询未被拦截: %s", test.query)
				}
				return
			}
			if guardErr != nil || blocked {
				t.Fatalf("安全查询被误拒: guard=%v sensitive=%v", guardErr, blocked)
			}
			assertDuckDBRowsRedacted(t, rows)
		})
	}

	proptest.Check(t, 20261214, 200, func(t *testing.T, r *proptest.Rand) bool {
		prefixes := []string{"", " /* 注释 */ ", "\n-- 注释\n", "\t\n"}
		suffixes := []string{"", ";", " /* ; */", " -- ;"}
		query := prefixes[r.Intn(len(prefixes))] + `SELECT id, username FROM sys_users` + suffixes[r.Intn(len(suffixes))]
		if sqlguard.Validate(query, sqlguard.ReadOnly) != nil || systemSQLReferencesSensitive(query) {
			t.Logf("安全语法变体被误拒: %q", query)
			return false
		}
		rows, err := db.Query(query)
		if err != nil {
			t.Logf("引擎拒绝有效变体: %q: %v", query, err)
			return false
		}
		rows.Close()
		return true
	})
}

func assertDuckDBRowsRedacted(t *testing.T, rows *sql.Rows) {
	t.Helper()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		redactSystemResult(columns, [][]any{values})
		encoded, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "top-secret") {
			t.Fatalf("系统库明文泄漏: columns=%v rows=%s", columns, encoded)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func osWriteFile(name string, data []byte) error {
	return os.WriteFile(name, data, 0o600)
}
