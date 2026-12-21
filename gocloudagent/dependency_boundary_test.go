// 文件说明：dependency_boundary_test.go — 依赖边界：模块不引入第三方 ACP SDK 或 Eino，生产内核只经外部 codex-acp
//
// 用法
//
//	GOWORK=off go test . -run TestDependencyBoundary
//
// 调用架构
//
//	[上游] go test（模块根包）
//	         ▼
//	[本文件] gocloudagent/dependency_boundary_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库（读取 go.mod 与包 import 声明；不触碰 thirdparty/kora）

package gocloudagent

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forbiddenModules 是执行内核边界禁止出现的第三方模块 / SDK 片段。
// 允许的 ACP SDK 只有固定版本的 github.com/coder/acp-go-sdk（见 allowedACPSDK）。
// thirdparty/kora 是仓库里的归档参考模块（本模块与根模块依赖图都不包含它），
// 本测试只检查 gocloudagent 自身与根 go.mod，不扫描仓库其他目录。
const (
	allowedACPSDKModule  = "github.com/coder/acp-go-sdk"
	allowedACPSDKVersion = "v0.20."
)

var forbiddenModules = []string{
	"agentcooper/acp-go-sdk",
	"maccavelli/acp-go-sdk2",
	"cloudwego/eino",
}

func checkForbiddenDeps(t *testing.T, label, content string) {
	t.Helper()
	for _, forbidden := range forbiddenModules {
		if strings.Contains(content, forbidden) {
			t.Fatalf("%s contains forbidden dependency %q", label, forbidden)
		}
	}
}

func TestDependencyBoundaryACPSDKVersionAndNoEino(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	checkForbiddenDeps(t, "gocloudagent/go.mod", string(mod))
	if !strings.Contains(string(mod), allowedACPSDKModule+" "+allowedACPSDKVersion) {
		t.Fatalf("gocloudagent/go.mod must pin %s %s*", allowedACPSDKModule, allowedACPSDKVersion)
	}
	if !strings.Contains(string(mod), "module github.com/linkxzhou/SimpleBase/gocloudagent") {
		t.Fatal("unexpected go.mod module path")
	}

	// 根模块 go.mod 不得出现 Eino 或其他未授权 ACP SDK（独立模块运行时可能不存在父目录，存在才检查）。
	if rootMod, err := os.ReadFile(filepath.Join("..", "go.mod")); err == nil {
		checkForbiddenDeps(t, "root go.mod", string(rootMod))
	}

	// 逐包解析 import 声明：直接依赖第三方 ACP SDK / Eino 会被门禁拦下。
	var parsed int
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "." || name == "docs" || strings.HasPrefix(name, ".") || name == "testdata" {
				if name != "." {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		parsed++
		for _, imp := range f.Imports {
			checkForbiddenDeps(t, path, imp.Path.Value)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk packages: %v", err)
	}
	if parsed == 0 {
		t.Fatal("no Go files parsed")
	}
}
