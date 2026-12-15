// Package config 读取并校验系统启动配置，业务配置留在 PostgreSQL。
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// clientVersionPattern 只接受 x.y.z 形式，与 anthropicclaude.ValidClaudeCodeVersion 保持一致。
var clientVersionPattern = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,6}$`)

// loopbackHost 判断 host 是否只对本机可达。空 host（如 ":6060"）表示监听所有接口，必须拒绝。
func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type Config struct {
	Environment string
	HTTPAddr    string
	// PprofAddr 是 net/http/pprof 调试端点的监听地址，空表示不启用。端点会暴露堆内存与
	// goroutine 栈（其中可能含凭据），因此只允许回环地址，且不挂在主 HTTP 端口上。
	PprofAddr            string
	ReadHeaderTimeout    time.Duration
	BodyReadTimeout      time.Duration
	IdleTimeout          time.Duration
	ShutdownTimeout      time.Duration
	StartupTimeout       time.Duration
	HealthTimeout        time.Duration
	LogLevel             slog.Level
	LogFilePath          string
	LogFileMaxSizeMB     int
	LogFileMaxBackups    int
	LogFileRetentionDays int
	Postgres             Postgres
	Redis                Redis
	AutoMigrate          bool
	CORS                 CORS
	Security             Security
	Gateway              Gateway
	Usage                Usage
	Billing              Billing
	Knowledge            Knowledge
}

// Knowledge 是知识库的系统配置。
type Knowledge struct {
	// StorageDriver 是新上传原件的存储方式，第一版只支持 local。
	StorageDriver string
	// FileDir 是本地存储根目录；相对路径按工作目录解析，多实例部署时必须共享。
	FileDir string
	// UploadMaxBytes 与 UploadMaxFiles 是单个文件的大小上限与每次上传的文件数上限。
	UploadMaxBytes int64
	UploadMaxFiles int
	// UploadReadTimeout 是读取一次上传请求体的时限。
	UploadReadTimeout time.Duration
	// WorkerInterval、WorkerBatch、WorkerLockTTL 是后台处理任务的轮询间隔、每轮领取数（也是并发数）与处理锁有效期。
	WorkerInterval time.Duration
	WorkerBatch    int
	WorkerLockTTL  time.Duration
	// EmbedTimeout 是单次向量化调用的超时。
	EmbedTimeout time.Duration
	// PDFMaxPages 与 PDFParseTimeout 是单个 PDF 的页数上限与解析超时。
	PDFMaxPages     int
	PDFParseTimeout time.Duration
	// PDFVisionMaxPages 是单个 PDF 交给视觉模型转写的页数上限；PDFVisionPageTimeout 是单页渲染加转写的超时；
	// PDFVisionMaxEdge 是渲染图片的长边上限（像素）。
	PDFVisionMaxPages    int
	PDFVisionPageTimeout time.Duration
	PDFVisionMaxEdge     int
}

type Usage struct {
	QueueSize, BatchSize                         int
	FlushInterval, WriteTimeout, ShutdownTimeout time.Duration
}

type Billing struct {
	SettlementInterval, SettlementGrace, SettlementTimeout time.Duration
	RatingInterval, RatingTimeout                          time.Duration
	RatingPageSize                                         int32
}

type Gateway struct {
	MaxBodyBytes                                                 int64
	RequestTimeout, HeaderTimeout, BodyReadTimeout, WriteTimeout time.Duration
	// StreamIdleTimeout 是上游响应体连续无数据的最长等待时间；0 表示不限制，仅受 RequestTimeout 约束。
	StreamIdleTimeout                                                             time.Duration
	IdentityCacheTTL, RouteCacheTTL                                               time.Duration
	CodexExecutable                                                               string
	SubscriptionRefreshAhead, SubscriptionRefreshInterval, SubscriptionRunTimeout time.Duration
	SubscriptionRefreshCredentialTimeout                                          time.Duration
	SubscriptionRefreshConcurrency                                                int
	// CodexClientVersion 是订阅模型目录的兼容版本；为空时使用内置默认版本。
	CodexClientVersion string
	// ClaudeCodeVersion 是 Claude 订阅请求声明的 Claude Code 版本；为空时使用内置默认版本。
	ClaudeCodeVersion string
	Development       bool
}

type Security struct {
	MasterKey         string
	JWTSecret         string
	MaxLoginFailures  int64
	LoginLockDuration time.Duration
}

type Postgres struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	SSLMode  string
	MaxConns int32
}

type Redis struct {
	Host     string
	Port     int
	Database int
	Password string
}

type CORS struct {
	Enabled bool
	Origins []string
}

// Load 不修改进程环境。除 MASTER_KEY 固定来自所选配置文件外，
// 其他配置的优先级为 System ENV > .env.{环境} > .env > 默认值。
// path 指向通用文件；环境文件在同一目录中，名称为 path + "." + 环境。
func Load(path string) (Config, error) {
	return load(path, os.LookupEnv)
}

// LoadForEnvironment 用于重启时复用上次启动所选环境，其余配置仍按既有优先级读取。
func LoadForEnvironment(path, environment string) (Config, error) {
	return load(path, func(key string) (string, bool) {
		if key == "APP_ENV" {
			return environment, true
		}
		return os.LookupEnv(key)
	})
}

func load(path string, systemLookup func(string) (string, bool)) (Config, error) {
	lookup, err := layeredLookup(path, systemLookup)
	if err != nil {
		return Config{}, err
	}
	return parse(lookup)
}

// Environment 只读取所选环境，不返回其他配置值。
func Environment(path string) (string, error) {
	lookup, err := layeredLookup(path, os.LookupEnv)
	if err != nil {
		return "", err
	}
	value, _ := lookup("APP_ENV")
	return value, nil
}

// LoadHealthcheckAddress 复用分层配置，不校验或连接数据库。
func LoadHealthcheckAddress(path string) (string, error) {
	lookup, err := layeredLookup(path, os.LookupEnv)
	if err != nil {
		return "", err
	}
	addr, ok := lookup("HTTP_ADDR")
	if !ok {
		addr = ":9527"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", errors.New("HTTP_ADDR must be host:port")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", errors.New("HTTP_ADDR port is invalid")
	}
	return addr, nil
}

func layeredLookup(path string, systemLookup func(string) (string, bool)) (func(string) (string, bool), error) {
	values, err := readOptionalEnv(path, ".env")
	if err != nil {
		return nil, err
	}
	// Master Key 固定来自所选通用配置文件，不允许环境覆盖文件或进程环境改变它。
	masterKey, masterKeyConfigured := values["MASTER_KEY"]
	environment, ok := systemLookup("APP_ENV")
	if !ok {
		environment, ok = values["APP_ENV"]
		if !ok {
			environment = "dev"
		}
	}
	environment, err = normalizeEnvironment(environment)
	if err != nil {
		return nil, err
	}
	overrides, err := readOptionalEnv(path+"."+environment, ".env."+environment)
	if err != nil {
		return nil, err
	}
	if _, ok := overrides["APP_ENV"]; ok {
		return nil, errors.New("APP_ENV must be set in system environment or .env, not in an environment-specific file")
	}
	for key, value := range overrides {
		values[key] = value
	}
	return func(key string) (string, bool) {
		if key == "APP_ENV" {
			return environment, true
		}
		if key == "MASTER_KEY" {
			return masterKey, masterKeyConfigured
		}
		if value, ok := systemLookup(key); ok {
			return value, true
		}
		value, ok := values[key]
		return value, ok
	}, nil
}

func readOptionalEnv(path, label string) (map[string]string, error) {
	values, err := godotenv.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		// 解析错误可能含有配置原文，不能向日志传播。
		return nil, fmt.Errorf("cannot read or parse %s file", label)
	}
	return values, nil
}

func normalizeEnvironment(value string) (string, error) {
	switch value {
	case "dev", "development":
		return "dev", nil
	case "test":
		return "test", nil
	case "prod", "production":
		return "prod", nil
	default:
		return "", errors.New("APP_ENV must be dev, test or prod")
	}
}

func parse(lookup func(string) (string, bool)) (Config, error) {
	var problems []error
	get := func(key, fallback string) string {
		if value, ok := lookup(key); ok {
			return value
		}
		return fallback
	}
	duration := func(key, fallback string) time.Duration {
		value, err := time.ParseDuration(get(key, fallback))
		if err != nil || value <= 0 {
			problems = append(problems, fmt.Errorf("%s must be a positive duration", key))
		}
		return value
	}
	durationAllowZero := func(key, fallback string) time.Duration {
		value, err := time.ParseDuration(get(key, fallback))
		if err != nil || value < 0 {
			problems = append(problems, fmt.Errorf("%s must be a non-negative duration", key))
		}
		return value
	}
	boolean := func(key, fallback string) bool {
		value, err := strconv.ParseBool(get(key, fallback))
		if err != nil {
			problems = append(problems, fmt.Errorf("%s must be a boolean", key))
		}
		return value
	}
	integerRange := func(key, fallback string, min, max int) int {
		value, err := strconv.Atoi(get(key, fallback))
		if err != nil || value < min || value > max {
			problems = append(problems, fmt.Errorf("%s must be between %d and %d", key, min, max))
		}
		return value
	}
	integer := func(key, fallback string, max int) int {
		return integerRange(key, fallback, 1, max)
	}
	nonNegativeInteger := func(key, fallback string, max int) int {
		value, err := strconv.Atoi(get(key, fallback))
		if err != nil || value < 0 || value > max {
			problems = append(problems, fmt.Errorf("%s must be between 0 and %d", key, max))
		}
		return value
	}
	cfg := Config{
		Environment:          get("APP_ENV", "dev"),
		HTTPAddr:             get("HTTP_ADDR", ":9527"),
		PprofAddr:            strings.TrimSpace(get("PPROF_ADDR", "")),
		ReadHeaderTimeout:    duration("HTTP_READ_HEADER_TIMEOUT", "5s"),
		BodyReadTimeout:      duration("HTTP_BODY_READ_TIMEOUT", "30s"),
		IdleTimeout:          duration("HTTP_IDLE_TIMEOUT", "120s"),
		ShutdownTimeout:      duration("SHUTDOWN_TIMEOUT", "20s"),
		StartupTimeout:       duration("STARTUP_TIMEOUT", "30s"),
		HealthTimeout:        duration("HEALTH_CHECK_TIMEOUT", "2s"),
		LogFilePath:          strings.TrimSpace(get("LOG_FILE_PATH", "")),
		LogFileMaxSizeMB:     integer("LOG_FILE_MAX_SIZE_MB", "100", 10240),
		LogFileMaxBackups:    integer("LOG_FILE_MAX_BACKUPS", "10", 1000),
		LogFileRetentionDays: nonNegativeInteger("LOG_FILE_RETENTION_DAYS", "7", 3650),
		AutoMigrate:          boolean("MIGRATIONS_AUTO_APPLY", "true"),
		Postgres: Postgres{
			Host:     get("POSTGRES_HOST", "127.0.0.1"),
			Port:     integer("POSTGRES_PORT", "5432", 65535),
			Database: get("POSTGRES_DB", "zentrola"),
			User:     get("POSTGRES_USER", "postgres"),
			Password: get("POSTGRES_PASSWORD", ""),
			SSLMode:  get("POSTGRES_SSLMODE", "disable"),
			MaxConns: int32(integerRange("POSTGRES_MAX_CONNS", "10", 2, 1000)),
		},
		Redis: Redis{
			Host:     get("REDIS_HOST", "127.0.0.1"),
			Port:     integer("REDIS_PORT", "6379", 65535),
			Database: nonNegativeInteger("REDIS_DB", "2", 1000000),
			Password: get("REDIS_PASSWORD", ""),
		},
		CORS: CORS{Enabled: boolean("CORS_ENABLED", "false")},
		Usage: Usage{
			QueueSize: integer("USAGE_QUEUE_SIZE", "10000", 1000000), BatchSize: integer("USAGE_BATCH_SIZE", "100", 10000),
			FlushInterval: duration("USAGE_FLUSH_INTERVAL", "500ms"), WriteTimeout: duration("USAGE_WRITE_TIMEOUT", "3s"), ShutdownTimeout: duration("USAGE_SHUTDOWN_TIMEOUT", "5s"),
		},
		Billing: Billing{
			SettlementInterval: duration("BILLING_SETTLEMENT_INTERVAL", "1h"),
			SettlementGrace:    durationAllowZero("BILLING_SETTLEMENT_GRACE", "10m"),
			SettlementTimeout:  duration("BILLING_SETTLEMENT_TIMEOUT", "5m"),
			RatingInterval:     duration("BILLING_API_KEY_RATING_INTERVAL", "1m"),
			RatingTimeout:      duration("BILLING_API_KEY_RATING_TIMEOUT", "50s"),
			RatingPageSize:     int32(integer("BILLING_API_KEY_RATING_PAGE_SIZE", "500", 5000)),
		},
		Gateway: Gateway{
			MaxBodyBytes:                         int64(integer("GATEWAY_MAX_BODY_BYTES", "67108864", 128<<20)),
			RequestTimeout:                       duration("GATEWAY_REQUEST_TIMEOUT", "15m"),
			HeaderTimeout:                        duration("GATEWAY_HEADER_TIMEOUT", "120s"),
			StreamIdleTimeout:                    durationAllowZero("GATEWAY_STREAM_IDLE_TIMEOUT", "300s"),
			BodyReadTimeout:                      duration("GATEWAY_BODY_READ_TIMEOUT", "30s"),
			WriteTimeout:                         duration("GATEWAY_WRITE_TIMEOUT", "30s"),
			IdentityCacheTTL:                     duration("GATEWAY_IDENTITY_CACHE_TTL", "10m"),
			RouteCacheTTL:                        duration("GATEWAY_ROUTE_CACHE_TTL", "1m"),
			CodexExecutable:                      strings.TrimSpace(get("CODEX_EXECUTABLE", "codex")),
			CodexClientVersion:                   strings.TrimSpace(get("CODEX_CLIENT_VERSION", "")),
			SubscriptionRefreshAhead:             duration("CODEX_SUBSCRIPTION_REFRESH_AHEAD", "30m"),
			SubscriptionRefreshInterval:          duration("CODEX_SUBSCRIPTION_REFRESH_INTERVAL", "1m"),
			SubscriptionRunTimeout:               duration("CODEX_SUBSCRIPTION_REFRESH_RUN_TIMEOUT", "4m"),
			SubscriptionRefreshCredentialTimeout: duration("CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT", "45s"),
			SubscriptionRefreshConcurrency:       integer("CODEX_SUBSCRIPTION_REFRESH_CONCURRENCY", "4", 128),
			ClaudeCodeVersion:                    strings.TrimSpace(get("CLAUDE_CODE_VERSION", "")),
		},
		Knowledge: Knowledge{
			StorageDriver: strings.ToLower(strings.TrimSpace(get("KNOWLEDGE_STORAGE_DRIVER", "local"))),
			FileDir:       strings.TrimSpace(get("KNOWLEDGE_FILE_DIR", "data/knowledge")),
			// 单个文件最大 100 MiB，避免请求体上限（单个上限 × 文件数）溢出或占用过多内存。
			UploadMaxBytes:    int64(integer("KNOWLEDGE_UPLOAD_MAX_BYTES", "10485760", 100<<20)),
			UploadMaxFiles:    integer("KNOWLEDGE_UPLOAD_MAX_FILES", "20", 100),
			UploadReadTimeout: duration("KNOWLEDGE_UPLOAD_READ_TIMEOUT", "5m"),
			WorkerInterval:    duration("KNOWLEDGE_WORKER_INTERVAL", "5s"),
			WorkerBatch:       integer("KNOWLEDGE_WORKER_BATCH", "4", 64),
			WorkerLockTTL:     duration("KNOWLEDGE_WORKER_LOCK_TTL", "10m"),
			EmbedTimeout:      duration("KNOWLEDGE_EMBED_TIMEOUT", "60s"),
			PDFMaxPages:       integer("KNOWLEDGE_PDF_MAX_PAGES", "500", 5000),
			PDFParseTimeout:   duration("KNOWLEDGE_PDF_PARSE_TIMEOUT", "2m"),
			// 单个文件最多 1000 页交给模型，长边 512～4096 像素。
			PDFVisionMaxPages:    integer("KNOWLEDGE_PDF_VISION_MAX_PAGES", "50", 1000),
			PDFVisionPageTimeout: duration("KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT", "2m"),
			PDFVisionMaxEdge:     integerRange("KNOWLEDGE_PDF_VISION_MAX_EDGE", "2000", 512, 4096),
		},
		Security: Security{
			MasterKey:        get("MASTER_KEY", ""),
			JWTSecret:        get("ADMIN_JWT_SECRET", ""),
			MaxLoginFailures: int64(integer("ADMIN_LOGIN_MAX_FAILURES", "5", 1000)), LoginLockDuration: duration("ADMIN_LOGIN_LOCK_DURATION", "15m"),
		},
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		problems = append(problems, errors.New("LOG_LEVEL is invalid"))
	}
	if environment, err := normalizeEnvironment(cfg.Environment); err != nil {
		problems = append(problems, err)
	} else {
		cfg.Environment = environment
		cfg.Gateway.Development = environment == "dev"
	}
	// 资源级 Redis 刷新锁固定为 60s；凭据刷新必须在锁过期前完成，避免多实例重复刷新。
	if cfg.Gateway.SubscriptionRefreshCredentialTimeout >= 60*time.Second {
		problems = append(problems, errors.New("CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT must be less than 60s"))
	}
	if cfg.Gateway.CodexClientVersion != "" && !clientVersionPattern.MatchString(cfg.Gateway.CodexClientVersion) {
		problems = append(problems, errors.New("CODEX_CLIENT_VERSION must be a version such as 0.171.0"))
	}
	if cfg.Gateway.ClaudeCodeVersion != "" && !clientVersionPattern.MatchString(cfg.Gateway.ClaudeCodeVersion) {
		problems = append(problems, errors.New("CLAUDE_CODE_VERSION must be a version such as 2.1.293"))
	}
	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		problems = append(problems, errors.New("HTTP_ADDR must be host:port"))
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		problems = append(problems, errors.New("HTTP_ADDR port is invalid"))
	}
	if cfg.PprofAddr != "" {
		host, port, err := net.SplitHostPort(cfg.PprofAddr)
		switch {
		case err != nil:
			problems = append(problems, errors.New("PPROF_ADDR must be host:port"))
		case !loopbackHost(host):
			// pprof 暴露堆内存与 goroutine 栈，其中可能含 Key、Token 等凭据，只允许本机访问。
			problems = append(problems, errors.New("PPROF_ADDR host must be a loopback address such as 127.0.0.1, [::1] or localhost"))
		default:
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				problems = append(problems, errors.New("PPROF_ADDR port is invalid"))
			}
		}
	}
	for key, value := range map[string]string{
		"POSTGRES_HOST": cfg.Postgres.Host, "POSTGRES_DB": cfg.Postgres.Database,
		"POSTGRES_USER": cfg.Postgres.User, "POSTGRES_PASSWORD": cfg.Postgres.Password,
		"REDIS_HOST":       cfg.Redis.Host,
		"CODEX_EXECUTABLE": cfg.Gateway.CodexExecutable,
	} {
		if strings.TrimSpace(value) == "" {
			problems = append(problems, fmt.Errorf("%s is required", key))
		}
	}
	if cfg.Knowledge.StorageDriver != "local" {
		problems = append(problems, errors.New("KNOWLEDGE_STORAGE_DRIVER must be local"))
	}
	// 处理锁必须比单次向量化长，否则还在处理的项会被其他实例重复领取。
	if cfg.Knowledge.WorkerLockTTL <= cfg.Knowledge.EmbedTimeout || cfg.Knowledge.WorkerLockTTL <= cfg.Knowledge.PDFParseTimeout ||
		cfg.Knowledge.WorkerLockTTL <= cfg.Knowledge.PDFVisionPageTimeout {
		problems = append(problems, errors.New("KNOWLEDGE_WORKER_LOCK_TTL must be greater than KNOWLEDGE_EMBED_TIMEOUT, KNOWLEDGE_PDF_PARSE_TIMEOUT and KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT"))
	}
	if cfg.Knowledge.FileDir == "" {
		problems = append(problems, errors.New("KNOWLEDGE_FILE_DIR is required"))
	}
	switch cfg.Postgres.SSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		problems = append(problems, errors.New("POSTGRES_SSLMODE is invalid"))
	}
	for _, raw := range strings.Split(get("CORS_ALLOWED_ORIGINS", ""), ",") {
		origin := strings.TrimSpace(raw)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(origin, "*") {
			problems = append(problems, errors.New("CORS_ALLOWED_ORIGINS must contain explicit HTTP origins without paths or wildcards"))
			continue
		}
		cfg.CORS.Origins = append(cfg.CORS.Origins, origin)
	}
	if cfg.CORS.Enabled && len(cfg.CORS.Origins) == 0 {
		problems = append(problems, errors.New("CORS_ALLOWED_ORIGINS is required when CORS is enabled"))
	}
	return cfg, errors.Join(problems...)
}
