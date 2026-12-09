// 文件说明：internal/sbcli collection / document 命令实现（原 commands_resources.go 拆出）
package sbcli

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

type databaseCollectionFlags struct {
	Database   string `flag:"database,required"`
	Collection string `flag:"collection,required"`
}

type collectionCreateFlags struct {
	Database string `flag:"database,required"`
	Name     string `flag:"name,required"`
}

type collectionJSONFlags struct {
	Database   string `flag:"database,required"`
	Collection string `flag:"collection,required"`
	JSON       string `flag:"json,required"`
}

type documentRefFlags struct {
	Database   string `flag:"database,required"`
	Collection string `flag:"collection,required"`
	ID         string `flag:"id,required"`
}

func cmdCollectionList(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	id, err := databaseFlag(args)
	if err != nil {
		return nil, err
	}
	return c.Database(id).ListCollections(ctx)
}

func cmdCollectionCreate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in collectionCreateFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	if err := c.Database(in.Database).CreateCollection(ctx, in.Name); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "name": in.Name}, nil
}

func cmdDocumentList(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in databaseCollectionFlags
	f, err := decodeFlags(args, &in, "limit", "cursor", "offset", "filter", "sort", "fields", "count")
	if err != nil {
		return nil, err
	}
	query := gosdk.DocumentQuery{Cursor: *f["cursor"], Filter: *f["filter"], Sort: *f["sort"], Count: *f["count"] == "1" || *f["count"] == "true"}
	if *f["fields"] != "" {
		query.Fields = strings.Split(*f["fields"], ",")
	}
	for name, target := range map[string]*int{"limit": &query.Limit, "offset": &query.Offset} {
		if *f[name] == "" {
			continue
		}
		value, err := strconv.Atoi(*f[name])
		if err != nil {
			return nil, usagef("--%s must be an integer", name)
		}
		*target = value
	}
	return c.Database(in.Database).ListDocumentsWithOptions(ctx, in.Collection, query)
}

func cmdDocumentInsert(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	return docWrite(ctx, c, args, "insert")
}

func cmdDocumentUpdate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	return docWrite(ctx, c, args, "update")
}

func cmdDocumentDelete(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in documentRefFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	if err := c.Database(in.Database).DeleteDocument(ctx, in.Collection, in.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func cmdCollectionTruncate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	db, col, err := documentCollectionFlags(args)
	if err != nil {
		return nil, err
	}
	if err := c.Database(db).TruncateCollection(ctx, col); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func cmdCollectionSchemaGet(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	db, col, err := documentCollectionFlags(args)
	if err != nil {
		return nil, err
	}
	return c.Database(db).GetCollectionSchema(ctx, col)
}

func cmdCollectionSchemaPut(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in collectionJSONFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	var schema gosdk.CollectionSchema
	if err := json.Unmarshal([]byte(in.JSON), &schema); err != nil {
		return nil, usagef("--json must be a collection schema")
	}
	schema.Name = in.Collection
	return c.Database(in.Database).PutCollectionSchema(ctx, schema)
}

func documentCollectionFlags(args []string) (string, string, error) {
	var in databaseCollectionFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return "", "", err
	}
	return in.Database, in.Collection, nil
}

func cmdDocumentGet(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in documentRefFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	return c.Database(in.Database).GetDocument(ctx, in.Collection, in.ID)
}

func cmdDocumentPatch(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	return docWrite(ctx, c, args, "patch")
}

func cmdDocumentBatch(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in collectionJSONFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	var documents []gosdk.Document
	if err := json.Unmarshal([]byte(in.JSON), &documents); err != nil || len(documents) == 0 {
		return nil, usagef("--json must be a non-empty document array")
	}
	items, err := c.Database(in.Database).BatchDocuments(ctx, in.Collection, documents)
	return map[string]any{"items": items}, err
}

func docWrite(ctx context.Context, c *gosdk.Client, args []string, kind string) (any, error) {
	var in collectionJSONFlags
	f, err := decodeFlags(args, &in, "id")
	if err != nil {
		return nil, err
	}
	var doc gosdk.Document
	if err := json.Unmarshal([]byte(in.JSON), &doc); err != nil {
		return nil, usagef("--json must be an object")
	}
	if kind == "update" || kind == "patch" {
		id, err := need(f, "id")
		if err != nil {
			return nil, err
		}
		if kind == "patch" {
			return c.Database(in.Database).PatchDocument(ctx, in.Collection, id, doc)
		}
		return c.Database(in.Database).UpdateDocument(ctx, in.Collection, id, doc)
	}
	return c.Database(in.Database).InsertDocument(ctx, in.Collection, doc)
}
