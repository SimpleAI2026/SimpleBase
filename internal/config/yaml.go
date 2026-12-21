// 文件说明：yaml.go — internal/config 的内部实现（yamlSecretPresence、rejectYAMLSecrets 等）
//
// 用法
//
//	type yamlSecretPresence（包内使用）
//	type yamlConfig（包内使用）
//	同包调用：yamlSecretPresence → config.go；rejectYAMLSecrets() → config.go；unmarshalYAML() → config.go
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, bench/perfbench 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/yaml.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] backup.go, config.go, env.go, http_boundary.go
//	[关键引用] yamlSecretPresence ← config.go
//
// 主要符号
//
//	type yamlSecretPresence struct {…}
//	rejectYAMLSecrets(s yamlSecretPresence) error
//	type yamlConfig struct {…}
//	type yamlBackup struct {…}
//	type yamlStorage struct {…}
//	type yamlHTTP struct {…}
//	applyYAML(cfg *Config, yc yamlConfig) (yamlSecretPresence, error)
//	applyYAMLValue(dst, src reflect.Value, secrets *yamlSecretPresence)
//	... 另有 29 个顶层符号

package config

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// yamlSecretPresence records whether the YAML file contained non-empty secret values.
// Secrets must come from environment variables or .env, never from YAML.
type yamlSecretPresence struct {
	s3Access         bool
	s3Secret         bool
	auth             bool
	llmKeys          bool
	sessionSecret    bool
	metricsToken     bool
	bootstrapPWD     bool
	apiKeySecretRing bool
}

// flag 按 secret tag 名返回对应 presence 标记指针。
func (s *yamlSecretPresence) flag(name string) *bool {
	switch name {
	case "s3Access":
		return &s.s3Access
	case "s3Secret":
		return &s.s3Secret
	case "auth":
		return &s.auth
	case "llmKeys":
		return &s.llmKeys
	case "sessionSecret":
		return &s.sessionSecret
	case "metricsToken":
		return &s.metricsToken
	case "bootstrapPWD":
		return &s.bootstrapPWD
	case "apiKeySecretRing":
		return &s.apiKeySecretRing
	}
	return nil
}

func rejectYAMLSecrets(s yamlSecretPresence) error {
	var which []string
	if s.s3Access {
		which = append(which, "s3.access_key")
	}
	if s.s3Secret {
		which = append(which, "s3.secret_key")
	}
	if s.auth {
		which = append(which, "auth.api_key_hash_secret")
	}
	if s.llmKeys {
		which = append(which, "llm.providers.*.api_key")
	}
	if s.sessionSecret {
		which = append(which, "auth.session_secret")
	}
	if s.metricsToken {
		which = append(which, "observability.metrics_token")
	}
	if s.bootstrapPWD {
		which = append(which, "auth.bootstrap_password")
	}
	if s.apiKeySecretRing {
		which = append(which, "auth.api_key_hash_secrets")
	}
	if len(which) == 0 {
		return nil
	}
	return fmt.Errorf("config: secret fields %s must come from environment (or IAM); remove them from YAML", strings.Join(which, ", "))
}

type yamlConfig struct {
	HTTP           yamlHTTP           `yaml:"http"`
	Instance       yamlInstance       `yaml:"instance"`
	Storage        yamlStorage        `yaml:"storage"`
	Database       yamlDatabase       `yaml:"database"`
	S3             yamlS3             `yaml:"s3"`
	Auth           yamlAuth           `yaml:"auth"`
	LLM            yamlLLM            `yaml:"llm"`
	Agent          yamlAgent          `yaml:"agent"`
	Sandbox        yamlSandbox        `yaml:"sandbox"`
	Limits         yamlLimits         `yaml:"limits"`
	Observability  yamlObservability  `yaml:"observability"`
	SystemDatabase yamlSystemDatabase `yaml:"system_database"`
	Backup         yamlBackup         `yaml:"backup"`
	Sites          yamlSites          `yaml:"sites"`
	Files          struct {
		AllowedMIME []string `yaml:"allowed_mime"`
	} `yaml:"files"`
}

type yamlSites struct {
	Subdomain        *bool   `yaml:"subdomain"`
	PathPrefix       *string `yaml:"path_prefix"`
	PublicBaseURL    *string `yaml:"public_base_url"`
	BaseDomain       *string `yaml:"base_domain"`
	URLScheme        *string `yaml:"url_scheme"`
	URLPort          *int    `yaml:"url_port"`
	IndexDocument    *string `yaml:"index_document"`
	NotFoundDocument *string `yaml:"not_found_document"`
	CacheTTL         yamlDur `yaml:"cache_ttl"`
	CSP              *string `yaml:"csp"`
}

type yamlBackup struct {
	Enabled         *bool   `yaml:"enabled"`
	Dir             *string `yaml:"dir"`
	UploadToS3      *bool   `yaml:"upload_to_s3"`
	Schedule        *string `yaml:"schedule"`
	KeepLast        *int    `yaml:"keep_last"`
	KeepDays        *int    `yaml:"keep_days"`
	MaxPerProject   *int    `yaml:"max_per_project"`
	SnapshotTimeout yamlDur `yaml:"snapshot_timeout"`
	MissedPolicy    *string `yaml:"missed_policy"`
}

type yamlStorage struct {
	Database *string `yaml:"database"`
	Files    *string `yaml:"files"`
	DataDir  *string `yaml:"data_dir"`
}

type yamlHTTP struct {
	Address         *string  `yaml:"address"`
	ReadTimeout     yamlDur  `yaml:"read_timeout"`
	WriteTimeout    yamlDur  `yaml:"write_timeout"`
	IdleTimeout     yamlDur  `yaml:"idle_timeout"`
	ShutdownTimeout yamlDur  `yaml:"shutdown_timeout"`
	Gzip            *bool    `yaml:"gzip"`
	TrustedProxies  []string `yaml:"trusted_proxies"`
	CORS            yamlCORS `yaml:"cors"`
	PublicURL       *string  `yaml:"public_url"`
	SecurityHeaders struct {
		HSTSMaxAge         *int    `yaml:"hsts_max_age"`
		HSTSIncludeSubdoms *bool   `yaml:"hsts_include_subdomains"`
		CSP                *string `yaml:"csp"`
	} `yaml:"security_headers"`
}

type yamlCORS struct {
	Enabled          *bool    `yaml:"enabled"`
	AllowedOrigins   []string `yaml:"allowed_origins"`
	AllowedMethods   []string `yaml:"allowed_methods"`
	AllowedHeaders   []string `yaml:"allowed_headers"`
	ExposedHeaders   []string `yaml:"exposed_headers"`
	AllowCredentials *bool    `yaml:"allow_credentials"`
	MaxAge           *int     `yaml:"max_age"`
}

type yamlRateLimit struct {
	Enabled *bool `yaml:"enabled"`
	Rules   []struct {
		Match  *string `yaml:"match"`
		Max    *int    `yaml:"max"`
		Window yamlDur `yaml:"window"`
		Key    *string `yaml:"key"`
	} `yaml:"rules"`
	Burst      *int  `yaml:"burst"`
	ExemptSSE  *bool `yaml:"exempt_sse"`
	MaxBuckets *int  `yaml:"max_buckets"`
	API        struct {
		Enabled          *bool `yaml:"enabled"`
		DefaultPerSecond *int  `yaml:"default_per_second"`
		DefaultPerMinute *int  `yaml:"default_per_minute"`
	} `yaml:"api"`
}

type yamlInstance struct {
	ID       *string           `yaml:"id"`
	Writable *bool             `yaml:"writable"`
	Lease    yamlInstanceLease `yaml:"lease"`
	Profile  *string           `yaml:"profile"`
}

type yamlInstanceLease struct {
	Enabled       *bool   `yaml:"enabled"`
	TTL           yamlDur `yaml:"ttl"`
	RenewInterval yamlDur `yaml:"renew_interval"`
	Grace         yamlDur `yaml:"grace"`
	OnLost        *string `yaml:"on_lost"`
}

type yamlDatabase struct {
	Engine            *string      `yaml:"engine"`
	CacheDir          *string      `yaml:"cache_dir"`
	CacheMaxBytes     *int64       `yaml:"cache_max_bytes"`
	CacheMaxDatabases *int         `yaml:"cache_max_databases"`
	IdleTimeout       yamlDur      `yaml:"idle_timeout"`
	MaxOpen           *int         `yaml:"max_open"`
	DuckLake          yamlDuckLake `yaml:"ducklake"`
}

type yamlDuckLake struct {
	CatalogEngine        *string           `yaml:"catalog_engine"`
	MemoryLimit          *string           `yaml:"memory_limit"`
	Threads              *int              `yaml:"threads"`
	ExtensionDir         *string           `yaml:"extension_dir"`
	DataInliningRowLimit *int              `yaml:"data_inlining_row_limit"`
	ParquetCompression   *string           `yaml:"parquet_compression"`
	TargetFileSize       *string           `yaml:"target_file_size"`
	RequireCommitMessage *bool             `yaml:"require_commit_message"`
	CatalogSync          yamlCatalogSync   `yaml:"catalog_sync"`
	Maintenance          yamlDuckLakeMaint `yaml:"maintenance"`
}

type yamlCatalogSync struct {
	Mode         *string `yaml:"mode"`
	Debounce     yamlDur `yaml:"debounce"`
	DebounceMS   *int    `yaml:"debounce_ms"` // compat alias for one release
	Interval     yamlDur `yaml:"interval"`
	MaxLag       yamlDur `yaml:"max_lag"`
	KeepVersions *int    `yaml:"keep_versions"`
}

type yamlDuckLakeMaint struct {
	CheckpointInterval     yamlDur  `yaml:"checkpoint_interval"`
	ExpireOlderThan        yamlDur  `yaml:"expire_older_than"`
	DeleteOlderThan        yamlDur  `yaml:"delete_older_than"`
	RewriteDeleteThreshold *float64 `yaml:"rewrite_delete_threshold"`
}

type yamlS3 struct {
	Endpoint       *string `yaml:"endpoint"`
	Region         *string `yaml:"region"`
	Bucket         *string `yaml:"bucket"`
	Prefix         *string `yaml:"prefix"`
	AccessKey      *string `yaml:"access_key" secret:"s3Access"`
	SecretKey      *string `yaml:"secret_key" secret:"s3Secret"`
	KMSKeyID       *string `yaml:"kms_key_id"`
	ForcePathStyle *bool   `yaml:"force_path_style"`
}

type yamlAuth struct {
	APIKeyHashSecret  *string `yaml:"api_key_hash_secret" secret:"auth"`
	SessionSecret     *string `yaml:"session_secret" secret:"sessionSecret"`
	APIKeyHashSecrets *string `yaml:"api_key_hash_secrets" secret:"apiKeySecretRing"`
	BootstrapPassword *string `yaml:"bootstrap_password" secret:"bootstrapPWD"`
}

type yamlLLM struct {
	Enabled                   *bool                   `yaml:"enabled"`
	Providers                 map[string]yamlProvider `yaml:"providers"`
	AgentRunTimeout           yamlDur                 `yaml:"agent_run_timeout"`
	AgentRunTimeoutMax        yamlDur                 `yaml:"agent_run_timeout_max"`
	ResponsesDefaultMaxTokens *int                    `yaml:"responses_default_max_tokens"`
}

type yamlAgent struct {
	SkillsCLI       *bool   `yaml:"skills_cli"`
	CLIPath         *string `yaml:"cli_path"`
	DelegationTTL   yamlDur `yaml:"delegation_ttl"`
	ConfirmTimeout  yamlDur `yaml:"confirm_timeout"`
	QuestionTimeout yamlDur `yaml:"question_timeout"`
	TraceLog        *bool   `yaml:"trace_log"`

	MCP yamlMCP `yaml:"mcp"`
	ACP yamlACP `yaml:"acp"`
}

type yamlMCP struct {
	Enabled              *bool `yaml:"enabled"`
	Builtin              *bool `yaml:"builtin"`
	AllowHTTP            *bool `yaml:"allow_http"`
	MaxServersPerProject *int  `yaml:"max_servers_per_project"`
}

type yamlACP struct {
	Enabled              *bool   `yaml:"enabled"`
	Command              *string `yaml:"command"`
	CodexPath            *string `yaml:"codex_path"`
	LLMMode              *string `yaml:"llm_mode"`
	HandshakeTimeout     yamlDur `yaml:"handshake_timeout"`
	CloseGrace           yamlDur `yaml:"close_grace"`
	QueueTimeout         yamlDur `yaml:"queue_timeout"`
	SandboxMode          *string `yaml:"sandbox_mode"`
	MaxConcurrentDefault *int    `yaml:"max_concurrent_default"`
	WorkspaceRoot        *string `yaml:"workspace_root"`
}

type yamlProvider struct {
	APIKey        *string  `yaml:"api_key" secret:"llmKeys"`
	BaseURL       *string  `yaml:"base_url"`
	DefaultModel  *string  `yaml:"default_model"`
	AllowedModels []string `yaml:"allowed_models"`
	Timeout       yamlDur  `yaml:"timeout"`
}

type yamlLimits struct {
	MaxRequestBytes      *int64        `yaml:"max_request_bytes"`
	MaxQueryRows         *int          `yaml:"max_query_rows"`
	QueryTimeout         yamlDur       `yaml:"query_timeout"`
	MaxConcurrentQueries *int          `yaml:"max_concurrent_queries"`
	MaxBatchStatements   *int          `yaml:"max_batch_statements"`
	MaxSQLBytes          *int          `yaml:"max_sql_bytes"`
	MaxConcurrentGoRuns  *int          `yaml:"max_concurrent_go_runs"`
	MaxFilterScanRows    *int          `yaml:"max_filter_scan_rows"`
	MaxImportBytes       *int64        `yaml:"max_import_bytes"`
	RealtimeMaxConns     *int          `yaml:"realtime_max_conns"`
	RateLimit            yamlRateLimit `yaml:"rate_limit"`
}

type yamlSandbox struct {
	Enabled        *bool    `yaml:"enabled"`
	Image          *string  `yaml:"image"`
	CPUs           *int     `yaml:"cpus"`
	MemoryMiB      *int     `yaml:"memory_mib"`
	MaxDuration    yamlDur  `yaml:"max_duration"`
	IdleTimeout    yamlDur  `yaml:"idle_timeout"`
	ExecTimeout    yamlDur  `yaml:"exec_timeout"`
	MaxOutputBytes *int     `yaml:"max_output_bytes"`
	MaxFileBytes   *int     `yaml:"max_file_bytes"`
	Network        *string  `yaml:"network"`
	Workdir        *string  `yaml:"workdir"`
	Backend        *string  `yaml:"backend"`
	Images         []string `yaml:"images"`
	ExecTimeoutMax yamlDur  `yaml:"exec_timeout_max"`
	MaxPerProject  *int     `yaml:"max_per_project"`
	ReapInterval   yamlDur  `yaml:"reap_interval"`
	Root           *string  `yaml:"root"`
	PidsMax        *int64   `yaml:"pids_max"`
	BwrapPath      *string  `yaml:"bwrap_path"`
	HelperPath     *string  `yaml:"helper_path"`

	Terminal struct {
		Enabled               *bool   `yaml:"enabled"`
		MaxSessionsPerSandbox *int    `yaml:"max_sessions_per_sandbox"`
		IdleTimeout           yamlDur `yaml:"idle_timeout"`
	} `yaml:"terminal"`
	SSH struct {
		Listen      *string `yaml:"listen"`
		HostKeyPath *string `yaml:"host_key_path"`
	} `yaml:"ssh"`
	E2B struct {
		DefaultTemplate *string `yaml:"default_template"`
		EnvdVersion     *string `yaml:"envd_version"`
	} `yaml:"e2b"`
}

type yamlObservability struct {
	LogLevel        *string `yaml:"log_level"`
	LogFormat       *string `yaml:"log_format"`
	LogOutput       *string `yaml:"log_output"`
	MetricsPath     *string `yaml:"metrics_path"`
	PerfStageTiming *bool   `yaml:"perf_stage_timing"`
	MetricsAddress  *string `yaml:"metrics_address"`
	PProf           *bool   `yaml:"pprof"`
	MetricsToken    *string `yaml:"metrics_token" secret:"metricsToken"`
}

type yamlSystemDatabase struct {
	Name                 *string `yaml:"name"`
	MetricsFlushInterval yamlDur `yaml:"metrics_flush_interval"`
	LogFlushInterval     yamlDur `yaml:"log_flush_interval"`
	LogKeepDays          *int    `yaml:"log_keep_days"`
}

// yamlDur unmarshals Go durations plus the "Nd" day suffix used in DuckLake maintenance.
type yamlDur struct {
	set bool
	d   time.Duration
}

func (d *yamlDur) UnmarshalYAML(n *yaml.Node) error {
	if n == nil || n.Kind == 0 {
		return nil
	}
	if n.Kind == yaml.ScalarNode && (n.Tag == "!!null" || n.Value == "" || n.Value == "null" || n.Value == "~") {
		return nil
	}
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("invalid duration (want string, got %s)", n.ShortTag())
	}
	parsed, err := parseDuration(n.Value)
	if err != nil {
		return err
	}
	d.set = true
	d.d = parsed
	return nil
}

func unmarshalYAML(data []byte) (yamlConfig, error) {
	var yc yamlConfig
	if err := yaml.Unmarshal(data, &yc); err != nil {
		return yamlConfig{}, err
	}
	return yc, nil
}

// applyYAML 把声明式 YAML 树按 yaml tag 通用映射到 cfg：
// 指针字段非 nil 才覆盖、yamlDur 需 set 标记、切片按值拷贝、密钥字段标记 presence，
// 供 rejectYAMLSecrets 在加载尾部拒绝。
func applyYAML(cfg *Config, yc yamlConfig) (yamlSecretPresence, error) {
	var secrets yamlSecretPresence
	applyYAMLValue(reflect.ValueOf(cfg).Elem(), reflect.ValueOf(yc), &secrets)
	// catalog_sync.debounce_ms 是 debounce 的兼容别名，仅在 debounce 未设置时生效。
	if !yc.Database.DuckLake.CatalogSync.Debounce.set {
		if ms := yc.Database.DuckLake.CatalogSync.DebounceMS; ms != nil {
			cfg.Database.DuckLake.CatalogSync.Debounce = time.Duration(*ms) * time.Millisecond
		}
	}
	return secrets, nil
}

var yamlDurType = reflect.TypeOf(yamlDur{})

// applyYAMLValue 按类型递归映射：yamlDur→Duration、指针非 nil 覆盖、
// 结构体按 yaml tag 对齐、map/slice 按值重建、标量直接赋值。
func applyYAMLValue(dst, src reflect.Value, secrets *yamlSecretPresence) {
	if !src.IsValid() || !dst.IsValid() {
		return
	}
	if src.Type() == yamlDurType {
		if d, ok := src.Interface().(yamlDur); ok && d.set && dst.CanSet() {
			dst.SetInt(int64(d.d))
		}
		return
	}
	if src.Kind() == reflect.Pointer {
		if !src.IsNil() {
			applyYAMLValue(dst, src.Elem(), secrets)
		}
		return
	}
	switch src.Kind() {
	case reflect.Struct:
		if dst.Kind() != reflect.Struct {
			return
		}
		t := src.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			tag := sf.Tag.Get("yaml")
			if tag == "" || tag == "-" {
				continue
			}
			df, ok := yamlDestField(dst, tag)
			if !ok {
				continue // 兼容别名（如 debounce_ms）由 applyYAML 收尾处理
			}
			if name := sf.Tag.Get("secret"); name != "" {
				applyYAMLSecret(df, src.Field(i), secrets.flag(name))
				continue
			}
			applyYAMLValue(df, src.Field(i), secrets)
		}
	case reflect.Map:
		applyYAMLMap(dst, src, secrets)
	case reflect.Slice:
		applyYAMLSlice(dst, src, secrets)
	default:
		if dst.CanSet() && src.Type().AssignableTo(dst.Type()) {
			dst.Set(src)
		}
	}
}

// yamlDestField 按 yaml tag 在目标结构体中定位字段。
func yamlDestField(dst reflect.Value, tag string) (reflect.Value, bool) {
	t := dst.Type()
	for i := 0; i < t.NumField(); i++ {
		if t.Field(i).Tag.Get("yaml") == tag {
			return dst.Field(i), true
		}
	}
	return reflect.Value{}, false
}

// applyYAMLSecret 应用密钥值并记录非空 presence，供加载尾部统一拒绝。
func applyYAMLSecret(dst, src reflect.Value, present *bool) {
	if src.Kind() == reflect.Pointer {
		if src.IsNil() {
			return
		}
		src = src.Elem()
	}
	if !dst.CanSet() || dst.Kind() != reflect.String || src.Kind() != reflect.String {
		return
	}
	dst.SetString(src.String())
	if src.String() != "" && present != nil {
		*present = true
	}
}

// applyYAMLMap 逐项合并 map[string]<struct>：保留目标已有值，未命中键创建零值。
func applyYAMLMap(dst, src reflect.Value, secrets *yamlSecretPresence) {
	if src.IsNil() || dst.Kind() != reflect.Map || dst.Type().Key().Kind() != reflect.String ||
		dst.Type().Elem().Kind() != reflect.Struct {
		return
	}
	if dst.IsNil() {
		dst.Set(reflect.MakeMap(dst.Type()))
	}
	providerType := reflect.TypeOf(ProviderConfig{})
	for _, k := range src.MapKeys() {
		entry := reflect.New(dst.Type().Elem()).Elem()
		if existing := dst.MapIndex(k); existing.IsValid() {
			entry.Set(existing)
		}
		applyYAMLValue(entry, src.MapIndex(k), secrets)
		if dst.Type().Elem() == providerType {
			// 供应商未配置 timeout 时默认 60s（与旧 applyYAMLLLM 一致）。
			if f := entry.FieldByName("Timeout"); f.IsValid() && f.Int() == 0 {
				f.SetInt(int64(60 * time.Second))
			}
		}
		dst.SetMapIndex(k, entry)
	}
}

// applyYAMLSlice 切片按值重建：字符串切片空输入落为 nil，结构体切片逐项映射。
func applyYAMLSlice(dst, src reflect.Value, secrets *yamlSecretPresence) {
	if src.IsNil() || dst.Kind() != reflect.Slice {
		return
	}
	if src.Type().Elem().Kind() == reflect.String {
		if src.Len() == 0 {
			dst.Set(reflect.Zero(dst.Type()))
			return
		}
		out := reflect.MakeSlice(dst.Type(), src.Len(), src.Len())
		reflect.Copy(out, src)
		dst.Set(out)
		return
	}
	out := reflect.MakeSlice(dst.Type(), src.Len(), src.Len())
	for i := 0; i < src.Len(); i++ {
		applyYAMLValue(out.Index(i), src.Index(i), secrets)
	}
	dst.Set(out)
}
