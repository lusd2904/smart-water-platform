// Package config 读取环境变量配置
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr                string
	DBDriver            string
	DSN                 string
	JWTSecret           string
	SeedDemo            bool
	AllowProdDemo       bool
	CORSOrigins         string
	Env                 string
	RedisAddr           string
	RedisPassword       string
	RedisDB             int
	LLMDisplayName      string
	LLMBaseURL          string
	LLMAPIKey           string
	LLMModel            string
	LLMAllowNoKey       bool
	LoginMaxFails       int
	LoginLockMin        int
	LoginIPPer5Min      int
	AIRatePerMin        int
	AIRatePerHour       int
	MaxBodyMB           int
	TileCacheMaxMB      int
	DPELTIntervalMin    int
	IotPlatformURL      string
	IotInternalToken    string
	CookieSecureMode    string
	CookieSameSite      string
	AllowTileQueryToken bool
}

// MaxBodyBytes 返回普通接口请求体上限（字节），未配置或非正数时按 10MB 兜底。
func (c Config) MaxBodyBytes() int64 {
	if c.MaxBodyMB <= 0 {
		return 10 << 20
	}
	return int64(c.MaxBodyMB) << 20
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, d int, allowZero bool) int {
	raw := strings.TrimSpace(os.Getenv(k))
	if raw == "" {
		return d
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return d
	}
	if allowZero {
		if v < 0 {
			return d
		}
		return v
	}
	if v <= 0 {
		return d
	}
	return v
}

func envBool(k string, d bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return d
	}
}

func envEnum(k, d string, allowed ...string) string {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return d
}

func (c Config) ValidateSecurity() error {
	if strings.TrimSpace(c.JWTSecret) == "" {
		return fmt.Errorf("未配置环境变量 SW_JWT_SECRET，拒绝启动：请设置高强度随机 JWT 签名密钥")
	}
	envName := strings.ToLower(strings.TrimSpace(c.Env))
	if envName == "prod" || envName == "production" {
		if c.SeedDemo && !c.AllowProdDemo {
			return fmt.Errorf("生产环境禁止默认开启演示数据（SW_ENV=%s 且 SW_SEED_DEMO=true），请将 SW_SEED_DEMO 设为 false，或确需在生产演示时显式设置 SW_ALLOW_PROD_DEMO=true", envName)
		}
		cors := strings.TrimSpace(c.CORSOrigins)
		if cors == "" || cors == "*" {
			return fmt.Errorf("生产环境禁止将 SW_CORS_ORIGINS 留空或设为通配符 *（SW_ENV=%s），请显式配置允许的跨域域名列表", envName)
		}
	}
	return nil
}

func Load() Config {
	return Config{
		Addr: env("SW_ADDR", ":8080"), DBDriver: env("SW_DB_DRIVER", "sqlite"), DSN: env("SW_DSN", "sw_demo.db"),
		JWTSecret: env("SW_JWT_SECRET", ""), SeedDemo: envBool("SW_SEED_DEMO", true),
		AllowProdDemo: envBool("SW_ALLOW_PROD_DEMO", false),
		CORSOrigins:   env("SW_CORS_ORIGINS", "*"), Env: env("SW_ENV", ""),
		RedisAddr:      strings.TrimSpace(env("SW_REDIS_ADDR", "")),
		RedisPassword:  os.Getenv("SW_REDIS_PASSWORD"),
		RedisDB:        envInt("SW_REDIS_DB", 0, true),
		LLMDisplayName: env("SW_LLM_DISPLAY_NAME", "苏水智脑·水务大模型"), LLMBaseURL: env("SW_LLM_BASE_URL", ""),
		LLMAPIKey: env("SW_LLM_API_KEY", ""), LLMModel: env("SW_LLM_MODEL", ""),
		LLMAllowNoKey:       envBool("SW_LLM_ALLOW_NO_KEY", false),
		LoginMaxFails:       envInt("SW_LOGIN_MAX_FAILS", 10, false),
		LoginLockMin:        envInt("SW_LOGIN_LOCK_MIN", 10, false),
		LoginIPPer5Min:      envInt("SW_LOGIN_IP_PER_5MIN", 30, false),
		AIRatePerMin:        envInt("SW_AI_RATE_PER_MIN", 30, false),
		AIRatePerHour:       envInt("SW_AI_RATE_PER_HOUR", 300, false),
		MaxBodyMB:           envInt("SW_MAX_BODY_MB", 10, false),
		TileCacheMaxMB:      envInt("SW_TILE_CACHE_MAX_MB", 256, false),
		DPELTIntervalMin:    envInt("SW_DP_ELT_INTERVAL_MIN", 15, true),
		IotPlatformURL:      strings.TrimRight(strings.TrimSpace(env("SW_IOT_PLATFORM_URL", "")), "/"),
		IotInternalToken:    strings.TrimSpace(env("SW_IOT_INTERNAL_TOKEN", "")),
		CookieSecureMode:    envEnum("SW_COOKIE_SECURE", "auto", "auto", "true", "false"),
		CookieSameSite:      envEnum("SW_COOKIE_SAMESITE", "lax", "lax", "strict", "none"),
		AllowTileQueryToken: envBool("SW_ALLOW_TILE_QUERY_TOKEN", false),
	}
}
