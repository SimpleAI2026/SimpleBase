// 文件说明：redact_test.go — RedactSecrets 凭据脱敏与 Truncate 按字符截断
//
// 用法
//
//	GOWORK=off go test ./agentcore -run 'TestRedactSecrets|TestTruncate'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/agentcore/redact_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 redact.go

package agentcore

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	secrets := []string{
		`sk-test-0123456789abcdef`,
		`AKIAIOSFODNN7EXAMPLE`,
		`hunter2-password`,
		`Bearer abc.def-123`,
	}
	inputs := []string{
		`{"api_key":"` + secrets[0] + `"}`,
		`{"authorization":"Bearer ` + secrets[3] + `"}`,
		`aws_access_key_id=` + secrets[1],
		`password=` + secrets[2],
		`Authorization: Bearer ` + secrets[3],
		`token ` + secrets[0],
	}
	for _, in := range inputs {
		out := RedactSecrets(in)
		for _, secret := range secrets {
			if strings.Contains(out, secret) {
				t.Fatalf("RedactSecrets(%q) leaked %q: %q", in, secret, out)
			}
		}
	}
	if got := RedactSecrets(`"api_key":"a b c"`); got != `"api_key":"[REDACTED]"` {
		t.Fatalf("json shape = %q", got)
	}
	if got := RedactSecrets(`credential_ref=abc123`); !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("credential_ref = %q", got)
	}
	if got := RedactSecrets("plain text"); got != "plain text" {
		t.Fatalf("plain text changed: %q", got)
	}
	if got := RedactSecrets(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("hello", 10); got != "hello" {
		t.Fatalf("short = %q", got)
	}
	if got := Truncate("hello", 0); got != "hello" {
		t.Fatalf("zero max = %q", got)
	}
	if got := Truncate("hello", -1); got != "hello" {
		t.Fatalf("negative max = %q", got)
	}
	got := Truncate("你好世界", 2)
	if got != "你好\n…[truncated]" {
		t.Fatalf("truncate rune = %q", got)
	}
	if !strings.Contains(got, "truncated") {
		t.Fatalf("missing marker: %q", got)
	}
	if got := Truncate("你好", 2); got != "你好" {
		t.Fatalf("exact length = %q", got)
	}
}
