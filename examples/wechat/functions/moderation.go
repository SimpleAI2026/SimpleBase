//go:build ignore

package main

// 消息合规检查：命中词返回替换文案与风险等级，BFF 发送前调用。
type CheckInput struct {
	Content string `json:"content"`
}

type CheckResult struct {
	OK      bool   `json:"ok"`
	Level   string `json:"level"`
	Reason  string `json:"reason"`
	Content string `json:"content"`
}

// 命中词 → 风险等级。演示用最小词表，生产应接内容安全服务。
var riskyWords = map[string]string{
	"中奖":     "medium",
	"转账":     "medium",
	"免费领取": "low",
}

func Check(in CheckInput) CheckResult {
	content := in.Content
	if content == "" {
		return CheckResult{OK: false, Level: "low", Reason: "empty", Content: content}
	}
	level := ""
	reason := ""
	for word, lvl := range riskyWords {
		if contains(content, word) {
			level = maxLevel(level, lvl)
			reason = word
		}
	}
	if level == "" {
		return CheckResult{OK: true, Level: "none", Content: content}
	}
	return CheckResult{OK: false, Level: level, Reason: reason, Content: "[该消息包含风险内容，已被拦截]"}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func maxLevel(a, b string) string {
	rank := map[string]int{"low": 1, "medium": 2, "high": 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}
