// 文件说明：identity_test.go — 助手双身份模式（autonomous / delegated）的降权回归测试
//
// 用法
//
//	go test ./internal/agentbridge -run 'TestNormalizeIdentityMode|TestEffectivePrincipal'
//
// 调用架构
//
//	[本文件] internal/agentbridge/identity_test.go
//	         │ 依赖
//	         ▼
//	[下游] internal/auth
//	[同包] principal.go, skilltool.go（stripWritePermissions）
//
// 主要符号
//
//	TestNormalizeIdentityMode
//	TestEffectivePrincipalAutonomousKeepsInitiator
//	TestEffectivePrincipalDelegatedIntersection
//	TestEffectivePrincipalDelegatedWithoutLoginSubject
//	TestEffectivePrincipalKeepsImpliedPermissions
//	TestEffectivePrincipalDoesNotMutateInitiator

package agentbridge

import (
	"testing"

	"github.com/linkxzhou/SimpleBase/internal/auth"
)

func perms(list ...auth.Permission) map[auth.Permission]struct{} {
	out := make(map[auth.Permission]struct{}, len(list))
	for _, p := range list {
		out[p] = struct{}{}
	}
	return out
}

// 未知与空值一律按 delegated（fail-closed）。
func TestNormalizeIdentityMode(t *testing.T) {
	for in, want := range map[string]string{
		IdentityAutonomous: IdentityAutonomous,
		IdentityDelegated:  IdentityDelegated,
		"":                 IdentityDelegated,
		"weird":            IdentityDelegated,
	} {
		if got := NormalizeIdentityMode(in); got != want {
			t.Fatalf("NormalizeIdentityMode(%q)=%q, want %q", in, got, want)
		}
	}
}

// autonomous：可写助手保留发起人权限，只读助手剥离写类权限。
func TestEffectivePrincipalAutonomousKeepsInitiator(t *testing.T) {
	initiator := auth.Principal{
		UserID:      "u1",
		Permissions: perms(auth.DatabaseRead, auth.DatabaseWrite, auth.DatabaseAdmin, auth.ProjectAdmin),
	}
	got := EffectivePrincipal(IdentityAutonomous, true, initiator)
	if !got.HasPermission(auth.DatabaseAdmin) || !got.HasPermission(auth.ProjectAdmin) {
		t.Fatalf("autonomous 可写助手应保留发起人权限：%v", got.Permissions)
	}
	readonly := EffectivePrincipal(IdentityAutonomous, false, initiator)
	if readonly.HasPermission(auth.DatabaseWrite) || readonly.HasPermission(auth.DatabaseAdmin) {
		t.Fatalf("只读助手必须剥离写权限：%v", readonly.Permissions)
	}
	if !readonly.HasPermission(auth.DatabaseRead) {
		t.Fatalf("只读助手必须保留读权限：%v", readonly.Permissions)
	}
}

// delegated：取助手权限 ∩ 发起人实时权限。
func TestEffectivePrincipalDelegatedIntersection(t *testing.T) {
	initiator := auth.Principal{
		UserID:      "u1",
		Permissions: perms(auth.DatabaseRead, auth.DatabaseWrite, auth.LLMInvoke),
	}
	got := EffectivePrincipal(IdentityDelegated, true, initiator)
	if got.HasPermission(auth.DatabaseAdmin) || got.HasPermission(auth.ProjectAdmin) {
		t.Fatalf("发起人没有的权限不得出现：%v", got.Permissions)
	}
	if !got.HasPermission(auth.DatabaseWrite) || !got.HasPermission(auth.DatabaseRead) || !got.HasPermission(auth.LLMInvoke) {
		t.Fatalf("交集应保留发起人已有权限：%v", got.Permissions)
	}
	readonly := EffectivePrincipal(IdentityDelegated, false, initiator)
	if readonly.HasPermission(auth.DatabaseWrite) {
		t.Fatalf("delegated 只读助手不得有写权限：%v", readonly.Permissions)
	}
}

// delegated 且无登录主体（cron / 触发 / API Key）：一律降为只读。
func TestEffectivePrincipalDelegatedWithoutLoginSubject(t *testing.T) {
	initiator := auth.Principal{
		APIKeyID:    "k1",
		Permissions: perms(auth.DatabaseRead, auth.DatabaseWrite, auth.DatabaseAdmin),
	}
	got := EffectivePrincipal(IdentityDelegated, true, initiator)
	if got.HasPermission(auth.DatabaseWrite) || got.HasPermission(auth.DatabaseAdmin) {
		t.Fatalf("无登录主体必须降为只读：%v", got.Permissions)
	}
	if !got.HasPermission(auth.DatabaseRead) {
		t.Fatalf("读权限应保留：%v", got.Permissions)
	}
}

// 交集按有效权限计算：database:admin 隐含的 read / write 不得因裁剪而丢失。
func TestEffectivePrincipalKeepsImpliedPermissions(t *testing.T) {
	initiator := auth.Principal{UserID: "u1", Permissions: perms(auth.DatabaseAdmin)}
	got := EffectivePrincipal(IdentityDelegated, true, initiator)
	if !got.HasPermission(auth.DatabaseRead) || !got.HasPermission(auth.DatabaseWrite) {
		t.Fatalf("admin 隐含权限应保留：%v", got.Permissions)
	}
	readonly := EffectivePrincipal(IdentityDelegated, false, initiator)
	if !readonly.HasPermission(auth.DatabaseRead) {
		t.Fatalf("只读 delegated 仍应可读：%v", readonly.Permissions)
	}
	if readonly.HasPermission(auth.DatabaseWrite) {
		t.Fatalf("只读 delegated 不得可写：%v", readonly.Permissions)
	}
}

// 裁剪必须复制集合：同一 principal 的后续请求不能被污染。
func TestEffectivePrincipalDoesNotMutateInitiator(t *testing.T) {
	initiator := auth.Principal{
		UserID:      "u1",
		Permissions: perms(auth.DatabaseRead, auth.DatabaseWrite, auth.DatabaseAdmin),
	}
	_ = EffectivePrincipal(IdentityDelegated, false, initiator)
	if !initiator.HasPermission(auth.DatabaseWrite) || !initiator.HasPermission(auth.DatabaseAdmin) {
		t.Fatalf("发起人权限被污染：%v", initiator.Permissions)
	}
}
