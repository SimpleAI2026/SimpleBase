// 文件说明：personal_projects.go — 个人项目标识与带所有者项目的事务仓储。
//
// 用法
//
//	repo.CreatePersonalProject(ctx, project, userID)
//	repo.CreateOwnedProject(ctx, project, userID, 2)
//	repo.GetPersonalProject(ctx, userID)
//
// 调用架构
//
//	[上游] internal/catalog.Service
//	         │ 调用本包仓储方法
//	         ▼
//	[本文件] internal/catalog/personal_projects.go
//	         │ 依赖
//	         ▼
//	[下游] database/sql；sys_projects / sys_project_owners / sys_personal_projects
//
// 主要符号
//
//	insertProject / scanProject
//	(r *sqlRepository) CreateOwnedProject
//	(r *sqlRepository) CreatePersonalProject
//	(r *sqlRepository) GetPersonalProject
//	(r *sqlRepository) CountNonPersonalProjects
package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const projectSelectWithPersonal = `p.id, p.tenant_id, p.name, p.database_path, p.created_at, pp.project_id IS NOT NULL`

type projectWriter interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func normalizeProjectPath(p *Project) error {
	if p.DatabasePath != "" || IsSystemProject(p.ID) {
		return nil
	}
	databasePath, err := DatabasePathForProject(p.ID, EngineDuckDB)
	if err != nil {
		return err
	}
	p.DatabasePath = databasePath
	return nil
}

func insertProject(ctx context.Context, db projectWriter, p Project, checkName bool) error {
	if err := normalizeProjectPath(&p); err != nil {
		return err
	}
	var existing string
	err := db.QueryRowContext(ctx, `SELECT id FROM sys_projects WHERE id = ?`, p.ID).Scan(&existing)
	if err == nil {
		return fmt.Errorf("%w: project %s", ErrAlreadyExists, p.ID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if checkName {
		err = db.QueryRowContext(ctx,
			`SELECT id FROM sys_projects WHERE tenant_id = ? AND name = ?`, p.TenantID, p.Name).Scan(&existing)
		if err == nil {
			return fmt.Errorf("%w: project name %q in tenant %s", ErrAlreadyExists, p.Name, p.TenantID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO sys_projects(id, tenant_id, name, database_path, created_at) VALUES(?, ?, ?, ?, ?)`,
		p.ID, p.TenantID, p.Name, p.DatabasePath, p.CreatedAt.UTC())
	if isUniqueViolation(err) {
		return fmt.Errorf("%w: project name %q in tenant %s", ErrAlreadyExists, p.Name, p.TenantID)
	}
	return err
}

func scanProject(row scanner) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.TenantID, &p.Name, &p.DatabasePath, &p.CreatedAt, &p.Personal)
	return p, err
}

func (r *sqlRepository) CreatePersonalProject(ctx context.Context, p Project, ownerUserID string) (Project, error) {
	if ownerUserID == "" {
		return Project{}, fmt.Errorf("%w: personal project owner required", ErrInvalidName)
	}
	if err := normalizeProjectPath(&p); err != nil {
		return Project{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx,
		`SELECT `+projectSelectWithPersonal+`
		 FROM sys_personal_projects pp
		 JOIN sys_projects p ON p.id = pp.project_id
		 WHERE pp.user_id = ?`, ownerUserID)
	existing, err := scanProject(row)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Project{}, err
	}
	if err := insertProject(ctx, tx, p, false); err != nil {
		return Project{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_project_owners(project_id, user_id, created_at) VALUES(?, ?, ?)`,
		p.ID, ownerUserID, p.CreatedAt.UTC()); err != nil {
		return Project{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_personal_projects(user_id, project_id, created_at) VALUES(?, ?, ?)`,
		ownerUserID, p.ID, p.CreatedAt.UTC()); err != nil {
		return Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return Project{}, err
	}
	p.Personal = true
	r.touch(ctx)
	return p, nil
}

func (r *sqlRepository) GetPersonalProject(ctx context.Context, ownerUserID string) (Project, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+projectSelectWithPersonal+`
		 FROM sys_personal_projects pp
		 JOIN sys_projects p ON p.id = pp.project_id
		 WHERE pp.user_id = ?`, ownerUserID)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, fmt.Errorf("%w: personal project for user %s", ErrNotFound, ownerUserID)
	}
	return p, err
}

func (r *sqlRepository) CreateOwnedProject(ctx context.Context, p Project, ownerUserID string, maxNonPersonal int) (Project, error) {
	if ownerUserID == "" {
		return Project{}, fmt.Errorf("%w: project owner required", ErrInvalidName)
	}
	if err := normalizeProjectPath(&p); err != nil {
		return Project{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	if maxNonPersonal > 0 {
		count, err := countNonPersonalProjects(ctx, tx, ownerUserID)
		if err != nil {
			return Project{}, err
		}
		if count >= maxNonPersonal {
			return Project{}, fmt.Errorf("%w: user %s has %d projects", ErrProjectQuotaExceeded, ownerUserID, count)
		}
	}
	if err := insertProject(ctx, tx, p, true); err != nil {
		return Project{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_project_owners(project_id, user_id, created_at) VALUES(?, ?, ?)`,
		p.ID, ownerUserID, p.CreatedAt.UTC()); err != nil {
		return Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return Project{}, err
	}
	r.touch(ctx)
	return p, nil
}

func (r *sqlRepository) CountNonPersonalProjects(ctx context.Context, ownerUserID string) (int, error) {
	return countNonPersonalProjects(ctx, r.db, ownerUserID)
}

func countNonPersonalProjects(ctx context.Context, db projectWriter, ownerUserID string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*)
		 FROM sys_project_owners o
		 JOIN sys_projects p ON p.id = o.project_id
		 LEFT JOIN sys_personal_projects pp ON pp.project_id = o.project_id
		 WHERE o.user_id = ? AND pp.project_id IS NULL AND p.id <> ?`,
		ownerUserID, ReservedSystemProjectID).Scan(&count)
	return count, err
}
