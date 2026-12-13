// 文件说明：tools.go — 宿主内置数据工具（list_databases / readonly_sql / …）的 MCPTool 实现
//
// 用法
//
//	tools, err := buildTools([]string{ToolListDatabases, ToolReadonlySQL}, toolDeps{DB: db, Obj: obj, Logs: logs})
//
// 调用架构
//
//	[上游] internal/agentbridge/run_tools.go, skilltool.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/tools.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore（脱敏序列化）、internal/auth
//	[同包] mcptool.go, schema.go, tools_sandbox.go, context.go
//
// 主要符号
//
//	type emptyInput struct{…}
//	type listCollectionsInput struct{…}
//	type readonlySQLInput struct{…}
//	type listObjectsInput struct{…}
//	type headObjectInput struct{…}
//	type searchLogsInput struct{…}
//	type toolDeps struct{…}
//	type toolBuilder struct{…}
//	func buildTools(ids []string, deps toolDeps) ([]MCPTool, error)
//
// 工具实现直接产出 MCPTool，由 run 级 MCP 端点暴露给 codex-acp。

package agentbridge

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

type emptyInput struct{}
type listCollectionsInput struct {
	DatabaseID string `json:"database_id" jsonschema:"description=Database UUID to list collections for"`
}
type readonlySQLInput struct {
	DatabaseID string `json:"database_id" jsonschema:"description=Database UUID"`
	SQL        string `json:"sql" jsonschema:"description=A single readonly SQL statement"`
}
type listObjectsInput struct {
	Prefix string `json:"prefix,omitempty" jsonschema:"description=Optional object key prefix"`
}
type headObjectInput struct {
	Key string `json:"key" jsonschema:"description=Project-relative object key"`
}
type searchLogsInput struct {
	Level string `json:"level,omitempty" jsonschema:"description=Optional level filter such as info, warn, error"`
	Q     string `json:"q,omitempty" jsonschema:"description=Optional message substring"`
	Limit int    `json:"limit,omitempty" jsonschema:"description=Max events, default 50"`
}

type toolDeps struct {
	DB      DatabaseAccess
	Obj     ObjectAccess
	Logs    LogReader
	Sandbox Sandbox
}

type toolBuilder struct {
	id    string
	build func(toolDeps) MCPTool
}

var builtinTools = []toolBuilder{
	{ToolListDatabases, listDatabasesTool},
	{ToolListCollections, listCollectionsTool},
	{ToolReadonlySQL, readonlySQLTool},
	{ToolListObjects, listObjectsTool},
	{ToolHeadObject, headObjectTool},
	{ToolSearchLogs, searchLogsTool},
	{ToolLogLevelStats, logLevelStatsTool},
}

// buildTools 按助手启用的工具 ID 装配内置数据工具（未登记的 ID 一律忽略）。
func buildTools(ids []string, deps toolDeps) ([]MCPTool, error) {
	want := map[string]bool{}
	for _, id := range ids {
		if KnownTool(id) {
			want[id] = true
		}
	}
	out := make([]MCPTool, 0, len(want))
	for _, builder := range builtinTools {
		if !want[builder.id] {
			continue
		}
		out = append(out, builder.build(deps))
	}
	if err := buildSandboxTools(&out, want, deps); err != nil {
		return nil, err
	}
	return out, nil
}

func listDatabasesTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolListDatabases, "List user databases in this project (id, name, status). No storage paths or credentials.", true,
		func(ctx context.Context, _ emptyInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.DB == nil {
				return "", fmt.Errorf("database access is not configured")
			}
			list, err := deps.DB.ListDatabases(ctx, rc.Principal, rc.ProjectID)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(list)
		})
}

func listCollectionsTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolListCollections, "List table/collection names in a database via information_schema.", true,
		func(ctx context.Context, in listCollectionsInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.DB == nil {
				return "", fmt.Errorf("database access is not configured")
			}
			if strings.TrimSpace(in.DatabaseID) == "" {
				return "", fmt.Errorf("database_id is required")
			}
			names, err := deps.DB.ListCollections(ctx, rc.Principal, rc.ProjectID, in.DatabaseID)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(map[string]any{"collections": names})
		})
}

func readonlySQLTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolReadonlySQL, "Run a single readonly SQL statement (SELECT/WITH/EXPLAIN/DESCRIBE/SHOW). Writes are rejected.", true,
		func(ctx context.Context, in readonlySQLInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.DB == nil {
				return "", fmt.Errorf("database access is not configured")
			}
			if strings.TrimSpace(in.DatabaseID) == "" || strings.TrimSpace(in.SQL) == "" {
				return "", fmt.Errorf("database_id and sql are required")
			}
			res, err := deps.DB.ReadOnlyQuery(ctx, rc.Principal, rc.ProjectID, in.DatabaseID, in.SQL, 50)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(res)
		})
}

func listObjectsTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolListObjects, "List project object-store keys (relative keys, size, last modified). No credentials.", true,
		func(ctx context.Context, in listObjectsInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.Obj == nil {
				return "", fmt.Errorf("object store is not configured")
			}
			list, err := deps.Obj.ListObjects(ctx, rc.ProjectID, in.Prefix, 100)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(list)
		})
}

func headObjectTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolHeadObject, "Return metadata for one project-relative object key (size, etag, content type). Does not read the body.", true,
		func(ctx context.Context, in headObjectInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.Obj == nil {
				return "", fmt.Errorf("object store is not configured")
			}
			if strings.TrimSpace(in.Key) == "" {
				return "", fmt.Errorf("key is required")
			}
			obj, err := deps.Obj.HeadObject(ctx, rc.ProjectID, in.Key)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(obj)
		})
}

func searchLogsTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolSearchLogs, "Search recent project log events by optional level and substring.", true,
		func(ctx context.Context, in searchLogsInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.Logs == nil {
				return "", fmt.Errorf("log search is not configured")
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 50
			}
			events, err := deps.Logs.SearchLogs(ctx, rc.ProjectID, in.Level, in.Q, limit)
			if err != nil {
				return "", err
			}
			type row struct {
				Level      string `json:"level"`
				Logger     string `json:"logger"`
				Message    string `json:"message"`
				OccurredAt string `json:"occurred_at"`
			}
			rows := make([]row, 0, len(events))
			for _, event := range events {
				rows = append(rows, row{Level: event.Level, Logger: event.Logger, Message: truncate(event.Message, 500), OccurredAt: event.OccurredAt.UTC().Format(time.RFC3339)})
			}
			return agentcore.MarshalToolJSON(rows)
		})
}

func logLevelStatsTool(deps toolDeps) MCPTool {
	return newMCPTool(ToolLogLevelStats, "Count log events in this project grouped by level.", true,
		func(ctx context.Context, _ emptyInput) (string, error) {
			rc, err := requireRun(ctx)
			if err != nil {
				return "", err
			}
			if deps.Logs == nil {
				return "", fmt.Errorf("log stats is not configured")
			}
			stats, err := deps.Logs.LevelStats(ctx, rc.ProjectID)
			if err != nil {
				return "", err
			}
			return agentcore.MarshalToolJSON(stats)
		})
}
