// Package config 读取环境变量配置
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Addr           string
	DBDriver       string
	DSN            string
	JWTSecret      string
	SeedDemo       bool
	CORSOrigins    string
	Env            string
	LLMDisplayName string
	LLMBaseURL     string
	LLMAPIKey      string
	LLMModel       string
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func (c Config) ValidateSecurity() error {
	prod := strings.EqualFold(strings.TrimSpace(c.Env), "prod") || strings.EqualFold(strings.TrimSpace(c.Env), "production")
	remote := false
	if !strings.EqualFold(c.DBDriver, "sqlite") {
		dsn := strings.TrimSpace(c.DSN)
		// MySQL 常见连接串会通过 tcp(host:port) 指定主机。
		host := ""
		if i := strings.Index(strings.ToLower(dsn), "tcp("); i >= 0 {
			if j := strings.Index(dsn[i+4:], ")"); j >= 0 {
				host = dsn[i+4 : i+4+j]
			}
		} else if u, err := url.Parse(dsn); err == nil {
			host = u.Hostname()
		}
		host = strings.ToLower(strings.TrimSpace(host))
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h
		}
		remote = host != "mysql" && host != "127.0.0.1" && host != "localhost"
	}
	secret := strings.TrimSpace(c.JWTSecret)
	if (prod || remote) && (secret == "" || secret == "sw-demo-secret-change-me") {
		return fmt.Errorf("JWT secret must be configured for production or remote database")
	}
	return nil
}

func Load() Config {
	return Config{
		Addr: env("SW_ADDR", ":8080"), DBDriver: env("SW_DB_DRIVER", "sqlite"), DSN: env("SW_DSN", "sw_demo.db"),
		JWTSecret: env("SW_JWT_SECRET", "sw-demo-secret-change-me"), SeedDemo: env("SW_SEED_DEMO", "true") == "true",
		CORSOrigins: env("SW_CORS_ORIGINS", "*"), Env: env("SW_ENV", ""),
		LLMDisplayName: env("SW_LLM_DISPLAY_NAME", "苏水智脑·水务大模型"), LLMBaseURL: env("SW_LLM_BASE_URL", ""),
		LLMAPIKey: env("SW_LLM_API_KEY", ""), LLMModel: env("SW_LLM_MODEL", ""),
	}
}
