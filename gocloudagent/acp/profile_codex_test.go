// 文件说明：profile_codex_test.go — Codex Profile：命令/配置渲染与转义、目录与文件权限、错误分类、工具视图与 shell 解包
//
// 用法
//
//	GOWORK=off go test ./acp -run 'TestCodex|TestRenderCodex|TestToolView|TestCodexClassify|TestToolOutput|TestUnwrapShell'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/profile_codex_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 profile_codex.go

package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexProfileCommandDefaultsAndConfig(t *testing.T) {
	p := NewCodexProfile(CodexConfig{})
	if p.Name() != "codex-acp" {
		t.Fatalf("Name = %q", p.Name())
	}
	cmd, args := p.Command("/work")
	if cmd != "codex-acp" || len(args) != 0 {
		t.Fatalf("Command = %q %v", cmd, args)
	}
	custom := NewCodexProfile(CodexConfig{Command: "/opt/codex-acp"})
	if cmd, _ := custom.Command("/work"); cmd != "/opt/codex-acp" {
		t.Fatalf("custom Command = %q", cmd)
	}
	caps := p.ClientCapabilities()
	if _, ok := caps["subagents"]; !ok {
		t.Fatalf("ClientCapabilities = %v, want subagents", caps)
	}
	servers := []MCPServer{{Type: "http", Name: "sb", URL: "http://x/mcp"}}
	sp := NewCodexProfile(CodexConfig{MCPServers: servers}).SessionParams("/work")
	if sp.CWD != "/work" || len(sp.MCPServers) != 1 || sp.MCPServers[0].Name != "sb" {
		t.Fatalf("SessionParams = %+v", sp)
	}
}

func TestCodexProfilePrepareLayoutAndPermissions(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(t.TempDir(), "codex_home")
	tmp := filepath.Join(t.TempDir(), "tmp")
	p := NewCodexProfile(CodexConfig{
		Model: "m", BaseURL: "https://x/v1", Instructions: "i",
		CodexHome: home, TmpDir: tmp, ExtraEnv: []string{"EXTRA=1"},
	})
	env, err := p.Prepare(work)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	joined := strings.Join(env, "\n")
	for _, want := range []string{"CODEX_HOME=" + home, "HOME=" + work, "TMPDIR=" + tmp, "EXTRA=1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("env = %v, want %s", env, want)
		}
	}
	for _, dir := range []string{home, tmp} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("%s mode = %o, want 700", dir, info.Mode().Perm())
		}
	}
	cfgPath := filepath.Join(home, "config.toml")
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}
	// 显式 CodexHome/TmpDir 时不在工作区下建 .codex/tmp。
	if _, err := os.Stat(filepath.Join(work, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("work/.codex should not exist when CodexHome is set: %v", err)
	}
}

func TestCodexProfilePrepareDefaultLayout(t *testing.T) {
	work := t.TempDir()
	p := NewCodexProfile(CodexConfig{BaseURL: "https://x/v1"})
	env, err := p.Prepare(work)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "CODEX_HOME="+filepath.Join(work, ".codex")) ||
		!strings.Contains(joined, "TMPDIR="+filepath.Join(work, "tmp")) {
		t.Fatalf("default layout env = %v", env)
	}
	if _, err := os.Stat(filepath.Join(work, ".codex", "config.toml")); err != nil {
		t.Fatalf("default config missing: %v", err)
	}
}

func TestCodexProfilePrepareWriteFailure(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(filepath.Join(home, "config.toml"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := NewCodexProfile(CodexConfig{BaseURL: "https://x/v1", CodexHome: home, TmpDir: filepath.Join(work, "tmp")})
	if _, err := p.Prepare(work); err == nil || !strings.Contains(err.Error(), "write codex config.toml") {
		t.Fatalf("Prepare failure = %v, want config write error", err)
	}
}

func TestRenderCodexConfigContentAndEscaping(t *testing.T) {
	out := renderCodexConfig(CodexConfig{
		Model:          "gpt-test",
		BaseURL:        "https://api.example.com/v1/",
		EnvKey:         "OPENAI_API_KEY",
		Instructions:   "say \"hi\"\nline2",
		SandboxMode:    "read-only",
		ApprovalPolicy: "never",
		WorkRoot:       `/tmp/work "quoted"`,
		MCPServers: []MCPServer{
			{
				Type: "http", Name: "simplebase", URL: "http://127.0.0.1/mcp",
				Headers: []HTTPHeader{
					{Name: "Authorization", Value: "Bearer tok\"en"},
					{Name: "X-Weird.Key", Value: "v"},
				},
			},
			{Type: "http", Name: "my server", URL: "http://127.0.0.1/other"},
		},
	})
	for _, want := range []string{
		`model_provider = "simplebase"`,
		`model = "gpt-test"`,
		`sandbox_mode = "read-only"`,
		`approval_policy = "never"`,
		`check_for_update_on_startup = false`,
		`web_search = "disabled"`,
		`developer_instructions = "say \"hi\"\nline2"`,
		`base_url = "https://api.example.com/v1"`,
		`env_key = "OPENAI_API_KEY"`,
		`wire_api = "responses"`,
		`[projects."/tmp/work \"quoted\""]`,
		`trust_level = "trusted"`,
		`[mcp_servers.simplebase]`,
		`[mcp_servers.simplebase.headers]`,
		`Authorization = "Bearer tok\"en"`,
		`"X-Weird.Key" = "v"`,
		`[mcp_servers."my server"]`,
		`url = "http://127.0.0.1/other"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\nmodel =") && strings.Index(out, "[model_providers.simplebase]") < strings.Index(out, "model =") {
		t.Fatalf("model must be a top-level key before tables:\n%s", out)
	}
	if strings.Contains(out, "Bearer tok\"en\"\n") {
		t.Fatal("header value was not TOML-escaped")
	}
	// 没配置 MCP 时不应出现 mcp 表。
	if noMCP := renderCodexConfig(CodexConfig{BaseURL: "https://x/v1"}); strings.Contains(noMCP, "[mcp_servers") {
		t.Fatalf("unexpected mcp table:\n%s", noMCP)
	}
}

func codexErrorMessage(t *testing.T, info any) AdapterMessage {
	t.Helper()
	params, err := json.Marshal(map[string]any{
		"sessionId": "sess-1",
		"update": map[string]any{
			"sessionUpdate": "session_info_update",
			"_meta": map[string]any{"codex": map[string]any{"error": map[string]any{
				"message":        "adapter said no",
				"codexErrorInfo": info,
			}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return AdapterMessage{Method: MethodSessionUpdate, Params: params}
}

func TestCodexProfileClassifyErrorTable(t *testing.T) {
	p := NewCodexProfile(CodexConfig{})
	for _, tc := range []struct {
		name    string
		msgs    []AdapterMessage
		code    string
		message string
	}{
		{"no messages", nil, "", ""},
		{"401 status", []AdapterMessage{codexErrorMessage(t, map[string]any{"unauthorized": map[string]any{"httpStatusCode": 401}})}, "llm_unauthorized", "凭据"},
		{"401 class string", []AdapterMessage{codexErrorMessage(t, "unauthorized")}, "llm_unauthorized", "凭据"},
		{"404 status", []AdapterMessage{codexErrorMessage(t, map[string]any{"notFound": map[string]any{"httpStatusCode": 404}})}, "llm_provider_incompatible", "gateway"},
		{"500 ignored", []AdapterMessage{codexErrorMessage(t, map[string]any{"serverError": map[string]any{"httpStatusCode": 500}})}, "", ""},
		{"non session update ignored", []AdapterMessage{{Method: "session/info", Params: []byte(`{}`)}}, "", ""},
		{"malformed ignored", []AdapterMessage{{Method: MethodSessionUpdate, Params: []byte(`{`)}}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := p.ClassifyError(TurnEnd{Messages: tc.msgs})
			if v.Code != tc.code {
				t.Fatalf("code = %q, want %q", v.Code, tc.code)
			}
			if tc.message != "" && !strings.Contains(v.Message, tc.message) {
				t.Fatalf("message = %q, want contains %q", v.Message, tc.message)
			}
			if v.Complete {
				t.Fatal("ClassifyError must not mark complete")
			}
		})
	}
}

func TestCodexProfileToolView(t *testing.T) {
	p := NewCodexProfile(CodexConfig{})
	t.Run("command execution exit code", func(t *testing.T) {
		u := ToolCallUpdate{
			ToolCallID: "c1", Title: "shell", Kind: "execute", Status: StatusCompleted,
			RawInput:  json.RawMessage(`{"command":"/bin/bash -lc 'echo hi'","cwd":"/work"}`),
			RawOutput: json.RawMessage(`"out\n"`),
			Meta:      map[string]any{"terminal_exit": map[string]any{"exit_code": float64(3)}},
		}
		c := &ToolCall{Kind: "execute", Input: rawValue(u.RawInput)}
		view := p.ToolView(c, u)
		if view.Name != "commandExecution" || !view.IsError {
			t.Fatalf("view = %+v", view)
		}
		if !strings.Contains(view.Output, "Exit code 3") || !strings.Contains(view.Output, "out") {
			t.Fatalf("output = %q", view.Output)
		}
		input, _ := view.Input.(map[string]string)
		if input["command"] != "echo hi" || input["cwd"] != "/work" {
			t.Fatalf("input = %+v", view.Input)
		}
	})
	t.Run("terminal output delta", func(t *testing.T) {
		c := &ToolCall{Kind: "execute"}
		u := ToolCallUpdate{
			Kind: "execute", Status: StatusInProgress,
			RawInput: json.RawMessage(`{"command":"cat","cwd":"/w"}`),
			Meta:     map[string]any{"terminal_output_delta": map[string]any{"data": "chunk"}},
		}
		p.ToolView(c, u)
		if c.Output != "chunk" {
			t.Fatalf("streamed output = %q", c.Output)
		}
		u2 := ToolCallUpdate{Kind: "execute", Status: StatusCompleted, Meta: map[string]any{"terminal_output_delta": map[string]any{"data": "2"}}}
		view := p.ToolView(c, u2)
		if !strings.HasPrefix(view.Output, "chunk") || view.IsError {
			t.Fatalf("view = %+v c.Output=%q", view, c.Output)
		}
	})
	t.Run("mcp tool call", func(t *testing.T) {
		c := &ToolCall{Input: map[string]any{"server": "sb", "tool": "query", "arguments": map[string]any{"q": "x"}}}
		u := ToolCallUpdate{RawOutput: json.RawMessage(`{"result":{"content":[{"type":"text","text":"ok"}]}}`)}
		view := p.ToolView(c, u)
		if view.Name != "mcp__sb__query" || view.Output != "ok" || view.IsError {
			t.Fatalf("view = %+v", view)
		}
		uErr := ToolCallUpdate{RawOutput: json.RawMessage(`{"error":{"message":"boom"}}`)}
		view = p.ToolView(c, uErr)
		if !view.IsError || view.Output != "boom" {
			t.Fatalf("error view = %+v", view)
		}
	})
	t.Run("subagent tool call", func(t *testing.T) {
		u := ToolCallUpdate{
			Title:     "collab",
			RawInput:  json.RawMessage(`{"prompt":"go","receiverThreadIds":["t1","t2"]}`),
			RawOutput: json.RawMessage(`{"agentsStates":{"t2":{"message":"b"},"t1":{"message":"a"}}}`),
		}
		c := &ToolCall{Title: "collab", Input: rawValue(u.RawInput)}
		view := p.ToolView(c, u)
		if view.Name != "collab" || !strings.Contains(view.Output, "a") || !strings.Contains(view.Output, "b") {
			t.Fatalf("view = %+v", view)
		}
		if strings.Index(view.Output, "a") > strings.Index(view.Output, "b") {
			t.Fatalf("agentsStates should be sorted by thread id: %q", view.Output)
		}
	})
	t.Run("file change and diffs", func(t *testing.T) {
		c := &ToolCall{Kind: "edit"}
		u := ToolCallUpdate{
			Kind: "edit", Status: StatusCompleted,
			Content: []ToolContent{
				{Type: "diff", Path: "a.go", Meta: map[string]any{"kind": "modify"}},
				{Type: "diff", Path: "a.go", Meta: map[string]any{"kind": "modify"}},
				{Type: "diff", Path: "b.go"},
			},
		}
		view := p.ToolView(c, u)
		if view.Name != "fileChange" || len(view.Diffs) != 2 || view.Diffs[0].Kind != "modify" {
			t.Fatalf("view = %+v", view)
		}
	})
	t.Run("default tool view", func(t *testing.T) {
		c := &ToolCall{Title: "generic"}
		u := ToolCallUpdate{
			Content:   []ToolContent{{Type: "content", Text: "ok"}},
			RawOutput: json.RawMessage(`"ignored"`),
		}
		view := p.ToolView(c, u)
		if view.Name != "generic" || view.Output != "ok" || view.IsError {
			t.Fatalf("view = %+v", view)
		}
	})
}

func TestToolOutputHelpers(t *testing.T) {
	if out := toolOutput([]ToolContent{{Type: "content", Text: "a"}, {Type: "content", Text: "b"}}, nil); out != "a\nb" {
		t.Fatalf("content join = %q", out)
	}
	if out := toolOutput(nil, "raw"); out != "raw" {
		t.Fatalf("raw string = %q", out)
	}
	if out := toolOutput(nil, []any{map[string]any{"text": "x"}, map[string]any{"text": "y"}}); out != "x\ny" {
		t.Fatalf("raw array = %q", out)
	}
	if out := toolOutput(nil, map[string]any{"k": "v"}); !strings.Contains(out, `"k":"v"`) {
		t.Fatalf("raw json = %q", out)
	}
	if got := toolResultText(json.RawMessage(`"plain"`)); got != "plain" {
		t.Fatalf("toolResultText string = %q", got)
	}
	if got := toolResultText(json.RawMessage(`[{"type":"text","text":"ok"},{"type":"image"}]`)); got != "ok\n[image]" {
		t.Fatalf("toolResultText blocks = %q", got)
	}
	if got := toolResultText(json.RawMessage(`{bad`)); got != `{bad` {
		t.Fatalf("toolResultText raw = %q", got)
	}
	if got := toolResultText(nil); got != "" {
		t.Fatalf("toolResultText nil = %q", got)
	}
}

func TestUnwrapShellAndCodexErrorClass(t *testing.T) {
	if got := unwrapShell(`/bin/bash -lc 'echo hi'`); got != "echo hi" {
		t.Fatalf("unwrapShell = %q", got)
	}
	if got := unwrapShell(`/bin/zsh -lc 'echo '\''hi'\'''`); got != "echo 'hi'" {
		t.Fatalf("unwrapShell quote = %q", got)
	}
	if got := unwrapShell("echo hi"); got != "echo hi" {
		t.Fatalf("unwrapShell plain = %q", got)
	}
	if class, status := codexErrorClass(json.RawMessage(`"unauthorized"`)); class != "unauthorized" || status != nil {
		t.Fatalf("class string = %q %v", class, status)
	}
	if class, status := codexErrorClass(json.RawMessage(`{"badRequest":{"httpStatusCode":404}}`)); class != "badRequest" || status == nil || *status != 404 {
		t.Fatalf("class object = %q %v", class, status)
	}
	if class, status := codexErrorClass(json.RawMessage(`123`)); class != "" || status != nil {
		t.Fatalf("class invalid = %q %v", class, status)
	}
}

func TestCodexProfileIsQuestionAndName(t *testing.T) {
	p := NewCodexProfile(CodexConfig{Command: "/usr/local/bin/codex"})
	if p.Name() != "codex" {
		t.Fatalf("Name = %q, want codex", p.Name())
	}
	for _, title := range []string{"ask_user", "AskUserQuestion", "request_user_input", "mcp__simplebase__ask_user"} {
		if !p.IsQuestion(ToolCallUpdate{Title: title}) {
			t.Fatalf("IsQuestion(%q) = false, want true", title)
		}
	}
	if !p.IsQuestion(ToolCallUpdate{RawInput: json.RawMessage(`{"tool":"askuser"}`)}) {
		t.Fatal("IsQuestion(rawInput.tool=askuser) = false, want true")
	}
	if p.IsQuestion(ToolCallUpdate{Title: "write file"}) {
		t.Fatal("IsQuestion(write file) = true, want false")
	}
}

// TestCodexSplitNotice 覆盖 NoticeClassifier：只认开头的完整 codex 模型元数据告警，
// 其余一律原样返回（宁可漏过滤，也不误删模型的真实输出）。
func TestCodexSplitNotice(t *testing.T) {
	nc, ok := NewCodexProfile(CodexConfig{}).(NoticeClassifier)
	if !ok {
		t.Fatal("codex profile must implement NoticeClassifier")
	}
	const warn = "Model metadata for `deepseek-flash` not found. Defaulting to fallback metadata; this can degrade performance and cause issues."
	for _, tc := range []struct {
		name       string
		text       string
		wantNotice string
		wantRest   string
	}{
		{"告警单独成块", warn, warn, ""},
		{"告警与正文同块", warn + "OK", warn, "OK"},
		{"告警后换行再接正文", warn + "\nOK", warn, "\nOK"},
		{"前导空白", "  " + warn, warn, ""},
		{"模型名无反引号", "Model metadata for gpt-5.3-codex not found. Defaulting to fallback metadata.", "Model metadata for gpt-5.3-codex not found. Defaulting to fallback metadata.", ""},
		{"普通正文", "OK", "", "OK"},
		{"空串", "", "", ""},
		{"相似字样但在正文中段", "说明：" + warn, "", "说明：" + warn},
		{"缺少收尾句号", "Model metadata for `x` not found. Defaulting to fallback metadata", "", "Model metadata for `x` not found. Defaulting to fallback metadata"},
		{"模型名超长", "Model metadata for `" + strings.Repeat("a", 200) + "` not found. Defaulting to fallback metadata.", "", "Model metadata for `" + strings.Repeat("a", 200) + "` not found. Defaulting to fallback metadata."},
		{"措辞不同的告警不命中", "Model metadata for `x` is outdated.", "", "Model metadata for `x` is outdated."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notice, rest := nc.SplitNotice(tc.text)
			if notice != tc.wantNotice || rest != tc.wantRest {
				t.Fatalf("SplitNotice(%q) = (%q, %q), want (%q, %q)", tc.text, notice, rest, tc.wantNotice, tc.wantRest)
			}
		})
	}
}
