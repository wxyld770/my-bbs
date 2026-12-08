package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"my-bbs/internal/logger"

	"github.com/joho/godotenv"
)

type Config struct {
	MailSender                string
	MailVerificationKey       string
	DBDSN                     string
	DBAutoMigrate             bool
	DBMaxOpenConns            int
	DBMaxIdleConns            int
	DBConnMaxLifetime         time.Duration
	DBConnMaxIdleTime         time.Duration
	RedisPersistAddr          string
	RedisPersistPass          string
	RedisLRUAddr              string
	RedisLRUPass              string
	JWTSecret                 string
	AdminUsernames            string
	AppPort                   string
	AppMode                   string
	LogDir                    string
	HTTPReadHeaderTimeout     time.Duration
	HTTPReadTimeout           time.Duration
	HTTPWriteTimeout          time.Duration
	HTTPIdleTimeout           time.Duration
	HTTPShutdownTimeout       time.Duration
	HealthCheckTimeout        time.Duration
	SearchTimeout             time.Duration
	RateLimitMaxEntries       int
	RateLimitIdleTTL          time.Duration
	RateLimitLoginRequests    int
	RateLimitLoginWindow      time.Duration
	RateLimitLoginBurst       int
	RateLimitRegisterRequests int
	RateLimitRegisterWindow   time.Duration
	RateLimitRegisterBurst    int
	RateLimitSearchRequests   int
	RateLimitSearchWindow     time.Duration
	RateLimitSearchBurst      int
	RateLimitWriteRequests    int
	RateLimitWriteWindow      time.Duration
	RateLimitWriteBurst       int
	RateLimitReadRequests     int
	RateLimitReadWindow       time.Duration
	RateLimitReadBurst        int
}

func Load() *Config {
	// 加载 .env
	if err := godotenv.Load("config/.env"); err != nil {
		logger.Warn("未找到 .env 文件，使用系统环境变量")
	}
	appMode := getEnv("APP_MODE", "debug")
	legacyRedisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	legacyRedisPass := getEnv("REDIS_PASS", "")

	return &Config{
		MailSender:                strings.TrimSpace(os.Getenv("MAIL_SENDER")),
		MailVerificationKey:       os.Getenv("MAIL_VERIFICATION_KEY"),
		DBDSN:                     getEnv("DB_DSN", ""),
		DBAutoMigrate:             getEnvBool("DB_AUTO_MIGRATE", !strings.EqualFold(strings.TrimSpace(appMode), "release")),
		DBMaxOpenConns:            getEnvInt("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns:            getEnvInt("DB_MAX_IDLE_CONNS", 10),
		DBConnMaxLifetime:         getEnvDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute),
		DBConnMaxIdleTime:         getEnvDuration("DB_CONN_MAX_IDLE_TIME", 5*time.Minute),
		RedisPersistAddr:          getEnv("REDIS_PERSIST_ADDR", legacyRedisAddr),
		RedisPersistPass:          getEnv("REDIS_PERSIST_PASS", legacyRedisPass),
		RedisLRUAddr:              getEnv("REDIS_LRU_ADDR", "localhost:6380"),
		RedisLRUPass:              getEnv("REDIS_LRU_PASS", ""),
		JWTSecret:                 getEnv("JWT_SECRET", ""),
		AdminUsernames:            getEnv("ADMIN_USERNAMES", "admin"),
		AppPort:                   getEnv("APP_PORT", "8080"),
		AppMode:                   appMode,
		LogDir:                    getEnv("LOG_DIR", "logs"),
		HTTPReadHeaderTimeout:     getEnvDuration("HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
		HTTPReadTimeout:           getEnvDuration("HTTP_READ_TIMEOUT", 10*time.Second),
		HTTPWriteTimeout:          getEnvDuration("HTTP_WRITE_TIMEOUT", 15*time.Second),
		HTTPIdleTimeout:           getEnvDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		HTTPShutdownTimeout:       getEnvDuration("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second),
		HealthCheckTimeout:        getEnvDuration("HEALTH_CHECK_TIMEOUT", 2*time.Second),
		SearchTimeout:             getEnvDuration("SEARCH_TIMEOUT", time.Second),
		RateLimitMaxEntries:       getEnvInt("RATE_LIMIT_MAX_ENTRIES", 20000),
		RateLimitIdleTTL:          getEnvDuration("RATE_LIMIT_IDLE_TTL", 15*time.Minute),
		RateLimitLoginRequests:    getEnvInt("RATE_LIMIT_LOGIN_REQUESTS", 10),
		RateLimitLoginWindow:      getEnvDuration("RATE_LIMIT_LOGIN_WINDOW", time.Minute),
		RateLimitLoginBurst:       getEnvInt("RATE_LIMIT_LOGIN_BURST", 5),
		RateLimitRegisterRequests: getEnvInt("RATE_LIMIT_REGISTER_REQUESTS", 3),
		RateLimitRegisterWindow:   getEnvDuration("RATE_LIMIT_REGISTER_WINDOW", time.Minute),
		RateLimitRegisterBurst:    getEnvInt("RATE_LIMIT_REGISTER_BURST", 2),
		RateLimitSearchRequests:   getEnvInt("RATE_LIMIT_SEARCH_REQUESTS", 60),
		RateLimitSearchWindow:     getEnvDuration("RATE_LIMIT_SEARCH_WINDOW", time.Minute),
		RateLimitSearchBurst:      getEnvInt("RATE_LIMIT_SEARCH_BURST", 15),
		RateLimitWriteRequests:    getEnvInt("RATE_LIMIT_WRITE_REQUESTS", 30),
		RateLimitWriteWindow:      getEnvDuration("RATE_LIMIT_WRITE_WINDOW", time.Minute),
		RateLimitWriteBurst:       getEnvInt("RATE_LIMIT_WRITE_BURST", 10),
		RateLimitReadRequests:     getEnvInt("RATE_LIMIT_READ_REQUESTS", 600),
		RateLimitReadWindow:       getEnvDuration("RATE_LIMIT_READ_WINDOW", time.Minute),
		RateLimitReadBurst:        getEnvInt("RATE_LIMIT_READ_BURST", 120),
	}
}

// Validate 校验启动必需配置；缺失时返回错误，由调用方直接退出。
func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("配置未加载")
	}
	if strings.TrimSpace(c.DBDSN) == "" {
		return fmt.Errorf("缺少必要配置 DB_DSN")
	}
	if strings.TrimSpace(c.JWTSecret) == "" {
		return fmt.Errorf("缺少必要配置 JWT_SECRET")
	}
	if c.MailSender != "" && len(c.MailVerificationKey) < 32 {
		return fmt.Errorf("启用邮件时 MAIL_VERIFICATION_KEY 至少需要 32 字节")
	}
	persistAddr := strings.TrimSpace(c.RedisPersistAddr)
	lruAddr := strings.TrimSpace(c.RedisLRUAddr)
	if persistAddr == "" {
		return fmt.Errorf("缺少必要配置 REDIS_PERSIST_ADDR")
	}
	if lruAddr == "" {
		return fmt.Errorf("缺少必要配置 REDIS_LRU_ADDR")
	}
	if strings.EqualFold(persistAddr, lruAddr) {
		return fmt.Errorf("REDIS_PERSIST_ADDR 与 REDIS_LRU_ADDR 必须指向不同的 Redis 实例")
	}
	if strings.TrimSpace(c.AdminUsernames) == "" {
		return fmt.Errorf("缺少必要配置 ADMIN_USERNAMES")
	}
	port, err := strconv.Atoi(c.AppPort)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("APP_PORT 必须是 1-65535 之间的整数")
	}
	if c.DBMaxOpenConns <= 0 {
		return fmt.Errorf("DB_MAX_OPEN_CONNS 必须大于 0")
	}
	if c.DBMaxIdleConns < 0 {
		return fmt.Errorf("DB_MAX_IDLE_CONNS 不能小于 0")
	}
	if c.DBMaxIdleConns > c.DBMaxOpenConns {
		return fmt.Errorf("DB_MAX_IDLE_CONNS 不能大于 DB_MAX_OPEN_CONNS")
	}
	positiveInts := []struct {
		name  string
		value int
	}{
		{"RATE_LIMIT_MAX_ENTRIES", c.RateLimitMaxEntries},
		{"RATE_LIMIT_LOGIN_REQUESTS", c.RateLimitLoginRequests},
		{"RATE_LIMIT_LOGIN_BURST", c.RateLimitLoginBurst},
		{"RATE_LIMIT_REGISTER_REQUESTS", c.RateLimitRegisterRequests},
		{"RATE_LIMIT_REGISTER_BURST", c.RateLimitRegisterBurst},
		{"RATE_LIMIT_SEARCH_REQUESTS", c.RateLimitSearchRequests},
		{"RATE_LIMIT_SEARCH_BURST", c.RateLimitSearchBurst},
		{"RATE_LIMIT_WRITE_REQUESTS", c.RateLimitWriteRequests},
		{"RATE_LIMIT_WRITE_BURST", c.RateLimitWriteBurst},
		{"RATE_LIMIT_READ_REQUESTS", c.RateLimitReadRequests},
		{"RATE_LIMIT_READ_BURST", c.RateLimitReadBurst},
	}
	for _, item := range positiveInts {
		if item.value <= 0 {
			return fmt.Errorf("%s 必须大于 0", item.name)
		}
	}
	positiveDurations := []struct {
		name  string
		value time.Duration
	}{
		{"DB_CONN_MAX_LIFETIME", c.DBConnMaxLifetime},
		{"DB_CONN_MAX_IDLE_TIME", c.DBConnMaxIdleTime},
		{"HTTP_READ_HEADER_TIMEOUT", c.HTTPReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", c.HTTPReadTimeout},
		{"HTTP_WRITE_TIMEOUT", c.HTTPWriteTimeout},
		{"HTTP_IDLE_TIMEOUT", c.HTTPIdleTimeout},
		{"HTTP_SHUTDOWN_TIMEOUT", c.HTTPShutdownTimeout},
		{"HEALTH_CHECK_TIMEOUT", c.HealthCheckTimeout},
		{"SEARCH_TIMEOUT", c.SearchTimeout},
		{"RATE_LIMIT_IDLE_TTL", c.RateLimitIdleTTL},
		{"RATE_LIMIT_LOGIN_WINDOW", c.RateLimitLoginWindow},
		{"RATE_LIMIT_REGISTER_WINDOW", c.RateLimitRegisterWindow},
		{"RATE_LIMIT_SEARCH_WINDOW", c.RateLimitSearchWindow},
		{"RATE_LIMIT_WRITE_WINDOW", c.RateLimitWriteWindow},
		{"RATE_LIMIT_READ_WINDOW", c.RateLimitReadWindow},
	}
	for _, item := range positiveDurations {
		if item.value <= 0 {
			return fmt.Errorf("%s 必须大于 0", item.name)
		}
	}
	return nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultValue
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		logger.Warn("配置 %s=%q 不是有效整数，使用默认值 %d", key, raw, defaultValue)
		return defaultValue
	}
	return value
}

func getEnvBool(key string, defaultValue bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultValue
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		logger.Warn("配置 %s=%q 不是有效布尔值，使用默认值 %t", key, raw, defaultValue)
		return defaultValue
	}
	return value
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultValue
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		logger.Warn("配置 %s=%q 不是有效时长，使用默认值 %s", key, raw, defaultValue)
		return defaultValue
	}
	return value
}
