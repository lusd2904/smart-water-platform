package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/config"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t47NewMemDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:t47_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// 1. 空库 / 0 行厂站调用 PolishT47DataSync 返回 nil 且不建表不写数
func TestT47DataSyncEmptyGuard(t *testing.T) {
	db := t47NewMemDB(t)
	if err := PolishT47DataSync(nil); err != nil {
		t.Fatalf("nil db should return nil, got %v", err)
	}
	if err := PolishT47DataSync(db); err != nil {
		t.Fatalf("empty db without plants table should return nil, got %v", err)
	}
	if db.Migrator().HasTable(&model.MetricPoint{}) || db.Migrator().HasTable(&T29b4MonthlyReport{}) {
		t.Fatalf("empty db guard must not create tables")
	}

	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT47DataSync(db); err != nil {
		t.Fatalf("0-row plants table should return nil, got %v", err)
	}
	if db.Migrator().HasTable(&BizDailyReport{}) || db.Migrator().HasTable("iot_point_latest") {
		t.Fatalf("0-row plants guard must not create tables")
	}
}

// 2. metric_points + biz_daily_reports + biz_lab_records + t29b4_monthly_reports + iot_point_latest 断流补齐与幂等
func TestT47DataSyncBackfillAndIdempotency(t *testing.T) {
	db := t47NewMemDB(t)
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.MetricDef{}, &model.MetricPoint{},
		&model.Alarm{}, &model.WorkOrder{},
		&BizDailyReport{}, &BizLabRecord{}, &T29b4MonthlyReport{},
		&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &t29i7IotPointLatest{},
	); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "平江厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "金湖厂", Type: "plant"},
	}
	db.Create(&orgs)
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江污水处理厂", ShortName: "平江厂", Capacity: 12},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "金湖污水处理厂", ShortName: "金湖厂", Capacity: 20},
	}
	db.Create(&plants)
	for _, code := range []string{"inflow", "power", "pac", "carbon", "sludge", "cod_out", "nh3_out", "tn_out", "tp_out"} {
		db.Create(&model.MetricDef{Code: code, Name: code, Unit: "", Agg: "sum"})
	}

	now := time.Now()
	nowHour := now.Truncate(time.Hour)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := todayStart.AddDate(0, 0, -1)
	threeDaysAgo := todayStart.AddDate(0, 0, -3)

	// 制造断流：只写入 3 天前的 24 小时数据
	var seedPts []model.MetricPoint
	for h := 0; h < 24; h++ {
		ts := threeDaysAgo.Add(time.Duration(h) * time.Hour)
		seedPts = append(seedPts,
			model.MetricPoint{PlantID: 1, Code: "inflow", TS: ts, Value: 4100},
			model.MetricPoint{PlantID: 1, Code: "power", TS: ts, Value: 1220},
			model.MetricPoint{PlantID: 1, Code: "cod_out", TS: ts, Value: 17.5},
			model.MetricPoint{PlantID: 2, Code: "inflow", TS: ts, Value: 6800},
			model.MetricPoint{PlantID: 2, Code: "power", TS: ts, Value: 1980},
		)
	}
	db.Create(&seedPts)
	db.Create(&BizDailyReport{PlantID: 1, Day: threeDaysAgo.Format("2006-01-02"), Inflow: 98400, Power: 29280, Pac: 1200, Carbon: 1400, Sludge: 18.5, Status: "approved"})
	db.Create(&BizLabRecord{PlantID: 1, Day: threeDaysAgo.Format("2006-01-02"), Code: "cod_out", Value: 17.2, Operator: "张化验"})
	// 插入一条无关噪声点位，验证 /api/dashboard/group 会过滤掉
	noiseVal := 99.9
	db.Create(&t29i7IotPointLatest{PointID: 101, PlantID: 1, PointCode: "P01-JC0001", IotCode: "SD-NOISE", PropCode: "level", Value: &noiseVal, Q: 0, DevTS: &now, RecvTS: now, Source: "mqtt", SampleSec: 60, QualityRun: 1})

	// 首次运行
	if err := PolishT47DataSync(db); err != nil {
		t.Fatalf("first PolishT47DataSync failed: %v", err)
	}
	var mpCnt1, dailyCnt1, labCnt1, monthlyCnt1, liveCnt1 int64
	db.Model(&model.MetricPoint{}).Count(&mpCnt1)
	db.Model(&BizDailyReport{}).Count(&dailyCnt1)
	db.Model(&BizLabRecord{}).Count(&labCnt1)
	db.Model(&T29b4MonthlyReport{}).Count(&monthlyCnt1)
	db.Model(&t29i7IotPointLatest{}).Where("point_id >= 900000").Count(&liveCnt1)

	// 二次运行验证完全幂等
	if err := PolishT47DataSync(db); err != nil {
		t.Fatalf("second PolishT47DataSync failed: %v", err)
	}
	var mpCnt2, dailyCnt2, labCnt2, monthlyCnt2, liveCnt2 int64
	db.Model(&model.MetricPoint{}).Count(&mpCnt2)
	db.Model(&BizDailyReport{}).Count(&dailyCnt2)
	db.Model(&BizLabRecord{}).Count(&labCnt2)
	db.Model(&T29b4MonthlyReport{}).Count(&monthlyCnt2)
	db.Model(&t29i7IotPointLatest{}).Where("point_id >= 900000").Count(&liveCnt2)

	if mpCnt1 != mpCnt2 || dailyCnt1 != dailyCnt2 || labCnt1 != labCnt2 || monthlyCnt1 != monthlyCnt2 || liveCnt1 != liveCnt2 {
		t.Fatalf("not idempotent: mp=%d/%d daily=%d/%d lab=%d/%d monthly=%d/%d live=%d/%d",
			mpCnt1, mpCnt2, dailyCnt1, dailyCnt2, labCnt1, labCnt2, monthlyCnt1, monthlyCnt2, liveCnt1, liveCnt2)
	}

	// 验证昨日 24/24 小时完整
	var ydPts []model.MetricPoint
	db.Where("plant_id = 1 AND code = 'inflow' AND ts >= ? AND ts < ?", yesterday, todayStart).Find(&ydPts)
	if len(ydPts) != 24 {
		t.Fatalf("expected 24 hourly points for yesterday, got %d", len(ydPts))
	}
	var ydSum float64
	for _, p := range ydPts {
		ydSum += p.Value
	}
	// 验证昨日日报与 metric_points 一本账
	var ydDaily BizDailyReport
	db.Where("plant_id = 1 AND day = ?", yesterday.Format("2006-01-02")).First(&ydDaily)
	if math.Abs(ydDaily.Inflow-t47RoundVal(ydSum, 2)) > 0.05 {
		t.Fatalf("daily report inflow %.2f != metric_points sum %.2f", ydDaily.Inflow, ydSum)
	}
	// 验证月报已生成
	if monthlyCnt1 == 0 {
		t.Fatalf("expected t29b4_monthly_reports to be populated")
	}
	// 验证 2 厂 × 6 项核心点位 = 12 条
	if liveCnt1 != 12 {
		t.Fatalf("expected 12 core live points (2 plants x 6 metrics), got %d", liveCnt1)
	}
	// 验证当前整点已补齐
	var curPt model.MetricPoint
	if err := db.Where("plant_id = 1 AND code = 'inflow' AND ts = ?", nowHour).First(&curPt).Error; err != nil {
		t.Fatalf("expected current hour metric_point %v to exist: %v", nowHour, err)
	}

	// 验证 /api/dashboard/group 6 项 live 全 measured 且不包含噪声点位 P01-JC0001
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/dashboard/group", nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1, 2}, Org: model.Org{Path: "/1/"}})
	(&H{DB: db, TS: ts.SQLStore{DB: db}}).groupDashboard(c)
	data := t29i13Data(t, w)
	live := data["live"].(map[string]any)
	for _, k := range []string{"inflow", "power", "cod", "nh3", "tn", "tp"} {
		m := live[k].(map[string]any)
		if m["source"] != "measured" || m["value"] == nil {
			t.Fatalf("live.%s expected measured, got %+v", k, m)
		}
	}
	for _, raw := range live["points"].([]any) {
		pm := raw.(map[string]any)
		if pm["pointCode"] == "P01-JC0001" {
			t.Fatalf("noise point P01-JC0001 must be filtered out of live.points")
		}
	}
	// 验证多厂 inflow 求和（> 单厂约 4100）
	inflowAgg := live["inflow"].(map[string]any)["value"].(float64)
	if inflowAgg < 9000 {
		t.Fatalf("expected summed multi-plant inflow > 9000, got %v", inflowAgg)
	}
}

// 3. AI 问数昨日不足 20 小时返回残缺提示 + 双碳提问查 t45_carbon_inventories
func TestT47AIIncompleteDayAndCarbonAsk(t *testing.T) {
	db := t47NewMemDB(t)
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.MetricDef{}, &model.MetricPoint{},
		&T45CarbonInventory{}, &T45GreenEnergyLedger{},
	); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"})
	db.Create(&model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "平江厂", Type: "plant"})
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江污水处理厂", ShortName: "平江厂", Capacity: 12})
	db.Create(&model.MetricDef{Code: "power", Name: "用电量", Unit: "kWh", Agg: "sum", Synonyms: "电量,耗电量"})
	db.Create(&model.MetricDef{Code: "inflow", Name: "进水量", Unit: "m³", Agg: "sum", Synonyms: "水量,处理水量"})

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	// 故意只写昨日 8 小时数据（< 20 小时）
	for h := 0; h < 8; h++ {
		db.Create(&model.MetricPoint{PlantID: 1, Code: "power", TS: yesterday.Add(time.Duration(h) * time.Hour), Value: 1200})
	}
	month := now.Format("2006-01")
	db.Create(&T45CarbonInventory{
		InvCode: "INV-T47-1", PlantID: 1, Month: month,
		InflowWanM3: 185.0, PowerKwh: 545000,
		DirectCh4Tco2e: 80.5, DirectN2oTco2e: 110.2,
		IndirectPowerTco2e: 310.8, IndirectChemTco2e: 48.5,
		GrossTco2e: 550.0, GreenOffsetTco2e: 120.0, NetTco2e: 430.0,
		IntensityKgPerM3: 0.2324, NeutralityPct: 21.82, Status: "certified",
	})
	db.Create(&T45GreenEnergyLedger{
		LedgerCode: "GRN-T47-1", PlantID: 1, Month: month, SourceType: "pv",
		InstalledKw: 2000, GeneratedKwh: 210400, AvoidedTco2e: 120.0,
		CertNo: "SZ-GEC-T47", Verified: true, Status: "verified",
	})

	h := &H{DB: db, TS: ts.SQLStore{DB: db}, AI: ai.New(config.Config{LLMDisplayName: "rule-test"})}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}, Org: model.Org{Path: "/1/2/"}})
		c.Next()
	})
	r.POST("/api/ai/ask", h.aiAsk)

	postAsk := func(q string) map[string]any {
		buf, _ := json.Marshal(map[string]string{"question": q})
		req := httptest.NewRequest(http.MethodPost, "/api/ai/ask", bytes.NewReader(buf))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("ai/ask failed %d: %s", w.Code, w.Body.String())
		}
		var env struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data
	}

	// 昨日残缺日提示
	incomplete := postAsk("平江厂昨天用电量累计")
	ans := fmt.Sprint(incomplete["answer"])
	if !strings.Contains(ans, "8/24 小时数据") {
		t.Fatalf("expected incomplete day warning in answer, got: %s", ans)
	}
	if !strings.Contains(fmt.Sprint(incomplete["advice"]), "8/24 小时数据") {
		t.Fatalf("expected incomplete day warning in advice, got: %v", incomplete["advice"])
	}

	// 双碳提问直查实盘表
	carbon := postAsk("本月双碳碳排放和绿电抵扣情况")
	if carbon["mode"] != "carbon_ledger" {
		t.Fatalf("expected carbon_ledger mode, got %v", carbon["mode"])
	}
	if !strings.Contains(fmt.Sprint(carbon["dataSource"]), "t45_carbon_inventories") {
		t.Fatalf("expected t45_carbon_inventories in dataSource, got %v", carbon["dataSource"])
	}
	if !strings.Contains(fmt.Sprint(carbon["answer"]), "550.00 tCO2e") || !strings.Contains(fmt.Sprint(carbon["answer"]), "120.00 tCO2e") {
		t.Fatalf("unexpected carbon answer: %s", carbon["answer"])
	}
}

// 4. 排水排除 kind='iot' 占位点后的在线率口径 + flow/gas/rain/quality 保活后在线率 93%~97%
func TestT47DrainageOnlineRateExcludesIoTPlaceholder(t *testing.T) {
	db := polishDrainageFullTestDB(t)
	o := model.Org{Code: "P1", Name: "平江厂", Type: "plant", Path: "/1/2/"}
	db.Create(&o)
	p := model.Plant{OrgID: o.ID, Name: "平江污水厂", ShortName: "平江厂", Capacity: 12}
	db.Create(&p)
	z := model.DrainZone{PlantID: p.ID, Code: "Z1", Name: "片区1", AreaKm2: 10}
	db.Create(&z)
	mh := model.Manhole{PlantID: p.ID, ZoneID: z.ID, Code: "MH1", Depth: 3.0}
	db.Create(&mh)
	db.Create(&model.PipeSegment{PlantID: p.ID, ZoneID: z.ID, Code: "SEG1", Diameter: 800})
	ps := model.PumpStation{PlantID: p.ID, ZoneID: z.ID, Code: "BZ1", Name: "泵站1", Kind: "sewage", Capacity: 2000, Status: "running"}
	db.Create(&ps)

	// 100 个占位 iot 点 + 40 个真实排水监测点（含 level/flow/gas/rain/quality）
	for i := 0; i < 100; i++ {
		db.Create(&model.MonitorPoint{PlantID: p.ID, Code: fmt.Sprintf("IOT-%03d", i), Kind: "iot", Target: "device", TargetID: uint(i + 1), Online: false})
	}
	for i := 0; i < 10; i++ {
		db.Create(&model.MonitorPoint{PlantID: p.ID, Code: fmt.Sprintf("LV-%02d", i), Kind: "level", Target: "manhole", TargetID: mh.ID, Unit: "m", Limit: 2.4, Online: true})
		db.Create(&model.MonitorPoint{PlantID: p.ID, Code: fmt.Sprintf("FL-%02d", i), Kind: "flow", Target: "manhole", TargetID: mh.ID, Unit: "m3/h", Online: true})
		db.Create(&model.MonitorPoint{PlantID: p.ID, Code: fmt.Sprintf("GS-%02d", i), Kind: "gas", Target: "pump", TargetID: ps.ID, Unit: "ppm", Limit: 10, Online: true})
		db.Create(&model.MonitorPoint{PlantID: p.ID, Code: fmt.Sprintf("RN-%02d", i), Kind: "rain", Target: "river", TargetID: z.ID, Unit: "mm/h", Online: true})
	}

	if err := PolishDrainageDemoData(db); err != nil {
		t.Fatal(err)
	}
	// 再次执行验证幂等
	if err := PolishDrainageDemoData(db); err != nil {
		t.Fatal(err)
	}

	h := &H{DB: db}
	twin := polishDrainageGet(t, []uint{p.ID}, h.drTwinSituation, "/api/drainage/twin/situation")
	online := twin["onlineRate"].(map[string]any)
	if int(online["excludedPlaceholder"].(float64)) != 100 {
		t.Fatalf("expected 100 excludedPlaceholder, got %v", online["excludedPlaceholder"])
	}
	// 40 原始真实点 + 3 个泵站电表点 = 43
	if int(online["total"].(float64)) != 43 {
		t.Fatalf("expected 43 real drainage points (excluding 100 iot), got %v", online["total"])
	}
	rate := online["rate"].(float64)
	if rate < 93.0 || rate > 97.0 {
		t.Fatalf("expected real drainage online rate in [93, 97], got %.2f%%", rate)
	}
	for _, raw := range online["byKind"].([]any) {
		if raw.(map[string]any)["k"] == "iot" {
			t.Fatalf("iot placeholder must not appear in byKind")
		}
	}
}

// 5. 排污许可 8 厂配额与产能正比 + 执行报告负荷 <= 100% + 平江上月三表一致 + 供水总览 isDemo/flowNow
func TestT47EnvCarbonOneLedgerAndSupplyConsistency(t *testing.T) {
	db := t47NewMemDB(t)
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &T29b4MonthlyReport{},
		&SupPlant{}, &SupSource{}, &SupDma{}, &SupPumphouse{}, &SupQualityPoint{}, &SupLeakOrder{}, &SupDailyMeter{},
	); err != nil {
		t.Fatal(err)
	}
	caps := []float64{12, 20, 5, 8, 15, 6, 10, 4}
	names := []string{"平江", "金湖", "虎丘", "阳澄", "相城", "吴江", "太湖", "姑苏"}
	for i, cap := range caps {
		db.Create(&model.Org{Base: model.Base{ID: uint(i + 2)}, Path: fmt.Sprintf("/1/%d/", i+2), Code: fmt.Sprintf("P%d", i+1), Name: names[i] + "厂", Type: "plant"})
		db.Create(&model.Plant{Base: model.Base{ID: uint(i + 1)}, OrgID: uint(i + 2), Name: names[i] + "污水处理厂", ShortName: names[i] + "厂", Capacity: cap})
	}

	now := bizNow()
	prevMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc).AddDate(0, -1, 0).Format("2006-01")
	pjPrevInflowM3 := 2985000.0 // ~9.95万/日 × 30 天 = 82.9% 负荷
	pjPrevPower := 885000.0
	db.Create(&T29b4MonthlyReport{
		PlantID: 1, Month: prevMonth,
		InflowTotal: &pjPrevInflowM3, PowerTotal: &pjPrevPower,
		DailyCount: 30, ApprovedDaily: 30, Status: "approved", Source: "measured", IsDemo: true,
	})

	if err := PolishT45EnvPermitDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishT45CarbonDemoData(db); err != nil {
		t.Fatal(err)
	}

	// 验证 8 张排污许可证配额按厂站实际执行标准与产能严格正比（特标 COD=30、一级A COD=50）
	var permits []T45EnvPermit
	db.Order("plant_id ASC").Find(&permits)
	if len(permits) != 8 {
		t.Fatalf("expected 8 permits, got %d", len(permits))
	}
	for i, pm := range permits {
		prof := resolveWwtpStdProfile(model.Plant{Name: names[i] + "污水处理厂", ShortName: names[i] + "厂"})
		wantCod := math.Round(caps[i]*3.65*prof.codDaily*10) / 10
		if math.Abs(pm.AnnualCodLimitT-wantCod) > 0.1 {
			t.Fatalf("plant %d (cap %.0f, std %s) annualCodLimitT = %.1f, want %.1f", pm.PlantID, caps[i], prof.stdName, pm.AnnualCodLimitT, wantCod)
		}
		if pm.StandardName != prof.stdName {
			t.Fatalf("plant %d standardName = %s, want %s", pm.PlantID, pm.StandardName, prof.stdName)
		}
		if i == 0 && math.Abs(pm.AnnualCodLimitT-1314.0) > 0.1 {
			t.Fatalf("pingjiang COD limit = %.1f, want 1314.0", pm.AnnualCodLimitT)
		}
		if i == 1 && math.Abs(pm.AnnualCodLimitT-2190.0) > 0.1 {
			t.Fatalf("jinhu COD limit = %.1f, want 2190.0", pm.AnnualCodLimitT)
		}
		if i == 2 && math.Abs(pm.AnnualCodLimitT-912.5) > 0.1 {
			t.Fatalf("huqiu (一级A) COD limit = %.1f, want 912.5", pm.AnnualCodLimitT)
		}
	}

	// 验证执行报告负荷 <= 100% 且 QuotaUsePct 数学自洽
	var rpts []T45EnvExecReport
	db.Order("report_code ASC").Find(&rpts)
	for _, r := range rpts {
		var pm T45EnvPermit
		db.First(&pm, r.PermitID)
		wantPct := t45EnvQuotaPct(r.ActualCodT, pm.AnnualCodLimitT, t45EnvPeriodFactor(r.PeriodType))
		if math.Abs(r.QuotaUsePct-wantPct) > 0.05 {
			t.Fatalf("%s quotaUsePct mismatch: got %.2f want %.2f", r.ReportCode, r.QuotaUsePct, wantPct)
		}
		if r.PeriodType == "monthly" {
			days := 30.0
			if r.PeriodLabel == now.Format("2006-01") {
				days = math.Max(1, float64(now.Day()-1))
			}
			cap := caps[r.PlantID-1]
			load := r.InflowWanM3 / (cap * days)
			if load > 1.0 {
				t.Fatalf("%s load %.2f exceeds 100%% (inflow=%.2f, cap=%.0f, days=%.0f)", r.ReportCode, load*100, r.InflowWanM3, cap, days)
			}
		}
	}

	// 验证平江上月水量在 月报 / 排污报告 / 双碳盘查 三表一致
	var pjEnv T45EnvExecReport
	db.Where("report_code = ?", "RPT-202611-PJ").First(&pjEnv)
	var pjCarbon T45CarbonInventory
	db.Where("inv_code = ?", "INV-202611-PJ").First(&pjCarbon)
	wantWan := 298.5
	if math.Abs(pjEnv.InflowWanM3-wantWan) > 0.01 || math.Abs(pjCarbon.InflowWanM3-wantWan) > 0.01 {
		t.Fatalf("three-table mismatch for pingjiang %s: monthly=%.2f env=%.2f carbon=%.2f",
			prevMonth, wantWan, pjEnv.InflowWanM3, pjCarbon.InflowWanM3)
	}

	// 验证双碳数学闭环
	if math.Abs((pjCarbon.DirectCh4Tco2e+pjCarbon.DirectN2oTco2e+pjCarbon.IndirectPowerTco2e+pjCarbon.IndirectChemTco2e)-pjCarbon.GrossTco2e) > 0.01 {
		t.Fatalf("gross carbon mismatch: %+v", pjCarbon)
	}
	if math.Abs((pjCarbon.GrossTco2e-pjCarbon.GreenOffsetTco2e)-pjCarbon.NetTco2e) > 0.01 {
		t.Fatalf("net carbon mismatch: %+v", pjCarbon)
	}

	// 验证供水总览 kpi.isDemo == dataMeta.isDemo
	db.Create(&SupDailyMeter{PlantID: 1, OrgPath: "/1/2/", StatDate: now.AddDate(0, 0, -1).Format("2006-01-02"), SupplyWanM3: 10.5, SalesWanM3: 9.2, IsDemo: true, Source: "demo"})
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/supply/overview", nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}, Org: model.Org{Path: "/1/2/", Name: "平江厂", Type: "plant"}})
	(&H{DB: db}).supOverview(c)
	if w.Code != http.StatusOK {
		t.Fatalf("supOverview failed %d: %s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	kpi := env.Data["kpi"].(map[string]any)
	dm := env.Data["dataMeta"].(map[string]any)
	if kpi["isDemo"] != dm["isDemo"] || kpi["isDemo"] != true {
		t.Fatalf("supOverview isDemo mismatch: kpi=%v dataMeta=%v", kpi["isDemo"], dm["isDemo"])
	}
}
