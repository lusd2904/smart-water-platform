package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func t27TestHandler(t *testing.T) (*H, *mw.Scope) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&HydReservoir{}, &SupSource{}, &SupPlant{}, &SupDma{}, &model.PumpStation{}, &model.Outfall{}, &model.PipeSegment{}, &HydLevee{}, &model.Plant{}, &model.Org{}, &model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	path := "/1/"
	rows := []any{
		&HydReservoir{Base: model.Base{ID: 1}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: path}, Name: "库一"},
		&SupSource{Base: model.Base{ID: 2}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: path}, Name: "水源一"},
		&SupPlant{Base: model.Base{ID: 3}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: path}, Name: "水厂一", SourceID: 2, SourceName: "水源一", PumpsOn: 2},
		&SupDma{Base: model.Base{ID: 4}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: path}, Name: "DMA 一", SupPlant: 3},
		&model.PumpStation{Base: model.Base{ID: 5}, PlantID: 1, Name: "泵站一", Kind: "rain", Status: "normal"},
		&model.Outfall{Base: model.Base{ID: 9}, PlantID: 1, Code: "排口一", Status: "normal"},
		&model.PipeSegment{ID: 10, PlantID: 1, Code: "管段一", Length: 120},
		&HydLevee{Base: model.Base{ID: 6}, SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/2/"}, Name: "越权堤段"},
		&model.Alarm{Base: model.Base{ID: 7}, PlantID: 1, OrgPath: path, Status: "open"},
		&model.WorkOrder{Base: model.Base{ID: 8}, PlantID: 1, OrgPath: path, Status: "pending"},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &H{DB: db}, &mw.Scope{PlantIDs: []uint{1}, RootPath: path, Org: model.Org{Path: path}}
}

func t27ChainRequest(h *H, sc *mw.Scope, handler gin.HandlerFunc, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest("GET", "/api/t27/chain"+query, nil)
	c.Set("sw.scope", sc)
	handler(c)
	return r
}

func TestT27ChainTopologyAndTraceScope(t *testing.T) {
	h, sc := t27TestHandler(t)
	r := t27ChainRequest(h, sc, h.t27ChainTopology, "/topology")
	if r.Code != 200 {
		t.Fatalf("topology status %d: %s", r.Code, r.Body.String())
	}
	var topWrap struct {
		Data struct {
			Physical  []map[string]any `json:"physicalStages"`
			Ops       []any            `json:"opsLoop"`
			Scenarios []any            `json:"scenarios"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &topWrap); err != nil {
		t.Fatal(err)
	}
	top := topWrap.Data
	if len(top.Physical) != 6 || len(top.Ops) != 6 || len(top.Scenarios) != 3 {
		t.Fatalf("graph sizes physical=%d ops=%d scenarios=%d", len(top.Physical), len(top.Ops), len(top.Scenarios))
	}
	if top.Physical[4]["count"] != float64(3) {
		t.Fatalf("排水管网/泵站聚合数错误: %#v", top.Physical[4])
	}
	for _, s := range top.Physical {
		if _, ok := s["sampleEntityId"]; !ok {
			t.Fatalf("stage missing sample entity: %#v", s)
		}
	}
	r = t27ChainRequest(h, sc, h.t27ChainTrace, "/trace?entityType=sup_plant&entityId=3")
	var traceWrap struct {
		Data struct {
			Entity map[string]any   `json:"entity"`
			Up     []map[string]any `json:"upstream"`
			Down   []map[string]any `json:"downstream"`
		} `json:"data"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &traceWrap) != nil {
		t.Fatalf("trace status %d: %s", r.Code, r.Body.String())
	}
	trace := traceWrap.Data
	if len(trace.Up) != 1 || trace.Up[0]["entityType"] != "source" || len(trace.Down) != 1 || trace.Down[0]["entityType"] != "dma" {
		t.Fatalf("unexpected trace %#v", trace)
	}
	r = t27ChainRequest(h, sc, h.t27ChainTrace, "/trace?entityType=levee&entityId=6")
	if r.Code != 404 {
		t.Fatalf("out-of-scope trace status %d: %s", r.Code, r.Body.String())
	}
	orgLimited := *sc
	orgLimited.PlantIDs = []uint{1, 2}
	r = t27ChainRequest(h, &orgLimited, h.t27ChainTrace, "/trace?entityType=levee&entityId=6")
	if r.Code != 404 {
		t.Fatalf("outside organization trace status %d: %s", r.Code, r.Body.String())
	}
}
