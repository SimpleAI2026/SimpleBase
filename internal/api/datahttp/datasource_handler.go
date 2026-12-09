// 文件说明：datasource_handler.go — 外部 SQL 数据源的挂接管理与 SQL 执行入口
// （add-row-rules-remote-databases-and-vectors 第二章）
//
// 用法
//
//	h := datahttp.NewDataSourceHandler(svc, limits)
//	管理（project:admin）：
//	  GET    /v1/projects/:projectID/data-sources
//	  POST   /v1/projects/:projectID/data-sources
//	  POST   /v1/projects/:projectID/data-sources/probe
//	  DELETE /v1/projects/:projectID/data-sources/:dataSourceID
//	SQL（database:read / database:write）：
//	  POST /v1/projects/:projectID/data-sources/:dataSourceID/query
//	  POST /v1/projects/:projectID/data-sources/:dataSourceID/execute
//
// 调用架构
//
//	[上游] internal/api（路由）
//	         │ 调用本文件
//	         ▼
//	[本文件] internal/api/datahttp/datasource_handler.go
//	         │ 依赖
//	         ▼
//	[下游] internal/datasource（挂接 / 拨号 / 守卫）、internal/api/httpkit
//
// 主要符号
//
//	type DataSourceHandler struct{…}
//	NewDataSourceHandler / List / Attach / Probe / Detach / Query / Execute
package datahttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/datasource"
)

// DataSourceLimits 是外部数据源 SQL 的资源上限。
type DataSourceLimits struct {
	QueryTimeout time.Duration
	MaxQueryRows int
	MaxSQLBytes  int
}

// DefaultDataSourceLimits 是未配置时的默认上限。
func DefaultDataSourceLimits() DataSourceLimits {
	return DataSourceLimits{
		QueryTimeout: datasource.DefaultStatementTimeout,
		MaxQueryRows: datasource.DefaultMaxRows,
		MaxSQLBytes:  1 << 20,
	}
}

// DataSourceHandler 处理外部数据源的挂接与 SQL 执行。
type DataSourceHandler struct {
	svc    *datasource.Service
	limits DataSourceLimits
	audit  httpkit.AuditService
}

// NewDataSourceHandler 构造 handler。
func NewDataSourceHandler(svc *datasource.Service, limits DataSourceLimits) *DataSourceHandler {
	if limits.QueryTimeout <= 0 || limits.MaxQueryRows <= 0 || limits.MaxSQLBytes <= 0 {
		limits = DefaultDataSourceLimits()
	}
	return &DataSourceHandler{svc: svc, limits: limits}
}

// WithAudit 注入审计服务（记录挂接 / 移除，不记密码）。
func (h *DataSourceHandler) WithAudit(rec httpkit.AuditService) *DataSourceHandler {
	h.audit = rec
	return h
}

// List: GET /v1/projects/:projectID/data-sources（项目管理员）。
func (h *DataSourceHandler) List(c echo.Context) error {
	items, err := h.svc.List(c.Request().Context(), httpkit.ProjectID(c))
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	views := make([]map[string]any, 0, len(items))
	for _, ds := range items {
		views = append(views, ds.PublicView())
	}
	return c.JSON(http.StatusOK, map[string]any{"items": views})
}

type attachDataSourceRequest struct {
	Kind          string `json:"kind"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Database      string `json:"database"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	CredentialRef string `json:"credential_ref"`
	ReadOnly      *bool  `json:"read_only"`
}

// Attach: POST /v1/projects/:projectID/data-sources（项目管理员）。
// 响应不回显密码或完整 DSN。
func (h *DataSourceHandler) Attach(c echo.Context) error {
	rid := httpkit.RequestID(c)
	var req attachDataSourceRequest
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	ds, err := h.svc.Attach(c.Request().Context(), httpkit.ProjectID(c), datasource.AttachInput{
		Kind:          datasource.Kind(strings.TrimSpace(req.Kind)),
		Host:          req.Host,
		Port:          req.Port,
		Database:      req.Database,
		Username:      req.Username,
		Password:      req.Password,
		CredentialRef: req.CredentialRef,
		ReadOnly:      req.ReadOnly,
	})
	if err != nil {
		return h.attachError(c, err, rid)
	}
	if h.audit != nil {
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{
			ProjectID:   httpkit.ProjectID(c),
			PrincipalID: httpkit.PrincipalOf(c).Actor(),
			Kind:        "config_change",
			RequestID:   rid,
			Status:      "ok",
			Detail:      "datasource.attach kind=" + string(ds.Kind) + " read_only=" + boolText(ds.ReadOnly),
		})
	}
	return c.JSON(http.StatusCreated, ds.PublicView())
}

// Probe: POST /v1/projects/:projectID/data-sources/probe（项目管理员）。
// 只验证连接并列举数据库，不写入数据源目录或凭据。
func (h *DataSourceHandler) Probe(c echo.Context) error {
	rid := httpkit.RequestID(c)
	var req attachDataSourceRequest
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	databases, err := h.svc.ProbeDatabases(c.Request().Context(), httpkit.ProjectID(c), datasource.AttachInput{
		Kind:          datasource.Kind(strings.TrimSpace(req.Kind)),
		Host:          req.Host,
		Port:          req.Port,
		Database:      req.Database,
		Username:      req.Username,
		Password:      req.Password,
		CredentialRef: req.CredentialRef,
		ReadOnly:      req.ReadOnly,
	})
	if err != nil {
		return h.attachError(c, err, rid)
	}
	return c.JSON(http.StatusOK, map[string]any{"databases": databases, "request_id": rid})
}

func (h *DataSourceHandler) attachError(c echo.Context, err error, rid string) error {
	switch {
	case errors.Is(err, datasource.ErrInvalidKind), errors.Is(err, datasource.ErrInvalidSettings):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "datasource_invalid", "invalid data source settings", rid))
	case errors.Is(err, datasource.ErrMissingSecret):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "datasource_password_required", "password is required", rid))
	case errors.Is(err, datasource.ErrLimitReached):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusConflict, "datasource_limit_reached", "project data source limit reached", rid))
	case errors.Is(err, datasource.ErrHostNotAllowed):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "datasource_host_denied", "data source host is not allowed", rid))
	case errors.Is(err, datasource.ErrProbeFailed):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "datasource_probe_failed", "could not connect to data source", rid))
	default:
		return httpkit.WriteError(c, err)
	}
}

// Detach: DELETE /v1/projects/:projectID/data-sources/:dataSourceID（项目管理员）。
func (h *DataSourceHandler) Detach(c echo.Context) error {
	rid := httpkit.RequestID(c)
	if err := h.svc.Detach(c.Request().Context(), httpkit.ProjectID(c), c.Param("dataSourceID")); err != nil {
		if errors.Is(err, datasource.ErrNotFound) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusNotFound, "datasource_not_found", "data source not found", rid))
		}
		return httpkit.WriteError(c, err)
	}
	if h.audit != nil {
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{
			ProjectID:   httpkit.ProjectID(c),
			PrincipalID: httpkit.PrincipalOf(c).Actor(),
			Kind:        "config_change",
			RequestID:   rid,
			Status:      "ok",
			Detail:      "datasource.detach id=" + c.Param("dataSourceID"),
		})
	}
	return c.NoContent(http.StatusNoContent)
}

type dataSourceSQLRequest struct {
	SQL    string        `json:"sql"`
	Params []interface{} `json:"params,omitempty"`
}

// Query: POST .../data-sources/:dataSourceID/query（只读）。
func (h *DataSourceHandler) Query(c echo.Context) error {
	return h.run(c, datasource.IntentReadOnly)
}

// Execute: POST .../data-sources/:dataSourceID/execute（写；read_only 数据源拒绝）。
func (h *DataSourceHandler) Execute(c echo.Context) error {
	return h.run(c, datasource.IntentWrite)
}

func (h *DataSourceHandler) run(c echo.Context, intent datasource.Intent) error {
	rid := httpkit.RequestID(c)
	var req dataSourceSQLRequest
	if err := httpkit.DecodeJSONBody(c, &req, false); err != nil {
		return httpkit.WriteError(c, err)
	}
	req.SQL = strings.TrimSpace(req.SQL)
	if req.SQL == "" {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "sql required"))
	}
	if len(req.SQL) > h.limits.MaxSQLBytes {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusRequestEntityTooLarge, "sql_too_large", "sql exceeds the maximum size", rid))
	}
	ds, err := h.svc.Get(c.Request().Context(), httpkit.ProjectID(c), c.Param("dataSourceID"))
	if err != nil {
		if errors.Is(err, datasource.ErrNotFound) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusNotFound, "datasource_not_found", "data source not found", rid))
		}
		return httpkit.WriteError(c, err)
	}
	if intent == datasource.IntentWrite && ds.ReadOnly {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "datasource_read_only", "data source is read-only", rid))
	}
	if err := datasource.ValidateSQL(ds.Kind, req.SQL, intent, ds.ReadOnly); err != nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "sql_not_allowed", "sql is not allowed on this data source", rid))
	}
	conn, err := h.svc.Dial(c.Request().Context(), ds)
	if err != nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "datasource_unavailable", "could not connect to data source", rid))
	}
	defer conn.Release()
	ctx, cancel := context.WithTimeout(c.Request().Context(), h.limits.QueryTimeout)
	defer cancel()
	rows, err := conn.QueryContext(ctx, req.SQL, req.Params...)
	if err != nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "datasource_query_failed", "data source rejected the statement", rid))
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	items := make([]map[string]any, 0)
	for rows.Next() {
		if len(items) >= h.limits.MaxQueryRows {
			break
		}
		values := make([]interface{}, len(columns))
		pointers := make([]interface{}, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "datasource_query_failed", "could not read data source row", rid))
		}
		item := make(map[string]any, len(columns))
		for i, column := range columns {
			item[column] = normalizeSQLValue(values[i])
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "datasource_query_failed", "data source query failed", rid))
	}
	return c.JSON(http.StatusOK, map[string]any{
		"rows":       items,
		"row_count":  len(items),
		"truncated":  len(items) >= h.limits.MaxQueryRows,
		"request_id": rid,
	})
}

// normalizeSQLValue 把驱动返回的 []byte 转成字符串，其余原样返回，保证 JSON 可编码。
func normalizeSQLValue(v interface{}) interface{} {
	switch value := v.(type) {
	case []byte:
		return string(value)
	case time.Time:
		return value.UTC().Format(time.RFC3339Nano)
	case json.RawMessage:
		return string(value)
	default:
		return v
	}
}

// boolText 输出审计用布尔文本。
func boolText(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// Metadata: GET .../data-sources/:dataSourceID/schema（只读表/列浏览）。
func (h *DataSourceHandler) Metadata(c echo.Context) error {
	rid := httpkit.RequestID(c)
	ds, err := h.svc.Get(c.Request().Context(), httpkit.ProjectID(c), c.Param("dataSourceID"))
	if err != nil {
		if errors.Is(err, datasource.ErrNotFound) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusNotFound, "datasource_not_found", "data source not found", rid))
		}
		return httpkit.WriteError(c, err)
	}
	tables, err := h.svc.Metadata(c.Request().Context(), ds)
	if err != nil {
		if errors.Is(err, datasource.ErrMetadataUnsupported) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "engine_capability_unsupported", "metadata browsing is unsupported for this data source", rid))
		}
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "datasource_metadata_failed", "could not read data source metadata", rid))
	}
	if tables == nil {
		tables = []datasource.DataSourceTable{}
	}
	return c.JSON(http.StatusOK, map[string]any{"tables": tables, "request_id": rid})
}
