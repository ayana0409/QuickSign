package config

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
)

// Config represents runtime configuration loaded from environment variables or .env file.
type Config struct {
	GRPCPort         int
	GRPCBindAddr     string
	GRPCSharedSecret string
	HTTPPort         int
	AppEnv          string // "development" | "production" — controls Swagger UI
	VaultAddress    string
	VaultToken      string
	VaultKVMount    string
	VaultPathPrefix string
	DatabaseURL     string
	RedisAddr       string
	RedisPassword         string
	SSOAuthority          string
	SSOInsecureSkipVerify bool
	WebPortalURL          string
	S3Endpoint      string
	S3Region        string
	S3Bucket        string
	S3KeyPrefix     string
	S3AccessKey     string
	S3SecretKey     string
	S3UseSSL          bool
	S3PathStyle       bool
	TrustedProxyCIDRs       []string
	CORSAllowedOrigins      []string
	RateLimitEnabled        bool
	RateLimitVerifyFileRPM  int
	RateLimitVerifyFileBurst int
	RateLimitVerifyCodeRPM  int
	RateLimitVerifyCodeBurst int
	RateLimitSignRPM        int
	RateLimitSignBurst      int
}

// LoadConfig reads configuration from .env (if present) and environment variables.
func LoadConfig() (*Config, error) {
	loadDotEnv()

	grpcPortStr := getEnv("GRPC_PORT", "50051")
	grpcPort, err := strconv.Atoi(grpcPortStr)
	if err != nil {
		return nil, fmt.Errorf("invalid GRPC_PORT '%s': %w", grpcPortStr, err)
	}

	httpPortStr := getEnv("HTTP_PORT", "50052")
	httpPort, err := strconv.Atoi(httpPortStr)
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP_PORT '%s': %w", httpPortStr, err)
	}

	cfg := &Config{
		GRPCPort:         grpcPort,
		GRPCBindAddr:     getEnv("GRPC_BIND_ADDR", ""),
		GRPCSharedSecret: getEnv("GRPC_SHARED_SECRET", ""),
		HTTPPort:         httpPort,
		AppEnv:          strings.ToLower(getEnv("APP_ENV", "development")),
		VaultAddress:    getEnv("VAULT_ADDR", "http://127.0.0.1:8200"),
		VaultToken:      getEnv("VAULT_TOKEN", ""),
		VaultKVMount:    getEnv("VAULT_KV_MOUNT", "secret"),
		VaultPathPrefix: getEnv("VAULT_PATH_PREFIX", "quicksign/users"),
		DatabaseURL:     getEnv("DATABASE_URL", ""),
		RedisAddr:       getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:         getEnv("REDIS_PASSWORD", ""),
		SSOAuthority:          getEnv("SSO_AUTHORITY", ""),
		SSOInsecureSkipVerify: getEnvBool("SSO_INSECURE_SKIP_VERIFY", false),
		WebPortalURL:          getEnv("WEB_PORTAL_URL", "http://localhost:3000"),
		S3Endpoint:      getEnv("S3_ENDPOINT", ""),
		S3Region:        getEnv("S3_REGION", "garage"),
		S3Bucket:        getEnv("S3_BUCKET", "app-assets"),
		S3KeyPrefix:     getEnv("S3_KEY_PREFIX", "quicksign/signed"),
		S3AccessKey:     getEnv("S3_ACCESS_KEY", ""),
		S3SecretKey:     getEnv("S3_SECRET_KEY", ""),
		S3UseSSL:          getEnvBool("S3_USE_SSL", strings.HasPrefix(strings.ToLower(getEnv("S3_ENDPOINT", "")), "https://")),
		S3PathStyle:       getEnvBool("S3_PATH_STYLE", true),
		TrustedProxyCIDRs:        parseCSV(getEnv("TRUSTED_PROXY_CIDRS", "")),
		CORSAllowedOrigins:       parseCSV(getEnv("CORS_ALLOWED_ORIGINS", "")),
		RateLimitEnabled:         getEnvBool("RATE_LIMIT_ENABLED", true),
		RateLimitVerifyFileRPM:   getEnvInt("RATE_LIMIT_VERIFY_FILE_RPM", 30),
		RateLimitVerifyFileBurst: getEnvInt("RATE_LIMIT_VERIFY_FILE_BURST", 10),
		RateLimitVerifyCodeRPM:   getEnvInt("RATE_LIMIT_VERIFY_CODE_RPM", 60),
		RateLimitVerifyCodeBurst: getEnvInt("RATE_LIMIT_VERIFY_CODE_BURST", 20),
		RateLimitSignRPM:         getEnvInt("RATE_LIMIT_SIGN_RPM", 60),
		RateLimitSignBurst:       getEnvInt("RATE_LIMIT_SIGN_BURST", 20),
	}

	return cfg, nil
}

// IsDevelopment reports whether the engine is running in a local development environment.
func (c *Config) IsDevelopment() bool {
	return c.AppEnv == "development" || c.AppEnv == "dev"
}

func loadDotEnv() {
	searchPaths := []string{".env", "../.env", "../../.env"}

	for _, candidate := range searchPaths {
		file, err := os.Open(candidate)
		if err != nil {
			continue
		}
		defer file.Close()

		log.Printf("[INFO] Discovered and loading configuration from '%s'", candidate)
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				val = strings.Trim(val, `"'`)

				if os.Getenv(key) == "" {
					_ = os.Setenv(key, val)
				}
			}
		}
		return
	}
}

func getEnv(key, defaultVal string) string {
	val := os.Getenv(key)
	if strings.TrimSpace(val) == "" {
		return defaultVal
	}
	return strings.TrimSpace(val)
}

func getEnvBool(key string, defaultVal bool) bool {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return defaultVal
	}
	parsed, err := strconv.ParseBool(val)
	if err != nil {
		return defaultVal
	}
	return parsed
}

func getEnvInt(key string, defaultVal int) int {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return defaultVal
	}
	parsed, err := strconv.Atoi(val)
	if err != nil || parsed <= 0 {
		return defaultVal
	}
	return parsed
}

func parseCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
