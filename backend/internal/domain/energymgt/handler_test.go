package energymgt

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestEnergyRules(t *testing.T) {
	if e := ValidatePump(PumpPlan{Name: "计划", PeakPrice: 1, FlatPrice: .7, ValleyPrice: .3, PlannedVolume: 100, PredictedMinLevel: 2.4, SafetyLevel: 2.5, WorstPressure: .18}); e == nil {
		t.Fatal("低于安全液位应拦截")
	}
	if e := ValidatePump(PumpPlan{Name: "计划", PeakPrice: 1, FlatPrice: .7, ValleyPrice: .3, PlannedVolume: 100, PredictedMinLevel: 2.7, SafetyLevel: 2.5, WorstPressure: .159}); e == nil {
		t.Fatal("压力不足应拦截")
	}
	if rate, status, e := AssessDemand(100, 95); e != nil || rate != 95 || status != "red" {
		t.Fatalf("需量告警计算错误: %v %s %v", rate, status, e)
	}
	if rate, _, e := AssessDemand(100, 90); e != nil || rate != 90 {
		t.Fatalf("黄色边界计算错误: %v %v", rate, e)
	}
	if rate, amount, e := AssessVPP(100, 2, 1, 40); e != nil || rate != 40 || amount != 0 {
		t.Fatalf("低于一半响应不应结算: %v %v %v", rate, amount, e)
	}
	if _, amount, e := AssessVPP(100, 2, 1, 60); e != nil || amount != 120 {
		t.Fatalf("阶梯折算金额错误: %v %v", amount, e)
	}
	if d, e := EnPIDeviation(2, 2.2); e != nil || d != 10 {
		t.Fatalf("能效偏差错误: %v %v", d, e)
	}
}
func TestEnsureSchemaAndPolishIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("INSERT INTO plants(id) VALUES (1),(2)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&PumpPlan{}, &DemandRecord{}, &VPPResponse{}, &EnPIReview{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n < 3 {
			t.Fatalf("%T 记录不足: %d", m, n)
		}
	}
}
func TestScopeMiddlewareKey(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	c.Set("energymgt.plant_ids", []uint{1})
	if !httputil.ContainsPlant(ids(c), 1) {
		t.Fatal("授权厂站读取失败")
	}
}
