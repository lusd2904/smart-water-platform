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
	if gb["hasLabData"] != false || gb["testedCount"].(float64) != 0 {
		t.Fatalf("无检测样本必须明确为待化验: %+v", gb)
	}
	for _, t29oldtKey := range []string{"pass", "fail", "allPass", "contactMin"} {
		if t29oldtValue, t29oldtOK := gb[t29oldtKey]; !t29oldtOK || t29oldtValue != nil {
			t.Fatalf("无可信检测数据时 %s 必须明确为 null: %+v", t29oldtKey, gb)
		}
	}
	if gb["total"].(float64) != 0 || gb["hasLabData"] != false || gb["testedCount"].(float64) != 0 || gb["source"] != "missing" || gb["isDemo"] != false || gb["asOf"] != nil {
		t.Fatalf("缺测化验不得回填合格结论，且来源须明确为 missing: %+v", gb)
	}
	meta := data["dataMeta"].(map[string]any)
	if meta["source"] != "missing" || meta["isDemo"] != false || meta["asOf"] != nil {
		t.Fatalf("无可信过程测点和化验来源时应明确缺测: %+v", meta)
	}
	if meta["note"] != "过程点仅认有效 MQTT；化验来源待核验" {
		t.Fatalf("化验来源说明未保留: %+v", meta)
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
	t29oldtPassData := passed["data"].(map[string]any)
	passGB := t29oldtPassData["gb5749"].(map[string]any)
	if code != http.StatusOK || passGB["allPass"] != nil || passGB["hasLabData"] != false || passGB["testedCount"].(float64) != 0 || passGB["total"].(float64) != 1 {
		t.Fatalf("来源未核验的化验台账须保留但不能作为真实检测或合格结论: status=%d gb=%+v", code, passGB)
	}
	if passGB["source"] != "missing" || passGB["isDemo"] != false {
		t.Fatalf("含来源未核验台账时结果仍须标记缺测: %+v", passGB)
	}
	t29oldtItems, t29oldtItemsOK := passGB["items"].([]any)
	if !t29oldtItemsOK || len(t29oldtItems) != 1 {
		t.Fatalf("未核验化验台账应保留在列表中: %+v", passGB["items"])
	}
	t29oldtLabRow, t29oldtLabRowOK := t29oldtItems[0].(map[string]any)
	if !t29oldtLabRowOK || t29oldtLabRow["itemCode"] != "AUDIT-OK" || t29oldtLabRow["sourceType"] != "lab" || t29oldtLabRow["value"] != float64(.2) || t29oldtLabRow["pass"] != true || t29oldtLabRow["source"] != "seed" || t29oldtLabRow["isDemo"] != true {
		t.Fatalf("台账记录应保留并明确标为 seed 演示数据: %+v", t29oldtItems[0])
	}
	t29oldtPassMeta := t29oldtPassData["dataMeta"].(map[string]any)
	if t29oldtPassMeta["source"] != "missing" || t29oldtPassMeta["isDemo"] != false || t29oldtPassMeta["asOf"] != nil {
		t.Fatalf("未核验化验台账不能使过程点来源变成实测: %+v", t29oldtPassMeta)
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
