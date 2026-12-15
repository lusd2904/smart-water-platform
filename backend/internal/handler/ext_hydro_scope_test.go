package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func hydScopeTestDB(t *testing.T) (*gorm.DB, []uint, []HydStation, []HydFloodResponse) {
	t.Helper()
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &HydStation{}, &HydLevee{}, &HydHazard{}, &HydFloodResponse{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Code: "G", Name: "集团", Type: "group", Path: "/1/"},
		{Code: "R1", Name: "甲区", Type: "region", Path: "/1/2/"},
		{Code: "P1", Name: "甲厂", Type: "plant", Path: "/1/2/5/"},
		{Code: "P2", Name: "乙厂", Type: "plant", Path: "/1/2/6/"},
		{Code: "R2", Name: "丙区", Type: "region", Path: "/1/3/"},
		{Code: "P3", Name: "丙厂", Type: "plant", Path: "/1/3/8/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{{OrgID: orgs[2].ID, Name: "甲厂"}, {OrgID: orgs[3].ID, Name: "乙厂"}, {OrgID: orgs[5].ID, Name: "丙厂"}}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	stations := []HydStation{
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: orgs[2].Path}, Code: "ST-OK", Name: "授权站", Kind: "雨量站", Factor: 1},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: orgs[2].Path}, Code: "ST-ID", Name: "厂站不符", Kind: "雨量站", Factor: 1},
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: orgs[5].Path}, Code: "ST-PATH", Name: "路径不符", Kind: "雨量站", Factor: 1},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: orgs[3].Path}, Code: "ST-OTHER", Name: "未授权站", Kind: "雨量站", Factor: 1},
	}
	if err := db.Create(&stations).Error; err != nil {
		t.Fatal(err)
	}
	responses := []HydFloodResponse{
		{SupOrgRef: SupOrgRef{OrgPath: orgs[0].Path}, Code: "FX-G", OrgName: "集团", Status: "active", Level: 4},
		{SupOrgRef: SupOrgRef{OrgPath: orgs[1].Path}, Code: "FX-R1", OrgName: "甲区", Status: "active", Level: 4},
		{SupOrgRef: SupOrgRef{OrgPath: orgs[2].Path}, Code: "FX-P1", OrgName: "甲厂", Status: "active", Level: 4},
		{SupOrgRef: SupOrgRef{OrgPath: orgs[3].Path}, Code: "FX-P2", OrgName: "乙厂", Status: "active", Level: 4},
		{SupOrgRef: SupOrgRef{OrgPath: orgs[4].Path}, Code: "FX-R2", OrgName: "丙区", Status: "active", Level: 4},
	}
	if err := db.Create(&responses).Error; err != nil {
		t.Fatal(err)
	}
	return db, []uint{plants[0].ID, plants[1].ID, plants[2].ID}, stations, responses
}

func hydScopeTestRouter(db *gorm.DB, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/",
			Org: model.Org{Name: "甲区", Type: "region", Path: "/1/2/"}, PlantIDs: plants,
		})
		c.Next()
	})
	h := &H{DB: db}
	r.GET("/rain/overview", h.hydRainOverview)
	r.GET("/rain/stations/:id/series", h.hydStationSeries)
	r.GET("/flood/responses", func(c *gin.Context) { resp.OK(c, h.hydFloodView(c)) })
	r.GET("/flood/write-scope", func(c *gin.Context) { resp.OK(c, gin.H{"allowed": hydFloodCanWrite(db, c, c.Query("path"))}) })
	r.PATCH("/levee/hazards/:id", h.hydHazardUpdate)
	return r
}

func hydScopeTestRequest(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &payload)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s 非 JSON: %v (%s)", path, err, w.Body.String())
	}
	return w.Code, out
}

func TestHydCorePlantScope(t *testing.T) {
	db, plants, stations, responses := hydScopeTestDB(t)
	onlyFirst := hydScopeTestRouter(db, plants[:1])
	status, out := hydScopeTestRequest(t, onlyFirst, http.MethodGet, "/rain/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("overview HTTP %d: %v", status, out)
	}
	data := out["data"].(map[string]any)
	rows := data["stations"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["name"] != "授权站" {
		t.Fatalf("PlantID 与组织路径须同时匹配，结果=%v", rows)
	}
	status, out = hydScopeTestRequest(t, onlyFirst, http.MethodGet, "/rain/stations/"+strconv.FormatUint(uint64(stations[3].ID), 10)+"/series", nil)
	if status != http.StatusNotFound {
		t.Fatalf("未授权测站应返回 404，HTTP %d: %v", status, out)
	}

	status, out = hydScopeTestRequest(t, onlyFirst, http.MethodGet, "/flood/responses", nil)
	if status != http.StatusOK {
		t.Fatalf("responses HTTP %d: %v", status, out)
	}
	visible := out["data"].([]any)
	if len(visible) != 3 {
		t.Fatalf("授权厂站应能看到覆盖它的集团、区域和厂站响应，得到 %d 项", len(visible))
	}
	for _, row := range visible {
		code := row.(map[string]any)["code"]
		if code == responses[3].Code || code == responses[4].Code {
			t.Fatalf("响应越过 PlantIDs: %v", row)
		}
	}
	status, out = hydScopeTestRequest(t, onlyFirst, http.MethodGet, "/flood/write-scope?path=%2F1%2F2%2F", nil)
	if status != http.StatusOK || out["data"].(map[string]any)["allowed"] != false {
		t.Fatalf("部分厂站权限不能写入区域级响应: HTTP %d: %v", status, out)
	}
	fullRegion := hydScopeTestRouter(db, plants[:2])
	status, out = hydScopeTestRequest(t, fullRegion, http.MethodGet, "/flood/write-scope?path=%2F1%2F2%2F", nil)
	if status != http.StatusOK || out["data"].(map[string]any)["allowed"] != true {
		t.Fatalf("覆盖区域内全部厂站时应可写本区域响应: HTTP %d: %v", status, out)
	}

	none := hydScopeTestRouter(db, nil)
	status, out = hydScopeTestRequest(t, none, http.MethodGet, "/rain/overview", nil)
	if status != http.StatusOK || len(out["data"].(map[string]any)["stations"].([]any)) != 0 {
		t.Fatalf("空 PlantIDs 必须返回空列表，HTTP %d: %v", status, out)
	}
	status, out = hydScopeTestRequest(t, none, http.MethodGet, "/rain/stations/"+strconv.FormatUint(uint64(stations[0].ID), 10)+"/series", nil)
	if status != http.StatusNotFound {
		t.Fatalf("空 PlantIDs 详情应返回 404，HTTP %d: %v", status, out)
	}
	status, out = hydScopeTestRequest(t, none, http.MethodGet, "/flood/responses", nil)
	if status != http.StatusOK || len(out["data"].([]any)) != 0 {
		t.Fatalf("空 PlantIDs 应看不到应急响应，HTTP %d: %v", status, out)
	}
}

func TestHydCoreUnauthorizedHazardWrite(t *testing.T) {
	db, plants, _, _ := hydScopeTestDB(t)
	levy := HydLevee{SupOrgRef: SupOrgRef{PlantID: plants[1], OrgPath: "/1/2/6/"}, Code: "LV-OTHER", Name: "乙堤"}
	if err := db.Create(&levy).Error; err != nil {
		t.Fatal(err)
	}
	hazard := HydHazard{SupOrgRef: levy.SupOrgRef, Code: "HZ-OTHER", LeveeID: levy.ID, LeveeName: levy.Name, Kind: "渗水", Status: "reported"}
	if err := db.Create(&hazard).Error; err != nil {
		t.Fatal(err)
	}
	r := hydScopeTestRouter(db, plants[:1])
	status, out := hydScopeTestRequest(t, r, http.MethodPatch, "/levee/hazards/"+strconv.FormatUint(uint64(hazard.ID), 10), map[string]string{"status": "handling"})
	if status != http.StatusNotFound {
		t.Fatalf("越权险情写入应返回 404，HTTP %d: %v", status, out)
	}
	var got HydHazard
	if err := db.First(&got, hazard.ID).Error; err != nil || got.Status != "reported" {
		t.Fatalf("越权写入改变了险情状态: %+v err=%v", got, err)
	}
}
