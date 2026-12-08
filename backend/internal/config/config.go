// Package config 读取环境变量配置
package config

import "os"

type Config struct {
	Addr      string // 监听地址
	DBDriver  string // mysql | sqlite（sqlite 仅用于本地演示）
	DSN       string
	JWTSecret string
	SeedDemo  bool
	// LLMDisplayName 对外展示的模型名称；底层接口地址、厂商、模型名不下发前端
	LLMDisplayName string
	// 大模型（标准对话补全接口，对外统一名称见 SW_LLM_DISPLAY_NAME）
	LLMBaseURL string
	LLMAPIKey  string
	LLMModel   string
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func Load() Config {
	return Config{
		Addr:           env("SW_ADDR", ":8080"),
		DBDriver:       env("SW_DB_DRIVER", "sqlite"),
		DSN:            env("SW_DSN", "sw_demo.db"),
		JWTSecret:      env("SW_JWT_SECRET", "sw-demo-secret-change-me"),
		SeedDemo:       env("SW_SEED_DEMO", "true") == "true",
		LLMDisplayName: env("SW_LLM_DISPLAY_NAME", "苏水智脑·水务大模型"),
		LLMBaseURL:     env("SW_LLM_BASE_URL", ""),
		LLMAPIKey:      env("SW_LLM_API_KEY", ""),
		LLMModel:       env("SW_LLM_MODEL", ""),
	}
}
