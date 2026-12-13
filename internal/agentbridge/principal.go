// 文件说明：principal.go — 助手身份模式（autonomous / delegated）与宿主 DTO 转换
//
// 用法
//
//	Agent(a systemdb.CloudAgent) cloudagent.Agent          // 存储行 → 运行时 DTO
//	EffectivePrincipal(mode, agentWritable, initiator)      // 本轮委托令牌主体
//	NormalizeIdentityMode(mode) string                      // 身份模式归一（未知值按 delegated）
//
// 调用架构
//
//	[上游] internal/agentrun, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/principal.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent、internal/auth、internal/systemdb
//	[同包] runtime_provider.go, mcp.go, skilltool.go, cron_agent.go, context.go
//	[关键引用] EffectivePrincipal ← runtime_provider.go, mcp.go；Agent ← cron_agent.go
//
// 主要符号
//
//	Agent(a systemdb.CloudAgent) cloudagent.Agent
//	Messages(msgs []systemdb.AgentMessage) []cloudagent.Message
//	Message(m systemdb.AgentMessage) cloudagent.Message
//	NormalizeIdentityMode(mode string) string
//	EffectivePrincipal(mode string, agentWritable bool, initiator auth.Principal) auth.Principal
//
// 身份模式口径（openspec agent-collaboration「安全边界与 fail-closed」）：
//   - autonomous：委托令牌沿用发起人主体，仅按助手可写性裁剪；
//   - delegated：委托令牌取「助手权限 ∩ 发起人实时权限」，无登录主体（cron / 触发）
//     一律降为只读；未知模式按 delegated 处理（fail-closed）。

package agentbridge

import (
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

// 身份模式取值（与 systemdb 的列值域同源）。
const (
	IdentityAutonomous = systemdb.AgentIdentityAutonomous
	IdentityDelegated  = systemdb.AgentIdentityDelegated
)

// allPermissions 是权限全集：交集按「有效权限」计算（database:admin 隐含 write / read），
// 因此用 auth.PermissionImplied 判定，而不是直接比对键集合。
var allPermissions = []auth.Permission{
	auth.DatabaseRead, auth.DatabaseWrite, auth.DatabaseAdmin, auth.LLMInvoke, auth.ProjectAdmin,
}

// NormalizeIdentityMode 归一身份模式；空值与未知值一律按 delegated（fail-closed）。
func NormalizeIdentityMode(mode string) string {
	if mode == IdentityAutonomous {
		return IdentityAutonomous
	}
	return IdentityDelegated
}

// EffectivePrincipal 求本轮委托令牌的主体。
//
// 裁剪顺序：
//  1. 助手不可写（writable=false）或 headless 群子 run → 剥离写类权限；
//  2. delegated → 与助手权限上限求交集；无登录主体（UserID 为空，cron / 触发 / API Key）
//     上限降为只读，写操作在工具执行端返回 write_not_allowed。
//
// 返回值总是新主体：不修改 initiator 的权限集合，避免污染同一 principal 的后续请求。
func EffectivePrincipal(mode string, agentWritable bool, initiator auth.Principal) auth.Principal {
	out := initiator
	if !agentWritable {
		out = stripWritePermissions(out)
	}
	if NormalizeIdentityMode(mode) != IdentityDelegated {
		return out
	}
	ceiling := agentPermissionCeiling(agentWritable && initiator.UserID != "")
	out.Permissions = intersectPermissions(initiator.Permissions, ceiling)
	return out
}

// agentPermissionCeiling 是助手自身的权限上限：只读助手与无登录主体只有读与模型调用。
func agentPermissionCeiling(writable bool) map[auth.Permission]struct{} {
	ceiling := map[auth.Permission]struct{}{
		auth.DatabaseRead: {},
		auth.LLMInvoke:    {},
	}
	if writable {
		ceiling[auth.DatabaseWrite] = struct{}{}
		ceiling[auth.DatabaseAdmin] = struct{}{}
		ceiling[auth.ProjectAdmin] = struct{}{}
	}
	return ceiling
}

// intersectPermissions 返回 perms（按有效权限展开）与 ceiling 的交集。
func intersectPermissions(perms, ceiling map[auth.Permission]struct{}) map[auth.Permission]struct{} {
	out := make(map[auth.Permission]struct{}, len(allPermissions))
	for _, perm := range allPermissions {
		if _, ok := ceiling[perm]; !ok {
			continue
		}
		if auth.PermissionImplied(perms, perm) {
			out[perm] = struct{}{}
		}
	}
	return out
}

// Agent converts a stored SimpleBase agent to the generic runtime DTO.
func Agent(a systemdb.CloudAgent) cloudagent.Agent {
	return cloudagent.Agent{
		ID: a.ID, Name: a.Name, Module: a.Module, Description: a.Description,
		SystemPrompt: a.SystemPrompt, ToolIDs: append([]string(nil), a.ToolIDs...),
		ModelOverride: a.ModelOverride, Writable: true,
	}
}

func Messages(msgs []systemdb.AgentMessage) []cloudagent.Message {
	if msgs == nil {
		return nil
	}
	out := make([]cloudagent.Message, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, Message(m))
	}
	return out
}

func Message(m systemdb.AgentMessage) cloudagent.Message {
	return cloudagent.Message{Role: m.Role, Content: m.Content, ToolCallsJSON: m.ToolCallsJSON}
}
