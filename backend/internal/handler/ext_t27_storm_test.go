package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t27StormEnvelope struct {
	Code int            `json:"code"`
	Msg  string         `json:"msg"`
	Data t27StormImpact `json:"data"`
}

func t27StormTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "storm.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.DrainZone{}, &model.PipeSegment{}, &model.Manhole{}, &model.PumpStation{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func t27StormRequest(h *H, plants []uint, query string) *httptest.ResponseRecorder {
	return t27StormRequestWithHeader(h, plants, query, "", 0)
}

func t27StormRequestWithHeader(h *H, plants []uint, query, header string, orgID uint) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/t27/drainage/storm-impact?"+query, nil)
	if header != "" {
		c.Request.Header.Set("X-Org-Id", header)
	}
	c.Set("sw.scope", &mw.Scope{PlantIDs: plants, Org: model.Org{Base: model.Base{ID: orgID}, Path: "/1/"}})
	h.t27StormImpact(c)
	return w
}

func TestT27StormDefaultsAndParameters(t *testing.T) {
	db := t27StormTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "厂"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	response := t27StormRequestWithHeader(h, []uint{1}, "", "1", 1)
	if response.Code != http.StatusOK {
		t.Fatalf("默认参数请求失败 %d: %s", response.Code, response.Body.String())
	}
	var envelope t27StormEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Rainfall != 55 || envelope.Data.Duration != 3 || envelope.Data.ReturnPeriod != 5 || envelope.Data.Source != t27StormSource {
		t.Fatalf("默认推演参数或 source 缺失: %+v", envelope.Data)
	}
	var raw map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	data := raw["data"].(map[string]any)
	if data["source"] != t27StormSource {
		t.Fatalf("响应 data.source 缺失: %v", data)
	}
	if _, ok := data["impact"].(map[string]any); !ok {
		t.Fatalf("审计契约要求 data.impact 为结构化对象: %v", data["impact"])
	}

	response = t27StormRequestWithHeader(h, []uint{1}, "rainMmH=80&returnPeriod=10&durationH=4", "1", 1)
	if response.Code != http.StatusOK {
		t.Fatalf("覆盖参数请求失败 %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Rainfall != 80 || envelope.Data.Duration != 4 || envelope.Data.ReturnPeriod != 10 {
		t.Fatalf("显式参数未生效: %+v", envelope.Data)
	}
	response = t27StormRequestWithHeader(h, []uint{1}, "returnPeriod=10", "1", 1)
	if response.Code != http.StatusOK {
		t.Fatalf("returnPeriod 请求失败 %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.ReturnPeriod != 10 || envelope.Data.Rainfall <= 55 || envelope.Data.Duration != 3 {
		t.Fatalf("returnPeriod 推演未生效: %+v", envelope.Data)
	}
}

func TestT27StormRainfallScenario(t *testing.T) {
	low := t27StormImpactFor([]model.PipeSegment{{ID: 1, PlantID: 1, Code: "P1", Kind: "YS", UpID: 1, DownID: 2, Diameter: 300, Length: 50, Slope: 0.5, Risk: 0}}, []model.Manhole{{ID: 1, PlantID: 1, Code: "M1", Kind: "YS"}}, nil, nil, 10, 1)
	high := t27StormImpactFor([]model.PipeSegment{{ID: 1, PlantID: 1, Code: "P1", Kind: "YS", UpID: 1, DownID: 2, Diameter: 300, Length: 50, Slope: 0.5, Risk: 0}}, []model.Manhole{{ID: 1, PlantID: 1, Code: "M1", Kind: "YS"}}, nil, nil, 50, 2)
	if low.Tier != "moderate" || high.Tier != "extreme" {
		t.Fatalf("雨级错误: low=%s high=%s", low.Tier, high.Tier)
	}
	if low.Pipes[0].FullPipe || !high.Pipes[0].FullPipe || high.FullPipeCount != 1 {
		t.Fatalf("满管风险未随雨强上升: low=%+v high=%+v", low.Pipes[0], high.Pipes[0])
	}
	if len(high.Manholes) != 1 || high.Manholes[0].ManholeID != 1 {
		t.Fatalf("高风险检查井未纳入 Top 10: %+v", high.Manholes)
	}
	if high.Pipes[0].Capacity <= 0 || high.Pipes[0].Estimated <= low.Pipes[0].Estimated {
		t.Fatalf("曼宁能力或流量估算错误: low=%+v high=%+v", low.Pipes[0], high.Pipes[0])
	}
}

func TestT27StormValidationAndPlantIsolation(t *testing.T) {
	db := t27StormTestDB(t)
	plants := []model.Plant{{Base: model.Base{ID: 1}, OrgID: 1, Name: "可见厂", Capacity: 2}, {Base: model.Base{ID: 2}, OrgID: 2, Name: "不可见厂", Capacity: 9}}
	orgs := []model.Org{{Base: model.Base{ID: 1}, Path: "/1/", Code: "ORG-1", Name: "可见组织"}, {Base: model.Base{ID: 2}, Path: "/2/", Code: "ORG-2", Name: "外部组织"}}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	pipes := []model.PipeSegment{
		{ID: 1, PlantID: 1, Code: "VISIBLE", Kind: "YS", UpID: 11, DownID: 12, Diameter: 300, Length: 500, Slope: 0.5, Risk: 70},
		{ID: 2, PlantID: 2, Code: "HIDDEN", Kind: "HL", UpID: 21, DownID: 22, Diameter: 300, Length: 500, Slope: 0.5, Risk: 90},
	}
	manholes := []model.Manhole{{ID: 11, PlantID: 1, Code: "VISIBLE-MH", Kind: "YS"}, {ID: 21, PlantID: 2, Code: "HIDDEN-MH", Kind: "HL"}}
	pumps := []model.PumpStation{{Base: model.Base{ID: 1}, PlantID: 1, Code: "PUMP-VISIBLE", Name: "可见雨泵", Kind: "rain", Capacity: 100}, {Base: model.Base{ID: 2}, PlantID: 2, Code: "PUMP-HIDDEN", Name: "不可见雨泵", Kind: "rain", Capacity: 900}}
	if err := db.Create(&pipes).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&manholes).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&pumps).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.DrainZone{{Base: model.Base{ID: 1}, PlantID: 1, Code: "ZONE-1"}, {Base: model.Base{ID: 2}, PlantID: 2, Code: "ZONE-2"}}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	got := t27StormRequestWithHeader(h, []uint{1}, "rainMmH=50&durationH=2", "1", 1)
	if got.Code != http.StatusOK {
		t.Fatalf("响应码 %d: %s", got.Code, got.Body.String())
	}
	var envelope t27StormEnvelope
	if err := json.Unmarshal(got.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 || envelope.Data.PipeCount != 1 || envelope.Data.Pipes[0].Code != "VISIBLE" {
		t.Fatalf("管段越权或响应错误: %+v", envelope)
	}
	if len(envelope.Data.Manholes) != 1 || envelope.Data.Manholes[0].Code != "VISIBLE-MH" || len(envelope.Data.Pumps) != 1 || envelope.Data.Pumps[0].Name != "可见雨泵" {
		t.Fatalf("检查井或泵站越权: %+v", envelope.Data)
	}
	if len(envelope.Data.Plants) != 1 || envelope.Data.Plants[0].PlantName != "可见厂" || envelope.Data.Plants[0].Source != t27StormSource {
		t.Fatalf("污水厂越权或来源缺失: %+v", envelope.Data.Plants)
	}
	empty := t27StormRequestWithHeader(h, nil, "rainMmH=25&durationH=1", "1", 1)
	if err := json.Unmarshal(empty.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.PipeCount != 0 || len(envelope.Data.Plants) != 0 || len(envelope.Data.Pumps) != 0 {
		t.Fatalf("空权限应返回空集: %+v", envelope.Data)
	}
	for _, query := range []struct{ value, message string }{{"rainMmH=-1&durationH=1", "rainMmH"}, {"rainMmH=NaN&durationH=1", "rainMmH"}, {"rainMmH=10&durationH=0", "durationH"}, {"rainMmH=10&durationH=73", "durationH"}, {"rainMmH=abc&durationH=1", "rainMmH"}} {
		response := t27StormRequest(h, []uint{1}, query.value)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), query.message) {
			t.Errorf("参数 %q 应拒绝，得到 %d %s", query.value, response.Code, response.Body.String())
		}
	}
	for _, query := range []string{"plantId=2", "zoneId=2", "orgId=2"} {
		response := t27StormRequestWithHeader(h, []uint{1}, query, "1", 1)
		if response.Code != http.StatusForbidden && response.Code != http.StatusNotFound {
			t.Errorf("越权参数 %q 应拒绝，得到 %d %s", query, response.Code, response.Body.String())
		}
	}
	response := t27StormRequestWithHeader(h, []uint{1}, "", "2", 1)
	if response.Code != http.StatusForbidden && response.Code != http.StatusNotFound {
		t.Errorf("跨组织请求头应拒绝，得到 %d %s", response.Code, response.Body.String())
	}
}
