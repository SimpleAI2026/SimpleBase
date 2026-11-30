// 文件说明：assemble_ratelimit.go — 按 API × 调用令牌限频服务的装配
//
// 用法
//
//	a.assembleRateLimit(cfg)  // NewWithRegistry 在 buildAPIDeps 之前调用；返回值写入 api.Dependencies.RateLimits
//
// 调用架构
//
//	NewWithRegistry（app.go）
//	  → assembleRateLimit：构造 ratelimit.Service（规则缓存来自系统库，适配器见 sandbox_store.go），
//	    启动时全量加载，并挂到调度器 ctx 上做周期兜底刷新
//	  → buildAPIDeps：把 Service 注入 api.Dependencies（router 用 Service.Store() 复用桶存储）
//
// 主要符号
//
//	func (a *App) assembleRateLimit(cfg config.Config) *ratelimit.Service
package app

import (
	"context"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
	"go.uber.org/zap"
)

// rateLimitRefreshInterval 是规则缓存的兜底刷新周期（写入路径会即时同步本实例缓存，
// 周期刷新只用于同步其他实例写入的规则）。
const rateLimitRefreshInterval = 30 * time.Second

// assembleRateLimit 构造按 API 限频服务：关闭时也构造并加载规则，供管理接口使用；
// 加载失败只告警，服务回退到全局默认值（不放开、也不拒绝全部请求）。
func (a *App) assembleRateLimit(cfg config.Config) *ratelimit.Service {
	api := cfg.Limits.RateLimit.API
	var loader ratelimit.RuleLoader
	if a.systemStore != nil {
		loader = rateLimitRuleLoader{store: a.systemStore}
	}
	svc := ratelimit.NewService(ratelimit.Config{
		Enabled:          api.Enabled,
		DefaultPerSecond: api.DefaultPerSecond,
		DefaultPerMinute: api.DefaultPerMinute,
	}, cfg.Limits.RateLimit.MaxBuckets, loader)
	if err := svc.Reload(context.Background()); err != nil {
		a.logger.Warn("rate limit rules load failed; using defaults",
			zap.Error(err), zap.Bool("api_rate_limit_enabled", api.Enabled))
	}
	go svc.Run(a.ensureSchedulerCtx(), rateLimitRefreshInterval, func(err error) {
		a.logger.Warn("rate limit rules refresh failed; keeping cached rules", zap.Error(err))
	})
	return svc
}
