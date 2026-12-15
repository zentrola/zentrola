package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigValidation(t *testing.T) {
	tests := []struct{ name, key, value, want string }{
		{"wildcard origin", "CORS_ALLOWED_ORIGINS", "*", "CORS_ALLOWED_ORIGINS"},
		{"origin path", "CORS_ALLOWED_ORIGINS", "http://localhost:5173/path", "CORS_ALLOWED_ORIGINS"},
		{"unbounded shutdown", "SHUTDOWN_TIMEOUT", "0s", "SHUTDOWN_TIMEOUT"},
		{"unbounded body read", "HTTP_BODY_READ_TIMEOUT", "0s", "HTTP_BODY_READ_TIMEOUT"},
		{"invalid pool lower bound", "POSTGRES_MAX_CONNS", "1", "POSTGRES_MAX_CONNS"},
		{"invalid pool zero", "POSTGRES_MAX_CONNS", "0", "POSTGRES_MAX_CONNS"},
		{"invalid redis port", "REDIS_PORT", "0", "REDIS_PORT"},
		{"invalid redis database", "REDIS_DB", "-1", "REDIS_DB"},
		{"missing redis host", "REDIS_HOST", "", "REDIS_HOST"},
		{"invalid port", "HTTP_ADDR", ":99999", "HTTP_ADDR"},
		{"missing password", "POSTGRES_PASSWORD", "", "POSTGRES_PASSWORD"},
		{"invalid log file size", "LOG_FILE_MAX_SIZE_MB", "0", "LOG_FILE_MAX_SIZE_MB"},
		{"invalid log file backups", "LOG_FILE_MAX_BACKUPS", "0", "LOG_FILE_MAX_BACKUPS"},
		{"invalid log retention", "LOG_FILE_RETENTION_DAYS", "-1", "LOG_FILE_RETENTION_DAYS"},
		{"invalid boolean", "CORS_ENABLED", "maybe", "CORS_ENABLED"},
		{"unbounded gateway", "GATEWAY_REQUEST_TIMEOUT", "0s", "GATEWAY_REQUEST_TIMEOUT"},
		{"negative stream idle timeout", "GATEWAY_STREAM_IDLE_TIMEOUT", "-1s", "GATEWAY_STREAM_IDLE_TIMEOUT"},
		{"invalid stream idle timeout", "GATEWAY_STREAM_IDLE_TIMEOUT", "soon", "GATEWAY_STREAM_IDLE_TIMEOUT"},
		{"invalid identity cache TTL", "GATEWAY_IDENTITY_CACHE_TTL", "0s", "GATEWAY_IDENTITY_CACHE_TTL"},
		{"invalid route cache TTL", "GATEWAY_ROUTE_CACHE_TTL", "0s", "GATEWAY_ROUTE_CACHE_TTL"},
		{"invalid subscription refresh ahead", "CODEX_SUBSCRIPTION_REFRESH_AHEAD", "0s", "CODEX_SUBSCRIPTION_REFRESH_AHEAD"},
		{"invalid subscription refresh interval", "CODEX_SUBSCRIPTION_REFRESH_INTERVAL", "0s", "CODEX_SUBSCRIPTION_REFRESH_INTERVAL"},
		{"invalid subscription refresh timeout", "CODEX_SUBSCRIPTION_REFRESH_RUN_TIMEOUT", "0s", "CODEX_SUBSCRIPTION_REFRESH_RUN_TIMEOUT"},
		{"invalid subscription credential timeout", "CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT", "0s", "CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT"},
		{"subscription credential timeout exceeds lock TTL", "CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT", "60s", "CODEX_SUBSCRIPTION_REFRESH_CREDENTIAL_TIMEOUT"},
		{"invalid subscription concurrency", "CODEX_SUBSCRIPTION_REFRESH_CONCURRENCY", "0", "CODEX_SUBSCRIPTION_REFRESH_CONCURRENCY"},
		{"invalid Claude Code version", "CLAUDE_CODE_VERSION", "latest", "CLAUDE_CODE_VERSION"},
		{"invalid Codex version", "CODEX_CLIENT_VERSION", "latest", "CODEX_CLIENT_VERSION"},
		{"Codex version with prefix", "CODEX_CLIENT_VERSION", "v0.171.0", "CODEX_CLIENT_VERSION"},
		{"Codex prerelease version", "CODEX_CLIENT_VERSION", "0.171.0-alpha.1", "CODEX_CLIENT_VERSION"},
		{"Codex version query injection", "CODEX_CLIENT_VERSION", "0.171.0&extra=true", "CODEX_CLIENT_VERSION"},
		{"Claude Code version with prefix", "CLAUDE_CODE_VERSION", "v2.1.293", "CLAUDE_CODE_VERSION"},
		{"oversized body limit", "GATEWAY_MAX_BODY_BYTES", "2147483647", "GATEWAY_MAX_BODY_BYTES"},
		{"empty usage queue", "USAGE_QUEUE_SIZE", "0", "USAGE_QUEUE_SIZE"},
		{"oversized usage batch", "USAGE_BATCH_SIZE", "10001", "USAGE_BATCH_SIZE"},
		{"usage flush disabled", "USAGE_FLUSH_INTERVAL", "0s", "USAGE_FLUSH_INTERVAL"},
		{"unbounded usage write", "USAGE_WRITE_TIMEOUT", "0s", "USAGE_WRITE_TIMEOUT"},
		{"unbounded usage shutdown", "USAGE_SHUTDOWN_TIMEOUT", "0s", "USAGE_SHUTDOWN_TIMEOUT"},
		{"billing settlement disabled", "BILLING_SETTLEMENT_INTERVAL", "0s", "BILLING_SETTLEMENT_INTERVAL"},
		{"billing settlement grace invalid", "BILLING_SETTLEMENT_GRACE", "-1s", "BILLING_SETTLEMENT_GRACE"},
		{"billing settlement timeout disabled", "BILLING_SETTLEMENT_TIMEOUT", "0s", "BILLING_SETTLEMENT_TIMEOUT"},
		{"api key rating disabled", "BILLING_API_KEY_RATING_INTERVAL", "0s", "BILLING_API_KEY_RATING_INTERVAL"},
		{"api key rating timeout disabled", "BILLING_API_KEY_RATING_TIMEOUT", "0s", "BILLING_API_KEY_RATING_TIMEOUT"},
		{"api key rating page too large", "BILLING_API_KEY_RATING_PAGE_SIZE", "5001", "BILLING_API_KEY_RATING_PAGE_SIZE"},
		// pprof 暴露堆内存与 goroutine 栈，只允许绑定回环地址。
		{"pprof on all interfaces", "PPROF_ADDR", ":6060", "PPROF_ADDR"},
		{"pprof on wildcard IPv4", "PPROF_ADDR", "0.0.0.0:6060", "PPROF_ADDR"},
		{"pprof on wildcard IPv6", "PPROF_ADDR", "[::]:6060", "PPROF_ADDR"},
		{"pprof on routable address", "PPROF_ADDR", "192.168.1.10:6060", "PPROF_ADDR"},
		{"pprof on external host", "PPROF_ADDR", "example.com:6060", "PPROF_ADDR"},
		{"pprof without port", "PPROF_ADDR", "127.0.0.1", "PPROF_ADDR"},
		{"pprof invalid port", "PPROF_ADDR", "127.0.0.1:99999", "PPROF_ADDR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]string{"POSTGRES_PASSWORD": "test-only", tt.key: tt.value}
			_, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %s error, got %v", tt.want, err)
			}
		})
	}
}

func TestBillingDefaults(t *testing.T) {
	cfg, err := parse(func(key string) (string, bool) {
		if key == "POSTGRES_PASSWORD" {
			return "test-only", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Billing.SettlementInterval != time.Hour || cfg.Billing.SettlementGrace != 10*time.Minute ||
		cfg.Billing.SettlementTimeout != 5*time.Minute || cfg.Billing.RatingInterval != time.Minute ||
		cfg.Billing.RatingTimeout != 50*time.Second || cfg.Billing.RatingPageSize != 500 {
		t.Fatalf("unexpected billing defaults: %+v", cfg.Billing)
	}
}

func TestHTTPBodyReadTimeoutDefault(t *testing.T) {
	cfg, err := parse(func(key string) (string, bool) {
		if key == "POSTGRES_PASSWORD" {
			return "test-only", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BodyReadTimeout != 30*time.Second {
		t.Fatalf("body read timeout = %s, want 30s", cfg.BodyReadTimeout)
	}
}

// 默认请求体上限需与 docs/nginx-multi-instance.conf 的 client_max_body_size 64m 保持一致。
func TestGatewayMaxBodyBytesDefault(t *testing.T) {
	cfg, err := parse(func(key string) (string, bool) {
		if key == "POSTGRES_PASSWORD" {
			return "test-only", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Gateway.MaxBodyBytes != 64<<20 {
		t.Fatalf("gateway max body bytes = %d, want %d", cfg.Gateway.MaxBodyBytes, 64<<20)
	}
}

func TestSubscriptionRefreshDefaults(t *testing.T) {
	cfg, err := parse(func(key string) (string, bool) {
		if key == "POSTGRES_PASSWORD" {
			return "test-only", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Gateway.SubscriptionRefreshAhead != 30*time.Minute ||
		cfg.Gateway.SubscriptionRefreshInterval != time.Minute ||
		cfg.Gateway.SubscriptionRunTimeout != 4*time.Minute ||
		cfg.Gateway.SubscriptionRefreshCredentialTimeout != 45*time.Second ||
		cfg.Gateway.SubscriptionRefreshConcurrency != 4 {
		t.Fatalf("unexpected subscription refresh defaults: %+v", cfg.Gateway)
	}
}

func TestLogConfiguration(t *testing.T) {
	t.Run("file settings", func(t *testing.T) {
		cfg, err := parse(func(key string) (string, bool) {
			values := map[string]string{
				"POSTGRES_PASSWORD":       "test-only",
				"LOG_FILE_PATH":           " data/logs ",
				"LOG_FILE_MAX_SIZE_MB":    "25",
				"LOG_FILE_MAX_BACKUPS":    "7",
				"LOG_FILE_RETENTION_DAYS": "30",
			}
			value, ok := values[key]
			return value, ok
		})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LogFilePath != "data/logs" ||
			cfg.LogFileMaxSizeMB != 25 || cfg.LogFileMaxBackups != 7 ||
			cfg.LogFileRetentionDays != 30 {
			t.Fatalf("unexpected log configuration: %+v", cfg)
		}
	})
	t.Run("retention defaults to seven days", func(t *testing.T) {
		cfg, err := parse(func(key string) (string, bool) {
			if key == "POSTGRES_PASSWORD" {
				return "test-only", true
			}
			return "", false
		})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LogFileRetentionDays != 7 {
			t.Fatalf("retention days = %d, want 7", cfg.LogFileRetentionDays)
		}
	})
}

func TestLoadEnvironmentOverridesFile(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("POSTGRES_PASSWORD=file-secret\nHTTP_ADDR=:8001\nLOG_LEVEL=debug\nMASTER_KEY=file-master\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HTTP_ADDR", ":8002")
	t.Setenv("POSTGRES_PASSWORD", "env-secret")
	t.Setenv("MASTER_KEY", "environment-master")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8002" || cfg.Postgres.Password != "env-secret" || cfg.Security.MasterKey != "file-master" {
		t.Fatal("environment did not override file")
	}
	t.Setenv("POSTGRES_PASSWORD", "")
	if _, err := Load(path); err == nil {
		t.Fatal("empty environment secret must not fall back to file")
	}
}

func TestMasterKeyOnlyLoadsFromSelectedConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("APP_ENV=prod\nPOSTGRES_PASSWORD=test-only\nMASTER_KEY=common-master\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".prod", []byte("MASTER_KEY=overlay-master\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MASTER_KEY", "environment-master")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.MasterKey != "common-master" {
		t.Fatalf("got MASTER_KEY %q, want selected config file value", cfg.Security.MasterKey)
	}
}

func TestLoadLayeredConfiguration(t *testing.T) {
	tests := []struct {
		name        string
		files       map[string]string
		system      map[string]string
		environment string
		addr        string
		wantError   string
	}{
		{
			name: "default dev without files", environment: "dev", addr: ":9527",
		},
		{
			name:        "default dev loads overlay without common file",
			files:       map[string]string{"dev": "HTTP_ADDR=:8001\n"},
			environment: "dev", addr: ":8001",
		},
		{
			name: "common selects test and overlay adds and overrides",
			files: map[string]string{
				"":     "APP_ENV=test\nHTTP_ADDR=:8001\nLOG_LEVEL=debug\n",
				"test": "HTTP_ADDR=:8002\n",
				"dev":  "HTTP_ADDR=:8003\n", "prod": "invalid=\"unterminated\n",
			},
			environment: "test", addr: ":8002",
		},
		{
			name: "system selects prod and wins over both files",
			files: map[string]string{
				"":     "APP_ENV=dev\nHTTP_ADDR=:8001\n",
				"prod": "HTTP_ADDR=:8002\n",
				"dev":  "invalid=\"unterminated\n",
			},
			system:      map[string]string{"APP_ENV": "prod", "HTTP_ADDR": ":8003"},
			environment: "prod", addr: ":8003",
		},
		{
			name:        "missing overlay inherits common",
			files:       map[string]string{"": "APP_ENV=prod\nHTTP_ADDR=:8001\n"},
			environment: "prod", addr: ":8001",
		},
		{
			name:        "legacy development uses dev overlay",
			files:       map[string]string{"": "APP_ENV=development\n", "dev": "HTTP_ADDR=:8001\n"},
			environment: "dev", addr: ":8001",
		},
		{
			name:        "legacy production uses prod overlay",
			files:       map[string]string{"prod": "HTTP_ADDR=:8001\n"},
			system:      map[string]string{"APP_ENV": "production"},
			environment: "prod", addr: ":8001",
		},
		{
			name:      "empty overlay value does not inherit common",
			files:     map[string]string{"": "POSTGRES_HOST=localhost\n", "dev": "POSTGRES_HOST=\n"},
			wantError: "POSTGRES_HOST is required",
		},
		{
			name:   "empty system value does not inherit either file",
			files:  map[string]string{"": "POSTGRES_HOST=localhost\n", "dev": "POSTGRES_HOST=dev-db\n"},
			system: map[string]string{"POSTGRES_HOST": ""}, wantError: "POSTGRES_HOST is required",
		},
		{
			name:  "overlay cannot change environment",
			files: map[string]string{"dev": "APP_ENV=prod\n"}, wantError: "APP_ENV must be set in",
		},
		{
			name:  "overlay cannot redeclare same environment",
			files: map[string]string{"dev": "APP_ENV=dev\n"}, wantError: "APP_ENV must be set in",
		},
		{
			name:   "empty system environment cannot fall back",
			files:  map[string]string{"": "APP_ENV=prod\n"},
			system: map[string]string{"APP_ENV": ""}, wantError: "APP_ENV must be dev, test or prod",
		},
		{
			name:  "empty common environment cannot fall back",
			files: map[string]string{"": "APP_ENV=\n"}, wantError: "APP_ENV must be dev, test or prod",
		},
		{
			name:   "invalid environment rejected before file selection",
			system: map[string]string{"APP_ENV": "../../sensitive-input"}, wantError: "APP_ENV must be dev, test or prod",
		},
		{
			name:  "malformed common file",
			files: map[string]string{"": "SECRET=\"sensitive-input\n"}, wantError: "cannot read or parse .env file",
		},
		{
			name:  "malformed selected overlay",
			files: map[string]string{"dev": "SECRET=\"sensitive-input\n"}, wantError: "cannot read or parse .env.dev file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			for suffix, content := range tt.files {
				file := path
				if suffix != "" {
					file += "." + suffix
				}
				if err := os.WriteFile(file, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := load(path, func(key string) (string, bool) {
				if value, ok := tt.system[key]; ok {
					return value, true
				}
				if key == "POSTGRES_PASSWORD" {
					return "test-only", true
				}
				return "", false
			})
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %s, got %v", tt.wantError, err)
				}
				if strings.Contains(err.Error(), "sensitive-input") {
					t.Fatal("config error exposed input")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Environment != tt.environment || cfg.HTTPAddr != tt.addr {
				t.Fatalf("got environment=%s address=%s, want %s %s", cfg.Environment, cfg.HTTPAddr, tt.environment, tt.addr)
			}
			if cfg.Gateway.Development != (tt.environment == "dev") {
				t.Fatalf("gateway development logging mismatch for %s", tt.environment)
			}
			if cfg.Postgres.MaxConns != 10 {
				t.Fatal("missing settings must retain code defaults")
			}
			if cfg.Redis.Host != "127.0.0.1" || cfg.Redis.Port != 6379 || cfg.Redis.Database != 2 || cfg.Redis.Password != "" {
				t.Fatalf("unexpected Redis defaults: %+v", cfg.Redis)
			}
		})
	}
}

func TestRedisConfiguration(t *testing.T) {
	values := map[string]string{
		"POSTGRES_PASSWORD": "test-only",
		"REDIS_HOST":        "redis.internal",
		"REDIS_PORT":        "6380",
		"REDIS_DB":          "2",
		"REDIS_PASSWORD":    "redis-secret",
	}
	cfg, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Redis.Host != "redis.internal" || cfg.Redis.Port != 6380 || cfg.Redis.Database != 2 || cfg.Redis.Password != "redis-secret" {
		t.Fatalf("unexpected Redis configuration: %+v", cfg.Redis)
	}
}

func TestLoadUnreadableConfiguration(t *testing.T) {
	for _, suffix := range []string{"", ".dev"} {
		t.Run("directory instead of file"+suffix, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			if err := os.Mkdir(path+suffix, 0700); err != nil {
				t.Fatal(err)
			}
			_, err := load(path, func(string) (string, bool) { return "", false })
			if err == nil || !strings.Contains(err.Error(), "cannot read or parse .env"+suffix+" file") {
				t.Fatalf("expected unreadable configuration error, got %v", err)
			}
		})
	}
}

func TestLoadDoesNotModifyProcessEnvironment(t *testing.T) {
	const key = "ZENTROLA_CONFIG_TEST_MARKER"
	t.Setenv("APP_ENV", "dev")
	t.Setenv("POSTGRES_PASSWORD", "test-only")
	t.Setenv(key, "process-value")
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(key+"=common-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".dev", []byte(key+"=overlay-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(key) != "process-value" {
		t.Fatal("loading files must not modify the process environment")
	}
}

func TestGatewayStreamIdleTimeoutConfiguration(t *testing.T) {
	tests := []struct {
		name  string
		value *string
		want  time.Duration
	}{
		{name: "default", want: 300 * time.Second},
		{name: "configured", value: stringPointer("45s"), want: 45 * time.Second},
		{name: "disabled", value: stringPointer("0"), want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]string{"POSTGRES_PASSWORD": "test-only"}
			if tt.value != nil {
				values["GATEWAY_STREAM_IDLE_TIMEOUT"] = *tt.value
			}
			cfg, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
			if err != nil || cfg.Gateway.StreamIdleTimeout != tt.want {
				t.Fatalf("StreamIdleTimeout = %s, err=%v; want %s", cfg.Gateway.StreamIdleTimeout, err, tt.want)
			}
		})
	}
}

func stringPointer(value string) *string { return &value }

func TestPprofAddrConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value *string
		want  string
	}{
		{name: "disabled by default", want: ""},
		{name: "explicitly empty", value: stringPointer(""), want: ""},
		{name: "blank is treated as disabled", value: stringPointer("   "), want: ""},
		{name: "IPv4 loopback", value: stringPointer("127.0.0.1:6060"), want: "127.0.0.1:6060"},
		{name: "IPv6 loopback", value: stringPointer("[::1]:6060"), want: "[::1]:6060"},
		{name: "localhost", value: stringPointer("localhost:6060"), want: "localhost:6060"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]string{"POSTGRES_PASSWORD": "test-only"}
			if tt.value != nil {
				values["PPROF_ADDR"] = *tt.value
			}
			cfg, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
			if err != nil || cfg.PprofAddr != tt.want {
				t.Fatalf("PprofAddr = %q, err=%v; want %q", cfg.PprofAddr, err, tt.want)
			}
		})
	}
}

func TestCodexClientVersionConfiguration(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"default", "", ""},
		{"configured", "0.172.0", "0.172.0"},
		{"trimmed", " 0.172.0 ", "0.172.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]string{"POSTGRES_PASSWORD": "test-only", "CODEX_CLIENT_VERSION": tt.value}
			cfg, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
			if err != nil || cfg.Gateway.CodexClientVersion != tt.want {
				t.Fatalf("CodexClientVersion = %q, err=%v; want %q", cfg.Gateway.CodexClientVersion, err, tt.want)
			}
		})
	}
}

func TestClaudeCodeVersionConfiguration(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"unset uses built-in default", "", ""},
		{"configured version", "2.1.293", "2.1.293"},
		{"trimmed version", " 2.1.300 ", "2.1.300"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			values := map[string]string{"POSTGRES_PASSWORD": "test-only", "CLAUDE_CODE_VERSION": tt.value}
			cfg, err := parse(func(key string) (string, bool) { value, ok := values[key]; return value, ok })
			if err != nil || cfg.Gateway.ClaudeCodeVersion != tt.want {
				t.Fatalf("ClaudeCodeVersion = %q, err=%v; want %q", cfg.Gateway.ClaudeCodeVersion, err, tt.want)
			}
		})
	}
}

func TestConfigErrorsDoNotEchoValues(t *testing.T) {
	_, err := parse(func(key string) (string, bool) {
		if key == "LOG_LEVEL" || key == "POSTGRES_PORT" {
			return "sensitive-input", true
		}
		return "", false
	})
	if err == nil || strings.Contains(err.Error(), "sensitive-input") {
		t.Fatalf("unsafe config error: %v", err)
	}
}

func TestKnowledgeStorageConfig(t *testing.T) {
	load := func(values map[string]string) (Config, error) {
		return parse(func(key string) (string, bool) {
			if key == "POSTGRES_PASSWORD" {
				return "test-only", true
			}
			value, ok := values[key]
			return value, ok
		})
	}
	cfg, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Knowledge.StorageDriver != "local" || cfg.Knowledge.FileDir != "data/knowledge" || cfg.Knowledge.UploadMaxBytes != 10<<20 ||
		cfg.Knowledge.UploadMaxFiles != 20 || cfg.Knowledge.UploadReadTimeout != 5*time.Minute ||
		cfg.Knowledge.WorkerInterval != 5*time.Second || cfg.Knowledge.WorkerBatch != 4 ||
		cfg.Knowledge.WorkerLockTTL != 10*time.Minute || cfg.Knowledge.EmbedTimeout != time.Minute ||
		cfg.Knowledge.PDFMaxPages != 500 || cfg.Knowledge.PDFParseTimeout != 2*time.Minute {
		t.Fatalf("knowledge defaults = %+v", cfg.Knowledge)
	}
	for _, values := range []map[string]string{
		{"KNOWLEDGE_WORKER_LOCK_TTL": "30s"},
		{"KNOWLEDGE_WORKER_LOCK_TTL": "3m", "KNOWLEDGE_PDF_PARSE_TIMEOUT": "5m"},
	} {
		if _, err := load(values); err == nil || !strings.Contains(err.Error(), "KNOWLEDGE_WORKER_LOCK_TTL") {
			t.Errorf("%v: lock ttl error = %v", values, err)
		}
	}
	if cfg, err = load(map[string]string{"KNOWLEDGE_STORAGE_DRIVER": " LOCAL ", "KNOWLEDGE_FILE_DIR": "/srv/knowledge"}); err != nil ||
		cfg.Knowledge.StorageDriver != "local" || cfg.Knowledge.FileDir != "/srv/knowledge" {
		t.Fatalf("knowledge overrides = %+v err=%v", cfg.Knowledge, err)
	}
	for key, value := range map[string]string{
		"KNOWLEDGE_STORAGE_DRIVER": "s3", "KNOWLEDGE_FILE_DIR": "  ", "KNOWLEDGE_UPLOAD_MAX_BYTES": "104857601",
		"KNOWLEDGE_UPLOAD_MAX_FILES": "0", "KNOWLEDGE_UPLOAD_READ_TIMEOUT": "0s",
		"KNOWLEDGE_WORKER_BATCH": "65", "KNOWLEDGE_WORKER_INTERVAL": "0s",
		"KNOWLEDGE_PDF_MAX_PAGES": "5001", "KNOWLEDGE_PDF_PARSE_TIMEOUT": "0s",
	} {
		if _, err := load(map[string]string{key: value}); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%q error = %v", key, value, err)
		}
	}
}
