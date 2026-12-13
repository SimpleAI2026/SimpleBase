// 文件说明：group_config.go — 本地群定义（~/.gocloudagent/groups/<name>.json）与 group.Members 实现
//
// 用法
//
//	g, err := LoadGroup(env, "review")     // 读群定义
//	path, err := SaveGroup(env, g)          // 写群定义（0600）
//	members := newGroupMembers(map[string]GroupConfig{"review": g})
//
// 调用架构
//
//	[上游] gocloudagent/cli（group_cmd.go / group_runner.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/group_config.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/group（Members 端口）、gocloudagent/plan
//	[同包] group_cmd.go, group_runner.go, group_store.go
//
// 主要符号
//
//	type GroupConfig struct{…}
//	type GroupMember struct{…}
//	func LoadGroup(env []string, name string) (GroupConfig, error)
//	func SaveGroup(env []string, g GroupConfig) (string, error)
//	func ListGroups(env []string) ([]GroupConfig, error)
//	type groupMembers struct{…}
//
// 群定义是纯数据：成员 = 指令 + 模型；执行内核由 group_runner.go 接到 ACP。

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// GroupConfig 是一个本地群的定义。
type GroupConfig struct {
	// Name 是群名（也是文件名）。
	Name string `json:"name"`
	// RoutingPrompt 是路由提示词（交给规划模型）。
	RoutingPrompt string `json:"routing_prompt,omitempty"`
	// FallbackMember 是模型不可用时的兜底成员。
	FallbackMember string `json:"fallback_member,omitempty"`
	// ConfirmPolicy 是确认策略：auto | always | never。
	ConfirmPolicy string `json:"confirm_policy,omitempty"`
	// Human 是可指派给当前人的成员 id（空表示不允许人工任务）。
	Human string `json:"human,omitempty"`
	// Members 是成员列表。
	Members []GroupMember `json:"members"`
}

// GroupMember 是一个群成员。
type GroupMember struct {
	// ID 是成员 id（@ 时使用）。
	ID string `json:"id"`
	// Instruction 是该成员的指令。
	Instruction string `json:"instruction,omitempty"`
	// Model 覆盖配置里的模型名。
	Model string `json:"model,omitempty"`
}

// groupsDir 返回群定义目录。
func groupsDir(env []string) string { return filepath.Join(HomeDir(env), "groups") }

// groupPath 返回群定义文件路径。
func groupPath(env []string, name string) string {
	return filepath.Join(groupsDir(env), name+".json")
}

// groupStatePath 返回群状态文件路径（轮次 / 任务 / 事件）。
func groupStatePath(env []string, name string) string {
	return filepath.Join(groupsDir(env), name, "state.json")
}

// groupPlanDir 返回群的计划目录（plan.FileStore 布局）。
func groupPlanDir(env []string, name string) string {
	return filepath.Join(groupsDir(env), name, "plan")
}

// LoadGroup 读取群定义。
func LoadGroup(env []string, name string) (GroupConfig, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return GroupConfig{}, errors.New("group name must not be empty")
	}
	b, err := os.ReadFile(groupPath(env, name))
	if err != nil {
		return GroupConfig{}, err
	}
	var g GroupConfig
	if err := json.Unmarshal(b, &g); err != nil {
		return GroupConfig{}, fmt.Errorf("parse group %s: %w", name, err)
	}
	if g.Name == "" {
		g.Name = name
	}
	return g, nil
}

// SaveGroup 写入群定义（0600）。
func SaveGroup(env []string, g GroupConfig) (string, error) {
	if strings.TrimSpace(g.Name) == "" {
		return "", errors.New("group name must not be empty")
	}
	dir := groupsDir(env)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := groupPath(env, g.Name)
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// ListGroups 返回全部群定义（按名称排序）。
func ListGroups(env []string) ([]GroupConfig, error) {
	entries, err := os.ReadDir(groupsDir(env))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []GroupConfig
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		g, err := LoadGroup(env, strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			continue
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// memberOf 返回群里的某个成员。
func (g GroupConfig) memberOf(id string) (GroupMember, bool) {
	for _, m := range g.Members {
		if m.ID == id {
			return m, true
		}
	}
	return GroupMember{}, false
}

// memberIDs 返回成员 id 列表（保持定义顺序）。
func (g GroupConfig) memberIDs() []string {
	out := make([]string, 0, len(g.Members))
	for _, m := range g.Members {
		out = append(out, m.ID)
	}
	return out
}

// constraints 返回该群的硬约束（供规划工具校验 dispatch 目标）。
func (g GroupConfig) constraints() plan.Constraints {
	return plan.Constraints{
		Members:       g.memberIDs(),
		HumanID:       g.Human,
		HumanDisabled: g.Human == "",
		Limits:        plan.DefaultLimits(),
	}
}

// groupMembers 实现 group.Members 端口（从内存里的群定义读）。
type groupMembers struct {
	groups map[string]GroupConfig
}

// newGroupMembers 构造 Members 实现。
func newGroupMembers(groups map[string]GroupConfig) *groupMembers {
	return &groupMembers{groups: groups}
}

// Group 返回群描述。
func (m *groupMembers) Group(_ context.Context, groupID string) (group.Group, error) {
	g, ok := m.groups[groupID]
	if !ok {
		return group.Group{}, fmt.Errorf("cli: group %q not found", groupID)
	}
	mode := strings.ToLower(strings.TrimSpace(g.ConfirmPolicy))
	if mode == "" {
		mode = plan.ConfirmAuto
	}
	return group.Group{
		ID:        g.Name,
		MemberIDs: g.memberIDs(),
		HumanID:   g.Human,
		HumanName: g.Human,
		Policy: group.Policy{
			Confirm:       plan.ConfirmPolicy{Mode: mode},
			FallbackAgent: g.FallbackMember,
		},
	}, nil
}

// Candidates 返回可 @ 的成员（规划模型可见的候选）。
func (m *groupMembers) Candidates(_ context.Context, groupID string) ([]plan.Candidate, error) {
	g, ok := m.groups[groupID]
	if !ok {
		return nil, fmt.Errorf("cli: group %q not found", groupID)
	}
	out := make([]plan.Candidate, 0, len(g.Members))
	for _, mem := range g.Members {
		out = append(out, plan.Candidate{
			ID:          mem.ID,
			Name:        mem.ID,
			Description: mem.Instruction,
		})
	}
	return out, nil
}

// History 返回群聊历史投影：本地 CLI 不保留历史，返回空。
func (m *groupMembers) History(_ context.Context, _ string, _ int) ([]plan.Turn, error) {
	return nil, nil
}
