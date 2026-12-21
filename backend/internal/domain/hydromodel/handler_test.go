package hydromodel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var testDBSeq atomic.Uint64

type testPlant struct {
	ID uint `gorm:"primaryKey"`
}

func (testPlant) TableName() string { return "plants" }
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := fmt.Sprintf("hydromodel-%s-%d", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func testRouter(db *gorm.DB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("hydromodel.plant_ids", []uint{1, 2}); c.Next() })
	h := &Handler{DB: db}
	h.RegisterHydro(r.Group("/hydro"))
	h.RegisterRural(r.Group("/rural"))
	return r
}
func request(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func createID(t *testing.T, r http.Handler, path string, body any) uint {
	t.Helper()
	w := request(r, http.MethodPost, path, body)
	if w.Code != http.StatusOK {
		t.Fatalf("POST %s status=%d body=%s", path, w.Code, w.Body.String())
	}
	var out struct {
		Data struct {
			ID uint `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.ID
}
func expectCode(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status=%d want=%d body=%s", w.Code, code, w.Body.String())
	}
}
func TestHTTPWorkflowGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	low := createID(t, r, "/hydro/three-line-runs", ThreeLineRun{PlantID: 1, Name: "低覆盖预报", RadarCoverage: .3, RainGaugeOnline: .4, HydroQC: .5, Threshold: .8, RainMM: 30, RunoffCoefficient: .5})
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/three-line-runs/%d/publish", low), nil), http.StatusBadRequest)
	good := createID(t, r, "/hydro/three-line-runs", ThreeLineRun{PlantID: 1, Name: "达标预报", RadarCoverage: .9, RainGaugeOnline: .9, HydroQC: .9, Threshold: .8, RainMM: 30, RunoffCoefficient: .5})
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/three-line-runs/%d/publish", good), nil), http.StatusOK)
	xaj := createID(t, r, "/hydro/xaj-scenarios", XAJScenario{PlantID: 1, Name: "溃坝场景", AreaKM2: 8, InitialRainMM: 80, EvapMM: 3, StorageMM: 10, RunoffCoefficient: .6})
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/xaj-scenarios/%d/evacuation-basis", xaj), nil), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/xaj-scenarios/%d/review", xaj), map[string]any{"reviewer": "专家甲"}), http.StatusOK)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/xaj-scenarios/%d/evacuation-basis", xaj), nil), http.StatusOK)
	from := createID(t, r, "/hydro/water-quotas", WaterQuota{PlantID: 1, Name: "转让户", QuotaM3: 100, BalanceM3: 50})
	to := createID(t, r, "/hydro/water-quotas", WaterQuota{PlantID: 1, Name: "受让户", QuotaM3: 100, BalanceM3: 5})
	expectCode(t, request(r, http.MethodPost, "/hydro/tax-assessments", map[string]any{"quotaId": from, "taxRate": .1}), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/water-quotas/%d/meter", from), map[string]any{"meterM3": 20, "meterValid": true}), http.StatusOK)
	expectCode(t, request(r, http.MethodPost, "/hydro/tax-assessments", map[string]any{"quotaId": from, "taxRate": .1}), http.StatusOK)
	trade := createID(t, r, "/hydro/water-trades", WaterTrade{PlantID: 1, FromQuotaID: from, ToQuotaID: to, VolumeM3: 20})
	expectCode(t, request(r, http.MethodGet, "/hydro/water-trades", nil), http.StatusOK)
	expectCode(t, request(r, http.MethodGet, "/hydro/water-trades?plantId=9", nil), http.StatusForbidden)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/water-trades/%d/approve", trade), nil), http.StatusOK)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/water-trades/%d/approve", trade), nil), http.StatusBadRequest)
	var q1, q2 WaterQuota
	if err := db.First(&q1, from).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&q2, to).Error; err != nil {
		t.Fatal(err)
	}
	if q1.BalanceM3 != 30 || q2.BalanceM3 != 25 {
		t.Fatalf("交易余额未原子更新: %v %v", q1.BalanceM3, q2.BalanceM3)
	}
	poor := createID(t, r, "/hydro/water-trades", WaterTrade{PlantID: 1, FromQuotaID: from, ToQuotaID: to, VolumeM3: 80})
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/water-trades/%d/approve", poor), nil), http.StatusBadRequest)
	if err := db.First(&q2, to).Error; err != nil || q2.BalanceM3 != 25 {
		t.Fatalf("余额不足后受让方余额改变: quota=%+v err=%v", q2, err)
	}
	hazard := createID(t, r, "/hydro/termite-hazards", TermiteHazard{PlantID: 1, DamSection: "主坝0+100", RiskLevel: "high", Owner: "巡查员"})
	closeHazard := fmt.Sprintf("/hydro/termite-hazards/%d/close", hazard)
	expectCode(t, request(r, http.MethodPost, closeHazard, nil), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/termite-hazards/%d/dispatch", hazard), nil), http.StatusOK)
	expectCode(t, request(r, http.MethodPost, closeHazard, nil), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/termite-hazards/%d/recheck", hazard), nil), http.StatusOK)
	expectCode(t, request(r, http.MethodPost, closeHazard, nil), http.StatusOK)
	area := createID(t, r, "/rural/service-areas", RuralServiceArea{PlantID: 1, County: "青溪县", Name: "青溪供水区"})
	outage := createID(t, r, "/rural/outage-cases", RuralOutageCase{PlantID: 1, AreaID: area})
	closeOutage := fmt.Sprintf("/rural/outage-cases/%d/close", outage)
	expectCode(t, request(r, http.MethodPost, closeOutage, map[string]any{"waterQualityOk": true}), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, closeOutage, map[string]any{"restoredAt": time.Now(), "waterQualityOk": false}), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, closeOutage, map[string]any{"restoredAt": time.Now(), "waterQualityOk": true}), http.StatusOK)
	reuse := createID(t, r, "/rural/reuse-batches", ReuseBatch{PlantID: 1, Name: "农田回用批次"})
	closeReuse := fmt.Sprintf("/rural/reuse-batches/%d/close", reuse)
	expectCode(t, request(r, http.MethodPost, closeReuse, map[string]any{"effluentTest": "检测合格", "useLimitOk": true}), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, closeReuse, map[string]any{"receiverSigned": true}), http.StatusBadRequest)
	expectCode(t, request(r, http.MethodPost, closeReuse, map[string]any{"effluentTest": "COD合格", "useLimitOk": true, "receiverSigned": true}), http.StatusOK)
}

func TestXAJCreationCannotForgeReviewOrEvacuationBasis(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	w := request(r, http.MethodPost, "/hydro/xaj-scenarios", map[string]any{"plantId": 1, "name": "未审核场景", "areaKm2": 8, "initialRainMm": 30, "evapMm": 2, "storageMm": 5, "runoffCoefficient": .5, "reviewed": true, "reviewedBy": "伪造人员", "evacuationBasis": true})
	expectCode(t, w, http.StatusOK)
	var out struct {
		Data XAJScenario `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.Reviewed || out.Data.ReviewedBy != "" || out.Data.EvacuationBasis {
		t.Fatalf("创建接口保留伪造状态：%+v", out.Data)
	}
	expectCode(t, request(r, http.MethodPost, fmt.Sprintf("/hydro/xaj-scenarios/%d/evacuation-basis", out.Data.ID), nil), http.StatusBadRequest)
}
func TestPolishDemoDataRealPlantGuardAndPerTableIdempotency(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&testPlant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&ThreeLineRun{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("无厂站时写入演示数据: n=%d err=%v", n, err)
	}
	if err := db.Create(&[]testPlant{{ID: 11}, {ID: 12}, {ID: 13}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ThreeLineRun{PlantID: 11, Name: "已有业务数据"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		model any
		name  string
	}{{&ThreeLineRun{}, "三道防线"}, {&XAJScenario{}, "新安江场景"}, {&WaterQuota{}, "水资源额度"}, {&WaterTaxAssessment{}, "水资源税"}, {&WaterTrade{}, "水权交易"}, {&TermiteHazard{}, "白蚁巡查"}, {&RuralServiceArea{}, "供水服务区"}, {&RuralOutageCase{}, "停水事件"}, {&ReuseBatch{}, "回用批次"}}
	for _, check := range checks {
		if err := db.Model(check.model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		min := int64(3)
		if check.name == "三道防线" {
			min = 1
		}
		if n < min {
			t.Errorf("%s rows=%d want >=%d", check.name, n, min)
		}
	}
	var before [9]int64
	for i, check := range checks {
		if err := db.Model(check.model).Count(&before[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, check := range checks {
		if err := db.Model(check.model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != before[i] {
			t.Errorf("%s seed not idempotent: before=%d after=%d", check.name, before[i], n)
		}
	}
}
