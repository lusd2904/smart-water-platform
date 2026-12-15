package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func t29b4TestEnv(t *testing.T) (*H, *gin.Engine, uint, uint) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:t29b4_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{},
		&BizLabRecord{}, &BizDailyReport{}, &BizInspection{}, &BizInspectItem{},
		&BizWoLog{}, &BizFlowDef{},
		&EqInspectPlan{}, &EqInspectRecord{},
		&SupPlant{},
		&T29b4MonthlyReport{}, &T29b4MaintPlan{}, &T29b4OrderDeviceMap{}, &T29b4InspectAccept{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "太湖水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南污水厂", ShortName: "城南厂", Capacity: 5},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "太湖供水厂", ShortName: "太湖厂", Capacity: 10},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"},
	}
	for _, r := range roles {
		db.Create(&r)
	}
	users := []model.User{
		{Base: model.Base{ID: 10}, Username: "mgr1", Name: "张厂长", RoleID: 1, OrgID: 2},
	}
	for _, u := range users {
		db.Create(&u)
	}
	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   10,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	h.t29b4Register(api)
	return h, r, 1, 2
}

func t29b4DoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json response (%d): %s", w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT29b4LabSectorSeparation(t *testing.T) {
	h, r, p1, p2 := t29b4TestEnv(t)
	today := bizToday()

	// 供水业态返回 GB 5749 专属指标且缺测标 missing
	code, res := t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/lab?plantId="+strconv.Itoa(int(p1))+"&day="+today+"&sector=supply", nil)
	if code != 200 {
		t.Fatalf("GET supply lab failed: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	if data["sector"] != "supply" {
		t.Fatalf("expected sector=supply, got %v", data["sector"])
	}
	items := data["items"].([]any)
	foundTurb := false
	for _, raw := range items {
		it := raw.(map[string]any)
		if it["code"] == "turbidity" {
			foundTurb = true
			if it["source"] != "missing" {
				t.Fatalf("expected missing source before input, got %v", it["source"])
			}
		}
		if it["code"] == "cod_out" {
			t.Fatalf("supply sector must not include wastewater cod_out")
		}
	}
	if !foundTurb {
		t.Fatal("supply lab missing turbidity indicator")
	}

	// 保存供水指标：浊度超标与余氯低于下限
	code, res = t29b4DoJSON(t, r, http.MethodPut, "/api/biz/report/ops/lab", map[string]any{
		"plantId": p1, "day": today, "sector": "supply", "standard": "supply",
		"values": map[string]any{"turbidity": 2.5, "cl_factory": 0.1, "ph": 7.2},
	})
	if code != 200 {
		t.Fatalf("PUT supply lab failed: %d %v", code, res)
	}
	overs := res["data"].(map[string]any)["over"].([]any)
	if len(overs) != 2 {
		t.Fatalf("expected 2 exceedance items, got %v", overs)
	}
	var alarmCnt int64
	h.DB.Model(&model.Alarm{}).Where("plant_id = ?", p1).Count(&alarmCnt)
	if alarmCnt != 2 {
		t.Fatalf("expected 2 alarms created, got %d", alarmCnt)
	}

	// 供水业态拒绝污水编码
	code, _ = t29b4DoJSON(t, r, http.MethodPut, "/api/biz/report/ops/lab", map[string]any{
		"plantId": p1, "day": today, "sector": "supply",
		"values": map[string]any{"cod_out": 15},
	})
	if code != 400 {
		t.Fatalf("expected 400 for wwtp code on supply sector, got %d", code)
	}

	// 越权厂站拦截
	code, _ = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/lab?plantId="+strconv.Itoa(int(p2))+"&day="+today+"&sector=supply", nil)
	if code != 403 {
		t.Fatalf("expected 403 for out-of-scope plant, got %d", code)
	}
}

func TestT29b4MonthlyReportAggregationAndApproval(t *testing.T) {
	h, r, p1, _ := t29b4TestEnv(t)
	month := bizNow().Format("2006-01")

	// 无数据时聚合应返回 missing
	code, res := t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/monthly?plantId="+strconv.Itoa(int(p1))+"&month="+month, nil)
	if code != 200 {
		t.Fatalf("GET empty monthly failed: %d %v", code, res)
	}
	agg := res["data"].(map[string]any)["aggregation"].(map[string]any)
	if agg["source"] != "missing" || agg["inflowTotal"] != nil || agg["waterPassRate"] != nil {
		t.Fatalf("expected missing aggregation on empty month, got %v", agg)
	}

	// 写入两条已审核日报、两条化验、一条维保、一条维修工单
	day1 := month + "-01"
	day2 := month + "-02"
	h.DB.Create(&BizDailyReport{PlantID: p1, Day: day1, Inflow: 10000, Power: 3000, Pac: 120, Carbon: 80, Sludge: 5, Status: "approved"})
	h.DB.Create(&BizDailyReport{PlantID: p1, Day: day2, Inflow: 12000, Power: 3600, Pac: 130, Carbon: 90, Sludge: 6, Status: "approved"})
	h.DB.Create(&BizLabRecord{PlantID: p1, Day: day1, Code: "cod_out", Value: 20})
	h.DB.Create(&BizLabRecord{PlantID: p1, Day: day2, Code: "cod_out", Value: 45}) // 超苏州限值 30
	h.DB.Create(&model.MaintRecord{PlantID: p1, DeviceID: 1, Kind: "保养", Content: "月度保养", DoneAt: time.Now()})
	h.DB.Create(&model.WorkOrder{Code: "WO-M1", PlantID: p1, Type: "维修", Title: "泵修", Status: "pending"})

	code, res = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/monthly?plantId="+strconv.Itoa(int(p1))+"&month="+month, nil)
	if code != 200 {
		t.Fatalf("GET aggregated monthly failed: %d %v", code, res)
	}
	agg = res["data"].(map[string]any)["aggregation"].(map[string]any)
	if agg["source"] != "measured" || agg["inflowTotal"] != float64(22000) || agg["waterPassRate"] != float64(50) {
		t.Fatalf("unexpected aggregation: %v", agg)
	}
	if agg["maintDoneCount"] != float64(1) || agg["faultCount"] != float64(1) {
		t.Fatalf("unexpected maint/fault counts: %v", agg)
	}

	// 保存草稿 -> 提交 -> 审核通过
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/monthly", map[string]any{
		"plantId": p1, "month": month, "action": "submit", "refreshAgg": true,
		"summaryNote": "本月运行平稳，水泵故障已闭环。", "equipNote": "完成常规保养 1 次", "planNextMonth": "下月加强加药自控标定",
	})
	if code != 200 {
		t.Fatalf("POST monthly submit failed: %d %v", code, res)
	}
	mrID := int(res["data"].(map[string]any)["id"].(float64))

	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/monthly/"+strconv.Itoa(mrID)+"/approve", map[string]any{
		"pass": true, "opinion": "同意月报归档",
	})
	if code != 200 {
		t.Fatalf("POST monthly approve failed: %d %v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "approved" {
		t.Fatalf("expected approved status, got %v", res)
	}
}

func TestT29b4InspectPlanToWoAndAccept(t *testing.T) {
	h, r, p1, _ := t29b4TestEnv(t)

	// 1. 新建巡检计划
	code, res := t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/inspect/plans", map[string]any{
		"plantId": p1, "name": "二沉池及鼓风机专项巡检", "kind": "专项巡检", "route": "生物池-鼓风机房",
		"cycle": "每日", "items": "鼓风机轴承振动；二沉池刮泥机运行；出水槽清澈度", "team": "甲班",
	})
	if code != 200 {
		t.Fatalf("create inspect plan failed: %d %v", code, res)
	}
	planID := uint(res["data"].(map[string]any)["id"].(float64))

	// 2. 按计划执行巡检并上报异常
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/inspect/records", map[string]any{
		"plantId": p1, "planId": planID, "day": bizToday(), "shift": "白班", "route": "生物池-鼓风机房",
		"items": []map[string]any{
			{"area": "计划点位", "point": "鼓风机轴承振动", "result": "abnormal", "detail": "振动超标异响"},
			{"area": "计划点位", "point": "二沉池刮泥机运行", "result": "normal", "detail": ""},
		},
	})
	if code != 200 {
		t.Fatalf("create inspect record failed: %d %v", code, res)
	}
	insID := uint(res["data"].(map[string]any)["id"].(float64))
	eqRecID := uint(res["data"].(map[string]any)["eqRecordId"].(float64))
	if eqRecID == 0 {
		t.Fatal("expected synced EqInspectRecord id")
	}

	var item BizInspectItem
	h.DB.Where("inspection_id = ? AND result = ?", insID, "abnormal").First(&item)

	// 3. 异常转工单
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/inspect/items/"+strconv.Itoa(int(item.ID))+"/towo", map[string]any{
		"type": "维修", "priority": 1, "assignee": "王工",
	})
	if code != 200 {
		t.Fatalf("inspect towo failed: %d %v", code, res)
	}
	woID := uint(res["data"].(map[string]any)["id"].(float64))

	// 4. 模拟工单结案 -> 查询巡检详情应自动推进验收状态至 ready_accept
	h.DB.Model(&model.WorkOrder{}).Where("id = ?", woID).Update("status", "done")
	code, res = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/inspect/records/"+strconv.Itoa(int(insID)), nil)
	if code != 200 {
		t.Fatalf("get inspect detail failed: %d %v", code, res)
	}
	detItems := res["data"].(map[string]any)["items"].([]any)
	first := detItems[0].(map[string]any)
	if first["acceptStatus"] != "ready_accept" {
		t.Fatalf("expected auto-synced acceptStatus=ready_accept, got %v", first["acceptStatus"])
	}

	// 5. 验收确认 -> EqInspectRecord 同步变为 done
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/inspect/accept", map[string]any{
		"itemId": item.ID, "pass": true, "note": "现场复测振动已恢复正常",
	})
	if code != 200 {
		t.Fatalf("accept inspect failed: %d %v", code, res)
	}
	var eqRec EqInspectRecord
	h.DB.First(&eqRec, eqRecID)
	if eqRec.Status != "done" {
		t.Fatalf("expected EqInspectRecord status=done after acceptance, got %s", eqRec.Status)
	}
}

func TestT29b4MaintPlanTriggerAndAutoWriteback(t *testing.T) {
	h, r, p1, _ := t29b4TestEnv(t)
	dev := model.Device{PlantID: p1, Code: "DEV-BLW-01", Name: "1#磁悬浮鼓风机", StationType: "plant", Category: "鼓风机", Status: "running", Health: 88, RunHours: 4200, Critical: true}
	h.DB.Create(&dev)

	// 1. 新建定期维保计划
	code, res := t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/maint/plans", map[string]any{
		"plantId": p1, "deviceId": dev.ID, "kind": "保养", "title": "鼓风机滤棉更换与保养",
		"cycleDays": 30, "content": "更换进风过滤棉并校验风压传感器", "owner": "李工",
	})
	if code != 200 {
		t.Fatalf("create maint plan failed: %d %v", code, res)
	}
	planID := uint(res["data"].(map[string]any)["id"].(float64))

	// 2. 触发维保工单
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/maint/plans/"+strconv.Itoa(int(planID))+"/trigger", map[string]any{})
	if code != 200 {
		t.Fatalf("trigger maint plan failed: %d %v", code, res)
	}
	woID := uint(res["data"].(map[string]any)["id"].(float64))

	// 3. 模拟维保工单结案 -> 列表触发自动回写 MaintRecord
	h.DB.Model(&model.WorkOrder{}).Where("id = ?", woID).Updates(map[string]any{"status": "done", "assignee": "李工"})
	code, res = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/maint/records?plantId="+strconv.Itoa(int(p1)), nil)
	if code != 200 {
		t.Fatalf("list maint records failed: %d %v", code, res)
	}
	list := res["data"].(map[string]any)["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected 1 auto-synced maint record, got %d", len(list))
	}
	// 幂等性校验：再次查询不重复生成 MaintRecord
	t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/maint/plans?plantId="+strconv.Itoa(int(p1)), nil)
	var cnt int64
	h.DB.Model(&model.MaintRecord{}).Where("device_id = ?", dev.ID).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("expected idempotent 1 maint record, got %d", cnt)
	}
	var updatedPlan T29b4MaintPlan
	h.DB.First(&updatedPlan, planID)
	if updatedPlan.ActiveOrderID != 0 || updatedPlan.LastDoneAt == nil {
		t.Fatalf("expected plan activeOrderId cleared and lastDoneAt set, got %+v", updatedPlan)
	}
}

func TestT29b4DeviceFaultAndAvailability(t *testing.T) {
	h, r, p1, p2 := t29b4TestEnv(t)
	d1 := model.Device{PlantID: p1, Code: "DEV-P-01", Name: "1#提升泵", StationType: "plant", Category: "水泵", Status: "running", Health: 92, RunHours: 6000}
	d2 := model.Device{PlantID: p1, Code: "DEV-P-02", Name: "2#提升泵", StationType: "plant", Category: "水泵", Status: "running", Health: 90, RunHours: 5500}
	dOther := model.Device{PlantID: p2, Code: "DEV-OTHER", Name: "外厂设备", StationType: "plant", Category: "水泵", Status: "running"}
	h.DB.Create(&d1)
	h.DB.Create(&d2)
	h.DB.Create(&dOther)

	// 初始完好率 100%，MTTR 无已修复故障应为 missing
	code, res := t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/devices/availability?plantId="+strconv.Itoa(int(p1)), nil)
	if code != 200 {
		t.Fatalf("availability failed: %d %v", code, res)
	}
	avail := res["data"].(map[string]any)
	if avail["availabilityPct"] != float64(100) || avail["mttrSource"] != "missing" || avail["mttrHours"] != nil {
		t.Fatalf("unexpected initial availability: %v", avail)
	}

	// 跨厂越权报修应拒绝
	code, _ = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/faults", map[string]any{
		"deviceId": dOther.ID, "severity": "紧急", "symptom": "跳闸", "setFault": true,
	})
	if code != 404 {
		t.Fatalf("expected 404 for cross-plant device fault, got %d", code)
	}

	// 主厂设备故障报修（同步置为 fault 状态）
	code, res = t29b4DoJSON(t, r, http.MethodPost, "/api/biz/report/ops/faults", map[string]any{
		"plantId": p1, "deviceId": d1.ID, "severity": "紧急", "symptom": "机械密封渗水伴电流升高", "assignee": "陈工", "setFault": true,
	})
	if code != 200 {
		t.Fatalf("create device fault failed: %d %v", code, res)
	}
	woID := uint(res["data"].(map[string]any)["workOrder"].(map[string]any)["id"].(float64))

	// 完好率应降至 50%
	_, res = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/devices/availability?plantId="+strconv.Itoa(int(p1)), nil)
	if res["data"].(map[string]any)["availabilityPct"] != float64(50) {
		t.Fatalf("expected availabilityPct=50 during fault, got %v", res["data"])
	}

	// 维修工单结案 -> 自动恢复设备状态、写入 MaintRecord、计算出 MTBF/MTTR
	h.DB.Model(&model.WorkOrder{}).Where("id = ?", woID).Updates(map[string]any{"status": "done", "updated_at": time.Now().Add(2 * time.Hour)})
	_, res = t29b4DoJSON(t, r, http.MethodGet, "/api/biz/report/ops/devices/availability?plantId="+strconv.Itoa(int(p1)), nil)
	avail = res["data"].(map[string]any)
	if avail["availabilityPct"] != float64(100) || avail["mttrSource"] != "measured" || avail["mtbfSource"] != "measured" {
		t.Fatalf("expected 100%% availability and measured MTTR/MTBF after done, got %v", avail)
	}
}
