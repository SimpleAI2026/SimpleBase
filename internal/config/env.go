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
//	applyEnvAgent(cfg *Config)
//	applyEnvSandbox(cfg *Config)
//	applyEnvLLM(cfg *Config)
//	setEnvStr(dst *string, key string)
//	setEnvList(dst *[]string, key string)
//	setEnvBool(dst *bool, key string)
//	setEnvInt(dst *int, key string)
//	... 另有 12 个顶层符号

package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"
)

func applyEnv(cfg *Config) {
	applyEnvHTTP(&cfg.HTTP)
	applyEnvFiles(&cfg.Files)
	applyEnvBackup(&cfg.Backup)
	applyEnvSites(&cfg.Sites)
	applyEnvInstance(&cfg.Instance)
	applyEnvStorage(&cfg.Storage)
	applyEnvDatabase(&cfg.Database)
	applyEnvS3(&cfg.S3)
	applyEnvAuth(&cfg.Auth)
	applyEnvSandbox(cfg)
	applyEnvLimits(&cfg.Limits)
	applyEnvObservability(&cfg.Observability)
	applyEnvSystemDatabase(&cfg.SystemDatabase)
	applyEnvLLM(cfg)
	applyEnvAgent(cfg)
}

func applyEnvHTTP(dst *HTTPConfig) {
	setEnvStr(&dst.Address, "SIMPLEBASE_HTTP_ADDRESS")
	setEnvDuration(&dst.ReadTimeout, "SIMPLEBASE_HTTP_READ_TIMEOUT")
	setEnvDuration(&dst.WriteTimeout, "SIMPLEBASE_HTTP_WRITE_TIMEOUT")
	setEnvDuration(&dst.IdleTimeout, "SIMPLEBASE_HTTP_IDLE_TIMEOUT")
	setEnvDuration(&dst.ShutdownTimeout, "SIMPLEBASE_HTTP_SHUTDOWN_TIMEOUT")
	setEnvBool(&dst.Gzip, "SIMPLEBASE_HTTP_GZIP")
	setEnvBool(&dst.CORS.Enabled, "SIMPLEBASE_HTTP_CORS_ENABLED")
	setEnvBool(&dst.CORS.AllowCredentials, "SIMPLEBASE_HTTP_CORS_ALLOW_CREDENTIALS")
	setEnvInt(&dst.CORS.MaxAge, "SIMPLEBASE_HTTP_CORS_MAX_AGE")
	setEnvList(&dst.CORS.AllowedOrigins, "SIMPLEBASE_HTTP_CORS_ALLOWED_ORIGINS")
	setEnvList(&dst.TrustedProxies, "SIMPLEBASE_HTTP_TRUSTED_PROXIES")
	setEnvStr(&dst.PublicURL, "SIMPLEBASE_HTTP_PUBLIC_URL")
	setEnvInt(&dst.SecurityHeaders.HSTSMaxAge, "SIMPLEBASE_HTTP_HSTS_MAX_AGE")
	setEnvBool(&dst.SecurityHeaders.HSTSIncludeSubdomains, "SIMPLEBASE_HTTP_HSTS_INCLUDE_SUBDOMAINS")
	setEnvStr(&dst.SecurityHeaders.CSP, "SIMPLEBASE_HTTP_SECURITY_HEADERS_CSP")
}

func applyEnvFiles(dst *FilesConfig) {
	setEnvStr(&dst.TokenSecret, "SIMPLEBASE_FILES_TOKEN_SECRET")
	setEnvList(&dst.AllowedMIME, "SIMPLEBASE_FILES_ALLOWED_MIME")
}

func applyEnvBackup(dst *BackupConfig) {
	setEnvBool(&dst.Enabled, "SIMPLEBASE_BACKUP_ENABLED")
	setEnvBool(&dst.UploadToS3, "SIMPLEBASE_BACKUP_UPLOAD_TO_S3")
	setEnvInt(&dst.KeepLast, "SIMPLEBASE_BACKUP_KEEP_LAST")
	setEnvInt(&dst.KeepDays, "SIMPLEBASE_BACKUP_KEEP_DAYS")
	setEnvInt(&dst.MaxPerProject, "SIMPLEBASE_BACKUP_MAX_PER_PROJECT")
	setEnvDuration(&dst.SnapshotTimeout, "SIMPLEBASE_BACKUP_SNAPSHOT_TIMEOUT")
	setEnvStr(&dst.Dir, "SIMPLEBASE_BACKUP_DIR")
	setEnvStr(&dst.Schedule, "SIMPLEBASE_BACKUP_SCHEDULE")
	setEnvStr(&dst.MissedPolicy, "SIMPLEBASE_BACKUP_MISSED_POLICY")
}

func applyEnvSites(dst *SitesConfig) {
	// planv6.5：对象存储发布网站；planv6.7：子域名 / 路径两种方式。
	setEnvBool(&dst.Subdomain, "SIMPLEBASE_SITES_SUBDOMAIN")
	setEnvStr(&dst.PathPrefix, "SIMPLEBASE_SITES_PATH_PREFIX")
	setEnvStr(&dst.PublicBaseURL, "SIMPLEBASE_SITES_PUBLIC_BASE_URL")
	setEnvStr(&dst.BaseDomain, "SIMPLEBASE_SITES_BASE_DOMAIN")
	setEnvStr(&dst.URLScheme, "SIMPLEBASE_SITES_URL_SCHEME")
	setEnvInt(&dst.URLPort, "SIMPLEBASE_SITES_URL_PORT")
	setEnvStr(&dst.IndexDocument, "SIMPLEBASE_SITES_INDEX_DOCUMENT")
	setEnvBool(&dst.SpaFallback, "SIMPLEBASE_SITES_SPA_FALLBACK")
	setEnvStr(&dst.NotFoundDocument, "SIMPLEBASE_SITES_NOT_FOUND_DOCUMENT")
	setEnvDuration(&dst.CacheTTL, "SIMPLEBASE_SITES_CACHE_TTL")
	setEnvStr(&dst.CSP, "SIMPLEBASE_SITES_CSP")
}

func applyEnvInstance(dst *InstanceConfig) {
	setEnvStr(&dst.ID, "SIMPLEBASE_INSTANCE_ID")
	setEnvBool(&dst.Writable, "SIMPLEBASE_INSTANCE_WRITABLE")
	setEnvBool(&dst.Lease.Enabled, "SIMPLEBASE_INSTANCE_LEASE_ENABLED")
	setEnvDuration(&dst.Lease.TTL, "SIMPLEBASE_INSTANCE_LEASE_TTL")
	setEnvDuration(&dst.Lease.RenewInterval, "SIMPLEBASE_INSTANCE_LEASE_RENEW_INTERVAL")
	setEnvDuration(&dst.Lease.Grace, "SIMPLEBASE_INSTANCE_LEASE_GRACE")
	setEnvStr(&dst.Lease.OnLost, "SIMPLEBASE_INSTANCE_LEASE_ON_LOST")
	setEnvStr(&dst.Profile, "SIMPLEBASE_INSTANCE_PROFILE")
}

func applyEnvStorage(dst *StorageConfig) {
	setEnvStr(&dst.Database, "SIMPLEBASE_STORAGE_DATABASE")
	setEnvStr(&dst.Files, "SIMPLEBASE_STORAGE_FILES")
	setEnvStr(&dst.DataDir, "SIMPLEBASE_DATA_DIR")
}

func applyEnvDatabase(dst *DatabaseConfig) {
	setEnvStr(&dst.Engine, "SIMPLEBASE_DB_ENGINE")
	setEnvStr(&dst.CacheDir, "SIMPLEBASE_DB_CACHE_DIR")
	setEnvInt64(&dst.CacheMaxBytes, "SIMPLEBASE_DB_CACHE_MAX_BYTES")
	setEnvInt(&dst.CacheMaxDatabases, "SIMPLEBASE_DB_CACHE_MAX_DATABASES")
	setEnvDuration(&dst.IdleTimeout, "SIMPLEBASE_DB_IDLE_TIMEOUT")
	setEnvInt(&dst.MaxOpen, "SIMPLEBASE_DB_MAX_OPEN")
	applyEnvDuckLake(&dst.DuckLake)
}

func applyEnvAuth(dst *AuthConfig) {
	setEnvStr(&dst.APIKeyHashSecret, "SIMPLEBASE_AUTH_APIKEY_SECRET")
	setEnvStr(&dst.SessionSecret, "SIMPLEBASE_AUTH_SESSION_SECRET")
	setEnvStr(&dst.APIKeyHashSecrets, "SIMPLEBASE_AUTH_APIKEY_SECRETS")
	setEnvStr(&dst.BootstrapPassword, "SIMPLEBASE_BOOTSTRAP_PASSWORD")
}

func applyEnvLimits(dst *LimitsConfig) {
	setEnvBool(&dst.RateLimit.Enabled, "SIMPLEBASE_RATE_LIMIT_ENABLED")
	setEnvInt(&dst.RateLimit.Burst, "SIMPLEBASE_RATE_LIMIT_BURST")
	setEnvBool(&dst.RateLimit.ExemptSSE, "SIMPLEBASE_RATE_LIMIT_EXEMPT_SSE")
	setEnvInt64(&dst.MaxRequestBytes, "SIMPLEBASE_LIMITS_MAX_REQUEST_BYTES")
	setEnvInt(&dst.MaxQueryRows, "SIMPLEBASE_LIMITS_MAX_QUERY_ROWS")
	setEnvDuration(&dst.QueryTimeout, "SIMPLEBASE_LIMITS_QUERY_TIMEOUT")
	setEnvInt(&dst.MaxConcurrentQueries, "SIMPLEBASE_LIMITS_MAX_CONCURRENT_QUERIES")
	setEnvInt(&dst.MaxBatchStatements, "SIMPLEBASE_LIMITS_MAX_BATCH_STATEMENTS")
	setEnvInt(&dst.MaxSQLBytes, "SIMPLEBASE_LIMITS_MAX_SQL_BYTES")
	setEnvInt(&dst.MaxConcurrentGoRuns, "SIMPLEBASE_LIMITS_MAX_CONCURRENT_GO_RUNS")
	setEnvInt(&dst.MaxFilterScanRows, "SIMPLEBASE_LIMITS_MAX_FILTER_SCAN_ROWS")
	setEnvInt64(&dst.MaxImportBytes, "SIMPLEBASE_LIMITS_MAX_IMPORT_BYTES")
	setEnvInt(&dst.RealtimeMaxConns, "SIMPLEBASE_LIMITS_REALTIME_MAX_CONNS")
	setEnvInt(&dst.RateLimit.MaxBuckets, "SIMPLEBASE_RATE_LIMIT_MAX_BUCKETS")
	setEnvBool(&dst.RateLimit.API.Enabled, "SIMPLEBASE_RATE_LIMIT_API_ENABLED")
	setEnvInt(&dst.RateLimit.API.DefaultPerSecond, "SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND")
	setEnvInt(&dst.RateLimit.API.DefaultPerMinute, "SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE")
}

func applyEnvObservability(dst *ObservabilityConfig) {
	setEnvStr(&dst.LogLevel, "SIMPLEBASE_LOG_LEVEL")
	setEnvStr(&dst.LogFormat, "SIMPLEBASE_LOG_FORMAT")
	setEnvStr(&dst.LogOutput, "SIMPLEBASE_LOG_OUTPUT")
	setEnvStr(&dst.MetricsPath, "SIMPLEBASE_METRICS_PATH")
	setEnvBool(&dst.PerfStageTiming, "SIMPLEBASE_PERF_STAGE_TIMING")
	setEnvStr(&dst.MetricsAddress, "SIMPLEBASE_METRICS_ADDRESS")
	setEnvBool(&dst.PProf, "SIMPLEBASE_PPROF")
	setEnvStr(&dst.MetricsToken, "SIMPLEBASE_METRICS_TOKEN")
}

func applyEnvSystemDatabase(dst *SystemDatabaseConfig) {
	setEnvStr(&dst.Name, "SIMPLEBASE_SYSTEM_DB_NAME")
	setEnvDuration(&dst.MetricsFlushInterval, "SIMPLEBASE_METRICS_FLUSH_INTERVAL")
	setEnvDuration(&dst.LogFlushInterval, "SIMPLEBASE_LOG_FLUSH_INTERVAL")
	setEnvInt(&dst.LogKeepDays, "SIMPLEBASE_LOG_KEEP_DAYS")
}

// applyEnvDuckLake 应用 SIMPLEBASE_DUCKLAKE_* 环境变量（LookupEnv 语义：设置即覆盖，含空串）。
func applyEnvDuckLake(dst *DuckLakeConfig) {
	setEnvStr(&dst.CatalogEngine, "SIMPLEBASE_DUCKLAKE_CATALOG_ENGINE")
	setEnvStr(&dst.MemoryLimit, "SIMPLEBASE_DUCKLAKE_MEMORY_LIMIT")
	setEnvInt(&dst.Threads, "SIMPLEBASE_DUCKLAKE_THREADS")
	setEnvStr(&dst.ExtensionDir, "SIMPLEBASE_DUCKLAKE_EXTENSION_DIR")
	setEnvInt(&dst.DataInliningRowLimit, "SIMPLEBASE_DUCKLAKE_DATA_INLINING_ROW_LIMIT")
	setEnvStr(&dst.ParquetCompression, "SIMPLEBASE_DUCKLAKE_PARQUET_COMPRESSION")
	setEnvStr(&dst.TargetFileSize, "SIMPLEBASE_DUCKLAKE_TARGET_FILE_SIZE")
	setEnvBool(&dst.RequireCommitMessage, "SIMPLEBASE_DUCKLAKE_REQUIRE_COMMIT_MESSAGE")
	setEnvStr(&dst.CatalogSync.Mode, "SIMPLEBASE_DUCKLAKE_SYNC_MODE")
	if v, ok := os.LookupEnv("SIMPLEBASE_DUCKLAKE_SYNC_DEBOUNCE_MS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			dst.CatalogSync.Debounce = time.Duration(n) * time.Millisecond
		}
	}
	setEnvDuration(&dst.CatalogSync.Interval, "SIMPLEBASE_DUCKLAKE_SYNC_INTERVAL")
	setEnvDuration(&dst.CatalogSync.MaxLag, "SIMPLEBASE_DUCKLAKE_SYNC_MAX_LAG")
	setEnvInt(&dst.CatalogSync.KeepVersions, "SIMPLEBASE_DUCKLAKE_SYNC_KEEP_VERSIONS")
	setEnvDuration(&dst.Maintenance.CheckpointInterval, "SIMPLEBASE_DUCKLAKE_MAINT_CHECKPOINT_INTERVAL")
	setEnvDuration(&dst.Maintenance.ExpireOlderThan, "SIMPLEBASE_DUCKLAKE_MAINT_EXPIRE_OLDER_THAN")
	setEnvDuration(&dst.Maintenance.DeleteOlderThan, "SIMPLEBASE_DUCKLAKE_MAINT_DELETE_OLDER_THAN")
	setEnvFloat64(&dst.Maintenance.RewriteDeleteThreshold, "SIMPLEBASE_DUCKLAKE_MAINT_REWRITE_DELETE_THRESHOLD")
}

// applyEnvS3 应用 SIMPLEBASE_S3_* 环境变量（含密钥；LookupEnv 语义）。
func applyEnvS3(dst *S3Config) {
	setEnvStr(&dst.Endpoint, "SIMPLEBASE_S3_ENDPOINT")
	setEnvStr(&dst.Region, "SIMPLEBASE_S3_REGION")
	setEnvStr(&dst.Bucket, "SIMPLEBASE_S3_BUCKET")
	setEnvStr(&dst.Prefix, "SIMPLEBASE_S3_PREFIX")
	setEnvStr(&dst.AccessKey, "SIMPLEBASE_S3_ACCESS_KEY")
	setEnvStr(&dst.SecretKey, "SIMPLEBASE_S3_SECRET_KEY")
	setEnvStr(&dst.KMSKeyID, "SIMPLEBASE_S3_KMS_KEY_ID")
	setEnvBool(&dst.ForcePathStyle, "SIMPLEBASE_S3_FORCE_PATH_STYLE")
}

func applyEnvAgent(cfg *Config) {
	setEnvBool(&cfg.Agent.SkillsCLI, "SIMPLEBASE_AGENT_SKILLS_CLI")
	setEnvStr(&cfg.Agent.CLIPath, "SIMPLEBASE_AGENT_CLI_PATH")
	setEnvDuration(&cfg.Agent.DelegationTTL, "SIMPLEBASE_AGENT_DELEGATION_TTL")
	setEnvDuration(&cfg.Agent.ConfirmTimeout, "SIMPLEBASE_AGENT_CONFIRM_TIMEOUT")
	setEnvBool(&cfg.Agent.TraceLog, "SIMPLEBASE_AGENT_TRACE_LOG")
	setEnvBool(&cfg.Agent.MCP.Enabled, "SIMPLEBASE_AGENT_MCP_ENABLED")
	setEnvBool(&cfg.Agent.MCP.Builtin, "SIMPLEBASE_AGENT_MCP_BUILTIN")
	setEnvBool(&cfg.Agent.MCP.AllowHTTP, "SIMPLEBASE_AGENT_MCP_ALLOW_HTTP")
	if v, ok := os.LookupEnv("SIMPLEBASE_AGENT_MCP_MAX_SERVERS_PER_PROJECT"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Agent.MCP.MaxServersPerProject = n
		}
	}
	// ACP 运行时（唯一执行内核）。
	setEnvBool(&cfg.Agent.ACP.Enabled, "SIMPLEBASE_AGENT_ACP_ENABLED")
	setEnvStr(&cfg.Agent.ACP.Command, "SIMPLEBASE_AGENT_ACP_COMMAND")
	setEnvStr(&cfg.Agent.ACP.CodexPath, "SIMPLEBASE_AGENT_ACP_CODEX_PATH")
	setEnvStr(&cfg.Agent.ACP.LLMMode, "SIMPLEBASE_AGENT_ACP_LLM_MODE")
	setEnvDuration(&cfg.Agent.ACP.HandshakeTimeout, "SIMPLEBASE_AGENT_ACP_HANDSHAKE_TIMEOUT")
	setEnvDuration(&cfg.Agent.ACP.CloseGrace, "SIMPLEBASE_AGENT_ACP_CLOSE_GRACE")
	setEnvDuration(&cfg.Agent.ACP.QueueTimeout, "SIMPLEBASE_AGENT_ACP_QUEUE_TIMEOUT")
	setEnvStr(&cfg.Agent.ACP.SandboxMode, "SIMPLEBASE_AGENT_ACP_SANDBOX_MODE")
	setEnvStr(&cfg.Agent.ACP.WorkspaceRoot, "SIMPLEBASE_AGENT_ACP_WORKSPACE_ROOT")
	if v, ok := os.LookupEnv("SIMPLEBASE_AGENT_ACP_MAX_CONCURRENT_DEFAULT"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Agent.ACP.MaxConcurrentDefault = n
		}
	}
}

// applyEnvSandbox 映射 SIMPLEBASE_SANDBOX_* 环境变量。
func applyEnvSandbox(cfg *Config) {
	setEnvBool(&cfg.Sandbox.Enabled, "SIMPLEBASE_SANDBOX_ENABLED")
	setEnvStr(&cfg.Sandbox.Image, "SIMPLEBASE_SANDBOX_IMAGE")
	setEnvStr(&cfg.Sandbox.Network, "SIMPLEBASE_SANDBOX_NETWORK")
	setEnvDuration(&cfg.Sandbox.ExecTimeout, "SIMPLEBASE_SANDBOX_EXEC_TIMEOUT")
	setEnvDuration(&cfg.Sandbox.IdleTimeout, "SIMPLEBASE_SANDBOX_IDLE_TIMEOUT")
	setEnvDuration(&cfg.Sandbox.MaxDuration, "SIMPLEBASE_SANDBOX_MAX_DURATION")
	setEnvStr(&cfg.Sandbox.Backend, "SIMPLEBASE_SANDBOX_BACKEND")
	if v, ok := os.LookupEnv("SIMPLEBASE_SANDBOX_IMAGES"); ok {
		cfg.Sandbox.Images = nil
		cfg.Sandbox.Images = append(cfg.Sandbox.Images, strutil.SplitCSV(v)...)
	}
	setEnvInt(&cfg.Sandbox.MaxPerProject, "SIMPLEBASE_SANDBOX_MAX_PER_PROJECT")
	setEnvStr(&cfg.Sandbox.Root, "SIMPLEBASE_SANDBOX_ROOT")
	setEnvBool(&cfg.Sandbox.Terminal.Enabled, "SIMPLEBASE_SANDBOX_TERMINAL_ENABLED")
	setEnvStr(&cfg.Sandbox.SSH.Listen, "SIMPLEBASE_SANDBOX_SSH_LISTEN")
	// applevm 引导产物：E2E 宿主实例用环境变量注入，避免改 config.yaml。
	setEnvStr(&cfg.Sandbox.AppleVM.Kernel, "SIMPLEBASE_SANDBOX_APPLEVM_KERNEL")
	setEnvStr(&cfg.Sandbox.AppleVM.Initrd, "SIMPLEBASE_SANDBOX_APPLEVM_INITRD")
	setEnvStr(&cfg.Sandbox.AppleVM.Rootfs, "SIMPLEBASE_SANDBOX_APPLEVM_ROOTFS")
	setEnvInt(&cfg.Sandbox.AppleVM.CPUs, "SIMPLEBASE_SANDBOX_APPLEVM_CPUS")
	setEnvInt(&cfg.Sandbox.AppleVM.MemoryMiB, "SIMPLEBASE_SANDBOX_APPLEVM_MEMORY_MIB")
	setEnvInt(&cfg.Sandbox.AppleVM.DiskMiB, "SIMPLEBASE_SANDBOX_APPLEVM_DISK_MIB")
}

func applyEnvLLM(cfg *Config) {
	setEnvBool(&cfg.LLM.Enabled, "SIMPLEBASE_LLM_ENABLED")
	setEnvDuration(&cfg.LLM.AgentRunTimeout, "SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT")
	setEnvDuration(&cfg.LLM.AgentRunTimeoutMax, "SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX")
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
	// 简写默认超时 60s，可用 SIMPLEBASE_LLM_PROVIDER_TIMEOUT 调大（多轮工具调用建议 ≥120s）；
	// 非法或非正值与具名 provider 的 _TIMEOUT 一致，静默回落到 60s。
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
		setEnvStr(&p.APIKey, "SIMPLEBASE_LLM_PROVIDER_"+upper+"_API_KEY")
		setEnvStr(&p.BaseURL, "SIMPLEBASE_LLM_PROVIDER_"+upper+"_BASE_URL")
		setEnvStr(&p.DefaultModel, "SIMPLEBASE_LLM_PROVIDER_"+upper+"_DEFAULT_MODEL")
		if _, ok := os.LookupEnv("SIMPLEBASE_LLM_PROVIDER_" + upper + "_ALLOWED_MODELS"); ok {
			p.AllowedModels = envList("SIMPLEBASE_LLM_PROVIDER_" + upper + "_ALLOWED_MODELS")
		}
		setEnvDuration(&p.Timeout, "SIMPLEBASE_LLM_PROVIDER_"+upper+"_TIMEOUT")
		if p.Timeout == 0 {
			p.Timeout = 60 * time.Second
		}
		cfg.LLM.Providers[name] = p
	}
}

// setEnvStr 保留 LookupEnv 的“已设置空串也覆盖”语义。
func setEnvStr(dst *string, key string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

func setEnvList(dst *[]string, key string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = strutil.SplitCSV(v)
	}
}

func setEnvBool(dst *bool, key string) {
	if v, ok := os.LookupEnv(key); ok {
		b, err := strconv.ParseBool(v)
		if err == nil {
			*dst = b
		}
	}
}

func setEnvInt(dst *int, key string) {
	if v, ok := os.LookupEnv(key); ok {
		n, err := strconv.Atoi(v)
		if err == nil {
			*dst = n
		}
	}
}

func setEnvInt64(dst *int64, key string) {
	if v, ok := os.LookupEnv(key); ok {
		n, err := strconv.ParseInt(v, 10, 64)
		if err == nil {
			*dst = n
		}
	}
}

func setEnvFloat64(dst *float64, key string) {
	if v, ok := os.LookupEnv(key); ok {
		n, err := strconv.ParseFloat(v, 64)
		if err == nil {
			*dst = n
		}
	}
}

func setEnvDuration(dst *time.Duration, key string) {
	if v, ok := os.LookupEnv(key); ok {
		d, err := parseDuration(v)
		if err == nil {
			*dst = d
		}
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
