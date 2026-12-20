package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t51TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	return db
}

func t51SeedBaseOrgsPlants(t *testing.T, db *gorm.DB) (model.Org, []model.Plant) {
	t.Helper()
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}); err != nil {
		t.Fatalf("automigrate base: %v", err)
	}
	grp := model.Org{Code: "G-SZ", Name: "苏水环境集团（演示）", Type: "group"}
	if err := db.Create(&grp).Error; err != nil {
		t.Fatal(err)
	}
	grp.Path = fmt.Sprintf("/%d/", grp.ID)
	db.Model(&grp).Update("path", grp.Path)

	rGS := model.Org{ParentID: grp.ID, Code: "R-GS", Name: "姑苏-相城区域", Type: "region", Sort: 1}
	rYQ := model.Org{ParentID: grp.ID, Code: "R-YQ", Name: "园区-吴中区域", Type: "region", Sort: 2}
	rWJ := model.Org{ParentID: grp.ID, Code: "R-WJ", Name: "吴江-高新区域", Type: "region", Sort: 3}
	for _, r := range []*model.Org{&rGS, &rYQ, &rWJ} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
		r.Path = grp.Path + fmt.Sprintf("%d/", r.ID)
		db.Model(r).Update("path", r.Path)
	}

	specs := []struct {
		parent  model.Org
		code    string
		name    string
		short   string
		cap     float64
		process string
		bizType string
	}{
		{rGS, "P-PJ", "平江水质净化厂", "平江厂", 12, "AAO_DEEP", ""},
		{rGS, "P-YC", "阳澄水质净化厂", "阳澄厂", 8, "MBR", ""},
		{rYQ, "P-JH", "金湖水质净化厂", "金湖厂", 20, "AAO_DEEP", ""},
	}
	var plants []model.Plant
	for i, sp := range specs {
		org := model.Org{ParentID: sp.parent.ID, Code: sp.code, Name: sp.name, Type: "plant", Sort: i}
		if err := db.Create(&org).Error; err != nil {
			t.Fatal(err)
		}
		org.Path = sp.parent.Path + fmt.Sprintf("%d/", org.ID)
		db.Model(&org).Update("path", org.Path)

		pl := model.Plant{
			OrgID:     org.ID,
			BizType:   sp.bizType,
			Name:      sp.name,
			ShortName: sp.short,
			Capacity:  sp.cap,
			Process:   sp.process,
			Standard:  "苏州特别排放限值",
			Status:    "running",
		}
		if err := db.Create(&pl).Error; err != nil {
			t.Fatal(err)
		}
		plants = append(plants, pl)
	}
	return grp, plants
}

func TestT51MasterEmptyGuard(t *testing.T) {
	if err := PolishT51MasterDataAndClean(nil); err != nil {
		t.Fatalf("nil db should return nil, got: %v", err)
	}

	dbNoTable := t51TestDB(t)
	if err := PolishT51MasterDataAndClean(dbNoTable); err != nil {
		t.Fatalf("db without plants table should return nil, got: %v", err)
	}
	if dbNoTable.Migrator().HasTable(&model.Plant{}) || dbNoTable.Migrator().HasTable(&model.Org{}) {
		t.Fatalf("empty guard violated: tables were created")
	}

	dbZero := t51TestDB(t)
	if err := dbZero.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51MasterDataAndClean(dbZero); err != nil {
		t.Fatalf("db with 0 plants should return nil, got: %v", err)
	}
	var cnt int64
	dbZero.Model(&model.Plant{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected 0 plants, got %d", cnt)
	}
}

func TestT51MasterPlantsAndIdempotency(t *testing.T) {
	db := t51TestDB(t)
	grp, wwtps := t51SeedBaseOrgsPlants(t, db)

	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatalf("second run failed: %v", err)
	}

	for _, w := range wwtps {
		var got model.Plant
		if err := db.First(&got, w.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.BizType != "wwtp" {
			t.Fatalf("expected plant %s biz_type=wwtp, got %q", got.Name, got.BizType)
		}
	}

	var totalPlants int64
	db.Model(&model.Plant{}).Count(&totalPlants)
	if totalPlants != 7 {
		t.Fatalf("expected 7 plants (3 wwtp + 4 new), got %d", totalPlants)
	}

	for _, sp := range t51McNewPlantSpecs {
		var org model.Org
		if err := db.Where("code = ?", sp.Code).First(&org).Error; err != nil {
			t.Fatalf("missing org %s: %v", sp.Code, err)
		}
		if !strings.HasPrefix(org.Path, grp.Path) || !strings.HasSuffix(org.Path, fmt.Sprintf("/%d/", org.ID)) {
			t.Fatalf("invalid org path for %s: %q (group=%q)", sp.Code, org.Path, grp.Path)
		}
		var pl model.Plant
		if err := db.Where("org_id = ?", org.ID).First(&pl).Error; err != nil {
			t.Fatalf("missing plant for org %s: %v", sp.Code, err)
		}
		if pl.Name != sp.Name || pl.ShortName != sp.ShortName || pl.BizType != sp.BizType || pl.Capacity != sp.Capacity || pl.Process != sp.Process {
			t.Fatalf("plant %s mismatch: %+v", sp.Code, pl)
		}
	}
}

func TestT51MasterPlantsFilterAndDashboard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t51TestDB(t)
	grp, wwtps := t51SeedBaseOrgsPlants(t, db)
	if err := db.AutoMigrate(&model.MetricDef{}, &model.MetricPoint{}, &model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}

	var allPlants []model.Plant
	db.Order("id ASC").Find(&allPlants)
	allIDs := make([]uint, 0, len(allPlants))
	for _, p := range allPlants {
		allIDs = append(allIDs, p.ID)
	}

	h := &H{DB: db, TS: ts.SQLStore{DB: db}}
	callPlants := func(query string) []model.Plant {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/plants"+query, nil)
		c.Set("sw.scope", &mw.Scope{Org: grp, RootPath: grp.Path, PlantIDs: allIDs})
		h.plants(c)
		if w.Code != 200 {
			t.Fatalf("GET /api/plants%s status=%d body=%s", query, w.Code, w.Body.String())
		}
		var out struct {
			Data []model.Plant `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data
	}

	if got := callPlants(""); len(got) != 7 {
		t.Fatalf("expected 7 plants with no filter, got %d", len(got))
	}
	if got := callPlants("?bizType=wwtp"); len(got) != 3 {
		t.Fatalf("expected 3 wwtp plants, got %d", len(got))
	}
	ws := callPlants("?bizType=water_supply")
	if len(ws) != 2 {
		t.Fatalf("expected 2 water_supply plants, got %d", len(ws))
	}
	for _, p := range ws {
		if p.Process == "" {
			t.Fatalf("expected non-empty Chinese process for %s", p.Name)
		}
	}
	if got := callPlants("?bizType=hydro"); len(got) != 1 || got[0].ShortName != "太湖枢纽" {
		t.Fatalf("unexpected hydro plants: %+v", got)
	}
	if got := callPlants("?bizType=rural"); len(got) != 1 || got[0].ShortName != "吴江农水站" {
		t.Fatalf("unexpected rural plants: %+v", got)
	}

	// 大屏统计仅包含 3 座污水厂（容量 12+8+20 = 40）
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/dashboard/group", nil)
	c.Set("sw.scope", &mw.Scope{Org: grp, RootPath: grp.Path, PlantIDs: allIDs})
	h.groupDashboard(c)
	if w.Code != 200 {
		t.Fatalf("groupDashboard status=%d body=%s", w.Code, w.Body.String())
	}
	var dash struct {
		Data struct {
			PlantCount int           `json:"plantCount"`
			Capacity   float64       `json:"capacity"`
			Plants     []model.Plant `json:"plants"`
			PlantOrgs  []model.Org   `json:"plantOrgs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dash); err != nil {
		t.Fatal(err)
	}
	if dash.Data.PlantCount != len(wwtps) || dash.Data.Capacity != 40 {
		t.Fatalf("groupDashboard polluted: count=%d cap=%.1f", dash.Data.PlantCount, dash.Data.Capacity)
	}
	if len(dash.Data.PlantOrgs) != len(wwtps) {
		t.Fatalf("groupDashboard plantOrgs expected %d, got %d", len(wwtps), len(dash.Data.PlantOrgs))
	}
}

func TestT51MasterT47SkipsNonWwtpMonthlyReports(t *testing.T) {
	db := t51TestDB(t)
	_, wwtps := t51SeedBaseOrgsPlants(t, db)
	if err := db.AutoMigrate(&BizDailyReport{}, &T29b4MonthlyReport{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}

	var ws model.Plant
	db.Where("biz_type = ?", "water_supply").First(&ws)

	now := time.Now()
	day := now.AddDate(0, -1, 0).Format("2006-01-02")
	month := day[:7]
	db.Create(&BizDailyReport{PlantID: wwtps[0].ID, Day: day, Inflow: 100000, Status: "approved"})
	db.Create(&BizDailyReport{PlantID: ws.ID, Day: day, Inflow: 300000, Status: "approved"})

	if err := PolishT47DataSync(db); err != nil {
		t.Fatal(err)
	}
	var wwtpCnt, wsCnt int64
	db.Model(&T29b4MonthlyReport{}).Where("plant_id = ? AND month = ?", wwtps[0].ID, month).Count(&wwtpCnt)
	db.Model(&T29b4MonthlyReport{}).Where("plant_id = ? AND month = ?", ws.ID, month).Count(&wsCnt)
	if wwtpCnt == 0 {
		t.Fatalf("expected monthly report generated for wwtp plant")
	}
	if wsCnt != 0 {
		t.Fatalf("expected NO monthly report generated for water_supply plant, got %d", wsCnt)
	}
}

func TestT51MasterDomainMigration(t *testing.T) {
	db := t51TestDB(t)
	_, wwtps := t51SeedBaseOrgsPlants(t, db)
	if err := db.AutoMigrate(
		&T48SupplyPlantLog{},
		&T48WaterIntakePermit{},
		&T48CisBill{},
		&T48HydroEcoFlow{},
		&T50DamMonitorPoint{},
		&T48RuralStationProfile{},
		&T49RuralPatrolLog{},
	); err != nil {
		t.Fatal(err)
	}

	// 初始均绑定在污水厂
	db.Create(&T48SupplyPlantLog{LogCode: "L1", PlantID: wwtps[0].ID, WaterworksName: "苏州白洋湾水厂"})
	db.Create(&T48SupplyPlantLog{LogCode: "L2", PlantID: wwtps[0].ID, WaterworksName: "苏州胥江水厂"})
	db.Create(&T48SupplyPlantLog{LogCode: "L3", PlantID: wwtps[1].ID, WaterworksName: "姑苏制水车间"})
	db.Create(&T48SupplyPlantLog{LogCode: "L4", PlantID: wwtps[1].ID, WaterworksName: "相城制水车间"})
	db.Create(&T48WaterIntakePermit{PermitCode: "P1", PlantID: wwtps[0].ID})
	db.Create(&T48WaterIntakePermit{PermitCode: "P2", PlantID: wwtps[1].ID})
	db.Create(&T48CisBill{BillCode: "B1", PlantID: wwtps[0].ID})
	db.Create(&T48HydroEcoFlow{FlowCode: "H1", PlantID: wwtps[0].ID})
	db.Create(&T50DamMonitorPoint{PointCode: "D1", PlantID: wwtps[1].ID})
	db.Create(&T48RuralStationProfile{StationCode: "R1", PlantID: wwtps[0].ID})
	db.Create(&T49RuralPatrolLog{PatrolCode: "RP1", PlantID: wwtps[1].ID})

	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}

	plantByShort := func(short string) model.Plant {
		var p model.Plant
		if err := db.Where("short_name = ?", short).First(&p).Error; err != nil {
			t.Fatalf("missing plant %s: %v", short, err)
		}
		return p
	}
	byw := plantByShort("白洋湾水厂")
	xj := plantByShort("胥江水厂")
	th := plantByShort("太湖枢纽")
	wj := plantByShort("吴江农水站")

	var l1, l2 T48SupplyPlantLog
	db.Where("log_code = ?", "L1").First(&l1)
	db.Where("log_code = ?", "L2").First(&l2)
	if l1.PlantID != byw.ID || l2.PlantID != xj.ID {
		t.Fatalf("supply name match failed: l1=%d(want %d) l2=%d(want %d)", l1.PlantID, byw.ID, l2.PlantID, xj.ID)
	}
	var l3, l4 T48SupplyPlantLog
	db.Where("log_code = ?", "L3").First(&l3)
	db.Where("log_code = ?", "L4").First(&l4)
	if (l3.PlantID != byw.ID && l3.PlantID != xj.ID) || (l4.PlantID != byw.ID && l4.PlantID != xj.ID) {
		t.Fatalf("supply fallback migration failed: l3=%d l4=%d", l3.PlantID, l4.PlantID)
	}
	var b1 T48CisBill
	db.Where("bill_code = ?", "B1").First(&b1)
	if b1.PlantID != byw.ID && b1.PlantID != xj.ID {
		t.Fatalf("cis bill not migrated: %d", b1.PlantID)
	}
	var h1 T48HydroEcoFlow
	db.Where("flow_code = ?", "H1").First(&h1)
	var d1 T50DamMonitorPoint
	db.Where("point_code = ?", "D1").First(&d1)
	if h1.PlantID != th.ID || d1.PlantID != th.ID {
		t.Fatalf("hydro not migrated to %d: h1=%d d1=%d", th.ID, h1.PlantID, d1.PlantID)
	}
	var r1 T48RuralStationProfile
	db.Where("station_code = ?", "R1").First(&r1)
	var rp1 T49RuralPatrolLog
	db.Where("patrol_code = ?", "RP1").First(&rp1)
	if r1.PlantID != wj.ID || rp1.PlantID != wj.ID {
		t.Fatalf("rural not migrated to %d: r1=%d rp1=%d", wj.ID, r1.PlantID, rp1.PlantID)
	}
}

func TestT51MasterCapacityAndGovCalibration(t *testing.T) {
	db := t51TestDB(t)
	_, wwtps := t51SeedBaseOrgsPlants(t, db)
	if err := db.AutoMigrate(&T48UnitWaterCost{}, &T50GovReportPackage{}); err != nil {
		t.Fatal(err)
	}

	// 1. 吨水成本表：一条供水倒挂 + 一条污水倒挂（wwtps[0].Capacity = 12）
	db.Create(&T48UnitWaterCost{
		CostCode:           "C-WS-1",
		PlantID:            wwtps[0].ID,
		Period:             "2026-11",
		PlantType:          "water_supply",
		VolumeWanM3:        2000,
		PowerCostWan:       400,
		ChemCostWan:        200,
		LaborCostWan:       300,
		MaintCostWan:       100,
		SludgeOrRawCostWan: 600,
		DeprecAdminCostWan: 400,
		TotalCostWan:       2000,
		UnitCostYuan:       1.0,
		BenchmarkYuan:      1.2,
		VariancePct:        -16.67,
	})
	db.Create(&T48UnitWaterCost{
		CostCode:           "C-WW-1",
		PlantID:            wwtps[0].ID,
		Period:             "2026-11",
		PlantType:          "wwtp",
		VolumeWanM3:        600,
		PowerCostWan:       180,
		ChemCostWan:        120,
		LaborCostWan:       150,
		MaintCostWan:       90,
		SludgeOrRawCostWan: 240,
		DeprecAdminCostWan: 120,
		TotalCostWan:       900,
		UnitCostYuan:       1.5,
		BenchmarkYuan:      1.2,
		VariancePct:        25.0,
	})

	// 2. 三部委上报包：accepted 月包超产能、accepted 季包超产能、accepted 有红牌、draft 故障样本保留红牌
	db.Create(&T50GovReportPackage{
		PkgCode: "GOV-ACC-M", PlantID: wwtps[0].ID, Authority: "mohurd", PeriodLabel: "2026-11",
		WaterVolWanM3: 562.4, CodReducedT: 1412, DrySludgeT: 1086, SludgeRatioKgPerKgCod: 0.7691,
		PowerKwhM3: 0.312, OnlineValidRatePct: 98.8, LabPassRatePct: 99.6, PendingMarkCount: 0,
		PkgStatus: "accepted",
	})
	db.Create(&T50GovReportPackage{
		PkgCode: "GOV-ACC-Q", PlantID: wwtps[0].ID, Authority: "mwr", PeriodLabel: "2026-Q4",
		WaterVolWanM3: 1680.5, CodReducedT: 4180, DrySludgeT: 3260, SludgeRatioKgPerKgCod: 0.7799,
		PowerKwhM3: 0.305, OnlineValidRatePct: 97.9, LabPassRatePct: 99.1, PendingMarkCount: 0,
		PkgStatus: "accepted",
	})
	db.Create(&T50GovReportPackage{
		PkgCode: "GOV-ACC-BLK", PlantID: wwtps[0].ID, Authority: "mee", PeriodLabel: "2026-10",
		WaterVolWanM3: 320, CodReducedT: 700, DrySludgeT: 1200, SludgeRatioKgPerKgCod: 1.7143,
		PowerKwhM3: 0.95, OnlineValidRatePct: 84.0, LabPassRatePct: 91.0, PendingMarkCount: 3,
		BlockerCount: 5, PkgStatus: "accepted",
	})
	draftPkg := T50GovReportPackage{
		PkgCode: "GOV-DRF-FAULT", PlantID: wwtps[0].ID, Authority: "mee", PeriodLabel: "2026-11",
		WaterVolWanM3: 562.4, CodReducedT: 820, DrySludgeT: 1295,
		PowerKwhM3: 0.342, OnlineValidRatePct: 86.2, LabPassRatePct: 97.5, PendingMarkCount: 2,
		PkgStatus: "draft",
	}
	_, _ = t50GovEsgApplyChecks(db, &draftPkg)
	db.Create(&draftPkg)

	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatal(err)
	}

	var cWS, cWW T48UnitWaterCost
	db.Where("cost_code = ?", "C-WS-1").First(&cWS)
	db.Where("cost_code = ?", "C-WW-1").First(&cWW)
	if cWS.PlantID == wwtps[0].ID {
		t.Fatalf("water_supply cost row should be migrated off wwtp plant")
	}
	var targetWS model.Plant
	db.First(&targetWS, cWS.PlantID)
	wantWSVol := targetWS.Capacity * 28.0
	if math.Abs(cWS.VolumeWanM3-wantWSVol) > 0.01 {
		t.Fatalf("expected cWS vol %.2f, got %.2f", wantWSVol, cWS.VolumeWanM3)
	}
	if math.Abs(cWW.VolumeWanM3-336.0) > 0.01 {
		t.Fatalf("expected cWW vol 336.0, got %.2f", cWW.VolumeWanM3)
	}
	if math.Abs(cWW.TotalCostWan-(cWW.PowerCostWan+cWW.ChemCostWan+cWW.LaborCostWan+cWW.MaintCostWan+cWW.SludgeOrRawCostWan+cWW.DeprecAdminCostWan)) > 0.05 {
		t.Fatalf("cost components do not sum to total: %+v", cWW)
	}
	if math.Abs(cWW.UnitCostYuan-cWW.TotalCostWan/cWW.VolumeWanM3) > 0.002 {
		t.Fatalf("unit cost mismatch: %+v", cWW)
	}

	var accM, accQ, accBlk, drf T50GovReportPackage
	db.Where("pkg_code = ?", "GOV-ACC-M").First(&accM)
	db.Where("pkg_code = ?", "GOV-ACC-Q").First(&accQ)
	db.Where("pkg_code = ?", "GOV-ACC-BLK").First(&accBlk)
	db.Where("pkg_code = ?", "GOV-DRF-FAULT").First(&drf)

	if math.Abs(accM.WaterVolWanM3-336.0) > 0.01 || accM.BlockerCount != 0 {
		t.Fatalf("accM unexpected: vol=%.2f blockers=%d", accM.WaterVolWanM3, accM.BlockerCount)
	}
	if math.Abs(accQ.WaterVolWanM3-1008.0) > 0.01 || accQ.BlockerCount != 0 {
		t.Fatalf("accQ unexpected: vol=%.2f blockers=%d", accQ.WaterVolWanM3, accQ.BlockerCount)
	}
	if accBlk.BlockerCount != 0 {
		t.Fatalf("accepted pkg with historical blockers should be healed to 0, got %d (%s)", accBlk.BlockerCount, accBlk.ChecksJson)
	}
	if math.Abs(drf.WaterVolWanM3-336.0) > 0.01 || drf.BlockerCount == 0 || drf.OnlineValidRatePct != 86.2 || drf.PendingMarkCount != 2 {
		t.Fatalf("draft fault pkg should scale water while preserving red-card features: %+v", drf)
	}
}

func TestT51MasterDemoCleanup(t *testing.T) {
	db := t51TestDB(t)
	grp, wwtps := t51SeedBaseOrgsPlants(t, db)
	if err := db.AutoMigrate(
		&model.WorkOrder{},
		&T41SludgeManifest{},
		&T42EamOverhaul{},
		&T42EamSpecialLock{},
		&T43AiProposal{},
		&T43AiRagDoc{},
		&T41CctvInspection{},
		&T41CctvDefect{},
		&T41OutfallRemediation{},
		&BizSupplier{},
		&BizTaskTemplate{},
		&BizAssessIndicator{},
		&DrRuralSample{},
		&DrRuralFault{},
		&RuralVendorContract{},
		&SupLeakOrder{},
		&DrDispatchOrder{},
		&AIAgentReport{},
	); err != nil {
		t.Fatal(err)
	}

	// 制造唯一键冲突测试：T42-YW-01 已存在，OH-T42-DEMO-01 替换后应自动加后缀避免冲突
	db.Create(&model.WorkOrder{Code: "T43AIWDEMO02", PlantID: wwtps[0].ID, Title: "演示工单：风机检修", Content: "演示内容"})
	db.Create(&T41SludgeManifest{ManifestNo: "SL-DEMO-202612-001", PlantID: wwtps[0].ID, Remark: "（演示）联单"})
	db.Create(&T42EamOverhaul{OrderCode: "OH-T42-YW-01", PlantID: wwtps[0].ID, Title: "既有大修"})
	db.Create(&T42EamOverhaul{OrderCode: "OH-T42-DEMO-01", PlantID: wwtps[0].ID, Title: "演示大修"})
	db.Create(&T42EamSpecialLock{LockCode: "LOCK-T42-DEMO-01", PlantID: wwtps[0].ID, PermitCode: "PT-T42-DEMO-001"})
	db.Create(&T43AiProposal{ProposalCode: "T43-PROP-DEMO-02", PlantID: wwtps[0].ID, WorkOrderCode: "T43AIWDEMO02", Title: "AI建议（演示）"})
	db.Create(&T43AiRagDoc{DocCode: "RAG-DEMO-01", Title: "规范（演示口径）", CreatedBy: "系统演示"})
	db.Create(&T41CctvInspection{InspectCode: "T41CCTV-DEMO-P1-A", PlantID: wwtps[0].ID, Inspector: "演示检测员"})
	db.Create(&T41CctvDefect{InspectionID: 1, DefectCode: "DEMO-01", Remark: "演示校准缺陷"})
	db.Create(&T41OutfallRemediation{OutfallCode: "T41PK-DEMO-P1-A", PlantID: wwtps[0].ID, CheckNote: "演示排查"})
	db.Create(&BizSupplier{Name: "苏水药剂（演示）", Remark: "演示供应商"})
	db.Create(&BizTaskTemplate{Title: "演示巡检模板", Detail: "演示明细"})
	db.Create(&BizAssessIndicator{Name: "出水达标率（演示）", Method: "演示公式"})
	db.Create(&DrRuralSample{Agency: "第三方检测（演示）"})
	db.Create(&DrRuralFault{Vendor: "苏水运维（演示）"})
	db.Create(&RuralVendorContract{Vendor: "绿源环境（演示）", ContractNo: "HT-DEMO-01"})
	db.Create(&SupLeakOrder{Code: "LK-DEMO-01", LastBy: "演示数据"})
	db.Create(&DrDispatchOrder{Code: "DD-DEMO-01", Reason: "演示调度"})
	db.Create(&AIAgentReport{Title: "研判报告（演示）", WoCode: "T43AIWDEMO02"})

	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	if err := PolishT51MasterDataAndClean(db); err != nil {
		t.Fatalf("second cleanup failed: %v", err)
	}

	// orgs.name 严禁修改
	var gotGrp model.Org
	db.First(&gotGrp, grp.ID)
	if gotGrp.Name != "苏水环境集团（演示）" {
		t.Fatalf("orgs.name must NOT be modified, got %q", gotGrp.Name)
	}

	var wo model.WorkOrder
	db.First(&wo)
	if wo.Code != "T43AIWYW02" || !strings.Contains(wo.Title, "运行工单：") || strings.Contains(wo.Content, "演示") {
		t.Fatalf("work_order not cleaned properly: %+v", wo)
	}
	var insp T41CctvInspection
	db.First(&insp)
	if insp.Inspector != "张志明" || strings.Contains(insp.InspectCode, "DEMO") {
		t.Fatalf("cctv inspection not cleaned: %+v", insp)
	}
	var sup BizSupplier
	db.First(&sup)
	if sup.Name != "苏水药剂" || strings.Contains(sup.Remark, "演示") {
		t.Fatalf("supplier not cleaned: %+v", sup)
	}
	var prop T43AiProposal
	db.First(&prop)
	if prop.WorkOrderCode != "T43AIWYW02" || strings.Contains(prop.ProposalCode, "DEMO") {
		t.Fatalf("ai proposal not cleaned: %+v", prop)
	}
	var rag T43AiRagDoc
	db.First(&rag)
	if rag.CreatedBy != "系统归档" || strings.Contains(rag.DocCode, "DEMO") || strings.Contains(rag.Title, "演示") {
		t.Fatalf("rag doc not cleaned: %+v", rag)
	}
	var sample DrRuralSample
	db.First(&sample)
	if sample.Agency != "第三方检测" {
		t.Fatalf("rural sample not cleaned: %q", sample.Agency)
	}
	var leak SupLeakOrder
	db.First(&leak)
	if leak.LastBy != "值班运维" || strings.Contains(leak.Code, "DEMO") {
		t.Fatalf("sup leak order not cleaned: %+v", leak)
	}
}
