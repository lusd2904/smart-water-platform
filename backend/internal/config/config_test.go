package config

import "testing"

func TestConfigDefaultsAndEnvParsing(t *testing.T) {
	keys := []string{
		"SW_REDIS_ADDR", "SW_REDIS_PASSWORD", "SW_REDIS_DB",
		"SW_LLM_ALLOW_NO_KEY", "SW_ALLOW_PROD_DEMO",
		"SW_LOGIN_MAX_FAILS", "SW_LOGIN_LOCK_MIN", "SW_LOGIN_IP_PER_5MIN",
		"SW_AI_RATE_PER_MIN", "SW_AI_RATE_PER_HOUR",
		"SW_MAX_BODY_MB", "SW_TILE_CACHE_MAX_MB",
	}
	for _, k := range keys {
		t.Setenv(k, "")
	}

	def := Load()
	if def.RedisAddr != "" || def.RedisPassword != "" || def.RedisDB != 0 {
		t.Fatalf("Redis 默认值异常: addr=%q db=%d", def.RedisAddr, def.RedisDB)
	}
	if def.LLMAllowNoKey || def.AllowProdDemo {
		t.Fatalf("安全开关默认应为 false: LLMAllowNoKey=%v AllowProdDemo=%v", def.LLMAllowNoKey, def.AllowProdDemo)
	}
	if def.LoginMaxFails != 10 || def.LoginLockMin != 10 || def.LoginIPPer5Min != 30 {
		t.Fatalf("登录限流默认值异常: %+v", def)
	}
	if def.AIRatePerMin != 30 || def.AIRatePerHour != 300 {
		t.Fatalf("AI 限流默认值异常: %+v", def)
	}
	if def.MaxBodyMB != 10 || def.MaxBodyBytes() != 10<<20 || def.TileCacheMaxMB != 256 {
		t.Fatalf("请求体或瓦片缓存默认值异常: MaxBodyMB=%d bytes=%d TileCacheMaxMB=%d", def.MaxBodyMB, def.MaxBodyBytes(), def.TileCacheMaxMB)
	}

	t.Setenv("SW_REDIS_ADDR", " redis:6379 ")
	t.Setenv("SW_REDIS_PASSWORD", "s3cr3t-test")
	t.Setenv("SW_REDIS_DB", "2")
	t.Setenv("SW_LLM_ALLOW_NO_KEY", "true")
	t.Setenv("SW_ALLOW_PROD_DEMO", "true")
	t.Setenv("SW_LOGIN_MAX_FAILS", "5")
	t.Setenv("SW_LOGIN_LOCK_MIN", "15")
	t.Setenv("SW_LOGIN_IP_PER_5MIN", "20")
	t.Setenv("SW_AI_RATE_PER_MIN", "12")
	t.Setenv("SW_AI_RATE_PER_HOUR", "120")
	t.Setenv("SW_MAX_BODY_MB", "16")
	t.Setenv("SW_TILE_CACHE_MAX_MB", "512")

	cfg := Load()
	if cfg.RedisAddr != "redis:6379" || cfg.RedisPassword != "s3cr3t-test" || cfg.RedisDB != 2 {
		t.Fatalf("Redis 环境变量解析失败: addr=%q db=%d", cfg.RedisAddr, cfg.RedisDB)
	}
	if !cfg.LLMAllowNoKey || !cfg.AllowProdDemo {
		t.Fatalf("布尔开关解析失败: LLMAllowNoKey=%v AllowProdDemo=%v", cfg.LLMAllowNoKey, cfg.AllowProdDemo)
	}
	if cfg.LoginMaxFails != 5 || cfg.LoginLockMin != 15 || cfg.LoginIPPer5Min != 20 {
		t.Fatalf("登录限流环境变量解析失败: max=%d lock=%d ip=%d", cfg.LoginMaxFails, cfg.LoginLockMin, cfg.LoginIPPer5Min)
	}
	if cfg.AIRatePerMin != 12 || cfg.AIRatePerHour != 120 {
		t.Fatalf("AI 限流环境变量解析失败: min=%d hour=%d", cfg.AIRatePerMin, cfg.AIRatePerHour)
	}
	if cfg.MaxBodyMB != 16 || cfg.MaxBodyBytes() != 16<<20 || cfg.TileCacheMaxMB != 512 {
		t.Fatalf("请求体或瓦片缓存环境变量解析失败: MaxBodyMB=%d bytes=%d TileCacheMaxMB=%d", cfg.MaxBodyMB, cfg.MaxBodyBytes(), cfg.TileCacheMaxMB)
	}
}

func TestConfigInvalidIntFallback(t *testing.T) {
	t.Setenv("SW_REDIS_DB", "-1")
	t.Setenv("SW_LOGIN_MAX_FAILS", "0")
	t.Setenv("SW_AI_RATE_PER_MIN", "abc")
	t.Setenv("SW_MAX_BODY_MB", "-5")
	t.Setenv("SW_TILE_CACHE_MAX_MB", "0")

	cfg := Load()
	if cfg.RedisDB != 0 || cfg.LoginMaxFails != 10 || cfg.AIRatePerMin != 30 || cfg.MaxBodyMB != 10 || cfg.TileCacheMaxMB != 256 {
		t.Fatalf("非法整数未回退默认值: db=%d max=%d aiMin=%d maxBody=%d tileCache=%d", cfg.RedisDB, cfg.LoginMaxFails, cfg.AIRatePerMin, cfg.MaxBodyMB, cfg.TileCacheMaxMB)
	}
	if (Config{MaxBodyMB: 0}).MaxBodyBytes() != 10<<20 || (Config{MaxBodyMB: -3}).MaxBodyBytes() != 10<<20 {
		t.Fatalf("MaxBodyBytes 非正数未按 10MB 兜底")
	}
}

func TestConfigCookieAuthSettings(t *testing.T) {
	t.Setenv("SW_COOKIE_SECURE", "")
	t.Setenv("SW_COOKIE_SAMESITE", "")
	t.Setenv("SW_ALLOW_TILE_QUERY_TOKEN", "")

	def := Load()
	if def.CookieSecureMode != "auto" {
		t.Fatalf("CookieSecureMode 默认值应为 auto，实际 %q", def.CookieSecureMode)
	}
	if def.CookieSameSite != "lax" {
		t.Fatalf("CookieSameSite 默认值应为 lax，实际 %q", def.CookieSameSite)
	}
	if def.AllowTileQueryToken {
		t.Fatalf("AllowTileQueryToken 默认值应为 false")
	}

	t.Setenv("SW_COOKIE_SECURE", " TRUE ")
	t.Setenv("SW_COOKIE_SAMESITE", " Strict ")
	t.Setenv("SW_ALLOW_TILE_QUERY_TOKEN", "true")
	cfg := Load()
	if cfg.CookieSecureMode != "true" || cfg.CookieSameSite != "strict" || !cfg.AllowTileQueryToken {
		t.Fatalf("Cookie 配置环境变量解析失败: secure=%q sameSite=%q allowTile=%v", cfg.CookieSecureMode, cfg.CookieSameSite, cfg.AllowTileQueryToken)
	}

	t.Setenv("SW_COOKIE_SECURE", " false ")
	t.Setenv("SW_COOKIE_SAMESITE", " NONE ")
	t.Setenv("SW_ALLOW_TILE_QUERY_TOKEN", "0")
	cfg = Load()
	if cfg.CookieSecureMode != "false" || cfg.CookieSameSite != "none" || cfg.AllowTileQueryToken {
		t.Fatalf("Cookie 配置大小写解析失败: secure=%q sameSite=%q allowTile=%v", cfg.CookieSecureMode, cfg.CookieSameSite, cfg.AllowTileQueryToken)
	}

	t.Setenv("SW_COOKIE_SECURE", "invalid-value")
	t.Setenv("SW_COOKIE_SAMESITE", "cross-site")
	t.Setenv("SW_ALLOW_TILE_QUERY_TOKEN", "maybe")
	cfg = Load()
	if cfg.CookieSecureMode != "auto" || cfg.CookieSameSite != "lax" || cfg.AllowTileQueryToken {
		t.Fatalf("Cookie 非法值未回退默认值: secure=%q sameSite=%q allowTile=%v", cfg.CookieSecureMode, cfg.CookieSameSite, cfg.AllowTileQueryToken)
	}
}

func TestValidateSecurityProdDemoGate(t *testing.T) {
	const secret = "unit-test-jwt-secret"
	cases := []struct {
		name    string
		env     string
		seed    bool
		allow   bool
		wantErr bool
	}{
		{name: "prod 开启演示且未放行应拒绝", env: "prod", seed: true, allow: false, wantErr: true},
		{name: "production 大写带空格开启演示未放行应拒绝", env: " PRODUCTION ", seed: true, allow: false, wantErr: true},
		{name: "prod 开启演示但显式放行", env: "prod", seed: true, allow: true, wantErr: false},
		{name: "prod 关闭演示应放行", env: "prod", seed: false, allow: false, wantErr: false},
		{name: "空环境开启演示应放行", env: "", seed: true, allow: false, wantErr: false},
		{name: "开发环境开启演示应放行", env: "dev", seed: true, allow: false, wantErr: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				JWTSecret:     secret,
				Env:           tc.env,
				SeedDemo:      tc.seed,
				AllowProdDemo: tc.allow,
				CORSOrigins:   "https://sw.example.com",
			}
			err := cfg.ValidateSecurity()
			if tc.wantErr && err == nil {
				t.Fatalf("预期返回错误，实际为 nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("预期放行，实际返回错误: %v", err)
			}
		})
	}
}

func TestValidateSecurityProdCORSGate(t *testing.T) {
	const secret = "unit-test-jwt-secret"
	cases := []struct {
		name    string
		env     string
		cors    string
		wantErr bool
	}{
		{name: "prod 通配符 CORS 应拒绝", env: "prod", cors: "*", wantErr: true},
		{name: "prod 空 CORS 应拒绝", env: "prod", cors: "   ", wantErr: true},
		{name: "production 带空格通配符应拒绝", env: " PRODUCTION ", cors: " * ", wantErr: true},
		{name: "prod 指定域名应放行", env: "prod", cors: "https://sw.example.com", wantErr: false},
		{name: "prod 多域名应放行", env: "prod", cors: "https://a.example.com,https://b.example.com", wantErr: false},
		{name: "本地空环境允许通配符", env: "", cors: "*", wantErr: false},
		{name: "开发环境允许空值", env: "dev", cors: "", wantErr: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				JWTSecret:   secret,
				Env:         tc.env,
				SeedDemo:    false,
				CORSOrigins: tc.cors,
			}
			err := cfg.ValidateSecurity()
			if tc.wantErr && err == nil {
				t.Fatalf("预期拒绝启动，实际返回 nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("预期放行，实际返回错误: %v", err)
			}
		})
	}
}
