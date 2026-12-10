package handler

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func drSimDB(t *testing.T) *gorm.DB {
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
	err = db.AutoMigrate(
		&model.Plant{}, &model.DrainZone{}, &model.Outfall{}, &model.PumpStation{},
		&model.Household{}, &model.Manhole{}, &model.PipeSegment{}, &model.MonitorPoint{},
		&model.MonitorReading{}, &model.MetricPoint{}, &DrDispatchOrder{},
		&DrOverflowPriority{}, &DrPlantLink{}, &DrStorageCurve{},
	)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDrStorageCurveAndPriorityRules(t *testing.T) {
	pts := drStorageCurvePoints(7, 1, 10000)
	if len(pts) != 7 {
		t.Fatalf("档数 %d", len(pts))
	}
	if pts[0].Volume != 0 || pts[len(pts)-1].Volume != 10000 {
		t.Fatalf("端点库容 %v → %v", pts[0].Volume, pts[len(pts)-1].Volume)
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].Volume <= pts[i-1].Volume || pts[i].Remark != drSimCaliber {
			t.Fatalf("曲线未严格递增或缺少口径标注：%+v", pts[i])
		}
	}
	if drStorageCurvePoints(1, 1, 0) != nil {
		t.Fatal("零容积不应生成曲线")
	}
	dec := time.Date(2026, 12, 10, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))
	lv, inter := drDispatchPriorityAt("次要", "允许间歇冒溢；汛期升为一般", dec)
	if lv != "次要" || !inter {
		t.Fatalf("12 月次要区应为次要且允许间歇，得到 %s %v", lv, inter)
	}
	jul := time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC)
	lv, inter = drDispatchPriorityAt("次要", "允许间歇冒溢；汛期升为一般", jul)
	if lv != "一般" || inter {
		t.Fatalf("汛期次要区应升为一般，得到 %s %v", lv, inter)
	}
	lv, _ = drDispatchPriorityAt("一般", "汛期（6–9月）升为重点", jul)
	if lv != "重点" {
		t.Fatalf("汛期一般区应升为重点，得到 %s", lv)
	}
	win := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	lv, _ = drDispatchPriorityAt("一般", "学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点", win)
	if lv != "重点" {
		t.Fatalf("学校假期应升为重点，得到 %s", lv)
	}
	lv, _ = drDispatchPriorityAt("一般", "学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点", dec)
	if lv != "一般" {
		t.Fatalf("非假期学校片区保持一般，得到 %s", lv)
	}
	if math.Abs(drLinkCapacityM3h(1000)-math.Pi*0.5*0.5*3600) > 1e-6 {
		t.Fatalf("管径 1000mm 输送能力不符：%v", drLinkCapacityM3h(1000))
	}
	if drLinkCapacityM3h(0) != 0 {
		t.Fatal("无管径不应给出能力")
	}
}

func TestDrPlantLinkSeedFromCrossSegment(t *testing.T) {
	db := drSimDB(t)
	db.Create(&model.Plant{OrgID: 11, Name: "甲厂", ShortName: "甲", Capacity: 5})
	db.Create(&model.Plant{OrgID: 12, Name: "乙厂", ShortName: "乙", Capacity: 5})
	db.Create(&model.Manhole{PlantID: 1, Code: "A", Kind: "WS"})
	db.Create(&model.Manhole{PlantID: 2, Code: "B", Kind: "WS"})
	db.Create(&model.PipeSegment{PlantID: 1, Code: "X", Kind: "WS", UpID: 1, DownID: 2, Diameter: 1000})
	h := &H{DB: db}
	drSeedPlantLinks(h)
	drSeedPlantLinks(h)
	var rows []DrPlantLink
	db.Find(&rows)
	if len(rows) != 1 || rows[0].FromPlantID != 1 || rows[0].ToPlantID != 2 || rows[0].Diameter != 1000 {
		t.Fatalf("应只留下一条跨厂边：%+v", rows)
	}
	if math.Abs(rows[0].Capacity-drLinkCapacityM3h(1000)) > 1e-6 || !strings.Contains(rows[0].Source, "pipe_segments") {
		t.Fatalf("能力或来源不符：%+v", rows[0])
	}
}
