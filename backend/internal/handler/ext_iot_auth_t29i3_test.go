package handler

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29i3TestDirectory(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "keys")
	t.Setenv("SW_IOT_DEVICE_KEY_DIR", dir)
	return dir
}

func t29i3TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// Isolated in-memory SQLite only; no application configuration or network.
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot open isolated test store")
	}
	if err := db.AutoMigrate(&IotDevice{}, &IotBind{}); err != nil {
		t.Fatal("cannot prepare isolated test store")
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal("cannot access isolated test store")
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	return db
}

func t29i3TestDevice(t *testing.T, db *gorm.DB, code string) string {
	t.Helper()
	key, err := t29i3DeviceKey(code, true)
	if err != nil {
		t.Fatal("cannot prepare test device key")
	}
	verifier, err := t29i3KeyVerifier(code, key)
	if err != nil {
		t.Fatal("cannot prepare test verifier")
	}
	if err := db.Create(&IotDevice{IotCode: code, ProductKey: "pump", PlantID: 7, SecretHash: verifier}).Error; err != nil {
		t.Fatal("cannot prepare test device")
	}
	t.Cleanup(func() {
		iotAuthReplay.Lock()
		defer iotAuthReplay.Unlock()
		for k := range iotAuthReplay.seen {
			if strings.HasPrefix(k, code+"\x00") {
				delete(iotAuthReplay.seen, k)
			}
		}
	})
	return key
}

func TestT29I3KeyLifecycle(t *testing.T) {
	dir := t29i3TestDirectory(t)
	a, err := t29i3DeviceKey("DEVICE-A", true)
	if err != nil {
		t.Fatal("cannot generate first key")
	}
	b, err := t29i3DeviceKey("DEVICE-B", true)
	if err != nil || a == b {
		t.Fatal("devices must have independent random keys")
	}
	again, err := t29i3DeviceKey("DEVICE-A", true)
	if err != nil || a != again {
		t.Fatal("startup must reuse an existing key")
	}
	for _, code := range []string{"DEVICE-A", "DEVICE-B"} {
		path, err := t29i3KeyPath(dir, code)
		if err != nil {
			t.Fatal("cannot locate test key")
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("key file must have mode 0600")
		}
	}
	path, err := t29i3KeyPath(dir, "../../outside")
	if err != nil || filepath.Dir(path) != dir {
		t.Fatal("device identity escaped its key directory")
	}
	verifierA, _ := t29i3KeyVerifier("DEVICE-A", a)
	verifierB, _ := t29i3KeyVerifier("DEVICE-B", a)
	if verifierA == a || verifierA == verifierB || len(verifierA) != sha256.Size*2 {
		t.Fatal("verifier must be separate from raw keys and isolated by device")
	}
	if iotSecret("DEVICE-A") != verifierA {
		t.Fatal("legacy helper must return only verifier material")
	}
}

func TestT29I3ConcurrentProvisioning(t *testing.T) {
	dir := t29i3TestDirectory(t)
	if _, err := t29i3KeyDir(true); err != nil {
		t.Fatal("cannot prepare key directory")
	}
	const workers = 16
	values := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range values {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			values[i], errs[i] = t29i3DeviceKey("CONCURRENT", true)
		}(i)
	}
	wg.Wait()
	for i := range values {
		if errs[i] != nil || values[i] == "" || values[i] != values[0] {
			t.Fatal("overlapping startups did not converge on one complete key")
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("provisioning left temporary key files")
	}
}

func TestT29I3KeySourceFailures(t *testing.T) {
	for _, mode := range []string{"missing", "wide-permissions", "malformed", "oversize", "symlink", "directory", "fifo"} {
		t.Run(mode, func(t *testing.T) {
			dir := t29i3TestDirectory(t)
			if _, err := t29i3DeviceKey("SOURCE", true); err != nil {
				t.Fatal("cannot prepare key source")
			}
			path, _ := t29i3KeyPath(dir, "SOURCE")
			if mode == "wide-permissions" {
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal("cannot change test mode")
				}
			} else {
				if err := os.Remove(path); err != nil {
					t.Fatal("cannot replace test source")
				}
				switch mode {
				case "malformed":
					if err := os.WriteFile(path, bytes.Repeat([]byte{'z'}, 64), 0600); err != nil {
						t.Fatal("cannot create malformed test source")
					}
				case "oversize":
					if err := os.WriteFile(path, make([]byte, 65), 0600); err != nil {
						t.Fatal("cannot create oversized test source")
					}
				case "symlink":
					other, err := t29i3DeviceKey("OTHER", true)
					if err != nil || other == "" {
						t.Fatal("cannot prepare symlink target")
					}
					target, _ := t29i3KeyPath(dir, "OTHER")
					if err := os.Symlink(target, path); err != nil {
						t.Fatal("cannot create test symlink")
					}
				case "directory":
					if err := os.Mkdir(path, 0600); err != nil {
						t.Fatal("cannot create directory test source")
					}
				case "fifo":
					if err := syscall.Mkfifo(path, 0600); err != nil {
						t.Fatal("cannot create fifo test source")
					}
				}
			}
			if _, err := t29i3DeviceKey("SOURCE", false); err == nil {
				t.Fatal("unsafe or missing key source accepted")
			}
			if mode != "missing" {
				if _, err := t29i3DeviceKey("SOURCE", true); err == nil {
					t.Fatal("startup replaced an unsafe key source")
				}
			}
		})
	}
	for _, dir := range []string{"", "relative/path"} {
		t.Setenv("SW_IOT_DEVICE_KEY_DIR", dir)
		if _, err := t29i3DeviceKey("SOURCE", true); err == nil {
			t.Fatal("unconfigured or relative key directory accepted")
		}
	}
	for _, marker := range []string{".git", "go.mod"} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, marker), nil, 0600); err != nil {
			t.Fatal("cannot create source-control test marker")
		}
		t.Setenv("SW_IOT_DEVICE_KEY_DIR", filepath.Join(root, "keys"))
		if _, err := t29i3DeviceKey("SOURCE", true); err == nil {
			t.Fatal("key generation inside source control accepted")
		}
	}
}

func TestT29I3AuthenticationAndVerifierIsolation(t *testing.T) {
	t29i3TestDirectory(t)
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	db := t29i3TestDB(t)
	code := "T29I3-AUTH"
	key := t29i3TestDevice(t, db, code)
	topic := "sw/v1/P07/pump/" + code + "/telemetry"
	now := time.Now().UTC().Truncate(time.Millisecond)
	verifier, _ := t29i3KeyVerifier(code, key)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	// Knowing the verifier, its hash or another device key must not authenticate.
	digest := sha256.Sum256([]byte(key))
	other := t29i3TestDevice(t, db, "T29I3-OTHER")
	for _, candidate := range []string{verifier, hex.EncodeToString(digest[:]), other} {
		packet := iotAuthTestPayload(t, candidate, topic, code, now, "rejected")
		if iotAuthenticate(db, topic, packet, now) == nil {
			t.Fatal("database material or another device key authenticated")
		}
	}
	packet := iotAuthTestPayload(t, key, topic, code, now, "valid")
	var altered map[string]any
	if json.Unmarshal(packet, &altered) != nil {
		t.Fatal("cannot parse test packet")
	}
	altered["props"].(map[string]any)["flow"] = 99
	tampered, _ := json.Marshal(altered)
	if iotAuthenticate(db, topic, tampered, now) == nil {
		t.Fatal("tampered packet accepted")
	}
	if iotAuthenticate(db, topic, packet, now) != nil {
		t.Fatal("valid packet rejected")
	}
	if iotAuthenticate(db, topic, packet, now) == nil {
		t.Fatal("replayed packet accepted")
	}
	expired := iotAuthTestPayload(t, key, topic, code, now.Add(-iotAuthWindow-time.Second), "expired")
	if iotAuthenticate(db, topic, expired, now) == nil {
		t.Fatal("expired packet accepted")
	}
	if err := db.Model(&IotDevice{}).Where("iot_code = ?", code).Update("secret_hash", key).Error; err != nil {
		t.Fatal("cannot prepare legacy database material")
	}
	if iotAuthenticate(db, topic, iotAuthTestPayload(t, key, topic, code, now, "legacy"), now) == nil {
		t.Fatal("legacy database material accepted without migration")
	}
	if strings.Contains(logs.String(), key) || strings.Contains(logs.String(), verifier) {
		t.Fatal("authentication logs exposed credential material")
	}
}

func TestT29I3SeedMigration(t *testing.T) {
	t29i3TestDirectory(t)
	db := t29i3TestDB(t)
	var entropy [sha256.Size]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		t.Fatal("cannot generate legacy test material")
	}
	legacy := hex.EncodeToString(entropy[:])
	if db.Create(&IotDevice{IotCode: "LEGACY", SecretHash: legacy}).Error != nil ||
		db.Create(&IotDevice{IotCode: "EMPTY"}).Error != nil {
		t.Fatal("cannot create legacy test devices")
	}
	if db.Model(&IotDevice{}).Where("iot_code = ?", "EMPTY").Update("secret_hash", nil).Error != nil {
		t.Fatal("cannot prepare null legacy verifier")
	}
	s := &iotSeeder{db: db, haveDev: map[string]bool{"LEGACY": true, "EMPTY": true}, insertDev: []IotDevice{{IotCode: "NEW"}}}
	if s.flushDevices() != nil {
		t.Fatal("seed verifier migration failed")
	}
	before := map[string]string{}
	for _, code := range []string{"LEGACY", "EMPTY", "NEW"} {
		var d IotDevice
		if db.Where("iot_code = ?", code).Take(&d).Error != nil {
			t.Fatal("migrated device missing")
		}
		key, err := t29i3DeviceKey(code, false)
		if err != nil {
			t.Fatal("migration did not persist a device key")
		}
		want, _ := t29i3KeyVerifier(code, key)
		if d.SecretHash != want || d.SecretHash == key || d.SecretHash == legacy {
			t.Fatal("database did not contain only the isolated verifier")
		}
		before[code] = d.SecretHash
	}
	s = &iotSeeder{db: db, haveDev: map[string]bool{"LEGACY": true, "EMPTY": true, "NEW": true}}
	if s.flushDevices() != nil {
		t.Fatal("repeat seed failed")
	}
	for code, want := range before {
		var d IotDevice
		if db.Where("iot_code = ?", code).Take(&d).Error != nil || d.SecretHash != want {
			t.Fatal("repeat seed rotated existing credentials")
		}
	}
	// Source failures must leave every database verifier unchanged.
	t.Setenv("SW_IOT_DEVICE_KEY_DIR", "")
	if s.flushDevices() == nil {
		t.Fatal("seed ignored missing key configuration")
	}
	for code, want := range before {
		var d IotDevice
		if db.Where("iot_code = ?", code).Take(&d).Error != nil || d.SecretHash != want {
			t.Fatal("failed seed changed database verifiers")
		}
	}
}

func TestT29I3SimulatorRoundTrip(t *testing.T) {
	t29i3TestDirectory(t)
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")
	db := t29i3TestDB(t)
	code := "T29I3-SIMULATOR"
	t29i3TestDevice(t, db, code)
	workspace := t.TempDir()
	source, err := os.ReadFile(filepath.Join("..", "..", "cmd", "iotsim", "mqtt.go"))
	if err != nil {
		t.Fatal("cannot read simulator source")
	}
	if strings.Contains(string(source), "secret_hash") || strings.Contains(string(source), "OpenReadOnlyDB") {
		t.Fatal("simulator retained a database credential dependency")
	}
	if os.WriteFile(filepath.Join(workspace, "mqtt.go"), source, 0600) != nil ||
		os.WriteFile(filepath.Join(workspace, "mqtt_t29i3_test.go"), []byte(t29i3SimulatorHarness), 0600) != nil {
		t.Fatal("cannot prepare isolated simulator harness")
	}
	output := filepath.Join(workspace, "packet.json")
	cmd := exec.Command("go", "test", "-count=1", "-run", "^TestT29I3Simulator$", ".")
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "GO111MODULE=off", "GOWORK=off", "T29I3_TEST_DEVICE="+code, "T29I3_TEST_OUTPUT="+output)
	if result, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated simulator harness failed: %s", result)
	}
	packet, err := os.ReadFile(output)
	if err != nil {
		t.Fatal("simulator did not emit a signed test packet")
	}
	topic := "sw/v1/P07/pump/" + code + "/telemetry"
	if iotAuthenticate(db, topic, packet, time.Now()) != nil {
		t.Fatal("backend rejected shared-source simulator signature")
	}
}

const t29i3SimulatorHarness = `package main

import (
    "encoding/hex"
    "crypto/sha256"
    "os"
    "path/filepath"
    "testing"
)

func TestT29I3Simulator(t *testing.T) {
    code := os.Getenv("T29I3_TEST_DEVICE")
    c, err := NewMQTTClient("mqtt://127.0.0.1:1", "fixture", "", "")
    if err != nil { t.Fatal("simulator construction failed") }
    topic := "sw/v1/P07/pump/" + code + "/telemetry"
    packet, err := c.signTelemetry(topic, []byte("{\"props\":{\"flow\":1.25}}"))
    if err != nil { t.Fatal("signing from shared source failed") }
    if os.WriteFile(os.Getenv("T29I3_TEST_OUTPUT"), packet, 0600) != nil { t.Fatal("cannot save test packet") }
    if _, err := c.signTelemetry("sw/v1/P07/pump/UNKNOWN/telemetry", []byte("{}")); err == nil { t.Fatal("unknown device was unsigned") }
    if _, err := c.signTelemetry(topic, []byte("null")); err == nil { t.Fatal("null telemetry accepted") }
    name := sha256.Sum256([]byte("sw/iot/device-key/v1\x00" + code))
    path := filepath.Join(c.deviceKeyDir, hex.EncodeToString(name[:])+".key")
    if os.Chmod(path, 0644) != nil { t.Fatal("cannot alter test file mode") }
    if _, err := c.signTelemetry(topic, []byte("{}")); err == nil { t.Fatal("insecure key file accepted") }
    if os.Chmod(path, 0600) != nil { t.Fatal("cannot restore test file mode") }
    t.Setenv("SW_IOT_DEVICE_KEY_DIR", "")
    c, err = NewMQTTClient("mqtt://127.0.0.1:1", "fixture", "", "")
    if err != nil { t.Fatal("cannot construct unconfigured test client") }
    if _, err := c.signTelemetry(topic, []byte("{}")); err == nil { t.Fatal("unconfigured client emitted unsigned telemetry") }
}
`
