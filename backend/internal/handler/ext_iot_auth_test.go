package handler

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func iotAuthTestSetup(t *testing.T, code string) (*gorm.DB, string, time.Time) {
	t.Helper()
	db := iotAPITestDB(t).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	if err := db.AutoMigrate(&IotDevice{}); err != nil {
		t.Fatal(err)
	}
	// T29-I3: signing keys live in SW_IOT_DEVICE_KEY_DIR; the database only keeps a verifier.
	t29i3TestDirectory(t)
	secret, err := t29i3DeviceKey(code, true)
	if err != nil {
		t.Fatal("cannot provision test device key")
	}
	verifier, err := t29i3KeyVerifier(code, secret)
	if err != nil {
		t.Fatal("cannot derive test verifier")
	}
	if err := db.Create(&IotDevice{IotCode: code, ProductKey: "pump", PlantID: 7, SecretHash: verifier}).Error; err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		iotAuthReplay.Lock()
		defer iotAuthReplay.Unlock()
		for key := range iotAuthReplay.seen {
			if strings.HasPrefix(key, code+"\x00") {
				delete(iotAuthReplay.seen, key)
			}
		}
	})
	return db, secret, time.Now().UTC().Truncate(time.Millisecond)
}

func iotAuthTestPayload(t *testing.T, secret, topic, code string, ts time.Time, nonce string) []byte {
	t.Helper()
	body := map[string]any{"ts": ts.UnixMilli(), "props": map[string]any{"flow": 1.25}, "deviceCode": code, "iotCode": code, "plantCode": "P07", "productKey": "pump"}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := iotAuthSign(secret, topic, raw, ts.UnixMilli(), nonce)
	if err != nil {
		t.Fatal(err)
	}
	body["auth"] = iotAuthClaims{TS: ts.UnixMilli(), Nonce: nonce, Sig: sig}
	raw, err = json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIotAuthValidSignatureAndTuple(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	db, secret, now := iotAuthTestSetup(t, "AUTH-VALID")
	code := "AUTH-VALID"
	topic := "sw/v1/P07/pump/" + code + "/telemetry"
	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, secret, topic, code, now, "valid-nonce"), now); err != nil {
		t.Fatalf("valid signed tuple rejected: %v", err)
	}
}

func TestIotAuthRejectsTopicAndPayloadTupleMismatch(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "compat")
	db, _, now := iotAuthTestSetup(t, "AUTH-TUPLE")
	topic := "sw/v1/P07/pump/AUTH-TUPLE/telemetry"
	unsigned := []byte("{\"ts\":1,\"props\":{},\"plantCode\":\"P08\"}")
	for _, tc := range []struct {
		topic string
		body  []byte
	}{
		{"sw/v1/P08/pump/AUTH-TUPLE/telemetry", unsigned},
		{topic, unsigned},
		{topic, []byte("{\"ts\":1,\"props\":{},\"productKey\":\"other\"}")},
		{"sw/v1/P07/other/AUTH-TUPLE/telemetry", []byte("{\"ts\":1,\"props\":{}}")},
	} {
		if err := iotAuthenticate(db, tc.topic, tc.body, now); err == nil {
			t.Fatalf("mismatch accepted: %s", tc.topic)
		}
	}
}

func TestIotAuthRejectsTamperReplayExpiryAndForgery(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	db, secret, now := iotAuthTestSetup(t, "AUTH-SECURITY")
	code := "AUTH-SECURITY"
	topic := "sw/v1/P07/pump/" + code + "/telemetry"
	valid := iotAuthTestPayload(t, secret, topic, code, now, "once")
	var altered map[string]any
	if err := json.Unmarshal(valid, &altered); err != nil {
		t.Fatal(err)
	}
	altered["props"].(map[string]any)["flow"] = 99
	tampered, _ := json.Marshal(altered)
	if err := iotAuthenticate(db, topic, tampered, now); err == nil {
		t.Fatal("tampered message accepted")
	}
	if err := iotAuthenticate(db, topic, valid, now); err != nil {
		t.Fatalf("valid message rejected after tamper: %v", err)
	}
	if err := iotAuthenticate(db, topic, valid, now); err == nil {
		t.Fatal("replayed nonce accepted")
	}
	expired := iotAuthTestPayload(t, secret, topic, code, now.Add(-iotAuthWindow-time.Second), "expired")
	if err := iotAuthenticate(db, topic, expired, now); err == nil {
		t.Fatal("expired signature accepted")
	}
	forged := iotAuthTestPayload(t, secret, topic, code, now, "forged")
	var forgedBody map[string]any
	_ = json.Unmarshal(forged, &forgedBody)
	forgedBody["auth"].(map[string]any)["sig"] = strings.Repeat("0", 64)
	forged, _ = json.Marshal(forgedBody)
	t.Setenv("SW_IOT_AUTH_MODE", "compat")
	if err := iotAuthenticate(db, topic, forged, now); err == nil {
		t.Fatal("compat accepted forged signature")
	}
}

func TestIotAuthModeAndRedactedLogs(t *testing.T) {
	db, secret, now := iotAuthTestSetup(t, "AUTH-MODE")
	topic := "sw/v1/P07/pump/AUTH-MODE/telemetry"
	unsigned := []byte("{\"ts\":1,\"props\":{}}")
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	if err := iotAuthenticate(db, topic, unsigned, now); err == nil {
		t.Fatal("enforce accepted unsigned telemetry")
	}
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })
	t.Setenv("SW_IOT_AUTH_MODE", "compat")
	if err := iotAuthenticate(db, topic, unsigned, now); err != nil {
		t.Fatalf("compat rejected unsigned telemetry: %v", err)
	}
	bad := []byte("{\"auth\":{\"ts\":1,\"nonce\":\"invalid\",\"sig\":\"invalid\"}}")
	if err := iotAuthenticate(db, topic, bad, now); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("compat must reject invalid credentials with a redacted error")
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatal("authentication log disclosed SecretHash")
	}
}

func TestIotAuthRejectsPayloadIdentityAliases(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "compat")
	db, _, now := iotAuthTestSetup(t, "AUTH-ALIASES")
	topic := "sw/v1/P07/pump/AUTH-ALIASES/telemetry"
	for _, field := range []string{"deviceCode", "iotCode", "plantCode", "productKey"} {
		for _, wrong := range []any{"other", 7, nil} {
			raw, err := json.Marshal(map[string]any{"ts": now.UnixMilli(), "props": map[string]any{}, field: wrong})
			if err != nil {
				t.Fatal("cannot construct test payload")
			}
			if err := iotAuthenticate(db, topic, raw, now); err == nil {
				t.Fatalf("compat accepted mismatched identity alias %s", field)
			}
		}
	}
}

func TestIotAuthBrokerCredentialsRequired(t *testing.T) {
	t.Setenv("SW_IOT_MQTT_USER", "")
	t.Setenv("SW_IOT_MQTT_PASSWORD", "")
	t.Setenv("SW_IOT_MQTT_PASS", "")
	if iotAuthBrokerConfigured() {
		t.Fatal("empty MQTT credentials accepted")
	}
	t.Setenv("SW_IOT_MQTT_USER", "test-subscriber")
	if iotAuthBrokerConfigured() {
		t.Fatal("empty MQTT password accepted")
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal("cannot generate test credential")
	}
	t.Setenv("SW_IOT_MQTT_PASSWORD", hex.EncodeToString(entropy[:]))
	if !iotAuthBrokerConfigured() {
		t.Fatal("configured MQTT credentials rejected")
	}
}

func TestIotAuthFutureSignatureReplayWindow(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	db, secret, now := iotAuthTestSetup(t, "AUTH-FUTURE")
	topic := "sw/v1/P07/pump/AUTH-FUTURE/telemetry"
	msg := iotAuthTestPayload(t, secret, topic, "AUTH-FUTURE", now.Add(iotAuthWindow-time.Second), "future")
	if err := iotAuthenticate(db, topic, msg, now); err != nil {
		t.Fatalf("within-window future signature rejected: %v", err)
	}
	if err := iotAuthenticate(db, topic, msg, now.Add(iotAuthWindow+time.Second)); err == nil {
		t.Fatal("nonce expired before future-dated signature expired")
	}
}

func TestValidateIotAuthConfig(t *testing.T) {
	t.Run("关闭 IoT 时放行", func(t *testing.T) {
		t.Setenv("SW_IOT_ENABLE", "false")
		t.Setenv("SW_IOT_MQTT_USER", "")
		t.Setenv("SW_IOT_MQTT_PASSWORD", "")
		t.Setenv("SW_IOT_MQTT_PASS", "")
		if err := ValidateIotAuthConfig(); err != nil {
			t.Fatalf("关闭 IoT 时不应报错: %v", err)
		}
	})

	t.Run("开启 IoT 缺凭据时报错", func(t *testing.T) {
		t.Setenv("SW_IOT_ENABLE", "true")
		t.Setenv("SW_IOT_MQTT_USER", "")
		t.Setenv("SW_IOT_MQTT_PASSWORD", "")
		t.Setenv("SW_IOT_MQTT_PASS", "")
		if err := ValidateIotAuthConfig(); err == nil {
			t.Fatal("开启 IoT 且凭据为空时应返回错误")
		}

		t.Setenv("SW_IOT_MQTT_USER", "sw-broker-user")
		if err := ValidateIotAuthConfig(); err == nil {
			t.Fatal("开启 IoT 且缺少密码时应返回错误")
		}
	})

	t.Run("开启 IoT 凭据齐全时放行", func(t *testing.T) {
		var entropy [16]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			t.Fatal(err)
		}
		t.Setenv("SW_IOT_ENABLE", "true")
		t.Setenv("SW_IOT_MQTT_USER", "sw-broker-user")
		t.Setenv("SW_IOT_MQTT_PASSWORD", hex.EncodeToString(entropy[:]))
		t.Setenv("SW_IOT_MQTT_PASS", "")
		if err := ValidateIotAuthConfig(); err != nil {
			t.Fatalf("使用 SW_IOT_MQTT_PASSWORD 时不应报错: %v", err)
		}

		t.Setenv("SW_IOT_MQTT_PASSWORD", "")
		t.Setenv("SW_IOT_MQTT_PASS", hex.EncodeToString(entropy[:]))
		if err := ValidateIotAuthConfig(); err != nil {
			t.Fatalf("使用 SW_IOT_MQTT_PASS 时不应报错: %v", err)
		}
	})
}

func TestIotAuthCacheHitInvalidationAndDBIsolation(t *testing.T) {
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	const code = "AUTH-CACHE-T54"
	db, secret, now := iotAuthTestSetup(t, code)
	t.Cleanup(func() { iotAuthInvalidateCache(code) })
	topic := "sw/v1/P07/pump/" + code + "/telemetry"

	var dbQueries atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("t54_count_iot_device_query", func(tx *gorm.DB) {
		if tx.Statement.Table == "iot_device" {
			dbQueries.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}

	hitsBefore := iotAuthCacheHits.Load()
	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, secret, topic, code, now, "cache-n1"), now); err != nil {
		t.Fatalf("首次鉴权应通过: %v", err)
	}
	if dbQueries.Load() != 1 {
		t.Fatalf("首次鉴权应查询 DB 1 次，实际 %d", dbQueries.Load())
	}

	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, secret, topic, code, now, "cache-n2"), now); err != nil {
		t.Fatalf("二次鉴权应命中缓存通过: %v", err)
	}
	if dbQueries.Load() != 1 {
		t.Fatalf("二次鉴权应跳过 DB 查询，实际查询次数 %d", dbQueries.Load())
	}
	if got := iotAuthCacheHits.Load() - hitsBefore; got < 2 {
		t.Fatalf("二次鉴权应至少命中设备与密钥缓存 2 次，实际 %d", got)
	}

	// 验证独立 *gorm.DB 实例之间缓存完全隔离。
	db2, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db2.AutoMigrate(&IotDevice{}); err != nil {
		t.Fatal(err)
	}
	conn2, err := db2.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn2.Close() })
	if err := iotAuthenticate(db2, topic, iotAuthTestPayload(t, secret, topic, code, now, "cache-db2"), now); err == nil {
		t.Fatal("未录入设备的独立内存库不应串用其他 DB 实例的缓存")
	}

	// 密钥轮换（Stage + Commit）后应自动失效缓存并切换为新密钥。
	newSecret := strings.Repeat("a", 64)
	staged, newVerifier, err := t29i3StageDeviceKey(code, newSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err := staged.Commit(); err != nil {
		staged.Rollback()
		t.Fatal(err)
	}
	staged.Finalize()
	if err := db.Model(&IotDevice{}).Where("iot_code = ?", code).Update("secret_hash", newVerifier).Error; err != nil {
		t.Fatal(err)
	}
	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, secret, topic, code, now, "cache-old"), now); err == nil {
		t.Fatal("密钥轮换后旧密钥应被拒绝")
	}
	if dbQueries.Load() < 2 {
		t.Fatalf("缓存失效后应重新查询 DB，实际 %d", dbQueries.Load())
	}
	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, newSecret, topic, code, now, "cache-new"), now); err != nil {
		t.Fatalf("密钥轮换后新密钥应通过鉴权: %v", err)
	}

	// 直接修改磁盘密钥文件 mtime/内容时，应通过 os.Lstat 自动检测并失效密钥缓存。
	dir, err := t29i3KeyDir(false)
	if err != nil {
		t.Fatal(err)
	}
	path, err := t29i3KeyPath(dir, code)
	if err != nil {
		t.Fatal(err)
	}
	diskSecret := strings.Repeat("b", 64)
	if err := os.WriteFile(path, []byte(diskSecret), 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	diskVerifier, err := t29i3KeyVerifier(code, diskSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&IotDevice{}).Where("iot_code = ?", code).Update("secret_hash", diskVerifier).Error; err != nil {
		t.Fatal(err)
	}
	iotAuthInvalidateCache(code)
	if err := iotAuthenticate(db, topic, iotAuthTestPayload(t, diskSecret, topic, code, now, "cache-disk"), now); err != nil {
		t.Fatalf("磁盘密钥更新后应通过鉴权: %v", err)
	}
	iotSetNonceStore(nil)
}
