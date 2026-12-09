// 文件说明：service.go — catalog 的业务逻辑：创建/查询/删除数据库、状态转换、
//
// 用法
//
//	NewService(repo Repository, keys objectstore.KeyBuilder, descriptor ...
//	(s *Service) Repository() Repository// Repository 返回底层 Repository，供 usage/audit/jobs 等内部服务共享访问
//	(s *Service) ResolveProjectStorage(ctx context.Context, tenantID, projectID string) ...  // ResolveProjectStorage 返回项目级 KV 等内部数据面的运行时目标，不创建 kind=kv 记录
//	同包调用：GetDatabase() → model.go, repository.go 等；Service → cache.go, repository.go；Repository() → repository.go, sql_repository.go
//
// 调用架构
//
//	[上游] godatabase/bench, internal/api, internal/app 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/catalog/service.go
//	         │ 依赖
//	         ▼
//	[下游] internal/auth, internal/objectstore, internal/observability
//	[同包] cache.go, data_model.go, errors.go, model.go, project_storage.go 等 9 个
//	[关键引用] GetDatabase() ← model.go, repository.go, sql_repository.go
//
// 主要符号
//
//	type Clock func() time.Time
//	type DescriptorWriter interface {…}
//	type Service struct {…}
//	(s *Service) Repository() Repository
//	(s *Service) ResolveProjectStorage(ctx context.Context, tenantID, projectID string) ...
//	NewService(repo Repository, keys objectstore.KeyBuilder, descriptor ...
//	... 另有 32 个顶层符号

package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/objectstore"
	"github.com/linkxzhou/SimpleBase/internal/observability"
	"github.com/linkxzhou/SimpleBase/internal/utils/keyedlock"
	"go.uber.org/zap"
)

// nameMaxLen 是 tenant/project/database 名称的最大长度。
const nameMaxLen = 128

// Clock 抽象当前时间，便于测试注入固定时间。
type Clock func() time.Time

// DescriptorWriter 抽象向 S3 写入 descriptor 的能力，由 objectstore 实现。
// Service 依赖接口而非具体包，便于测试用假实现替换。
type DescriptorWriter interface {
	PutJSON(ctx context.Context, key string, value any, opts objectstore.PutOptions) error
}

// Service 是 catalog 的业务入口。
type Service struct {
	repo       Repository
	keys       objectstore.KeyBuilder
	descriptor DescriptorWriter
	// storage 是写入 descriptor.ducklake_storage 时的模板（Prefix 按库填充）。
	// 本地模式（storage.database=local）下 descriptor 为 nil 时可不设置。
	storage objectstore.DuckLakeStorage
	logger  observability.Logger
	now     Clock
	// defaultEngine 是新建项目的默认单文件引擎（实例配置 database.engine）。
	defaultEngine string
	owners        ProjectOwnerResolver
	projectLocks  keyedlock.Map

	// §7.2 P1.3/P1.4：读路径进程内缓存（写入路径同步失效）。
	tenantCache *ttlCache[string]
	dbCache     *ttlCache[Database]
	kvCache     *ttlCache[Database]
}

// Repository 返回底层 Repository，供 usage/audit/jobs 等内部服务共享访问。
// 外部 handler 不得使用此方法绕过 Service 校验。
func (s *Service) Repository() Repository { return s.repo }

// ResolveProjectStorage 返回项目级 KV 等内部数据面的运行时目标，不创建 kind=kv 记录。
func (s *Service) ResolveProjectStorage(ctx context.Context, tenantID, projectID string) (Database, error) {
	if tenantID == "" || projectID == "" {
		return Database{}, fmt.Errorf("%w: tenant_id/project_id required", ErrInvalidName)
	}
	if !tenantMatches(ctx, projectID, tenantID) {
		belongs, err := s.repo.ProjectBelongsToTenant(ctx, projectID, tenantID)
		if err != nil || !belongs {
			return Database{}, fmt.Errorf("%w: project %s not in tenant %s", ErrCrossProject, projectID, tenantID)
		}
	}
	p, err := s.repo.GetProject(ctx, projectID)
	if err != nil {
		return Database{}, err
	}
	if err := ValidateProjectDatabasePath(projectID, p.DatabasePath); err != nil {
		return Database{}, fmt.Errorf("%w: project storage metadata is invalid", ErrInvalidDatabasePath)
	}
	return Database{ID: projectID, TenantID: tenantID, ProjectID: projectID, Name: "project", Kind: DatabaseKindUser, DataModel: DataModelSQL, Status: DatabaseReady, DatabasePath: p.DatabasePath}, nil
}

// NewService 构造 Service。descriptor 可为 nil（本地模式 / 测试未配置 S3 时跳过 descriptor 写入）。
// storage 在 descriptor 非 nil 时应提供 bucket/region 等（Prefix 按库生成）。
func NewService(repo Repository, keys objectstore.KeyBuilder, descriptor DescriptorWriter, storage objectstore.DuckLakeStorage, logger observability.Logger, owners ...ProjectOwnerResolver) *Service {
	s := &Service{
		repo:       repo,
		keys:       keys,
		descriptor: descriptor,
		storage:    storage,
		logger:     logger,
		now:        time.Now,
	}
	if len(owners) > 0 {
		s.owners = owners[0]
	}
	s.enableCache()
	return s
}

// SetProjectOwnerResolver 在组合根装配阶段注入项目所有者查询。
func (s *Service) SetProjectOwnerResolver(owners ProjectOwnerResolver) {
	s.owners = owners
}

// SetDefaultEngine 设置新建项目的默认文件引擎（duckdb|sqlite）。
func (s *Service) SetDefaultEngine(engine string) {
	if s == nil {
		return
	}
	normalized, err := NormalizeEngine(engine)
	if err != nil {
		return
	}
	s.defaultEngine = normalized
}

// CreateDatabaseInput 是创建数据库的输入。
type CreateDatabaseInput struct {
	TenantID  string
	ProjectID string
	Name      string
	// DataModel 是 collection 或 sql。空表示集合文档。
	DataModel string
}

// CreateDatabase 校验名称与 project 归属 → 生成 UUID → 建立不可猜测 prefix →
// 状态 creating → 写 DB 记录 → 写 S3 descriptor → 同步转为 ready；失败标记 degraded。
func (s *Service) CreateDatabase(ctx context.Context, in CreateDatabaseInput) (Database, error) {
	if err := validateUserName(in.Name); err != nil {
		return Database{}, err
	}
	return s.createDatabase(ctx, in, DatabaseKindUser)
}

// CreateKVDatabase 为项目创建 kind=kv 的 KV catalog 行（key-value-ducklake-plan §2）。
// 与用户库同引擎（DuckLake）：descriptor / prefix / 状态机走同一路径。
// 已存在时幂等返回现有行（含 degraded 等状态，由调用方决定是否可用）。
func (s *Service) CreateKVDatabase(ctx context.Context, tenantID, projectID string) (Database, error) {
	if tenantID == "" || projectID == "" {
		return Database{}, fmt.Errorf("%w: tenant_id/project_id required", ErrInvalidName)
	}
	if existing, err := s.GetKVDatabase(ctx, tenantID, projectID); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Database{}, err
	}
	return s.createDatabase(ctx, CreateDatabaseInput{
		TenantID:  tenantID,
		ProjectID: projectID,
		Name:      KVDatabaseName,
	}, DatabaseKindKV)
}

// GetKVDatabase 返回项目专属的 kind=kv catalog 行；不存在返回 ErrNotFound。
// 不做 principal 校验（内部入口）；HTTP 层负责项目访问控制。
// §7.2 P1.1：project 中间件已注入解析过的 tenant，命中时跳过归属点查。
func (s *Service) GetKVDatabase(ctx context.Context, tenantID, projectID string) (Database, error) {
	if tenantID == "" || projectID == "" {
		return Database{}, fmt.Errorf("%w: tenant_id/project_id required", ErrInvalidName)
	}
	if !tenantMatches(ctx, projectID, tenantID) {
		belongs, err := s.repo.ProjectBelongsToTenant(ctx, projectID, tenantID)
		if err != nil {
			return Database{}, fmt.Errorf("catalog: check project ownership: %w", err)
		}
		if !belongs {
			return Database{}, fmt.Errorf("%w: project %s not in tenant %s", ErrCrossProject, projectID, tenantID)
		}
	}
	// §7.2 P1.4：KV 行按 projectID 缓存（写入路径同步失效）。
	db, err := s.cachedKVRow(ctx, projectID, func(ctx context.Context, pid string) (Database, error) {
		db, err := s.repo.GetDatabaseByName(ctx, pid, KVDatabaseName)
		if err != nil {
			return Database{}, err
		}
		if !IsKVDatabase(db) {
			return Database{}, fmt.Errorf("%w: kv database in project %s", ErrNotFound, pid)
		}
		return db, nil
	})
	if err != nil {
		return Database{}, err
	}
	return db, nil
}

// ensureTenantMatch 校验 project 属于 principal 的租户；ctx 已携带同请求解析出的
// tenant 时直接比对，否则查库（§7.2 P1.1：消除重复 GetProjectTenant 点查）。
func (s *Service) ensureTenantMatch(ctx context.Context, principal auth.Principal, projectID string) error {
	if tenantMatches(ctx, projectID, principal.TenantID) {
		return nil
	}
	tenantID, err := s.repo.GetProjectTenant(ctx, projectID)
	if err != nil {
		return err
	}
	if tenantID != principal.TenantID {
		return fmt.Errorf("%w: project %s", ErrCrossProject, projectID)
	}
	return nil
}

// createDatabase 是 user / kv 共用的建库路径；kind 决定写入的 catalog kind 字段。
func (s *Service) createDatabase(ctx context.Context, in CreateDatabaseInput, kind string) (Database, error) {
	dataModel, err := NormalizeDataModel(in.DataModel)
	if err != nil {
		return Database{}, err
	}
	if in.TenantID == "" || in.ProjectID == "" {
		return Database{}, fmt.Errorf("%w: tenant_id/project_id required", ErrInvalidName)
	}
	belongs, err := s.repo.ProjectBelongsToTenant(ctx, in.ProjectID, in.TenantID)
	if err != nil {
		return Database{}, fmt.Errorf("catalog: check project ownership: %w", err)
	}
	if !belongs {
		return Database{}, fmt.Errorf("%w: project %s not in tenant %s", ErrCrossProject, in.ProjectID, in.TenantID)
	}

	project, err := s.repo.GetProject(ctx, in.ProjectID)
	if err != nil {
		return Database{}, err
	}
	if err := ValidateProjectDatabasePath(in.ProjectID, project.DatabasePath); err != nil {
		return Database{}, err
	}
	if kind == DatabaseKindUser {
		exists, err := s.repo.HasDefaultDatabase(ctx, in.ProjectID)
		if err != nil {
			return Database{}, err
		}
		if exists {
			return Database{}, fmt.Errorf("%w: project %s already has a default database", ErrAlreadyExists, in.ProjectID)
		}
	}

	id := uuid.NewString()
	now := s.now()
	db := Database{
		ID:            id,
		TenantID:      in.TenantID,
		ProjectID:     in.ProjectID,
		Name:          in.Name,
		Kind:          kind,
		DataModel:     dataModel,
		Status:        DatabaseCreating,
		DatabasePath:  project.DatabasePath,
		FormatVersion: objectstore.DescriptorFormatVersion,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := s.repo.CreateDatabase(ctx, db); err != nil {
		return Database{}, err
	}
	s.InvalidateDatabase(in.ProjectID, db.ID)
	if err := s.SetDatabaseReady(ctx, id); err != nil {
		s.degradeAfterCreateFailure(ctx, id, err)
		return Database{}, fmt.Errorf("catalog: mark ready after create: %w", err)
	}
	db.Status = DatabaseReady
	db.UpdatedAt = s.now()
	return db, nil
}

// degradeAfterCreateFailure 尝试将新建的数据库标记为 degraded；
// 该转换失败只记录日志，不覆盖原始错误。
func (s *Service) degradeAfterCreateFailure(ctx context.Context, id string, cause error) {
	if _, err := s.repo.TransitionDatabase(ctx, id, []DatabaseStatus{DatabaseCreating}, DatabaseDegraded, s.now()); err != nil {
		if s.logger != nil {
			s.logger.Error("catalog: failed to mark database degraded after create failure",
				zap.String("database_id", id), zap.String("cause", cause.Error()), zap.String("err", err.Error()))
		}
	}
}

// GetDatabase 校验 principal 可访问 projectID 后返回数据库记录。
// admin（系统）项目内返回系统库详情；普通项目内系统库不可见（返回 NotFound）。
func (s *Service) GetDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (Database, error) {
	if err := s.ensureProjectAccess(ctx, principal, projectID); err != nil {
		return Database{}, err
	}
	// §7.2 P1.4：database 行缓存（写入路径同步失效 + 短 TTL 兜底）。
	db, err := s.cachedDatabase(ctx, projectID, databaseID, s.repo.GetDatabase)
	if err != nil {
		return Database{}, err
	}
	if IsSystemDatabase(db) && !IsSystemProject(projectID) {
		return Database{}, fmt.Errorf("%w: database %s in project %s", ErrNotFound, databaseID, projectID)
	}
	if !IsSystemDatabase(db) {
		tenantID := db.TenantID
		if tenantID == "" {
			tenantID = principal.TenantID
		}
		storage, err := s.ResolveProjectStorage(ctx, tenantID, projectID)
		if err != nil {
			return Database{}, err
		}
		db.DatabasePath = storage.DatabasePath
	}
	return db, nil
}

// ListDatabases 校验 principal 可访问 projectID 后分页列出数据库。
// admin（系统）项目：列出 kind=system 的系统库（只读视图，删除被 ErrSystemProtected 拦截）。
func (s *Service) ListDatabases(ctx context.Context, principal auth.Principal, projectID string, page Page) ([]Database, string, error) {
	if err := s.ensureProjectAccess(ctx, principal, projectID); err != nil {
		return nil, "", err
	}
	var dbs []Database
	var next string
	var err error
	if IsSystemProject(projectID) {
		dbs, next, err = s.repo.ListDatabasesByKind(ctx, projectID, DatabaseKindSystem, page)
	} else {
		dbs, next, err = s.repo.ListDatabases(ctx, projectID, page)
	}
	if err != nil {
		return nil, "", err
	}
	return dbs, next, nil
}

// ResolveProjectTenant 返回 project 所属的 tenant ID。
// 用于 API 层的 project context 中间件解析 path 参数 :projectID 对应的 tenant。
// project 不存在返回 ErrNotFound。
// §7.2 P1.3：project→tenant 近乎不可变，进程内缓存（删项目时失效）。
func (s *Service) ResolveProjectTenant(ctx context.Context, projectID string) (string, error) {
	return s.cachedProjectTenant(ctx, projectID, s.repo.GetProjectTenant)
}

// ListProjects 返回当前 principal 可见的项目列表。
// Role super/admin：租户下全部项目 + admin（系统）项目；
// Role user：仅 ProjectIDs（构建时已按 sys_project_owners 收敛），不含 admin；
// API Key：ProjectAdmin 为租户全部 + admin，否则仅 Key 绑定的 ProjectIDs。
func (s *Service) ListProjects(ctx context.Context, principal auth.Principal) ([]Project, error) {
	if principal.TenantID == "" {
		return nil, fmt.Errorf("%w: tenant required", ErrInvalidName)
	}
	all, err := s.repo.ListProjectsByTenant(ctx, principal.TenantID)
	if err != nil {
		return nil, err
	}
	visible := make([]Project, 0, len(all)+1)
	admin := Project{}
	adminFound := false
	for _, p := range all {
		if IsSystemProject(p.ID) {
			admin = p
			if p.Name == "" || p.Name == "system" {
				admin.Name = AdminProjectName
			}
			adminFound = true
			continue
		}
		visible = append(visible, p)
	}
	if !adminFound {
		// 未 seed 的实例：仍暴露 admin 入口（系统库行由 systemdb bootstrap 回填）。
		admin = Project{ID: ReservedSystemProjectID, Name: AdminProjectName, CreatedAt: s.now().UTC()}
	}

	// 登录态：按角色收敛（login-auth-plan §4.5）。
	switch principal.Role {
	case auth.RoleSuperAdmin, auth.RoleAdmin:
		return append([]Project{admin}, visible...), nil
	case auth.RoleUser:
		out := make([]Project, 0, len(visible))
		for _, p := range visible {
			if principal.CanAccessProject(p.ID) {
				out = append(out, p)
			}
		}
		return out, nil
	}

	if principal.HasPermission(auth.ProjectAdmin) {
		return append([]Project{admin}, visible...), nil
	}
	out := make([]Project, 0, len(visible))
	for _, p := range visible {
		if principal.CanAccessProject(p.ID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// CreateProjectInput 是创建项目的输入。ID 为空时由服务端生成 8 位项目 ID。
type CreateProjectInput struct {
	Name        string
	ID          string
	Engine      string
	OwnerUserID string
}

// CreateProject 在 principal 所属租户下创建项目。需要 ProjectAdmin。
// Role=admin 全局只读，禁止创建（login-auth-plan D4）。
// 登录用户的项目与最终所有者在一个事务中写入；普通用户最多拥有两个非个人项目。
// 无用户身份的 API Key 保持原有无归属创建路径。
func (s *Service) CreateProject(ctx context.Context, principal auth.Principal, in CreateProjectInput) (Project, error) {
	if principal.Role.IsAdmin() {
		return Project{}, auth.ErrForbidden
	}
	if !principal.HasPermission(auth.ProjectAdmin) {
		return Project{}, auth.ErrForbidden
	}
	if principal.TenantID == "" {
		return Project{}, fmt.Errorf("%w: tenant required", ErrInvalidName)
	}
	name := strings.TrimSpace(in.Name)
	if name == PersonalProjectName {
		return Project{}, fmt.Errorf("%w: %q is reserved", ErrInvalidName, PersonalProjectName)
	}
	p, err := s.newProject(principal.TenantID, name, in.ID, in.Engine)
	if err != nil {
		return Project{}, err
	}
	ownerID := principal.UserID
	if principal.Role.IsSuper() && strings.TrimSpace(in.OwnerUserID) != "" {
		ownerID = strings.TrimSpace(in.OwnerUserID)
	}
	if ownerID == "" {
		if err := s.repo.CreateProject(ctx, p); err != nil {
			return Project{}, err
		}
		return p, nil
	}
	owner, err := s.resolveProjectOwner(ctx, principal, ownerID)
	if err != nil {
		return Project{}, err
	}
	unlock, err := s.projectLocks.Lock(ctx, projectOwnerLockKey(owner.ID))
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	maxProjects := 0
	if owner.Role.IsUser() {
		maxProjects = DefaultMaxNonPersonalProjects
	}
	return s.repo.CreateOwnedProject(ctx, p, owner.ID, maxProjects)
}

// ensureProjectAccess 校验 principal 可操作 projectID。
// Role=user：仅 ProjectIDs（owner 收敛）内放行，即使持有 ProjectAdmin；
// Role=super/admin：租户内全部 + admin 系统项目；
// API Key：ProjectAdmin 为租户内 + admin，否则仅绑定 ProjectIDs。
// §7.2 P1.1：project 中间件已在 ctx 注入解析过的 tenant，命中时免重复点查。
func (s *Service) ensureProjectAccess(ctx context.Context, principal auth.Principal, projectID string) error {
	if principal.TenantID == "" {
		return fmt.Errorf("%w: tenant required", ErrInvalidName)
	}
	if principal.Role.IsSuper() || principal.Role.IsAdmin() || (!principal.Role.IsUser() && principal.HasPermission(auth.ProjectAdmin)) {
		if err := s.ensureTenantMatch(ctx, principal, projectID); err != nil {
			return err
		}
		if auth.CheckProjectAccess(principal, projectID, principal.TenantID, IsSystemProject(projectID)) {
			return nil
		}
		return fmt.Errorf("%w: project %s", ErrCrossProject, projectID)
	}
	if !auth.CheckProjectAccess(principal, projectID, principal.TenantID, IsSystemProject(projectID)) {
		return fmt.Errorf("%w: project %s", ErrCrossProject, projectID)
	}
	return nil
}

// BeginDeleteDatabase 校验归属后将数据库转入 deleting。
func (s *Service) BeginDeleteDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (Database, error) {
	if err := s.ensureProjectAccess(ctx, principal, projectID); err != nil {
		return Database{}, err
	}
	current, err := s.repo.GetDatabase(ctx, projectID, databaseID)
	if err != nil {
		return Database{}, err
	}
	if IsSystemDatabase(current) {
		return Database{}, fmt.Errorf("%w: %s", ErrSystemProtected, databaseID)
	}
	// 可删除的来源是 creating / ready / degraded；deleted 不在来源里，不能再变回可用库。
	from := []DatabaseStatus{DatabaseCreating, DatabaseReady, DatabaseDegraded}
	db, err := s.repo.TransitionDatabase(ctx, current.ID, from, DatabaseDeleting, s.now())
	if err != nil {
		return Database{}, err
	}
	s.InvalidateDatabase(projectID, databaseID)
	_ = s.repo.AppendOperation(ctx, Operation{
		ID:          uuid.NewString(),
		DatabaseID:  db.ID,
		ProjectID:   projectID,
		PrincipalID: principal.Actor(),
		Kind:        "delete",
		Status:      "ok",
		CreatedAt:   s.now(),
	})
	return db, nil
}

// StoragePurger 抽象同步删除平面 B（项目数据库快照/manifest/租约所在前缀）。
type StoragePurger interface {
	DeletePrefix(ctx context.Context, prefix string) error
}

// ProjectFilePurger 是项目单文件模型的删除平面；保留 project files。
type ProjectFilePurger interface {
	PurgeProject(ctx context.Context, projectID string) error
}

// ProjectDataClearer 是删库的首选平面：只清空用户数据库的表、视图与集合元数据，
// 保留同一项目文件里的 KV（__sb_kv_*）等内部表，项目文件与备份也保持可用。
// 实现了它的 purger 优先走这里，不再整体删除项目文件。
type ProjectDataClearer interface {
	ClearProjectData(ctx context.Context, db Database) error
}

// DeleteDatabaseSync 软删并同步清理存储：deleting → 关闭连接 → 清空用户数据（或清理项目文件）→ deleted。
// purger / closer 可为 nil（本地模式无 S3 时只更新 catalog）。
// 产品决策：不走 jobs 异步队列完成本轮清理。
func (s *Service) DeleteDatabaseSync(
	ctx context.Context,
	principal auth.Principal,
	projectID, databaseID string,
	closer func(ctx context.Context, databaseID string) error,
	purger StoragePurger,
) (Database, error) {
	db, err := s.BeginDeleteDatabase(ctx, principal, projectID, databaseID)
	if err != nil {
		return Database{}, err
	}
	if closer != nil {
		if err := closer(ctx, db.ID); err != nil && s.logger != nil {
			s.logger.Warn("catalog: close registry during delete",
				zap.String("database_id", db.ID), zap.Error(err))
		}
	}
	if purger != nil {
		if c, ok := purger.(ProjectDataClearer); ok {
			if err := c.ClearProjectData(ctx, db); err != nil {
				return db, fmt.Errorf("catalog: clear project database: %w", err)
			}
		} else if p, ok := purger.(ProjectFilePurger); ok {
			if err := p.PurgeProject(ctx, db.ProjectID); err != nil {
				return db, fmt.Errorf("catalog: purge project database: %w", err)
			}
		} else if prefix := db.StoragePrefix; prefix != "" {
			if err := purger.DeletePrefix(ctx, prefix); err != nil {
				return db, fmt.Errorf("catalog: sync purge storage prefix %s: %w", prefix, err)
			}
		}
	}
	if err := s.MarkDatabaseDeleted(ctx, db.ID, s.now()); err != nil {
		return db, err
	}
	db.Status = DatabaseDeleted
	return db, nil
}

// SetDatabaseReady 将数据库从 creating 转为 ready。
// 已是 ready 时幂等成功。不从 degraded / deleting / deleted 转出。
func (s *Service) SetDatabaseReady(ctx context.Context, id string) error {
	from := []DatabaseStatus{DatabaseCreating}
	_, err := s.repo.TransitionDatabase(ctx, id, from, DatabaseReady, s.now())
	if err != nil && errors.Is(err, ErrInvalidState) {
		return nil // 已是 ready，或当前状态不允许转出（含 degraded）
	}
	if err == nil {
		// 状态写回成功：低频路径，全量失效兜底（无 projectID 上下文）。
		s.InvalidateAllCatalogCache()
	}
	return err
}

// descriptorHead 探测 descriptor 对象是否存在。objectstore.Client 满足此接口。
type descriptorHead interface {
	Head(ctx context.Context, key string) (objectstore.ObjectInfo, error)
}

// RepairDatabasesOnStartup 在进程启动、没有进行中的创建时修复崩溃残留的 creating 行：
// descriptor 未启用或对象已存在 → ready；对象存储启用但对象不存在 → degraded。
// 不改 degraded / deleting / deleted，不改对象存储内容。
func (s *Service) RepairDatabasesOnStartup(ctx context.Context) error {
	rows, err := s.repo.ListDatabasesByStatuses(ctx, []DatabaseStatus{DatabaseCreating})
	if err != nil {
		return fmt.Errorf("catalog: list databases for startup repair: %w", err)
	}
	var firstErr error
	for _, db := range rows {
		if db.DeletedAt != nil {
			continue
		}
		if err := s.repairStuckCreating(ctx, db); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Service) repairStuckCreating(ctx context.Context, db Database) error {
	if s.descriptor == nil {
		return s.SetDatabaseReady(ctx, db.ID)
	}
	head, ok := s.descriptor.(descriptorHead)
	if !ok {
		if s.logger != nil {
			s.logger.Warn("catalog: descriptor store cannot be probed; leaving creating database",
				zap.String("database_id", db.ID))
		}
		return nil
	}
	key, err := s.keys.DescriptorKey(db.ProjectID, db.ID)
	if err != nil {
		return fmt.Errorf("catalog: descriptor key for %s: %w", db.ID, err)
	}
	if _, err := head.Head(ctx, key); err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return s.SetDatabaseDegraded(ctx, db.ID, err)
		}
		if s.logger != nil {
			s.logger.Warn("catalog: descriptor head failed; leaving creating database",
				zap.String("database_id", db.ID), zap.Error(err))
		}
		return nil
	}
	return s.SetDatabaseReady(ctx, db.ID)
}

// MarkDatabaseDeleted 将数据库从 deleting 转为 deleted 并记录 deleted_at。
// 由 DeleteDatabaseSync 在完成存储清理后调用。幂等：重复调用不报错。
func (s *Service) MarkDatabaseDeleted(ctx context.Context, id string, at time.Time) error {
	// 状态校验：仅 deleting 可转 deleted。若已是 deleted 则幂等成功。
	_, err := s.repo.TransitionDatabase(ctx, id, []DatabaseStatus{DatabaseDeleting}, DatabaseDeleted, at)
	if err != nil {
		if errors.Is(err, ErrInvalidState) {
			// 检查是否已是 deleted（幂等重试）。
			// 直接依赖 TransitionDatabase 的 affected rows 判断：若非 deleting 则忽略。
			s.InvalidateAllCatalogCache()
			return nil
		}
		return err
	}
	if err := s.repo.MarkDeleted(ctx, id, at); err != nil {
		return err
	}
	// 删除是低频操作：无法从 repo 按 ID 反查 projectID，直接全量失效兜底。
	s.InvalidateAllCatalogCache()
	return nil
}

// GetLLMProviders 返回 project 的 LLM 供应商配置（含 CredentialRef，不含密钥原文）。
// 供 llmgateway resolver 调用；密钥解析由独立密钥服务完成。
func (s *Service) GetLLMProviders(ctx context.Context, projectID string) (LLMProviders, error) {
	return s.repo.GetLLMProviders(ctx, projectID)
}

// SetDatabaseDegraded 将数据库标记为 degraded 并记录 cause。
// from 允许所有非终态状态，因为故障可能发生在任意阶段。
func (s *Service) SetDatabaseDegraded(ctx context.Context, id string, cause error) error {
	from := []DatabaseStatus{DatabaseCreating, DatabaseReady}
	_, err := s.repo.TransitionDatabase(ctx, id, from, DatabaseDegraded, s.now())
	if err != nil {
		return err
	}
	s.InvalidateAllCatalogCache()
	if s.logger != nil && cause != nil {
		s.logger.Warn("catalog: database marked degraded", zap.String("database_id", id), zap.String("cause", cause.Error()))
	}
	return nil
}

// UpsertProviderConfig 保存 project 级 LLM provider 配置。
func (s *Service) UpsertProviderConfig(ctx context.Context, principal auth.Principal, cfg LLMProviderConfig) error {
	if err := s.ensureProjectAccess(ctx, principal, cfg.ProjectID); err != nil {
		return err
	}
	now := s.now()
	if cfg.ID == "" {
		cfg.ID = uuid.NewString()
		cfg.CreatedAt = now
	}
	cfg.UpdatedAt = now
	return s.repo.UpsertProviderConfig(ctx, cfg)
}

// ListEnabledProviders 返回 project 已启用的 LLM provider 配置。
func (s *Service) ListEnabledProviders(ctx context.Context, principal auth.Principal, projectID string) ([]LLMProviderConfig, error) {
	if err := s.ensureProjectAccess(ctx, principal, projectID); err != nil {
		return nil, err
	}
	return s.repo.ListEnabledProviders(ctx, projectID)
}

// AppendUsage 批量写入用量事件；不校验单条归属，调用方（usage 服务）负责生成合法事件。
func (s *Service) AppendUsage(ctx context.Context, events []UsageEvent) error {
	return s.repo.AppendUsage(ctx, events)
}

// validateName 校验 tenant/project/database 名称：非空、长度受限、不含路径分隔符。
// 名称仅用于展示与唯一性约束，绝不用作 S3 key（见 KeyBuilder 约束）。
func validateName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is empty", ErrInvalidName)
	}
	if len(name) > nameMaxLen {
		return fmt.Errorf("%w: name exceeds %d bytes", ErrInvalidName, nameMaxLen)
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r < 0x20 {
			return fmt.Errorf("%w: name contains invalid character", ErrInvalidName)
		}
	}
	return nil
}

// validateUserName 在 validateName 之上额外拒绝项目内保留名（"kv"），
// 避免用户库与 kind=kv 内部行的 (project_id, name) 唯一约束冲突。
func validateUserName(name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	if name == KVDatabaseName {
		return fmt.Errorf("%w: %q is reserved", ErrInvalidName, name)
	}
	return nil
}
