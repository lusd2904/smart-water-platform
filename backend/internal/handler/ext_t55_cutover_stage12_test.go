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
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t55OpenCutoverTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:t55cutover_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&DpAsset{}, &DpRule{}, &DpScore{}, &DpIssue{}, &DpMetricJob{}, &DpJob{},
		&T50GovReportPackage{}, &T50CarbonAsset{}, &T50EsgSnapshot{}, &T50HseRiskPoint{}, &T50SafetyStdEval{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("迁移基础与业务测试表失败: %v", err)
	}
	if err := dataplatform.AutoMigrate(db); err != nil {
		t.Fatalf("迁移 dataplatform 数仓表失败: %v", err)
	}
	return db
}

type t55OdsPlantDayExpect struct {
	inflow float64
	power  float64
	pac    float64
	carbon float64
	sludge float64
	codOut float64
	nh3Out float64
	tnOut  float64
	tpOut  float64
}

func t55SeedRealODS(t *testing.T, db *gorm.DB, plant1ID, plant2ID uint) (latestDay string, latestMonth string, expectByPlant map[uint]t55OdsPlantDayExpect, dayTotals map[string][2]float64) {
	t.Helper()
	day1 := time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 12, 0, 0, 0, 0, time.Local)
	latestDay = "2026-12-12"
	latestMonth = "2026-12"

	// 2 个厂站、2 天（每天 2 个采样时刻）真实 ODS 指标，便于人工精确核对。
	type sampleCfg struct {
		plantID uint
		day     time.Time
		dayStr  string
		hour    int
		inflow  float64
		power   float64
		pac     float64
		carbon  float64
		sludge  float64
		codOut  float64
		nh3Out  float64
		tnOut   float64
		tpOut   float64
	}
	samples := []sampleCfg{
		{plant1ID, day1, "2026-12-11", 8, 5000, 1500, 20, 30, 4.0, 14.0, 0.50, 6.0, 0.15},
		{plant1ID, day1, "2026-12-11", 20, 5200, 1560, 22, 32, 4.2, 16.0, 0.60, 6.4, 0.17},
		{plant1ID, day2, "2026-12-12", 8, 6000, 1800, 25, 35, 5.0, 12.0, 0.40, 5.5, 0.12},
		{plant1ID, day2, "2026-12-12", 20, 4000, 1200, 15, 25, 3.0, 16.0, 0.60, 6.5, 0.18},

		{plant2ID, day1, "2026-12-11", 8, 3000, 960, 12, 18, 2.5, 18.0, 0.70, 7.0, 0.20},
		{plant2ID, day1, "2026-12-11", 20, 3200, 1024, 14, 20, 2.7, 20.0, 0.80, 7.4, 0.22},
		{plant2ID, day2, "2026-12-12", 8, 3500, 1050, 18, 22, 3.5, 18.0, 0.70, 7.2, 0.20},
		{plant2ID, day2, "2026-12-12", 20, 2500, 750, 12, 18, 2.5, 20.0, 0.90, 7.8, 0.24},
	}

	var pts []model.MetricPoint
	dayTotals = make(map[string][2]float64)
	for _, s := range samples {
		tsVal := s.day.Add(time.Duration(s.hour) * time.Hour)
		pts = append(pts,
			model.MetricPoint{PlantID: s.plantID, Code: "inflow", TS: tsVal, Value: s.inflow},
			model.MetricPoint{PlantID: s.plantID, Code: "power", TS: tsVal, Value: s.power},
			model.MetricPoint{PlantID: s.plantID, Code: "pac", TS: tsVal, Value: s.pac},
			model.MetricPoint{PlantID: s.plantID, Code: "carbon", TS: tsVal, Value: s.carbon},
			model.MetricPoint{PlantID: s.plantID, Code: "sludge", TS: tsVal, Value: s.sludge},
			model.MetricPoint{PlantID: s.plantID, Code: "cod_in", TS: tsVal, Value: 260},
			model.MetricPoint{PlantID: s.plantID, Code: "nh3_in", TS: tsVal, Value: 28},
			model.MetricPoint{PlantID: s.plantID, Code: "tn_in", TS: tsVal, Value: 36},
			model.MetricPoint{PlantID: s.plantID, Code: "tp_in", TS: tsVal, Value: 4.0},
			model.MetricPoint{PlantID: s.plantID, Code: "cod_out", TS: tsVal, Value: s.codOut},
			model.MetricPoint{PlantID: s.plantID, Code: "nh3_out", TS: tsVal, Value: s.nh3Out},
			model.MetricPoint{PlantID: s.plantID, Code: "tn_out", TS: tsVal, Value: s.tnOut},
			model.MetricPoint{PlantID: s.plantID, Code: "tp_out", TS: tsVal, Value: s.tpOut},
			model.MetricPoint{PlantID: s.plantID, Code: "do_avg", TS: tsVal, Value: 2.2},
			model.MetricPoint{PlantID: s.plantID, Code: "mlss", TS: tsVal, Value: 3600},
		)
		cur := dayTotals[s.dayStr]
		cur[0] += s.inflow
		cur[1] += s.power
		dayTotals[s.dayStr] = cur
	}
	if err := db.CreateInBatches(&pts, 200).Error; err != nil {
		t.Fatalf("写入真实 ODS metric_points 失败: %v", err)
	}

	devs := []model.Device{
		{PlantID: plant1ID, Code: "T55-D1", Name: "一厂1#风机", Status: "running"},
		{PlantID: plant2ID, Code: "T55-D2", Name: "二厂1#提升泵", Status: "running"},
	}
	if err := db.Create(&devs).Error; err != nil {
		t.Fatalf("写入测试设备失败: %v", err)
	}

	alarms := []model.Alarm{
		{Base: model.Base{CreatedAt: day2.Add(9 * time.Hour)}, PlantID: plant1ID, Level: 1, Source: "ai", Title: "AI出水预警", Status: "open"},
		{Base: model.Base{CreatedAt: day2.Add(11 * time.Hour)}, PlantID: plant2ID, Level: 2, Source: "rule", Title: "液位高报", Status: "open"},
		{Base: model.Base{CreatedAt: day1.Add(12 * time.Hour)}, PlantID: plant1ID, Level: 3, Source: "rule", Title: "已关闭告警", Status: "closed"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatalf("写入测试告警失败: %v", err)
	}

	wos := []model.WorkOrder{
		{Base: model.Base{CreatedAt: day2.Add(10 * time.Hour)}, Code: "T55-WO-1", PlantID: plant1ID, Type: "维修", Title: "检查鼓风机", Status: "pending"},
		{Base: model.Base{CreatedAt: day1.Add(15 * time.Hour)}, Code: "T55-WO-2", PlantID: plant2ID, Type: "巡检", Title: "已完成巡检", Status: "done"},
	}
	if err := db.Create(&wos).Error; err != nil {
		t.Fatalf("写入测试工单失败: %v", err)
	}

	expectByPlant = map[uint]t55OdsPlantDayExpect{
		plant1ID: {inflow: 10000, power: 3000, pac: 40, carbon: 60, sludge: 8.0, codOut: 14.0, nh3Out: 0.50, tnOut: 6.0, tpOut: 0.15},
		plant2ID: {inflow: 6000, power: 1800, pac: 30, carbon: 40, sludge: 6.0, codOut: 19.0, nh3Out: 0.80, tnOut: 7.5, tpOut: 0.22},
	}
	return latestDay, latestMonth, expectByPlant, dayTotals
}

func t55AssertNear(t *testing.T, label string, got, want, eps float64) {
	t.Helper()
	if math.Abs(got-want) > eps {
		t.Fatalf("%s 数值不符：实际 %.4f，期望 %.4f（允许误差 %.4f）", label, got, want, eps)
	}
}

func TestT55GroupDashboardCutoverToADS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t55OpenCutoverTestDB(t)

	orgGrp := model.Org{Base: model.Base{ID: 1}, Name: "水务集团", Code: "T55G", Type: "group", Path: "/1/"}
	orgP1 := model.Org{Base: model.Base{ID: 2}, Name: "第一净化厂组织", Code: "T55P1", Type: "plant", ParentID: 1, Path: "/1/2/"}
	orgP2 := model.Org{Base: model.Base{ID: 3}, Name: "第二净化厂组织", Code: "T55P2", Type: "plant", ParentID: 1, Path: "/1/3/"}
	for _, o := range []model.Org{orgGrp, orgP1, orgP2} {
		if err := db.Create(&o).Error; err != nil {
			t.Fatalf("创建组织失败: %v", err)
		}
	}
	p1 := model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "第一净化厂", ShortName: "一厂", Capacity: 10, BizType: "wwtp", Status: "online"}
	p2 := model.Plant{Base: model.Base{ID: 2}, OrgID: 3, Name: "第二净化厂", ShortName: "二厂", Capacity: 6, BizType: "wwtp", Status: "online"}
	for _, p := range []model.Plant{p1, p2} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("创建厂站失败: %v", err)
		}
	}
	defs := []model.MetricDef{
		{Code: "inflow", Name: "进水量", Unit: "m³", Agg: "sum"},
		{Code: "power", Name: "用电量", Unit: "kWh", Agg: "sum"},
		{Code: "pac", Name: "PAC投加量", Unit: "kg", Agg: "sum"},
		{Code: "carbon", Name: "碳源投加量", Unit: "kg", Agg: "sum"},
		{Code: "sludge", Name: "污泥产量", Unit: "t", Agg: "sum"},
		{Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"},
		{Code: "nh3_out", Name: "出水氨氮", Unit: "mg/L", Agg: "avg"},
		{Code: "tn_out", Name: "出水总氮", Unit: "mg/L", Agg: "avg"},
		{Code: "tp_out", Name: "出水总磷", Unit: "mg/L", Agg: "avg"},
	}
	if err := db.Create(&defs).Error; err != nil {
		t.Fatalf("创建指标定义失败: %v", err)
	}

	cStore := cache.NewMemory()
	h := &H{DB: db, TS: ts.SQLStore{DB: db}, Cache: cStore}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   1,
			Role:     "admin",
			Org:      orgGrp,
			RootPath: orgGrp.Path,
			PlantIDs: []uint{p1.ID, p2.ID},
		})
		c.Next()
	})
	r.GET("/api/dashboard/group", h.groupDashboard)

	type dashResp struct {
		Code int `json:"code"`
		Data struct {
			DataSource        string         `json:"dataSource"`
			AdsAsOf           string         `json:"adsAsOf"`
			AdsQualityScore   *float64       `json:"adsQualityScore"`
			PlantCount        int            `json:"plantCount"`
			Capacity          float64        `json:"capacity"`
			OpenAlarms        int64          `json:"openAlarms"`
			AiAlarms          int64          `json:"aiAlarms"`
			PendingWorkOrders int64          `json:"pendingWorkOrders"`
			Yesterday         *dsl.Result    `json:"yesterday"`
			ByPlant           *dsl.Result    `json:"byPlant"`
			Trend             *dsl.Result    `json:"trend"`
			Plants            []any          `json:"plants"`
			PlantOrgs         []any          `json:"plantOrgs"`
			Live              map[string]any `json:"live"`
		} `json:"data"`
	}
	fetch := func() dashResp {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard/group", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("groupDashboard 返回 HTTP %d: %s", w.Code, w.Body.String())
		}
		var out dashResp
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("解析 groupDashboard 响应失败: %v", err)
		}
		if out.Code != 0 {
			t.Fatalf("groupDashboard 业务码非 0: %d (%s)", out.Code, w.Body.String())
		}
		return out
	}

	// 1. ELT 执行前：应走 ods_fallback 且无 adsAsOf / adsQualityScore。
	before := fetch()
	if before.Data.DataSource != "ods_fallback" {
		t.Fatalf("ELT 前 dataSource 期望 ods_fallback，实际 %q", before.Data.DataSource)
	}
	if before.Data.AdsAsOf != "" || before.Data.AdsQualityScore != nil {
		t.Fatalf("ELT 前不应返回 adsAsOf/adsQualityScore，实际 asOf=%q score=%v", before.Data.AdsAsOf, before.Data.AdsQualityScore)
	}

	// 2. 灌入真实 ODS 并执行 ELT（同时验证 Engine.Run 自动失效 dash: 缓存）。
	latestDay, _, expectByPlant, dayTotals := t55SeedRealODS(t, db, p1.ID, p2.ID)
	engine := &dataplatform.Engine{DB: db, Cache: cStore}
	run, err := engine.Run(context.Background(), "manual", 35)
	if err != nil || run.Status != "success" {
		t.Fatalf("ELT 执行失败: run=%+v err=%v", run, err)
	}

	// 3. ELT 执行后：应自动切至 ads，且所有结构与数值与真实 ODS 完全一致。
	after := fetch()
	if after.Data.DataSource != "ads" {
		t.Fatalf("ELT 后 dataSource 期望 ads，实际 %q", after.Data.DataSource)
	}
	if after.Data.AdsAsOf != latestDay {
		t.Fatalf("adsAsOf 期望 %q，实际 %q", latestDay, after.Data.AdsAsOf)
	}
	var adsRows []dataplatform.AdsCockpitKpi
	db.Order("plant_id ASC").Find(&adsRows)
	var qSum float64
	for _, ar := range adsRows {
		qSum += ar.DataQualityScore
	}
	wantQuality := math.Round(qSum/float64(len(adsRows))*10) / 10
	if after.Data.AdsQualityScore == nil {
		t.Fatalf("ELT 后 adsQualityScore 不应为空")
	}
	t55AssertNear(t, "adsQualityScore", *after.Data.AdsQualityScore, wantQuality, 0.01)

	// 核对既有实时字段完整性
	if after.Data.PlantCount != 2 || after.Data.OpenAlarms != 2 || after.Data.AiAlarms != 1 || after.Data.PendingWorkOrders != 1 {
		t.Fatalf("既有统计字段异常: plantCount=%d openAlarms=%d aiAlarms=%d pendingWO=%d",
			after.Data.PlantCount, after.Data.OpenAlarms, after.Data.AiAlarms, after.Data.PendingWorkOrders)
	}
	if len(after.Data.Plants) != 2 || len(after.Data.PlantOrgs) != 2 || after.Data.Live == nil {
		t.Fatalf("既有 plants/plantOrgs/live 字段缺失")
	}

	// 核对 yesterday 单行合计与 kwhPerKt
	if after.Data.Yesterday == nil || len(after.Data.Yesterday.Rows) != 1 {
		t.Fatalf("yesterday 结果结构异常: %+v", after.Data.Yesterday)
	}
	ydRow := after.Data.Yesterday.Rows[0]
	if ydRow["dim"] != "合计" {
		t.Fatalf("yesterday.dim 期望 '合计'，实际 %v", ydRow["dim"])
	}
	wantInflow := expectByPlant[p1.ID].inflow + expectByPlant[p2.ID].inflow
	wantPower := expectByPlant[p1.ID].power + expectByPlant[p2.ID].power
	wantPac := expectByPlant[p1.ID].pac + expectByPlant[p2.ID].pac
	wantCarbon := expectByPlant[p1.ID].carbon + expectByPlant[p2.ID].carbon
	wantSludge := expectByPlant[p1.ID].sludge + expectByPlant[p2.ID].sludge
	wantKwhPerKt := math.Round(wantPower/wantInflow*1_000_000) / 1000
	t55AssertNear(t, "yesterday.inflow", ydRow["inflow"].(float64), wantInflow, 0.01)
	t55AssertNear(t, "yesterday.power", ydRow["power"].(float64), wantPower, 0.01)
	t55AssertNear(t, "yesterday.pac", ydRow["pac"].(float64), wantPac, 0.01)
	t55AssertNear(t, "yesterday.carbon", ydRow["carbon"].(float64), wantCarbon, 0.01)
	t55AssertNear(t, "yesterday.sludge", ydRow["sludge"].(float64), wantSludge, 0.01)
	t55AssertNear(t, "yesterday.kwhPerKt", ydRow["kwhPerKt"].(float64), wantKwhPerKt, 0.001)

	// 核对 yesterday 列含 kwhPerKt 与核心指标列
	ydColSet := map[string]bool{}
	for _, col := range after.Data.Yesterday.Columns {
		ydColSet[col.Key] = true
	}
	for _, key := range []string{"dim", "inflow", "power", "pac", "carbon", "sludge", "kwhPerKt"} {
		if !ydColSet[key] {
			t.Fatalf("yesterday.columns 缺少列 %q", key)
		}
	}

	// 核对 byPlant 每厂数值
	if after.Data.ByPlant == nil || len(after.Data.ByPlant.Rows) != 2 {
		t.Fatalf("byPlant 期望 2 行，实际 %+v", after.Data.ByPlant)
	}
	bpByName := map[string]map[string]any{}
	for _, row := range after.Data.ByPlant.Rows {
		bpByName[row["dim"].(string)] = row
	}
	for pid, name := range map[uint]string{p1.ID: p1.Name, p2.ID: p2.Name} {
		row := bpByName[name]
		if row == nil {
			t.Fatalf("byPlant 缺少厂站 %q", name)
		}
		exp := expectByPlant[pid]
		t55AssertNear(t, name+".inflow", row["inflow"].(float64), exp.inflow, 0.01)
		t55AssertNear(t, name+".power", row["power"].(float64), exp.power, 0.01)
		t55AssertNear(t, name+".cod_out", row["cod_out"].(float64), exp.codOut, 0.01)
		t55AssertNear(t, name+".nh3_out", row["nh3_out"].(float64), exp.nh3Out, 0.01)
		t55AssertNear(t, name+".tn_out", row["tn_out"].(float64), exp.tnOut, 0.01)
		t55AssertNear(t, name+".tp_out", row["tp_out"].(float64), exp.tpOut, 0.01)
	}

	// 核对 trend 每日汇总
	if after.Data.Trend == nil || len(after.Data.Trend.Rows) != 2 {
		t.Fatalf("trend 期望 2 天汇总，实际 %+v", after.Data.Trend)
	}
	for _, row := range after.Data.Trend.Rows {
		day := row["dim"].(string)
		exp, ok := dayTotals[day]
		if !ok {
			t.Fatalf("trend 出现非预期日期 %q", day)
		}
		t55AssertNear(t, "trend["+day+"].inflow", row["inflow"].(float64), exp[0], 0.01)
		t55AssertNear(t, "trend["+day+"].power", row["power"].(float64), exp[1], 0.01)
	}
}

func TestT55GovEsgOverviewCutoverToADS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t55OpenCutoverTestDB(t)

	orgGrp := model.Org{Base: model.Base{ID: 1}, Name: "水务集团", Code: "T55GG", Type: "group", Path: "/1/"}
	orgP1 := model.Org{Base: model.Base{ID: 2}, Name: "一厂组织", Code: "T55GP1", Type: "plant", ParentID: 1, Path: "/1/2/"}
	orgP2 := model.Org{Base: model.Base{ID: 3}, Name: "二厂组织", Code: "T55GP2", Type: "plant", ParentID: 1, Path: "/1/3/"}
	for _, o := range []model.Org{orgGrp, orgP1, orgP2} {
		if err := db.Create(&o).Error; err != nil {
			t.Fatalf("创建组织失败: %v", err)
		}
	}
	p1 := model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "第一净化厂", ShortName: "一厂", Capacity: 10, BizType: "wwtp", Status: "online"}
	p2 := model.Plant{Base: model.Base{ID: 2}, OrgID: 3, Name: "第二净化厂", ShortName: "二厂", Capacity: 6, BizType: "wwtp", Status: "online"}
	for _, p := range []model.Plant{p1, p2} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("创建厂站失败: %v", err)
		}
	}

	cStore := cache.NewMemory()
	h := &H{DB: db, Cache: cStore}
	curScope := &mw.Scope{
		UserID:   1,
		Role:     "admin",
		Org:      orgGrp,
		RootPath: orgGrp.Path,
		PlantIDs: []uint{p1.ID, p2.ID},
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", curScope)
		c.Next()
	})
	r.GET("/api/biz/t50-gov-hse-esg/overview", h.t50GovEsgOverview)

	type govSummary struct {
		Month                string  `json:"month"`
		PlantCount           int     `json:"plantCount"`
		TotalInflowKt        float64 `json:"totalInflowKt"`
		TotalPowerMwh        float64 `json:"totalPowerMwh"`
		TotalSludgeT         float64 `json:"totalSludgeT"`
		TotalCarbonEmissionT float64 `json:"totalCarbonEmissionT"`
		AvgComplianceRate    float64 `json:"avgComplianceRate"`
		AvgQualityScore      float64 `json:"avgQualityScore"`
	}
	type overviewResp struct {
		Code int `json:"code"`
		Data struct {
			DataSource    string     `json:"dataSource"`
			AdsGovSummary govSummary `json:"adsGovSummary"`
			GovPkgCount   int        `json:"govPkgCount"`
			RiskCounts    gin.H      `json:"riskCounts"`
		} `json:"data"`
	}
	call := func(path string) (int, overviewResp) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		var out overviewResp
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	// 1. ELT 前：应返回 ods_fallback 与空安全 adsGovSummary（plantCount == 0）。
	code, before := call("/api/biz/t50-gov-hse-esg/overview")
	if code != http.StatusOK || before.Code != 0 {
		t.Fatalf("ELT 前 overview 返回异常: http=%d code=%d", code, before.Code)
	}
	if before.Data.DataSource != "ods_fallback" {
		t.Fatalf("ELT 前 dataSource 期望 ods_fallback，实际 %q", before.Data.DataSource)
	}
	if before.Data.AdsGovSummary.PlantCount != 0 {
		t.Fatalf("ELT 前 adsGovSummary.plantCount 期望 0，实际 %d", before.Data.AdsGovSummary.PlantCount)
	}
	if before.Data.RiskCounts == nil {
		t.Fatalf("既有字段 riskCounts 不应丢失")
	}

	// 2. 灌入真实 ODS 并执行 ELT。
	_, latestMonth, _, _ := t55SeedRealODS(t, db, p1.ID, p2.ID)
	engine := &dataplatform.Engine{DB: db, Cache: cStore}
	run, err := engine.Run(context.Background(), "manual", 35)
	if err != nil || run.Status != "success" {
		t.Fatalf("ELT 执行失败: run=%+v err=%v", run, err)
	}

	// 查询 ADS 物理表基准值用于精确核对。
	var allGov []dataplatform.AdsGovReport
	db.Where("month = ?", latestMonth).Order("plant_id ASC").Find(&allGov)
	if len(allGov) != 2 {
		t.Fatalf("ads_gov_report 期望 2 条月度记录，实际 %d", len(allGov))
	}
	grpInflow := t50GovEsgRound2(allGov[0].TotalInflowKt + allGov[1].TotalInflowKt)
	grpPower := t50GovEsgRound2(allGov[0].TotalPowerMwh + allGov[1].TotalPowerMwh)
	grpSludge := t50GovEsgRound2(allGov[0].TotalSludgeT + allGov[1].TotalSludgeT)
	grpCarbon := math.Round((allGov[0].TotalCarbonEmissionT+allGov[1].TotalCarbonEmissionT)*1000) / 1000

	// 3. 集团视角：可见两厂汇总。
	code, grpRes := call("/api/biz/t50-gov-hse-esg/overview")
	if code != http.StatusOK || grpRes.Data.DataSource != "ads" {
		t.Fatalf("集团视角期望 HTTP 200 且 dataSource=ads，实际 http=%d ds=%q", code, grpRes.Data.DataSource)
	}
	gs := grpRes.Data.AdsGovSummary
	if gs.Month != latestMonth || gs.PlantCount != 2 {
		t.Fatalf("集团视角 adsGovSummary 期望 month=%s plantCount=2，实际 %+v", latestMonth, gs)
	}
	t55AssertNear(t, "grp.totalInflowKt", gs.TotalInflowKt, grpInflow, 0.01)
	t55AssertNear(t, "grp.totalPowerMwh", gs.TotalPowerMwh, grpPower, 0.01)
	t55AssertNear(t, "grp.totalSludgeT", gs.TotalSludgeT, grpSludge, 0.01)
	t55AssertNear(t, "grp.totalCarbonEmissionT", gs.TotalCarbonEmissionT, grpCarbon, 0.001)

	// 4. 厂级用户视角（仅授权一厂）：严格隔离，仅含一厂汇总。
	curScope = &mw.Scope{
		UserID:   2,
		Role:     "plant_mgr",
		Org:      orgP1,
		RootPath: orgP1.Path,
		PlantIDs: []uint{p1.ID},
	}
	code, p1Res := call("/api/biz/t50-gov-hse-esg/overview")
	if code != http.StatusOK || p1Res.Data.DataSource != "ads" {
		t.Fatalf("厂级视角期望 HTTP 200 且 dataSource=ads，实际 http=%d ds=%q", code, p1Res.Data.DataSource)
	}
	ps := p1Res.Data.AdsGovSummary
	if ps.Month != latestMonth || ps.PlantCount != 1 {
		t.Fatalf("厂级视角 adsGovSummary 期望 month=%s plantCount=1，实际 %+v", latestMonth, ps)
	}
	t55AssertNear(t, "p1.totalInflowKt", ps.TotalInflowKt, allGov[0].TotalInflowKt, 0.01)
	t55AssertNear(t, "p1.totalPowerMwh", ps.TotalPowerMwh, allGov[0].TotalPowerMwh, 0.01)
	t55AssertNear(t, "p1.totalSludgeT", ps.TotalSludgeT, allGov[0].TotalSludgeT, 0.01)
	t55AssertNear(t, "p1.totalCarbonEmissionT", ps.TotalCarbonEmissionT, allGov[0].TotalCarbonEmissionT, 0.001)
	if ps.TotalInflowKt >= gs.TotalInflowKt {
		t.Fatalf("厂级权限隔离失效：一厂水量 %.2f 不应大于等于集团水量 %.2f", ps.TotalInflowKt, gs.TotalInflowKt)
	}

	// 5. 厂级用户尝试越权查询二厂：应返回 403。
	code, _ = call("/api/biz/t50-gov-hse-esg/overview?plantId=2")
	if code != http.StatusForbidden {
		t.Fatalf("厂级用户越权查询二厂期望 HTTP 403，实际 %d", code)
	}
}
