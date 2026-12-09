// 文件说明：gofunction_host_integration_test.go — 云函数数据绑定经 Runner 访问真实 SQLite 的集成测试
//
// 用法
//
//	go test ./internal/app -run TestGofunctionHostSQLiteIntegration
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         ▼
//	[本文件] internal/app/gofunction_host_integration_test.go
//	         ▼
//	[下游] functionrun.Runner → projectHost → registry/filedb（SQLite）
//
// 主要符号
//
//	TestGofunctionHostSQLiteIntegration(t *testing.T)

package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/filedb"
	"github.com/linkxzhou/SimpleBase/godatabase/registry"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/dbbridge"
	"github.com/linkxzhou/SimpleBase/internal/functionrun"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

type integrationHostCatalog struct {
	databases map[string]catalog.Database
}

func (c *integrationHostCatalog) ResolveProjectTenant(_ context.Context, projectID string) (string, error) {
	db, ok := c.databases[projectID]
	if !ok {
		return "", fmt.Errorf("unknown project")
	}
	return db.TenantID, nil
}

func (c *integrationHostCatalog) GetDatabase(_ context.Context, _ auth.Principal, projectID, databaseID string) (catalog.Database, error) {
	db, ok := c.databases[projectID]
	if !ok || db.ID != databaseID {
		return catalog.Database{}, fmt.Errorf("database does not belong to project")
	}
	return db, nil
}

func (c *integrationHostCatalog) ResolveProjectStorage(_ context.Context, _, projectID string) (catalog.Database, error) {
	db, ok := c.databases[projectID]
	if !ok {
		return catalog.Database{}, fmt.Errorf("unknown project")
	}
	return db, nil
}

func (c *integrationHostCatalog) GetKVDatabase(ctx context.Context, tenantID, projectID string) (catalog.Database, error) {
	return c.ResolveProjectStorage(ctx, tenantID, projectID)
}

type integrationFunctionStore struct{ source string }

func (s *integrationFunctionStore) ResolveActiveSource(context.Context, string, string) (systemdb.GoFuncVersion, error) {
	return systemdb.GoFuncVersion{Version: 1, Source: s.source}, nil
}

func (s *integrationFunctionStore) RecordGoFuncInvoke(context.Context, string, string, string, int64, string, int, int64, string, string) {
}

func TestGofunctionHostSQLiteIntegration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	factory := &filedb.Factory{DataRoot: root, CacheDir: t.TempDir(), Syncer: filedb.NewLocalSyncer()}
	reg := registry.New(factory, nil, registry.Options{Writable: true}, nil, nil)
	t.Cleanup(func() { _ = reg.Shutdown(context.Background()) })

	cat := &integrationHostCatalog{databases: map[string]catalog.Database{}}
	for _, projectID := range []string{"prj00001", "prj00002"} {
		path, err := godatabase.PathForProject(projectID, catalog.EngineSQLite)
		if err != nil {
			t.Fatal(err)
		}
		cat.databases[projectID] = catalog.Database{
			ID: "db-" + projectID, TenantID: "tenant-1", ProjectID: projectID,
			Kind: catalog.DatabaseKindUser, Status: catalog.DatabaseReady, DatabasePath: path,
		}
	}
	hostFactory := newHostFactory(cat, dbbridge.RegistryFrom(reg), nil)
	readWrite := []auth.Permission{auth.DatabaseRead, auth.DatabaseWrite}
	for i, projectID := range []string{"prj00001", "prj00002"} {
		h := hostFactory(functionrun.Request{ProjectID: projectID, Permissions: readWrite})
		if _, err := h.Exec(ctx, "CREATE TABLE tasks (value TEXT)", nil); err != nil {
			t.Fatalf("create %s: %v", projectID, err)
		}
		if _, err := h.Exec(ctx, "INSERT INTO tasks(value) VALUES (?)", []any{fmt.Sprintf("project-%c", 'a'+i)}); err != nil {
			t.Fatalf("seed %s: %v", projectID, err)
		}
	}

	source := `package main
import "simplebase/sdk"
func Handler(req map[string]interface{}) interface{} {
	op, _ := req["op"].(string)
	if op == "write" {
		_, err := sdk.Exec("UPDATE tasks SET value = 'changed'", nil)
		if err != nil { return err.Error() }
		return "written"
	}
	if op == "multi" {
		_, err := sdk.Query("SELECT 1; DROP TABLE tasks", nil)
		if err != nil { return err.Error() }
		return "accepted"
	}
	if op == "nul" {
		_, err := sdk.Query("SELECT 1\x00", nil)
		if err != nil { return err.Error() }
		return "accepted"
	}
	rows, err := sdk.Query("SELECT value FROM tasks", nil)
	if err != nil { return err.Error() }
	return rows[0]["value"]
}`
	runner := functionrun.NewRunnerWithHost(&integrationFunctionStore{source: source}, 1, hostFactory)
	run := func(projectID, op string, permissions []auth.Permission) string {
		t.Helper()
		body := []byte(`{}`)
		if op != "" {
			body = []byte(`{"op":"` + op + `"}`)
		}
		result, err := runner.Run(ctx, functionrun.Request{
			ProjectID: projectID, FuncFile: "host_integration", FuncExport: "Handler",
			Input: body, Permissions: permissions,
		})
		if err != nil {
			t.Fatalf("run %s %s: %v", projectID, op, err)
		}
		return string(result.Output)
	}

	if got := run("prj00001", "", readWrite); got != `"project-a"` {
		t.Fatalf("project A query = %s", got)
	}
	if got := run("prj00002", "", readWrite); got != `"project-b"` {
		t.Fatalf("cached project B query = %s", got)
	}
	if got := run("prj00001", "multi", readWrite); got == `"accepted"` {
		t.Fatal("multi-statement query was accepted")
	}
	if got := run("prj00001", "nul", readWrite); got == `"accepted"` {
		t.Fatal("NUL query was accepted")
	}
	if got := run("prj00001", "write", []auth.Permission{auth.DatabaseRead}); got != `"simplebase/sdk: permission denied"` {
		t.Fatalf("read-only write = %s", got)
	}
	if got := run("prj00001", "", []auth.Permission{auth.DatabaseWrite}); got != `"simplebase/sdk: permission denied"` {
		t.Fatalf("write-only query = %s", got)
	}
	if got := run("prj00001", "", readWrite); got != `"project-a"` {
		t.Fatalf("data changed after rejected writes: %s", got)
	}
	if got := run("prj00001", "write", readWrite); got != `"written"` {
		t.Fatalf("write = %s", got)
	}
	if got := run("prj00001", "", readWrite); got != `"changed"` {
		t.Fatalf("query after write = %s", got)
	}
	if got := run("prj00002", "", readWrite); got != `"project-b"` {
		t.Fatalf("cross-project isolation = %s", got)
	}
}
