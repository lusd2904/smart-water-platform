package pumphealth

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http/httptest"
	"strconv"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("INSERT INTO plants(id) VALUES (1),(7),(8)").Error; e != nil {
		t.Fatal(e)
	}
	return db
}
func router(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	role := "operator"
	if ids == nil {
		role = "admin"
	}
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids, Role: role}); c.Next() })
	Register(r.Group("/api/biz/t64-pump-health"), db)
	return r
}
func request(r *gin.Engine, method, path string, body any) (int, map[string]any) {
	var b *bytes.Reader
	if body == nil {
		b = bytes.NewReader(nil)
	} else {
		x, _ := json.Marshal(body)
		b = bytes.NewReader(x)
	}
	w := httptest.NewRecorder()
	q := httptest.NewRequest(method, "/api/biz/t64-pump-health/"+path, b)
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}
func Test管理员全流程与厂站筛选(t *testing.T) {
	db := testDB(t)
	r := router(db, nil)
	code, _ := request(r, "POST", "profiles", map[string]any{"plantId": 7, "assetCode": "泵组一号", "assetName": "原水泵", "equipType": "离心泵", "designEffPct": 70, "ratedFlowM3H": 100, "ratedHeadM": 20, "status": "在运"})
	if code != 200 {
		t.Fatalf("建档失败：%d", code)
	}
	var p PumpProfile
	if e := db.First(&p).Error; e != nil {
		t.Fatal(e)
	}
	code, out := request(r, "POST", "vib-samples", map[string]any{"plantId": 7, "profileId": p.ID, "sampleNo": "采样一号", "rmsVelMmS": 7.1, "bearingTempC": 60, "isoZone": "A", "alertLevel": "正常"})
	if code != 200 {
		t.Fatalf("振动采样失败：%d", code)
	}
	row := out["data"].(map[string]any)
	if row["isoZone"] != "D" || row["alertLevel"] != "危险停机" {
		t.Fatalf("服务端未重算振动分区：%v", row)
	}
	code, out = request(r, "POST", "eff-audits", map[string]any{"plantId": 7, "profileId": p.ID, "auditNo": "核算一号", "flowM3H": 100, "headM": 20, "shaftPowerKW": 10, "actualEffPct": 99, "designEffPct": 1, "decayPct": 0})
	if code != 200 {
		t.Fatalf("效率核算失败：%d", code)
	}
	eff := out["data"].(map[string]any)
	if eff["actualEffPct"] != 54.5 || eff["designEffPct"] != float64(70) || eff["decayPct"] != 15.5 || eff["recommendOverhaul"] != true {
		t.Fatalf("服务端公式结果不正确：%v", eff)
	}
	code, _ = request(r, "POST", "overhaul-orders", map[string]any{"plantId": 7, "profileId": p.ID, "orderNo": "工单一号", "triggerType": "效率衰减", "maintainer": "张工"})
	if code != 200 {
		t.Fatalf("创建检修工单失败：%d", code)
	}
	var order OverhaulOrder
	if e := db.First(&order).Error; e != nil {
		t.Fatal(e)
	}
	code, _ = request(r, "PUT", "overhaul-orders/"+jsonNumber(order.ID)+"/close", map[string]any{"verifier": "李工", "postVibMmS": 4.5})
	if code != 400 {
		t.Fatalf("C 区振动不得闭环：%d", code)
	}
	code, _ = request(r, "PUT", "overhaul-orders/"+jsonNumber(order.ID)+"/close", map[string]any{"verifier": "李工", "postVibMmS": 4.49})
	if code != 200 {
		t.Fatalf("合格振动无法闭环：%d", code)
	}
	code, _ = request(r, "GET", "overhaul-orders?plantId=7", nil)
	if code != 200 {
		t.Fatalf("管理员厂站筛选失败：%d", code)
	}
}
func jsonNumber(v uint) string { return strconv.FormatUint(uint64(v), 10) }
func Test受限厂站写入与筛选返回403(t *testing.T) {
	db := testDB(t)
	r := router(db, []uint{1})
	if code, _ := request(r, "GET", "profiles?plantId=2", nil); code != 403 {
		t.Fatalf("越权筛选应返回403，实际%d", code)
	}
	if code, _ := request(r, "POST", "profiles", map[string]any{"plantId": 2}); code != 403 {
		t.Fatalf("越权写入应返回403，实际%d", code)
	}
}
func Test演示数据逐表幂等(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("INSERT OR IGNORE INTO plants(id) VALUES (7),(8)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var counts [4]int64
	models := []any{&PumpProfile{}, &VibSample{}, &EffAudit{}, &OverhaulOrder{}}
	for i, m := range models {
		db.Model(m).Count(&counts[i])
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for i, m := range models {
		var n int64
		db.Model(m).Count(&n)
		if n != counts[i] || n == 0 {
			t.Fatalf("第%d张表补充数据非幂等或为空：%d -> %d", i, counts[i], n)
		}
	}
}
func Test物理公式精确计算(t *testing.T) {
	a, d, recommend, e := CalculateEfficiency(100, 20, 10, 70)
	if e != nil {
		t.Fatal(e)
	}
	if a != 54.5 || d != 15.5 || !recommend {
		t.Fatalf("计算结果错误：效率%.2f 衰减%.2f 建议%v", a, d, recommend)
	}
	for _, tc := range []struct {
		v    float64
		z, a string
	}{{1.79, "A", "正常"}, {1.8, "B", "关注"}, {4.5, "C", "报警"}, {7.1, "D", "危险停机"}} {
		z, a := AssessVibration(tc.v, 20)
		if z != tc.z || a != tc.a {
			t.Fatalf("振动阈值%.2f结果错误：%s %s", tc.v, z, a)
		}
	}
	z2, a2 := AssessVibration(1, 85)
	if z2 != "D" || a2 != "危险停机" {
		t.Fatal("轴承高温门禁未触发")
	}
}
func Test并发闭环仅成功一次(t *testing.T) {
	db := testDB(t)
	p := PumpProfile{PlantID: 1, AssetCode: "泵组并发", AssetName: "并发测试泵", EquipType: "离心泵", DesignEffPct: 70, RatedFlowM3H: 10, RatedHeadM: 10, Status: "在运"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	o := OverhaulOrder{PlantID: 1, ProfileID: p.ID, OrderNo: "并发工单", TriggerType: "综合预警", Maintainer: "张工", Status: "待检修"}
	if e := db.Create(&o).Error; e != nil {
		t.Fatal(e)
	}
	r := router(db, nil)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := request(r, "PUT", "overhaul-orders/"+jsonNumber(o.ID)+"/close", map[string]any{"verifier": "李工", "postVibMmS": 2.1})
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	success := 0
	for code := range codes {
		if code == 200 {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("并发闭环应且仅应成功一次，实际%d", success)
	}
}
