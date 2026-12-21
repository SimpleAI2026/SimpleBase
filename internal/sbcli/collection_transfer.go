// 文件说明：collection_transfer.go — internal/sbcli 的内部实现（cmdDocumentImport、cmdDocumentExport 等）
//
// 用法
//
//	同包调用：cmdDocumentImport() → commands.go；cmdDocumentExport() → commands.go
//	parseDocumentTransfer(name, args, register) 共用 --db / --collection / --format / --file 解析
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/agentbridge
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/sbcli/collection_transfer.go
//	         │ 依赖
//	         ▼
//	[下游] packages/go-sdk
//	[同包] commands.go, config.go, migrations.go, output.go, redact.go 等 6 个
//	[关键引用] cmdDocumentImport() ← commands.go
//
// 主要符号
//
//	cmdDocumentImport(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args ...
//	cmdDocumentExport(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args ...
//	parseDocumentTransfer(name string, args []string, register func(*flag.FlagSet)) ...

package sbcli

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"strings"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

// parseDocumentTransfer 解析 document import / export 共用的 --db / --collection / --format / --file，
// 其余 flag 由 register 注册到同一个 FlagSet。
func parseDocumentTransfer(name string, args []string, register func(*flag.FlagSet)) (database, collection, format, file string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	db := fs.String("db", "", "database ID")
	coll := fs.String("collection", "", "collection name")
	formatFlag := fs.String("format", "ndjson", "csv or ndjson")
	fileFlag := fs.String("file", "", "input or output file")
	if register != nil {
		register(fs)
	}
	if err := fs.Parse(args); err != nil {
		return "", "", "", "", err
	}
	if *db == "" || *coll == "" || fs.NArg() != 0 {
		return "", "", "", "", usagef("%s requires --db and --collection", name)
	}
	return *db, *coll, strings.ToLower(*formatFlag), *fileFlag, nil
}

func cmdDocumentImport(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, stdin io.Reader) (any, error) {
	var dryRun bool
	database, collection, format, file, err := parseDocumentTransfer("document import", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "validate without writing")
	})
	if err != nil {
		return nil, err
	}
	body := stdin
	var opened *os.File
	if file != "" && file != "-" {
		if cfg.Agent {
			return nil, usagef("file_not_allowed")
		}
		opened, err = os.Open(file)
		if err != nil {
			return nil, err
		}
		defer opened.Close()
		body = opened
	}
	return c.Database(database).ImportCollection(ctx, collection, format, dryRun, body)
}

func cmdDocumentExport(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, _ io.Reader) (any, error) {
	var filter, sortBy, fields string
	database, collection, format, file, err := parseDocumentTransfer("document export", args, func(fs *flag.FlagSet) {
		fs.StringVar(&filter, "filter", "", "record filter")
		fs.StringVar(&sortBy, "sort", "", "record sort")
		fs.StringVar(&fields, "fields", "", "comma-separated fields")
	})
	if err != nil {
		return nil, err
	}
	if cfg.Agent {
		return nil, usagef("agent_raw_export_disabled")
	}
	query := gosdk.ExportQuery{Format: format, Filter: filter, Sort: sortBy}
	if fields != "" {
		query.Fields = strings.Split(fields, ",")
	}
	var output bytes.Buffer
	if err := c.Database(database).ExportCollection(ctx, collection, query, &output); err != nil {
		return nil, err
	}
	if file != "" && file != "-" {
		if err := os.WriteFile(file, output.Bytes(), 0o600); err != nil {
			return nil, err
		}
		return map[string]any{"file": file, "bytes": output.Len()}, nil
	}
	return rawOutput{data: output.Bytes()}, nil
}
