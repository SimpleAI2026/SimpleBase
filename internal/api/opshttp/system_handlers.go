// 文件说明：system_handlers.go — internal/api/opshttp 的系统库相关 handler（指标 / 日志 / 设置 / LLM 设置 / 限频规则）
//
// 用法
//
//	mh := opshttp.NewMetricsHandler(store)                       // GET /metrics/summary、/metrics/trend
//	lh := opshttp.NewLogsHandler(store)                          // /logs*
//	seth := opshttp.NewProjectSettingsHandler(store)             // /settings（项目 / 全局）
//	rlh := opshttp.NewRateLimitHandler(store, svc, routeExists, writable, audit) // /rate-limits
//
// 调用架构
//
//	[上游] internal/api（routes_v1.go 的 mountObservabilityRoutesV1 / mountSystemRoutes）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/opshttp/system_handlers.go
//	         │ 依赖
//	         ▼
//	[下游] api/httpkit, auth, config, ratelimit, systemdb
//	[同包] constructors.go, helpers_test.go, quota_audit_handler.go, rate_limit_handler_test.go, storage_settings_handler.go
//	[关键引用] RateLimitHandler ← internal/api/routes_v1.go
//
// 主要符号
//
//	type metricsHandler / logsHTTPHandler / settingsHandler / llmSessionHandler
//	type RateLimitRuleStore interface{…}；type RateLimitService interface{…}
//	type RateLimitHandler struct{…}；func NewRateLimitHandler(...)
//	(h *RateLimitHandler) Get / Put / Remove

package opshttp

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

type metricsHandler struct{ store *systemdb.Store }

func (h *metricsHandler) Summary(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	sum, err := h.store.MetricsSummaryCached(c.Request().Context(), pc.ID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, sum)
}

func (h *metricsHandler) Trend(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	days := 7
	if s := c.QueryParam("days"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			days = n
		}
	}
	points, err := h.store.MetricsTrendCached(c.Request().Context(), pc.ID, days)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"points": points})
}

type logsHTTPHandler struct{ store *systemdb.Store }

func (h *logsHTTPHandler) List(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	q := systemdb.LogQuery{ProjectID: pc.ID, Level: c.QueryParam("level"), Q: c.QueryParam("q")}
	if s := c.QueryParam("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			q.Limit = n
		}
	}
	if s := c.QueryParam("from"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			q.From = t
		}
	}
	if s := c.QueryParam("to"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			q.To = t
		}
	}
	events, err := h.store.QueryLogs(c.Request().Context(), q)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"events": events})
}

func (h *logsHTTPHandler) Stats(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	from, to, err := logTimeWindow(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	items, err := h.store.LogStats(c.Request().Context(), pc.ID, c.QueryParam("group_by"), from, to)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items})
}

func (h *logsHTTPHandler) Export(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	from, to, err := logTimeWindow(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	events, err := h.store.ExportLogs(c.Request().Context(), systemdb.LogQuery{ProjectID: pc.ID, Level: c.QueryParam("level"), Q: c.QueryParam("q"), From: from, To: to})
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	c.Response().Header().Set(echo.HeaderContentType, "text/csv; charset=utf-8")
	c.Response().Header().Set("Content-Disposition", `attachment; filename="logs.csv"`)
	c.Response().WriteHeader(http.StatusOK)
	writer := csv.NewWriter(c.Response())
	_ = writer.Write([]string{"id", "project_id", "level", "logger", "message", "fields_json", "request_id", "occurred_at"})
	for _, event := range events {
		_ = writer.Write([]string{event.ID, event.ProjectID, event.Level, event.Logger, event.Message, event.FieldsJSON, event.RequestID, event.OccurredAt.UTC().Format(time.RFC3339Nano)})
	}
	writer.Flush()
	return writer.Error()
}

func logTimeWindow(c echo.Context) (time.Time, time.Time, error) {
	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	var err error
	if value := c.QueryParam("from"); value != "" {
		from, err = time.Parse(time.RFC3339, value)
	}
	if err == nil && c.QueryParam("to") != "" {
		to, err = time.Parse(time.RFC3339, c.QueryParam("to"))
	}
	if err != nil || from.After(to) || to.Sub(from) > 30*24*time.Hour {
		return time.Time{}, time.Time{}, httpkit.BadRequest(c, "invalid time window; maximum is 30 days")
	}
	return from, to, nil
}

func (h *logsHTTPHandler) GetRetention(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	r, err := h.store.GetRetention(c.Request().Context(), pc.ID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"scope": r.Scope, "keep_days": r.KeepDays, "updated_at": r.UpdatedAt})
}

func (h *logsHTTPHandler) PutRetention(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	var body struct {
		KeepDays int `json:"keep_days"`
	}
	if err := c.Bind(&body); err != nil {
		return httpkit.WriteError(c, err)
	}
	if err := h.store.PutRetention(c.Request().Context(), pc.ID, body.KeepDays); err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"keep_days": body.KeepDays})
}

type settingsHandler struct{ store *systemdb.Store }

func (h *settingsHandler) GetProject(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	rows, err := h.store.ListProjectSettings(c.Request().Context(), pc.ID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"settings": rows})
}

func (h *settingsHandler) PutProject(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	var body struct {
		Key       string `json:"key"`
		ValueJSON string `json:"value_json"`
	}
	if err := c.Bind(&body); err != nil {
		return httpkit.WriteError(c, err)
	}
	if body.Key == "" {
		return httpkit.WriteError(c, echo.NewHTTPError(http.StatusBadRequest, "key is required"))
	}
	if err := h.store.PutProjectSetting(c.Request().Context(), pc.ID, body.Key, body.ValueJSON); err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

func (h *settingsHandler) GetGlobal(c echo.Context) error {
	rows, err := h.store.ListGlobalSettings(c.Request().Context())
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"settings": rows})
}

func (h *settingsHandler) PutGlobal(c echo.Context) error {
	if _, ok := httpkit.PrincipalFromContext(c.Request().Context()); !ok {
		return httpkit.WriteError(c, auth.ErrMissingCredentials)
	}
	var body struct {
		Key       string `json:"key"`
		ValueJSON string `json:"value_json"`
	}
	if err := c.Bind(&body); err != nil {
		return httpkit.WriteError(c, err)
	}
	if body.Key == "" {
		return httpkit.WriteError(c, echo.NewHTTPError(http.StatusBadRequest, "key is required"))
	}
	if err := h.store.PutGlobalSetting(c.Request().Context(), body.Key, body.ValueJSON); err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

type llmSessionHandler struct{ store *systemdb.Store }

// GetSettings 返回项目模型配置。api_key 只回掩码，原文不出网。
func (h *llmSessionHandler) GetSettings(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	st, err := h.store.GetLLMSettings(c.Request().Context(), pc.ID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"default_provider": st.DefaultProvider,
		"default_model":    st.DefaultModel,
		"base_url":         st.BaseURL,
		"api_key_masked":   systemdb.MaskSecretValue(st.APIKey),
		"has_api_key":      st.APIKey != "",
		"temperature":      st.Temperature,
		"max_tokens":       st.MaxTokens,
	})
}

func (h *llmSessionHandler) PutSettings(c echo.Context) error {
	pc, err := httpkit.RequireProject(c)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	var body struct {
		DefaultProvider string   `json:"default_provider"`
		DefaultModel    string   `json:"default_model"`
		APIKey          string   `json:"api_key"`
		BaseURL         string   `json:"base_url"`
		Temperature     *float64 `json:"temperature"`
		MaxTokens       *int     `json:"max_tokens"`
	}
	if err := c.Bind(&body); err != nil {
		return httpkit.WriteError(c, err)
	}
	st := systemdb.LLMSettings{
		ProjectID:       pc.ID,
		DefaultProvider: body.DefaultProvider,
		DefaultModel:    body.DefaultModel,
		APIKey:          body.APIKey,
		BaseURL:         body.BaseURL,
		Temperature:     0.7,
		MaxTokens:       1024,
	}
	if body.Temperature != nil {
		st.Temperature = *body.Temperature
	}
	if body.MaxTokens != nil {
		st.MaxTokens = *body.MaxTokens
	}
	if err := h.store.PutLLMSettings(c.Request().Context(), st); err != nil {
		return httpkit.WriteError(c, err)
	}
	saved, err := h.store.GetLLMSettings(c.Request().Context(), pc.ID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"default_provider": saved.DefaultProvider,
		"default_model":    saved.DefaultModel,
		"base_url":         saved.BaseURL,
		"api_key_masked":   systemdb.MaskSecretValue(saved.APIKey),
		"has_api_key":      saved.APIKey != "",
		"temperature":      saved.Temperature,
		"max_tokens":       saved.MaxTokens,
	})
}

// ───────────────────────── 限频规则（按 API × 调用令牌） ─────────────────────────
// 用法与调用架构见本文件头；路由在 api/routes_v1.go 的 mountSystemRoutes：
//   GET/PUT/DELETE /v1/projects/:projectID/rate-limits

// RateLimitRuleStore 是限频规则的持久化端口（由 *systemdb.Store 满足）。
type RateLimitRuleStore interface {
	ListProjectRateLimitRules(ctx context.Context, projectID string) ([]systemdb.RateLimitRule, error)
	UpsertRateLimitRule(ctx context.Context, rule systemdb.RateLimitRule) (systemdb.RateLimitRule, error)
	DeleteRateLimitRule(ctx context.Context, projectID, method, path string) error
}

// RateLimitService 是限频服务的窄接口（由 *ratelimit.Service 满足）。
type RateLimitService interface {
	Enabled() bool
	Defaults() ratelimit.Limit
	Put(rule ratelimit.Rule)
	Delete(k ratelimit.APIKey)
}

// RateLimitHandler 提供项目级单 API 限频规则的读写接口。
type RateLimitHandler struct {
	store       RateLimitRuleStore
	svc         RateLimitService
	routeExists func(method, path string) bool
	writable    bool
	audit       httpkit.AuditService
}

// NewRateLimitHandler 构造 handler。routeExists 用于校验 path 是真实存在的路由模板；
// writable=false 时写操作返回 503。
func NewRateLimitHandler(store RateLimitRuleStore, svc RateLimitService, routeExists func(method, path string) bool, writable bool, audit httpkit.AuditService) *RateLimitHandler {
	return &RateLimitHandler{store: store, svc: svc, routeExists: routeExists, writable: writable, audit: audit}
}

// rateLimitRuleDTO 是单条规则的对外形状。
type rateLimitRuleDTO struct {
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	PerSecond int       `json:"per_second"`
	PerMinute int       `json:"per_minute"`
	UpdatedAt time.Time `json:"updated_at"`
}

// rateLimitLimitDTO 是一组限频值。
type rateLimitLimitDTO struct {
	PerSecond int `json:"per_second"`
	PerMinute int `json:"per_minute"`
}

// rateLimitsDTO 是 GET 响应：开关、默认值、可配置上限、项目规则与当前主体管理能力。
type rateLimitsDTO struct {
	Enabled   bool               `json:"enabled"`
	Defaults  rateLimitLimitDTO  `json:"defaults"`
	Max       rateLimitLimitDTO  `json:"max"`
	Rules     []rateLimitRuleDTO `json:"rules"`
	CanManage bool               `json:"can_manage"`
}

// Get 返回当前项目的限频配置。
func (h *RateLimitHandler) Get(c echo.Context) error {
	projectID := c.Param("projectID")
	rules, err := h.store.ListProjectRateLimitRules(c.Request().Context(), projectID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	defaults := h.svc.Defaults()
	principal, _ := httpkit.PrincipalFromContext(c.Request().Context())
	dto := rateLimitsDTO{
		Enabled:   h.svc.Enabled(),
		Defaults:  rateLimitLimitDTO{PerSecond: defaults.PerSecond, PerMinute: defaults.PerMinute},
		Max:       rateLimitLimitDTO{PerSecond: config.RateLimitAPIMaxPerSecond, PerMinute: config.RateLimitAPIMaxPerMinute},
		Rules:     make([]rateLimitRuleDTO, 0, len(rules)),
		CanManage: h.writable && principal.HasPermission(auth.ProjectAdmin),
	}
	for _, rule := range rules {
		dto.Rules = append(dto.Rules, ruleDTO(rule))
	}
	return c.JSON(http.StatusOK, dto)
}

func ruleDTO(rule systemdb.RateLimitRule) rateLimitRuleDTO {
	return rateLimitRuleDTO{
		Method: rule.Method, Path: rule.Path, PerSecond: rule.PerSecond, PerMinute: rule.PerMinute, UpdatedAt: rule.UpdatedAt,
	}
}

// putRateLimitBody 是 PUT 请求体。
type putRateLimitBody struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	PerSecond int    `json:"per_second"`
	PerMinute int    `json:"per_minute"`
}

// Put 写入（upsert）一条规则；写库成功后同步限频服务缓存，立即生效。
func (h *RateLimitHandler) Put(c echo.Context) error {
	if !h.writable {
		return httpkit.WriteError(c, h.errWriterUnavailable(c))
	}
	var body putRateLimitBody
	if err := c.Bind(&body); err != nil {
		return httpkit.WriteError(c, err)
	}
	body.Method = strings.ToUpper(strings.TrimSpace(body.Method))
	body.Path = strings.TrimSpace(body.Path)
	if err := h.validate(c, body.Method, body.Path, body.PerSecond, body.PerMinute); err != nil {
		return httpkit.WriteError(c, err)
	}
	projectID := c.Param("projectID")
	principal, _ := httpkit.PrincipalFromContext(c.Request().Context())
	saved, err := h.store.UpsertRateLimitRule(c.Request().Context(), systemdb.RateLimitRule{
		ProjectID: projectID, Method: body.Method, Path: body.Path,
		PerSecond: body.PerSecond, PerMinute: body.PerMinute, UpdatedBy: rateLimitActor(principal),
	})
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	h.svc.Put(ratelimit.Rule{
		APIKey:    ratelimit.APIKey{ProjectID: projectID, Method: saved.Method, Path: saved.Path},
		Limit:     ratelimit.Limit{PerSecond: saved.PerSecond, PerMinute: saved.PerMinute},
		UpdatedAt: saved.UpdatedAt,
	})
	httpkit.RecordAudit(c, h.audit, "rate_limit.put", projectID, "ok",
		saved.Method+" "+saved.Path+" "+strconv.Itoa(saved.PerSecond)+"/"+strconv.Itoa(saved.PerMinute))
	return c.JSON(http.StatusOK, ruleDTO(saved))
}

// Remove 删除一条规则（恢复默认值）；不存在时幂等。
func (h *RateLimitHandler) Remove(c echo.Context) error {
	if !h.writable {
		return httpkit.WriteError(c, h.errWriterUnavailable(c))
	}
	method := strings.ToUpper(strings.TrimSpace(c.QueryParam("method")))
	path := strings.TrimSpace(c.QueryParam("path"))
	if err := h.validateRoute(c, method, path); err != nil {
		return httpkit.WriteError(c, err)
	}
	projectID := c.Param("projectID")
	if err := h.store.DeleteRateLimitRule(c.Request().Context(), projectID, method, path); err != nil {
		return httpkit.WriteError(c, err)
	}
	h.svc.Delete(ratelimit.APIKey{ProjectID: projectID, Method: method, Path: path})
	httpkit.RecordAudit(c, h.audit, "rate_limit.delete", projectID, "ok", method+" "+path)
	return c.NoContent(http.StatusNoContent)
}

// errWriterUnavailable 返回只读实例的写拒绝（与 godatabase.ErrWriterUnavailable 相同的状态码与 code，
// 本包不直接依赖 godatabase）。
func (h *RateLimitHandler) errWriterUnavailable(c echo.Context) error {
	return httpkit.NewAPIError(http.StatusServiceUnavailable, "writer_unavailable", "this instance is not writable", httpkit.RequestID(c))
}

func (h *RateLimitHandler) validateRoute(c echo.Context, method, path string) error {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return httpkit.BadRequest(c, "method must be one of GET/POST/PUT/PATCH/DELETE")
	}
	if path == "" || !strings.HasPrefix(path, "/") {
		return httpkit.BadRequest(c, "path must be an absolute route template")
	}
	if h.routeExists != nil && !h.routeExists(method, path) {
		return httpkit.BadRequest(c, "path is not a known project API route template")
	}
	return nil
}

// validate 校验 method、路由模板存在性、数值范围（与前端共用同一口径）。
func (h *RateLimitHandler) validate(c echo.Context, method, path string, perSecond, perMinute int) error {
	if err := h.validateRoute(c, method, path); err != nil {
		return err
	}
	if perSecond <= 0 || perSecond > config.RateLimitAPIMaxPerSecond {
		return httpkit.BadRequest(c, "per_second must be a positive integer within the allowed range")
	}
	if perMinute <= 0 || perMinute > config.RateLimitAPIMaxPerMinute {
		return httpkit.BadRequest(c, "per_minute must be a positive integer within the allowed range")
	}
	if perMinute < perSecond {
		return httpkit.BadRequest(c, "per_minute must not be less than per_second")
	}
	return nil
}

// rateLimitActor 返回审计用的操作人标识（只含 ID，不含密钥）。
func rateLimitActor(p auth.Principal) string {
	if p.APIKeyID != "" {
		return "key:" + p.APIKeyID
	}
	if p.UserID != "" {
		return "user:" + p.UserID
	}
	return ""
}
