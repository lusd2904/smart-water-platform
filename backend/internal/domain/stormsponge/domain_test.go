package stormsponge

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	"swplatform/internal/model"
)

var stormTestDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:stormsponge_%s_%d?mode=memory&cache=shared", name, stormTestDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRunoffFormulaAndArchiveGate(t *testing.T) {
	composite, control, err := CalculateRunoff(2, 3, .8, .2)
	if err != nil || composite != .44 || control != 56 {
		t.Fatalf("formula = %v, %v, %v", composite, control, err)
	}
	db := testDB(t)
	p := SpongeProject{PlantID: 1, ProjectNo: "P-01", ZoneName: "东区", AreaHa: 3, TargetControlPct: 70, Status: "建设中"}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	bad := RunoffCheck{PlantID: 1, ProjectID: p.ID, CheckNo: "C-01", HardAreaHa: 1, GreenAreaHa: 1, HardCoeff: .9, GreenCoeff: .8}
	if err := CreateRunoffCheck(db, &bad); err != nil {
		t.Fatal(err)
	}
	if bad.Passed {
		t.Fatal("未达标核查被判定为达标")
	}
	if err := ArchiveProject(db, p.ID, []uint{1}); err == nil {
		t.Fatal("未达标项目被归档")
	}
	good := RunoffCheck{PlantID: 1, ProjectID: p.ID, CheckNo: "C-02", HardAreaHa: 1, GreenAreaHa: 3, HardCoeff: .5, GreenCoeff: .1, CheckedAt: time.Now().Add(time.Hour)}
	if err := CreateRunoffCheck(db, &good); err != nil {
		t.Fatal(err)
	}
	if err := ArchiveProject(db, p.ID, []uint{1}); err != nil {
		t.Fatal(err)
	}
}

func TestRectifyCloseGates(t *testing.T) {
	db := testDB(t)
	point := WaterlogPoint{PlantID: 1, PointCode: "W-01", LocationName: "南门", RiskLevel: "高", Status: "整治中"}
	plan := RectifyPlan{PlantID: 1, PointID: 1, PlanNo: "R-01", MeasureDesc: "清掏并增设篦子", Owner: "张三", Status: "整改中"}
	if err := db.Create(&point).Error; err != nil {
		t.Fatal(err)
	}
	plan.PointID = point.ID
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	if err := CloseRectifyPlan(db, plan.ID, "李四", 49, 10, []uint{1}); err == nil {
		t.Fatal("暴雨量不足未拦截")
	}
	if err := CloseRectifyPlan(db, plan.ID, "李四", 60, 16, []uint{1}); err == nil {
		t.Fatal("积水深度超限未拦截")
	}
	if err := CloseRectifyPlan(db, plan.ID, " 张三 ", 60, 10, []uint{1}); err == nil {
		t.Fatal("同人核销未拦截")
	}
	if err := CloseRectifyPlan(db, plan.ID, "李四", 60, 10, []uint{1}); err != nil {
		t.Fatal(err)
	}
	var gotPlan RectifyPlan
	var gotPoint WaterlogPoint
	db.First(&gotPlan, plan.ID)
	db.First(&gotPoint, point.ID)
	if gotPlan.Status != "已销号" || gotPoint.Status != "已销号" || gotPlan.ClosedAt == nil {
		t.Fatalf("close result: %+v %+v", gotPlan, gotPoint)
	}
}

func TestConcurrentArchiveAndCloseOnlyOnce(t *testing.T) {
	db := testDB(t)
	p := SpongeProject{PlantID: 1, ProjectNo: "P-02", ZoneName: "西区", AreaHa: 2, TargetControlPct: 50, Status: "建设中"}
	db.Create(&p)
	check := RunoffCheck{PlantID: 1, ProjectID: p.ID, CheckNo: "C-03", HardAreaHa: 1, GreenAreaHa: 1, HardCoeff: .4, GreenCoeff: .2}
	if err := CreateRunoffCheck(db, &check); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- ArchiveProject(db, p.ID, []uint{1}) == nil }()
	}
	wg.Wait()
	close(results)
	n := 0
	for ok := range results {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("archive successes=%d", n)
	}

	point := WaterlogPoint{PlantID: 1, PointCode: "W-02", LocationName: "西门", RiskLevel: "中", Status: "整治中"}
	db.Create(&point)
	plan := RectifyPlan{PlantID: 1, PointID: point.ID, PlanNo: "R-02", MeasureDesc: "修复边沟", Owner: "王一", Status: "整改中"}
	db.Create(&plan)
	results = make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- CloseRectifyPlan(db, plan.ID, "赵二", 80, 5, []uint{1}) == nil }()
	}
	wg.Wait()
	close(results)
	n = 0
	for ok := range results {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("close successes=%d", n)
	}
}

func TestScopeFailClosedAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty scope allowed plant")
	}
	db := testDB(t)
	var n int64
	db.Model(&SpongeProject{}).Scopes(func(q *gorm.DB) *gorm.DB { return httputil.ApplyPlantScope(q, "plant_id", nil) }).Count(&n)
	if n != 0 {
		t.Fatal("empty query scope exposed rows")
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Name: "清源水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var first int64
	db.Model(&SpongeProject{}).Count(&first)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var second int64
	db.Model(&SpongeProject{}).Count(&second)
	if first != second {
		t.Fatalf("demo not idempotent: %d != %d", first, second)
	}
	if httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty ordinary scope allowed")
	}
}
