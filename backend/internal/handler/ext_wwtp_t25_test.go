package handler

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestWwSVIAndBalance(t *testing.T) {
	// X33：SV30=56%、MLSS=3600 mg/L → SVI = 56*10000/3600，超过演示阈值 150。
	svi := wwSVI(56, 3600)
	want := r1(56.0 * 10000 / 3600)
	if svi != want || svi <= 150 {
		t.Fatalf("SVI=%v want %v and >150", svi, want)
	}
	// MLSS 过低时按 800 计，避免除零。
	if wwSVI(40, 0) != r1(40*10000/800) {
		t.Fatalf("低 MLSS 应回退到 800")
	}
	// W07：闭合差 = 进水 − 出水 − 回用 − 自用 − 污泥带走。
	m3, pct := wwBalanceResidual(10000, 9430, 280, 150, 60)
	if m3 != 80 || pct != 0.8 {
		t.Fatalf("闭合差 m3=%v pct=%v", m3, pct)
	}
}

func TestWwRoutesNoConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &H{}
	r := gin.New()
	a := r.Group("/api")
	type reg struct {
		m, p string
		fn   gin.HandlerFunc
	}
	regs := []reg{
		{"GET", "/wwtp/plants/:id/unit-stats", h.wwtpUnitStats},
		{"GET", "/wwtp/plants/:id/alarm-anchors", h.wwAlarmAnchors},
		{"GET", "/wwtp/compliance", h.wwtpCompliance},
		{"GET", "/wwtp/alarms", h.wwtpAlarms},
		{"GET", "/wwtp/production/:id/detail", h.wwProductionDetail},
		{"GET", "/wwtp/quality/detail", h.wwQualityDetail},
		{"GET", "/wwtp/control/:id/suggest", h.w2Suggest},
		{"POST", "/wwtp/control/:id/adopt", h.w2Adopt},
		{"GET", "/wwtp/control/:id/eval", h.wwControlEval},
		{"GET", "/wwtp/control/logs", h.w2ControlLogs},
		{"GET", "/wwtp/safety", h.w2Safety},
		{"GET", "/wwtp/safety/gas/:id/series", h.w2GasSeries},
		{"GET", "/wwtp/predict/ext", h.wwPredictExt},
		{"GET", "/wwtp/ask/catalog", h.wwAskCatalog},
		{"GET", "/ai/predict/accuracy", h.aiPredictAccuracy},
		{"GET", "/ai/predict/:plantId", h.aiPredict},
		{"GET", "/cockpit/overview/ext", h.ckOverviewExt},
		{"GET", "/cockpit/region", h.ckRegion},
		{"GET", "/cockpit/twin/events", h.ckTwinEvents},
		{"GET", "/cockpit/twin/plant/:id", h.ckTwinPlant},
		{"GET", "/cockpit/benchmark/ext", h.ckBenchmarkExt},
		{"GET", "/cockpit/business/detail", h.ckBusinessDetail},
		{"GET", "/cockpit/safety", h.ckSafety},
		{"GET", "/cockpit/safety/map", h.ckSafetyMap},
	}
	seen := map[string]bool{}
	for _, x := range regs {
		key := x.m + " " + x.p
		if seen[key] {
			t.Fatalf("注册表重复 %s", key)
		}
		seen[key] = true
		a.Handle(x.m, x.p, x.fn)
	}
	got := map[string]int{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path]++
	}
	for k, n := range got {
		if n != 1 {
			t.Fatalf("Gin 路由重复 %s × %d", k, n)
		}
	}
	for _, x := range regs {
		key := x.m + " /api" + x.p
		if got[key] != 1 {
			t.Fatalf("未挂上 %s，实际 %+v", key, got)
		}
	}
}

func wwMount(h *H) *gin.Engine {
	r := gin.New()
	api := r.Group("/api", mw.Auth(h.Signer, h.DB))
	api.GET("/wwtp/production/:id/detail", h.wwProductionDetail)
	api.GET("/wwtp/quality/detail", h.wwQualityDetail)
	api.GET("/wwtp/control/:id/eval", h.wwControlEval)
	api.GET("/wwtp/plants/:id/alarm-anchors", h.wwAlarmAnchors)
	api.GET("/wwtp/predict/ext", h.wwPredictExt)
	api.GET("/wwtp/ask/catalog", h.wwAskCatalog)
	return r
}

func TestWwPlantScopeAndCalibers(t *testing.T) {
	h, _, grpTok, plantTok := ckTestEnv(t)
	if err := h.DB.AutoMigrate(&WwUnitSensor{}, &WwQualityFlag{}, &WwControlLog{}, &BizLabRecord{}, &BizDailyReport{}, &BizInspection{}, &BizInspectItem{}); err != nil {
		t.Fatal(err)
	}
	r := wwMount(h)

	var p1, p3 model.Plant
	if err := h.DB.Where("short_name = ?", "虎丘厂").First(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Where("short_name = ?", "金湖厂").First(&p3).Error; err != nil {
		t.Fatal(err)
	}
	// 先占住质控标记表，避免生产/水质接口补 30 天种子，后续才能锁定 4 条样本。
	holdAt := time.Now().Truncate(time.Hour)
	if err := h.DB.Create(&WwQualityFlag{PlantID: p1.ID, Code: "_hold", TS: holdAt, Q: 0, FlagCode: "N", Note: "占位，阻止全量种子"}).Error; err != nil {
		t.Fatal(err)
	}

	// 厂长令牌看不到金湖厂。
	for _, u := range []string{
		"/api/wwtp/production/" + strconv.FormatUint(uint64(p3.ID), 10) + "/detail",
		"/api/wwtp/quality/detail?plantId=" + strconv.FormatUint(uint64(p3.ID), 10),
		"/api/wwtp/predict/ext?plantId=" + strconv.FormatUint(uint64(p3.ID), 10),
		"/api/wwtp/control/" + strconv.FormatUint(uint64(p3.ID), 10) + "/eval",
	} {
		code, body := ckDoJSON(t, r, "GET", u, plantTok)
		if code != 403 || body["code"].(float64) != 403 {
			t.Fatalf("%s 应 403，实际 http=%d body=%v", u, code, body)
		}
	}

	code, body := ckDoJSON(t, r, "GET", "/api/wwtp/production/"+strconv.FormatUint(uint64(p1.ID), 10)+"/detail", plantTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("本厂生产详情失败: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	plant := data["plant"].(map[string]any)
	if plant["id"].(float64) != float64(p1.ID) {
		t.Fatalf("应返回虎丘厂，实际 %v", plant)
	}
	panel := data["processPanel"].(map[string]any)
	tmpls := panel["templates"].([]any)
	if len(tmpls) != 6 {
		t.Fatalf("工艺模板应为 6 套，实际 %d", len(tmpls))
	}
	svi := data["svi"].(map[string]any)
	if !strings.Contains(svi["caliberNote"].(string), "演示口径") || svi["threshold"].(float64) != 150 {
		t.Fatalf("SVI 口径不符合: %v", svi)
	}
	wb := data["waterBalance"].(map[string]any)
	inflow := wb["inflow"].(float64)
	got := inflow - wb["effluent"].(float64) - wb["reuse"].(float64) - wb["selfUse"].(float64) - wb["sludgeLoss"].(float64)
	if math.Abs(got-wb["residualM3"].(float64)) > 1.01 {
		t.Fatalf("水量闭合差不平衡: inflow 分项差 %.3f residual %v", got, wb["residualM3"])
	}
	energy := data["energySplit"].(map[string]any)
	if !strings.Contains(energy["tou"].(map[string]any)["note"].(string), "演示口径") {
		t.Fatalf("峰谷电价应标演示口径: %v", energy["tou"])
	}

	// W03：days=1 应测 24 条，实收 4 条（其中 1 条 q=5 维护）、缺测 20 条，有效率 3/24=12.5%。
	now := time.Now().Truncate(time.Hour)
	h.DB.Where("plant_id = ? AND code = ?", p1.ID, "cod_out").Delete(&model.MetricPoint{})
	for i, q := range []int{0, 0, 0, 5} {
		ts := now.Add(-time.Duration(i) * time.Hour)
		h.DB.Create(&model.MetricPoint{PlantID: p1.ID, Code: "cod_out", TS: ts, Value: 20})
		if q != 0 {
			h.DB.Create(&WwQualityFlag{PlantID: p1.ID, Code: "cod_out", TS: ts, Q: q, FlagCode: "M", Note: "维护"})
		}
	}
	code, body = ckDoJSON(t, r, "GET", "/api/wwtp/quality/detail?plantId="+strconv.FormatUint(uint64(p1.ID), 10)+"&code=cod_out&days=1", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("水质详情失败: %d %v", code, body)
	}
	qSum := body["data"].(map[string]any)["qSummary"].(map[string]any)
	if qSum["totalPoints"].(float64) != 24 || qSum["receivedPoints"].(float64) != 4 || qSum["missingPoints"].(float64) != 20 || qSum["validPoints"].(float64) != 3 || qSum["validRate"].(float64) != 12.5 {
		t.Fatalf("HJ356 有效率应为 3/24=12.5（实收4/缺测20），实际 %v", qSum)
	}
	permit := body["data"].(map[string]any)["permitExec"].(map[string]any)
	rows, _ := permit["list"].([]any)
	if len(rows) < 8 {
		t.Fatalf("许可执行应覆盖 8 因子，实际 %d", len(rows))
	}

	code, body = ckDoJSON(t, r, "GET", "/api/wwtp/predict/ext?plantId="+strconv.FormatUint(uint64(p1.ID), 10), grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("预测扩展失败: %d %v", code, body)
	}
	pd := body["data"].(map[string]any)
	if !strings.Contains(pd["caliberNote"].(string), "演示口径，非考核") {
		t.Fatalf("A02 应标演示口径: %v", pd["caliberNote"])
	}
	var sawTP bool
	for _, it := range pd["effluent"].([]any) {
		row := it.(map[string]any)
		if row["code"] == "tp_out" {
			sawTP = true
			if row["leadHours"].(float64) <= 0 || row["horizon"].(float64) != 24 {
				t.Fatalf("tp_out 提前量异常: %v", row)
			}
		}
	}
	if !sawTP {
		t.Fatalf("A02 应包含 tp_out: %v", pd["effluent"])
	}
	risks := pd["overflowRisks"].([]any)
	if len(risks) == 0 {
		t.Fatalf("虎丘厂合流溢流口应进入风险清单")
	}
	ruls := pd["equipmentRul"].([]any)
	if len(ruls) < 2 {
		t.Fatalf("应返回本厂设备剩余寿命，实际 %v", ruls)
	}

	h.DB.Create(&WwControlLog{PlantID: p1.ID, Loop: "sludge", Mode: "采纳建议", Suggest: 10, After: 10, SavingPct: 5})
	code, body = ckDoJSON(t, r, "GET", "/api/wwtp/control/"+strconv.FormatUint(uint64(p1.ID), 10)+"/eval", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("控制评估失败: %d %v", code, body)
	}
	sum := body["data"].(map[string]any)["summary"].(map[string]any)
	if !strings.Contains(sum["caliberNote"].(string), "演示口径，非考核") {
		t.Fatalf("X29 应标演示口径: %v", sum)
	}
	loops := body["data"].(map[string]any)["byLoop"].([]any)
	var sawSludge bool
	for _, it := range loops {
		if it.(map[string]any)["loop"] == "sludge" {
			sawSludge = true
		}
	}
	if !sawSludge {
		t.Fatalf("控制评估应包含排泥回路")
	}

	code, body = ckDoJSON(t, r, "GET", "/api/wwtp/ask/catalog", grpTok)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("问数目录失败: %d %v", code, body)
	}
	var sawAsk bool
	for _, it := range body["data"].(map[string]any)["items"].([]any) {
		row := it.(map[string]any)
		if row["name"] == "污水集中收集率" {
			sawAsk = row["askExample"] == "近7天污水集中收集率" && strings.Contains(row["caliber"].(string), "口径")
		}
	}
	if !sawAsk {
		t.Fatalf("A03 示例问题应使用指标全名")
	}
}
