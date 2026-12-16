package handler

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"swplatform/internal/model"
)

func TestT29RurbVendorCompliantMatchesMeasuredPasses(t *testing.T) {
	db := ruralT25TestDB(t)
	r := ruralT25TestRouter(db, []uint{1, 2})
	code, out := supReqJSON(t, r, "GET", "/api/rural/vendors", nil)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("vendors 请求失败: http=%d out=%v", code, out)
	}

	rows := out["data"].(map[string]any)["list"].([]any)
	wantVendor := drVendorOf("阳澄湖镇")
	found := false
	for _, raw := range rows {
		row := raw.(map[string]any)
		if row["vendor"] != wantVendor {
			continue
		}
		found = true
		compliant := row["compliant"].(float64)
		tested := row["testedStations"].(float64)
		if compliant != 1 || tested != 2 {
			t.Fatalf("运维单位达标分子应为 1/2，实际 compliant=%v tested=%v", compliant, tested)
		}
		if compliant > tested {
			t.Fatalf("达标数不得超过实测站数: compliant=%v tested=%v", compliant, tested)
		}
		meta := row["metricMeta"].(map[string]any)["compliant"].(map[string]any)
		if meta["source"] != "measured" || meta["isDemo"] != false || meta["asOf"] == nil {
			t.Fatalf("达标分子来源元数据错误: %v", meta)
		}
	}
	if !found {
		t.Fatalf("未找到运维单位 %q", wantVendor)
	}
}

func TestT29RurbVendorCompliantMissingForSeedOnlyData(t *testing.T) {
	db := t29rurTestDBNoSamples(t)
	if err := db.AutoMigrate(&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}); err != nil {
		t.Fatalf("IoT 测试表迁移失败: %v", err)
	}
	t29rurCreateIotLatestTable(t, db)

	var station model.RuralStation
	if err := db.Where("plant_id = ?", 1).Order("id").First(&station).Error; err != nil {
		t.Fatalf("读取测试站点失败: %v", err)
	}
	const productKey = "rural_station"
	iotCode := fmt.Sprintf("P%02d-RU-%d", station.PlantID, station.ID)
	if err := db.Create(&IotProduct{Key: productKey, Name: "农污站", Protocol: "mqtt", Category: "drainage"}).Error; err != nil {
		t.Fatalf("创建 IoT 产品失败: %v", err)
	}
	if err := db.Create(&IotDevice{IotCode: iotCode, Name: station.Name, ProductKey: productKey, PlantID: station.PlantID, TargetType: "rural", TargetID: station.ID}).Error; err != nil {
		t.Fatalf("创建 IoT 设备失败: %v", err)
	}

	now := time.Now()
	for idx, sample := range []struct {
		prop   string
		value  float64
		source string
	}{
		{prop: "cod", value: 20, source: "seed"},
		{prop: "nh3", value: 1, source: "demo_feed"},
		{prop: "tp", value: 0.2, source: "simulated"},
	} {
		if err := db.Create(&IotProperty{ProductKey: productKey, Code: sample.prop, Name: sample.prop, SampleSec: 60, Kind: "analog"}).Error; err != nil {
			t.Fatalf("创建 IoT 属性失败: %v", err)
		}
		if err := db.Create(&IotBind{ProductKey: productKey, PropCode: sample.prop, IotCode: iotCode, Target: "device", TargetID: uint(100 + idx), TargetCode: sample.prop}).Error; err != nil {
			t.Fatalf("创建 IoT 绑定失败: %v", err)
		}
		if err := db.Exec("INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", idx+1, station.PlantID, iotCode+":"+sample.prop, sample.value, 0, now, now, sample.source).Error; err != nil {
			t.Fatalf("插入测试最新值失败: %v", err)
		}
	}

	r := ruralT25TestRouter(db, []uint{1})
	code, out := supReqJSON(t, r, "GET", "/api/rural/vendors", nil)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("vendors 请求失败: http=%d out=%v", code, out)
	}
	rows := out["data"].(map[string]any)["list"].([]any)
	wantVendor := drVendorOf(station.Town)
	for _, raw := range rows {
		row := raw.(map[string]any)
		if row["vendor"] != wantVendor {
			continue
		}
		if row["compliant"] != nil || row["testedStations"].(float64) != 0 || row["untestedCount"].(float64) < 1 {
			t.Fatalf("演示或种子 IoT 值不得进入分子或实测分母: %v", row)
		}
		meta := row["metricMeta"].(map[string]any)["compliant"].(map[string]any)
		if meta["source"] != "missing" || meta["isDemo"] != false || meta["asOf"] != nil {
			t.Fatalf("无实测达标分子应标记 missing: %v", meta)
		}
		return
	}
	t.Fatalf("未找到运维单位 %q", wantVendor)
}
