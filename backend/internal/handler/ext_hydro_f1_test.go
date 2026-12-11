package handler

import (
	"encoding/json"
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

func TestHydF1InterpStorage(t *testing.T) {
	levels := []float64{20, 10}
	stores := []float64{300, 100}
	if math.Abs(hydF1InterpStorage(levels, stores, 15)-200) > 1e-9 {
		t.Fatalf("中点插值应为 200，得到 %v", hydF1InterpStorage(levels, stores, 15))
	}
	if hydF1InterpStorage(levels, stores, 10) != 100 || hydF1InterpStorage(levels, stores, 5) != 100 {
		t.Fatal("左端及以外应取端点库容")
	}
	if hydF1InterpStorage(levels, stores, 25) != 300 {
		t.Fatal("右端以外应取端点库容")
	}
	if hydF1InterpStorage(nil, nil, 1) != 0 || hydF1InterpStorage([]float64{1}, []float64{1, 2}, 1) != 0 {
		t.Fatal("空曲线或长度不一致应返回 0")
	}
}

func TestHydF1RainCapMm(t *testing.T) {
	// (100-60) 万m³ × 10 / 20 km² = 20 mm
	if math.Abs(hydF1RainCapMm(100, 60, 20)-20) > 1e-9 {
		t.Fatalf("纳雨应为 20 mm，得到 %v", hydF1RainCapMm(100, 60, 20))
	}
	if math.Abs(hydF1RainCapMm(50, 80, 10)-(-30)) > 1e-9 {
		t.Fatal("库容倒挂时应得到负值")
	}
	if hydF1RainCapMm(100, 60, 0) != 0 || hydF1RainCapMm(math.NaN(), 1, 1) != 0 {
		t.Fatal("面积非正或非数应返回 0")
	}
}

func TestHydF1InterpDischarge(t *testing.T) {
	pts := []hydF1GateSample{
		{0, 2, 0}, {0, 4, 0},
		{100, 2, 10}, {100, 4, 30},
	}
	if math.Abs(hydF1InterpDischarge(pts, 50, 3)-10) > 1e-9 {
		t.Fatalf("双线性中点应为 10，得到 %v", hydF1InterpDischarge(pts, 50, 3))
	}
	if math.Abs(hydF1InterpDischarge(pts, 100, 2)-10) > 1e-9 {
		t.Fatal("节点值应原样返回")
	}
	if math.Abs(hydF1InterpDischarge(pts, 0, 3)) > 1e-9 {
		t.Fatal("零开度泄量应为 0")
	}
	if math.Abs(hydF1InterpDischarge(pts, 100, 5)-30) > 1e-9 {
		t.Fatal("水位超出曲线应取端点")
	}
	if hydF1InterpDischarge(nil, 50, 3) != 0 {
		t.Fatal("空曲线应返回 0")
	}
}

func TestHydF1Arrived(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)
	if !hydF1Arrived(now.Add(-2*time.Hour), now, hydF1HydroLimit) {
		t.Fatal("恰好 2 小时应算水文到报")
	}
	if hydF1Arrived(now.Add(-2*time.Hour-time.Minute), now, hydF1HydroLimit) {
		t.Fatal("超过 2 小时不应算水文到报")
	}
	last3 := now.Add(-3 * time.Hour)
	if hydF1Arrived(last3, now, hydF1HydroLimit) {
		t.Fatal("滞后 3 小时不应算水文到报")
	}
	if !hydF1Arrived(last3, now, hydF1EngLimit) {
		t.Fatal("滞后 3 小时仍在工程 6 小时心跳内")
	}
	if !hydF1Arrived(now.Add(-6*time.Hour), now, hydF1EngLimit) {
		t.Fatal("恰好 6 小时应算工程到报")
	}
	if hydF1Arrived(now.Add(-6*time.Hour-time.Minute), now, hydF1EngLimit) {
		t.Fatal("超过 6 小时不应算工程到报")
	}
	if !hydF1Arrived(now.Add(time.Minute), now, hydF1HydroLimit) {
		t.Fatal("时间不早于现在应视为到报")
	}
	if hydF1Arrived(now, now, -time.Second) {
		t.Fatal("负时限不应到报")
	}
}

func TestHydF1ExceedHist(t *testing.T) {
	if !hydF1ExceedHist(5, 4) || hydF1ExceedHist(4, 4) || hydF1ExceedHist(3.9, 4) {
		t.Fatal("只有严格大于历史极大值才算超限")
	}
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
	hot := HydSafetyPoint{BaseVal: 50, Amp: 8, HistMax: supR(50+8*0.15, 3), Kind: "渗压"}
	hot.ID = 7
	_, peak, _, _, over, series := hydF1ScanSafety(hot, now)
	if !over {
		t.Fatalf("压低历史极大值的测点应在 72h 内超限，峰值 %v 阈值 %v", peak, hot.HistMax)
	}
	if len(series) != 73 {
		t.Fatalf("过程线应为 73 个整点，得到 %d", len(series))
	}
	cold := hot
	cold.HistMax = supR(50+8*1.08, 3)
	_, peak, _, _, over, _ = hydF1ScanSafety(cold, now)
	if over {
		t.Fatalf("高于理论上限的历史极大值不应被超过，峰值 %v 阈值 %v", peak, cold.HistMax)
	}
}

func TestHydF1AppraisalClock(t *testing.T) {
	due, od := hydF1AppraisalClock(2018, 6, 2026)
	if !due || od != 2 {
		t.Fatalf("2018 年鉴定到 2026 年应超期 2 年，得到 due=%v od=%d", due, od)
	}
	due, od = hydF1AppraisalClock(2020, 6, 2026)
	if !due || od != 0 {
		t.Fatalf("恰好满 6 年应为本年到期、超期 0 年，得到 due=%v od=%d", due, od)
	}
	due, od = hydF1AppraisalClock(2022, 6, 2026)
	if due || od != 0 {
		t.Fatalf("未满 6 年不应到期，得到 due=%v od=%d", due, od)
	}
	if name, _ := hydF1DamClass(1); name != "一类坝" {
		t.Fatal(name)
	}
	if name, _ := hydF1DamClass(3); name != "三类坝" {
		t.Fatal(name)
	}
}

func hydF1TestDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &HydStation{}, &HydReservoir{}, &HydGate{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	mk := func(plant uint, path, code, name string, lng float64) (HydStation, HydReservoir, HydGate) {
		st := HydStation{SupOrgRef: SupOrgRef{PlantID: plant, OrgPath: path}, Code: code + "-ST", Name: name + "雨量站", Kind: "雨量站", Factor: 1, Lng: lng, Lat: 31.2}
		if err := db.Create(&st).Error; err != nil {
			t.Fatal(err)
		}
		res := HydReservoir{SupOrgRef: SupOrgRef{PlantID: plant, OrgPath: path}, Code: code + "-SK", Name: name + "水库", Scale: "小(1)型",
			StationID: st.ID, Area: 20, Capacity: 500, Dead: 10, BaseLv: 14, FloodLimit: 16, Normal: 18, Design: 20.5, Check: 21.5, Crest: 22.5,
			Rise: 0.02, Lng: lng, Lat: 31.3}
		if err := db.Create(&res).Error; err != nil {
			t.Fatal(err)
		}
		g := HydGate{SupOrgRef: SupOrgRef{PlantID: plant, OrgPath: path}, Code: code + "-ZB", Name: name + "节制闸", Kind: "节制闸", River: "胥江",
			Units: 4, CapFlow: 40, StationID: st.ID, InnerBase: 3.2, Target: 3.5, OuterBase: 2.8, Status: "normal", Lng: lng, Lat: 31.25}
		if err := db.Create(&g).Error; err != nil {
			t.Fatal(err)
		}
		return st, res, g
	}
	mk(1, "/1/2/10/", "A", "甲", 120.2)
	mk(2, "/1/3/20/", "B", "乙", 120.6)
	h := &H{DB: db}
	if err := hydF1Migrate(h); err != nil {
		t.Fatal(err)
	}
	n1 := hydF1Count(db)
	if err := hydF1Migrate(h); err != nil {
		t.Fatal(err)
	}
	if err := hydF1Seed(db); err != nil {
		t.Fatal(err)
	}
	n2 := hydF1Count(db)
	if n1 == 0 || n1 != n2 || n1 > hydF1MaxRows {
		t.Fatalf("种子应只执行一次且不超过 %d 行，第一次 %d 第二次 %d", hydF1MaxRows, n1, n2)
	}
	var keys int64
	if err := db.Model(&SwMigration{}).Where("`key` = ?", hydF1MigKey).Count(&keys).Error; err != nil {
		t.Fatal(err)
	}
	if keys != 1 {
		t.Fatalf("迁移键 %s 应只有 1 条，得到 %d", hydF1MigKey, keys)
	}
	return db
}

func hydF1Router(db *gorm.DB, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: 1}, Name: "测试集团", Type: "group", Path: "/1/"},
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h := &H{DB: db}
	g := r.Group("/api/hydro")
	g.GET("/rain/defense", h.hydF1RainDefense)
	g.GET("/reservoir/features", h.hydF1ResFeatures)
	g.GET("/reservoir/gates", h.hydF1Gates)
	g.GET("/project/safety", h.hydF1Safety)
	g.GET("/project/safety/points/:id/series", h.hydF1SafetySeries)
	return r
}

func hydF1Get(t *testing.T, r *gin.Engine, url string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s 响应非 JSON: %v (%s)", url, err, w.Body.String())
	}
	return w.Code, out
}

func hydF1Data(t *testing.T, r *gin.Engine, url string) map[string]any {
	t.Helper()
	code, out := hydF1Get(t, r, url)
	if code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("%s 失败 http=%d body=%v", url, code, out)
	}
	data, _ := out["data"].(map[string]any)
	if data == nil {
		t.Fatalf("%s 没有 data", url)
	}
	if note, _ := data["note"].(string); !strings.Contains(note, "演示口径，非考核") {
		t.Fatalf("%s 缺少口径说明: %v", url, data["note"])
	}
	return data
}

func TestHydF1PlantScopeAndSeed(t *testing.T) {
	db := hydF1TestDB(t)
	all := hydF1Router(db, []uint{1, 2})
	only1 := hydF1Router(db, []uint{1})
	none := hydF1Router(db, nil)

	for _, url := range []string{"/api/hydro/rain/defense", "/api/hydro/reservoir/features", "/api/hydro/reservoir/gates", "/api/hydro/project/safety"} {
		hydF1Data(t, all, url)
	}

	empty := hydF1Data(t, none, "/api/hydro/reservoir/features")
	if n := len(empty["reservoirs"].([]any)); n != 0 {
		t.Fatalf("空 PlantIDs 不应返回水库，得到 %d", n)
	}
	def0 := hydF1Data(t, none, "/api/hydro/rain/defense")
	if hydro := def0["hydro"].(map[string]any); hydro["total"].(float64) != 0 || hydro["rate"] != nil {
		t.Fatalf("空 PlantIDs 水文到报应为空: %v", hydro)
	}

	feat := hydF1Data(t, only1, "/api/hydro/reservoir/features")
	rs := feat["reservoirs"].([]any)
	if len(rs) != 1 {
		t.Fatalf("厂站 1 应只有 1 座水库，得到 %d", len(rs))
	}
	item := rs[0].(map[string]any)
	if item["plantId"].(float64) != 1 {
		t.Fatalf("水库 plantId=%v", item["plantId"])
	}
	if item["caliber"] != hydF1Caliber {
		t.Fatal("估算字段缺少 caliber")
	}
	levels := item["levels"].(map[string]any)
	var xs, ys []float64
	for _, p := range item["curve"].([]any) {
		m := p.(map[string]any)
		xs = append(xs, m["level"].(float64))
		ys = append(ys, m["storageWan"].(float64))
	}
	cur := hydF1InterpStorage(xs, ys, item["level"].(float64))
	hi := hydF1InterpStorage(xs, ys, levels["floodHigh"].(float64))
	wantRain := supR(hydF1RainCapMm(hi, cur, item["areaKm2"].(float64)), 2)
	if math.Abs(item["rainCapMm"].(float64)-wantRain) > 1e-9 {
		t.Fatalf("纳雨能力 %v，按曲线插值应为 %v", item["rainCapMm"], wantRain)
	}
	if _, ok := levels["floodLimit"]; !ok {
		t.Fatal("缺少汛限")
	}
	for _, k := range []string{"normal", "design", "check", "floodHigh"} {
		if levels[k] == nil {
			t.Fatalf("缺少特征水位 %s", k)
		}
	}

	gates := hydF1Data(t, only1, "/api/hydro/reservoir/gates")
	if gates["readonlyText"] != hydF1Readonly {
		t.Fatalf("远控声明 %v", gates["readonlyText"])
	}
	gs := gates["gates"].([]any)
	if len(gs) != 1 {
		t.Fatalf("厂站 1 应只有 1 座闸，得到 %d", len(gs))
	}
	g := gs[0].(map[string]any)
	if g["plantId"].(float64) != 1 || g["readonly"] != true {
		t.Fatalf("闸门范围或只读标记错误: %v", g["plantId"])
	}
	var samples []hydF1GateSample
	for _, p := range g["curves"].([]any) {
		m := p.(map[string]any)
		samples = append(samples, hydF1GateSample{Opening: m["opening"].(float64), UpLevel: m["upLevel"].(float64), Flow: m["flow"].(float64)})
	}
	if len(samples) == 0 || g["flowSource"] != "泄流曲线插值" {
		t.Fatal("节制闸应带泄流曲线")
	}
	wantFlow := supR(hydF1InterpDischarge(samples, g["actualPct"].(float64), g["upLevel"].(float64)), 2)
	if math.Abs(g["flow"].(float64)-wantFlow) > 1e-6 {
		t.Fatalf("泄量 %v，曲线插值应为 %v", g["flow"], wantFlow)
	}
	if len(g["ops"].([]any)) == 0 {
		t.Fatal("应有操作记录")
	}

	safety := hydF1Data(t, only1, "/api/hydro/project/safety")
	pts := safety["points"].([]any)
	if len(pts) == 0 {
		t.Fatal("厂站 1 应有监测点")
	}
	for _, p := range pts {
		if p.(map[string]any)["plantId"].(float64) != 1 {
			t.Fatal("监测点越过了 PlantIDs")
		}
	}
	ap := safety["appraisal"].(map[string]any)
	if !strings.Contains(ap["standard"].(string), "水库大坝安全鉴定办法") {
		t.Fatal(ap["standard"])
	}
	if ap["total"].(float64) != 1 {
		t.Fatalf("厂站 1 应有 1 条大坝鉴定，得到 %v", ap["total"])
	}
	year := int(ap["year"].(float64))
	for _, row := range ap["list"].([]any) {
		m := row.(map[string]any)
		if !strings.Contains(m["className"].(string), "坝") {
			t.Fatal(m["className"])
		}
		due, od := hydF1AppraisalClock(int(m["appraisalYear"].(float64)), int(m["cycleYears"].(float64)), year)
		if m["due"].(bool) != due || int(m["overdueYears"].(float64)) != od {
			t.Fatalf("超期年数不一致: %+v due=%v od=%d", m, due, od)
		}
	}

	var other HydSafetyPoint
	if err := db.Where("plant_id = ?", 2).Limit(1).Find(&other).Error; err != nil || other.ID == 0 {
		t.Fatal("厂站 2 应有监测点")
	}
	code, denied := hydF1Get(t, only1, "/api/hydro/project/safety/points/"+itoaU(other.ID)+"/series")
	if code != http.StatusNotFound {
		t.Fatalf("跨厂站过程线应 404，得到 %d %v", code, denied)
	}
	own := pts[0].(map[string]any)
	ser := hydF1Data(t, only1, "/api/hydro/project/safety/points/"+itoaU(uint(own["id"].(float64)))+"/series")
	if len(ser["series"].([]any)) < 70 {
		t.Fatal("过程线过短")
	}
	def := hydF1Data(t, only1, "/api/hydro/rain/defense")
	hydro := def["hydro"].(map[string]any)
	eng := def["eng"].(map[string]any)
	if hydro["total"].(float64) != 1 {
		t.Fatalf("水文站应只剩厂站 1 的 1 个，得到 %v", hydro["total"])
	}
	if eng["total"].(float64) != float64(len(pts)) {
		t.Fatalf("工程到报分母 %v 与监测点 %d 不一致", eng["total"], len(pts))
	}
	if def["meteo"].(map[string]any)["radar"] == "" {
		t.Fatal("缺少雷达说明")
	}
}

func itoaU(n uint) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
