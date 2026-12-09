// 文件说明：internal/sbcli function 命令实现（原 commands_resources.go 拆出）
package sbcli

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

type functionNameFlags struct {
	Name string `flag:"name,required"`
}

type functionCreateFlags struct {
	Name string `flag:"name,required"`
	File string `flag:"file,required"`
}

type functionVersionFlags struct {
	Name    string `flag:"name,required"`
	Version string `flag:"version,required"`
}

type functionTestFlags struct {
	Name    string `flag:"name,required"`
	Version string `flag:"version,required"`
	Export  string `flag:"export,required"`
}

type functionInvokeFlags struct {
	Name   string `flag:"name,required"`
	Export string `flag:"export,required"`
}

func cmdFunctionList(ctx context.Context, c *gosdk.Client, _ loadedConfig, _ []string, _ io.Reader) (any, error) {
	raw, err := c.ListFunctions(ctx)
	return resultOf(raw), err
}

func cmdFunctionCreate(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, stdin io.Reader) (any, error) {
	var in functionCreateFlags
	f, err := decodeFlags(args, &in, "description", "source-b64", "activate")
	if err != nil {
		return nil, err
	}
	activate := true
	if s := strings.TrimSpace(*f["activate"]); s != "" {
		activate, err = strconv.ParseBool(s)
		if err != nil {
			return nil, usagef("--activate must be true or false")
		}
	}
	src, err := readSource(in.File, *f["source-b64"], stdin, cfg.Agent)
	if err != nil {
		return nil, err
	}
	raw, err := c.CreateFunctionWith(ctx, in.Name, string(src), *f["description"], activate)
	return resultOf(raw), err
}

func cmdFunctionUpdate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in functionNameFlags
	f, err := decodeFlags(args, &in, "description")
	if err != nil {
		return nil, err
	}
	raw, err := c.UpdateFunction(ctx, in.Name, *f["description"])
	return resultOf(raw), err
}

func cmdFunctionVersions(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, stdin io.Reader) (any, error) {
	// function versions list|get|create  --name --version --file
	if len(args) == 0 {
		return nil, usagef("usage: function versions <list|get|create>")
	}
	sub := args[0]
	var in functionNameFlags
	f, err := decodeFlags(args[1:], &in, "version", "file", "note", "source-b64")
	if err != nil {
		return nil, err
	}
	switch sub {
	case "list":
		raw, err := c.ListFunctionVersions(ctx, in.Name)
		return resultOf(raw), err
	case "get":
		ver, err := need(f, "version")
		if err != nil {
			return nil, err
		}
		raw, err := c.GetFunctionVersion(ctx, in.Name, ver)
		return resultOf(raw), err
	case "create":
		path, err := need(f, "file")
		if err != nil {
			return nil, err
		}
		src, err := readSource(path, *f["source-b64"], stdin, cfg.Agent)
		if err != nil {
			return nil, err
		}
		raw, err := c.CreateFunctionVersion(ctx, in.Name, string(src), *f["note"], false)
		return resultOf(raw), err
	default:
		return nil, usagef("unknown function versions action")
	}
}

func cmdFunctionActivate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in functionVersionFlags
	if _, err := decodeFlags(args, &in); err != nil {
		return nil, err
	}
	raw, err := c.ActivateFunctionVersion(ctx, in.Name, in.Version)
	return resultOf(raw), err
}

func cmdFunctionTest(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in functionTestFlags
	f, err := decodeFlags(args, &in, "input")
	if err != nil {
		return nil, err
	}
	body := json.RawMessage(*f["input"])
	raw, err := c.TestFunction(ctx, in.Name, in.Version, in.Export, body)
	return resultOf(raw), err
}

func cmdFunctionInvoke(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	var in functionInvokeFlags
	f, err := decodeFlags(args, &in, "input")
	if err != nil {
		return nil, err
	}
	body := json.RawMessage(*f["input"])
	raw, err := c.InvokeFunction(ctx, in.Name, in.Export, body)
	return resultOf(raw), err
}
