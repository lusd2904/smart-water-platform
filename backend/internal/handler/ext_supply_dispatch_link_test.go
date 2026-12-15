package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29d7TestDB(t *testing.T, withIotTables bool) *gorm.DB {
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

	models := []any{
		&SupPlant{}, &SupDma{}, &SupDmaExt{}, &SupPumphouse{},
		&SupQualityPoint{}, &SupPlantLabItem{},
		&SupDispatchOrder{}, &SupLeakOrder{},
	}
	if withIotTables {
		models = append(models, &IotProperty{}, &IotDevice{}, &IotBind{})
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	if withIotTables {
		err = db.Exec(`CREATE TABLE IF NOT EXISTS iot_point_latest (
			point_id INTEGER PRIMARY KEY,
			plant_id INTEGER,
			point_code TEXT,
			value REAL,
			q INTEGER,
			dev_ts DATETIME,
			recv_ts DATETIME,
			source TEXT
		)`).Error
		if err != nil {
			t.Fatal(err)
		}
	}

	p1 := SupPlant{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		Code:      "SC-1", Name: "相城水厂", Capacity: 20, Process: "常规+深度",
		OutTurb: 0.12, OutCl: 0.60, OutPH: 7.3, OutPress: 0.40, TankM3: 24000, Pumps: 5, PumpsOn: 4,
	}
	p2 := SupPlant{
		SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"},
		Code:      "SC-2", Name: "太湖水厂", Capacity: 25, Process: "常规+超滤",
		OutTurb: 0.15, OutCl: 0.58, OutPH: 7.4, OutPress: 0.42, TankM3: 30000, Pumps: 6, PumpsOn: 4,
	}
	db.Create(&p1)
	db.Create(&p2)

	// DMA 1 (Grade 2 -> IOTX1*, 高漏失触发 MNF 突增与未达标), DMA 2 (Grade 3 -> IOTD2*, 正常), DMA 3 (Plant 2)
	d1 := SupDma{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		Code:      "DMA-1-1", Name: "相城老城", Grade: 2, SupPlant: p1.ID,
		Users: 12000, PipeKm: 42, Legit: 18000, Leak: 220, Apparent: 0.02, Press: 0.30,
	}
	d2 := SupDma{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		Code:      "DMA-1-2", Name: "相城高铁", Grade: 3, SupPlant: p1.ID,
		Users: 9500, PipeKm: 35, Legit: 14000, Leak: 20, Apparent: 0.015, Press: 0.35,
	}
	d3 := SupDma{
		SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"},
		Code:      "DMA-2-1", Name: "木渎中心", Grade: 2, SupPlant: p2.ID,
		Users: 15000, PipeKm: 56, Legit: 22000, Leak: 110, Apparent: 0.025, Press: 0.30,
	}
	db.Create(&d1)
	db.Create(&d2)
	db.Create(&d3)

	db.Create(&SupDmaExt{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		DmaID:     d1.ID, StatYear: 2026, FreeAuthM3d: 100, FreeUnmeteredM3d: 80,
		ApparentMeterDiffMd: 120, ApparentEstimateMd: 80,
		NightLegitM3h: 180, NightBigUserM3h: 40, MnfRatioLimit: 25,
		CorrMeterPct: 0.5, CorrLenPct: 0.3, CorrPressPct: 0.2,
	})
	db.Create(&SupDmaExt{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		DmaID:     d2.ID, StatYear: 2026, FreeAuthM3d: 120, FreeUnmeteredM3d: 40,
		ApparentMeterDiffMd: 80, ApparentEstimateMd: 40,
		CorrMeterPct: 1.0, CorrLenPct: 0.8, CorrPressPct: 0.5,
	})

	ph1 := SupPumphouse{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		Code:      "EG-1", Name: "相城花苑二供", Mode: "水箱+变频", Households: 1200,
		Status: "running", InP: 0.22, SetP: 0.46, Tank: 76, Cl: 0.18, Turb: 0.22,
		LastClean: "2026-04-01", Door: "closed",
	}
	ph2 := SupPumphouse{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"},
		Code:      "EG-2", Name: "相城名邸二供", Mode: "变频", Households: 800,
		Status: "fault", InP: 0.20, SetP: 0.44, Tank: 70, Cl: 0.03, Turb: 0.25,
		LastClean: "2026-10-01", Door: "open",
	}
	ph3 := SupPumphouse{
		SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"},
		Code:      "EG-3", Name: "木渎名邸二供", Mode: "变频", Households: 900,
		Status: "fault", InP: 0.20, SetP: 0.44, Tank: 72, Cl: 0.03, Turb: 0.28,
		LastClean: "2026-11-15", Door: "open",
	}
	db.Create(&ph1)
	db.Create(&ph2)
	db.Create(&ph3)

	// 7 个水质点：Plant 1 有 6 个（1出厂+5管网/末梢），Plant 2 有 1 个
	qps := []SupQualityPoint{
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-F", Name: "相城水厂出厂水", Kind: "factory", Cl: 0.60, Turb: 0.12, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N1", Name: "相城大道管网", Kind: "network", Cl: 0.25, Turb: 0.20, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N2", Name: "demo_feed管网", Kind: "network", Cl: 0.25, Turb: 0.20, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N3", Name: "坏质量末梢", Kind: "tap", Cl: 0.12, Turb: 0.22, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N4", Name: "过期末梢", Kind: "tap", Cl: 0.12, Turb: 0.22, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N5", Name: "空值末梢", Kind: "tap", Cl: 0.12, Turb: 0.22, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1-N6", Name: "长周期绑定管网", Kind: "network", Cl: 0.20, Turb: 0.20, PH: 7.3},
		{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "SZ-2-F", Name: "太湖水厂出厂水", Kind: "factory", Cl: 0.55, Turb: 0.14, PH: 7.4},
	}
	for i := range qps {
		db.Create(&qps[i])
	}
	return db
}

func t29d7TestRouter(db *gorm.DB, plantIDs []uint, orgID uint, orgPath string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   1,
			Role:     "admin",
			RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: orgID}, Name: "测试组织", Type: "group", Path: orgPath},
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h := &H{DB: db}
	r.GET("/api/supply/dispatch/link", h.t29d7SupplyDispatchLink)
	return r
}

func t29d7ReqJSON(t *testing.T, r *gin.Engine, url string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", url, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s 响应非 JSON: %v (%s)", url, err, w.Body.String())
	}
	return w.Code, out
}

func TestT29d7SupplyDispatchLink_MissingIotTable(t *testing.T) {
	db := t29d7TestDB(t, false)
	r := t29d7TestRouter(db, []uint{1}, 1, "/1/")

	dayStr := supToday().AddDate(0, 0, -1).Format("2006-01-02")
	code, out := t29d7ReqJSON(t, r, "/api/supply/dispatch/link?date="+dayStr, nil)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("缺失 iot_point_latest 表时不应返回 500: http=%d body=%v", code, out)
	}
	data := out["data"].(map[string]any)
	if data["readOnly"] != true {
		t.Fatal("接口必须声明 readOnly=true")
	}

	// 水厂实时压力和流量全部 missing，不回填噪声
	plants := data["plants"].([]any)
	if len(plants) != 1 {
		t.Fatalf("PlantIDs=[1] 应只返回 1 座水厂，实际 %d", len(plants))
	}
	p := plants[0].(map[string]any)
	outPress := p["outPress"].(map[string]any)
	outFlow := p["outFlow"].(map[string]any)
	if outPress["source"] != "missing" || outPress["value"] != nil || outPress["isDemo"] != false {
		t.Fatalf("水厂出厂压力缺测应返回 null+missing: %v", outPress)
	}
	if outFlow["source"] != "missing" || outFlow["value"] != nil {
		t.Fatalf("水厂出厂流量缺测应返回 null+missing: %v", outFlow)
	}
	if p["modelOutFlow"].(map[string]any)["source"] != "estimated" || p["modelOutFlow"].(map[string]any)["isDemo"] != true {
		t.Fatalf("水厂模型参考流量应标 estimated+isDemo=true: %v", p["modelOutFlow"])
	}

	// 水质：无实测时 measuredPoints=0，measuredPassRate=null+missing，exceedances=0
	qual := data["quality"].(map[string]any)
	qSum := qual["summary"].(map[string]any)
	if qSum["measuredPoints"].(float64) != 0 {
		t.Fatalf("无 iot 表时 measuredPoints 应为 0，实际 %v", qSum["measuredPoints"])
	}
	qRate := qSum["measuredPassRate"].(map[string]any)
	if qRate["source"] != "missing" || qRate["value"] != nil {
		t.Fatalf("无实测时水质达标率不得用 seed 凑分母，应为 null+missing: %v", qRate)
	}
	if len(qual["exceedances"].([]any)) != 0 {
		t.Fatalf("无实测时不得由噪声公式产生水质超限告警: %v", qual["exceedances"])
	}

	// DMA：验证沿用了 supDmaMnf 和 calcCjj92
	var d1 SupDma
	db.Where("code = ?", "DMA-1-1").First(&d1)
	var ex1 SupDmaExt
	db.Where("dma_id = ?", d1.ID).First(&ex1)
	day, _ := time.ParseInLocation("2006-01-02", dayStr, time.Local)
	wantMnf := supR(supDmaMnf(d1, day), 2)
	s1, l1 := supDmaDay(d1, day)
	wantCjj := calcCjj92(s1, l1, ex1.FreeAuthM3d, ex1.FreeUnmeteredM3d, ex1.ApparentMeterDiffMd, ex1.ApparentEstimateMd,
		ex1.CorrMeterPct, ex1.CorrLenPct, ex1.CorrPressPct, ex1.CorrFrostPct)

	dmas := data["dmas"].([]any)
	if len(dmas) != 2 {
		t.Fatalf("PlantIDs=[1] 应返回 2 个 DMA，实际 %d", len(dmas))
	}
	dma0 := dmas[0].(map[string]any)
	if math.Abs(dma0["mnfM3h"].(float64)-wantMnf) > 0.01 {
		t.Fatalf("MNF 应沿用 supDmaMnf=%v，实际 %v", wantMnf, dma0["mnfM3h"])
	}
	if math.Abs(dma0["nightLegitM3h"].(float64)-220.0) > 0.01 {
		t.Fatalf("DMA-1-1 合法夜间用水应为 180+40=220，实际 %v", dma0["nightLegitM3h"])
	}
	cjjMap := dma0["cjj92"].(map[string]any)
	if math.Abs(cjjMap["rblPct"].(float64)-wantCjj.RblPct) > 0.01 || cjjMap["grade"] != wantCjj.Grade {
		t.Fatalf("CJJ92 应沿用 calcCjj92=%+v，实际 %v", wantCjj, cjjMap)
	}
	if dma0["modelSource"] != "estimated" || dma0["isDemo"] != true {
		t.Fatalf("DMA 模型推算应标 estimated+isDemo=true: %v", dma0)
	}

	// 验证第二个 DMA（无 nightLegit 配置）通过 supDmaMnf(noLeak) 计算合法夜间用水
	dma1 := dmas[1].(map[string]any)
	var d2 SupDma
	db.Where("code = ?", "DMA-1-2").First(&d2)
	noLeak := d2
	noLeak.Leak = 0
	wantLegit2 := supR(supDmaMnf(noLeak, day), 2)
	if math.Abs(dma1["nightLegitM3h"].(float64)-wantLegit2) > 0.01 {
		t.Fatalf("DMA-1-2 合法夜间用水回退应为 %v，实际 %v", wantLegit2, dma1["nightLegitM3h"])
	}
}

func TestT29d7SupplyDispatchLink_IotLatestContract(t *testing.T) {
	db := t29d7TestDB(t, true)
	now := time.Now()

	var q1, q2, q3, q4, q5, q6, q7 SupQualityPoint
	db.Where("code = ?", "SZ-1-F").First(&q1)
	db.Where("code = ?", "SZ-1-N1").First(&q2)
	db.Where("code = ?", "SZ-1-N2").First(&q3)
	db.Where("code = ?", "SZ-1-N3").First(&q4)
	db.Where("code = ?", "SZ-1-N4").First(&q5)
	db.Where("code = ?", "SZ-1-N5").First(&q6)
	db.Where("code = ?", "SZ-1-N6").First(&q7)

	// 为 q7 配置 600s 采集周期（3倍=30分钟TTL）并通过 iot_device + iot_bind 绑定自定义点位
	db.Create(&IotProperty{ProductKey: "supply_quality_custom", Code: "cl", Name: "余氯", SampleSec: 600})
	db.Create(&IotDevice{IotCode: "P01-SQ-CUSTOM", ProductKey: "supply_quality_custom", PlantID: 1, TargetType: "sup_quality", TargetID: q7.ID})
	db.Create(&IotBind{IotCode: "P01-SQ-CUSTOM", ProductKey: "supply_quality_custom", PropCode: "cl", Target: "monitor", TargetCode: "CUSTOM_Q7_CL"})

	ins := func(id int, plantID uint, code string, val *float64, q int, ago time.Duration, src string) {
		ts := now.Add(-ago)
		if val == nil {
			db.Exec("INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, NULL, ?, ?, ?, ?)",
				id, plantID, code, q, ts, ts, src)
			return
		}
		db.Exec("INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			id, plantID, code, *val, q, ts, ts, src)
	}
	fv := func(v float64) *float64 { return &v }

	// 有效实测：水厂1出厂压力/流量、DMA1低压力、二供1压力、出厂水超限、管网1合格、长周期点20分钟内有效
	ins(1, 1, "IOTP1pr", fv(0.38), 0, 2*time.Minute, "mqtt")
	ins(2, 1, "IOTP1fl", fv(3120.5), 0, 2*time.Minute, "mqtt")
	ins(3, 1, "IOTX1pr", fv(0.25), 0, 2*time.Minute, "mqtt") // < 0.28 MPa
	ins(4, 1, "IOTX1fl", fv(980.0), 0, 2*time.Minute, "mqtt")
	ins(5, 1, "IOTK1pr", fv(0.48), 0, 2*time.Minute, "mqtt")
	ins(6, 1, "IOTU1cl", fv(0.22), 0, 1*time.Minute, "mqtt")       // 出厂余氯 < 0.30 超限
	ins(7, 1, "IOTU2cl", fv(0.18), 0, 1*time.Minute, "mqtt")       // 管网合格
	ins(8, 1, "IOTU2tb", fv(0.30), 0, 1*time.Minute, "mqtt")       // 管网浊度合格
	ins(9, 1, "CUSTOM_Q7_CL", fv(0.15), 0, 20*time.Minute, "mqtt") // TTL=30m 未过期，合格

	// 无效行：必须按缺测处理，不能进入达标率分母或告警
	ins(10, 1, "IOTU3cl", fv(0.01), 0, 1*time.Minute, "demo_feed") // 非 mqtt
	ins(11, 1, "IOTU4cl", fv(0.01), 2, 1*time.Minute, "mqtt")      // q=2 质量问题
	ins(12, 1, "IOTU5cl", fv(0.01), 0, 20*time.Minute, "mqtt")     // 默认 TTL=15m 已过期
	ins(13, 1, "IOTU6cl", nil, 0, 1*time.Minute, "mqtt")           // value=NULL

	r := t29d7TestRouter(db, []uint{1}, 1, "/1/")
	code, out := t29d7ReqJSON(t, r, "/api/supply/dispatch/link", nil)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("请求失败: http=%d body=%v", code, out)
	}
	data := out["data"].(map[string]any)

	// 1. 水厂实测压力和流量
	p0 := data["plants"].([]any)[0].(map[string]any)
	if p0["outPress"].(map[string]any)["source"] != "measured" || math.Abs(p0["outPress"].(map[string]any)["value"].(float64)-0.38) > 0.001 {
		t.Fatalf("水厂出厂压力应为实测 0.38: %v", p0["outPress"])
	}
	if p0["outFlow"].(map[string]any)["source"] != "measured" || math.Abs(p0["outFlow"].(map[string]any)["value"].(float64)-3120.5) > 0.1 {
		t.Fatalf("水厂出厂流量应为实测 3120.5: %v", p0["outFlow"])
	}
	if math.Abs(p0["pressDevFromSetMPa"].(float64)-(-0.02)) > 0.001 {
		t.Fatalf("水厂压力偏差应为 -0.02，实际 %v", p0["pressDevFromSetMPa"])
	}

	// 2. 加压站实测压力与设定偏差
	bs0 := data["boosterStations"].([]any)[0].(map[string]any)
	if bs0["outPress"].(map[string]any)["source"] != "measured" || math.Abs(bs0["pressDiffMPa"].(float64)-0.02) > 0.001 {
		t.Fatalf("加压站实测压差应为 0.02: %v", bs0)
	}

	// 3. 水质实测分母与超限过滤（3 个实测点：1 超限 2 合格 = 66.7%）
	qual := data["quality"].(map[string]any)
	qSum := qual["summary"].(map[string]any)
	if qSum["measuredPoints"].(float64) != 3 || qSum["measuredPassCount"].(float64) != 2 || qSum["measuredExceedCount"].(float64) != 1 {
		t.Fatalf("水质实测统计错误(应排除 demo_feed/q=2/过期/NULL): %v", qSum)
	}
	rateVal := qSum["measuredPassRate"].(map[string]any)["value"].(float64)
	if math.Abs(rateVal-66.7) > 0.1 {
		t.Fatalf("水质实测合格率应为 66.7%%，实际 %v", rateVal)
	}
	excs := qual["exceedances"].([]any)
	if len(excs) != 1 || excs[0].(map[string]any)["code"] != "SZ-1-F" {
		t.Fatalf("只应有出厂水 SZ-1-F 一条实测超限: %v", excs)
	}

	// 4. 联动压力对比与建议草稿（含实测低压、实测水质超限、估算MNF、台账故障）
	linkage := data["linkage"].(map[string]any)
	comps := linkage["pressureComparisons"].([]any)
	if comps[0].(map[string]any)["comparisonStatus"] != "low_pressure" {
		t.Fatalf("DMA1 实测压力 0.25 < 0.28 应触发 low_pressure: %v", comps[0])
	}
	suggs := linkage["suggestions"].([]any)
	var hasLowPress, hasQualExceed, hasMnfLeak, hasBoosterFault bool
	for _, s := range suggs {
		sm := s.(map[string]any)
		dt := sm["draftType"]
		bs := sm["basisSource"]
		if dt == "dispatch_order" && bs == "measured" && strings.Contains(sm["conclusion"].(string), "低于下限") {
			hasLowPress = true
		}
		if dt == "dispatch_order" && bs == "measured" && strings.Contains(sm["conclusion"].(string), "实测水质超限") {
			hasQualExceed = true
		}
		if dt == "leak_order" && bs == "estimated" && sm["isDemo"] == true {
			hasMnfLeak = true
		}
		if dt == "dispatch_order" && bs == "seed" && sm["isDemo"] == true {
			hasBoosterFault = true
		}
	}
	if !hasLowPress || !hasQualExceed || !hasMnfLeak || !hasBoosterFault {
		t.Fatalf("联动草稿建议缺失: lowPress=%v qual=%v mnf=%v booster=%v", hasLowPress, hasQualExceed, hasMnfLeak, hasBoosterFault)
	}
}

func TestT29d7SupplyDispatchLink_ScopeAndParams(t *testing.T) {
	db := t29d7TestDB(t, false)
	rP1 := t29d7TestRouter(db, []uint{1}, 1, "/1/")

	// 越权 plantId -> 403
	code, _ := t29d7ReqJSON(t, rP1, "/api/supply/dispatch/link?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("越权 plantId=2 应返回 403，实际 %d", code)
	}

	// 越权 supPlantId -> 404
	var p2 SupPlant
	db.Where("plant_id = ?", 2).First(&p2)
	code, _ = t29d7ReqJSON(t, rP1, fmt.Sprintf("/api/supply/dispatch/link?supPlantId=%d", p2.ID), nil)
	if code != http.StatusNotFound {
		t.Fatalf("越权 supPlantId 应返回 404，实际 %d", code)
	}

	// X-Org-ID 不匹配 -> 403
	code, _ = t29d7ReqJSON(t, rP1, "/api/supply/dispatch/link", map[string]string{"X-Org-ID": "999"})
	if code != http.StatusForbidden {
		t.Fatalf("X-Org-ID 不匹配应返回 403，实际 %d", code)
	}

	// 非法 date / plantId -> 400
	code, _ = t29d7ReqJSON(t, rP1, "/api/supply/dispatch/link?date=20261215", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("非法日期应返回 400，实际 %d", code)
	}
	code, _ = t29d7ReqJSON(t, rP1, "/api/supply/dispatch/link?plantId=abc", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("非法 plantId 应返回 400，实际 %d", code)
	}

	// 空 PlantIDs 返回 200 且空数据集
	rEmpty := t29d7TestRouter(db, []uint{}, 1, "/1/")
	code, emptyOut := t29d7ReqJSON(t, rEmpty, "/api/supply/dispatch/link", nil)
	if code != http.StatusOK || emptyOut["code"].(float64) != 0 {
		t.Fatalf("空 PlantIDs 应返回 200，实际 %d: %v", code, emptyOut)
	}
	emptyData := emptyOut["data"].(map[string]any)
	if len(emptyData["plants"].([]any)) != 0 || len(emptyData["dmas"].([]any)) != 0 {
		t.Fatalf("空 PlantIDs 应返回空列表: %v", emptyData)
	}

	// 验证只读：不得往指令/工单表写入任何记录
	var dispCount, leakCount int64
	db.Model(&SupDispatchOrder{}).Count(&dispCount)
	db.Model(&SupLeakOrder{}).Count(&leakCount)
	if dispCount != 0 || leakCount != 0 {
		t.Fatalf("只读接口不得写入指令或工单表: disp=%d leak=%d", dispCount, leakCount)
	}
}
