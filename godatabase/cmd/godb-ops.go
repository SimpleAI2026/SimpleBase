// 文件说明：godb-ops.go — godb 的快照、检查与本地压测命令。
//
// 用法
//
//	godb snapshot|inspect|bench --project <id> [选项]
//
// 调用架构
//
//	main 分发 → cli_env 打开 registry → filedb / kv。
//
// 主要符号
//
//	cmdSnapshot / cmdInspect / cmdBench
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/filedb"
	"github.com/linkxzhou/SimpleBase/godatabase/kv"
)

func cmdSnapshot(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	project := fs.String("project", "", "项目 ID")
	out := fs.String("out", "", "输出文件路径")
	jsonOut := fs.Bool("json", false, "JSON 输出")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" || *out == "" {
		return errors.New("usage: godb snapshot --project <id> --out <file>")
	}
	e := parseEnv(*jsonOut)
	spec, err := e.spec(*project)
	if err != nil {
		return err
	}
	_, lease, cleanup, err := e.openReg(ctx, *project, true)
	if err != nil {
		return err
	}
	defer cleanup()
	h := lease.Handle
	engine, _ := godatabase.EngineFromPath(spec.DatabasePath)
	info, err := filedb.SnapshotFile(ctx, h.Conn(), dbFilePath(e, h), engine, *out)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(map[string]any{
			"project": *project, "engine": engine,
			"size_bytes": info.SizeBytes, "sha256": info.SHA256,
			"completed_at": info.CompletedAt,
		})
	}
	fmt.Printf("snapshot project=%s engine=%s size=%d\nsha256=%s\n", *project, engine, info.SizeBytes, info.SHA256)
	return nil
}

func cmdInspect(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	project := fs.String("project", "", "项目 ID")
	jsonOut := fs.Bool("json", false, "JSON 输出")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("usage: godb inspect --project <id>")
	}
	e := parseEnv(*jsonOut)
	_, lease, cleanup, err := e.openReg(ctx, *project, false)
	if err != nil {
		return err
	}
	defer cleanup()
	h := lease.Handle

	tables, _ := h.Query(ctx, godatabase.Statement{SQL: tableListSQL(e)}, 200)
	schemaReady, _ := kv.New(h.Conn()).HasSchema(ctx)
	out := map[string]any{
		"project":      *project,
		"engine":       e.engine(),
		"tables":       tableNames(tables),
		"kv_schema_ok": schemaReady,
	}
	if *jsonOut {
		return printJSON(out)
	}
	fmt.Printf("project=%s engine=%s kv_schema=%v\n", *project, e.engine(), schemaReady)
	fmt.Println("tables:")
	for _, n := range out["tables"].([]string) {
		fmt.Println("  -", n)
	}
	return nil
}

func cmdBench(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	project := fs.String("project", "", "项目 ID")
	ops := fs.Int("ops", 1000, "每项操作次数")
	jsonOut := fs.Bool("json", false, "JSON 输出")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("usage: godb bench --project <id> --ops <n>")
	}
	if *ops <= 0 {
		return fmt.Errorf("godb: bench ops must be positive, got %d", *ops)
	}
	e := parseEnv(*jsonOut)
	_, lease, cleanup, err := e.openReg(ctx, *project, true)
	if err != nil {
		return err
	}
	defer cleanup()
	h := lease.Handle
	store := kv.New(h.Conn())
	ctx2 := ctx

	// SET（走事务闭包，一次事务写一个 key）
	setDur, err := benchLoop(*ops, func(i int) error {
		return store.Update(ctx2, func(tx *kv.Tx) error {
			_, err := tx.Str().SetWith(ctx2, benchKey(i), []byte(fmt.Sprintf("v%d", i)), kv.SetOptions{})
			return err
		})
	})
	if err != nil {
		return err
	}
	// GET
	getDur, err := benchLoop(*ops, func(i int) error {
		return store.View(ctx2, func(tx *kv.Tx) error {
			_, err := tx.Str().Get(ctx2, benchKey(i))
			if err != nil && !errors.Is(err, kv.ErrNotFound) {
				return err
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	// 批量 EXISTS / DEL：一次调用覆盖全部 ops 个 key（K3：单条 IN 查询）
	keys := make([]string, *ops)
	for i := range keys {
		keys[i] = benchKey(i)
	}
	existsDur, err := benchLoop(1, func(int) error {
		return store.View(ctx2, func(tx *kv.Tx) error {
			_, err := tx.Key().Exists(ctx2, keys...)
			return err
		})
	})
	if err != nil {
		return err
	}
	delDur, err := benchLoop(1, func(int) error {
		return store.Update(ctx2, func(tx *kv.Tx) error {
			_, err := tx.Key().Delete(ctx2, keys...)
			return err
		})
	})
	if err != nil {
		return err
	}
	h.NotifyWrite(ctx)
	setP50, setP99 := percentile(setDur)
	getP50, getP99 := percentile(getDur)
	if *jsonOut {
		return printJSON(map[string]any{
			"ops":     *ops,
			"set_p50": setP50, "set_p99": setP99,
			"get_p50": getP50, "get_p99": getP99,
			"exists_all": existsDur[0], "del_all": delDur[0],
		})
	}
	fmt.Printf("ops=%d\nset: p50=%s p99=%s\nget: p50=%s p99=%s\nexists(%d keys): %s\ndel(%d keys): %s\n",
		*ops, setP50, setP99, getP50, getP99, *ops, existsDur[0], *ops, delDur[0])
	return nil
}
