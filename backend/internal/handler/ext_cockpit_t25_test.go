package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"swplatform/internal/auth"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func ckTestEnv(t *testing.T) (*H, *gin.Engine, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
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
	models := append(model.All(),
		&SwMigration{}, &WwtpPermitLimit{},
		&CockpitProject{}, &SafetyHazard{}, &SafetyPermit{}, &SafetyChemical{},
		&CkEfficiencyStat{}, &CkRegionPlan{}, &CkMonthlyStat{}, &CkSettlementRule{}, &CkMajorHazard{},
		&BizContract{}, &BizAssessIndicator{}, &BizAssessScore{}, &BizAssessItem{},
		&AICamera{}, &AIVisionEvent{}, &AIVisionAlgo{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	// 基础组织与厂站种子
	grp := model.Org{Code: "G-T", Name: "测试集团", Type: "group", Lng: 120.6, Lat: 31.3}
	db.Create(&grp)
	db.Model(&grp).Update("path", "/1/")
	r1Org := model.Org{ParentID: grp.ID, Code: "R-1", Name: "姑苏-相城区域", Type: "region", Sort: 0}
	r2Org := model.Org{ParentID: grp.ID, Code: "R-2", Name: "园区-吴中区域", Type: "region", Sort: 1}
	db.Create(&r1Org)
	db.Model(&r1Org).Update("path", "/1/2/")
	db.Create(&r2Org)
	db.Model(&r2Org).Update("path", "/1/3/")

	p1Org := model.Org{ParentID: r1Org.ID, Code: "P-1", Name: "虎丘净水厂", Type: "plant", Lng: 120.58, Lat: 31.33, Sort: 0}
	p2Org := model.Org{ParentID: r1Org.ID, Code: "P-2", Name: "阳澄水质净化厂", Type: "plant", Lng: 120.64, Lat: 31.43, Sort: 1}
	p3Org := model.Org{ParentID: r2Org.ID, Code: "P-3", Name: "金湖水质净化厂", Type: "plant", Lng: 120.73, Lat: 31.32, Sort: 2}
	db.Create(&p1Org)
	db.Model(&p1Org).Update("path", "/1/2/4/")
	db.Create(&p2Org)
	db.Model(&p2Org).Update("path", "/1/2/5/")
	db.Create(&p3Org)
	db.Model(&p3Org).Update("path", "/1/3/6/")

	ps := []model.Plant{
		{OrgID: p1Org.ID, Name: "虎丘净水厂", ShortName: "虎丘厂", Capacity: 5, Process: "AAO_DEEP", Standard: "一级A", District: "姑苏区", BuiltYear: 2004, Status: "running", SludgeRoute: "板框压滤"},
		{OrgID: p2Org.ID, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8, Process: "MBR", Standard: "苏州特别排放限值", District: "相城区", BuiltYear: 2016, Status: "running", SludgeRoute: "离心脱水"},
		{OrgID: p3Org.ID, Name: "金湖水质净化厂", ShortName: "金湖厂", Capacity: 20, Process: "AAO_DEEP", Standard: "苏州特别排放限值", District: "工业园区", BuiltYear: 2012, Status: "running", SludgeRoute: "THP+厌氧消化+沼气发电"},
	}
	db.Create(&ps)

	roleAdmin := model.Role{Code: "admin", Name: "系统管理员", Perms: "*"}
	rolePlant := model.Role{Code: "plant_mgr", Name: "厂长", Perms: "nav.*"}
	db.Create(&roleAdmin)
	db.Create(&rolePlant)

	// 写入指标定义、许可证限值及近 48h 时序
	h := &H{DB: db, Signer: auth.NewSigner("test-secret"), TS: ts.SQLStore{DB: db}}
	mdMigrate(h)
	now := time.Now().Truncate(time.Hour)
	var mpts []model.MetricPoint
	for _, p := range ps {
		for hOff := -48; hOff <= 0; hOff++ {
			tsPoint := now.Add(time.Duration(hOff) * time.Hour)
			inflow := p.Capacity * 10000 / 24 * 0.85
			codOut := 18.0
			if p.ID == ps[0].ID && hOff > -3 {
				codOut = 80.0 // 触发瞬时超限（一级A修改单瞬时 75）
			}
			mpts = append(mpts,
				model.MetricPoint{PlantID: p.ID, Code: "inflow", TS: tsPoint, Value: inflow},
				model.MetricPoint{PlantID: p.ID, Code: "power", TS: tsPoint, Value: inflow * 0.28},
				model.MetricPoint{PlantID: p.ID, Code: "pac", TS: tsPoint, Value: inflow * 0.02},
				model.MetricPoint{PlantID: p.ID, Code: "carbon", TS: tsPoint, Value: inflow * 0.015},
				model.MetricPoint{PlantID: p.ID, Code: "sludge", TS: tsPoint, Value: inflow * 0.0006},
				model.MetricPoint{PlantID: p.ID, Code: "cod_in", TS: tsPoint, Value: 240},
				model.MetricPoint{PlantID: p.ID, Code: "nh3_in", TS: tsPoint, Value: 28},
				model.MetricPoint{PlantID: p.ID, Code: "cod_out", TS: tsPoint, Value: codOut},
				model.MetricPoint{PlantID: p.ID, Code: "nh3_out", TS: tsPoint, Value: 0.8},
				model.MetricPoint{PlantID: p.ID, Code: "tn_out", TS: tsPoint, Value: 7.5},
				model.MetricPoint{PlantID: p.ID, Code: "tp_out", TS: tsPoint, Value: 0.18},
			)
		}
	}
	db.CreateInBatches(&mpts, 200)

	// 告警（含同源重复与超时）与工单（含超期/闭环）
	oldAckAt := now.Add(-6 * time.Hour)
	closedAt := now.Add(-1 * time.Hour)
	pastDue := now.Add(-5 * time.Hour)
	futureDue := now.Add(12 * time.Hour)
	alarms := []model.Alarm{
		{PlantID: ps[0].ID, Level: 1, Category: "水质", Source: "rule", Title: "出水COD瞬时超标", Status: "open"},
		{PlantID: ps[0].ID, Level: 1, Category: "水质", Source: "rule", Title: "出水COD瞬时超标", Status: "open"},
		{PlantID: ps[2].ID, Level: 2, Category: "设备", Source: "ai", Title: "2#鼓风机振动升高", Status: "closed", ClosedAt: &closedAt},
	}
	db.Create(&alarms)
	db.Model(&alarms[0]).Update("created_at", oldAckAt)

	db.Create(&[]model.WorkOrder{
		{Code: "WO1", PlantID: ps[0].ID, Type: "维修", Title: "格栅机维修", Status: "pending", DueAt: &pastDue},
		{Code: "WO2", PlantID: ps[1].ID, Type: "巡检", Title: "MBR膜池巡检", Status: "done", DueAt: &futureDue},
		{Code: "WO3", PlantID: ps[2].ID, Type: "工艺调整", Title: "碳源投加优化", Status: "processing", DueAt: &futureDue},
	})

	// 设备、排口、泵站、排水户、摄像头、气体点
	db.Create(&[]model.Device{
		{PlantID: ps[0].ID, Code: "D1", Name: "1#提升泵", StationType: "plant", Category: "水泵", Status: "running", Health: 90},
		{PlantID: ps[0].ID, Code: "D2", Name: "2#提升泵", StationType: "plant", Category: "水泵", Status: "fault", Health: 45},
		{PlantID: ps[2].ID, Code: "D3", Name: "1#鼓风机", StationType: "plant", Category: "鼓风机", Status: "running", Health: 95},
	})
	db.Create(&[]model.Outfall{{PlantID: ps[0].ID, Code: "OF-1", Kind: "cso", River: "护城河", Lng: 120.585, Lat: 31.332, DryFlow: true, Status: "abnormal"}})
	db.Create(&[]model.PumpStation{{PlantID: ps[0].ID, Code: "PS-1", Name: "姑苏提升站", Kind: "sewage", Capacity: 1200, Lng: 120.581, Lat: 31.331, Status: "running", Level: 3.1}})
	db.Create(&[]model.Household{{PlantID: ps[0].ID, Code: "HH-1", Name: "重点化工户", Industry: "工业", Level: "重点", Permit: "临期", DailyFlow: 260, Lng: 120.582, Lat: 31.333, Risk: "高"}})
	db.Create(&[]model.MonitorPoint{{PlantID: ps[0].ID, Code: "GAS-1", Name: "进水井H2S", Kind: "gas", Target: "plant", Unit: "ppm", Limit: 10, Lng: 120.5805, Lat: 31.3305, Online: true, Last: 3.2}})
	db.Create(&[]AICamera{{PlantID: ps[0].ID, Code: "CAM-1", Name: "虎丘厂·粗格栅", Location: "厂区", Algos: "helmet,fire", Online: true}})

	// 导航种子以测试 t25_nav_cockpit_region
	db.Create(&model.NavItem{Code: "cockpit", Name: "驾驶舱", Level: 1, Status: "enabled", Sort: 0, Path: "/nav/cockpit"})
	var ckNav model.NavItem
	db.Where("code = ?", "cockpit").First(&ckNav)
	db.Create(&[]model.NavItem{
		{ParentID: ckNav.ID, Code: "cockpit.overview", Name: "综合驾驶舱", Level: 2, Status: "enabled", Sort: 0, Path: "/cockpit/overview"},
		{ParentID: ckNav.ID, Code: "cockpit.city-twin", Name: "城市数字孪生", Level: 2, Status: "enabled", Sort: 1, Path: "/cockpit/city-twin"},
	})

	h.ckNavEnsureRegion()
	h.ckEnsureT25Seeds()

	r := gin.New()
	api := r.Group("/api", mw.Auth(h.Signer, db))
	api.GET("/cockpit/overview/ext", h.ckOverviewExt)
	api.GET("/cockpit/region", h.ckRegion)
	api.GET("/cockpit/twin/plant/:id", h.ckTwinPlant)
	api.GET("/cockpit/twin/events", h.ckTwinEvents)
	api.GET("/cockpit/benchmark/ext", h.ckBenchmarkExt)
	api.GET("/cockpit/business/detail", h.ckBusinessDetail)
	api.GET("/cockpit/safety/map", h.ckSafetyMap)

	grpTok, _ := h.Signer.Sign(1, grp.ID, "admin")
	plantTok, _ := h.Signer.Sign(2, p1Org.ID, "plant_mgr")
	return h, r, grpTok, plantTok
}

func ckDoJSON(t *testing.T, r http.Handler, method, url, tok string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s failed: %v body=%s", url, err, w.Body.String())
	}
	return w.Code, body
}

func TestCkNavEnsureRegion(t *testing.T) {
	h, _, _, _ := ckTestEnv(t)
	var item model.NavItem
	if err := h.DB.Where("code = ?", "cockpit.region").First(&item).Error; err != nil {
		t.Fatalf("未创建 cockpit.region 导航: %v", err)
	}
	if item.Path != "/cockpit/region" || item.Sort != 1 {
		t.Fatalf("导航属性不符合预期: %+v", item)
	}
	// 第二次调用应保持幂等
	h.ckNavEnsureRegion()
	var cnt int64
	h.DB.Model(&model.NavItem{}).Where("code = ?", "cockpit.region").Count(&cnt)
	if cnt != 1 {
		t.Fatalf("cockpit.region 应唯一，实际 %d", cnt)
	}
}

func TestCkOverviewExt_G01_G02_G05_X32(t *testing.T) {
	h, r, grpTok, _ := ckTestEnv(t)
	// 同源按北京时间自然日合并；显式放在昨天中午，避免 now-6h 在凌晨跨日。
	var t29oldtAlarms []model.Alarm
	if err := h.DB.Where("status = ?", "open").Order("id").Find(&t29oldtAlarms).Error; err != nil {
		t.Fatal(err)
	}
	if len(t29oldtAlarms) != 2 {
		t.Fatalf("应有两条同源未处理告警，得到 %d", len(t29oldtAlarms))
	}
	t29oldtNow := time.Now().In(ckCST)
	t29oldtAt := time.Date(t29oldtNow.Year(), t29oldtNow.Month(), t29oldtNow.Day()-1, 12, 0, 0, 0, ckCST)
	for i, alarm := range t29oldtAlarms {
		if err := h.DB.Model(&alarm).Update("created_at", t29oldtAt.Add(time.Duration(i)*time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
	}
	code, body := ckDoJSON(t, r, "GET", "/api/cockpit/overview/ext", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("unexpected response: %d %v", code, body)
	}
	data := body["data"].(map[string]any)

	// G01 提质增效
	eff := data["efficiency"].(map[string]any)
	effSum := eff["summary"].(map[string]any)
	if effSum["onePlantCount"].(float64) < 1 {
		t.Fatalf("虎丘老厂应触发一厂一策: %v", effSum)
	}
	if effSum["collectionRate"].(float64) <= 0 {
		t.Fatalf("集中收集率应大于 0: %v", effSum)
	}

	// G02 今日许可达标（日均/瞬时分列）
	comp := data["complianceToday"].(map[string]any)
	compSum := comp["summary"].(map[string]any)
	if compSum["instantOverToday"].(float64) <= 0 {
		t.Fatalf("虎丘厂 COD=80 > 75 应触发瞬时超限计数: %v", compSum)
	}
	if compSum["validRate30d"].(float64) <= 0 {
		t.Fatalf("HJ 356 有效率应大于 0: %v", compSum)
	}

	// G05 预警时效（同源合并 2 -> 1，超时 >2h 应至少 1 条）
	sla := data["alarmSla"].(map[string]any)
	if sla["rawOpenCount"].(float64) != 2 || sla["mergedOpenCount"].(float64) != 1 {
		t.Fatalf("同源合并计数异常: raw=%v merged=%v", sla["rawOpenCount"], sla["mergedOpenCount"])
	}
	if sla["overdueCount"].(float64) != 2 {
		t.Fatalf("两条昨天的 1 级预警都应超时: %v", sla)
	}

	// X32 工单统计
	wo := data["workOrders"].(map[string]any)
	if wo["total"].(float64) != 3 || wo["overdue"].(float64) != 1 || wo["closed"].(float64) != 1 {
		t.Fatalf("工单统计不符: %v", wo)
	}

	// 同源跨自然日应保留两条，不能为了合并计数忽略日期。
	if err := h.DB.Model(&t29oldtAlarms[1]).Update("created_at", t29oldtAt.AddDate(0, 0, -1)).Error; err != nil {
		t.Fatal(err)
	}
	code, body = ckDoJSON(t, r, "GET", "/api/cockpit/overview/ext", grpTok)
	if code != http.StatusOK || body["code"] != float64(0) {
		t.Fatalf("跨日告警查询失败: %d %v", code, body)
	}
	sla = body["data"].(map[string]any)["alarmSla"].(map[string]any)
	if sla["rawOpenCount"] != float64(2) || sla["mergedOpenCount"] != float64(2) || sla["overdueCount"] != float64(2) {
		t.Fatalf("同源跨日告警不可合并且均应超时: %v", sla)
	}
}

func TestCkRegion_G03_X31_AndScope(t *testing.T) {
	_, r, grpTok, plantTok := ckTestEnv(t)
	code, body := ckDoJSON(t, r, "GET", "/api/cockpit/region", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("region failed: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	regs := data["regions"].([]any)
	if len(regs) != 2 {
		t.Fatalf("集团视角应见 2 个区域，实际 %d", len(regs))
	}
	devs := data["planDeviations"].([]any)
	if len(devs) != 5 {
		t.Fatalf("计划偏差维度应为 5 项，实际 %d", len(devs))
	}

	// 单厂视角只见自己所在区域且不可越权查其它区域
	code2, body2 := ckDoJSON(t, r, "GET", "/api/cockpit/region", plantTok)
	if code2 != 200 {
		t.Fatalf("plant region failed: %d", code2)
	}
	pRegs := body2["data"].(map[string]any)["regions"].([]any)
	if len(pRegs) != 1 {
		t.Fatalf("单厂视角只应看到所属 1 个区域，实际 %d", len(pRegs))
	}
	code3, _ := ckDoJSON(t, r, "GET", "/api/cockpit/region?regionId=3", plantTok)
	if code3 != 403 {
		t.Fatalf("单厂越权查看其他区域应返回 403，实际 %d", code3)
	}
}

func TestCkBenchmarkExt_G06_G07_Assess(t *testing.T) {
	_, r, grpTok, _ := ckTestEnv(t)
	code, body := ckDoJSON(t, r, "GET", "/api/cockpit/benchmark/ext?groupBy=process&metric=power", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("benchmark ext failed: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	plants := data["plants"].([]any)
	if len(plants) != 3 {
		t.Fatalf("期望 3 座厂，实际 %d", len(plants))
	}
	assess := data["assessRanking"].([]any)
	if len(assess) == 0 {
		t.Fatal("正式绩效考核排名不应为空")
	}
	yoy := data["yoyMom"].(map[string]any)
	series := yoy["series"].([]any)
	if len(series) != 12 {
		t.Fatalf("近 12 月同环比序列应为 12 个月，实际 %d", len(series))
	}
	caliber := data["caliber"].(map[string]any)
	if !strings.Contains(caliber["demoScoreNote"].(string), "演示口径") {
		t.Fatalf("对标加权应标注演示口径: %v", caliber)
	}
}

func TestCkBusinessDetail_G09_X30_Contracts(t *testing.T) {
	_, r, grpTok, _ := ckTestEnv(t)
	code, body := ckDoJSON(t, r, "GET", "/api/cockpit/business/detail?preset=this_month", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("business detail failed: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	eq := data["equipFault"].(map[string]any)["summary"].(map[string]any)
	intact := eq["intactRate"].(float64)
	fault := eq["faultRate"].(float64)
	if int(intact+fault+0.01) != 100 {
		t.Fatalf("完好率(%v) + 故障率(%v) 应互补等于 100%%", intact, fault)
	}
	cts := data["contracts"].(map[string]any)["list"].([]any)
	if len(cts) == 0 {
		t.Fatal("应返回 biz_contracts 合同履约列表")
	}
	settle := data["settlement"].(map[string]any)["plants"].([]any)
	if len(settle) != 3 {
		t.Fatalf("按效结算厂站应为 3，实际 %d", len(settle))
	}
}

func TestCkSafetyMapAndTwinEvents_G04_G11(t *testing.T) {
	_, r, grpTok, plantTok := ckTestEnv(t)
	code, body := ckDoJSON(t, r, "GET", "/api/cockpit/safety/map", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("safety map failed: %d %v", code, body)
	}
	sm := body["data"].(map[string]any)["summary"].(map[string]any)
	if sm["hazardTotal"].(float64) < 6 {
		t.Fatalf("重大危险源数量不足: %v", sm)
	}

	code2, evBody := ckDoJSON(t, r, "GET", "/api/cockpit/twin/events", plantTok)
	if code2 != 200 {
		t.Fatalf("twin events failed: %d", code2)
	}
	evs := evBody["data"].(map[string]any)["events"].([]any)
	if len(evs) == 0 {
		t.Fatal("应返回可三维定位事件")
	}
	for _, item := range evs {
		ev := item.(map[string]any)
		if ev["plantId"].(float64) != 1 {
			t.Fatalf("单厂权限下 twin/events 出现越权厂站 %v", ev["plantId"])
		}
	}

	// 单厂访问其他厂 twin/plant/:id 应返回 403
	code3, _ := ckDoJSON(t, r, "GET", "/api/cockpit/twin/plant/3", plantTok)
	if code3 != 403 {
		t.Fatalf("越权访问 twin/plant 应返回 403，实际 %d", code3)
	}
	code4, ptBody := ckDoJSON(t, r, "GET", "/api/cockpit/twin/plant/1", plantTok)
	if code4 != 200 {
		t.Fatalf("twin/plant/1 failed: %d", code4)
	}
	ptData := ptBody["data"].(map[string]any)
	if len(ptData["pumps"].([]any)) == 0 || len(ptData["outfalls"].([]any)) == 0 || len(ptData["keyHouseholds"].([]any)) == 0 {
		t.Fatalf("twin/plant 应返回泵站、排口与重点户: %v", ptData)
	}
}
