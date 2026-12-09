// 文件说明：personal_project_service.go — 个人项目供给、所有者解析与项目数量配额。
//
// 用法
//
//	svc.EnsurePersonalProject(ctx, user, tenantID)
//	svc.EnsureProjectDeletable(ctx, projectID)
//
// 调用架构
//
//	[上游] internal/auth.SessionService（经 app 适配）、项目 HTTP handler
//	         │ 调用本包领域方法
//	         ▼
//	[本文件] internal/catalog/personal_project_service.go
//	         │ 依赖
//	         ▼
//	[下游] Repository、ProjectOwnerResolver、keyedlock
//
// 主要符号
//
//	PersonalProjectName / DefaultMaxNonPersonalProjects
//	ProjectOwnerResolver
//	(s *Service) EnsurePersonalProject / EnsureProjectDeletable
//	(s *Service) newProject / resolveProjectOwner
package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/objectstore"
)

const (
	PersonalProjectName           = "myspace"
	DefaultMaxNonPersonalProjects = 2
	projectOwnerLockPrefix        = "project-owner:"
)

// ProjectOwnerResolver 是创建项目时读取最终所有者的消费方窄接口。
type ProjectOwnerResolver interface {
	GetByID(ctx context.Context, id string) (auth.User, error)
}

func projectOwnerLockKey(userID string) string { return projectOwnerLockPrefix + userID }

// EnsurePersonalProject 为任意控制台角色幂等确保个人 myspace。
// 这是登录供给的内部入口，不经过普通项目创建的管理员写权限检查。
func (s *Service) EnsurePersonalProject(ctx context.Context, user auth.User, tenantID string) (Project, error) {
	if user.ID == "" || !user.Role.Valid() || tenantID == "" {
		return Project{}, fmt.Errorf("%w: personal project user and tenant required", ErrInvalidName)
	}
	unlock, err := s.projectLocks.Lock(ctx, projectOwnerLockKey(user.ID))
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	p, err := s.newProject(tenantID, PersonalProjectName, "", "")
	if err != nil {
		return Project{}, err
	}
	return s.repo.CreatePersonalProject(ctx, p, user.ID)
}

// EnsureProjectDeletable 统一执行项目级删除保护；调用方仍需独立完成访问鉴权。
func (s *Service) EnsureProjectDeletable(ctx context.Context, projectID string) error {
	p, err := s.repo.GetProject(ctx, projectID)
	if err != nil {
		return err
	}
	if p.Personal {
		return fmt.Errorf("%w: project %s", ErrMyspaceProtected, p.ID)
	}
	return nil
}

func (s *Service) newProject(tenantID, name, id, engine string) (Project, error) {
	name = strings.TrimSpace(name)
	if err := validateName(name); err != nil {
		return Project{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = objectstore.NewProjectID()
	} else {
		if err := objectstore.ValidateProjectID(id); err != nil {
			return Project{}, fmt.Errorf("%w: id must be 8 chars [A-Za-z0-9-]", ErrInvalidName)
		}
		if IsSystemProject(id) {
			return Project{}, fmt.Errorf("%w: reserved project id", ErrInvalidName)
		}
	}
	if strings.TrimSpace(engine) == "" {
		engine = s.defaultEngine
	}
	databasePath, err := DatabasePathForProject(id, engine)
	if err != nil {
		return Project{}, err
	}
	now := s.now().UTC()
	return Project{
		ID:           id,
		TenantID:     tenantID,
		Name:         name,
		DatabasePath: databasePath,
		CreatedAt:    now,
	}, nil
}

func (s *Service) resolveProjectOwner(ctx context.Context, principal auth.Principal, ownerID string) (auth.User, error) {
	if s.owners != nil {
		return s.owners.GetByID(ctx, ownerID)
	}
	if ownerID == principal.UserID && principal.Role.Valid() {
		return auth.User{ID: ownerID, Role: principal.Role}, nil
	}
	return auth.User{}, auth.ErrForbidden
}
