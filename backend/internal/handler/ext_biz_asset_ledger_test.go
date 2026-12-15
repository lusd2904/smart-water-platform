package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t29b3TestEnv struct {
	h  *H
	db *gorm.DB
	r  *gin.Engine
	sc *mw.Scope
}

func t29b3SetupTestEnv(t *testing.T, withSeed bool) *t29b3TestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "t29b3.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	models := []any{
		&model.Org{}, &model.Plant{}, &model.ProcessUnit{}, &model.Device{}, &model.MaintRecord{},
		&model.DrainZone{}, &model.Manhole{}, &model.PipeSegment{}, &model.PumpStation{}, &model.Outfall{},
		&model.User{}, &model.Role{}, &BizRolePerm{}, &BizAuditLog{}, &BizMessage{},
		&EqSparePart{}, &EqSpareTxn{}, &BizMaterial{}, &BizPurchaseReq{}, &BizPurchaseItem{},
		&T29B3AssetBinding{},
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	env := &t29b3TestEnv{
		h:  h,
		db: db,
		sc: &mw.Scope{
			UserID:   1,
			Role:     "plant_mgr",
			RootPath: "/1/2/",
			Org:      model.Org{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "R-1", Name: "一区", Type: "region"},
			PlantIDs: []uint{1},
		},
	}

	if withSeed {
		db.Create(&model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G-1", Name: "集团", Type: "group"})
		db.Create(&env.sc.Org)
		db.Create(&model.Org{Base: model.Base{ID: 3}, ParentID: 2, Path: "/1/2/3/", Code: "P-1", Name: "金湖水质净化厂", Type: "plant", Lng: 120.73, Lat: 31.32})
		db.Create(&model.Org{Base: model.Base{ID: 4}, ParentID: 1, Path: "/1/9/4/", Code: "P-2", Name: "他区水厂", Type: "plant", Lng: 120.5, Lat: 31.2})
		db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长"})
		db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "operator", Name: "运行班组"})
		db.Create(&model.User{Base: model.Base{ID: 1}, Username: "jinhu", Name: "金湖厂长", RoleID: 1, OrgID: 3})
		db.Create(&model.User{Base: model.Base{ID: 2}, Username: "op1", Name: "班组长", RoleID: 2, OrgID: 3})
		db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 3, Name: "金湖水质净化厂", ShortName: "金湖厂", Capacity: 20, Process: "AAO_DEEP", Status: "running"})
		db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 4, Name: "他区净水厂", ShortName: "他区厂", Capacity: 10, Process: "MBR", Status: "running"})
		db.Create(&model.ProcessUnit{Base: model.Base{ID: 1}, PlantID: 1, Code: "U01", Name: "AAO生物池", Stage: "生物处理", ModelRef: "unit_aao", Sort: 1})
		db.Create(&model.Device{Base: model.Base{ID: 1}, PlantID: 1, UnitID: 1, StationType: "plant", Code: "D-101", Name: "1#鼓风机", Category: "鼓风机", Status: "running", Critical: true, Health: 92, RunHours: 1200})
		db.Create(&model.Device{Base: model.Base{ID: 2}, PlantID: 1, UnitID: 1, StationType: "plant", Code: "D-102", Name: "2#提升泵", Category: "水泵", Status: "fault", Critical: true, Health: 45, RunHours: 800})
		db.Create(&model.Device{Base: model.Base{ID: 3}, PlantID: 2, UnitID: 0, StationType: "plant", Code: "D-201", Name: "越权设备", Category: "水泵", Status: "running", Health: 90})
		db.Create(&model.MaintRecord{DeviceID: 2, PlantID: 1, Kind: "维修", Content: "更换轴承", Operator: "王工", Cost: 1200, DoneAt: time.Now()})
		db.Create(&model.PumpStation{Base: model.Base{ID: 1}, PlantID: 1, Code: "PS-01", Name: "东环污水泵站", Kind: "sewage", Status: "running", Lng: 120.74, Lat: 31.33})
	}

	h.t29b3BackfillBindings()

	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", env.sc)
		c.Next()
	})
	h.t29b3RegisterRoutes(api)
	env.r = r
	return env
}

func t29b3Req(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t29b3Decode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	var env struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response failed (%d): %v body=%s", w.Code, err, w.Body.String())
	}
	if dst != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, dst); err != nil {
			t.Fatalf("unmarshal data failed: %v data=%s", err, string(env.Data))
		}
	}
}

func TestT29B3BackfillAndDeviceCRUD(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)

	// 1. 验证回填的 facilityType 与 modelRef（包含 unit_aao/D-101）且数据权限隔离 PlantIDs=[1]
	w := t29b3Req(env.r, http.MethodGet, "/api/biz/equip/assets/devices?facilityType=wastewater", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var page struct {
		List  []t29b3DeviceRow `json:"list"`
		Total int64            `json:"total"`
	}
	t29b3Decode(t, w, &page)
	if page.Total != 2 || len(page.List) != 2 {
		t.Fatalf("expected 2 wastewater devices in scope, got total=%d len=%d", page.Total, len(page.List))
	}
	if page.List[1].ModelRef != "unit_aao/D-101" && page.List[0].ModelRef != "unit_aao/D-101" {
		t.Fatalf("expected modelRef unit_aao/D-101 from ProcessUnit backfill, got %+v", page.List)
	}

	// 2. 新增主设备并绑定显式 facilityType=secondary 与 3D/GIS 关联键
	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/devices", map[string]any{
		"plantId":      1,
		"code":         "D-SEC-1",
		"name":         "二供变频泵",
		"category":     "水泵",
		"stationType":  "pump",
		"facilityType": "secondary",
		"modelRef":     "sec_pump_01",
		"gisObjectId":  "GIS-SEC-01",
		"powerKw":      22.5,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create device failed: %d %s", w.Code, w.Body.String())
	}
	var created model.Device
	t29b3Decode(t, w, &created)
	if created.ID == 0 {
		t.Fatal("created device id is 0")
	}

	// 3. 按 facilityType=secondary 服务端过滤只命中新设备
	w = t29b3Req(env.r, http.MethodGet, "/api/biz/equip/assets/devices?facilityType=secondary", nil)
	t29b3Decode(t, w, &page)
	if page.Total != 1 || page.List[0].Code != "D-SEC-1" || page.List[0].GisObjectID != "GIS-SEC-01" {
		t.Fatalf("secondary filter mismatch: %+v", page)
	}

	// 4. 越权新增设备（plantId=2 不在 PlantIDs=[1]）必须被 403 拦截
	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/devices", map[string]any{
		"plantId": 2, "code": "D-BAD", "name": "越权", "category": "水泵",
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-plant create, got %d", w.Code)
	}

	// 5. 更新并删除设备
	w = t29b3Req(env.r, http.MethodPut, "/api/biz/equip/assets/devices/"+strconv.Itoa(int(created.ID)), map[string]any{
		"plantId": 1, "code": "D-SEC-1", "name": "二供变频泵A", "category": "水泵", "facilityType": "secondary", "modelRef": "sec_pump_01_v2",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("update device failed: %d %s", w.Code, w.Body.String())
	}
	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/devices/"+strconv.Itoa(int(created.ID)), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete device failed: %d %s", w.Code, w.Body.String())
	}
}

func TestT29B3PlantPumpNetworkCRUD(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)

	// 厂站新建（region 用户可建新厂站，建后权限缓存刷新）
	w := t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/plants", map[string]any{
		"code": "P-NEW", "name": "新湖净水厂", "shortName": "新湖厂", "capacity": 5, "process": "AAO_DEEP",
		"facilityType": "water", "modelRef": "plant_pnew", "gisObjectId": "GIS-PL-NEW", "lng": 120.75, "lat": 31.34,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create plant failed: %d %s", w.Code, w.Body.String())
	}
	var newPl model.Plant
	t29b3Decode(t, w, &newPl)
	env.sc.PlantIDs = append(env.sc.PlantIDs, newPl.ID)

	// 原有厂站 1 下有设备，尝试删除应被安全拦下（400）
	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/plants/1", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting plant with devices, got %d", w.Code)
	}
	// 新建空厂站可正常删除
	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/plants/"+strconv.Itoa(int(newPl.ID)), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete empty plant failed: %d %s", w.Code, w.Body.String())
	}

	// 管段、检查井、排口、分区 CRUD
	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/pipes", map[string]any{
		"plantId": 1, "code": "PIPE-T1", "kind": "WS", "diameter": 600, "length": 120.5, "road": "星湖街", "gisObjectId": "GIS-PIPE-1",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create pipe failed: %d %s", w.Code, w.Body.String())
	}
	var seg model.PipeSegment
	t29b3Decode(t, w, &seg)

	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/manholes", map[string]any{
		"plantId": 1, "code": "MH-T1", "kind": "WS", "depth": 3.5, "road": "星湖街", "gisObjectId": "GIS-MH-1",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create manhole failed: %d %s", w.Code, w.Body.String())
	}

	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/outfalls", map[string]any{
		"plantId": 1, "code": "OF-T1", "kind": "rain", "river": "娄江", "diameter": 800,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create outfall failed: %d %s", w.Code, w.Body.String())
	}

	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/zones", map[string]any{
		"plantId": 1, "code": "ZN-T1", "name": "湖东片区", "district": "工业园区", "areaKm2": 12.5,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create zone failed: %d %s", w.Code, w.Body.String())
	}

	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/pipes/"+strconv.Itoa(int(seg.ID)), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete pipe failed: %d %s", w.Code, w.Body.String())
	}
}

func TestT29B3SpareCRUDAndToPurchase(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)

	// 新增备件（低于安全库存）
	w := t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/spares", map[string]any{
		"plantId": 1, "code": "SP-001", "name": "机械密封", "spec": "Φ45", "category": "密封件",
		"deviceCat": "水泵", "unit": "套", "stock": 1, "safeStock": 4, "price": 2600,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create spare failed: %d %s", w.Code, w.Body.String())
	}
	var sp EqSparePart
	t29b3Decode(t, w, &sp)

	// 修改备件
	w = t29b3Req(env.r, http.MethodPut, "/api/biz/equip/assets/spares/"+strconv.Itoa(int(sp.ID)), map[string]any{
		"plantId": 1, "code": "SP-001", "name": "机械密封升级版", "unit": "套", "safeStock": 5, "price": 2800,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("update spare failed: %d %s", w.Code, w.Body.String())
	}

	// 低库存一键转请购
	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/spares/to-purchase", map[string]any{
		"spareIds": []uint{sp.ID},
		"title":    "备件安全库存补货",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("spare to purchase failed: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		List  []BizPurchaseReq `json:"list"`
		Count int              `json:"count"`
	}
	t29b3Decode(t, w, &res)
	if res.Count != 1 || len(res.List) != 1 {
		t.Fatalf("expected 1 purchase req, got %+v", res)
	}
	// 默认补货数量 = ceil(5 - 1) = 4, 金额 = 4 * 2800 = 11200
	if res.List[0].Amount != 11200 || res.List[0].Status != "pending_region" {
		t.Fatalf("unexpected purchase req: %+v", res.List[0])
	}

	// 建一条流水后校验删除保护
	env.db.Create(&EqSpareTxn{PartID: sp.ID, PlantID: 1, Kind: "in", Qty: 1, Operator: "测试", TS: time.Now()})
	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/spares/"+strconv.Itoa(int(sp.ID)), nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting spare with txns without force=1, got %d", w.Code)
	}
	w = t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/spares/"+strconv.Itoa(int(sp.ID))+"?force=1", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("force delete spare failed: %d", w.Code)
	}
}

func TestT29B3AvailabilityAndMissing(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)
	w := t29b3Req(env.r, http.MethodGet, "/api/biz/equip/assets/availability", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("availability failed: %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Total                   int      `json:"total"`
		Intact                  int      `json:"intact"`
		Fault                   int      `json:"fault"`
		AvailabilityPct         *float64 `json:"availabilityPct"`
		CriticalAvailabilityPct *float64 `json:"criticalAvailabilityPct"`
		MtbfHours               *float64 `json:"mtbfHours"`
		MttrHours               *float64 `json:"mttrHours"`
		MttrSource              string   `json:"mttrSource"`
		Source                  string   `json:"source"`
	}
	t29b3Decode(t, w, &body)
	// plant 1 有 2 台设备（1 running, 1 fault），完好率 50%
	if body.Total != 2 || body.Intact != 1 || body.Fault != 1 || body.Source != "measured" {
		t.Fatalf("unexpected availability stats: %+v", body)
	}
	if body.AvailabilityPct == nil || *body.AvailabilityPct != 50 {
		t.Fatalf("expected 50%% availability, got %v", body.AvailabilityPct)
	}
	if body.MttrHours != nil || body.MttrSource != "missing" {
		t.Fatalf("expected mttrHours=nil & mttrSource=missing, got %v %s", body.MttrHours, body.MttrSource)
	}

	// 空设备集合时应返回 source=missing 和 availabilityPct=nil，不得编造数字
	envEmpty := t29b3SetupTestEnv(t, false)
	w = t29b3Req(envEmpty.r, http.MethodGet, "/api/biz/equip/assets/availability", nil)
	t29b3Decode(t, w, &body)
	if body.Total != 0 || body.AvailabilityPct != nil || body.Source != "missing" {
		t.Fatalf("expected missing source for empty scope, got %+v", body)
	}
}

func TestT29B3CSVExportAndImport(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)

	// 导出设备 CSV（含 BOM 与关联键字段，不含 plant 2 越权设备）
	w := t29b3Req(env.r, http.MethodGet, "/api/biz/equip/assets/export?assetType=device", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export failed: %d", w.Code)
	}
	csvText := w.Body.String()
	if !strings.Contains(csvText, "D-101") || strings.Contains(csvText, "D-201") || !strings.Contains(csvText, "modelRef") {
		t.Fatalf("unexpected csv export content: %s", csvText)
	}

	// 导入 CSV（1 条有效新建 + 1 条越权 plantId=2 被拦截）
	inCSV := "plantId,code,name,category,stationType,facilityType,modelRef,gisObjectId\n" +
		"1,D-IMP-1,导入搅拌器,搅拌器,plant,wastewater,unit_aao/D-IMP-1,GIS-IMP-1\n" +
		"2,D-IMP-BAD,越权设备,水泵,plant,water,bad,bad\n"
	w = t29b3Req(env.r, http.MethodPost, "/api/biz/equip/assets/import", map[string]any{
		"assetType": "device",
		"csv":       inCSV,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", w.Code, w.Body.String())
	}
	var imp struct {
		Total, Created, Updated, Failed int
		Errors                          []string
	}
	t29b3Decode(t, w, &imp)
	if imp.Total != 2 || imp.Created != 1 || imp.Failed != 1 {
		t.Fatalf("unexpected import summary: %+v", imp)
	}
}

func TestT29B3AuditAndPermIsolation(t *testing.T) {
	env := t29b3SetupTestEnv(t, true)
	// 切换为 operator（默认无 equip.inspect.edit / equip.asset.edit），尝试删除设备必须 403 且审计日志落库
	env.sc.UserID = 2
	env.sc.Role = "operator"
	w := t29b3Req(env.r, http.MethodDelete, "/api/biz/equip/assets/devices/1", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator delete device, got %d", w.Code)
	}
	var audit BizAuditLog
	env.db.Order("id desc").First(&audit)
	if audit.Status != http.StatusForbidden || audit.Action != "删除主设备" {
		t.Fatalf("expected audit log with 403 & 删除主设备, got %+v", audit)
	}
}
