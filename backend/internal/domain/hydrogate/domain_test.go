package hydrogate

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"math"
	"swplatform/internal/httputil"
	"sync"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestCalculateFlowBoundaryAndPrecision(t *testing.T) {
	v, e := CalculateFlow(.62, 4, 1.2, .85, 3)
	if e != nil || v != Round2(.62*4*1.2*sqrt(2*9.81*.85)) {
		t.Fatalf("flow %v err %v", v, e)
	}
	for _, x := range []float64{-.1, 1, .39} {
		if _, e = CalculateFlow(x, 4, 1, 1, 3); e == nil {
			t.Fatalf("accepted coefficient %v", x)
		}
	}
	if _, e = CalculateFlow(.6, 4, 1, -1, 3); e == nil {
		t.Fatal("accepted negative head")
	}
	if _, e = CalculateFlow(.6, 4, 4, 1, 3); e == nil {
		t.Fatal("accepted excessive opening")
	}
}
func TestExecuteInterlocksAndRace(t *testing.T) {
	db := testDB(t)
	g := GateAsset{PlantID: 1, GateCode: "闸", GateName: "闸门", WidthM: 3, MaxOpenM: 3, CurrentOpenM: 0, Status: "正常"}
	db.Create(&g)
	mk := func(no string, target float64) GateOrder {
		o := GateOrder{PlantID: 1, GateID: g.ID, OrderNo: no, TargetOpenM: target, Issuer: "甲", Status: "待执行"}
		db.Create(&o)
		return o
	}
	o := mk("锁定", 1)
	db.Model(&g).Update("status", "检修锁定")
	if ExecuteOrder(db, o.ID, "乙", []uint{1}) == nil {
		t.Fatal("inspection lock passed")
	}
	db.Model(&g).Update("status", "正常")
	p := GatePatrol{PlantID: 1, GateID: g.ID, DefectLevel: "严重", Status: "待整改"}
	db.Create(&p)
	if ExecuteOrder(db, o.ID, "乙", []uint{1}) == nil {
		t.Fatal("serious defect passed")
	}
	db.Delete(&p)
	if ExecuteOrder(db, o.ID, "甲", []uint{1}) == nil {
		t.Fatal("same reviewer passed")
	}
	if ExecuteOrder(db, o.ID, "", []uint{1}) == nil {
		t.Fatal("empty reviewer passed")
	}
	o = mk("并发", 2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ExecuteOrder(db, o.ID, "乙", []uint{1}) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("success=%d", success)
	}
}
func TestPlantScopeClosedAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) || httputil.ContainsPlant([]uint{2}, 1) {
		t.Fatal("plant membership is not closed")
	}
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var p struct{ ID uint }
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Model(&GateAsset{}).Count(new(int64))
	var count int64
	db.Model(&GateAsset{}).Count(&count)
	if count != 2 {
		t.Fatalf("gates=%d", count)
	}
	_ = p
}
func sqrt(v float64) float64 { return math.Sqrt(v) }
