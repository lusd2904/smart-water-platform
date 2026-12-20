package handler

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/cache"
	"swplatform/internal/dataplatform"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type t55Stage3Env struct {
	h        *H
	r        *gin.Engine
	db       *gorm.DB
	cache    *cache.Store
	role     string
	plantIDs []uint
	userID   uint
	orgGroup model.Org
	orgP1    model.Org
	month    string
}

func t55Stage3Setup(t *testing.T) *t55Stage3Env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t55_stage3_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开测试 SQLite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
		&SwMigration{}, &WwtpPermitLimit{},
		&CkEfficiencyStat{}, &CkRegionPlan{}, &CkMonthlyStat{}, &CkSettlementRule{}, &CkMajorHazard{},
		&BizContract{}, &BizAssessIndicator{}, &BizAssessScore{}, &BizAssessItem{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("迁移业务测试表失败: %v", err)
	}
	if err := dataplatform.AutoMigrate(db); err != nil {
		t.Fatalf("迁移 dataplatform 数仓表失败: %v", err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "测试水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "第一净水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "第二净水厂", Type: "plant"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatalf("创建测试组织失败: %v", err)
	}

	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "第一净水厂", ShortName: "一厂", Capacity: 10, Process: "AAO_DEEP", Standard: "一级A", Status: "running"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "第二净水厂", ShortName: "二厂", Capacity: 6, Process: "MBR", Standard: "一级A", Status: "running"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatalf("创建测试厂站失败: %v", err)
	}

	if err := db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"}).Error; err != nil {
		t.Fatalf("创建测试角色失败: %v", err)
	}
	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "grp_admin", Name: "集团管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "p1_mgr", Name: "一厂厂长", RoleID: 1, OrgID: 2},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}

	now := time.Now().In(ckCST).Truncate(time.Hour)
	month := now.Format("2006-01")
	day1 := now.AddDate(0, 0, -1).Truncate(24 * time.Hour)
	var pts []model.MetricPoint
	for _, p := range plants {
		scale := 1.0
		if p.ID == 2 {
			scale = 0.6
		}
		for hOff := 0; hOff < 24; hOff += 6 {
			tsPt := day1.Add(time.Duration(hOff) * time.Hour)
			inflow := 5000.0 * scale
			power := 1500.0 * scale
			pts = append(pts,
				model.MetricPoint{PlantID: p.ID, Code: "inflow", TS: tsPt, Value: inflow},
				model.MetricPoint{PlantID: p.ID, Code: "power", TS: tsPt, Value: power},
				model.MetricPoint{PlantID: p.ID, Code: "pac", TS: tsPt, Value: 20.0 * scale},
				model.MetricPoint{PlantID: p.ID, Code: "carbon", TS: tsPt, Value: 15.0 * scale},
				model.MetricPoint{PlantID: p.ID, Code: "sludge", TS: tsPt, Value: 3.0 * scale},
				model.MetricPoint{PlantID: p.ID, Code: "cod_in", TS: tsPt, Value: 250},
				model.MetricPoint{PlantID: p.ID, Code: "nh3_in", TS: tsPt, Value: 28},
				model.MetricPoint{PlantID: p.ID, Code: "tn_in", TS: tsPt, Value: 36},
				model.MetricPoint{PlantID: p.ID, Code: "tp_in", TS: tsPt, Value: 4.0},
				model.MetricPoint{PlantID: p.ID, Code: "cod_out", TS: tsPt, Value: 18},
				model.MetricPoint{PlantID: p.ID, Code: "nh3_out", TS: tsPt, Value: 0.6},
				model.MetricPoint{PlantID: p.ID, Code: "tn_out", TS: tsPt, Value: 7.0},
				model.MetricPoint{PlantID: p.ID, Code: "tp_out", TS: tsPt, Value: 0.15},
			)
		}
	}
	if err := db.CreateInBatches(&pts, 200).Error; err != nil {
		t.Fatalf("写入测试时序点失败: %v", err)
	}

	devs := []model.Device{
		{PlantID: 1, Code: "D1-1", Name: "一厂鼓风机1", Status: "running"},
		{PlantID: 1, Code: "D1-2", Name: "一厂鼓风机2", Status: "running"},
		{PlantID: 2, Code: "D2-1", Name: "二厂水泵1", Status: "running"},
		{PlantID: 2, Code: "D2-2", Name: "二厂水泵2", Status: "stopped"},
	}
	if err := db.Create(&devs).Error; err != nil {
		t.Fatalf("写入测试设备失败: %v", err)
	}

	demoOff := false
	store := cache.NewMemory()
	h := &H{
		DB:       db,
		Cache:    store,
		TS:       ts.SQLStore{DB: db},
		DemoSeed: &demoOff,
	}
	mdMigrate(h)

	env := &t55Stage3Env{
		h:        h,
		r:        gin.New(),
		db:       db,
		cache:    store,
		role:     "admin",
		plantIDs: []uint{1, 2},
		userID:   1,
		orgGroup: orgs[0],
		orgP1:    orgs[1],
		month:    month,
	}

	api := env.r.Group("/api", func(c *gin.Context) {
		org := env.orgGroup
		rootPath := "/1/"
		if len(env.plantIDs) == 1 && env.plantIDs[0] == 1 {
			org = env.orgP1
			rootPath = "/1/2/"
		}
		c.Set("sw.scope", &mw.Scope{
			UserID:   env.userID,
			Role:     env.role,
			Org:      org,
			RootPath: rootPath,
			PlantIDs: env.plantIDs,
		})
		c.Next()
	})
	h.registerT45CarbonOps(api)
	h.registerT48BudgetSafety(api)
	api.GET("/cockpit/benchmark/ext", h.ckBenchmarkExt)
	api.GET("/cockpit/business/detail", h.ckBusinessDetail)

	return env
}

func t55DoGET(t *testing.T, r *gin.Engine, url string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s 返回非法 JSON (%d): %s", url, w.Code, w.Body.String())
	}
	return w.Code, body
}

func t55DataMap(t *testing.T, body map[string]any, name string) map[string]any {
	t.Helper()
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("%s 缺少 data 对象: %+v", name, body)
	}
	return data
}

func t55SubMap(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	sub, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("缺少子对象 %q: %+v", key, m)
	}
	return sub
}

func t55Float(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := m[key].(float64)
	if !ok {
		t.Fatalf("字段 %q 不是数值类型: %#v", key, m[key])
	}
	return v
}

func t55AssertNear(t *testing.T, label string, got, want, eps float64) {
	t.Helper()
	if math.Abs(got-want) > eps {
		t.Fatalf("%s 不一致: 实际 %.4f, 期望 %.4f (容差 %.4f)", label, got, want, eps)
	}
}

func TestT55CutoverStage3AdsAndIsolation(t *testing.T) {
	env := t55Stage3Setup(t)
	ctx := context.Background()

	// 1. ELT 执行前：全部 4 个核心接口应优雅回退为 ods_fallback，并返回空安全 ADS 汇总对象。
	endpoints := []struct {
		name       string
		url        string
		summaryKey string
		keepKeys   []string
	}{
		{
			name:       "双碳总览",
			url:        "/api/biz/t45-carbon/overview?month=" + env.month,
			summaryKey: "adsCarbonSummary",
			keepKeys:   []string{"month", "summary", "structure", "greenBySource", "plantRanking", "monthlyTrend"},
		},
		{
			name:       "预算安全总览",
			url:        "/api/biz/t48-budget-safety/overview",
			summaryKey: "adsCostSummary",
			keepKeys:   []string{"charts", "budget", "unitCost", "ar", "tickets", "drills"},
		},
		{
			name:       "集团经营详情",
			url:        "/api/cockpit/business/detail?preset=this_month",
			summaryKey: "adsAssessSummary",
			keepKeys:   []string{"preset", "settlement", "contracts", "equipFault"},
		},
		{
			name:       "对标考核扩展",
			url:        "/api/cockpit/benchmark/ext?groupBy=process&metric=power",
			summaryKey: "adsAssessSummary",
			keepKeys:   []string{"preset", "groupBy", "groups", "plants", "assessRanking", "yoyMom", "caliber"},
		},
	}

	for _, ep := range endpoints {
		code, body := t55DoGET(t, env.r, ep.url)
		if code != http.StatusOK {
			t.Fatalf("ELT 前 %s 返回非 200: %d %+v", ep.name, code, body)
		}
		data := t55DataMap(t, body, ep.name)
		if got := data["dataSource"]; got != "ods_fallback" {
			t.Fatalf("ELT 前 %s dataSource 期望 ods_fallback，实际 %v", ep.name, got)
		}
		sum := t55SubMap(t, data, ep.summaryKey)
		if got := t55Float(t, sum, "plantCount"); got != 0 {
			t.Fatalf("ELT 前 %s plantCount 期望 0，实际 %.0f", ep.name, got)
		}
		for _, k := range ep.keepKeys {
			if _, ok := data[k]; !ok {
				t.Fatalf("ELT 前 %s 丢失既有字段 %q", ep.name, k)
			}
		}
	}

	// 2. 执行真实 ELT 计算引擎，写入 ADS 宽表并清理缓存。
	engine := &dataplatform.Engine{DB: env.db, Cache: env.cache}
	run, err := engine.Run(ctx, "manual", 35)
	if err != nil {
		t.Fatalf("执行 ELT 失败: %v", err)
	}
	if run.Status != "success" {
		t.Fatalf("ELT 状态期望 success，实际 %s (%s)", run.Status, run.ErrorMsg)
	}

	// 预先读取 ADS 表真值用于核对。
	var allGov []dataplatform.AdsGovReport
	var allCockpit []dataplatform.AdsCockpitKpi
	var allAssess []dataplatform.AdsAssessScore
	if err := env.db.Order("month DESC, plant_id ASC").Find(&allGov).Error; err != nil {
		t.Fatalf("读取 ads_gov_report 失败: %v", err)
	}
	if err := env.db.Order("plant_id ASC").Find(&allCockpit).Error; err != nil {
		t.Fatalf("读取 ads_cockpit_kpi 失败: %v", err)
	}
	if err := env.db.Order("day DESC, plant_id ASC").Find(&allAssess).Error; err != nil {
		t.Fatalf("读取 ads_assess_score 失败: %v", err)
	}
	if len(allGov) == 0 || len(allCockpit) != 2 || len(allAssess) != 2 {
		t.Fatalf("ADS 产出异常: gov=%d cockpit=%d assess=%d", len(allGov), len(allCockpit), len(allAssess))
	}

	// 3. 集团视角（厂站 1、2）：全部 4 个接口应自动切换为 ads 且数值准确。
	govMonth := allGov[0].Month
	var wantMonthCarbon, wantMonthPowerMwh, wantMonthInflowKt float64
	for _, g := range allGov {
		if g.Month == govMonth {
			wantMonthCarbon += g.TotalCarbonEmissionT
			wantMonthPowerMwh += g.TotalPowerMwh
			wantMonthInflowKt += g.TotalInflowKt
		}
	}
	var wantDailyCarbon, wantDailyPower, wantDailyInflow, wantUnitCostSum, wantQualitySum float64
	for _, ck := range allCockpit {
		wantDailyCarbon += ck.CarbonEmissionT
		wantDailyPower += ck.Power
		wantDailyInflow += ck.Inflow
		wantUnitCostSum += ck.UnitCostRef
		wantQualitySum += ck.DataQualityScore
	}

	// 3.1 双碳总览
	code, body := t55DoGET(t, env.r, "/api/biz/t45-carbon/overview?month="+govMonth)
	if code != http.StatusOK {
		t.Fatalf("ELT 后双碳总览返回 %d", code)
	}
	data := t55DataMap(t, body, "双碳总览")
	if data["dataSource"] != "ads" {
		t.Fatalf("ELT 后双碳总览 dataSource 期望 ads，实际 %v", data["dataSource"])
	}
	carbonSum := t55SubMap(t, data, "adsCarbonSummary")
	t55AssertNear(t, "双碳 plantCount", t55Float(t, carbonSum, "plantCount"), 2, 0.001)
	if carbonSum["month"] != govMonth {
		t.Fatalf("双碳 month 期望 %s，实际 %v", govMonth, carbonSum["month"])
	}
	t55AssertNear(t, "双碳 monthlyCarbonEmissionT", t55Float(t, carbonSum, "monthlyCarbonEmissionT"), wantMonthCarbon, 0.02)
	t55AssertNear(t, "双碳 monthlyPowerMwh", t55Float(t, carbonSum, "monthlyPowerMwh"), wantMonthPowerMwh, 0.02)
	t55AssertNear(t, "双碳 dailyCarbonEmissionT", t55Float(t, carbonSum, "dailyCarbonEmissionT"), wantDailyCarbon, 0.02)
	t55AssertNear(t, "双碳 dailyPowerKwh", t55Float(t, carbonSum, "dailyPowerKwh"), wantDailyPower, 0.02)
	t55AssertNear(t, "双碳 carbonIntensityKgPerT", t55Float(t, carbonSum, "carbonIntensityKgPerT"), wantMonthCarbon/wantMonthInflowKt, 0.005)
	t55AssertNear(t, "双碳 avgQualityScore", t55Float(t, carbonSum, "avgQualityScore"), wantQualitySum/2, 0.02)

	// 3.2 预算安全总览
	code, body = t55DoGET(t, env.r, "/api/biz/t48-budget-safety/overview")
	if code != http.StatusOK {
		t.Fatalf("ELT 后预算安全总览返回 %d", code)
	}
	data = t55DataMap(t, body, "预算安全总览")
	if data["dataSource"] != "ads" {
		t.Fatalf("ELT 后预算安全总览 dataSource 期望 ads，实际 %v", data["dataSource"])
	}
	costSum := t55SubMap(t, data, "adsCostSummary")
	t55AssertNear(t, "成本 plantCount", t55Float(t, costSum, "plantCount"), 2, 0.001)
	t55AssertNear(t, "成本 totalInflow", t55Float(t, costSum, "totalInflow"), wantDailyInflow, 0.02)
	t55AssertNear(t, "成本 totalPower", t55Float(t, costSum, "totalPower"), wantDailyPower, 0.02)
	t55AssertNear(t, "成本 avgKwhPerKt", t55Float(t, costSum, "avgKwhPerKt"), wantDailyPower*1000/wantDailyInflow, 0.05)
	t55AssertNear(t, "成本 avgUnitCostRef", t55Float(t, costSum, "avgUnitCostRef"), wantUnitCostSum/2, 0.005)
	t55AssertNear(t, "成本 avgQualityScore", t55Float(t, costSum, "avgQualityScore"), wantQualitySum/2, 0.02)

	// 3.3 集团经营详情与对标考核扩展
	var wantCompSum, wantComplianceSum, wantDevRunSum float64
	for _, a := range allAssess {
		wantCompSum += a.CompositeScore
		wantComplianceSum += a.ComplianceRate
		wantDevRunSum += a.DeviceRunRate
	}
	for _, tc := range []struct {
		name string
		url  string
	}{
		{"集团经营详情", "/api/cockpit/business/detail?preset=this_month"},
		{"对标考核扩展", "/api/cockpit/benchmark/ext?groupBy=process&metric=power"},
	} {
		code, body = t55DoGET(t, env.r, tc.url)
		if code != http.StatusOK {
			t.Fatalf("ELT 后 %s 返回 %d", tc.name, code)
		}
		data = t55DataMap(t, body, tc.name)
		if data["dataSource"] != "ads" {
			t.Fatalf("ELT 后 %s dataSource 期望 ads，实际 %v", tc.name, data["dataSource"])
		}
		asSum := t55SubMap(t, data, "adsAssessSummary")
		t55AssertNear(t, tc.name+" plantCount", t55Float(t, asSum, "plantCount"), 2, 0.001)
		t55AssertNear(t, tc.name+" avgCompositeScore", t55Float(t, asSum, "avgCompositeScore"), wantCompSum/2, 0.02)
		t55AssertNear(t, tc.name+" avgComplianceRate", t55Float(t, asSum, "avgComplianceRate"), wantComplianceSum/2, 0.02)
		t55AssertNear(t, tc.name+" avgDeviceRunRate", t55Float(t, asSum, "avgDeviceRunRate"), wantDevRunSum/2, 0.02)
		t55AssertNear(t, tc.name+" avgQualityScore", t55Float(t, asSum, "avgQualityScore"), wantQualitySum/2, 0.02)
		rankings, ok := asSum["rankings"].([]any)
		if !ok || len(rankings) != 2 {
			t.Fatalf("%s rankings 期望 2 条，实际 %#v", tc.name, asSum["rankings"])
		}
	}

	// 4. 厂级视角（仅厂站 1）：严格权限隔离，绝不泄漏二厂数据。
	env.userID = 2
	env.plantIDs = []uint{1}
	env.role = "plant_mgr"

	var p1Gov dataplatform.AdsGovReport
	var p1Ck dataplatform.AdsCockpitKpi
	var p1As dataplatform.AdsAssessScore
	if err := env.db.Where("plant_id = 1 AND month = ?", govMonth).First(&p1Gov).Error; err != nil {
		t.Fatalf("读取一厂 ads_gov_report 失败: %v", err)
	}
	if err := env.db.Where("plant_id = 1").First(&p1Ck).Error; err != nil {
		t.Fatalf("读取一厂 ads_cockpit_kpi 失败: %v", err)
	}
	if err := env.db.Where("plant_id = 1").Order("day DESC").First(&p1As).Error; err != nil {
		t.Fatalf("读取一厂 ads_assess_score 失败: %v", err)
	}

	// 4.1 跨厂显式查询必须 403
	if code, _ := t55DoGET(t, env.r, "/api/biz/t45-carbon/overview?plantId=2"); code != http.StatusForbidden {
		t.Fatalf("厂级用户跨厂访问双碳总览期望 403，实际 %d", code)
	}
	if code, _ := t55DoGET(t, env.r, "/api/biz/t48-budget-safety/overview?plantId=2"); code != http.StatusForbidden {
		t.Fatalf("厂级用户跨厂访问预算安全总览期望 403，实际 %d", code)
	}

	// 4.2 双碳总览仅含一厂
	code, body = t55DoGET(t, env.r, "/api/biz/t45-carbon/overview?month="+govMonth)
	if code != http.StatusOK {
		t.Fatalf("厂级双碳总览返回 %d", code)
	}
	carbonSum = t55SubMap(t, t55DataMap(t, body, "厂级双碳"), "adsCarbonSummary")
	t55AssertNear(t, "厂级双碳 plantCount", t55Float(t, carbonSum, "plantCount"), 1, 0.001)
	t55AssertNear(t, "厂级双碳 monthlyCarbonEmissionT", t55Float(t, carbonSum, "monthlyCarbonEmissionT"), p1Gov.TotalCarbonEmissionT, 0.02)
	t55AssertNear(t, "厂级双碳 dailyPowerKwh", t55Float(t, carbonSum, "dailyPowerKwh"), p1Ck.Power, 0.02)

	// 4.3 预算安全总览仅含一厂
	code, body = t55DoGET(t, env.r, "/api/biz/t48-budget-safety/overview")
	if code != http.StatusOK {
		t.Fatalf("厂级预算安全总览返回 %d", code)
	}
	costSum = t55SubMap(t, t55DataMap(t, body, "厂级预算安全"), "adsCostSummary")
	t55AssertNear(t, "厂级成本 plantCount", t55Float(t, costSum, "plantCount"), 1, 0.001)
	t55AssertNear(t, "厂级成本 totalInflow", t55Float(t, costSum, "totalInflow"), p1Ck.Inflow, 0.02)
	t55AssertNear(t, "厂级成本 totalPower", t55Float(t, costSum, "totalPower"), p1Ck.Power, 0.02)

	// 4.4 经营详情与对标考核仅含一厂
	for _, tc := range []struct {
		name string
		url  string
	}{
		{"厂级经营详情", "/api/cockpit/business/detail?preset=this_month"},
		{"厂级对标考核", "/api/cockpit/benchmark/ext?groupBy=process&metric=power"},
	} {
		code, body = t55DoGET(t, env.r, tc.url)
		if code != http.StatusOK {
			t.Fatalf("%s 返回 %d", tc.name, code)
		}
		asSum := t55SubMap(t, t55DataMap(t, body, tc.name), "adsAssessSummary")
		t55AssertNear(t, tc.name+" plantCount", t55Float(t, asSum, "plantCount"), 1, 0.001)
		t55AssertNear(t, tc.name+" avgDeviceRunRate", t55Float(t, asSum, "avgDeviceRunRate"), p1As.DeviceRunRate, 0.02)
		rankings, ok := asSum["rankings"].([]any)
		if !ok || len(rankings) != 1 {
			t.Fatalf("%s rankings 期望仅 1 条（一厂），实际 %#v", tc.name, asSum["rankings"])
		}
		r0, _ := rankings[0].(map[string]any)
		t55AssertNear(t, tc.name+" ranking plantId", t55Float(t, r0, "plantId"), 1, 0.001)
	}
}
