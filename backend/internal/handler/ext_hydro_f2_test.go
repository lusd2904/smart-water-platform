package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestHydF2MarginsKindsSchemeClauseRate(t *testing.T) {
	mw, mg, ow, og, st := hydF2Margins(3.2, 3.5, 4)
	if mw != 0.3 || mg != 0.8 || ow || og || st != "低于警戒" {
		t.Fatalf("低于警戒 %+v %s", []any{mw, mg, ow, og}, st)
	}
	mw, mg, ow, og, st = hydF2Margins(3.6, 3.5, 4)
	if mw != -0.1 || mg != 0.4 || !ow || og || st != "超警戒" {
		t.Fatalf("超警戒 %+v %s", []any{mw, mg, ow, og}, st)
	}
	mw, mg, ow, og, st = hydF2Margins(4.2, 3.5, 4)
	if mw != -0.7 || mg != -0.2 || !ow || !og || st != "超保证" {
		t.Fatalf("超保证 %+v %s", []any{mw, mg, ow, og}, st)
	}

	rows := []HydHazard{
		{LeveeID: 1, LeveeName: "甲堤", Kind: "渗水", Status: "reported"},
		{LeveeID: 1, LeveeName: "甲堤", Kind: "渗水", Status: "closed"},
		{LeveeID: 1, LeveeName: "甲堤", Kind: "管涌", Status: "handling"},
		{LeveeID: 2, LeveeName: "乙堤", Kind: "滑坡", Status: "reported"},
		{LeveeID: 1, LeveeName: "甲堤", Kind: "其他", Status: "reported"},
	}
	kinds := hydF2CountKinds(rows)
	if len(kinds) != len(hydHazKinds) {
		t.Fatalf("类型数 %d", len(kinds))
	}
	got := map[string]gin.H{}
	sum := 0
	for _, k := range kinds {
		name := k["kind"].(string)
		got[name] = k
		sum += k["n"].(int)
	}
	if got["渗水"]["n"] != 2 || got["渗水"]["open"] != 1 || got["管涌"]["n"] != 1 || got["管涌"]["open"] != 1 {
		t.Fatalf("计数 %#v", got)
	}
	if got["滑坡"]["n"] != 1 || got["裂缝"]["n"] != 0 || got["跌窝"]["n"] != 0 || got["漫溢"]["n"] != 0 || sum != 4 {
		t.Fatalf("分布或未知类型被计入 sum=%d %#v", sum, got)
	}
	by := hydF2ByLevee(rows, map[uint]string{1: "甲堤"})
	if len(by) != 2 || by[0]["name"] != "甲堤" || by[0]["n"] != 3 {
		t.Fatalf("按堤段 %#v", by)
	}

	levels := []float64{3.10, 3.40, 3.70, 3.20}
	kM, kH := hydF2EvalScheme(levels, 3.30, 0)
	pM, pH := hydF2EvalScheme(levels, 3.30, 0.25)
	sM, sH := hydF2EvalScheme(levels, 3.30, 0.45)
	if !(kM > pM && pM > sM) || !(kH > pH && pH > sH) || kH != 2 || pH != 1 || sH != 0 {
		t.Fatalf("预演不单调 keep=%v/%d pre=%v/%d store=%v/%d", kM, kH, pM, pH, sM, sH)
	}

	var clauses []HydF2PlanClause
	for _, c := range hydF2ClauseTpls {
		clauses = append(clauses, HydF2PlanClause{Scheme: c.Scheme, Level: c.Level, No: c.No, Title: c.Title, Body: c.Body, Sort: c.Sort})
	}
	clauses = append(clauses, clauses[0])
	matched := hydF2MatchClauses(clauses, 3, "pre")
	nos := []string{}
	seen := map[string]bool{}
	for _, c := range matched {
		if seen[c.No] {
			t.Fatalf("条款重复 %s", c.No)
		}
		seen[c.No] = true
		nos = append(nos, c.No)
	}
	if !seen["YJ-3.1"] || !seen["YA-2.1"] || !seen["YA-5.1"] || seen["YA-1.1"] || seen["YA-3.1"] || seen["YJ-4.1"] {
		t.Fatalf("条款匹配 %v", nos)
	}

	if hydF2Rate(nil, 1) != 0 || hydF2Rate([]float64{1, 2, 3, 0}, 1.5) != 50 || hydF2Rate([]float64{2, 2}, 1) != 100 || hydF2Rate([]float64{1}, 1.5) != 0 {
		t.Fatalf("达标率 %v %v %v", hydF2Rate([]float64{1, 2, 3, 0}, 1.5), hydF2Rate([]float64{2, 2}, 1), hydF2Rate([]float64{1}, 1.5))
	}
	if hydF2ClampHour(99) != 72 || hydF2ClampHour(-100) != -24 || hydF2ClampHour(6) != 6 {
		t.Fatal("时刻钳位错误")
	}
	if len(hydF2Models()) != 3 {
		t.Fatal("模型族应为 3 类")
	}
	for _, m := range hydF2Models() {
		if m["caliber"] != hydF2Caliber || m["input"] == "" || m["output"] == "" || m["role"] == "" || !strings.Contains(m["demo"].(string), "演示") {
			t.Fatalf("模型说明 %#v", m)
		}
	}
}

func TestHydF2ProfilePeak(t *testing.T) {
	sec := HydF2Section{Base: model.Base{ID: 9}, BaseLv: 3.2, Rise: 0.008}
	st := HydStation{Base: model.Base{ID: 4}, Factor: 1.2}
	t0 := time.Date(2026, 7, 2, 8, 30, 0, 0, time.Local)
	nowLv, peak, levels := hydF2Window(sec, st, t0, 24)
	now2, peak2, _ := hydF2Window(sec, st, t0, 24)
	if nowLv != now2 || peak != peak2 || len(levels) != 24 || hydF2SectionLevel(sec, st, t0) != nowLv {
		t.Fatalf("剖面不稳定 now=%v peak=%v n=%d", nowLv, peak, len(levels))
	}
	max := levels[0]
	for _, v := range levels[1:] {
		if v > max {
			max = v
		}
	}
	if peak != max {
		t.Fatalf("预报最高 %v，序列最大 %v", peak, max)
	}
}

type hydF2Snap struct {
	feat, sec, plan, clause, eco, mig, flood, flog int64
}

func hydF2SnapOf(t *testing.T, db *gorm.DB) hydF2Snap {
	t.Helper()
	var s hydF2Snap
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(db.Model(&HydF2LeveeFeat{}).Count(&s.feat).Error)
	check(db.Model(&HydF2Section{}).Count(&s.sec).Error)
	check(db.Model(&HydF2Plan{}).Count(&s.plan).Error)
	check(db.Model(&HydF2PlanClause{}).Count(&s.clause).Error)
	check(db.Model(&HydF2EcoLimit{}).Count(&s.eco).Error)
	check(db.Model(&SwMigration{}).Where("`key` = ?", hydF2MigKey).Count(&s.mig).Error)
	check(db.Model(&HydFloodResponse{}).Count(&s.flood).Error)
	check(db.Model(&HydFloodLog{}).Count(&s.flog).Error)
	return s
}

func hydF2Req(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 非 JSON: %v %s", method, url, err, w.Body.String())
	}
	return w.Code, out
}

func hydF2Num(t *testing.T, m map[string]any, k string) float64 {
	t.Helper()
	v, ok := m[k].(float64)
	if !ok {
		t.Fatalf("%s 不是数字: %#v", k, m[k])
	}
	return v
}

func hydF2Obj(t *testing.T, m map[string]any, k string) map[string]any {
	t.Helper()
	v, ok := m[k].(map[string]any)
	if !ok {
		t.Fatalf("%s 不是对象: %#v", k, m[k])
	}
	return v
}

func hydF2Arr(t *testing.T, m map[string]any, k string) []any {
	t.Helper()
	v, ok := m[k].([]any)
	if !ok {
		t.Fatalf("%s 不是数组: %#v", k, m[k])
	}
	return v
}

func hydF2Data(t *testing.T, code int, body map[string]any) map[string]any {
	t.Helper()
	if code != 200 {
		t.Fatalf("HTTP %d %v", code, body)
	}
	if hydF2Num(t, body, "code") != 0 {
		t.Fatalf("业务码 %v", body)
	}
	d := hydF2Obj(t, body, "data")
	note, _ := d["note"].(string)
	if !strings.Contains(note, "演示口径") || d["caliber"] != hydF2Caliber {
		t.Fatalf("缺少口径 note=%q caliber=%v", note, d["caliber"])
	}
	return d
}

func TestHydF2API(t *testing.T) {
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
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &HydStation{}, &HydReservoir{}, &HydGate{}, &HydLevee{}, &HydHazard{}, &HydFloodResponse{}, &HydFloodLog{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Code: "G", Name: "集团", Type: "group", Path: "/1/"},
		{Base: model.Base{ID: 2}, Code: "R1", Name: "甲区区域", Type: "region", Path: "/1/2/"},
		{Base: model.Base{ID: 10}, Code: "P1", Name: "甲厂", Type: "plant", Path: "/1/2/10/"},
		{Base: model.Base{ID: 3}, Code: "R2", Name: "乙区区域", Type: "region", Path: "/1/3/"},
		{Base: model.Base{ID: 20}, Code: "P2", Name: "乙厂", Type: "plant", Path: "/1/3/20/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	p1 := SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}
	p2 := SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}
	st1 := HydStation{SupOrgRef: p1, Code: "ST1", Name: "甲站", Kind: "水文站", Factor: 1.2}
	st2 := HydStation{SupOrgRef: p2, Code: "ST2", Name: "乙站", Kind: "水文站", Factor: 1.1}
	if err := db.Create(&st1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&st2).Error; err != nil {
		t.Fatal(err)
	}
	mkLevee := func(ref SupOrgRef, st uint, code, name, river string, warn float64) HydLevee {
		lv := HydLevee{SupOrgRef: ref, Code: code, Name: name, River: river, Grade: 3, LengthKm: 6, StationID: st, BaseLv: 2.9, Warn: warn, Guard: warn + 0.6, Crest: warn + 2.2, Rise: 0.005}
		if err := db.Create(&lv).Error; err != nil {
			t.Fatal(err)
		}
		return lv
	}
	lv1 := mkLevee(p1, st1.ID, "DF1", "甲堤", "甲河", 3.4)
	mkLevee(p1, st1.ID, "DF1B", "甲堤二", "甲河", 3.55)
	lv2 := mkLevee(p2, st2.ID, "DF2", "乙堤", "乙河", 3.3)
	rs1 := HydReservoir{SupOrgRef: p1, Code: "SK1", Name: "甲库", StationID: st1.ID, Area: 20, Capacity: 800, Dead: 8, BaseLv: 12, FloodLimit: 14, Normal: 15, Design: 17, Check: 18, Crest: 19, Rise: 0.02}
	rs2 := HydReservoir{SupOrgRef: p2, Code: "SK2", Name: "乙库", StationID: st2.ID, Area: 18, Capacity: 600, Dead: 8, BaseLv: 11, FloodLimit: 13, Normal: 14, Design: 16, Check: 17, Crest: 18, Rise: 0.02}
	if err := db.Create(&rs1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&rs2).Error; err != nil {
		t.Fatal(err)
	}
	g1 := HydGate{SupOrgRef: p1, Code: "ZB1", Name: "甲闸", Kind: "节制闸", River: "甲河", Units: 3, CapFlow: 40, StationID: st1.ID}
	g2 := HydGate{SupOrgRef: p2, Code: "ZB2", Name: "乙闸", Kind: "节制闸", River: "乙河", Units: 2, CapFlow: 30, StationID: st2.ID}
	if err := db.Create(&g1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&g2).Error; err != nil {
		t.Fatal(err)
	}
	hz := []HydHazard{
		{SupOrgRef: p1, Code: "XQ1", LeveeID: lv1.ID, LeveeName: "甲堤", Kind: "渗水", Status: "reported"},
		{SupOrgRef: p1, Code: "XQ2", LeveeID: lv1.ID, LeveeName: "甲堤", Kind: "渗水", Status: "closed"},
		{SupOrgRef: p1, Code: "XQ3", LeveeID: lv1.ID, LeveeName: "甲堤", Kind: "管涌", Status: "handling"},
		{SupOrgRef: p1, Code: "XQ4", LeveeID: lv1.ID, LeveeName: "甲堤", Kind: "其他", Status: "reported"},
		{SupOrgRef: p2, Code: "XQ5", LeveeID: lv2.ID, LeveeName: "乙堤", Kind: "滑坡", Status: "reported"},
	}
	if err := db.Create(&hz).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	hydF2Migrate(h)
	before := hydF2SnapOf(t, db)
	if before.feat != 3 || before.sec != 12 || before.plan != 6 || before.clause != 16 || before.eco != 3 || before.mig != 1 {
		t.Fatalf("种子行数 %+v", before)
	}
	if before.feat+before.sec+before.plan+before.clause+before.eco > 1000 {
		t.Fatalf("超过 1000 行")
	}
	hydF2Migrate(h)
	if again := hydF2SnapOf(t, db); again != before {
		t.Fatalf("二次迁移行数变化 before=%+v after=%+v", before, again)
	}
	if err := db.Where("`key` = ?", hydF2MigKey).Delete(&SwMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	hydF2Migrate(h)
	if again := hydF2SnapOf(t, db); again != before {
		t.Fatalf("清标记后重跑不应增行 before=%+v after=%+v", before, again)
	}
	t.Setenv(hydF2ModelResultFileEnv, "")

	hold := []uint{1, 2}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: 1}, Name: "集团", Type: "group", Path: "/1/"},
			PlantIDs: append([]uint{}, hold...),
		})
	})
	api := r.Group("/api/hydro")
	api.GET("/levee/defense", h.hydF2LeveeDefense)
	api.GET("/flood/forecast", h.hydF2Forecast)
	api.GET("/flood/rehearsal", h.hydF2Rehearsal)
	api.POST("/flood/draft", h.hydF2Draft)
	api.GET("/flood/profile", h.hydF2Profile)
	api.GET("/flood/eco", h.hydF2Eco)

	hold = []uint{1}
	code, body := hydF2Req(t, r, http.MethodGet, "/api/hydro/levee/defense", nil)
	def := hydF2Data(t, code, body)
	segs := hydF2Arr(t, def, "segments")
	if len(segs) != 2 {
		t.Fatalf("厂 1 堤段 %d", len(segs))
	}
	overW := map[float64]bool{}
	overG := map[float64]bool{}
	for _, raw := range hydF2Arr(t, def, "overWarn") {
		overW[hydF2Num(t, raw.(map[string]any), "leveeId")] = true
	}
	for _, raw := range hydF2Arr(t, def, "overGuard") {
		overG[hydF2Num(t, raw.(map[string]any), "leveeId")] = true
	}
	for _, raw := range segs {
		s := raw.(map[string]any)
		name := s["name"].(string)
		if strings.Contains(name, "乙") {
			t.Fatalf("厂 1 看到了 %s", name)
		}
		if s["caliber"] != hydF2Caliber {
			t.Fatal("堤段缺少口径")
		}
		lvl, warn, guard := hydF2Num(t, s, "level"), hydF2Num(t, s, "warn"), hydF2Num(t, s, "guard")
		if hydF2Num(t, s, "marginWarn") != supR(warn-lvl, 2) || hydF2Num(t, s, "marginGuard") != supR(guard-lvl, 2) {
			t.Fatalf("距警戒/距保证 %v", s)
		}
		id := hydF2Num(t, s, "leveeId")
		if (hydF2Num(t, s, "marginWarn") < 0) != overW[id] || (hydF2Num(t, s, "marginGuard") < 0) != overG[id] {
			t.Fatalf("超限列表与余量不一致 %s", name)
		}
		state, _ := s["state"].(string)
		switch {
		case hydF2Num(t, s, "marginGuard") < 0 && state != "超保证":
			t.Fatalf("状态 %s", state)
		case hydF2Num(t, s, "marginGuard") >= 0 && hydF2Num(t, s, "marginWarn") < 0 && state != "超警戒":
			t.Fatalf("状态 %s", state)
		case hydF2Num(t, s, "marginWarn") >= 0 && state != "低于警戒":
			t.Fatalf("状态 %s", state)
		}
	}
	sum, seep := 0, false
	for _, raw := range hydF2Arr(t, def, "kinds") {
		k := raw.(map[string]any)
		n := int(hydF2Num(t, k, "n"))
		sum += n
		if k["kind"] == "渗水" && n == 2 && int(hydF2Num(t, k, "open")) == 1 {
			seep = true
		}
		if k["kind"] == "滑坡" && n != 0 {
			t.Fatal("厂 1 不应有滑坡")
		}
		if k["kind"] == "管涌" && n != 1 {
			t.Fatal("管涌计数")
		}
	}
	if len(hydF2Arr(t, def, "kinds")) != 6 || sum != 3 || !seep {
		t.Fatalf("类型合计 %d seep=%v", sum, seep)
	}
	dist := hydF2Arr(t, def, "byLevee")
	if len(dist) != 1 || dist[0].(map[string]any)["name"] != "甲堤" || hydF2Num(t, dist[0].(map[string]any), "n") != 3 {
		t.Fatalf("险情分布 %v", dist)
	}

	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/forecast", nil)
	fc := hydF2Data(t, code, body)
	h24 := hydF2Obj(t, fc, "h24")
	h72 := hydF2Obj(t, fc, "h72")
	if hydF2Num(t, h72, "volume") <= hydF2Num(t, h24, "volume") || hydF2Num(t, h24, "volume") <= 0 {
		t.Fatalf("洪量 24=%v 72=%v", h24["volume"], h72["volume"])
	}
	if hydF2Num(t, h72, "peakLevel") < hydF2Num(t, h24, "peakLevel") {
		t.Fatal("72 h 峰值水位应覆盖 24 h")
	}
	if h24["peakAt"] != "示范河下游断面" || h24["caliber"] != hydF2Caliber {
		t.Fatalf("峰值 %v", h24)
	}
	if h24["source"] != "seed" || h24["isDemo"] != true || h72["source"] != "seed" || h72["isDemo"] != true || fc["source"] != "seed" || fc["isDemo"] != true || fc["degraded"] != false {
		t.Fatalf("预计算样例必须明确标为 seed 演示数据: h24=%v top=%v", h24, fc)
	}
	if !strings.Contains(fc["summary"].(string), "示范河下游断面") || strings.Contains(fmt.Sprint(fc), "乙库") {
		t.Fatal("预报摘要或串入乙库")
	}
	t29oldtModelResult := hydF2Obj(t, fc, "modelResult")
	if t29oldtModelResult["modelName"] != "示范河道预计算演进结果" || t29oldtModelResult["dataSource"] != "seed" || t29oldtModelResult["degraded"] != false || t29oldtModelResult["isDemo"] != true {
		t.Fatalf("模型结果须保留预计算来源: %v", t29oldtModelResult)
	}
	w := hydF2Obj(t, fc, "warning")
	for _, t29oldtKey := range []string{"f24", "h24", "overLimit", "overWarn", "overGuard"} {
		if _, t29oldtOK := w[t29oldtKey]; !t29oldtOK || w[t29oldtKey] != nil {
			t.Fatalf("预计算样例没有可信预警输入，%s 应为 null: %v", t29oldtKey, w)
		}
	}
	if w["level"] != float64(0) || w["source"] != "missing" || w["isDemo"] != false || len(hydF2Arr(t, w, "triggers")) != 0 {
		t.Fatalf("缺少实测预警输入时不得生成告警: %v", w)
	}
	models := hydF2Arr(t, fc, "models")
	if len(models) != 3 {
		t.Fatal("模型卡数量")
	}
	blob := fmt.Sprint(models)
	if !strings.Contains(blob, "CNN+Transformer") || !strings.Contains(blob, "水动力") || !strings.Contains(blob, "强化学习") {
		t.Fatal("模型族缺项")
	}

	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/rehearsal", nil)
	rh := hydF2Data(t, code, body)
	schemes := hydF2Arr(t, rh, "schemes")
	if len(schemes) != 3 {
		t.Fatalf("方案数 %d", len(schemes))
	}
	var prevLv, prevDrop float64
	var prevH int
	for i, raw := range schemes {
		s := raw.(map[string]any)
		if s["caliber"] != hydF2Caliber || s["ready"] != true {
			t.Fatalf("方案未算完 %v", s["code"])
		}
		lv, drop := hydF2Num(t, s, "maxLevel"), hydF2Num(t, s, "drop")
		hours := int(hydF2Num(t, s, "overWarnHours"))
		if i > 0 && (lv >= prevLv || drop <= prevDrop || hours > prevH) {
			t.Fatalf("方案不单调 i=%d lv=%v drop=%v h=%d", i, lv, drop, hours)
		}
		prevLv, prevDrop, prevH = lv, drop, hours
		ws := fmt.Sprint(s["works"])
		if s["code"] == "pre" && (!strings.Contains(ws, "甲库") || strings.Contains(ws, "乙库")) {
			t.Fatalf("预泄工程 %s", ws)
		}
		if s["code"] == "store" && (!strings.Contains(ws, "甲闸") || !strings.Contains(ws, "蓄滞") || strings.Contains(ws, "乙闸")) {
			t.Fatalf("蓄滞工程 %s", ws)
		}
	}
	rhSum, _ := rh["summary"].(string)
	if !strings.Contains(rhSum, "维持现状") || !strings.Contains(rhSum, "预泄腾库") || !strings.Contains(rhSum, "启用蓄滞") {
		t.Fatalf("预演摘要 %s", rhSum)
	}
	if math.Abs(hydF2Num(t, schemes[1].(map[string]any), "belowKeep")-0.25) > 0.02 {
		t.Fatalf("预泄降幅 %v", schemes[1])
	}

	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/profile?hour=0", nil)
	pf := hydF2Data(t, code, body)
	secs := hydF2Arr(t, pf, "sections")
	if len(secs) != 8 || pf["river"] != "甲河" {
		t.Fatalf("剖面 %s %d", pf["river"], len(secs))
	}
	var prev float64 = -1
	for i, raw := range secs {
		s := raw.(map[string]any)
		ch := hydF2Num(t, s, "chainage")
		if i > 0 && ch <= prev {
			t.Fatalf("里程未递增 %v", ch)
		}
		prev = ch
		if hydF2Num(t, s, "crest") <= hydF2Num(t, s, "warn") || s["caliber"] != hydF2Caliber {
			t.Fatal("堤顶或口径")
		}
		hydF2Num(t, s, "level")
		hydF2Num(t, s, "fcPeak")
	}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/profile?hour=99", nil)
	if hydF2Num(t, hydF2Data(t, code, body), "hour") != 72 {
		t.Fatal("hour 上限")
	}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/profile?hour=-80", nil)
	if hydF2Num(t, hydF2Data(t, code, body), "hour") != -24 {
		t.Fatal("hour 下限")
	}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/profile?river="+url.QueryEscape("乙河"), nil)
	alt := hydF2Data(t, code, body)
	if len(hydF2Arr(t, alt, "sections")) != 0 || strings.Contains(fmt.Sprint(alt["rivers"]), "乙河") {
		t.Fatalf("厂 1 不应有乙河 %v", alt["rivers"])
	}

	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/eco", nil)
	eco := hydF2Data(t, code, body)
	el := hydF2Arr(t, eco, "sections")
	if len(el) != 2 {
		t.Fatalf("生态断面 %d", len(el))
	}
	var limit, instRate, dayRate float64
	for _, raw := range el {
		s := raw.(map[string]any)
		if strings.Contains(s["name"].(string), "乙") {
			t.Fatal("生态流量串入乙堤")
		}
		if hydF2Num(t, s, "id") == hydF2Num(t, eco, "focusId") {
			limit = hydF2Num(t, s, "limit")
			instRate = hydF2Num(t, s, "instRate")
			dayRate = hydF2Num(t, s, "dayRate")
		}
		if hydF2Num(t, s, "limit") <= 0 || hydF2Num(t, s, "instRate") < 0 || hydF2Num(t, s, "instRate") > 100 {
			t.Fatalf("达标率越界 %v", s)
		}
	}
	qs, ds := []float64{}, []float64{}
	for _, raw := range hydF2Arr(t, eco, "instant") {
		qs = append(qs, hydF2Num(t, raw.(map[string]any), "q"))
	}
	for _, raw := range hydF2Arr(t, eco, "daily") {
		ds = append(ds, hydF2Num(t, raw.(map[string]any), "q"))
	}
	if len(qs) != 24 || len(ds) != 7 || hydF2Rate(qs, limit) != instRate || hydF2Rate(ds, limit) != dayRate {
		t.Fatalf("曲线达标率 inst=%v/%v day=%v/%v n=%d/%d", hydF2Rate(qs, limit), instRate, hydF2Rate(ds, limit), dayRate, len(qs), len(ds))
	}

	hold = []uint{1, 2}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/eco", nil)
	both := hydF2Data(t, code, body)
	var other int
	for _, raw := range hydF2Arr(t, both, "sections") {
		s := raw.(map[string]any)
		if strings.Contains(s["name"].(string), "乙") {
			other = int(hydF2Num(t, s, "id"))
		}
	}
	if other == 0 {
		t.Fatal("未找到乙堤控制断面")
	}
	hold = []uint{1}
	code, body = hydF2Req(t, r, http.MethodGet, fmt.Sprintf("/api/hydro/flood/eco?id=%d", other), nil)
	if code != 404 {
		t.Fatalf("越权断面应 404，实际 %d %v", code, body)
	}

	snap := hydF2SnapOf(t, db)
	code, body = hydF2Req(t, r, http.MethodPost, "/api/hydro/flood/draft", map[string]string{"scheme": "pre"})
	drWrap := hydF2Data(t, code, body)
	if drWrap["persisted"] != false {
		t.Fatal("草稿不应标记已落库")
	}
	draft := hydF2Obj(t, drWrap, "draft")
	if draft["scheme"] != "pre" || draft["schemeName"] != "预泄腾库" || draft["caliber"] != hydF2Caliber {
		t.Fatalf("草稿头 %v", draft)
	}
	lv := int(hydF2Num(t, draft, "level"))
	if lv < 0 || lv > 4 || len(hydF2Arr(t, draft, "measures")) < 2 || len(hydF2Arr(t, draft, "works")) == 0 || len(hydF2Arr(t, draft, "duty")) == 0 {
		t.Fatalf("草稿内容 %v", draft)
	}
	nos := map[string]bool{}
	for _, raw := range hydF2Arr(t, draft, "clauses") {
		no := raw.(map[string]any)["no"].(string)
		if nos[no] {
			t.Fatalf("草稿条款重复 %s", no)
		}
		nos[no] = true
	}
	if !nos["YA-2.1"] || !nos["YA-5.1"] || nos["YA-1.1"] || nos["YA-3.1"] {
		t.Fatalf("草稿条款 %v", nos)
	}
	if lv >= 1 && lv <= 4 && !nos[fmt.Sprintf("YJ-%d.1", lv)] {
		t.Fatalf("未匹配当前等级条款 %d %v", lv, nos)
	}
	duty := fmt.Sprint(draft["duty"])
	works := fmt.Sprint(draft["works"])
	if !strings.Contains(duty, "甲区") || strings.Contains(duty, "乙区") || !strings.Contains(works, "甲库") || strings.Contains(works, "乙") {
		t.Fatalf("责任单位或工程串数据 duty=%s works=%s", duty, works)
	}
	if again := hydF2SnapOf(t, db); again != snap {
		t.Fatalf("草稿写了库 before=%+v after=%+v", snap, again)
	}
	code, body = hydF2Req(t, r, http.MethodPost, "/api/hydro/flood/draft", map[string]string{"scheme": "nope"})
	if code != 400 {
		t.Fatalf("未知方案应 400，实际 %d", code)
	}
	if again := hydF2SnapOf(t, db); again != snap {
		t.Fatal("失败草稿不应写库")
	}

	hold = nil
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/levee/defense", nil)
	empty := hydF2Data(t, code, body)
	if len(hydF2Arr(t, empty, "segments")) != 0 || len(hydF2Arr(t, empty, "kinds")) != 6 {
		t.Fatal("空 PlantIDs 应无堤段且仍给出六类计数")
	}
	for _, raw := range hydF2Arr(t, empty, "kinds") {
		if hydF2Num(t, raw.(map[string]any), "n") != 0 {
			t.Fatal("空范围不应有险情")
		}
	}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/forecast", nil)
	none := hydF2Data(t, code, body)
	t29oldtNoScopeH24 := hydF2Obj(t, none, "h24")
	if _, t29oldtVolumeOK := t29oldtNoScopeH24["volume"]; !t29oldtVolumeOK || t29oldtNoScopeH24["volume"] != nil || t29oldtNoScopeH24["source"] != "missing" || none["source"] != "missing" || strings.Contains(fmt.Sprint(none), "甲库") {
		t.Fatal("空范围不应返回水库")
	}
	code, body = hydF2Req(t, r, http.MethodGet, "/api/hydro/flood/rehearsal", nil)
	if len(hydF2Arr(t, hydF2Data(t, code, body), "schemes")) != 0 {
		t.Fatal("空范围不应返回方案")
	}
}

func TestHydF2EcoRateDirection(t *testing.T) {
	e := HydF2EcoLimit{Base: model.Base{ID: 7}, BaseQ: 1, Gain: 0, LimitQ: 100}
	st := HydStation{Base: model.Base{ID: 3}, Factor: 1}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)
	_, _, ir, dr, inst, avg := hydF2EcoSeries(e, st, now)
	if ir != 0 || dr != 0 || inst >= e.LimitQ || avg >= e.LimitQ {
		t.Fatalf("基流低于批准下限时达标率应为 0，instRate=%v dayRate=%v q=%v avg=%v", ir, dr, inst, avg)
	}
	e.LimitQ = 0.01
	_, _, ir, dr, inst, avg = hydF2EcoSeries(e, st, now)
	if ir != 100 || dr != 100 || inst < e.LimitQ || avg < e.LimitQ {
		t.Fatalf("流量不低于批准下限时达标率应为 100，instRate=%v dayRate=%v q=%v avg=%v limit=%v", ir, dr, inst, avg, e.LimitQ)
	}
}
