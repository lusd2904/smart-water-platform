// Package config 读取环境变量配置
package config

import (
	"fmt"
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
	if strings.TrimSpace(c.JWTSecret) == "" {
		return fmt.Errorf("未配置环境变量 SW_JWT_SECRET，拒绝启动：请设置高强度随机 JWT 签名密钥")
	}
	return nil
}

func Load() Config {
	return Config{
		Addr: env("SW_ADDR", ":8080"), DBDriver: env("SW_DB_DRIVER", "sqlite"), DSN: env("SW_DSN", "sw_demo.db"),
		JWTSecret: env("SW_JWT_SECRET", ""), SeedDemo: env("SW_SEED_DEMO", "true") == "true",
		CORSOrigins: env("SW_CORS_ORIGINS", "*"), Env: env("SW_ENV", ""),
		LLMDisplayName: env("SW_LLM_DISPLAY_NAME", "苏水智脑·水务大模型"), LLMBaseURL: env("SW_LLM_BASE_URL", ""),
		LLMAPIKey: env("SW_LLM_API_KEY", ""), LLMModel: env("SW_LLM_MODEL", ""),
	}
}
