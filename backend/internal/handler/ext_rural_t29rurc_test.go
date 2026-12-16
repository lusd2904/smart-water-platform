package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestT29RurcSeedAndUnknownSamplesExcluded(t *testing.T) {
	db := ruralT25TestDB(t)
	if err := db.Model(&DrRuralSample{}).Where("1 = 1").Update("source", "seed").Error; err != nil {
		t.Fatal(err)
	}
	var unknownStation model.RuralStation
	if err := db.Where("code = ?", "NW-102").First(&unknownStation).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&DrRuralSample{}).Where("station_id = ?", unknownStation.ID).Update("source", "unknown").Error; err != nil {
		t.Fatal(err)
	}

	r := ruralT25TestRouter(db, []uint{1, 2})
	code, out := supReqJSON(t, r, http.MethodGet, "/api/rural/overview", nil)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("overview 请求失败: http=%d out=%v", code, out)
	}
	data := out["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	if data["testedCount"].(float64) != 0 || data["untestedCount"].(float64) != 4 || data["complianceDenominator"].(float64) != 0 {
		t.Fatalf("seed/unknown 样本不得计入实测分母: tested=%v untested=%v denominator=%v", data["testedCount"], data["untestedCount"], data["complianceDenominator"])
	}
	if kpi["compliantCount"] != nil || kpi["compliantRate"] != nil {
		t.Fatalf("只有 seed/unknown 样本时达标数和达标率应为 null: %v", kpi)
	}
	if data["complianceMeta"].(map[string]any)["source"] != "missing" {
		t.Fatalf("无 lab 样本的达标来源应为 missing: %v", data["complianceMeta"])
	}
	for _, raw := range data["byStd"].([]any) {
		row := raw.(map[string]any)
		if row["testedCount"].(float64) != 0 || row["passRate"] != nil || row["passMeta"].(map[string]any)["source"] != "missing" {
			t.Fatalf("seed/unknown 样本不得进入分档达标率: %v", row)
		}
	}
	_, geo := supReqJSON(t, r, http.MethodGet, "/api/rural/geo", nil)
	for _, raw := range geo["data"].([]any) {
		row := raw.(map[string]any)
		if row["tested"] != false || row["compSource"] != "missing" || row["compStatus"] != "untested" {
			t.Fatalf("非 lab 样本站点应返回未测/missing: %v", row)
		}
	}
	_, vendors := supReqJSON(t, r, http.MethodGet, "/api/rural/vendors", nil)
	for _, raw := range vendors["data"].(map[string]any)["list"].([]any) {
		row := raw.(map[string]any)
		if row["testedStations"].(float64) != 0 || row["compliant"] != nil || row["passRate"] != nil {
			t.Fatalf("seed/unknown 样本不得进入运维单位分子或分母: %v", row)
		}
	}
}

func TestT29RurcLabSamplesFollowPassAndLatestLabWins(t *testing.T) {
	db := ruralT25TestDB(t)
	var station model.RuralStation
	if err := db.Where("code = ?", "NW-101").First(&station).Error; err != nil {
		t.Fatal(err)
	}
	var earlierLab DrRuralSample
	if err := db.Where("station_id = ? AND source = ?", station.ID, "lab").First(&earlierLab).Error; err != nil {
		t.Fatal(err)
	}
	newerSeed := DrRuralSample{PlantID: station.PlantID, StationID: station.ID, SampledAt: time.Now().Add(time.Hour), Source: "seed", COD: 999, NH3: 999, TP: 999, Pass: false, Agency: "演示样本"}
	if err := db.Create(&newerSeed).Error; err != nil {
		t.Fatal(err)
	}

	latest, counts := t29rurLatestSamplesMap(db, []uint{1, 2})
	if latest[station.ID].ID != earlierLab.ID || latest[station.ID].Source != "lab" || !latest[station.ID].SampledAt.Equal(earlierLab.SampledAt) {
		t.Fatalf("较新的 seed 不得遮蔽较早 lab，实际 latest=%+v earlier=%+v", latest[station.ID], earlierLab)
	}
	if counts[station.ID] != 2 {
		t.Fatalf("样本记录数应保留 seed 与 lab 共 2 条，实际 %d", counts[station.ID])
	}

	r := ruralT25TestRouter(db, []uint{1, 2})
	_, out := supReqJSON(t, r, http.MethodGet, "/api/rural/overview", nil)
	data := out["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	if data["testedCount"].(float64) != 3 || kpi["compliantCount"].(float64) != 2 {
		t.Fatalf("只应按 3 条 lab 判定，其中 2 条合格: tested=%v compliant=%v", data["testedCount"], kpi["compliantCount"])
	}
	if math.Abs(kpi["compliantRate"].(float64)-66.7) > 0.1 {
		t.Fatalf("lab 达标率应为 66.7%%，实际 %v", kpi["compliantRate"])
	}
	_, geo := supReqJSON(t, r, http.MethodGet, "/api/rural/geo", nil)
	foundFailedLab := false
	for _, raw := range geo["data"].([]any) {
		row := raw.(map[string]any)
		if row["code"] == "NW-102" {
			foundFailedLab = true
			if row["tested"] != true || row["compSource"] != "measured" || row["compStatus"] != "fail" || row["comp"] != false {
				t.Fatalf("lab 不合格结果必须按 Pass=false 计入失败: %v", row)
			}
		}
	}
	if !foundFailedLab {
		t.Fatal("geo 缺少 NW-102 化验超标站")
	}
	_, detail := supReqJSON(t, r, http.MethodGet, "/api/rural/stations/"+uintStr(station.ID)+"/detail", nil)
	comp := detail["data"].(map[string]any)["compliance"].(map[string]any)
	if comp["tested"] != true || comp["source"] != "measured" || comp["compliant"] != true {
		t.Fatalf("单站判定应取较早 lab 合格样本: %v", comp)
	}
	shownSamples := detail["data"].(map[string]any)["samples"].([]any)
	if shownSamples[0].(map[string]any)["source"] != "seed" || shownSamples[0].(map[string]any)["isDemo"] != true {
		t.Fatalf("详情应明确标注最新演示样本来源: %v", shownSamples[0])
	}
}

func TestT29RurcBizSampleCreateMarksLabSource(t *testing.T) {
	db := ruralT25TestDB(t)
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/biz/report/rural/samples", strings.NewReader(`{"stationId":1,"cod":30,"nh3":2,"tp":0.3,"agency":"区环境监测站"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
	(&H{DB: db}).bizRuralSampleCreate(c)
	if w.Code != http.StatusOK {
		t.Fatalf("人工化验录入失败: http=%d response=%s", w.Code, w.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["data"].(map[string]any)["source"] != "lab" {
		t.Fatalf("人工化验响应 source 应为 lab: %v", response)
	}
	var saved DrRuralSample
	if err := db.Order("id desc").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Source != "lab" || !saved.Pass {
		t.Fatalf("人工化验记录应存为 lab 且按检测值合格: %+v", saved)
	}
}

func TestT29RurcSampleSourceBackfillOnlyFillsUnknownRows(t *testing.T) {
	db := ruralT25TestDB(t)
	if err := db.AutoMigrate(&SwMigration{}); err != nil {
		t.Fatal(err)
	}
	var station model.RuralStation
	if err := db.First(&station).Error; err != nil {
		t.Fatal(err)
	}
	rows := []DrRuralSample{
		{PlantID: station.PlantID, StationID: station.ID, SampledAt: time.Now(), Source: "", Agency: "empty"},
		{PlantID: station.PlantID, StationID: station.ID, SampledAt: time.Now(), Source: "lab", Agency: "lab"},
		{PlantID: station.PlantID, StationID: station.ID, SampledAt: time.Now(), Source: "seed", Agency: "seed"},
		{PlantID: station.PlantID, StationID: station.ID, SampledAt: time.Now(), Source: "unknown", Agency: "unknown"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&DrRuralSample{}).Where("id = ?", rows[3].ID).Update("source", gorm.Expr("NULL")).Error; err != nil {
		t.Fatal(err)
	}
	if err := t29rurcMigrateSampleSources(&H{DB: db}); err != nil {
		t.Fatal(err)
	}
	var migrated []DrRuralSample
	if err := db.Where("agency IN ?", []string{"empty", "lab", "seed", "unknown"}).Order("agency").Find(&migrated).Error; err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"empty": "unknown", "lab": "lab", "seed": "seed", "unknown": "unknown"}
	for _, sample := range migrated {
		if sample.Source != want[sample.Agency] {
			t.Fatalf("回填应只将空来源变为 unknown 并保留已有来源: agency=%s source=%s want=%s", sample.Agency, sample.Source, want[sample.Agency])
		}
	}
	if len(migrated) != len(want) {
		t.Fatalf("来源回填样本数错误: got=%d want=%d", len(migrated), len(want))
	}
}
