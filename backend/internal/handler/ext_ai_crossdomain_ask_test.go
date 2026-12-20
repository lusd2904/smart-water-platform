package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/config"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var layoutAskHints18 = []string{
	// cockpit
	"本月各厂出水达标率排名",
	"今日未处理预警有哪些",
	"本月处理水量同比",
	// wwtp
	"今日出水 COD 和氨氮均值",
	"本周电耗最高的厂站",
	"当前故障设备有哪些",
	// drainage
	"当前积水点有哪些",
	"泵站本周运行时长",
	"液位超警戒的管网点",
	// supply
	"今日供水量与压力合格率",
	"本月漏损率",
	"水质超标监测点",
	// hydro
	"当前水位超警戒的站点",
	"未来 24 小时降雨",
	"在建水利工程进度",
	// ai
	"今日 AI 识别事件汇总",
	"本周预警误报率",
	"模型调用次数排名",
}

var crossDomainAssistantQuestions = []string{
	"帮我生成今日交接班简报",
	"当前超汛限水库有哪些",
	"供水CJJ92漏损和MNF情况",
	"各厂总处理水量和达标率",
	"最近未关闭告警有几条",
	"二次供水泵房运行情况",
	"当前积水点与超警戒液位",
	"排水泵站运行和溢流风险",
	"排口水质达标情况",
	"面雨量和未来24小时预报",
	"堤防安全监测和隐患数量",
	"本周AI节能推荐采纳率",
	"当前视觉识别告警有哪些",
	"最新氨氮预测趋势",
}

func crossTestOpenDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:cross_ask_"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func crossTestRouter(h *H, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", sc); c.Next() })
	r.POST("/api/ai/ask", h.aiAsk)
	r.POST("/api/ai/query", h.aiQuery)
	r.POST("/api/ai/assistant/chat", h.aiAssistant)
	return r
}

func crossTestPost(t *testing.T, r *gin.Engine, path string, body any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST %s status=%d body=%s", path, w.Code, w.Body.String())
	}
	var env struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("POST %s json err=%v body=%s", path, err, w.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("POST %s code=%d msg=%s", path, env.Code, env.Msg)
	}
	return env.Data
}

func TestAIUnitFixesSupplyContextAndLimitNote(t *testing.T) {
	ms := []ai.MetricDesc{
		{Code: "inflow", Name: "处理水量", Unit: "m³", Synonyms: "进水量,处理量,水量"},
		{Code: "cod_out", Name: "出水COD", Unit: "mg/L", Synonyms: "出水化学需氧量"},
		{Code: "tn_out", Name: "出水总氮", Unit: "mg/L", Synonyms: "出水TN"},
	}
	sort.Slice(ms, func(i, j int) bool { return len(ms[i].Name) > len(ms[j].Name) })
	cat := ai.Catalog{Metrics: ms, Plants: []ai.PlantDesc{{ID: 1, Name: "金湖水质净化厂", Short: "金湖厂"}}}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)

	for _, q := range []string{"今日供水量与压力合格率", "供水CJJ92漏损和MNF情况", "出厂水余氯和水量", "管网漏损水量"} {
		parsed, err := ai.RuleParseAt(q, cat, now)
		if err == nil {
			for _, m := range parsed.Metrics {
				if m == "inflow" {
					t.Fatalf("供水语境 %q 不应将水量映射到污水 inflow: %+v", q, parsed)
				}
			}
		}
	}

	// 非浓度指标（%）限值比较绝不拼接 mg/L
	oldLimits := ai.Limits
	defer func() { ai.Limits = oldLimits }()
	ai.Limits = map[string]float64{"leak_rate_rbl": 12, "tn_out": 10, "fullness": 0.8}

	rLeak := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"leak_rate_rbl"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "this_month"}},
		Columns: []dsl.Column{{Key: "dim", Name: "DMA"}, {Key: "leak_rate_rbl", Name: "漏损率", Unit: "%"}},
		Rows:    []map[string]any{{"dim": "一区", "leak_rate_rbl": 9.6}, {"dim": "二区", "leak_rate_rbl": 13.2}},
	}
	sLeak := ai.Narrate(rLeak)
	if strings.Contains(sLeak, "mg/L") || strings.Contains(sLeak, "排放限值") {
		t.Fatalf("漏损率结论不应包含 mg/L 或排放限值: %s", sLeak)
	}
	if !strings.Contains(sLeak, "12%") {
		t.Fatalf("漏损率结论应按真实单位 %% 输出限值: %s", sLeak)
	}

	rFull := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"fullness"}, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}},
		Columns: []dsl.Column{{Key: "dim", Name: "管段"}, {Key: "fullness", Name: "充满度", Unit: "无量纲"}},
		Rows:    []map[string]any{{"dim": "管段A", "fullness": 0.65}},
	}
	if sFull := ai.Narrate(rFull); strings.Contains(sFull, "mg/L") {
		t.Fatalf("充满度结论不应包含 mg/L: %s", sFull)
	}

	// 污水排放浓度指标保持原有排放限值 mg/L 口径
	rTN := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"tn_out"}, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}},
		Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "tn_out", Name: "出水总氮", Unit: "mg/L"}},
		Rows:    []map[string]any{{"dim": "金湖厂", "tn_out": 7.5}},
	}
	if sTN := ai.Narrate(rTN); !strings.Contains(sTN, "对照排放限值 10 mg/L") {
		t.Fatalf("污水出水指标应保留排放限值 mg/L: %s", sTN)
	}
}

func TestCrossDomainAskEmptyDBHonestAndNoPanic(t *testing.T) {
	db := crossTestOpenDB(t) // 完全空库，无任何业务表
	h := &H{DB: db, TS: ts.SQLStore{DB: db}, AI: ai.New(config.Config{LLMDisplayName: "苏水智脑·水务大模型"})}
	sc := &mw.Scope{Role: "admin", Org: model.Org{Name: "测试水务集团", Type: "group"}, PlantIDs: []uint{1, 2, 4}}
	r := crossTestRouter(h, sc)

	for _, q := range append(append([]string{}, layoutAskHints18...), crossDomainAssistantQuestions...) {
		data := crossTestPost(t, r, "/api/ai/ask", map[string]string{"question": q})
		ans, _ := data["answer"].(string)
		if ans == "" {
			t.Fatalf("空库提问 %q 返回空回答", q)
		}
		if strings.Contains(ans, "mg/L") {
			t.Fatalf("空库提问 %q 不应出现 mg/L: %s", q, ans)
		}
		if q != "今日出水 COD 和氨氮均值" && q != "本周电耗最高的厂站" {
			if strings.Contains(ans, "没识别到要查的指标") {
				t.Fatalf("空库跨域问句 %q 不应报没识别到指标: %s", q, ans)
			}
		}
		// 空库下 /api/ai/assistant/chat 必须无 panic（r["result"] 为 nil 时不触发类型断言崩溃）
		chat := crossTestPost(t, r, "/api/ai/assistant/chat", map[string]string{"message": q})
		if reply, _ := chat["reply"].(string); reply == "" {
			t.Fatalf("空库助手提问 %q 返回空 reply", q)
		}
	}
}

func TestCrossDomainAskSeededFullMatrixAndScopeIsolation(t *testing.T) {
	models := append(model.All(),
		&WwtpPermitLimit{}, &CockpitProject{}, &SafetyHazard{}, &CkMajorHazard{},
		&SupPlant{}, &SupDma{}, &SupDailyMeter{}, &SupDmaDailyMeter{}, &SupPumphouse{}, &SupQualityPoint{},
		&IotDevice{}, &IotBind{}, &t29i7IotPointLatest{},
		&DrWaterlogPoint{}, &DrWaterlogReading{}, &DrPumpEnv{}, &DrOverflowEvent{}, &DrOutfallMeta{}, &DrBlackOdor{}, &DrRiverSection{},
		&HydStation{}, &HydReservoir{}, &HydLevee{}, &HydHazard{}, &HydProject{}, &HydSafetyPoint{},
		&HydDemoRainHourly{}, &HydDemoForecast24h{}, &HydDemoAssetReading{},
		&AIVisionAlgo{}, &AICamera{}, &AIVisionEvent{}, &WwControlLog{}, &AIAgentReport{},
	)
	db := crossTestOpenDB(t, models...)
	h := &H{DB: db, TS: ts.SQLStore{DB: db}, AI: ai.New(config.Config{LLMDisplayName: "苏水智脑·水务大模型"})}

	// 1. 厂站：1=虎丘厂，2=阳澄厂，4=金湖厂
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 11, Name: "虎丘净水厂", ShortName: "虎丘厂", Capacity: 5, Status: "running"},
		{Base: model.Base{ID: 2}, OrgID: 12, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8, Status: "running"},
		{Base: model.Base{ID: 4}, OrgID: 14, Name: "金湖水质净化厂", ShortName: "金湖厂", Capacity: 20, Status: "running"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	defs := []model.MetricDef{
		{Code: "inflow", Name: "处理水量", Unit: "m³", Category: "水量", Agg: "sum", Synonyms: "进水量,处理量,水量"},
		{Code: "power", Name: "用电量", Unit: "kWh", Category: "能耗", Agg: "sum", Synonyms: "电耗,耗电量"},
		{Code: "cod_out", Name: "出水COD", Unit: "mg/L", Category: "出水水质", Agg: "avg", Synonyms: "出水化学需氧量", Limit: 30},
		{Code: "nh3_out", Name: "出水氨氮", Unit: "mg/L", Category: "出水水质", Agg: "avg", Synonyms: "出水NH3-N", Limit: 1.5},
		{Code: "tn_out", Name: "出水总氮", Unit: "mg/L", Category: "出水水质", Agg: "avg", Synonyms: "出水TN", Limit: 10},
		{Code: "tp_out", Name: "出水总磷", Unit: "mg/L", Category: "出水水质", Agg: "avg", Synonyms: "出水TP", Limit: 0.3},
	}
	db.Create(&defs)
	h.aiLoadLimits()

	// 2. 污水时序数据（近 10 天逐时，确保 预测/达标/今日均值/本周电耗/同比 均有真实数据）
	now := time.Now().Truncate(time.Hour)
	var mpts []model.MetricPoint
	for _, pid := range []uint{1, 2, 4} {
		for hOff := -240; hOff <= 0; hOff++ {
			tsPt := now.Add(time.Duration(hOff) * time.Hour)
			cod := 18.0
			if pid == 1 && hOff > -4 {
				cod = 36.0 // 虎丘厂近4小时超标
			}
			mpts = append(mpts,
				model.MetricPoint{PlantID: pid, Code: "inflow", TS: tsPt, Value: 1000 + float64(pid)*200},
				model.MetricPoint{PlantID: pid, Code: "power", TS: tsPt, Value: 300 + float64(pid)*50},
				model.MetricPoint{PlantID: pid, Code: "cod_out", TS: tsPt, Value: cod},
				model.MetricPoint{PlantID: pid, Code: "nh3_out", TS: tsPt, Value: 0.65 + float64(pid)*0.05},
				model.MetricPoint{PlantID: pid, Code: "tn_out", TS: tsPt, Value: 7.2},
				model.MetricPoint{PlantID: pid, Code: "tp_out", TS: tsPt, Value: 0.18},
			)
		}
	}
	db.CreateInBatches(&mpts, 200)

	// 3. 告警、工单、设备、重大危险源与隐患
	db.Create(&[]model.Alarm{
		{PlantID: 1, Level: 1, Category: "水质", Source: "rule", Title: "虎丘厂COD超限", Status: "open"},
		{PlantID: 4, Level: 2, Category: "设备", Source: "ai", Title: "金湖厂2#鼓风机振动偏高", Status: "open"},
	})
	db.Create(&[]model.WorkOrder{
		{Code: "WO-1", PlantID: 1, Type: "维修", Title: "虎丘格栅检修", Priority: 1, Status: "pending"},
		{Code: "WO-4", PlantID: 4, Type: "巡检", Title: "金湖巡检", Priority: 2, Status: "processing"},
	})
	db.Create(&[]model.Device{
		{PlantID: 1, StationID: 10, StationType: "pump", Code: "DEV-1", Name: "虎丘1#潜污泵", Category: "水泵", Status: "fault", Health: 45, RunHours: 1200},
		{PlantID: 4, StationID: 40, StationType: "pump", Code: "DEV-4", Name: "金湖2#鼓风机", Category: "鼓风机", Status: "fault", Health: 52, RunHours: 3400},
	})
	db.Create(&[]CkMajorHazard{
		{PlantID: 1, Code: "MH-1", Name: "虎丘次氯酸钠罐区", Kind: "危化品", Level: "二级", Status: "正常"},
		{PlantID: 4, Code: "MH-4", Name: "金湖沼气柜", Kind: "沼气", Level: "一级", Status: "正常"},
	})
	db.Create(&[]SafetyHazard{{Code: "HZ-4", PlantID: 4, Level: "一般", Title: "护栏松动", Status: "待整改", FoundAt: now, Deadline: now.Add(-24 * time.Hour)}})

	// 4. 供水：SupDailyMeter + SupDma + SupDmaDailyMeter + SupPumphouse + SupQualityPoint + IoT
	todayStr := now.Format("2006-01-02")
	db.Create(&[]SupDailyMeter{
		{PlantID: 1, StatDate: todayStr, SupplyWanM3: 12.5, SalesWanM3: 11.1, PressOkCount: 18, PressTotalCount: 20},
		{PlantID: 4, StatDate: todayStr, SupplyWanM3: 28.0, SalesWanM3: 25.8, PressOkCount: 29, PressTotalCount: 30},
	})
	db.Create(&[]SupDma{
		{Base: model.Base{ID: 101}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "DMA-1", Name: "虎丘老城DMA", PipeKm: 24},
		{Base: model.Base{ID: 104}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "DMA-4", Name: "金湖园区DMA", PipeKm: 36},
	})
	db.Create(&[]SupDmaDailyMeter{
		{DmaID: 101, PlantID: 1, StatDate: todayStr, SupplyM3: 5000, SalesM3: 4100, NrwPct: 18.0, RwlPct: 16.5, CorrTotalPct: 2.5, RblPct: 14.0, CjjGrade: "超标", MnfM3h: 48.0, NightLegitM3h: 20.0, NetLeakM3h: 28.0, MnfLimitM3h: 37.5, MnfOver: true, NoiseSuspects: 3, PressMPa: 0.31, PressOk: true},
		{DmaID: 104, PlantID: 4, StatDate: todayStr, SupplyM3: 8000, SalesM3: 7280, NrwPct: 9.0, RwlPct: 8.6, CorrTotalPct: 1.8, RblPct: 6.8, CjjGrade: "一级", MnfM3h: 24.5, NightLegitM3h: 18.0, NetLeakM3h: 6.5, MnfLimitM3h: 35.5, MnfOver: false, NoiseSuspects: 0, PressMPa: 0.36, PressOk: true},
	})
	db.Create(&[]SupPumphouse{
		{Base: model.Base{ID: 201}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "PH-1", Name: "虎丘一期泵房", Mode: "变频", Households: 1200, Status: "running", LastClean: now.AddDate(0, -8, 0).Format("2006-01-02")},
		{Base: model.Base{ID: 204}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "PH-4", Name: "金湖新城泵房", Mode: "叠压", Households: 2600, Status: "running", LastClean: now.AddDate(0, -2, 0).Format("2006-01-02")},
	})
	db.Create(&[]SupQualityPoint{
		{Base: model.Base{ID: 301}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "SQ-1", Name: "虎丘末梢点", Kind: "tap"},
		{Base: model.Base{ID: 304}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "SQ-4", Name: "金湖出厂点", Kind: "factory"},
	})
	db.Create(&[]model.MonitorPoint{
		{Base: model.Base{ID: 401}, PlantID: 1, Code: "MP-Q1", Name: "虎丘管网浊度点", Kind: "quality", Target: "outfall", Unit: "NTU", Limit: 1.0, Online: true, Last: 1.8},
		{Base: model.Base{ID: 402}, PlantID: 1, Code: "MP-L1", Name: "虎丘干管液位站", Kind: "level", Target: "manhole", Unit: "m", Limit: 3.0, Online: true, Last: 3.6},
		{Base: model.Base{ID: 404}, PlantID: 4, Code: "MP-L4", Name: "金湖主干管液位点", Kind: "level", Target: "manhole", Unit: "m", Limit: 3.2, Online: true, Last: 3.5},
	})

	// 5. 排水：积水点、泵站、溢流事件、排口
	db.Create(&[]DrWaterlogPoint{
		{ID: 501, PlantID: 1, Code: "WL-1", Name: "虎丘下穿通道", Road: "虎丘路"},
		{ID: 504, PlantID: 4, Code: "WL-4", Name: "金湖大道立交", Road: "金湖路"},
	})
	db.Create(&[]DrWaterlogReading{
		{PointID: 501, TS: now, Depth: 22.5},
		{PointID: 504, TS: now, Depth: 18.2},
	})
	db.Create(&[]model.PumpStation{
		{Base: model.Base{ID: 10}, PlantID: 1, Code: "PS-1", Name: "虎丘雨水泵站", Kind: "rain", Capacity: 3600, Status: "running", Level: 4.1},
		{Base: model.Base{ID: 40}, PlantID: 4, Code: "PS-4", Name: "金湖排涝泵站", Kind: "rain", Capacity: 5400, Status: "running", Level: 3.8},
	})
	db.Create(&[]DrOverflowEvent{
		{PlantID: 1, OutfallID: 1, Code: "OF-EV-1", WellName: "虎丘1#截流井", River: "运河", PeakLevel: 4.2, Active: true, Source: "measured", Valid: true},
	})
	db.Create(&[]model.Outfall{
		{Base: model.Base{ID: 1}, PlantID: 1, Code: "OF-1", Kind: "rain", River: "运河", DryFlow: true, Status: "normal"},
		{Base: model.Base{ID: 4}, PlantID: 4, Code: "OF-4", Kind: "plant", River: "金鸡湖", DryFlow: false, Status: "normal"},
	})
	db.Create(&[]DrOutfallMeta{{PlantID: 1, OutfallID: 1, Stage: "monitored"}, {PlantID: 4, OutfallID: 4, Stage: "closed"}})
	db.Create(&[]DrBlackOdor{{PlantID: 4, Code: "HC-4", WaterName: "金湖支浜", River: "金鸡湖", Grade: "none", DO: 5.5, NH3: 0.9, TransparencyCm: 48, SampledAt: now}})

	// 6. 水利：水库（1 座超汛限在虎丘=1，1 座正常在金湖=4）、堤防、降雨与预报、工程与隐患
	db.Create(&[]HydStation{
		{Base: model.Base{ID: 601}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "HS-1", Name: "虎丘雨量站", Kind: "雨量站", Factor: 1},
		{Base: model.Base{ID: 604}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "HS-4", Name: "金湖雨量站", Kind: "雨量站", Factor: 1},
	})
	db.Create(&[]HydReservoir{
		{Base: model.Base{ID: 701}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "SK-1", Name: "天池水库", Scale: "中型", StationID: 601, FloodLimit: 14.5, Normal: 15.0, Design: 17.0},
		{Base: model.Base{ID: 704}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "SK-4", Name: "金湖调蓄水库", Scale: "小(1)型", StationID: 604, FloodLimit: 12.0, Normal: 12.5, Design: 14.0},
	})
	db.Create(&[]HydLevee{
		{Base: model.Base{ID: 801}, SupOrgRef: SupOrgRef{PlantID: 1}, Code: "DF-1", Name: "虎丘西堤", River: "运河", LengthKm: 5.2, Warn: 3.8, Guard: 4.3, RiskPoints: 2},
		{Base: model.Base{ID: 804}, SupOrgRef: SupOrgRef{PlantID: 4}, Code: "DF-4", Name: "金湖东堤", River: "金鸡湖", LengthKm: 6.4, Warn: 3.5, Guard: 4.0, RiskPoints: 1},
	})
	db.Create(&[]HydDemoAssetReading{
		{Kind: "reservoir", ObjectID: 701, PlantID: 1, Value: 14.95, UpdatedAt: now}, // 超汛限 +0.45m
		{Kind: "reservoir", ObjectID: 704, PlantID: 4, Value: 11.40, UpdatedAt: now}, // 未超汛限
		{Kind: "levee", ObjectID: 801, PlantID: 1, Value: 3.92, UpdatedAt: now},      // 超警戒 +0.12m
		{Kind: "levee", ObjectID: 804, PlantID: 4, Value: 3.10, UpdatedAt: now},
	})
	endUTC := now.UTC().Truncate(time.Hour)
	db.Create(&[]HydDemoRainHourly{
		{PlantID: 1, StationID: 601, At: endUTC.Add(-2 * time.Hour), MM: 12.5},
		{PlantID: 4, StationID: 604, At: endUTC.Add(-2 * time.Hour), MM: 8.0},
	})
	db.Create(&[]HydDemoForecast24h{
		{PlantID: 1, StationID: 601, At: endUTC.Add(3 * time.Hour), MM: 18.0},
		{PlantID: 4, StationID: 604, At: endUTC.Add(3 * time.Hour), MM: 10.5},
	})
	db.Create(&[]HydHazard{
		{SupOrgRef: SupOrgRef{PlantID: 1}, Code: "HYHZ-1", LeveeID: 801, LeveeName: "虎丘西堤", Kind: "渗水", Grade: "较大", Status: "reported"},
		{SupOrgRef: SupOrgRef{PlantID: 4}, Code: "HYHZ-4", LeveeID: 804, LeveeName: "金湖东堤", Kind: "裂缝", Grade: "一般", Status: "handling"},
	})
	db.Create(&[]HydProject{
		{SupOrgRef: SupOrgRef{PlantID: 4}, Code: "HP-4", Name: "金湖防洪闸改造", Kind: "水闸", SafetyClass: 2, InspectPlan: 10, InspectDone: 8, Defects: 1},
	})
	db.Create(&[]CockpitProject{
		{Code: "CP-4", Name: "金湖智慧泵闸扩容工程", Type: "泵站", PlantID: 4, Budget: 1200, Spent: 800, Progress: 68.5, Status: "在建", Start: now.AddDate(0, -3, 0), PlanEnd: now.AddDate(0, 3, 0)},
	})
	db.Create(&[]HydSafetyPoint{{SupOrgRef: SupOrgRef{PlantID: 4}, Code: "SP-4", Name: "金湖东堤渗压计", Kind: "渗压", ObjectKind: "levee", ObjectID: 804}})

	// 7. AI 中心：视觉事件、节能控制采纳日志、智能体报告
	db.Create(&[]AIVisionEvent{
		{Base: model.Base{CreatedAt: now}, GenKey: "v1", PlantID: 1, CameraName: "虎丘周界", Algo: "intrusion", AlgoName: "人员闯入识别", Level: 2, Status: "false"},
		{Base: model.Base{CreatedAt: now}, GenKey: "v2", PlantID: 4, CameraName: "金湖脱水机房", Algo: "helmet", AlgoName: "安全帽佩戴识别", Level: 3, Status: "confirmed"},
		{Base: model.Base{CreatedAt: now}, GenKey: "v3", PlantID: 4, CameraName: "金湖沉砂池", Algo: "float", AlgoName: "漂浮物/浮泥识别", Level: 3, Status: "pending"},
	})
	db.Create(&[]WwControlLog{
		{Base: model.Base{CreatedAt: now}, PlantID: 1, Loop: "aeration", LoopName: "精准曝气", Mode: "采纳建议", SavingPct: 9.2},
		{Base: model.Base{CreatedAt: now}, PlantID: 4, Loop: "aeration", LoopName: "精准曝气", Mode: "采纳建议", SavingPct: 11.4},
		{Base: model.Base{CreatedAt: now}, PlantID: 4, Loop: "carbon", LoopName: "智能碳源", Mode: "人工修改", SavingPct: 0},
	})
	db.Create(&[]AIAgentReport{{PlantID: 4, Agent: "水质研判智能体", Title: "总氮研判", Verdict: "agree"}})

	// ---- 测试集团视角 ----
	groupScope := &mw.Scope{Role: "admin", Org: model.Org{Name: "苏州市水务集团", Type: "group"}, PlantIDs: []uint{1, 2, 4}}
	groupRouter := crossTestRouter(h, groupScope)

	// 18 条 ASK_HINTS 全部必须有效命中且不报错
	for _, q := range layoutAskHints18 {
		data := crossTestPost(t, groupRouter, "/api/ai/ask", map[string]string{"question": q})
		ans, _ := data["answer"].(string)
		if ans == "" || strings.Contains(ans, "没识别到要查的指标") || strings.Contains(ans, "查询未通过校验") {
			t.Fatalf("ASK_HINT %q 识别或取数失败: %v", q, data)
		}
	}

	// 验证 “本月漏损率” 绝不含 mg/L，且 “今日供水量与压力合格率” 绝不误算为污水 inflow
	leakResp := crossTestPost(t, groupRouter, "/api/ai/ask", map[string]string{"question": "本月漏损率"})
	leakAns, _ := leakResp["answer"].(string)
	if strings.Contains(leakAns, "mg/L") || !strings.Contains(leakAns, "%") || !strings.Contains(leakAns, "RBL") {
		t.Fatalf("本月漏损率回答口径错误: %s", leakAns)
	}
	supResp := crossTestPost(t, groupRouter, "/api/ai/ask", map[string]string{"question": "今日供水量与压力合格率"})
	supAns, _ := supResp["answer"].(string)
	if !strings.Contains(supAns, "40.50") || !strings.Contains(supAns, "94.0%") || strings.Contains(supAns, "处理水量") {
		t.Fatalf("今日供水量与压力合格率回答错误（应为 40.50 万m³ 与 94.0%%，不能误算为污水）: %s", supAns)
	}

	// 验证所有跨域问句通过 /api/ai/assistant/chat：无 panic、有真实数据、有 ask 卡片
	for _, q := range crossDomainAssistantQuestions {
		chat := crossTestPost(t, groupRouter, "/api/ai/assistant/chat", map[string]string{"message": q})
		reply, _ := chat["reply"].(string)
		if reply == "" || strings.Contains(reply, "没识别到要查的指标") {
			t.Fatalf("assistant %q 失败: %v", q, chat)
		}
	}
	resvChat := crossTestPost(t, groupRouter, "/api/ai/assistant/chat", map[string]string{"message": "当前超汛限水库有哪些"})
	if !strings.Contains(resvChat["reply"].(string), "天池水库") || !strings.Contains(resvChat["reply"].(string), "0.45") {
		t.Fatalf("超汛限水库应列出天池水库与超限值: %v", resvChat["reply"])
	}

	// ---- 测试 jinhu 单厂权限隔离 ----
	jinhuScope := &mw.Scope{Role: "plant_mgr", Org: model.Org{Name: "金湖水质净化厂", Type: "plant"}, PlantIDs: []uint{4}}
	jinhuRouter := crossTestRouter(h, jinhuScope)

	// 越权指定虎丘厂必须拦截
	denied := crossTestPost(t, jinhuRouter, "/api/ai/ask", map[string]string{"question": "虎丘厂今日供水量与压力合格率"})
	if isDenied, _ := denied["denied"].(bool); !isDenied {
		t.Fatalf("jinhu 查询虎丘厂应被权限拦截: %v", denied)
	}

	// 集团/跨域问句只看金湖厂，绝不泄漏虎丘厂/天池水库/阳澄厂数据
	for _, q := range []string{"帮我生成今日交接班简报", "当前超汛限水库有哪些", "供水CJJ92漏损和MNF情况", "各厂总处理水量和达标率", "今日 AI 识别事件汇总"} {
		resp := crossTestPost(t, jinhuRouter, "/api/ai/assistant/chat", map[string]string{"message": q})
		reply, _ := resp["reply"].(string)
		if strings.Contains(reply, "虎丘") || strings.Contains(reply, "阳澄") || strings.Contains(reply, "天池水库") {
			t.Fatalf("jinhu 提问 %q 越权泄漏他厂信息: %s", q, reply)
		}
	}
}

func TestCrossDomainSupplyCjj92NeverSubstitutesNRWForRBL(t *testing.T) {
	db := crossTestOpenDB(t, &model.Plant{}, &SupDailyMeter{}, &SupDma{}, &SupDmaDailyMeter{})
	db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "平江厂", ShortName: "平江厂"})
	todayStr := time.Now().Format("2006-01-02")
	// 只有供售水日计量，无 DMA 修正台账
	db.Create(&SupDailyMeter{PlantID: 1, StatDate: todayStr, SupplyWanM3: 10.0, SalesWanM3: 8.5})

	h := &H{DB: db, AI: ai.New(config.Config{LLMDisplayName: "苏水智脑·水务大模型"})}
	sc := &mw.Scope{Role: "admin", Org: model.Org{Name: "测试集团", Type: "group"}, PlantIDs: []uint{1}}
	r := crossTestRouter(h, sc)

	resp := crossTestPost(t, r, "/api/ai/ask", map[string]string{"question": "供水CJJ92漏损和MNF情况"})
	ans, _ := resp["answer"].(string)
	if !strings.Contains(ans, "缺测") || !strings.Contains(ans, "不以产销差替代漏损率") || strings.Contains(ans, "mg/L") {
		t.Fatalf("缺测 DMA 修正项时严禁用 NRW 替代 RBL: %s", ans)
	}
}
