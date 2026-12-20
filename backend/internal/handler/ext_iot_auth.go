package handler

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gorm.io/gorm"

	"swplatform/internal/cache"
)

const (
	iotAuthWindow       = 5 * time.Minute
	iotAuthCacheTTL     = 60 * time.Second
	iotAuthNonceTTL     = 6 * time.Minute
	iotAuthCacheMaxSize = 10000
)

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

// iotAuthDevCacheKey 以数据库实例指针和设备编码共同作为键，避免独立内存 SQLite 单测间串缓存。
type iotAuthDevCacheKey struct {
	db   *gorm.DB
	code string
}

type iotAuthDevCacheEntry struct {
	dev       IotDevice
	cbs       any
	expiresAt time.Time
}

type iotAuthKeyCacheEntry struct {
	path       string
	modTime    time.Time
	size       int64
	credential string
	verifier   string
	expiresAt  time.Time
}

var iotAuthCache = struct {
	mu   sync.RWMutex
	devs map[iotAuthDevCacheKey]iotAuthDevCacheEntry
	keys map[string]iotAuthKeyCacheEntry
}{
	devs: make(map[iotAuthDevCacheKey]iotAuthDevCacheEntry),
	keys: make(map[string]iotAuthKeyCacheEntry),
}

// iotAuthCacheHits 记录鉴权元数据与密钥缓存命中总数，供观测与单测校验。
var iotAuthCacheHits atomic.Uint64

// iotNonceStore 持有可选的分布式缓存实例（Redis 模式下用于跨实例防重放）。
var iotNonceStore atomic.Pointer[cache.Store]
var iotNonceRedisWarnAt atomic.Int64
var iotAuthHookedDB sync.Map

func iotAuthInvalidateByCallbacks(cbs any) {
	if cbs == nil {
		return
	}
	iotAuthCache.mu.Lock()
	for k, v := range iotAuthCache.devs {
		if v.cbs == cbs {
			delete(iotAuthCache.devs, k)
		}
	}
	iotAuthCache.mu.Unlock()
}

func iotAuthRegisterInvalidation(db *gorm.DB) {
	if db == nil {
		return
	}
	cbs := db.Callback()
	if cbs == nil {
		return
	}
	if _, loaded := iotAuthHookedDB.LoadOrStore(cbs, struct{}{}); loaded {
		return
	}
	invalidate := func(tx *gorm.DB) {
		if tx == nil || tx.Statement == nil {
			return
		}
		if tx.Statement.Table != "iot_device" && tx.Statement.Table != "" {
			return
		}
		if tx.Statement.Table == "" {
			return
		}
		iotAuthInvalidateByCallbacks(tx.Callback())
	}
	_ = cbs.Update().After("gorm:update").Register("sw:iot_auth_cache_inv_update", invalidate)
	_ = cbs.Delete().After("gorm:delete").Register("sw:iot_auth_cache_inv_delete", invalidate)
}

// iotSetNonceStore 注入用于物联网防重放 nonce 的缓存存储。
func iotSetNonceStore(store *cache.Store) {
	iotNonceStore.Store(store)
}

// iotAuthInvalidateCache 主动失效鉴权缓存；code 为空时清空全部设备与密钥缓存。
func iotAuthInvalidateCache(code string) {
	iotAuthCache.mu.Lock()
	defer iotAuthCache.mu.Unlock()
	if code == "" {
		clear(iotAuthCache.devs)
		clear(iotAuthCache.keys)
		return
	}
	delete(iotAuthCache.keys, code)
	for k := range iotAuthCache.devs {
		if k.code == code {
			delete(iotAuthCache.devs, k)
		}
	}
}

func iotAuthLookupDevice(db *gorm.DB, code string, now time.Time) (IotDevice, bool) {
	if db == nil {
		return IotDevice{}, false
	}
	iotAuthRegisterInvalidation(db)
	key := iotAuthDevCacheKey{db: db, code: code}
	iotAuthCache.mu.RLock()
	entry, ok := iotAuthCache.devs[key]
	iotAuthCache.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		iotAuthCacheHits.Add(1)
		return entry.dev, true
	}
	var dev IotDevice
	if db.Select("plant_id", "product_key", "iot_code", "secret_hash").Where("iot_code = ?", code).Take(&dev).Error != nil {
		return IotDevice{}, false
	}
	iotAuthCache.mu.Lock()
	if len(iotAuthCache.devs) >= iotAuthCacheMaxSize {
		for k, v := range iotAuthCache.devs {
			if !now.Before(v.expiresAt) {
				delete(iotAuthCache.devs, k)
			}
		}
	}
	iotAuthCache.devs[key] = iotAuthDevCacheEntry{dev: dev, cbs: db.Callback(), expiresAt: now.Add(iotAuthCacheTTL)}
	iotAuthCache.mu.Unlock()
	return dev, true
}

func iotAuthLookupKey(code string, now time.Time) (string, string, error) {
	dir, err := t29i3KeyDir(false)
	if err != nil {
		return "", "", err
	}
	path, err := t29i3KeyPath(dir, code)
	if err != nil {
		return "", "", err
	}
	info, statErr := os.Lstat(path)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return "", "", os.ErrNotExist
		}
		return "", "", errors.New("device key unavailable")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != sha256.Size*2 {
		return "", "", errors.New("device key must be a 0600 regular file with 256-bit hex data")
	}
	iotAuthCache.mu.RLock()
	entry, ok := iotAuthCache.keys[code]
	iotAuthCache.mu.RUnlock()
	if ok && entry.path == path && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) && now.Before(entry.expiresAt) {
		iotAuthCacheHits.Add(1)
		return entry.credential, entry.verifier, nil
	}
	credential, err := t29i3ReadKey(path)
	if err != nil {
		return "", "", err
	}
	verifier, err := t29i3KeyVerifier(code, credential)
	if err != nil {
		return "", "", err
	}
	iotAuthCache.mu.Lock()
	if len(iotAuthCache.keys) >= iotAuthCacheMaxSize {
		for k, v := range iotAuthCache.keys {
			if !now.Before(v.expiresAt) {
				delete(iotAuthCache.keys, k)
			}
		}
	}
	iotAuthCache.keys[code] = iotAuthKeyCacheEntry{
		path:       path,
		modTime:    info.ModTime(),
		size:       info.Size(),
		credential: credential,
		verifier:   verifier,
		expiresAt:  now.Add(iotAuthCacheTTL),
	}
	iotAuthCache.mu.Unlock()
	return credential, verifier, nil
}

// ValidateIotAuthConfig 校验已启用 MQTT 时的 Broker 凭据配置，由服务启动阶段显式调用。
func ValidateIotAuthConfig() error {
	if iotEnabled() && !iotAuthBrokerConfigured() {
		return errors.New("已启用 MQTT 接入，必须配置非空的 SW_IOT_MQTT_USER 和 SW_IOT_MQTT_PASSWORD（或 SW_IOT_MQTT_PASS）")
	}
	return nil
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
func iotAuthSign(credential, topic string, payload []byte, ts int64, nonce string) (string, error) {
	key, err := hex.DecodeString(credential)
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
	dev, ok := iotAuthLookupDevice(db, code, now)
	if !ok {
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
	credential, verifier, err := iotAuthLookupKey(code, now)
	if err != nil {
		return iotAuthReject("credential_unavailable")
	}
	if !hmac.Equal([]byte(dev.SecretHash), []byte(verifier)) {
		return iotAuthReject("credential_invalid")
	}
	want, err := iotAuthSign(credential, topic, payload, auth.TS, auth.Nonce)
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
	if store := iotNonceStore.Load(); store != nil && store.Mode() == "redis" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		ok, err := store.SetNX(ctx, "iot:nonce:"+device+":"+nonce, "1", iotAuthNonceTTL)
		cancel()
		if err == nil {
			if !ok {
				return iotAuthReject("auth_replay")
			}
			return nil
		}
		ms := now.UnixMilli()
		last := iotNonceRedisWarnAt.Load()
		if last == 0 || ms-last >= 30000 {
			if iotNonceRedisWarnAt.CompareAndSwap(last, ms) {
				log.Printf("[iot-auth] Redis 分布式 nonce 校验失败，已回退本地内存防重放: %v", err)
			}
		}
	}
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

// SW_IOT_DEVICE_KEY_DIR must name a private directory outside source control.
// Backend startup creates independent 256-bit device keys there; the simulator
// mounts the same directory read-only. Keys never come from database columns.
func t29i3KeyDir(create bool) (string, error) {
	dir := strings.TrimSpace(os.Getenv("SW_IOT_DEVICE_KEY_DIR"))
	if !filepath.IsAbs(dir) {
		return "", errors.New("device key directory must be configured with an absolute path")
	}
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", errors.New("cannot create device key directory")
		}
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", errors.New("device key directory unavailable")
	}
	info, err := os.Stat(realDir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return "", errors.New("device key directory must have mode 0700")
	}
	for parent := realDir; ; parent = filepath.Dir(parent) {
		for _, marker := range []string{".git", "go.mod"} {
			if _, err := os.Lstat(filepath.Join(parent, marker)); err == nil || !os.IsNotExist(err) {
				return "", errors.New("device key directory must be outside source control")
			}
		}
		if parent == filepath.Dir(parent) {
			break
		}
	}
	return realDir, nil
}

func t29i3KeyPath(dir, code string) (string, error) {
	if code == "" || len(code) > 128 {
		return "", errors.New("invalid device identity")
	}
	name := sha256.Sum256([]byte("sw/iot/device-key/v1\x00" + code))
	return filepath.Join(dir, hex.EncodeToString(name[:])+".key"), nil
}

func t29i3ReadKey(path string) (string, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return "", os.ErrNotExist
		}
		return "", errors.New("device key unavailable")
	}
	f := os.NewFile(uintptr(fd), "device-key")
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != sha256.Size*2 {
		return "", errors.New("device key must be a 0600 regular file with 256-bit hex data")
	}
	data, err := io.ReadAll(io.LimitReader(f, sha256.Size*2+1))
	if err != nil || len(data) != sha256.Size*2 {
		return "", errors.New("device key invalid")
	}
	key, err := hex.DecodeString(string(data))
	if err != nil || len(key) != sha256.Size {
		return "", errors.New("device key invalid")
	}
	return string(data), nil
}

func t29i3DeviceKey(code string, create bool) (string, error) {
	dir, err := t29i3KeyDir(create)
	if err != nil {
		return "", err
	}
	path, err := t29i3KeyPath(dir, code)
	if err != nil {
		return "", err
	}
	credential, err := t29i3ReadKey(path)
	if err == nil || !create || !errors.Is(err, os.ErrNotExist) {
		return credential, err
	}
	var entropy [sha256.Size]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", errors.New("cannot generate device key")
	}
	f, err := os.CreateTemp(dir, ".device-key-*")
	if err != nil {
		return "", errors.New("cannot create device key")
	}
	defer os.Remove(f.Name())
	defer f.Close()
	// Publish only a complete, synced file. Link never replaces an existing key,
	// so overlapping startup attempts all reuse the winner instead of rotating it.
	if err := f.Chmod(0600); err != nil {
		return "", errors.New("cannot secure device key")
	}
	if _, err := f.WriteString(hex.EncodeToString(entropy[:])); err != nil {
		return "", errors.New("cannot write device key")
	}
	if err := f.Sync(); err != nil {
		return "", errors.New("cannot persist device key")
	}
	if err := f.Close(); err != nil {
		return "", errors.New("cannot close device key")
	}
	if err := os.Link(f.Name(), path); err != nil && !os.IsExist(err) {
		return "", errors.New("cannot publish device key")
	}
	iotAuthInvalidateCache(code)
	return t29i3ReadKey(path)
}

// A domain-separated HMAC verifier fits the existing 64-character column, but
// cannot be used as the telemetry signing key, even by a database reader.
func t29i3KeyVerifier(code, credential string) (string, error) {
	key, err := hex.DecodeString(credential)
	if code == "" || err != nil || len(key) != sha256.Size {
		return "", errors.New("invalid device credential")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("sw/iot/device-verifier/v1\x00" + code))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// t29i3StagedKey 表示已落盘同步但尚未原子替换正式路径的设备密钥句柄，用于与数据库事务协调。
// 支持在 DB COMMIT 失败后无损还原旧密钥文件，或在新建/导入回滚时清理新文件。
type t29i3StagedKey struct {
	code      string
	tmp       string
	path      string
	backup    string
	hadOld    bool
	committed bool
	finalized bool
}

func (s *t29i3StagedKey) Commit() error {
	if s == nil || s.committed {
		return nil
	}
	if err := os.Rename(s.tmp, s.path); err != nil {
		return errors.New("cannot publish device key")
	}
	s.committed = true
	iotAuthInvalidateCache(s.code)
	return nil
}

// Finalize 在外层数据库事务真正 COMMIT 成功后调用，释放旧密钥备份文件。
func (s *t29i3StagedKey) Finalize() {
	if s == nil || s.finalized {
		return
	}
	s.finalized = true
	if s.backup != "" {
		_ = os.Remove(s.backup)
		s.backup = ""
	}
}

// Rollback 在未 Finalize 时触发：
// - 若尚未 Commit，则删除暂存与备份临时文件；
// - 若已 Commit 但外层 DB COMMIT 失败，则将旧密钥备份原子还原回正式路径（新建设备则删除新文件）。
func (s *t29i3StagedKey) Rollback() {
	if s == nil || s.finalized {
		return
	}
	if !s.committed {
		if s.tmp != "" {
			_ = os.Remove(s.tmp)
		}
		if s.backup != "" {
			_ = os.Remove(s.backup)
		}
		return
	}
	if s.hadOld && s.backup != "" {
		_ = os.Rename(s.backup, s.path)
		s.backup = ""
	} else {
		_ = os.Remove(s.path)
	}
	s.committed = false
	iotAuthInvalidateCache(s.code)
}

// t29i3StageDeviceKey 准备写入设备密钥文件（仅当 SW_IOT_DEVICE_KEY_DIR 已配置）并返回句柄与派生 verifier。
// 在调用 Commit 前不会覆盖既有正式密钥文件；若正式文件已存在则先落盘 0600 备份以便 DB COMMIT 失败时完整恢复。
func t29i3StageDeviceKey(code, rawSecret string) (*t29i3StagedKey, string, error) {
	if strings.TrimSpace(os.Getenv("SW_IOT_DEVICE_KEY_DIR")) == "" {
		return nil, "", nil
	}
	dir, err := t29i3KeyDir(true)
	if err != nil {
		return nil, "", err
	}
	path, err := t29i3KeyPath(dir, code)
	if err != nil {
		return nil, "", err
	}
	hexKey := strings.TrimSpace(rawSecret)
	if decoded, decErr := hex.DecodeString(hexKey); decErr != nil || len(decoded) != sha256.Size {
		sum := sha256.Sum256([]byte(rawSecret))
		hexKey = hex.EncodeToString(sum[:])
	}
	verifier, err := t29i3KeyVerifier(code, hexKey)
	if err != nil {
		return nil, "", err
	}
	var backupPath string
	hadOld := false
	if oldKey, readErr := t29i3ReadKey(path); readErr == nil {
		bf, bErr := os.CreateTemp(dir, ".device-key-bak-*")
		if bErr != nil {
			return nil, "", errors.New("cannot backup device key")
		}
		backupPath = bf.Name()
		if err := bf.Chmod(0600); err != nil {
			_ = bf.Close()
			_ = os.Remove(backupPath)
			return nil, "", errors.New("cannot secure device key backup")
		}
		if _, err := bf.WriteString(oldKey); err != nil {
			_ = bf.Close()
			_ = os.Remove(backupPath)
			return nil, "", errors.New("cannot write device key backup")
		}
		if err := bf.Sync(); err != nil {
			_ = bf.Close()
			_ = os.Remove(backupPath)
			return nil, "", errors.New("cannot persist device key backup")
		}
		if err := bf.Close(); err != nil {
			_ = os.Remove(backupPath)
			return nil, "", errors.New("cannot close device key backup")
		}
		hadOld = true
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return nil, "", readErr
	}
	f, err := os.CreateTemp(dir, ".device-key-*")
	if err != nil {
		if backupPath != "" {
			_ = os.Remove(backupPath)
		}
		return nil, "", errors.New("cannot create device key")
	}
	tmp := f.Name()
	cleanup := func() {
		_ = os.Remove(tmp)
		if backupPath != "" {
			_ = os.Remove(backupPath)
		}
	}
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		cleanup()
		return nil, "", errors.New("cannot secure device key")
	}
	if _, err := f.WriteString(hexKey); err != nil {
		_ = f.Close()
		cleanup()
		return nil, "", errors.New("cannot write device key")
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return nil, "", errors.New("cannot persist device key")
	}
	if err := f.Close(); err != nil {
		cleanup()
		return nil, "", errors.New("cannot close device key")
	}
	return &t29i3StagedKey{code: code, tmp: tmp, path: path, backup: backupPath, hadOld: hadOld}, verifier, nil
}
