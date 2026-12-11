package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestDrJointJudge(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)
	fc := []drJointForecastPt{
		{TS: now.Add(2 * time.Hour), LevelM: 4.2},
		{TS: now.Add(1 * time.Hour), LevelM: 3.9},
		{TS: now.Add(3 * time.Hour), LevelM: 4.4},
	}
	// 当前未顶托，预报里最早越限的是 +2h，不是切片里更靠后但更高的 +3h
	ahead := drJointJudge(drJointJudgeIn{
		Linked: true, Level: 3.7, Stop: 4, DepthCm: 20, Rain1h: 25, Rain6h: 0, RainAvailable: true,
		Now: now, Forecast: fc,
	})
	if ahead.Backed || ahead.Simultaneous || !ahead.MarginOK || ahead.Margin != 0.3 {
		t.Fatalf("未达停排水位时不应判顶托，余量应为 0.30，实际 backed=%v sim=%v margin=%.2f", ahead.Backed, ahead.Simultaneous, ahead.Margin)
	}
	if ahead.StartStatus != drJointStartForecast || !ahead.StartOK || !ahead.StartAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("预计顶托时刻应为 +2h，实际 status=%s at=%s", ahead.StartStatus, ahead.StartAt)
	}
	if !ahead.DepthOver || !ahead.RainOver {
		t.Fatal("积水与降雨应分别超阈")
	}

	// 水位等于停排水位即顶托，余量为 0；6h 累计刚好达到阈值也算降雨超阈
	eq := drJointJudge(drJointJudgeIn{
		Linked: true, Level: 4, Stop: 4, DepthCm: 15.1, Rain1h: 0, Rain6h: 15, RainAvailable: true, Now: now,
	})
	if !eq.Backed || eq.Margin != 0 || !eq.Simultaneous || eq.StartStatus != drJointStartAlready || !eq.StartAt.Equal(now) {
		t.Fatalf("水位等于停排水位应顶托且三条件同时成立，实际 %+v", eq)
	}

	edge := drJointJudge(drJointJudgeIn{Linked: true, Level: 5, Stop: 4, DepthCm: 15, Rain1h: 19.9, Rain6h: 14.9, RainAvailable: true, Now: now})
	if edge.DepthOver || edge.RainOver || edge.Simultaneous || !edge.Backed {
		t.Fatalf("水深 15cm、雨量未达线不应超阈，实际 depth=%v rain=%v sim=%v", edge.DepthOver, edge.RainOver, edge.Simultaneous)
	}

	// 未关联时即使传入很高的水位也不判顶托、不给出余量
	un := drJointJudge(drJointJudgeIn{Linked: false, Level: 9, Stop: 1, DepthCm: 40, Rain1h: 100, RainAvailable: true, Now: now})
	if un.Backed || un.MarginOK || un.Simultaneous || un.StartOK || un.StartStatus != drJointStartUnlinked {
		t.Fatalf("未关联不应编水位结论，实际 %+v", un)
	}
	if !un.DepthOver || !un.RainOver {
		t.Fatal("未关联仍应保留积水与降雨这两个实测条件")
	}

	// 没有雨量读数时，传入的雨量数字也不算超阈
	dry := drJointJudge(drJointJudgeIn{Linked: true, Level: 5, Stop: 4, DepthCm: 30, Rain1h: 100, Rain6h: 80, RainAvailable: false, Now: now})
	if dry.RainOver || dry.Simultaneous || !dry.Backed {
		t.Fatalf("无雨量不应判降雨超阈，实际 rain=%v sim=%v backed=%v", dry.RainOver, dry.Simultaneous, dry.Backed)
	}

	nostop := drJointJudge(drJointJudgeIn{Linked: true, Level: 5, Stop: 0, DepthCm: 30, RainAvailable: true, Rain1h: 30, Now: now})
	if nostop.Backed || nostop.MarginOK || nostop.Simultaneous || nostop.StartStatus != drJointStartNoStop {
		t.Fatalf("无停排水位不应编余量，实际 %+v", nostop)
	}
}

func TestDrJointWorstAndChoose(t *testing.T) {
	w := drJointWorst([]drJointCand{
		{River: "胥江", Level: 2.8, Stop: 4.8, Levee: "胥江段"},
		{River: "娄江", Level: 4.5, Stop: 4.0, Levee: "娄江近段", Station: "娄江水文站"},
		{River: "金鸡湖", Level: 6, Stop: 0, Levee: "金鸡湖段"},
	})
	if !w.Available || w.River != "娄江" || w.Levee != "娄江近段" || w.Caliber != drJointCaliber || !w.Backed {
		t.Fatalf("最不利应为娄江，实际 %+v", w)
	}
	if w.Value == nil || w.Limit == nil || w.Margin == nil || *w.Value != 4.5 || *w.Limit != 4 || *w.Margin != -0.5 {
		t.Fatalf("水位/停排/余量不符：%+v", w)
	}
	tie := drJointWorst([]drJointCand{
		{River: "甲河", Level: 4, Stop: 3},
		{River: "乙河", Level: 5, Stop: 4},
	})
	if tie.River != "乙河" {
		t.Fatalf("余量相同时应取水位更高者，实际 %s", tie.River)
	}
	none := drJointWorst(nil)
	if none.Available || none.Value != nil || none.Note != drJointUnlinked {
		t.Fatalf("没有可用候选时应未关联且不编值，实际 %+v", none)
	}

	near := drJointLv{Level: 4.5, Levee: HydLevee{Code: "near", Name: "近段", Lng: 120.62, Lat: 31.32}}
	near.Levee.ID = 1
	far := drJointLv{Level: 6, Levee: HydLevee{Code: "far", Name: "远段", Lng: 121.5, Lat: 32.2}}
	far.Levee.ID = 2
	got, ok := drJointChoose(120.621, 31.321, []drJointLv{far, near})
	if !ok || got.Levee.Name != "近段" {
		t.Fatalf("有坐标应取就近堤段，实际 %s ok=%v", got.Levee.Name, ok)
	}
	high, ok := drJointChoose(0, 0, []drJointLv{near, far})
	if !ok || high.Levee.Name != "远段" {
		t.Fatalf("无坐标应取当前水位更高的堤段，实际 %s", high.Levee.Name)
	}
	if _, ok := drJointChoose(120, 31, nil); ok {
		t.Fatal("没有堤段时不应编一个结果")
	}
}

func drJointDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&DrWaterlogPoint{}, &DrWaterlogReading{}, &DrWaterlogExt{}, &HydStation{}, &HydLevee{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func drJointFixture(t *testing.T) (*H, uint, uint) {
	t.Helper()
	db := drJointDB(t)
	o1 := model.Org{Code: "J-P1", Name: "平江厂", Type: "plant", Path: "/1/2/"}
	o2 := model.Org{Code: "J-P2", Name: "阳澄厂", Type: "plant", Path: "/1/3/"}
	if err := db.Create(&o1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&o2).Error; err != nil {
		t.Fatal(err)
	}
	p1 := model.Plant{OrgID: o1.ID, Name: "平江污水厂", ShortName: "平江", Capacity: 12}
	p2 := model.Plant{OrgID: o2.ID, Name: "阳澄污水厂", ShortName: "阳澄", Capacity: 8}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	mkSt := func(code, name string, plant uint, lng, lat float64) HydStation {
		s := HydStation{SupOrgRef: SupOrgRef{PlantID: plant}, Code: code, Name: name, Kind: "水文站", Factor: 1, Lng: lng, Lat: lat}
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
		return s
	}
	// 娄江测站挂在另一厂，用来确认关联看河道名，不看测站所属厂
	stLou := mkSt("ST-LOU", "娄江水文站", p2.ID, 120.62, 31.32)
	stXu := mkSt("ST-XU", "胥江水文站", p1.ID, 120.63, 31.33)
	stJin := mkSt("ST-JIN", "金鸡湖水文站", p1.ID, 120.70, 31.31)
	stWu := mkSt("ST-WU", "吴淞江水文站", p2.ID, 120.75, 31.38)
	mkLv := func(code, name, river string, st HydStation, base, lng, lat float64) {
		lv := HydLevee{SupOrgRef: SupOrgRef{PlantID: st.PlantID}, Code: code, Name: name, River: river, StationID: st.ID,
			BaseLv: base, Rise: 0, Lng: lng, Lat: lat}
		if err := db.Create(&lv).Error; err != nil {
			t.Fatal(err)
		}
	}
	mkLv("DF-LOU", "娄江近段", "娄江", stLou, 4.50, 120.62, 31.32)
	mkLv("DF-XU", "胥江段", "胥江", stXu, 2.80, 120.63, 31.33)
	mkLv("DF-JIN", "金鸡湖段", "金鸡湖", stJin, 6.00, 120.70, 31.31)
	mkLv("DF-WU", "吴淞江段", "吴淞江", stWu, 5.50, 120.75, 31.38)

	mkPt := func(plant uint, code, name, river string, stop, depth, lng, lat float64) {
		p := DrWaterlogPoint{PlantID: plant, Code: code, Name: name, Lng: lng, Lat: lat}
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&DrWaterlogReading{PointID: p.ID, TS: time.Now(), Depth: depth}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&DrWaterlogExt{PlantID: plant, PointID: p.ID, River: river, StopDrainLevelM: stop}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mkPt(p1.ID, "YL-A", "干将路下穿", "娄江", 4.00, 30, 120.621, 31.321)
	mkPt(p1.ID, "YL-B", "外城河洼地", "外城河", 3.80, 40, 120.64, 31.33)
	mkPt(p1.ID, "YL-C", "胥江广场", "胥江", 4.80, 5, 120.631, 31.331)
	mkPt(p2.ID, "YL-D", "吴淞江立交", "吴淞江", 3.00, 40, 120.751, 31.381)

	if err := db.Create(&model.Outfall{PlantID: p1.ID, Code: "PK-JIN", Kind: "plant", River: "金鸡湖", Lng: 120.70, Lat: 31.31}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Outfall{PlantID: p1.ID, Code: "PK-LOU", Kind: "plant", River: "娄江", Lng: 120.62, Lat: 31.32}).Error; err != nil {
		t.Fatal(err)
	}
	rain := model.MonitorPoint{PlantID: p1.ID, Code: "YLZ-P1", Name: "平江雨量", Kind: "rain", Unit: "mm/h", Online: true, Lng: 120.62, Lat: 31.32}
	if err := db.Create(&rain).Error; err != nil {
		t.Fatal(err)
	}
	hour := time.Now().Truncate(time.Hour)
	for i := 0; i <= 5; i++ {
		if err := db.Create(&model.MonitorReading{PointID: rain.ID, TS: hour.Add(-time.Duration(i) * time.Hour).Add(10 * time.Minute), Value: 25}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &H{DB: db}, p1.ID, p2.ID
}

func drJointCall(t *testing.T, h *H, ids []uint, query string) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/drainage/flood/joint?"+query, nil)
	c.Set("sw.scope", &mw.Scope{UserID: 1, PlantIDs: ids})
	h.drFloodJoint(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	var body struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != 0 || body.Data == nil {
		t.Fatalf("响应异常 %s", w.Body.String())
	}
	return body.Data
}

func drJointList(t *testing.T, data map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := data[key].([]any)
	if !ok {
		t.Fatalf("%s 不是数组：%T", key, data[key])
	}
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			t.Fatalf("%s 元素不是对象", key)
		}
		out = append(out, m)
	}
	return out
}

func drJointNamed(pts []map[string]any, name string) map[string]any {
	for _, p := range pts {
		if p["name"] == name {
			return p
		}
	}
	return nil
}

func drJointNum(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := m[key].(float64)
	if !ok {
		t.Fatalf("%s 缺少数字字段 %s：%v", m["name"], key, m[key])
	}
	return v
}

func drJointAbsent(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if v, ok := m[key]; ok && v != nil {
		t.Fatalf("%s 不应编出 %s=%v", m["name"], key, v)
	}
}

func TestDrJointHTTPPlantScopeAndOverview(t *testing.T) {
	h, p1, p2 := drJointFixture(t)
	count := func(model any) int64 {
		var n int64
		if err := h.DB.Model(model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := []int64{
		count(&HydLevee{}), count(&DrWaterlogExt{}), count(&model.MonitorReading{}), count(&DrWaterlogPoint{}), count(&model.MetricPoint{}),
	}

	data := drJointCall(t, h, []uint{p1}, "")
	if data["caliber"] != drJointCaliber || !strings.Contains(data["note"].(string), "演示口径，非考核") {
		t.Fatalf("返回体顶部应说明演示口径：%v", data["note"])
	}
	pts := drJointList(t, data, "points")
	if len(pts) != 3 {
		t.Fatalf("Plant1 应只看到 3 个易涝点，实际 %d", len(pts))
	}
	if drJointNamed(pts, "吴淞江立交") != nil {
		t.Fatal("Plant1 视角不应看到 Plant2 的易涝点")
	}
	a := drJointNamed(pts, "干将路下穿")
	if a == nil {
		t.Fatal("缺少干将路下穿")
	}
	if a["linked"] != true || a["backed"] != true || a["simultaneous"] != true || a["startStatus"] != drJointStartAlready {
		t.Fatalf("干将路应顶托且三条件同时超阈：%v", a)
	}
	if a["leveeName"] != "娄江近段" || a["stationName"] != "娄江水文站" {
		t.Fatalf("应按河道名关联到娄江测站，实际 %v / %v", a["leveeName"], a["stationName"])
	}
	if uint(drJointNum(t, a, "plantId")) != p1 {
		t.Fatalf("点位厂站应为 Plant1")
	}
	level, stop := drJointNum(t, a, "outerLevelM"), drJointNum(t, a, "stopDrainLevelM")
	margin := drJointNum(t, a, "marginM")
	if level < stop || margin >= 0 || math.Abs(margin-(stop-level)) > 0.001 {
		t.Fatalf("余量应等于停排水位−外江水位且已为负，level=%.2f stop=%.2f margin=%.2f", level, stop, margin)
	}
	if level < 4.4 || level > 4.6 {
		t.Fatalf("Rise=0 时娄江水位应贴近 4.50，实际 %.2f", level)
	}
	if !a["depthOver"].(bool) || !a["rainOver"].(bool) || drJointNum(t, a, "depthCm") != 30 || drJointNum(t, a, "rain1hMm") < 20 {
		t.Fatalf("积水与降雨条件值不符：%v", a)
	}
	fc, ok := a["forecast"].([]any)
	if !ok || len(fc) != 6 {
		t.Fatalf("已关联点应带 6 小时预报，实际 %v", a["forecast"])
	}

	b := drJointNamed(pts, "外城河洼地")
	if b == nil || b["linked"] != false || b["linkNote"] != drJointUnlinked || b["simultaneous"] != false || b["startStatus"] != drJointStartUnlinked {
		t.Fatalf("未关联点应标明且不进入同时超阈，实际 %v", b)
	}
	drJointAbsent(t, b, "outerLevelM")
	drJointAbsent(t, b, "marginM")
	drJointAbsent(t, b, "forecast")
	drJointAbsent(t, b, "startAt")

	xu := drJointNamed(pts, "胥江广场")
	if xu == nil || xu["backed"] != false || xu["simultaneous"] != false || xu["startStatus"] != drJointStartNone {
		t.Fatalf("胥江水位低于停排水位，6h 内不应顶托，实际 %v", xu)
	}
	if drJointNum(t, xu, "marginM") < 1 {
		t.Fatalf("胥江余量应明显为正，实际 %v", xu["marginM"])
	}

	sim := drJointList(t, data, "simultaneous")
	if len(sim) != 1 || sim[0]["name"] != "干将路下穿" {
		t.Fatalf("同时超阈应只有干将路下穿，实际 %d", len(sim))
	}
	drafts := drJointList(t, data, "drafts")
	if len(drafts) == 0 || drafts[0]["kind"] != "joint" || drafts[0]["caliber"] != drJointCaliber {
		t.Fatalf("同时超阈应生成联排草稿，实际 %v", drafts)
	}
	text, _ := drafts[0]["text"].(string)
	if !strings.Contains(text, "预降") || !strings.Contains(text, "强排") || !strings.Contains(text, "干将路下穿") || !strings.Contains(text, "不写库") {
		t.Fatalf("草稿应同时提到预降外江和提前强排：%s", text)
	}

	// 越权 plantId 不能借查询参数看到别的厂
	cross := drJointCall(t, h, []uint{p1}, "plantId="+strconv.FormatUint(uint64(p2), 10))
	if n := len(drJointList(t, cross, "points")); n != 0 {
		t.Fatalf("Plant1 视角查询 Plant2 应为空，实际 %d", n)
	}
	empty := drJointCall(t, h, nil, "")
	if len(drJointList(t, empty, "points")) != 0 || len(drJointList(t, empty, "simultaneous")) != 0 {
		t.Fatal("空 PlantIDs 应返回空列表")
	}
	none := h.drJointRiverLevel(nil, time.Now())
	if none.Available || none.Value != nil || none.Note != "当前视角无厂站" {
		t.Fatalf("空视角河道约束不应编值：%+v", none)
	}

	p2data := drJointCall(t, h, []uint{p2}, "")
	p2pts := drJointList(t, p2data, "points")
	if len(p2pts) != 1 || p2pts[0]["name"] != "吴淞江立交" {
		t.Fatalf("Plant2 只能看到自己的点，实际 %v", p2pts)
	}
	if p2pts[0]["simultaneous"] != false || p2pts[0]["backed"] != true || p2pts[0]["rainAvailable"] != false {
		t.Fatalf("Plant2 无雨量，虽已顶托也不应算三条件同时超阈：%v", p2pts[0])
	}
	drJointAbsent(t, p2pts[0], "rain1hMm")
	p2drafts := drJointList(t, p2data, "drafts")
	if len(p2drafts) == 0 || p2drafts[0]["kind"] != "prelower" {
		t.Fatalf("仅顶托时应生成预降草稿而不是三条件联排草稿：%v", p2drafts)
	}

	lv1 := h.drJointRiverLevel([]uint{p1}, time.Now())
	if !lv1.Available || lv1.River != "娄江" || lv1.Caliber != drJointCaliber || lv1.Value == nil || lv1.Limit == nil || lv1.Margin == nil || !lv1.Backed {
		t.Fatalf("Plant1 河道约束应为娄江，实际 %+v", lv1)
	}
	if *lv1.Value < 4.4 || *lv1.Value > 4.6 || *lv1.Limit != 4 || *lv1.Margin >= 0 {
		t.Fatalf("不应取金鸡湖的 6m 或编一个没有停排水位的值：%+v", lv1)
	}
	lv2 := h.drJointRiverLevel([]uint{p2}, time.Now())
	if !lv2.Available || lv2.River != "吴淞江" || lv2.River == lv1.River {
		t.Fatalf("Plant2 河道约束应只看本厂，实际 %+v", lv2)
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/drainage/dispatch/overview", nil)
	ctx.Set("sw.scope", &mw.Scope{UserID: 1, PlantIDs: []uint{p1}})
	h.drDispatchOverview(ctx)
	if w.Code != http.StatusOK {
		t.Fatalf("overview status %d %s", w.Code, w.Body.String())
	}
	var ov struct {
		Code int `json:"code"`
		Data struct {
			RiverLevel dispRiverLevel `json:"riverLevel"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	rl := ov.Data.RiverLevel
	if ov.Code != 0 || !rl.Available || rl.Note == "第 4 批 Y10 补齐" || rl.River != "娄江" || rl.Value == nil || rl.Limit == nil || rl.Margin == nil || rl.Caliber != drJointCaliber {
		t.Fatalf("overview.riverLevel 结构不符：%+v", rl)
	}

	after := []int64{
		count(&HydLevee{}), count(&DrWaterlogExt{}), count(&model.MonitorReading{}), count(&DrWaterlogPoint{}), count(&model.MetricPoint{}),
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("读接口不应写库，计数 %v -> %v", before, after)
		}
	}
	if h.DB.Migrator().HasTable(&SwMigration{}) {
		var n int64
		h.DB.Model(&SwMigration{}).Where("`key` = ?", "t25_drainage_f3_seed").Count(&n)
		if n != 0 {
			t.Fatalf("不应写入迁移种子 %d", n)
		}
	}
}

func TestDrJointNoStopDoesNotInvent(t *testing.T) {
	db := drJointDB(t)
	org := model.Org{Code: "J-ONLY", Name: "排口厂", Type: "plant", Path: "/1/9/"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Plant{OrgID: org.ID, Name: "只有排口", ShortName: "排口", Capacity: 5}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	st := HydStation{SupOrgRef: SupOrgRef{PlantID: p.ID}, Code: "ST-ONLY", Name: "金鸡湖站", Kind: "水文站", Factor: 1, Lng: 120.7, Lat: 31.3}
	if err := db.Create(&st).Error; err != nil {
		t.Fatal(err)
	}
	lv := HydLevee{SupOrgRef: SupOrgRef{PlantID: p.ID}, Code: "DF-ONLY", Name: "金鸡湖段", River: "金鸡湖", StationID: st.ID, BaseLv: 6, Rise: 0, Lng: 120.7, Lat: 31.3}
	if err := db.Create(&lv).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Outfall{PlantID: p.ID, Code: "PK-ONLY", Kind: "plant", River: "金鸡湖", Lng: 120.7, Lat: 31.3}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	got := h.drJointRiverLevel([]uint{p.ID}, time.Now())
	if got.Available || got.Value != nil || got.Limit != nil || got.Margin != nil || !strings.Contains(got.Note, "无停排水位") {
		t.Fatalf("有外江测站但无停排水位时不应编余量：%+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["value"]; ok {
		t.Fatalf("JSON 不应带编造的 value：%s", raw)
	}
}

func TestDrJointRiverCandidates(t *testing.T) {
	if drJointRiverKey("ＡＢ　河") != "AB河" {
		t.Fatalf("全角折半角失败 %q", drJointRiverKey("ＡＢ　河"))
	}
	groups := map[string][]drJointLv{
		"外城河": {{Levee: HydLevee{Name: "外城河堤防"}}},
		"娄江":  {{Levee: HydLevee{Name: "娄江段"}}},
	}
	if g := drJointLeveeGroup(groups, "　外城河 "); len(g) != 1 || g[0].Levee.Name != "外城河堤防" {
		t.Fatal("空白与全角空格应能对上外城河")
	}
	if g := drJointLeveeGroup(groups, "外城港"); len(g) != 1 {
		t.Fatal("河、港后缀应互认")
	}
	if g := drJointLeveeGroup(groups, "外城"); len(g) != 1 {
		t.Fatal("去掉河后缀应能对上")
	}
	if g := drJointLeveeGroup(groups, "外塘河"); len(g) != 0 {
		t.Fatal("外塘河不应匹配外城河")
	}
	if g := drJointLeveeGroup(groups, "娄 江"); len(g) != 1 || g[0].Levee.Name != "娄江段" {
		t.Fatal("河道名中间空格应去掉后再匹配")
	}
}

func TestDrJointFillLeveeStations(t *testing.T) {
	db := drJointDB(t)
	mkOrg := func(code, name, path, typ string) model.Org {
		o := model.Org{Code: code, Name: name, Type: typ, Path: path}
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
		return o
	}
	r1 := mkOrg("F-R1", "甲区区域", "/1/2/", "region")
	p1o := mkOrg("F-P1", "甲厂", "/1/2/5/", "plant")
	r2 := mkOrg("F-R2", "乙区区域", "/1/3/", "region")
	p2o := mkOrg("F-P2", "乙厂", "/1/3/8/", "plant")
	_ = r1
	_ = r2
	p1 := model.Plant{OrgID: p1o.ID, Name: "甲厂", ShortName: "甲厂", Capacity: 5}
	p2 := model.Plant{OrgID: p2o.ID, Name: "乙厂", ShortName: "乙厂", Capacity: 5}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	far := HydStation{SupOrgRef: SupOrgRef{PlantID: p1.ID, OrgPath: p1o.Path}, Code: "ST-FAR", Name: "远站", Kind: "水文站", Factor: 1, Lng: 120.10, Lat: 31.00}
	near := HydStation{SupOrgRef: SupOrgRef{PlantID: p2.ID, OrgPath: p2o.Path}, Code: "ST-NEAR", Name: "近站", Kind: "水文站", Factor: 1, Lng: 120.81, Lat: 31.29}
	if err := db.Create(&far).Error; err != nil || db.Create(&near).Error != nil {
		t.Fatal("测站")
	}
	mkPt := func(plant uint, code string, lng, lat float64, river string) {
		pt := DrWaterlogPoint{PlantID: plant, Code: code, Name: code, Lng: lng, Lat: lat}
		if err := db.Create(&pt).Error; err != nil {
			t.Fatal(err)
		}
		ext := DrWaterlogExt{PlantID: plant, PointID: pt.ID, River: river, StopDrainLevelM: 3.8}
		if err := db.Create(&ext).Error; err != nil {
			t.Fatal(err)
		}
	}
	mkPt(p1.ID, "WL-1", 120.80, 31.32, "外城河")
	mkPt(p1.ID, "WL-2", 120.79, 31.32, " 外城河 ")
	mkPt(p2.ID, "WL-3", 120.81, 31.32, "外城港")
	if err := drJointFillLeveeStations(db); err != nil {
		t.Fatal(err)
	}
	var lvs []HydLevee
	if err := db.Where("code LIKE ?", "T25-DF-%").Order("code").Find(&lvs).Error; err != nil {
		t.Fatal(err)
	}
	if len(lvs) != len(drJointFillSpecs) {
		t.Fatalf("应补 %d 段堤防，实际 %d", len(drJointFillSpecs), len(lvs))
	}
	var sts []HydStation
	if err := db.Where("code LIKE ?", "T25-ST-%").Find(&sts).Error; err != nil {
		t.Fatal(err)
	}
	if len(sts) != len(drJointFillSpecs) {
		t.Fatalf("应补 %d 座测站，实际 %d", len(drJointFillSpecs), len(sts))
	}
	byRiver := map[string]HydLevee{}
	for _, l := range lvs {
		byRiver[l.River] = l
		if l.PlantID == 0 || l.OrgPath == "" || l.StationID == 0 || l.Rise != 0 {
			t.Fatalf("堤防权限字段不完整 %+v", l)
		}
		var st HydStation
		if err := db.First(&st, l.StationID).Error; err != nil {
			t.Fatal(err)
		}
		if st.PlantID != l.PlantID || st.OrgPath != l.OrgPath {
			t.Fatalf("测站与堤防不属于同一厂 %+v %+v", st, l)
		}
		var scoped int64
		db.Model(&HydLevee{}).Where("id = ? AND plant_id IN ? AND org_path LIKE ?", l.ID, []uint{l.PlantID}, l.OrgPath+"%").Count(&scoped)
		if scoped != 1 {
			t.Fatalf("按 PlantIDs 过滤不到 %s", l.River)
		}
		var other int64
		otherID := p1.ID
		if l.PlantID == p1.ID {
			otherID = p2.ID
		}
		db.Model(&HydLevee{}).Where("id = ? AND plant_id IN ?", l.ID, []uint{otherID}).Count(&other)
		if other != 0 {
			t.Fatalf("%s 不应出现在其他厂的 PlantIDs 里", l.River)
		}
	}
	wch := byRiver["外城河"]
	if wch.PlantID != p1.ID || wch.OrgPath != "/1/2/5/" || math.Abs(wch.BaseLv-3.20) > 1e-6 || math.Abs(wch.Warn-3.60) > 1e-6 || math.Abs(wch.Guard-4.10) > 1e-6 || math.Abs(wch.Crest-5.20) > 1e-6 {
		t.Fatalf("外城河归属或水位常量不对 %+v", wch)
	}
	if wch.Lng < 120.79 || wch.Lng > 120.81 {
		t.Fatalf("外城河坐标应落在易涝点附近，实际 %v", wch.Lng)
	}
	xth := byRiver["斜塘河"]
	if xth.PlantID != p2.ID || xth.OrgPath != "/1/3/8/" || math.Abs(xth.Lng-120.81) > 1e-4 || math.Abs(xth.Lat-31.29) > 1e-4 {
		t.Fatalf("斜塘河应挂到最近厂并使用备用坐标 %+v", xth)
	}
	if err := drJointFillLeveeStations(db); err != nil {
		t.Fatal(err)
	}
	var again int64
	db.Model(&HydLevee{}).Where("code LIKE ?", "T25-DF-%").Count(&again)
	if again != int64(len(drJointFillSpecs)) {
		t.Fatalf("重复执行不应再插入，实际 %d", again)
	}
	h := &H{DB: db}
	groups := h.drJointLeveeGroups(time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local))
	if g := drJointLeveeGroup(groups, "外城港"); len(g) != 1 || g[0].Levee.River != "外城河" || g[0].Station.Name == "" {
		t.Fatalf("补齐后外城港应关联外城河测站 %+v", g)
	}
	if err := db.AutoMigrate(&SwMigration{}); err != nil {
		t.Fatal(err)
	}
	ran, err := h.migrateOnce(drJointFillMigKey, drJointFillLeveeStations)
	if err != nil || !ran {
		t.Fatalf("首次迁移标记 ran=%v err=%v", ran, err)
	}
	ran, err = h.migrateOnce(drJointFillMigKey, drJointFillLeveeStations)
	if err != nil || ran {
		t.Fatalf("迁移键应只执行一次 ran=%v err=%v", ran, err)
	}
	db.Model(&HydLevee{}).Where("code LIKE ?", "T25-DF-%").Count(&again)
	if again != int64(len(drJointFillSpecs)) {
		t.Fatalf("打过迁移键后行数变化 %d", again)
	}
}
