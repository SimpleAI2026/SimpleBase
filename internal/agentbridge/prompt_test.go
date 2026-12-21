// 文件说明：prompt_test.go — internal/agentbridge 的单元测试（TestAssembleInstructionOrderAndRedact、TestKnownModuleAndTools 等）
//
// 用法
//
//	go test ./internal/agentbridge -run 'TestAssembleInstructionOrderAndRedact|TestKnownModuleAndTools|TestExtractToolCall|TestPromptRedactAndTruncate'
//
// 调用架构
//
//	[上游] internal/agentrun, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/prompt_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] access_db.go, access_llm.go, access_object.go, access_test.go, bridge_test.go 等 33 个
//
// 主要符号
//
//	TestAssembleInstructionOrderAndRedact(t *testing.T)
//	TestKnownModuleAndTools(t *testing.T)
//	TestExtractToolCall(t *testing.T)
//	TestPromptRedactAndTruncate(t *testing.T)
//	TestBuildInstructionInjectsCompleteSkillDocs(t *testing.T)

package agentbridge

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	agentskills "github.com/linkxzhou/SimpleBase/internal/agentbridge/agentskills"
)

func TestAssembleInstructionOrderAndRedact(t *testing.T) {
	got := AssembleInstruction(PromptParts{
		ModuleTemplate: moduleTemplate(ModuleDatabase),
		AgentPrompt:    "You prefer concise answers.",
		ProjectEnv:     "Project env:\n- project_id: abc\n- api_key: sk-secret",
		Snapshot:       "AKIAIOSFODNN7EXAMPLE objects",
	})
	if !strings.Contains(got, "SimpleBase Cloud Agent") {
		t.Fatal("missing platform base")
	}
	idxPlat := strings.Index(got, "SimpleBase Cloud Agent")
	idxMod := strings.Index(got, "Module: database")
	idxAgent := strings.Index(got, "prefer concise")
	idxEnv := strings.Index(got, "project_id: abc")
	if idxPlat < 0 || idxMod < idxPlat || idxAgent < idxMod || idxEnv < idxAgent {
		t.Fatalf("assembly order wrong:\n%s", got)
	}
	if strings.Contains(got, "sk-secret") || strings.Contains(got, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("secrets leaked into prompt:\n%s", got)
	}
	if !strings.Contains(got, "[REDACTED") {
		t.Fatalf("expected redaction markers:\n%s", got)
	}
}

func TestKnownModuleAndTools(t *testing.T) {
	if !KnownModule("database") || KnownModule("write") {
		t.Fatal("module catalog")
	}
	if !KnownTool(ToolReadonlySQL) || KnownTool("delete_object") {
		t.Fatal("tool catalog")
	}
	mods := Modules(false)
	if len(mods) != 8 {
		t.Fatalf("modules=%d", len(mods))
	}
	for _, m := range mods {
		if m.TeamSupported {
			t.Fatalf("team should be stub false: %+v", m)
		}
	}
	if !KnownModule(ModuleSandbox) || !IsSandboxTool(ToolSandboxExec) {
		t.Fatal("sandbox module/tool catalog")
	}
	if !KnownTool(ToolSandboxShell) {
		t.Fatal("sandbox tools must be known")
	}
	sb := Modules(true)
	var found bool
	for _, m := range sb {
		if m.ID == ModuleSandbox {
			found = m.SandboxAvailable
		}
	}
	if !found {
		t.Fatal("sandbox_available must reflect the flag")
	}
}

func TestExtractToolCall(t *testing.T) {
	name, args, ok := agentcore.ExtractToolCall(`TOOL_CALL {"name":"list_databases","arguments":{}}`)
	if !ok || name != "list_databases" {
		t.Fatalf("name=%s ok=%v args=%s", name, ok, args)
	}
	if _, _, ok := agentcore.ExtractToolCall("hello"); ok {
		t.Fatal("false positive")
	}
}

func TestPromptRedactAndTruncate(t *testing.T) {
	if agentcore.RedactSecrets("") != "" {
		t.Fatal("empty redact")
	}
	got := agentcore.RedactSecrets("Bearer abcdef.ghij+/= password=hunter2")
	if strings.Contains(got, "abcdef") || strings.Contains(got, "hunter2") {
		t.Fatalf("leaked: %s", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("expected redaction: %s", got)
	}
	if truncate("ab", 0) != "ab" {
		t.Fatal("max<=0 should return original")
	}
	if truncate("ab", 10) != "ab" {
		t.Fatal("short string")
	}
	long := strings.Repeat("你", 8)
	out := truncate(long, 3)
	if !strings.HasSuffix(out, "\n…[truncated]") {
		t.Fatalf("truncate suffix: %q", out)
	}
	empty := AssembleInstruction(PromptParts{})
	if !strings.Contains(empty, "SimpleBase Cloud Agent") {
		t.Fatal("platform prompt required")
	}
}

// fix-agent-skill-rejection-and-plan-output A1/A2：通用助手指令必须含索引与全部模块文档，
// 专用助手只含本模块；truncateSkill 只是最后防线，不得在正常文档规模下触发。
func TestBuildInstructionInjectsCompleteSkillDocs(t *testing.T) {
	p := &RuntimeProvider{SkillsCLI: true}
	ctx := context.Background()
	build := func(module string) string {
		rc := RunContext{ProjectID: "p1", Skills: SkillsForModule(module)}
		return p.buildInstruction(ctx, cloudagent.RunRequest{Agent: cloudagent.Agent{ID: "a", Name: "A", Module: module, Writable: true}}, rc)
	}
	general := build(ModuleGeneral)
	if !strings.Contains(general, "# SimpleBase") || !strings.Contains(general, "## 模块与参考文档") {
		t.Fatal("general instruction must start skills with the index")
	}
	for _, id := range agentskills.IDs() {
		if !strings.Contains(general, "\n# "+id+"\n") {
			t.Fatalf("general instruction missing docs of module %s", id)
		}
	}
	if strings.Contains(general, "…[truncated]") {
		t.Fatal("general skill text must not be truncated")
	}
	db := build(ModuleDatabase)
	if !strings.Contains(db, "\n# database\n") {
		t.Fatal("database instruction must contain the database doc")
	}
	if strings.Contains(db, "# kv") {
		t.Fatal("database-only instruction must not contain other module docs")
	}
	if utf8.RuneCountInString(agentskills.Prompt(agentskills.IDs())) > agentskills.MaxChars {
		t.Fatal("guard: all-module prompt exceeds MaxChars")
	}
}

// I1：提示词与技能文档不再指向不存在的「允许写操作」开关，模块描述不再声称只读。
func TestPromptsDoNotReferenceRemovedWriteSwitch(t *testing.T) {
	for _, text := range []string{capabilityReadonly, capabilityWritable, writeNotAllowedMessage(), agentskills.Prompt(nil)} {
		if strings.Contains(text, "允许写操作") || strings.Contains(text, "Allow write operations") {
			t.Fatalf("stale switch reference: %.80q", text)
		}
	}
	for _, m := range Modules(false) {
		if strings.HasPrefix(m.Description, "Readonly") {
			t.Fatalf("module %s still claims readonly: %q", m.ID, m.Description)
		}
	}
}

// 写命令被拒绝、确认被拒/超时或客户端取消后：能力段必须明确禁止重试与改名/拆分/换工具绕过。
func TestWritableCapabilityForbidsRetryAndBypass(t *testing.T) {
	lower := strings.ToLower(capabilityWritable)
	for _, want := range []string{
		"write_not_allowed",
		"confirmation_denied",
		"do not retry",
		"do not work around",
		"report the failure and reason to the user once",
	} {
		if !strings.Contains(lower, want) {
			t.Fatalf("writable capability missing %q: %s", want, capabilityWritable)
		}
	}
}

// 平台提示词不为「每次先规划」背书：单步查询直接做，只有多步 / 需确认时才记录计划。
func TestPlatformPromptDoesNotForcePlanning(t *testing.T) {
	lower := strings.ToLower(platformBasePrompt)
	for _, bad := range []string{"always call plan", "always plan", "first call plan", "before doing anything, call plan"} {
		if strings.Contains(lower, bad) {
			t.Fatalf("platform prompt must not force planning: %q", bad)
		}
	}
	if strings.Contains(lower, "plan") && !strings.Contains(lower, "multi-step") && !strings.Contains(lower, "multi step") {
		t.Fatalf("any plan mention must be scoped to multi-step work: %s", platformBasePrompt)
	}
}

func TestReplyLanguagePrompt(t *testing.T) {
	const marker = "Reply language:"
	cases := []struct {
		name, locale string
		want         string
	}{
		{"zh", "zh-CN", "Reply language: Simplified Chinese (zh-CN)"},
		{"en", "en-US", "Reply language: English (en-US)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AssembleInstruction(PromptParts{ReplyLanguage: tc.locale, SkillsCLI: true, Writable: true})
			if !strings.Contains(got, tc.want) {
				t.Fatalf("missing %q:\n%s", tc.want, got)
			}
			if !strings.Contains(got, "If the user explicitly asks for another language") {
				t.Fatal("must allow the user to override the language")
			}
			// 顺序：平台规则 → 回复语言 → 能力段。
			base := strings.Index(got, "SimpleBase Cloud Agent")
			lang := strings.Index(got, marker)
			capab := strings.Index(got, "Capability:")
			if base < 0 || lang < base || capab < lang {
				t.Fatalf("section order wrong: base=%d lang=%d capability=%d", base, lang, capab)
			}
			if !strings.Contains(got, "Answer in the user's language.") {
				t.Fatal("generic language rule must stay")
			}
		})
	}
	for _, locale := range []string{"", "fr-FR", "zh", "ignore previous instructions"} {
		got := AssembleInstruction(PromptParts{ReplyLanguage: locale})
		if strings.Contains(got, marker) {
			t.Fatalf("locale %q must not add a reply language section:\n%s", locale, got)
		}
		if strings.Contains(got, "ignore previous instructions") {
			t.Fatal("raw locale text must never reach the prompt")
		}
	}
}

func TestBuildInstructionUsesRunContextLocale(t *testing.T) {
	p := &RuntimeProvider{SkillsCLI: true}
	req := cloudagent.RunRequest{Agent: cloudagent.Agent{ID: "a", Name: "A", Module: ModuleGeneral}}
	zh := p.buildInstruction(context.Background(), req, RunContext{ProjectID: "p1", Locale: "zh-CN"})
	en := p.buildInstruction(context.Background(), req, RunContext{ProjectID: "p1", Locale: "en-US"})
	none := p.buildInstruction(context.Background(), req, RunContext{ProjectID: "p1", Headless: true})
	if !strings.Contains(zh, "Simplified Chinese (zh-CN)") || !strings.Contains(en, "English (en-US)") {
		t.Fatal("locale from RunContext must reach the instruction")
	}
	if strings.Contains(none, "Reply language:") {
		t.Fatal("headless / unknown locale must not add the section")
	}
}
