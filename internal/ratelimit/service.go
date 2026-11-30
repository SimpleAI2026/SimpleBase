// 文件说明：service.go — internal/ratelimit 中「API × 调用令牌」双窗口限频服务的实现
//
// 用法
//
//	svc := ratelimit.NewService(ratelimit.Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, maxBuckets, loader)
//	retry := svc.Allow(ratelimit.APIKey{ProjectID: "p", Method: "POST", Path: "/v1/projects/{projectID}/kv"}, "key-id") // 0 = 放行
//	svc.Store()        // 与路径规则限流共用的令牌桶存储
//	svc.Reload(ctx)    // 全量重载规则缓存
//	svc.Put(rule)      // 写库成功后同步缓存
//	go svc.Run(ctx, interval, onError) // 定期兜底刷新
//
// 调用架构
//
//	[上游] internal/api（API 限频中间件）、internal/api/opshttp（限频规则管理接口）、internal/app（装配）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/ratelimit/service.go
//	         │ 依赖
//	         ▼
//	[下游] 本包 store.go
//	[同包] service_test.go, store.go
//	[关键引用] Allow ← internal/api/middleware_ratelimit.go
//
// 主要符号
//
//	type Config struct{…}
//	type Limit struct{…}
//	type APIKey struct{…}
//	type Rule struct{…}
//	type RuleLoader interface{…}
//	type Service struct{…}
//	const SourceDefault / SourceProject
//	func NewService(cfg Config, maxBuckets int, loader RuleLoader) *Service
//	(s *Service) Enabled() bool / Defaults() Limit / Effective(k APIKey) (Limit, string) / Store() *Store
//	(s *Service) Allow(k APIKey, token string) time.Duration
//	(s *Service) Reload(ctx) error / Put(rule Rule) / Delete(k APIKey) / Run(ctx)

package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// 规则值的上下限：per_minute 必须不小于 per_second。与 config.RateLimitAPIMaxPer* 保持一致；
// 本包不引用 internal 其他包，所以单独声明（handler 校验以 config 常量为准）。
const (
	// MaxPerSecond 是每秒上限的最大值。
	MaxPerSecond = 100000
	// MaxPerMinute 是每分钟上限的最大值。
	MaxPerMinute = 6000000
)

// 规则来源。
const (
	// SourceDefault 表示使用全局默认值。
	SourceDefault = "default"
	// SourceProject 表示使用项目级覆盖规则。
	SourceProject = "project"
)

// Config 是 Service 的构造配置。
type Config struct {
	Enabled          bool
	DefaultPerSecond int
	DefaultPerMinute int
}

// Limit 是一组限频值：每个调用令牌每秒 / 每分钟最多调用次数。
type Limit struct {
	PerSecond int
	PerMinute int
}

// APIKey 标识一个被限频的 API：项目 + HTTP 方法 + 路由模板（OpenAPI 形式，如 /v1/projects/{projectID}/kv）。
// 按路由模板而不是具体路径计数，避免 /documents/1 与 /documents/2 各占一个桶。
type APIKey struct {
	ProjectID string
	Method    string
	Path      string
}

// Rule 是一条项目级覆盖规则。
type Rule struct {
	APIKey
	Limit
	UpdatedAt time.Time
}

// RuleLoader 是规则来源端口，由 app 注入 systemdb 适配器；请求路径上不调用它。
type RuleLoader interface {
	ListRateLimitRules(ctx context.Context) ([]Rule, error)
}

// Service 提供「API × 调用令牌」双窗口限频：规则缓存只读、写时复制，
// 判定只读内存，不访问系统库。
type Service struct {
	enabled  bool
	defaults Limit
	store    *Store
	loader   RuleLoader
	mu       sync.Mutex
	// rules 是不可变快照：map[APIKey]Limit，更新时整体替换。
	rules atomic.Pointer[map[APIKey]Limit]
}

// NewService 创建限频服务并自建桶存储（maxBuckets <= 0 使用默认上限）。
// defaults 非法时回退到 60 / 300；loader 可为 nil（只用默认值）。
// Store() 暴露桶存储，供路径规则限流复用，统一受 max_buckets 约束。
func NewService(cfg Config, maxBuckets int, loader RuleLoader) *Service {
	defaults := Limit{PerSecond: cfg.DefaultPerSecond, PerMinute: cfg.DefaultPerMinute}
	if defaults.PerSecond <= 0 {
		defaults.PerSecond = 60
	}
	if defaults.PerMinute < defaults.PerSecond {
		defaults.PerMinute = defaults.PerSecond * 5
	}
	empty := map[APIKey]Limit{}
	svc := &Service{enabled: cfg.Enabled, defaults: defaults, store: NewStore(maxBuckets, nil), loader: loader}
	svc.rules.Store(&empty)
	return svc
}

// Store 返回共用的令牌桶存储。
func (s *Service) Store() *Store { return s.store }

// Enabled 返回 API 限频是否开启。
func (s *Service) Enabled() bool { return s.enabled }

// Defaults 返回全局默认限频值。
func (s *Service) Defaults() Limit { return s.defaults }

// Effective 返回某个 API 的生效限频值与来源（default / project）。
func (s *Service) Effective(k APIKey) (Limit, string) {
	if limit, ok := (*s.rules.Load())[k]; ok {
		return limit, SourceProject
	}
	return s.defaults, SourceDefault
}

// Allow 判定一次调用：token 为调用令牌标识（API Key ID / 用户 ID / IP）。
// 返回 0 表示放行；否则返回建议等待时长（两个窗口等待时间的最大值）。
// 规则缓存未命中时按全局默认值计数。
func (s *Service) Allow(k APIKey, token string) time.Duration {
	limit, _ := s.Effective(k)
	return s.store.TakeMany(
		TakeItem{Key: s.bucketKey(k, token, "s"), Capacity: float64(limit.PerSecond), RefillPerSecond: float64(limit.PerSecond)},
		TakeItem{Key: s.bucketKey(k, token, "m"), Capacity: float64(limit.PerMinute), RefillPerSecond: float64(limit.PerMinute) / 60},
	)
}

// bucketKey 构造桶键；前缀 "api" 与路径规则限流的键空间隔离。
func (s *Service) bucketKey(k APIKey, token, window string) string {
	return "api|" + k.ProjectID + "|" + k.Method + " " + k.Path + "|" + token + "|" + window
}

// Reload 从 RuleLoader 全量重载规则缓存。加载失败时保留旧缓存；从未加载成功过则保持只有默认值。
// 本方法只应在启动与后台刷新时调用，不在请求路径上调用。
func (s *Service) Reload(ctx context.Context) error {
	if s.loader == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.loader.ListRateLimitRules(ctx)
	if err != nil {
		return err
	}
	next := make(map[APIKey]Limit, len(rules))
	for _, rule := range rules {
		if rule.PerSecond <= 0 || rule.PerMinute <= 0 {
			continue
		}
		next[rule.APIKey] = Limit{PerSecond: rule.PerSecond, PerMinute: rule.PerMinute}
	}
	s.rules.Store(&next)
	return nil
}

// Put 在写库成功后同步缓存（写时复制）。
func (s *Service) Put(rule Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cloneRules()
	next[rule.APIKey] = rule.Limit
	s.rules.Store(&next)
}

// Delete 在删库成功后同步缓存（写时复制）。
func (s *Service) Delete(k APIKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cloneRules()
	delete(next, k)
	s.rules.Store(&next)
}

func (s *Service) cloneRules() map[APIKey]Limit {
	current := *s.rules.Load()
	next := make(map[APIKey]Limit, len(current)+1)
	for k, v := range current {
		next[k] = v
	}
	return next
}

// Run 定期重载规则缓存作为兜底（只读副本靠它同步其他实例写入的规则）。
// ctx 取消时退出；每次失败只返回错误给调用方记录，不中断循环。
func (s *Service) Run(ctx context.Context, interval time.Duration, onError func(error)) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Reload(ctx); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}
