package gosdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

type contractCase struct {
	ID     string             `json:"id"`
	Method string             `json:"method"`
	Path   string             `json:"path"`
	Query  map[string]*string `json:"query"`
	Body   json.RawMessage    `json:"body"`
	Call   struct {
		Go string `json:"go"`
		JS string `json:"js"`
	} `json:"call"`
	Response struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	} `json:"response"`
}

var goInvocations = map[string]func(context.Context, *Client) error{
	"databases.list": func(ctx context.Context, c *Client) error {
		_, err := c.ListDatabases(ctx, 25, "next cursor")
		return err
	},
	"databases.get": func(ctx context.Context, c *Client) error { _, err := c.GetDatabase(ctx, "db/one"); return err },
	"sql.query": func(ctx context.Context, c *Client) error {
		_, err := c.Query(ctx, "SELECT ?", []any{1}, 10)
		return err
	},
	"sql.execute": func(ctx context.Context, c *Client) error {
		_, err := c.Execute(ctx, "UPDATE t SET a = ?", []any{1})
		return err
	},
	"sql.batch": func(ctx context.Context, c *Client) error {
		_, err := c.Batch(ctx, []SQLStatement{{SQL: "SELECT 1"}}, false)
		return err
	},
	"documents.list": func(ctx context.Context, c *Client) error {
		_, err := c.ListDocumentsWithOptions(ctx, "tasks", DocumentQuery{Limit: 20, Count: true})
		return err
	},
	"documents.get": func(ctx context.Context, c *Client) error {
		_, err := c.GetDocument(ctx, "tasks", "doc/one")
		return err
	},
	"documents.insert": func(ctx context.Context, c *Client) error {
		_, err := c.InsertDocument(ctx, "tasks", Document{"title": "hello"})
		return err
	},
	"documents.delete":  func(ctx context.Context, c *Client) error { return c.DeleteDocument(ctx, "tasks", "doc/one") },
	"storage.list":      func(ctx context.Context, c *Client) error { _, err := c.ListObjects(ctx, "docs/", true); return err },
	"storage.presign":   func(ctx context.Context, c *Client) error { _, err := c.PresignObject(ctx, "docs/a.txt"); return err },
	"migrations.status": func(ctx context.Context, c *Client) error { _, err := c.MigrationStatus(ctx); return err },
	"kv.exec":           func(ctx context.Context, c *Client) error { _, err := c.KVExec(ctx, []string{"GET", "k"}); return err },
	"functions.list":    func(ctx context.Context, c *Client) error { _, err := c.ListFunctions(ctx); return err },
	"functions.get":     func(ctx context.Context, c *Client) error { _, err := c.GetFunction(ctx, "hello"); return err },
	"functions.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateFunctionWith(ctx, "hello", "package main", "demo", false)
		return err
	},
	"functions.update": func(ctx context.Context, c *Client) error {
		_, err := c.UpdateFunction(ctx, "hello", "updated")
		return err
	},
	"functions.remove":        func(ctx context.Context, c *Client) error { return c.DeleteFunction(ctx, "hello") },
	"functions.versions.list": func(ctx context.Context, c *Client) error { _, err := c.ListFunctionVersions(ctx, "hello"); return err },
	"functions.versions.get": func(ctx context.Context, c *Client) error {
		_, err := c.GetFunctionVersion(ctx, "hello", "2")
		return err
	},
	"functions.versions.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateFunctionVersion(ctx, "hello", "package main", "next", false)
		return err
	},
	"functions.versions.activate": func(ctx context.Context, c *Client) error {
		_, err := c.ActivateFunctionVersion(ctx, "hello", "2")
		return err
	},
	"functions.test": func(ctx context.Context, c *Client) error {
		_, err := c.TestFunction(ctx, "hello", "2", "Handler", json.RawMessage(`{"x":1}`))
		return err
	},
	"functions.invoke": func(ctx context.Context, c *Client) error {
		_, err := c.InvokeFunction(ctx, "hello", "Handler", json.RawMessage(`{"x":1}`))
		return err
	},
	"cronJobs.list": func(ctx context.Context, c *Client) error { _, err := c.ListCronJobs(ctx); return err },
	"cronJobs.get":  func(ctx context.Context, c *Client) error { _, err := c.GetCronJob(ctx, "job-1"); return err },
	"cronJobs.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateCronJob(ctx, CronJobInput{Name: "nightly", ScheduleKind: "interval", IntervalSeconds: 60})
		return err
	},
	"cronJobs.update": func(ctx context.Context, c *Client) error {
		_, err := c.UpdateCronJob(ctx, "job-1", CronJobInput{Description: "updated"})
		return err
	},
	"cronJobs.remove":  func(ctx context.Context, c *Client) error { return c.DeleteCronJob(ctx, "job-1") },
	"cronJobs.runs":    func(ctx context.Context, c *Client) error { _, err := c.ListCronRuns(ctx, "job-1"); return err },
	"cronJobs.trigger": func(ctx context.Context, c *Client) error { _, err := c.TriggerCronJob(ctx, "job-1"); return err },
	"triggers.list":    func(ctx context.Context, c *Client) error { _, err := c.ListFunctionTriggers(ctx); return err },
	"triggers.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateFunctionTrigger(ctx, FunctionTrigger{Kind: "http", Target: "hook", Events: []string{"invoke"}, FuncFile: "hello", FuncExport: "Handler", Enabled: true})
		return err
	},
	"triggers.update": func(ctx context.Context, c *Client) error {
		_, err := c.UpdateFunctionTrigger(ctx, "tr-1", map[string]any{"enabled": false})
		return err
	},
	"triggers.remove": func(ctx context.Context, c *Client) error { return c.DeleteFunctionTrigger(ctx, "tr-1") },
	"triggers.invoke": func(ctx context.Context, c *Client) error {
		return c.InvokeFunctionTrigger(ctx, "tr-1", map[string]any{"source": "test"})
	},
	"logs.search": func(ctx context.Context, c *Client) error {
		from := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
		_, err := c.SearchLogsWindow(ctx, "error", "timeout", 50, from, from.Add(time.Hour))
		return err
	},
	"logs.stats": func(ctx context.Context, c *Client) error {
		from := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
		_, err := c.LogStats(ctx, "level", from, from.Add(time.Hour))
		return err
	},
	"logs.retention.get": func(ctx context.Context, c *Client) error { _, err := c.GetLogRetention(ctx); return err },
	"logs.retention.set": func(ctx context.Context, c *Client) error { _, err := c.SetLogRetention(ctx, 30); return err },
	"backups.list":       func(ctx context.Context, c *Client) error { _, err := c.ListBackups(ctx); return err },
	"backups.create":     func(ctx context.Context, c *Client) error { _, err := c.CreateBackup(ctx); return err },
	"backups.remove":     func(ctx context.Context, c *Client) error { return c.DeleteBackup(ctx, "backup-1") },
	"backups.restore":    func(ctx context.Context, c *Client) error { return c.RestoreBackup(ctx, "backup-1") },
	"migrations.plan":    func(ctx context.Context, c *Client) error { _, err := c.MigrationPlan(ctx); return err },
	"projects.list":      func(ctx context.Context, c *Client) error { _, err := c.ListProjects(ctx); return err },
	"projects.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateProjectWithID(ctx, "prj00001", "demo", "sqlite")
		return err
	},
	"apiKeys.list": func(ctx context.Context, c *Client) error { _, err := c.ListAPIKeys(ctx); return err },
	"apiKeys.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateAPIKey(ctx, []string{"database:read"})
		return err
	},
	"apiKeys.revoke": func(ctx context.Context, c *Client) error { return c.RevokeAPIKey(ctx, "key-1") },
	"users.list":     func(ctx context.Context, c *Client) error { _, err := c.ListUsers(ctx, 20, "next"); return err },
	"users.get":      func(ctx context.Context, c *Client) error { _, err := c.GetUser(ctx, "user-1"); return err },
	"users.create": func(ctx context.Context, c *Client) error {
		_, err := c.CreateUser(ctx, UserInput{Username: "ada", Password: "secret", Role: "user"})
		return err
	},
	"users.update": func(ctx context.Context, c *Client) error {
		_, err := c.UpdateUser(ctx, "user-1", UserInput{DisplayName: "Ada"})
		return err
	},
	"users.remove": func(ctx context.Context, c *Client) error { return c.DeleteUser(ctx, "user-1") },
	"settings.get": func(ctx context.Context, c *Client) error { _, err := c.GetSettings(ctx); return err },
	"settings.put": func(ctx context.Context, c *Client) error {
		_, err := c.PutSettings(ctx, json.RawMessage(`{"theme":"dark"}`))
		return err
	},
	"settings.quota": func(ctx context.Context, c *Client) error { _, err := c.GetQuota(ctx); return err },
	"settings.audit": func(ctx context.Context, c *Client) error { _, err := c.ListAudit(ctx, 20); return err },
}

func loadContract(t *testing.T) []contractCase {
	t.Helper()
	data, err := os.ReadFile("../testdata/sdk-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Version int            `json:"version"`
		Cases   []contractCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	if contract.Version != 1 {
		t.Fatalf("contract version = %d", contract.Version)
	}
	return contract.Cases
}

func TestContractInvocationRegistry(t *testing.T) {
	cases := loadContract(t)
	contractIDs := make([]string, 0, len(cases))
	for _, tc := range cases {
		contractIDs = append(contractIDs, tc.ID)
	}
	registeredIDs := make([]string, 0, len(goInvocations))
	for id := range goInvocations {
		registeredIDs = append(registeredIDs, id)
	}
	sort.Strings(contractIDs)
	sort.Strings(registeredIDs)
	if !reflect.DeepEqual(contractIDs, registeredIDs) {
		t.Fatalf("Go invocation registry differs from contract:\ncontract=%v\nregistered=%v", contractIDs, registeredIDs)
	}
}

func TestContract(t *testing.T) {
	for _, tc := range loadContract(t) {
		t.Run(tc.ID, func(t *testing.T) {
			invoke, ok := goInvocations[tc.ID]
			if !ok {
				t.Fatalf("no Go invocation registered for %s", tc.ID)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wantPath := strings.NewReplacer("{project}", url.PathEscape("project/one"), "{database}", url.PathEscape("db/one")).Replace(tc.Path)
				if r.Method != tc.Method {
					t.Errorf("method = %s, want %s", r.Method, tc.Method)
				}
				if r.URL.EscapedPath() != wantPath {
					t.Errorf("path = %s, want %s", r.URL.EscapedPath(), wantPath)
				}
				query := r.URL.Query()
				if len(query) != len(tc.Query) {
					t.Errorf("query = %v, want %v", query, tc.Query)
				}
				for key, want := range tc.Query {
					if want == nil {
						if query.Has(key) {
							t.Errorf("query %s must be absent: %v", key, query)
						}
					} else if query.Get(key) != *want {
						t.Errorf("query %s = %q, want %q", key, query.Get(key), *want)
					}
				}
				if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("Accept") != "application/json" {
					t.Errorf("missing authorization/accept headers")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				assertContractJSON(t, body, tc.Body, false)
				if len(tc.Body) > 0 && string(tc.Body) != "null" && r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.Response.Status)
				if len(tc.Response.Body) > 0 && string(tc.Response.Body) != "null" {
					_, _ = w.Write(tc.Response.Body)
				}
			}))
			defer srv.Close()
			client, err := NewClient(Options{URL: srv.URL, APIKey: "secret", ProjectID: "project/one", DatabaseID: "db/one"})
			if err != nil {
				t.Fatal(err)
			}
			if err := invoke(context.Background(), client); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestContractErrors(t *testing.T) {
	for _, tc := range loadContract(t) {
		t.Run(tc.ID, func(t *testing.T) {
			invoke := goInvocations[tc.ID]
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"bad request","request_id":"rid-contract"}}`)
			}))
			defer srv.Close()
			client, err := NewClient(Options{URL: srv.URL, APIKey: "secret", ProjectID: "project/one", DatabaseID: "db/one"})
			if err != nil {
				t.Fatal(err)
			}
			err = invoke(context.Background(), client)
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest || apiErr.Code != "invalid_request" || apiErr.RequestID != "rid-contract" {
				t.Fatalf("error = %#v", err)
			}
		})
	}
}

func assertContractJSON(t *testing.T, got []byte, want json.RawMessage, response bool) {
	t.Helper()
	if len(want) == 0 || string(want) == "null" {
		if len(strings.TrimSpace(string(got))) != 0 && !response {
			t.Errorf("body = %s, want empty", got)
		}
		return
	}
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Errorf("decode actual JSON: %v (%s)", err, got)
		return
	}
	if err := json.Unmarshal(want, &wantValue); err != nil {
		t.Fatal(fmt.Errorf("invalid contract JSON: %w", err))
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("JSON = %#v, want %#v", gotValue, wantValue)
	}
}
