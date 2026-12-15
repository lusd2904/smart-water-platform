package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

const iotAuthWindow = 5 * time.Minute

type iotAuthClaims struct {
	TS    int64  `json:"ts"`
	Nonce string `json:"nonce"`
	Sig   string `json:"sig"`
}

var iotAuthReplay = struct {
	sync.Mutex
	seen      map[string]time.Time
	nextPrune time.Time
}{seen: make(map[string]time.Time)}
var iotAuthRejected atomic.Uint64
var iotAuthLegacy atomic.Uint64

// Fail before starting an enabled subscriber with empty broker credentials.
func init() {
	if iotEnabled() && !iotAuthBrokerConfigured() {
		log.Fatal("[iot-auth] enabled MQTT requires a non-empty username and password")
	}
}

func iotAuthBrokerConfigured() bool {
	pass := os.Getenv("SW_IOT_MQTT_PASSWORD")
	if pass == "" {
		pass = os.Getenv("SW_IOT_MQTT_PASS")
	}
	return strings.TrimSpace(os.Getenv("SW_IOT_MQTT_USER")) != "" && strings.TrimSpace(pass) != ""
}

// iotAuthSign signs the topic and canonical JSON payload (with auth removed).
// Both the simulator and the ingest path use this function's wire format.
func iotAuthSign(secretHash, topic string, payload []byte, ts int64, nonce string) (string, error) {
	key, err := hex.DecodeString(secretHash)
	if err != nil || len(key) != sha256.Size {
		return "", errors.New("invalid device credential")
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(payload, &body); err != nil || body == nil {
		return "", errors.New("invalid telemetry payload")
	}
	delete(body, "auth")
	canonical, err := json.Marshal(body)
	if err != nil {
		return "", errors.New("invalid telemetry payload")
	}
	digest := sha256.Sum256(canonical)
	message := topic + "\n" + strconv.FormatInt(ts, 10) + "\n" + nonce + "\n" + hex.EncodeToString(digest[:])
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func iotAuthMode() string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("SW_IOT_AUTH_MODE")), "compat") {
		return "compat"
	}
	return "enforce"
}

// iotAuthenticate verifies the topic/device tuple before accepting any payload.
func iotAuthenticate(db *gorm.DB, topic string, payload []byte, now time.Time) error {
	plant, product, code, ok := iotParseTopic(topic)
	if !ok {
		return iotAuthReject("topic_invalid")
	}
	var dev IotDevice
	if db == nil || db.Where("iot_code = ?", code).Take(&dev).Error != nil {
		return iotAuthReject("device_unknown")
	}
	if iotPlantCode(dev.PlantID) != plant || dev.ProductKey != product || dev.IotCode != code {
		return iotAuthReject("device_tuple_mismatch")
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(payload, &body); err != nil || body == nil {
		return iotAuthReject("payload_invalid")
	}
	for key, want := range map[string]string{"deviceCode": code, "iotCode": code, "plantCode": plant, "productKey": product} {
		if raw, exists := body[key]; exists {
			var got string
			if json.Unmarshal(raw, &got) != nil || got != want {
				return iotAuthReject("payload_tuple_mismatch")
			}
		}
	}
	var auth *iotAuthClaims
	if raw, exists := body["auth"]; exists {
		var claims iotAuthClaims
		if json.Unmarshal(raw, &claims) != nil || claims.TS <= 0 || claims.Nonce == "" || len(claims.Nonce) > 128 || len(claims.Sig) != sha256.Size*2 {
			return iotAuthReject("auth_invalid")
		}
		auth = &claims
	}
	if auth == nil {
		if iotAuthMode() == "compat" {
			n := iotAuthLegacy.Add(1)
			if n == 1 || n%100 == 0 {
				log.Printf("[iot-auth] legacy unsigned telemetry accepted count=%d", n)
			}
			return nil
		}
		return iotAuthReject("auth_missing")
	}
	ts := time.UnixMilli(auth.TS)
	if delta := now.Sub(ts); delta > iotAuthWindow || delta < -iotAuthWindow {
		return iotAuthReject("auth_expired")
	}
	want, err := iotAuthSign(dev.SecretHash, topic, payload, auth.TS, auth.Nonce)
	if err != nil {
		return iotAuthReject("credential_invalid")
	}
	got, err := hex.DecodeString(auth.Sig)
	wantBytes, _ := hex.DecodeString(want)
	if err != nil || !hmac.Equal(got, wantBytes) {
		return iotAuthReject("signature_invalid")
	}
	return iotAuthClaimNonce(code, auth.Nonce, now, ts.Add(iotAuthWindow+time.Millisecond))
}

func iotAuthReject(reason string) error {
	n := iotAuthRejected.Add(1)
	if n == 1 || n%100 == 0 {
		log.Printf("[iot-auth] rejected telemetry reason=%s count=%d", reason, n)
	}
	return errors.New("iot authentication rejected")
}

func iotAuthClaimNonce(device, nonce string, now, expires time.Time) error {
	iotAuthReplay.Lock()
	defer iotAuthReplay.Unlock()
	if !now.Before(iotAuthReplay.nextPrune) {
		for key, expiry := range iotAuthReplay.seen {
			if !now.Before(expiry) {
				delete(iotAuthReplay.seen, key)
			}
		}
		iotAuthReplay.nextPrune = now.Add(time.Minute)
	}
	key := device + "\x00" + nonce
	if _, exists := iotAuthReplay.seen[key]; exists {
		return iotAuthReject("auth_replay")
	}
	if len(iotAuthReplay.seen) >= 100000 {
		return iotAuthReject("auth_capacity")
	}
	iotAuthReplay.seen[key] = expires
	return nil
}
