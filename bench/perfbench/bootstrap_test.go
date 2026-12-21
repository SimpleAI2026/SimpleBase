// 文件说明：bootstrap_test.go — 验证 perfbench 自举链路（登录 / must_change_password 改密 / 建项目 / 签发 Key）
//
// 用法
//
//	TestPerfbenchBootstrap(t *testing.T)  // go test ./bench/perfbench -run TestPerfbenchBootstrap
//
// 调用架构
//
//	[上游] go test ./bench/perfbench
//	         │
//	         ▼
//	[本文件] bench/perfbench/bootstrap_test.go
//	         │ 依赖
//	         ▼
//	[下游] bench/perfbench（harness.go 的 newEnv / bootstrapProject）
//
// 主要符号
//
//	TestPerfbenchBootstrap(t *testing.T)

package perfbench

import (
	"context"
	"os"
	"testing"
)

// TestPerfbenchBootstrap 验证全新实例（引导账号处于 must_change_password）可完成自举。
func TestPerfbenchBootstrap(t *testing.T) {
	root, err := os.MkdirTemp("", "simplebase-perfbench-bootstrap-")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(root)

	env, err := newEnv(context.Background(), root)
	if err != nil {
		t.Fatalf("newEnv: %v", err)
	}
	defer env.Close()

	if env.AccessToken == "" {
		t.Fatal("AccessToken 为空：引导账号未登录成功")
	}
	if env.ProjectID == "" {
		t.Fatal("ProjectID 为空：压测项目未创建")
	}
	if env.APIKey == "" {
		t.Fatal("APIKey 为空：压测 API Key 未签发")
	}
	if err := env.setupUserDB("bench-bootstrap-first"); err != nil {
		t.Fatalf("首次建压测库: %v", err)
	}
	firstID := env.UserDBID
	firstProjectID := env.ProjectID
	if err := env.setupUserDB("bench-bootstrap-second"); err != nil {
		t.Fatalf("隔离第二个压测库: %v", err)
	}
	if env.UserDBID == firstID || env.ProjectID == firstProjectID {
		t.Fatalf("不同用例必须使用不同项目与用户库: first=%s/%s second=%s/%s",
			firstProjectID, firstID, env.ProjectID, env.UserDBID)
	}
}
