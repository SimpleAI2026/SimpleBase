// 文件说明：gofunction_host.go — 云函数数据绑定（simplebase/sdk）的宿主实现
//
// 用法
//
//	NewGofunctionHostFactory(cat, reg, files) func(functionrun.Request) host.Host
//
// 调用架构
//
//	[上游] internal/app（装配时注入 functionrun.Runner）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/app/gofunction_host.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host, godatabase, godatabase/kv, godatabase/sqlguard, internal/catalog, internal/dbbridge, internal/functionrun, internal/objectstore
//
// 主要符号
//
//	type projectHost
//	NewGofunctionHostFactory(cat, reg, files) func(functionrun.Request) host.Host
//	const maxHostRows
//	const maxHostObjectBytes

package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/godatabase/kv"
	"github.com/linkxzhou/SimpleBase/godatabase/registry"
	"github.com/linkxzhou/SimpleBase/godatabase/sqlguard"
	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/dbbridge"
	"github.com/linkxzhou/SimpleBase/internal/functionrun"
	"github.com/linkxzhou/SimpleBase/internal/objectstore"
)

// maxHostRows 是单次 sdk.Query 的返回行上限，防止脚本把整库读进内存。
const maxHostRows = 10000

// maxHostObjectBytes 是单次 sdk.GetObject 的读取上限。
const maxHostObjectBytes = 32 << 20

// projectHost 实现 host.Host：以本次调用的项目与权限访问数据。
//
// 安全约束（见 openspec automation「云函数数据 SDK 绑定」）：
//   - 项目 ID 来自调用上下文，脚本无法指定其他项目；
//   - SQL 经 sqlguard 校验后再执行，只读主体不能写；
//   - 不持有也不返回任何密钥原文。
type projectHost struct {
	projectID  string
	tenantID   string
	databaseID string
	readOnly   bool
	allowRead  bool
	cat        hostCatalog
	reg        dbbridge.RegistryService
	files      objectstore.FileStore
}

// hostCatalog 是数据绑定需要的 catalog 能力子集，便于测试注入。
type hostCatalog interface {
	ResolveProjectTenant(ctx context.Context, projectID string) (string, error)
	GetDatabase(ctx context.Context, principal auth.Principal, projectID, databaseID string) (catalog.Database, error)
	ResolveProjectStorage(ctx context.Context, tenantID, projectID string) (catalog.Database, error)
	GetKVDatabase(ctx context.Context, tenantID, projectID string) (catalog.Database, error)
}

// NewGofunctionHostFactory 返回按请求构造数据绑定的工厂。
// cat/reg 任一为 nil 时返回 nil，表示本实例不提供数据绑定。
func NewGofunctionHostFactory(cat *catalog.Service, reg dbbridge.RegistryService, files objectstore.FileStore) func(functionrun.Request) host.Host {
	if cat == nil || reg == nil {
		return nil
	}
	return newHostFactory(cat, reg, files)
}

// newHostFactory 是工厂的实际构造逻辑；cat 以接口形式接收以便测试替换。
func newHostFactory(cat hostCatalog, reg dbbridge.RegistryService, files objectstore.FileStore) func(functionrun.Request) host.Host {
	return func(req functionrun.Request) host.Host {
		permissions := make(map[auth.Permission]struct{}, len(req.Permissions))
		for _, permission := range req.Permissions {
			permissions[permission] = struct{}{}
		}
		principal := auth.Principal{Permissions: permissions}
		tenantID := ""
		if req.ProjectID != "" {
			if t, err := cat.ResolveProjectTenant(context.Background(), req.ProjectID); err == nil {
				tenantID = t
			}
		}
		return &projectHost{
			projectID:  req.ProjectID,
			tenantID:   tenantID,
			databaseID: req.DatabaseID,
			readOnly:   !principal.HasPermission(auth.DatabaseWrite),
			allowRead:  principal.HasPermission(auth.DatabaseRead),
			cat:        cat,
			reg:        reg,
			files:      files,
		}
	}
}

// ProjectID 返回本次调用所属项目。
func (h *projectHost) ProjectID() string { return h.projectID }

// Query 执行只读 SQL：先过 sqlguard，再取只读租约。
func (h *projectHost) Query(ctx context.Context, stmt string, args []any) (host.Rows, error) {
	if h == nil || h.cat == nil || h.reg == nil {
		return nil, host.ErrHostUnavailable
	}
	if !h.allowRead {
		return nil, host.ErrForbidden
	}
	if err := sqlguard.Validate(stmt, sqlguard.ReadOnly); err != nil {
		return nil, err
	}
	lease, err := h.acquire(ctx, godatabase.ReadOnly)
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	res, err := lease.Handle.Query(ctx, godatabase.Statement{SQL: stmt, Args: args}, maxHostRows)
	if err != nil {
		return nil, err
	}
	return toHostRows(res), nil
}

// Exec 执行写入：只读主体直接拒绝，不降级。
func (h *projectHost) Exec(ctx context.Context, stmt string, args []any) (int64, error) {
	if h != nil && h.readOnly {
		return 0, host.ErrForbidden
	}
	if h == nil || h.cat == nil || h.reg == nil {
		return 0, host.ErrHostUnavailable
	}
	if err := sqlguard.Validate(stmt, sqlguard.WriteAllowed); err != nil {
		return 0, err
	}
	lease, err := h.acquire(ctx, godatabase.ReadWrite)
	if err != nil {
		return 0, err
	}
	defer lease.Release()
	// Handle.Execute 成功后自动触发 NotifyWrite，使订阅端收到变更。
	res, err := lease.Handle.Execute(ctx, godatabase.Statement{SQL: stmt, Args: args})
	if err != nil {
		return 0, err
	}
	return res.RowsAffected, nil
}

// KVGet 读取项目 KV。
func (h *projectHost) KVGet(ctx context.Context, key string) (string, bool, error) {
	if h == nil || h.cat == nil || h.reg == nil {
		return "", false, host.ErrHostUnavailable
	}
	if !h.allowRead {
		return "", false, host.ErrForbidden
	}
	var value string
	found := false
	err := h.withKV(ctx, godatabase.ReadOnly, func(tx *kv.Tx) error {
		raw, err := tx.Str().Get(ctx, key)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if len(raw) > 0 {
			value = string(raw)
			found = true
		}
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return value, found, nil
}

// KVSet 写入项目 KV；ttlSeconds > 0 时设置过期时间。
func (h *projectHost) KVSet(ctx context.Context, key, value string, ttlSeconds int) error {
	if h != nil && h.readOnly {
		return host.ErrForbidden
	}
	if h == nil || h.cat == nil || h.reg == nil {
		return host.ErrHostUnavailable
	}
	var ttlMS *int64
	if ttlSeconds > 0 {
		value := int64(ttlSeconds) * 1000
		ttlMS = &value
	}
	return h.withKV(ctx, godatabase.ReadWrite, func(tx *kv.Tx) error {
		_, err := tx.Str().SetWith(ctx, key, []byte(value), kv.SetOptions{TTLms: ttlMS})
		return err
	})
}

// PutObject 写入项目对象。
func (h *projectHost) PutObject(ctx context.Context, key string, data []byte, contentType string) error {
	if h != nil && h.readOnly {
		return host.ErrForbidden
	}
	if h == nil || h.files == nil {
		return host.ErrHostUnavailable
	}
	if err := objectstore.ValidateFileKey(key); err != nil {
		return err
	}
	_, err := h.files.Put(ctx, objectKey(h.projectID, key), bytes.NewReader(data), int64(len(data)), contentType)
	return err
}

// GetObject 读取项目对象。
func (h *projectHost) GetObject(ctx context.Context, key string) ([]byte, error) {
	if h == nil || h.files == nil {
		return nil, host.ErrHostUnavailable
	}
	if !h.allowRead {
		return nil, host.ErrForbidden
	}
	if err := objectstore.ValidateFileKey(key); err != nil {
		return nil, err
	}
	_, data, err := h.files.Get(ctx, objectKey(h.projectID, key), maxHostObjectBytes)
	return data, err
}

// acquire 解析目标库并取租约。databaseID 为空时用项目存储库。
func (h *projectHost) acquire(ctx context.Context, mode godatabase.AccessMode) (*registry.Lease, error) {
	db, err := h.resolveDatabase(ctx)
	if err != nil {
		return nil, err
	}
	return h.reg.Acquire(ctx, db, mode)
}

func (h *projectHost) resolveDatabase(ctx context.Context) (catalog.Database, error) {
	if h.databaseID != "" {
		return h.cat.GetDatabase(ctx, systemPrincipal(h.projectID), h.projectID, h.databaseID)
	}
	return h.cat.ResolveProjectStorage(ctx, h.tenantID, h.projectID)
}

// withKV 在项目 KV 库上执行一次只读或读写事务。
func (h *projectHost) withKV(ctx context.Context, mode godatabase.AccessMode, fn func(tx *kv.Tx) error) error {
	db, err := h.cat.GetKVDatabase(ctx, h.tenantID, h.projectID)
	if err != nil {
		return err
	}
	lease, err := h.reg.Acquire(ctx, db, mode)
	if err != nil {
		return err
	}
	defer lease.Release()
	store := kv.New(lease.Handle.Conn(), kv.WithOnWrite(lease.Handle.NotifyWrite))
	if mode == godatabase.ReadOnly {
		return store.View(ctx, fn)
	}
	return store.Update(ctx, fn)
}

// systemPrincipal 构造只覆盖本项目的内部主体，供 catalog 校验归属。
func systemPrincipal(projectID string) auth.Principal {
	return auth.Principal{
		ProjectIDs:  map[string]struct{}{projectID: {}},
		Permissions: map[auth.Permission]struct{}{auth.DatabaseRead: {}, auth.DatabaseWrite: {}},
	}
}

// toHostRows 把位置行转为按列名索引的行。
func toHostRows(res godatabase.QueryResult) host.Rows {
	rows := make(host.Rows, 0, len(res.Rows))
	for _, raw := range res.Rows {
		row := make(map[string]any, len(res.Columns))
		for i, col := range res.Columns {
			if i < len(raw) {
				row[col] = raw[i]
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// objectKey 把脚本给的键限定在本项目文件前缀下，防止越权访问其他项目对象。
func objectKey(projectID, key string) string {
	return projectID + "/files/" + key
}
