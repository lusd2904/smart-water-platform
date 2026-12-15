package config

import (
	"strings"
	"testing"
)

func t29i4ContainsCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

func TestT29I4LoadNoJWTSecretFallback(t *testing.T) {
	t.Setenv("SW_JWT_SECRET", "")
	cfg := Load()
	if cfg.JWTSecret != "" {
		t.Fatalf("未配置 SW_JWT_SECRET 时不应存在回退默认值，实际长度为 %d", len(cfg.JWTSecret))
	}
	if err := cfg.ValidateSecurity(); err == nil {
		t.Fatal("未配置 SW_JWT_SECRET 时 ValidateSecurity 必须返回错误拒绝启动")
	} else if !t29i4ContainsCJK(err.Error()) {
		t.Fatalf("错误信息应为明确中文提示，实际为: %q", err.Error())
	}
}

func TestT29I4ValidateSecurityRejectsEmptyAcrossEnvs(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{
			name: "本地默认 sqlite",
			cfg:  Config{DBDriver: "sqlite", DSN: "sw_demo.db", Env: "", JWTSecret: ""},
		},
		{
			name: "开发环境空白密钥",
			cfg:  Config{DBDriver: "sqlite", DSN: "sw_demo.db", Env: "dev", JWTSecret: "   \t\n "},
		},
		{
			name: "本地 mysql 缺失密钥",
			cfg:  Config{DBDriver: "mysql", DSN: "sw@tcp(127.0.0.1:3306)/sw", Env: "", JWTSecret: ""},
		},
		{
			name: "生产环境缺失密钥",
			cfg:  Config{DBDriver: "mysql", DSN: "sw@tcp(10.0.0.1:3306)/sw", Env: "prod", JWTSecret: ""},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.ValidateSecurity()
			if err == nil {
				t.Fatalf("场景 %q 应拒绝启动", tc.name)
			}
			msg := err.Error()
			if !t29i4ContainsCJK(msg) {
				t.Fatalf("错误信息应包含中文说明，实际: %q", msg)
			}
			if strings.Contains(msg, "\t") || strings.Contains(msg, "\n") {
				t.Fatalf("错误信息不应回显配置值，实际: %q", msg)
			}
		})
	}
}

func TestT29I4ValidateSecurityAcceptsConfiguredSecret(t *testing.T) {
	const testSecret = "t29i4-unit-test-configured-key"
	t.Setenv("SW_JWT_SECRET", testSecret)
	cfg := Load()
	if cfg.JWTSecret != testSecret {
		t.Fatal("Load 未正确读取已设置的 SW_JWT_SECRET")
	}
	if err := cfg.ValidateSecurity(); err != nil {
		t.Fatalf("已配置有效密钥时不应返回错误: %v", err)
	}
}
