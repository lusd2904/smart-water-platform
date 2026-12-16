package handler

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29i6TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:t29i6_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open in-memory database: %v", err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatalf("open test connection: %v", err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&IotShadow{}); err != nil {
		t.Fatalf("migrate shadow: %v", err)
	}
	return db
}

func TestT29I6AlarmLimitReadsDesiredShadow(t *testing.T) {
	db := t29i6TestDB(t)
	if err := db.Create(&IotShadow{IotCode: "dev-1", Reported: "{}", Desired: "{\"alarmLimit\":{\"ph\":0,\"flow\":12.5}}"}).Error; err != nil {
		t.Fatalf("create shadow: %v", err)
	}

	if got, ok := t29i6AlarmLimit(db, "dev-1", "ph"); !ok || got != 0 {
		t.Fatalf("explicit zero should disable the alarm and remain present: got (%v, %v)", got, ok)
	}
	if got, ok := t29i6AlarmLimit(db, "dev-1", "flow"); !ok || got != 12.5 {
		t.Fatalf("desired threshold mismatch: got (%v, %v)", got, ok)
	}
	if _, ok := t29i6AlarmLimit(db, "dev-1", "missing"); ok {
		t.Fatal("missing shadow property must not fall back to a cached threshold")
	}
	if _, ok := t29i6AlarmLimit(db, "unknown", "ph"); ok {
		t.Fatal("missing shadow must not provide an alarm threshold")
	}
}

func TestT29I6AlarmLimitRejectsCorruptDesired(t *testing.T) {
	db := t29i6TestDB(t)
	if err := db.Create(&IotShadow{IotCode: "dev-2", Reported: "{}", Desired: "not-json"}).Error; err != nil {
		t.Fatalf("create shadow: %v", err)
	}
	if _, ok := t29i6AlarmLimit(db, "dev-2", "ph"); ok {
		t.Fatal("corrupt desired JSON must not be treated as an alarm threshold")
	}
}

func TestT29I6AlarmLimitRejectsNullDesired(t *testing.T) {
	db := t29i6TestDB(t)
	if err := db.Create(&IotShadow{IotCode: "dev-null", Reported: "{}", Desired: `{"alarmLimit":{"ph":null}}`}).Error; err != nil {
		t.Fatalf("create shadow: %v", err)
	}
	if _, ok := t29i6AlarmLimit(db, "dev-null", "ph"); ok {
		t.Fatal("null desired threshold must remain unset")
	}
}

func TestT29I6BodyLimitRejectsOversizedCSVBeforeHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	called := false
	r.POST("/import", t29i6BodyLimit(), func(c *gin.Context) {
		called = true
		c.Status(http.StatusNoContent)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized CSV status = %d, want %d", w.Code, http.StatusRequestEntityTooLarge)
	}
	if called {
		t.Fatal("oversized CSV reached the audited endpoint")
	}
}

func TestT29I6DeviceCreateRejectsPlantOutsideScope(t *testing.T) {
	db := t29i6TestDB(t)
	if err := db.AutoMigrate(&IotDevice{}); err != nil {
		t.Fatalf("migrate device: %v", err)
	}
	h := &H{DB: db}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/biz/iot/devices", strings.NewReader(`{"iotCode":"foreign-1","name":"外厂设备","productKey":"flow","plantId":2}`))
	c.Set("sw.scope", &mw.Scope{Role: "admin", PlantIDs: []uint{1}})
	h.t29i6DeviceCreate(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("foreign plant create status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var count int64
	if err := db.Model(&IotDevice{}).Count(&count).Error; err != nil {
		t.Fatalf("count devices: %v", err)
	}
	if count != 0 {
		t.Fatalf("foreign plant create wrote %d devices", count)
	}
}

func TestT29I6DesiredRejectsForeignPlantAndNullThreshold(t *testing.T) {
	t.Run("foreign plant", func(t *testing.T) {
		db := iotAPITestDB(t)
		if err := db.Create(&IotDevice{IotCode: "foreign-2", PlantID: 2, ProductKey: "flow"}).Error; err != nil {
			t.Fatalf("create device: %v", err)
		}
		r := iotAPIRouter(db, "admin", "plant", []uint{1})
		code, _ := iotDo(t, r, http.MethodPut, "/api/iot/devices/foreign-2/desired", `{"alarmLimit":{"ph":8}}`)
		if code != http.StatusNotFound {
			t.Fatalf("foreign desired update status = %d, want %d", code, http.StatusNotFound)
		}
		var count int64
		if err := db.Model(&IotShadow{}).Count(&count).Error; err != nil {
			t.Fatalf("count shadows: %v", err)
		}
		if count != 0 {
			t.Fatalf("foreign desired update wrote %d shadows", count)
		}
	})

	t.Run("null threshold", func(t *testing.T) {
		db := iotAPITestDB(t)
		if err := db.Create(&IotDevice{IotCode: "local-1", PlantID: 1, ProductKey: "flow"}).Error; err != nil {
			t.Fatalf("create device: %v", err)
		}
		r := iotAPIRouter(db, "admin", "plant", []uint{1})
		code, _ := iotDo(t, r, http.MethodPut, "/api/iot/devices/local-1/desired", `{"alarmLimit":{"ph":null}}`)
		if code != http.StatusBadRequest {
			t.Fatalf("null threshold status = %d, want %d", code, http.StatusBadRequest)
		}
		var count int64
		if err := db.Model(&IotShadow{}).Count(&count).Error; err != nil {
			t.Fatalf("count shadows: %v", err)
		}
		if count != 0 {
			t.Fatalf("null threshold wrote %d shadows", count)
		}
	})
}

func TestT29I6RevokedBizButtonOverridesLegacyRoleWildcard(t *testing.T) {
	db := t29i6TestDB(t)
	if err := db.AutoMigrate(&BizRolePerm{}, &model.Role{}); err != nil {
		t.Fatalf("migrate permissions: %v", err)
	}
	if err := db.Create(&model.Role{Code: "operator", Perms: "*"}).Error; err != nil {
		t.Fatalf("create legacy role: %v", err)
	}
	if err := db.Create(&BizRolePerm{RoleCode: "operator", Menus: "iot", Buttons: "iot.bind.view"}).Error; err != nil {
		t.Fatalf("create business permission: %v", err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/iot/devices", nil)
	c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if (&H{DB: db}).iotCanEdit(c) {
		t.Fatal("legacy role wildcard must not restore a revoked business button")
	}
}

func t29i6LedgerFixture(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	t.Setenv("SW_IOT_ENABLE", "false")
	db := t29i6TestDB(t)
	if err := db.AutoMigrate(&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &model.MonitorPoint{}, &BizRolePerm{}, &BizAuditLog{}, &model.User{}, &model.Role{}, &model.Org{}); err != nil {
		t.Fatalf("migrate ledger fixture: %v", err)
	}
	if err := db.Create(&IotProduct{Key: "flow", Name: "流量计"}).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	if err := db.Create(&IotProperty{ProductKey: "flow", Code: "flow", Name: "流量", RangeLo: 0, RangeHi: 100, SampleSec: 60}).Error; err != nil {
		t.Fatalf("create property: %v", err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Role: "admin", UserID: 1, PlantIDs: []uint{1}})
		c.Next()
	})
	h := &H{DB: db}
	a := r.Group("/api")
	h.t29i6Register(a)
	a.PUT("/iot/devices/:code/desired", h.iotDesiredUpdate)
	return db, r
}

func TestT29I6LedgerLifecycleAndCSVScope(t *testing.T) {
	db, r := t29i6LedgerFixture(t)
	create := t29i6DeviceInput{IotCode: "local-1", Name: "=SUM(1,2)", ProductKey: "flow", PlantID: 1, Lng: -70.1, Lat: -20.2}
	create.Secret = "test-credential"
	body, err := json.Marshal(create)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := iotDo(t, r, http.MethodPost, "/api/biz/iot/devices", string(body))
	if code != http.StatusOK {
		t.Fatalf("device create status = %d", code)
	}
	code, _ = iotDo(t, r, http.MethodPost, "/api/biz/iot/devices", string(body))
	if code != http.StatusConflict {
		t.Fatalf("duplicate create status = %d", code)
	}
	if err := db.Create(&IotDevice{IotCode: "other-plant", ProductKey: "flow", PlantID: 2}).Error; err != nil {
		t.Fatal(err)
	}
	code, raw := iotDo(t, r, http.MethodGet, "/api/biz/iot/devices/export", "")
	if code != http.StatusOK {
		t.Fatalf("CSV export status = %d", code)
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("scoped CSV rows = %d, parse error = %v", len(rows), err)
	}
	if rows[1][0] != "local-1" || rows[1][1] != "'=SUM(1,2)" || rows[1][6] != "-70.1" || rows[1][7] != "-20.2" {
		t.Fatal("CSV scope, formula escaping, or numeric coordinate preservation failed")
	}
	code, raw = iotDo(t, r, http.MethodGet, "/api/biz/iot/devices/export?format=json", "")
	var result struct{ Data struct{ CSV string } }
	if json.Unmarshal(raw, &result) != nil || code != http.StatusOK || result.Data.CSV == "" {
		t.Fatal("JSON export must expose CSV through the existing HTTP envelope")
	}
	code, _ = iotDo(t, r, http.MethodPut, "/api/biz/iot/devices/other-plant", string(body))
	if code != http.StatusNotFound {
		t.Fatalf("foreign device update status = %d", code)
	}
	create.Name = "维护后设备"
	body, _ = json.Marshal(create)
	code, _ = iotDo(t, r, http.MethodPut, "/api/biz/iot/devices/local-1", string(body))
	if code != http.StatusOK {
		t.Fatalf("device update status = %d", code)
	}
	code, _ = iotDo(t, r, http.MethodDelete, "/api/biz/iot/devices/local-1", "")
	if code != http.StatusOK {
		t.Fatalf("device delete status = %d", code)
	}
}

func TestT29I6CSVImportRejectsForeignRowsAtomically(t *testing.T) {
	db, r := t29i6LedgerFixture(t)
	header := "iotCode,name,productKey,plantId,targetType,targetId,lng,lat,battery\n"
	valid := "csv-1,本厂设备,flow,1,,0,-70,-20,false\n"
	foreign := "csv-2,外厂设备,flow,2,,0,0,0,false\n"
	code, _ := iotDo(t, r, http.MethodPost, "/api/biz/iot/devices/import", header+valid+foreign)
	if code != http.StatusBadRequest {
		t.Fatalf("foreign CSV import status = %d", code)
	}
	var count int64
	if err := db.Model(&IotDevice{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("invalid CSV wrote %d rows, count error = %v", count, err)
	}
	code, _ = iotDo(t, r, http.MethodPost, "/api/biz/iot/devices/import", header+valid+strings.Repeat(" ", 1<<20))
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized import status = %d", code)
	}
	if err := db.Model(&IotDevice{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("oversized CSV wrote %d rows, count error = %v", count, err)
	}
	code, raw := iotDo(t, r, http.MethodPost, "/api/biz/iot/devices/import", header+valid)
	var result struct {
		Data struct {
			Imported    int
			Credentials []map[string]any
		}
	}
	if json.Unmarshal(raw, &result) != nil || code != http.StatusOK || result.Data.Imported != 1 || len(result.Data.Credentials) != 1 {
		t.Fatal("valid CSV import must return one generated credential per new device")
	}
}

func TestT29I6DesiredThresholdSyncAndRollback(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(fmt.Sprintf("foreign_binding_%t", foreign), func(t *testing.T) {
			db, r := t29i6LedgerFixture(t)
			plant := uint(1)
			if foreign {
				plant = 2
			}
			point := model.MonitorPoint{PlantID: plant, Code: "FLOW-1", Name: "流量点", Limit: 8}
			for _, row := range []any{&point, &IotDevice{IotCode: "sync-1", ProductKey: "flow", PlantID: 1}, &IotShadow{IotCode: "sync-1", Reported: "{}", Desired: `{"sampleSec":60,"alarmLimit":{"flow":8,"other":3}}`, Version: 2}} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Create(&IotBind{IotCode: "sync-1", ProductKey: "flow", PropCode: "flow", Target: "monitor", TargetID: point.ID, TargetCode: point.Code}).Error; err != nil {
				t.Fatal(err)
			}
			code, raw := iotDo(t, r, http.MethodPut, "/api/iot/devices/sync-1/desired", `{"sampleSec":120,"alarmLimit":{"flow":0}}`)
			if foreign {
				if code != http.StatusInternalServerError {
					t.Fatalf("invalid binding status = %d", code)
				}
			} else {
				var result struct {
					Data struct {
						Saved          bool
						Delivered      bool
						DeliveryStatus string
					}
				}
				if json.Unmarshal(raw, &result) != nil || code != http.StatusOK || !result.Data.Saved || result.Data.Delivered || result.Data.DeliveryStatus != "disabled" {
					t.Fatal("disabled IoT must save without claiming delivery")
				}
			}
			if err := db.First(&point, point.ID).Error; err != nil {
				t.Fatal(err)
			}
			var shadow IotShadow
			if err := db.Where("iot_code = ?", "sync-1").Take(&shadow).Error; err != nil {
				t.Fatal(err)
			}
			var desired struct {
				SampleSec  int
				AlarmLimit map[string]float64
			}
			if err := json.Unmarshal([]byte(shadow.Desired), &desired); err != nil {
				t.Fatal(err)
			}
			if foreign {
				if point.Limit != 8 || desired.AlarmLimit["flow"] != 8 || shadow.Version != 2 {
					t.Fatal("invalid binding must roll back shadow and monitor limits")
				}
			} else if point.Limit != 0 || desired.AlarmLimit["flow"] != 0 || desired.AlarmLimit["other"] != 3 || desired.SampleSec != 120 || shadow.Version != 3 {
				t.Fatal("desired merge and monitor threshold synchronization failed")
			}
		})
	}
}

func TestT29I6SharedPropertyRejectsPartialPlantScope(t *testing.T) {
	db, r := t29i6LedgerFixture(t)
	for _, plant := range []uint{1, 2} {
		if err := db.Create(&IotDevice{IotCode: fmt.Sprintf("shared-%d", plant), ProductKey: "flow", PlantID: plant}).Error; err != nil {
			t.Fatal(err)
		}
	}
	code, _ := iotDo(t, r, http.MethodPut, "/api/iot/products/flow/properties/flow", `{"name":"流量","unit":"m3/h","rangeLo":0,"rangeHi":200,"sampleSec":120}`)
	if code != http.StatusForbidden {
		t.Fatalf("shared product update status = %d", code)
	}
	var prop IotProperty
	if err := db.Where("product_key = ?", "flow").Take(&prop).Error; err != nil {
		t.Fatal(err)
	}
	if prop.RangeHi != 100 || prop.SampleSec != 60 {
		t.Fatal("partial plant scope changed a shared product")
	}
}

func TestT29I6ConfigUsesAllowedTopicAndDisabledChannel(t *testing.T) {
	t.Setenv("SW_IOT_ENABLE", "false")
	dev := IotDevice{IotCode: "device-1", PlantID: 1, ProductKey: "flow"}
	topic, body, err := t29i6ConfigMessage(dev, `{"sampleSec":120,"alarmLimit":{"flow":0}}`, 4)
	if err != nil || topic != "sw/v1/P01/flow/device-1/config" {
		t.Fatalf("config topic = %q, error = %v", topic, err)
	}
	var payload struct {
		Version int
		Desired struct{ SampleSec int }
	}
	if json.Unmarshal(body, &payload) != nil || payload.Version != 4 || payload.Desired.SampleSec != 120 {
		t.Fatal("config payload must contain the committed desired version")
	}
	if err := t29i6PublishConfig(dev, "{}", 4); err == nil {
		t.Fatal("disabled channel must reject publishing without opening a connection")
	}
}

func TestT29I6CreateAndRotateSecretAuthenticatesWithKeyDir(t *testing.T) {
	keyDir := filepath.Join(t.TempDir(), "keys")
	if err := os.MkdirAll(keyDir, 0700); err != nil {
		t.Fatalf("mkdir keyDir: %v", err)
	}
	t.Setenv("SW_IOT_DEVICE_KEY_DIR", keyDir)
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")

	db, r := t29i6LedgerFixture(t)
	sec1 := strings.Repeat("1a", 32)
	sec2 := strings.Repeat("2b", 32)

	code, raw := iotDo(t, r, http.MethodPost, "/api/biz/iot/devices", fmt.Sprintf(`{"iotCode":"auth-dev-1","name":"签权设备","productKey":"flow","plantId":1,"secret":"%s"}`, sec1))
	if code != http.StatusOK {
		t.Fatalf("create device status=%d body=%s", code, string(raw))
	}
	now := time.Now()
	topic := "sw/v1/P01/flow/auth-dev-1/telemetry"
	signPayload := func(cred, nonce string) []byte {
		base := []byte(`{"flow":12.3}`)
		sig, err := iotAuthSign(cred, topic, base, now.UnixMilli(), nonce)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return []byte(fmt.Sprintf(`{"flow":12.3,"auth":{"ts":%d,"nonce":"%s","sig":"%s"}}`, now.UnixMilli(), nonce, sig))
	}
	if err := iotAuthenticate(db, topic, signPayload(sec1, "n-create-1"), now); err != nil {
		t.Fatalf("newly registered device failed authentication: %v", err)
	}

	code, raw = iotDo(t, r, http.MethodPut, "/api/biz/iot/devices/auth-dev-1", fmt.Sprintf(`{"name":"签权设备","productKey":"flow","plantId":1,"secret":"%s"}`, sec2))
	if code != http.StatusOK {
		t.Fatalf("rotate device secret status=%d body=%s", code, string(raw))
	}
	if err := iotAuthenticate(db, topic, signPayload(sec1, "n-old-2"), now); err == nil {
		t.Fatal("old device secret must be rejected after rotation")
	}
	if err := iotAuthenticate(db, topic, signPayload(sec2, "n-new-3"), now); err != nil {
		t.Fatalf("rotated device secret failed authentication: %v", err)
	}
}

func TestT29I6StagedKeyRollbackKeepsOldKeyAndLeavesNoOrphans(t *testing.T) {
	keyDir := filepath.Join(t.TempDir(), "keys")
	if err := os.MkdirAll(keyDir, 0700); err != nil {
		t.Fatalf("mkdir keyDir: %v", err)
	}
	t.Setenv("SW_IOT_DEVICE_KEY_DIR", keyDir)
	t.Setenv("SW_IOT_AUTH_MODE", "enforce")

	// 1. 先写入并提交初始密钥
	secOld := strings.Repeat("aa", 32)
	secNew := strings.Repeat("bb", 32)
	s1, v1, err := t29i3StageDeviceKey("rollback-dev-1", secOld)
	if err != nil || s1 == nil || v1 == "" {
		t.Fatalf("stage initial key failed: %v", err)
	}
	if err := s1.Commit(); err != nil {
		t.Fatalf("commit initial key failed: %v", err)
	}
	s1.Finalize()

	// 2. 模拟改密在 Commit 前 DB 失败 -> Rollback 不覆盖旧密钥文件，且清理临时/备份文件
	s2, _, err := t29i3StageDeviceKey("rollback-dev-1", secNew)
	if err != nil || s2 == nil {
		t.Fatalf("stage rotated key failed: %v", err)
	}
	s2.Rollback()
	got, err := t29i3DeviceKey("rollback-dev-1", false)
	if err != nil || got != secOld {
		t.Fatalf("pre-commit rollback corrupted existing key: got=%q err=%v", got, err)
	}
	entries, err := os.ReadDir(keyDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected exactly 1 key file after pre-commit rollback, got %d (err=%v)", len(entries), err)
	}

	// 3. 模拟改密在文件 Commit 发布后外层 DB COMMIT 失败（未 Finalize）-> Rollback 必须完整还原旧密钥文件
	s2b, _, err := t29i3StageDeviceKey("rollback-dev-1", secNew)
	if err != nil || s2b == nil {
		t.Fatalf("stage rotated key 2 failed: %v", err)
	}
	if err := s2b.Commit(); err != nil {
		t.Fatalf("commit rotated key 2 failed: %v", err)
	}
	s2b.Rollback()
	got, err = t29i3DeviceKey("rollback-dev-1", false)
	if err != nil || got != secOld {
		t.Fatalf("post-commit rollback failed to restore old key: got=%q err=%v", got, err)
	}
	entries, err = os.ReadDir(keyDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected exactly 1 key file after post-commit rollback, got %d (err=%v)", len(entries), err)
	}

	// 4. 模拟新建/批量导入在文件 Commit 后外层 DB COMMIT 失败（未 Finalize）-> Rollback 必须删除新建文件，零孤立文件
	s3, _, err := t29i3StageDeviceKey("orphan-dev-2", secNew)
	if err != nil || s3 == nil {
		t.Fatalf("stage import key failed: %v", err)
	}
	if err := s3.Commit(); err != nil {
		t.Fatalf("commit import key failed: %v", err)
	}
	s3.Rollback()
	if _, err := t29i3DeviceKey("orphan-dev-2", false); err == nil {
		t.Fatal("orphan key file must be removed on import rollback")
	}
}
