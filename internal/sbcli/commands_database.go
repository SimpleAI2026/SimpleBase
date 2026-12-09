// 文件说明：internal/sbcli database / sql / schema 命令实现（原 commands_resources.go 拆出）
//
// 单 ID 的 database get / delete、schema show 直接在 commands.go 的命令表里用 idResult 适配，不在本文件重复。
package sbcli

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"strconv"
	"strings"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

type databaseNameFlags struct {
	Name string `flag:"name,required"`
}

type sqlFlags struct {
	Database  string `flag:"database,required"`
	Statement string `flag:"statement,required"`
}

type schemaTableFlags struct {
	Database string `flag:"database,required"`
	Table    string `flag:"table,required"`
}

type schemaCreateFlags struct {
	Database string `flag:"database,required"`
	Name     string `flag:"name,required"`
	Columns  string `flag:"columns,required"`
}

type schemaColumnFlags struct {
	Database string `flag:"database,required"`
	Table    string `flag:"table,required"`
	Column   string `flag:"column,required"`
}

func cmdDatabaseList(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "limit", "cursor")
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(*f["limit"])
	return c.ListDatabases(ctx, limit, *f["cursor"])
}

func cmdDatabaseCreate(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, stdin io.Reader) (any, error) {
	var flags databaseNameFlags
	f, err := decodeFlags(args, &flags, "data-model", "init-sql")
	if err != nil {
		return nil, err
	}
	in := gosdk.CreateDatabaseInput{Name: flags.Name, DataModel: *f["data-model"]}
	if p := strings.TrimSpace(*f["init-sql"]); p != "" {
		// planv6.0 D3：助手模式 --init-sql 只接受 "-"（stdin）。
		if cfg.Agent && p != "-" {
			return nil, usagef("file_not_allowed: agent mode requires --init-sql - (stdin)")
		}
		sql, err := readFileOrDash(p, stdin)
		if err != nil {
			return nil, err
		}
		in.InitSQL = sql
	}
	return c.CreateDatabaseWith(ctx, in)
}

// sqlCommand 是 `sql query`（exec=false）与 `sql exec`（exec=true）共用的入口：flag 集合只在这里声明一次。
func sqlCommand(exec bool) commandFunc {
	return func(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, stdin io.Reader) (any, error) {
		return runSQL(ctx, c, args, stdin, exec)
	}
}
func runSQL(ctx context.Context, c *gosdk.Client, args []string, stdin io.Reader, exec bool) (any, error) {
	var in sqlFlags
	f, err := decodeFlags(args, &in, "param", "max-rows")
	if err != nil {
		return nil, err
	}
	stmt := in.Statement
	if stmt == "-" {
		b, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if err != nil {
			return nil, err
		}
		stmt = string(b)
	}
	var params []any
	if p := strings.TrimSpace(*f["param"]); p != "" {
		if err := json.Unmarshal([]byte(p), &params); err != nil {
			return nil, usagef("--param must be a JSON array")
		}
	}
	scoped := c.Database(in.Database)
	if exec {
		return scoped.Execute(ctx, stmt, params)
	}
	maxRows, _ := strconv.Atoi(*f["max-rows"])
	return scoped.Query(ctx, stmt, params, maxRows)
}

func cmdSQLBatch(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, stdin io.Reader) (any, error) {
	set := flag.NewFlagSet("batch", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	db := set.String("database", "", "")
	file := set.String("file", "", "")
	statement := set.String("statement", "", "")
	transactional := set.Bool("transactional", false, "")
	if err := set.Parse(args); err != nil {
		return nil, usagef("%s", err.Error())
	}
	if strings.TrimSpace(*db) == "" || (strings.TrimSpace(*file) == "" && strings.TrimSpace(*statement) == "") {
		return nil, usagef("--database and (--file | --statement) are required")
	}
	// planv6.0 D3：助手模式 --file 只接受 "-"（stdin JSON）；人类可用路径或
	// --statement 内联。
	var b []byte
	if strings.TrimSpace(*statement) != "" {
		b = []byte(*statement)
	} else {
		if cfg.Agent && *file != "-" {
			return nil, usagef("file_not_allowed: agent mode requires --file - (stdin) or --statement")
		}
		var r io.Reader
		if *file == "-" {
			r = io.LimitReader(stdin, 1<<20)
		} else {
			fh, err := os.Open(*file)
			if err != nil {
				return nil, err
			}
			defer fh.Close()
			r = fh
		}
		var err error
		b, err = io.ReadAll(r)
		if err != nil {
			return nil, err
		}
	}
	var stmts []gosdk.SQLStatement
	if err := json.Unmarshal(b, &stmts); err != nil {
		return nil, usagef("batch input must be a JSON array of {sql, args}")
	}
	return c.Database(*db).Batch(ctx, stmts, *transactional)
}

func cmdSchemaRows(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in schemaTableFlags
	f, err := decodeFlags(args, &in, "limit")
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(*f["limit"])
	return c.ListTableRows(ctx, in.Database, in.Table, limit)
}

func cmdSchemaCreate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in schemaCreateFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	var columns []gosdk.SchemaColumn
	if err := json.Unmarshal([]byte(in.Columns), &columns); err != nil {
		return nil, usagef("--columns must be a JSON array")
	}
	return c.CreateTable(ctx, in.Database, gosdk.SchemaTable{Name: in.Name, Columns: columns})
}

func cmdSchemaAddColumn(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in schemaColumnFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	var col gosdk.SchemaColumn
	if err := json.Unmarshal([]byte(in.Column), &col); err != nil {
		return nil, usagef("--column must be JSON")
	}
	return c.AddColumn(ctx, in.Database, in.Table, col)
}
