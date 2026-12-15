package handler

import (
	"net/http"
	"testing"
	"time"
)

func TestSupplyAudit1GB5749LabStateAndScope(t *testing.T) {
	db := supT25TestDB(t)
	if err := db.Where("plant_id = ?", 1).Delete(&SupPlantLabItem{}).Error; err != nil {
		t.Fatal(err)
	}
	r := supT25TestRouter(db, []uint{1})
	code, empty := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/plants/1/process", nil)
	if code != http.StatusOK || empty["code"].(float64) != 0 {
		t.Fatalf("无化验记录查询失败: status=%d body=%v", code, empty)
	}
	data := empty["data"].(map[string]any)
	gb := data["gb5749"].(map[string]any)
	if gb["allPass"] != false || gb["hasLabData"] != false || gb["testedCount"].(float64) != 0 {
		t.Fatalf("无检测样本必须明确为待化验: %+v", gb)
	}
	meta := data["dataMeta"].(map[string]any)
	if meta["source"] != "ext_seed" || meta["demo"] != true || meta["caliber"] != "演示口径/非考核" {
		t.Fatalf("化验接口来源标识缺失: %+v", meta)
	}

	var plant SupPlant
	if err := db.Where("plant_id = ?", 1).First(&plant).Error; err != nil {
		t.Fatal(err)
	}
	lab := SupPlantLabItem{SupOrgRef: plant.SupOrgRef, SupPlantID: plant.ID, ItemCode: "AUDIT-OK", ItemName: "审计合格样本", SourceType: "lab", Value: .2, Unit: "mg/L", Pass: true, SampledAt: time.Now()}
	if err := db.Create(&lab).Error; err != nil {
		t.Fatal(err)
	}
	code, passed := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/plants/1/process", nil)
	passGB := passed["data"].(map[string]any)["gb5749"].(map[string]any)
	if code != http.StatusOK || passGB["allPass"] != true || passGB["hasLabData"] != true || passGB["testedCount"].(float64) != 1 {
		t.Fatalf("存在真实合格样本时应通过: status=%d gb=%+v", code, passGB)
	}

	var other SupPlant
	if err := db.Where("plant_id = ?", 2).First(&other).Error; err != nil {
		t.Fatal(err)
	}
	code, denied := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/plants/"+uintStr(other.ID)+"/process", nil)
	if code != http.StatusNotFound || denied["code"].(float64) == 0 {
		t.Fatalf("PlantIDs 范围外水厂不应返回数据: status=%d body=%v", code, denied)
	}
}

func TestSupplyNetworkQueryScopeFilter(t *testing.T) {
	db := supT25TestDB(t)
	r := supT25TestRouter(db, []uint{1, 2})
	code, allBody := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/network", nil)
	if code != http.StatusOK {
		t.Fatalf("status=%d body=%v", code, allBody)
	}
	code, oneBody := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/network?plantId=1", nil)
	if code != http.StatusOK {
		t.Fatalf("plantId=1 status=%d body=%v", code, oneBody)
	}
	allPipes := allBody["data"].(map[string]any)["pipes"].([]any)
	onePipes := oneBody["data"].(map[string]any)["pipes"].([]any)
	if len(allPipes) <= len(onePipes) || len(onePipes) == 0 {
		t.Fatalf("expected plantId=1 to filter pipes: all=%d one=%d", len(allPipes), len(onePipes))
	}
	code, denied := supReqJSON(t, r, http.MethodGet, "/api/supply/t25/network?plantId=99", nil)
	if code != http.StatusForbidden || denied["code"] == float64(0) {
		t.Fatalf("expected 403 for foreign plantId, got %d body=%v", code, denied)
	}
}
