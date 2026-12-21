// 文件说明：env.go — internal/config 的内部实现（applyEnv、applyEnvAgent 等）
//
// 用法
//
//	同包调用：applyEnv() → config.go；parseDuration() → yaml.go
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, bench/perfbench 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/env.go
//	         │ 依赖
//	         ▼
//	[下游] internal/utils/strutil
//	[同包] backup.go, config.go, http_boundary.go, yaml.go
//	[关键引用] applyEnv() ← config.go
//
// 主要符号
//
//	applyEnv(cfg *Config)
//	applyEnvLLM(cfg *Config)
//	applyEnvBindings(bindings []envBinding)
//	parseDuration(v string) (time.Duration, error)

package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"
)

type envBinding struct {
	key string
	dst any
}

func applyEnv(cfg *Config) {
	applyEnvBindings([]envBinding{
		// HTTP
		{"SIMPLEBASE_HTTP_ADDRESS", &cfg.HTTP.Address},
		{"SIMPLEBASE_HTTP_READ_TIMEOUT", &cfg.HTTP.ReadTimeout},
		{"SIMPLEBASE_HTTP_WRITE_TIMEOUT", &cfg.HTTP.WriteTimeout},
		{"SIMPLEBASE_HTTP_IDLE_TIMEOUT", &cfg.HTTP.IdleTimeout},
		{"SIMPLEBASE_HTTP_SHUTDOWN_TIMEOUT", &cfg.HTTP.ShutdownTimeout},
		{"SIMPLEBASE_HTTP_GZIP", &cfg.HTTP.Gzip},
		{"SIMPLEBASE_HTTP_CORS_ENABLED", &cfg.HTTP.CORS.Enabled},
		{"SIMPLEBASE_HTTP_CORS_ALLOW_CREDENTIALS", &cfg.HTTP.CORS.AllowCredentials},
		{"SIMPLEBASE_HTTP_CORS_MAX_AGE", &cfg.HTTP.CORS.MaxAge},
		{"SIMPLEBASE_HTTP_CORS_ALLOWED_ORIGINS", &cfg.HTTP.CORS.AllowedOrigins},
		{"SIMPLEBASE_HTTP_TRUSTED_PROXIES", &cfg.HTTP.TrustedProxies},
		{"SIMPLEBASE_HTTP_PUBLIC_URL", &cfg.HTTP.PublicURL},
		{"SIMPLEBASE_HTTP_HSTS_MAX_AGE", &cfg.HTTP.SecurityHeaders.HSTSMaxAge},
		{"SIMPLEBASE_HTTP_HSTS_INCLUDE_SUBDOMAINS", &cfg.HTTP.SecurityHeaders.HSTSIncludeSubdomains},
		{"SIMPLEBASE_HTTP_SECURITY_HEADERS_CSP", &cfg.HTTP.SecurityHeaders.CSP},
		// Files
		{"SIMPLEBASE_FILES_TOKEN_SECRET", &cfg.Files.TokenSecret},
		{"SIMPLEBASE_FILES_ALLOWED_MIME", &cfg.Files.AllowedMIME},
		// Backup
		{"SIMPLEBASE_BACKUP_ENABLED", &cfg.Backup.Enabled},
		{"SIMPLEBASE_BACKUP_UPLOAD_TO_S3", &cfg.Backup.UploadToS3},
		{"SIMPLEBASE_BACKUP_KEEP_LAST", &cfg.Backup.KeepLast},
		{"SIMPLEBASE_BACKUP_KEEP_DAYS", &cfg.Backup.KeepDays},
		{"SIMPLEBASE_BACKUP_MAX_PER_PROJECT", &cfg.Backup.MaxPerProject},
		{"SIMPLEBASE_BACKUP_SNAPSHOT_TIMEOUT", &cfg.Backup.SnapshotTimeout},
		{"SIMPLEBASE_BACKUP_DIR", &cfg.Backup.Dir},
		{"SIMPLEBASE_BACKUP_SCHEDULE", &cfg.Backup.Schedule},
		{"SIMPLEBASE_BACKUP_MISSED_POLICY", &cfg.Backup.MissedPolicy},
		// Sites（planv6.5：对象存储发布网站；planv6.7：子域名 / 路径两种方式）
		{"SIMPLEBASE_SITES_SUBDOMAIN", &cfg.Sites.Subdomain},
		{"SIMPLEBASE_SITES_PATH_PREFIX", &cfg.Sites.PathPrefix},
		{"SIMPLEBASE_SITES_PUBLIC_BASE_URL", &cfg.Sites.PublicBaseURL},
		{"SIMPLEBASE_SITES_BASE_DOMAIN", &cfg.Sites.BaseDomain},
		{"SIMPLEBASE_SITES_URL_SCHEME", &cfg.Sites.URLScheme},
		{"SIMPLEBASE_SITES_URL_PORT", &cfg.Sites.URLPort},
		{"SIMPLEBASE_SITES_INDEX_DOCUMENT", &cfg.Sites.IndexDocument},
		{"SIMPLEBASE_SITES_SPA_FALLBACK", &cfg.Sites.SpaFallback},
		{"SIMPLEBASE_SITES_NOT_FOUND_DOCUMENT", &cfg.Sites.NotFoundDocument},
		{"SIMPLEBASE_SITES_CACHE_TTL", &cfg.Sites.CacheTTL},
		{"SIMPLEBASE_SITES_CSP", &cfg.Sites.CSP},
		// Instance
		{"SIMPLEBASE_INSTANCE_ID", &cfg.Instance.ID},
		{"SIMPLEBASE_INSTANCE_WRITABLE", &cfg.Instance.Writable},
		{"SIMPLEBASE_INSTANCE_LEASE_ENABLED", &cfg.Instance.Lease.Enabled},
		{"SIMPLEBASE_INSTANCE_LEASE_TTL", &cfg.Instance.Lease.TTL},
		{"SIMPLEBASE_INSTANCE_LEASE_RENEW_INTERVAL", &cfg.Instance.Lease.RenewInterval},
		{"SIMPLEBASE_INSTANCE_LEASE_GRACE", &cfg.Instance.Lease.Grace},
		{"SIMPLEBASE_INSTANCE_LEASE_ON_LOST", &cfg.Instance.Lease.OnLost},
		{"SIMPLEBASE_INSTANCE_PROFILE", &cfg.Instance.Profile},
		// Storage
		{"SIMPLEBASE_STORAGE_DATABASE", &cfg.Storage.Database},
		{"SIMPLEBASE_STORAGE_FILES", &cfg.Storage.Files},
		{"SIMPLEBASE_DATA_DIR", &cfg.Storage.DataDir},
		// Database & DuckLake
		{"SIMPLEBASE_DB_ENGINE", &cfg.Database.Engine},
		{"SIMPLEBASE_DB_CACHE_DIR", &cfg.Database.CacheDir},
		{"SIMPLEBASE_DB_CACHE_MAX_BYTES", &cfg.Database.CacheMaxBytes},
		{"SIMPLEBASE_DB_CACHE_MAX_DATABASES", &cfg.Database.CacheMaxDatabases},
		{"SIMPLEBASE_DB_IDLE_TIMEOUT", &cfg.Database.IdleTimeout},
		{"SIMPLEBASE_DB_MAX_OPEN", &cfg.Database.MaxOpen},
		{"SIMPLEBASE_DUCKLAKE_CATALOG_ENGINE", &cfg.Database.DuckLake.CatalogEngine},
		{"SIMPLEBASE_DUCKLAKE_MEMORY_LIMIT", &cfg.Database.DuckLake.MemoryLimit},
		{"SIMPLEBASE_DUCKLAKE_THREADS", &cfg.Database.DuckLake.Threads},
		{"SIMPLEBASE_DUCKLAKE_EXTENSION_DIR", &cfg.Database.DuckLake.ExtensionDir},
		{"SIMPLEBASE_DUCKLAKE_DATA_INLINING_ROW_LIMIT", &cfg.Database.DuckLake.DataInliningRowLimit},
		{"SIMPLEBASE_DUCKLAKE_PARQUET_COMPRESSION", &cfg.Database.DuckLake.ParquetCompression},
		{"SIMPLEBASE_DUCKLAKE_TARGET_FILE_SIZE", &cfg.Database.DuckLake.TargetFileSize},
		{"SIMPLEBASE_DUCKLAKE_REQUIRE_COMMIT_MESSAGE", &cfg.Database.DuckLake.RequireCommitMessage},
		{"SIMPLEBASE_DUCKLAKE_SYNC_MODE", &cfg.Database.DuckLake.CatalogSync.Mode},
		{"SIMPLEBASE_DUCKLAKE_SYNC_INTERVAL", &cfg.Database.DuckLake.CatalogSync.Interval},
		{"SIMPLEBASE_DUCKLAKE_SYNC_MAX_LAG", &cfg.Database.DuckLake.CatalogSync.MaxLag},
		{"SIMPLEBASE_DUCKLAKE_SYNC_KEEP_VERSIONS", &cfg.Database.DuckLake.CatalogSync.KeepVersions},
		{"SIMPLEBASE_DUCKLAKE_MAINT_CHECKPOINT_INTERVAL", &cfg.Database.DuckLake.Maintenance.CheckpointInterval},
		{"SIMPLEBASE_DUCKLAKE_MAINT_EXPIRE_OLDER_THAN", &cfg.Database.DuckLake.Maintenance.ExpireOlderThan},
		{"SIMPLEBASE_DUCKLAKE_MAINT_DELETE_OLDER_THAN", &cfg.Database.DuckLake.Maintenance.DeleteOlderThan},
		{"SIMPLEBASE_DUCKLAKE_MAINT_REWRITE_DELETE_THRESHOLD", &cfg.Database.DuckLake.Maintenance.RewriteDeleteThreshold},
		// S3
		{"SIMPLEBASE_S3_ENDPOINT", &cfg.S3.Endpoint},
		{"SIMPLEBASE_S3_REGION", &cfg.S3.Region},
		{"SIMPLEBASE_S3_BUCKET", &cfg.S3.Bucket},
		{"SIMPLEBASE_S3_PREFIX", &cfg.S3.Prefix},
		{"SIMPLEBASE_S3_ACCESS_KEY", &cfg.S3.AccessKey},
		{"SIMPLEBASE_S3_SECRET_KEY", &cfg.S3.SecretKey},
		{"SIMPLEBASE_S3_KMS_KEY_ID", &cfg.S3.KMSKeyID},
		{"SIMPLEBASE_S3_FORCE_PATH_STYLE", &cfg.S3.ForcePathStyle},
		// Auth
		{"SIMPLEBASE_AUTH_APIKEY_SECRET", &cfg.Auth.APIKeyHashSecret},
		{"SIMPLEBASE_AUTH_SESSION_SECRET", &cfg.Auth.SessionSecret},
		{"SIMPLEBASE_AUTH_APIKEY_SECRETS", &cfg.Auth.APIKeyHashSecrets},
		{"SIMPLEBASE_BOOTSTRAP_PASSWORD", &cfg.Auth.BootstrapPassword},
		// Sandbox
		{"SIMPLEBASE_SANDBOX_ENABLED", &cfg.Sandbox.Enabled},
		{"SIMPLEBASE_SANDBOX_IMAGE", &cfg.Sandbox.Image},
		{"SIMPLEBASE_SANDBOX_NETWORK", &cfg.Sandbox.Network},
		{"SIMPLEBASE_SANDBOX_EXEC_TIMEOUT", &cfg.Sandbox.ExecTimeout},
		{"SIMPLEBASE_SANDBOX_IDLE_TIMEOUT", &cfg.Sandbox.IdleTimeout},
		{"SIMPLEBASE_SANDBOX_MAX_DURATION", &cfg.Sandbox.MaxDuration},
		{"SIMPLEBASE_SANDBOX_BACKEND", &cfg.Sandbox.Backend},
		{"SIMPLEBASE_SANDBOX_IMAGES", &cfg.Sandbox.Images},
		{"SIMPLEBASE_SANDBOX_MAX_PER_PROJECT", &cfg.Sandbox.MaxPerProject},
		{"SIMPLEBASE_SANDBOX_ROOT", &cfg.Sandbox.Root},
		{"SIMPLEBASE_SANDBOX_TERMINAL_ENABLED", &cfg.Sandbox.Terminal.Enabled},
		{"SIMPLEBASE_SANDBOX_SSH_LISTEN", &cfg.Sandbox.SSH.Listen},
		// applevm 引导产物：E2E 宿主实例用环境变量注入，避免改 config.yaml。
		{"SIMPLEBASE_SANDBOX_APPLEVM_KERNEL", &cfg.Sandbox.AppleVM.Kernel},
		{"SIMPLEBASE_SANDBOX_APPLEVM_INITRD", &cfg.Sandbox.AppleVM.Initrd},
		{"SIMPLEBASE_SANDBOX_APPLEVM_ROOTFS", &cfg.Sandbox.AppleVM.Rootfs},
		{"SIMPLEBASE_SANDBOX_APPLEVM_CPUS", &cfg.Sandbox.AppleVM.CPUs},
		{"SIMPLEBASE_SANDBOX_APPLEVM_MEMORY_MIB", &cfg.Sandbox.AppleVM.MemoryMiB},
		{"SIMPLEBASE_SANDBOX_APPLEVM_DISK_MIB", &cfg.Sandbox.AppleVM.DiskMiB},
		// Limits
		{"SIMPLEBASE_RATE_LIMIT_ENABLED", &cfg.Limits.RateLimit.Enabled},
		{"SIMPLEBASE_RATE_LIMIT_BURST", &cfg.Limits.RateLimit.Burst},
		{"SIMPLEBASE_RATE_LIMIT_EXEMPT_SSE", &cfg.Limits.RateLimit.ExemptSSE},
		{"SIMPLEBASE_LIMITS_MAX_REQUEST_BYTES", &cfg.Limits.MaxRequestBytes},
		{"SIMPLEBASE_LIMITS_MAX_QUERY_ROWS", &cfg.Limits.MaxQueryRows},
		{"SIMPLEBASE_LIMITS_QUERY_TIMEOUT", &cfg.Limits.QueryTimeout},
		{"SIMPLEBASE_LIMITS_MAX_CONCURRENT_QUERIES", &cfg.Limits.MaxConcurrentQueries},
		{"SIMPLEBASE_LIMITS_MAX_BATCH_STATEMENTS", &cfg.Limits.MaxBatchStatements},
		{"SIMPLEBASE_LIMITS_MAX_SQL_BYTES", &cfg.Limits.MaxSQLBytes},
		{"SIMPLEBASE_LIMITS_MAX_CONCURRENT_GO_RUNS", &cfg.Limits.MaxConcurrentGoRuns},
		{"SIMPLEBASE_LIMITS_MAX_FILTER_SCAN_ROWS", &cfg.Limits.MaxFilterScanRows},
		{"SIMPLEBASE_LIMITS_MAX_IMPORT_BYTES", &cfg.Limits.MaxImportBytes},
		{"SIMPLEBASE_LIMITS_REALTIME_MAX_CONNS", &cfg.Limits.RealtimeMaxConns},
		{"SIMPLEBASE_RATE_LIMIT_MAX_BUCKETS", &cfg.Limits.RateLimit.MaxBuckets},
		{"SIMPLEBASE_RATE_LIMIT_API_ENABLED", &cfg.Limits.RateLimit.API.Enabled},
		{"SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND", &cfg.Limits.RateLimit.API.DefaultPerSecond},
		{"SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE", &cfg.Limits.RateLimit.API.DefaultPerMinute},
		// Observability
		{"SIMPLEBASE_LOG_LEVEL", &cfg.Observability.LogLevel},
		{"SIMPLEBASE_LOG_FORMAT", &cfg.Observability.LogFormat},
		{"SIMPLEBASE_LOG_OUTPUT", &cfg.Observability.LogOutput},
		{"SIMPLEBASE_METRICS_PATH", &cfg.Observability.MetricsPath},
		{"SIMPLEBASE_PERF_STAGE_TIMING", &cfg.Observability.PerfStageTiming},
		{"SIMPLEBASE_METRICS_ADDRESS", &cfg.Observability.MetricsAddress},
		{"SIMPLEBASE_PPROF", &cfg.Observability.PProf},
		{"SIMPLEBASE_METRICS_TOKEN", &cfg.Observability.MetricsToken},
		// SystemDatabase
		{"SIMPLEBASE_SYSTEM_DB_NAME", &cfg.SystemDatabase.Name},
		{"SIMPLEBASE_METRICS_FLUSH_INTERVAL", &cfg.SystemDatabase.MetricsFlushInterval},
		{"SIMPLEBASE_LOG_FLUSH_INTERVAL", &cfg.SystemDatabase.LogFlushInterval},
		{"SIMPLEBASE_LOG_KEEP_DAYS", &cfg.SystemDatabase.LogKeepDays},
		// ACP 运行时（唯一执行内核）。
		{"SIMPLEBASE_AGENT_SKILLS_CLI", &cfg.Agent.SkillsCLI},
		{"SIMPLEBASE_AGENT_CLI_PATH", &cfg.Agent.CLIPath},
		{"SIMPLEBASE_AGENT_DELEGATION_TTL", &cfg.Agent.DelegationTTL},
		{"SIMPLEBASE_AGENT_CONFIRM_TIMEOUT", &cfg.Agent.ConfirmTimeout},
		{"SIMPLEBASE_AGENT_QUESTION_TIMEOUT", &cfg.Agent.QuestionTimeout},
		{"SIMPLEBASE_AGENT_TRACE_LOG", &cfg.Agent.TraceLog},
		{"SIMPLEBASE_AGENT_MCP_ENABLED", &cfg.Agent.MCP.Enabled},
		{"SIMPLEBASE_AGENT_MCP_BUILTIN", &cfg.Agent.MCP.Builtin},
		{"SIMPLEBASE_AGENT_MCP_ALLOW_HTTP", &cfg.Agent.MCP.AllowHTTP},
		{"SIMPLEBASE_AGENT_ACP_ENABLED", &cfg.Agent.ACP.Enabled},
		{"SIMPLEBASE_AGENT_ACP_COMMAND", &cfg.Agent.ACP.Command},
		{"SIMPLEBASE_AGENT_ACP_CODEX_PATH", &cfg.Agent.ACP.CodexPath},
		{"SIMPLEBASE_AGENT_ACP_LLM_MODE", &cfg.Agent.ACP.LLMMode},
		{"SIMPLEBASE_AGENT_ACP_HANDSHAKE_TIMEOUT", &cfg.Agent.ACP.HandshakeTimeout},
		{"SIMPLEBASE_AGENT_ACP_CLOSE_GRACE", &cfg.Agent.ACP.CloseGrace},
		{"SIMPLEBASE_AGENT_ACP_QUEUE_TIMEOUT", &cfg.Agent.ACP.QueueTimeout},
		{"SIMPLEBASE_AGENT_ACP_SANDBOX_MODE", &cfg.Agent.ACP.SandboxMode},
		{"SIMPLEBASE_AGENT_ACP_WORKSPACE_ROOT", &cfg.Agent.ACP.WorkspaceRoot},
	})
	if v, ok := os.LookupEnv("SIMPLEBASE_DUCKLAKE_SYNC_DEBOUNCE_MS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Database.DuckLake.CatalogSync.Debounce = time.Duration(n) * time.Millisecond
		}
	}
	setEnvPositiveInt(&cfg.Agent.MCP.MaxServersPerProject, "SIMPLEBASE_AGENT_MCP_MAX_SERVERS_PER_PROJECT")
	setEnvPositiveInt(&cfg.Agent.ACP.MaxConcurrentDefault, "SIMPLEBASE_AGENT_ACP_MAX_CONCURRENT_DEFAULT")
	applyEnvLLM(cfg)
}

func applyEnvBindings(bindings []envBinding) {
	for _, b := range bindings {
		v, ok := os.LookupEnv(b.key)
		if !ok {
			continue
		}
		switch p := b.dst.(type) {
		case *string:
			*p = v
		case *[]string:
			*p = strutil.SplitCSV(v)
		case *bool:
			if bval, err := strconv.ParseBool(v); err == nil {
				*p = bval
			}
		case *int:
			if n, err := strconv.Atoi(v); err == nil {
				*p = n
			}
		case *int64:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				*p = n
			}
		case *float64:
			if n, err := strconv.ParseFloat(v, 64); err == nil {
				*p = n
			}
		case *time.Duration:
			if d, err := parseDuration(v); err == nil {
				*p = d
			}
		}
	}
}

func setEnvPositiveInt(dst *int, key string) {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			*dst = n
		}
	}
}

func applyEnvLLM(cfg *Config) {
	applyEnvBindings([]envBinding{
		{"SIMPLEBASE_LLM_ENABLED", &cfg.LLM.Enabled},
		{"SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT", &cfg.LLM.AgentRunTimeout},
		{"SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX", &cfg.LLM.AgentRunTimeoutMax},
		{"SIMPLEBASE_LLM_RESPONSES_DEFAULT_MAX_TOKENS", &cfg.LLM.ResponsesDefaultMaxTokens},
	})
	names := map[string]struct{}{}
	for n := range cfg.LLM.Providers {
		names[n] = struct{}{}
	}
	if csv, ok := os.LookupEnv("SIMPLEBASE_LLM_PROVIDERS"); ok && csv != "" {
		for _, n := range strutil.SplitCSV(csv) {
			names[n] = struct{}{}
		}
	}
	if cfg.LLM.Providers == nil {
		cfg.LLM.Providers = map[string]ProviderConfig{}
	}
	// 无具名实例供应商时，兼容 .env 中的 OpenAI 兼容网关简写配置。
	// 项目级凭证仍由 resolver 优先选择，密钥只通过环境变量注入。
	// 简写默认超时 60s，可用 SIMPLEBASE_LLM_PROVIDER_TIMEOUT 调大（多轮工具调用建议 ≥120s）。
	if len(names) == 0 {
		if key := strings.TrimSpace(os.Getenv("SIMPLEBASE_LLM_PROVIDER_API_KEY")); key != "" {
			timeout := 60 * time.Second
			if v, ok := os.LookupEnv("SIMPLEBASE_LLM_PROVIDER_TIMEOUT"); ok {
				if d, err := parseDuration(v); err == nil && d > 0 {
					timeout = d
				}
			}
			cfg.LLM.Providers["openai"] = ProviderConfig{
				APIKey:       key,
				BaseURL:      strings.TrimSpace(os.Getenv("SIMPLEBASE_LLM_PROVIDER_BASE_URL")),
				DefaultModel: strings.TrimSpace(os.Getenv("SIMPLEBASE_LLM_PROVIDER_DEFAULT_MODEL")),
				Timeout:      timeout,
			}
		}
	}
	for name := range names {
		upper := strings.ToUpper(name)
		p := cfg.LLM.Providers[name]
		applyEnvBindings([]envBinding{
			{"SIMPLEBASE_LLM_PROVIDER_" + upper + "_API_KEY", &p.APIKey},
			{"SIMPLEBASE_LLM_PROVIDER_" + upper + "_BASE_URL", &p.BaseURL},
			{"SIMPLEBASE_LLM_PROVIDER_" + upper + "_DEFAULT_MODEL", &p.DefaultModel},
			{"SIMPLEBASE_LLM_PROVIDER_" + upper + "_TIMEOUT", &p.Timeout},
		})
		if _, ok := os.LookupEnv("SIMPLEBASE_LLM_PROVIDER_" + upper + "_ALLOWED_MODELS"); ok {
			p.AllowedModels = envList("SIMPLEBASE_LLM_PROVIDER_" + upper + "_ALLOWED_MODELS")
		}
		if p.Timeout == 0 {
			p.Timeout = 60 * time.Second
		}
		cfg.LLM.Providers[name] = p
	}
}

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func parseDuration(v string) (time.Duration, error) {
	if d, err := time.ParseDuration(v); err == nil {
		return d, nil
	}
	if strings.HasSuffix(v, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if err != nil {
			return 0, err
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return 0, fmt.Errorf("invalid duration %q", v)
}

func envList(key string) []string {
	v := envStr(key, "")
	if v == "" {
		return nil
	}
	return strutil.SplitCSV(v)
}
