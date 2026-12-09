// 文件说明：datasource_repo_test.go — 外部数据源目录与凭据分离存储测试
package systemdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/datasource"
	_ "github.com/uglyer/go-sqlite3"
)

func TestDataSourceRepositoryStoresCredentialSeparately(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := EnsureSystemSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLDataSourceRepository(db, nil)
	ds := datasource.DataSource{
		ID: "ds1", ProjectID: "p1", Kind: datasource.KindPostgres,
		Host: "db.example.com", Port: 5432, Database: "app", Username: "app",
		CredentialRef: "cred-1", Password: "top-secret", ReadOnly: true, Status: "ready",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := repo.Upsert(context.Background(), ds); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sys_project_data_source_credentials WHERE project_id = 'p1' AND credential_ref = 'cred-1' AND secret = 'top-secret'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("credential not stored separately: count=%d err=%v", count, err)
	}
	loaded, err := repo.Get(context.Background(), "p1", "ds1")
	if err != nil || loaded.Password != "top-secret" {
		t.Fatalf("credential resolution failed: %+v err=%v", loaded, err)
	}
	encoded, _ := json.Marshal(loaded.PublicView())
	if strings.Contains(string(encoded), "top-secret") || strings.Contains(string(encoded), "cred-1") {
		t.Fatalf("public view leaks credential: %s", encoded)
	}
	if err := repo.Delete(context.Background(), "p1", "ds1"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveCredential(context.Background(), "p1", "cred-1"); err == nil {
		t.Fatal("deleted data source credential must be removed")
	}
}
