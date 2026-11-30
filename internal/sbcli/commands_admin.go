// 文件说明：internal/sbcli log / user / project / apikey / settings / quota / audit 命令实现（原 commands_resources.go 拆出）
package sbcli

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

func cmdLogSearch(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "level", "q", "limit", "since")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	from, err := parseLogTimeFlag(*f["since"], "since", now)
	if err != nil {
		return nil, err
	}
	if from.After(now) {
		return nil, usagef("--since must not be in the future")
	}
	limit, _ := strconv.Atoi(*f["limit"])
	raw, err := c.SearchLogsWindow(ctx, *f["level"], *f["q"], limit, from, time.Time{})
	return decodeRaw(raw), err
}

func cmdLogStats(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "group-by", "since", "until")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	from, err := parseLogTimeFlag(*f["since"], "since", now)
	if err != nil {
		return nil, err
	}
	to, err := parseLogTimeFlag(*f["until"], "until", now)
	if err != nil {
		return nil, err
	}
	if from.After(now) {
		return nil, usagef("--since must not be in the future")
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return nil, usagef("--since must not be after --until")
	}
	raw, err := c.LogStats(ctx, strings.TrimSpace(*f["group-by"]), from, to)
	return decodeRaw(raw), err
}

func parseLogTimeFlag(value, name string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if duration, err := time.ParseDuration(value); err == nil {
		return now.Add(-duration), nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, usagef("--%s must be a duration (for example 1h) or RFC3339 time", name)
	}
	return parsed.UTC(), nil
}

func cmdUserList(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "limit", "cursor")
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(*f["limit"])
	raw, err := c.ListUsers(ctx, limit, *f["cursor"])
	return decodeRaw(raw), err
}

func cmdUserCreate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, stdin io.Reader) (any, error) {
	if strings.Contains(strings.Join(args, " "), "--password") && !strings.Contains(strings.Join(args, " "), "--password-stdin") {
		return nil, usagef("passwords must be passed with --password-stdin")
	}
	f, _, err := mustFlags(args, "username", "role", "display-name", "email")
	if err != nil {
		return nil, err
	}
	user, err := need(f, "username")
	if err != nil {
		return nil, err
	}
	pw, err := io.ReadAll(io.LimitReader(stdin, 4096))
	if err != nil {
		return nil, err
	}
	raw, err := c.CreateUser(ctx, gosdk.UserInput{
		Username: user, Password: strings.TrimSpace(string(pw)), Role: *f["role"],
		DisplayName: *f["display-name"], Email: *f["email"],
	})
	return decodeRaw(raw), err
}

func cmdUserUpdate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "id", "role", "display-name", "email")
	if err != nil {
		return nil, err
	}
	id, err := need(f, "id")
	if err != nil {
		return nil, err
	}
	raw, err := c.UpdateUser(ctx, id, gosdk.UserInput{Role: *f["role"], DisplayName: *f["display-name"], Email: *f["email"]})
	return decodeRaw(raw), err
}

func cmdUserDisable(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	id, err := one(args, "id")
	if err != nil {
		return nil, err
	}
	st := "disabled"
	raw, err := c.UpdateUser(ctx, id, gosdk.UserInput{Status: &st})
	return decodeRaw(raw), err
}

func cmdProjectList(ctx context.Context, c *gosdk.Client, _ loadedConfig, _ []string, _ io.Reader) (any, error) {
	raw, err := c.ListProjects(ctx)
	return decodeRaw(raw), err
}

func cmdProjectCreate(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "name", "engine", "id")
	if err != nil {
		return nil, err
	}
	name, err := need(f, "name")
	if err != nil {
		return nil, err
	}
	raw, err := c.CreateProjectWithID(ctx, strings.TrimSpace(*f["id"]), name, strings.TrimSpace(*f["engine"]))
	return decodeRaw(raw), err
}

func cmdAPIKeyList(ctx context.Context, c *gosdk.Client, _ loadedConfig, _ []string, _ io.Reader) (any, error) {
	raw, err := c.ListAPIKeys(ctx)
	return decodeRaw(raw), err
}

func cmdAPIKeyCreate(ctx context.Context, c *gosdk.Client, cfg loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "permissions")
	if err != nil {
		return nil, err
	}
	var perms []string
	if p := strings.TrimSpace(*f["permissions"]); p != "" {
		if err := json.Unmarshal([]byte(p), &perms); err != nil {
			perms = strings.Split(p, ",")
		}
	}
	key, err := c.CreateAPIKey(ctx, perms)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": key.ID, "permissions": key.Permissions}
	if cfg.Agent {
		out["secret_withheld"] = true
	} else {
		out["secret"] = key.Secret
	}
	return out, nil
}

func cmdSettingsGet(ctx context.Context, c *gosdk.Client, _ loadedConfig, _ []string, _ io.Reader) (any, error) {
	raw, err := c.GetSettings(ctx)
	return decodeRaw(raw), err
}

func cmdSettingsSet(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	rawJSON, err := one(args, "json")
	if err != nil {
		return nil, err
	}
	raw, err := c.PutSettings(ctx, json.RawMessage(rawJSON))
	return decodeRaw(raw), err
}

func cmdQuotaGet(ctx context.Context, c *gosdk.Client, _ loadedConfig, _ []string, _ io.Reader) (any, error) {
	raw, err := c.GetQuota(ctx)
	return decodeRaw(raw), err
}

func cmdAuditList(ctx context.Context, c *gosdk.Client, _ loadedConfig, args []string, _ io.Reader) (any, error) {
	f, _, err := mustFlags(args, "limit")
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(*f["limit"])
	raw, err := c.ListAudit(ctx, limit)
	return decodeRaw(raw), err
}
