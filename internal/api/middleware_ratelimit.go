// 文件说明：middleware_ratelimit.go — 统一令牌桶限流（§8.1.6 重构：分阶段、可选键、/** 前缀匹配、max_buckets fail-open）
//
// 用法
//
//	newRateLimiter(cfg, metrics).middleware(stage)  // stage = preAuthStage / postAuthStage
//	(l *rateLimiter) allow(key, rule) time.Duration // loginGuard 复用同一令牌桶
//	apiRateLimitMiddleware(svc, metrics, exemptSSE) // 按 API × 调用令牌限频（认证之后挂载）
package api

import (
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/observability"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
)

// rateLimitStage 限流阶段（§8.1.6）：pre_auth 全局挂载（认证前，只跑 key=ip 的规则）；
// post_auth 挂在 /v1 与 /go 组的 authMW 之后（跑 principal/project 维度规则）。
type rateLimitStage int

const (
	preAuthStage  rateLimitStage = iota
	postAuthStage rateLimitStage = iota
)

// rateLimiter 是路径规则限流器：桶存储委托给 ratelimit.Store（与按 API 限频共用一个 Store）。
type rateLimiter struct {
	cfg     config.RateLimitConfig
	metrics *observability.Metrics
	store   *ratelimit.Store
}

func newRateLimiter(cfg config.RateLimitConfig, metrics *observability.Metrics) *rateLimiter {
	return newRateLimiterWithStore(cfg, metrics, ratelimit.NewStore(cfg.MaxBuckets, nil))
}

// newRateLimiterWithStore 用已有 Store 构造路径规则限流器（与 API 限频共享桶存储时使用）。
func newRateLimiterWithStore(cfg config.RateLimitConfig, metrics *observability.Metrics, store *ratelimit.Store) *rateLimiter {
	return &rateLimiter{cfg: cfg, metrics: metrics, store: store}
}

// ruleMatches 判定规则是否命中路径。支持两种模式：
//   - 以 /** 结尾：前缀匹配（去掉 /** 后路径前缀一致即命中；
//     前缀本身或其子路径都命中，但跨段错拼（/golang vs /go/**）不命中）；
//   - 其余：path.Match 通配（* 不跨 /）。
func ruleMatches(match, reqPath string) bool {
	if strings.HasSuffix(match, "/**") {
		prefix := strings.TrimSuffix(match, "/**")
		return reqPath == prefix || strings.HasPrefix(reqPath, prefix+"/")
	}
	matched, err := path.Match(match, reqPath)
	return err == nil && matched
}

// ruleKeyIsIP 判定规则是否属于 pre_auth 阶段：key=ip，以及未配置 key 的
// legacy 规则（向后兼容：两阶段都执行；principal 未认证时退化为 ip 维度）。
func ruleKeyIsIP(rule config.RateLimitRule) bool {
	return rule.Key == config.RateLimitKeyIP || rule.Key == ""
}

func (l *rateLimiter) middleware(stage rateLimitStage) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !l.cfg.Enabled || (l.cfg.ExemptSSE && isSSERequest(c)) {
				return next(c)
			}
			for _, rule := range l.cfg.Rules {
				if stage == preAuthStage && !ruleKeyIsIP(rule) {
					continue
				}
				if stage == postAuthStage && ruleKeyIsIP(rule) {
					continue
				}
				if !ruleMatches(rule.Match, c.Request().URL.Path) {
					continue
				}
				retry := l.allow(l.key(c, rule), rule)
				if retry > 0 {
					c.Response().Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
					if l.metrics != nil {
						l.metrics.APIRateLimited.WithLabelValues(rule.Match).Inc()
					}
					return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusTooManyRequests, "rate_limited", "rate limit exceeded", httpkit.RequestID(c)))
				}
				break
			}
			return next(c)
		}
	}
}

// principalToken 返回调用令牌标识：优先 API Key ID，其次登录用户 ID，都没有时退化为客户端 IP。
// 路径规则限流的 principal 维度与按 API 限频共用同一口径。
func principalToken(c echo.Context) (principalID, ip string) {
	ip = c.RealIP()
	principal := httpkit.PrincipalOf(c)
	principalID = principal.APIKeyID
	if principalID == "" {
		principalID = principal.UserID
	}
	return principalID, ip
}

// key 按规则的 key 维度构造桶键。principal 取 APIKeyID/UserID，未认证退化为 ip。
func (l *rateLimiter) key(c echo.Context, rule config.RateLimitRule) string {
	principalID, ip := principalToken(c)
	project := projectFromPath(c.Request().URL.Path)

	var identity string
	switch rule.Key {
	case config.RateLimitKeyIP:
		identity = ip
	case config.RateLimitKeyPrincipal:
		if principalID == "" {
			identity = ip
		} else {
			identity = principalID
		}
	case config.RateLimitKeyProject:
		identity = project
	default: // 空 = ip+principal（向后兼容）
		identity = principalID + "|" + ip
	}
	return rule.Match + "|" + project + "|" + identity
}

func projectFromPath(p string) string {
	parts := strings.Split(p, "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "projects" || parts[i] == "go" {
			return parts[i+1]
		}
	}
	return ""
}

// allow 从桶取一个令牌；0 表示放行。桶容量 = max × burst，按 max/window 匀速补充。
func (l *rateLimiter) allow(key string, rule config.RateLimitRule) time.Duration {
	burst := l.cfg.Burst
	if burst <= 0 {
		burst = 2
	}
	return l.store.Take(key, float64(rule.Max*burst), float64(rule.Max)/rule.Window.Seconds())
}

// apiRateLimitExempt 判定请求是否豁免按 API 限频：
// 云助手委托令牌（不计数也不拒绝）、SSE 长连接、登录与文档、健康检查。
func apiRateLimitExempt(c echo.Context, exemptSSE bool) bool {
	if exemptSSE && isSSERequest(c) {
		return true
	}
	p := c.Request().URL.Path
	if strings.HasPrefix(p, "/v1/auth/") || p == "/v1/openapi.json" || strings.HasPrefix(p, "/health/") {
		return true
	}
	return httpkit.PrincipalOf(c).Delegated
}

// apiRateLimitMiddleware 按路由模板 + 调用令牌限频（每秒 / 每分钟双窗口）。
// 必须挂在认证之后：令牌取 API Key ID / 用户 ID；委托令牌豁免。
// 按路由模板（而非具体路径）计数，/documents/1 与 /documents/2 共用一个桶。
func apiRateLimitMiddleware(svc *ratelimit.Service, metrics *observability.Metrics, exemptSSE bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if svc == nil || !svc.Enabled() || apiRateLimitExempt(c, exemptSSE) {
				return next(c)
			}
			token, ip := principalToken(c)
			if token == "" {
				token = ip
			}
			key := ratelimit.APIKey{ProjectID: c.Param("projectID"), Method: c.Request().Method, Path: openAPIPath(c.Path())}
			if retry := svc.Allow(key, token); retry > 0 {
				c.Response().Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
				if metrics != nil {
					metrics.APIRateLimited.WithLabelValues("api:" + key.Method + " " + key.Path).Inc()
				}
				return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusTooManyRequests, "rate_limited", "rate limit exceeded", httpkit.RequestID(c)))
			}
			return next(c)
		}
	}
}

func isSSERequest(c echo.Context) bool {
	p := c.Request().URL.Path
	return strings.HasSuffix(p, "/events") || strings.HasSuffix(p, "/realtime")
}

// rateLimitServiceOf 返回 API 限频服务；未注入时（测试 / 未装配）返回一个禁用的占位服务，
// 让管理接口仍能回答默认值。
func rateLimitServiceOf(deps Dependencies) *ratelimit.Service {
	if deps.RateLimits != nil {
		return deps.RateLimits
	}
	return ratelimit.NewService(ratelimit.Config{Enabled: false, DefaultPerSecond: 60, DefaultPerMinute: 300}, 0, nil)
}

// routeTemplateExists 返回判定「method + OpenAPI 路由模板」是否真实存在的函数，
// 供限频规则写入时校验 path（只接受项目作用域的公开路由）。
func routeTemplateExists(e *echo.Echo) func(method, path string) bool {
	return func(method, path string) bool {
		if !strings.HasPrefix(path, "/v1/projects/{projectID}/") && !strings.HasPrefix(path, "/go/{projectID}/") {
			return false
		}
		key := strings.ToUpper(method) + " " + path
		for _, route := range routeMetadata(e.Routes()) {
			if route.Method+" "+route.Path == key {
				return true
			}
		}
		return false
	}
}
