package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func iotBindScopeDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := iotAPITestDB(t)
	if err := db.AutoMigrate(&model.MonitorPoint{}, &model.Device{}, &model.MetricDef{}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY, point_id INTEGER, ts DATETIME, value REAL, q INTEGER)`,
		`CREATE TABLE device_readings (id INTEGER PRIMARY KEY, device_id INTEGER, code TEXT, ts DATETIME, value REAL, q INTEGER)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for _, d := range []IotDevice{
		{IotCode: "SRC-A", ProductKey: "meter", PlantID: 1},
		{IotCode: "SRC-B", ProductKey: "meter", PlantID: 2},
	} {
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []model.MonitorPoint{
		{Base: model.Base{ID: 11}, PlantID: 1, Code: "MP-A"},
		{Base: model.Base{ID: 12}, PlantID: 2, Code: "MP-B"},
	} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []model.Device{
		{Base: model.Base{ID: 21}, PlantID: 1, Code: "PUMP-A"},
		{Base: model.Base{ID: 22}, PlantID: 2, Code: "PUMP-B"},
	} {
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.MetricDef{Code: "inflow", Name: "进水流量"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO monitor_readings(point_id,ts,value,q) VALUES (11,?,?,0),(12,?,?,0)`, now, 101, now.Add(time.Minute), 202).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO device_readings(device_id,code,ts,value,q) VALUES (21,'current',?,?,0),(22,'current',?,?,0)`, now, 303, now.Add(time.Minute), 404).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func iotScopeBody(code, target string, id int, targetCode string) string {
	return fmt.Sprintf(`{"iotCode":%q,"propCode":"flow","target":%q,"targetId":%d,"targetCode":%q,"agg":"last"}`, code, target, id, targetCode)
}

func TestIotBindScopeCreateRejectsCrossPlantAndMissingTargets(t *testing.T) {
	db := iotBindScopeDB(t)
	r := iotAPIRouter(db, "admin", "plant", []uint{1})
	cases := []struct {
		name, body string
	}{
		{"cross-plant monitor", iotScopeBody("SRC-A", "monitor", 12, "MP-B")},
		{"missing monitor", iotScopeBody("SRC-A", "monitor", 99, "MP-X")},
		{"cross-plant device", iotScopeBody("SRC-A", "device", 22, "current")},
		{"missing device", iotScopeBody("SRC-A", "device", 99, "current")},
		{"cross-plant metric", iotScopeBody("SRC-A", "metric", 2, "inflow")},
		{"missing metric code", iotScopeBody("SRC-A", "metric", 1, "no_such_metric")},
		{"zero metric plant", iotScopeBody("SRC-A", "metric", 0, "inflow")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := iotDo(t, r, http.MethodPost, "/api/iot/binds", tc.body)
			if status != http.StatusBadRequest || strings.Contains(strings.ToLower(string(raw)), "sql") || strings.Contains(string(raw), "/src/") {
				t.Fatalf("expected safe target rejection, got %d %s", status, raw)
			}
		})
	}
	var count int64
	db.Model(&IotBind{}).Count(&count)
	if count != 0 {
		t.Fatalf("rejected targets were persisted: %d", count)
	}
}

func TestIotBindScopeUpdateAndCreateAcceptSamePlantTargets(t *testing.T) {
	db := iotBindScopeDB(t)
	admin := iotAPIRouter(db, "admin", "plant", []uint{1})
	valid := []struct {
		target string
		id     int
		code   string
	}{
		{"monitor", 11, "MP-A"}, {"device", 21, "current"}, {"metric", 1, "inflow"},
	}
	for i, tc := range valid {
		status, raw := iotDo(t, admin, http.MethodPost, "/api/iot/binds", iotScopeBody("SRC-A", tc.target, tc.id, tc.code))
		if status != http.StatusOK {
			t.Fatalf("same-plant %s create rejected: %d %s", tc.target, status, raw)
		}
		var row IotBind
		if err := db.Where("iot_code = ? AND target = ?", "SRC-A", tc.target).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		update := iotScopeBody("SRC-A", tc.target, tc.id, tc.code)
		if i == 0 {
			update = iotScopeBody("SRC-A", "monitor", 12, "MP-B")
			status, raw = iotDo(t, admin, http.MethodPut, fmt.Sprintf("/api/iot/binds/%d", row.ID), update)
			if status != http.StatusBadRequest {
				t.Fatalf("cross-plant update accepted: %d %s", status, raw)
			}
		}
		status, raw = iotDo(t, admin, http.MethodPut, fmt.Sprintf("/api/iot/binds/%d", row.ID), iotScopeBody("SRC-A", tc.target, tc.id, tc.code))
		if status != http.StatusOK {
			t.Fatalf("same-plant %s update rejected: %d %s", tc.target, status, raw)
		}
	}
}

func TestIotBindScopeRecentReadingsExcludeCrossPlantDirtyBinds(t *testing.T) {
	db := iotBindScopeDB(t)
	for _, b := range []IotBind{
		{IotCode: "SRC-A", ProductKey: "meter", PropCode: "monitor-good", Target: "monitor", TargetID: 11, TargetCode: "MP-A", Agg: "last"},
		{IotCode: "SRC-A", ProductKey: "meter", PropCode: "monitor-dirty", Target: "monitor", TargetID: 12, TargetCode: "MP-B", Agg: "last"},
		{IotCode: "SRC-A", ProductKey: "meter", PropCode: "device-good", Target: "device", TargetID: 21, TargetCode: "current", Agg: "last"},
		{IotCode: "SRC-A", ProductKey: "meter", PropCode: "device-dirty", Target: "device", TargetID: 22, TargetCode: "current", Agg: "last"},
	} {
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := iotAPIRouter(db, "admin", "plant", []uint{1})
	status, raw := iotDo(t, r, http.MethodGet, "/api/iot/devices/SRC-A?n=20", "")
	if status != http.StatusOK {
		t.Fatalf("device detail failed: %d %s", status, raw)
	}
	var body struct {
		Data struct {
			Readings []iotReadingRow `json:"readings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	props := map[string]bool{}
	values := map[float64]bool{}
	for _, reading := range body.Data.Readings {
		props[reading.Prop] = true
		values[reading.Value] = true
	}
	for _, leaked := range []string{"monitor-dirty", "device-dirty"} {
		if props[leaked] {
			t.Fatalf("cross-plant reading leaked (%s): %s", leaked, raw)
		}
	}
	for _, expected := range []string{"monitor-good", "device-good"} {
		if !props[expected] {
			t.Fatalf("same-plant reading missing (%s): %s", expected, raw)
		}
	}
	if values[202] || values[404] || !values[101] || !values[303] {
		t.Fatalf("reading values cross plant boundary: %+v", body.Data.Readings)
	}
}
