package handler

import (
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPolishCockpitDemoDataCompletesSeriesAndIsIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:polish_cockpit_test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&HydReservoir{}, &model.Device{}, &model.Alarm{}); err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{OrgID: 100, Name: "太湖湾污水厂", ShortName: "太湖湾厂", Capacity: 10, Process: "AGS"},
		{OrgID: 101, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8, Process: "AAO_MBR"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	var reservoirs []HydReservoir
	for i := 0; i < 12; i++ {
		reservoirs = append(reservoirs, HydReservoir{Code: "R", Name: "水库", BaseLv: 8, FloodLimit: 5})
	}
	if err := db.Create(&reservoirs).Error; err != nil {
		t.Fatal(err)
	}
	var devices []model.Device
	for i := 0; i < 1000; i++ {
		devices = append(devices, model.Device{PlantID: plants[i%len(plants)].ID, Status: "fault"})
	}
	if err := db.CreateInBatches(&devices, 200).Error; err != nil {
		t.Fatal(err)
	}
	var alarms []model.Alarm
	for i := 0; i < 50; i++ {
		alarms = append(alarms, model.Alarm{PlantID: plants[i%len(plants)].ID, Status: "open"})
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishCockpitDemoData(db); err != nil {
		t.Fatal(err)
	}
	var reservoirRows []HydReservoir
	if err := db.Order("id").Find(&reservoirRows).Error; err != nil {
		t.Fatal(err)
	}
	for i, r := range reservoirRows {
		gap := r.FloodLimit - r.BaseLv
		if i < 10 && (gap < .4 || gap > 1.8) {
			t.Fatalf("reservoir %d flood clearance %.2f", i, gap)
		}
		if i >= 10 && (gap > -0.15 || gap < -0.35) {
			t.Fatalf("reservoir %d warning clearance %.2f", i, gap)
		}
	}
	var faultCount, openCount int64
	if err := db.Model(&model.Device{}).Where("status = ?", "fault").Count(&faultCount).Error; err != nil {
		t.Fatal(err)
	}
	if faultCount < 3 || faultCount > 5 {
		t.Fatalf("fault devices=%d", faultCount)
	}
	if err := db.Model(&model.Alarm{}).Where("status IN ?", []string{"open", "ack"}).Count(&openCount).Error; err != nil {
		t.Fatal(err)
	}
	if openCount < 18 || openCount > 28 {
		t.Fatalf("unclosed alarms=%d", openCount)
	}
	var projects []CockpitProject
	if err := db.Find(&projects).Error; err != nil {
		t.Fatal(err)
	}
	if len(projects) != 32 {
		t.Fatalf("project count=%d, want 32", len(projects))
	}
	projectNames := map[string]bool{}
	for _, p := range projects {
		if projectNames[p.Name] {
			t.Fatalf("duplicate project name %q", p.Name)
		}
		projectNames[p.Name] = true
	}
	var hazards []SafetyHazard
	if err := db.Find(&hazards).Error; err != nil {
		t.Fatal(err)
	}
	category := map[string]bool{}
	closedCount := 0
	for _, h := range hazards {
		category[h.Category] = true
		if h.Status == "已闭环" {
			closedCount++
		}
	}
	for _, required := range []string{"有限空间", "危化品", "爆管抢修", "城市内涝"} {
		if !category[required] {
			t.Fatalf("missing hazard topic %s", required)
		}
	}
	if float64(closedCount)/float64(len(hazards)) < .88 {
		t.Fatalf("hazard closure rate %.1f%%", 100*float64(closedCount)/float64(len(hazards)))
	}
	now := time.Now().Truncate(time.Hour)
	yesterday := now.AddDate(0, 0, -1)
	var hourly int64
	if err := db.Model(&model.MetricPoint{}).Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", plants[0].ID, "inflow", yesterday, yesterday.Add(24*time.Hour)).Count(&hourly).Error; err != nil {
		t.Fatal(err)
	}
	if hourly != 24 {
		t.Fatalf("yesterday inflow buckets = %d, want 24", hourly)
	}
	readKwh := func(pid uint) float64 {
		var power, inflow float64
		if err := db.Model(&model.MetricPoint{}).Select("sum(value)").Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", pid, "power", yesterday, yesterday.Add(24*time.Hour)).Scan(&power).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.MetricPoint{}).Select("sum(value)").Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", pid, "inflow", yesterday, yesterday.Add(24*time.Hour)).Scan(&inflow).Error; err != nil {
			t.Fatal(err)
		}
		return power / inflow
	}
	if v := readKwh(plants[0].ID); v < .20 || v > .22 {
		t.Fatalf("AGS kWh/m3 = %.3f", v)
	}
	if v := readKwh(plants[1].ID); v < .30 || v > .33 {
		t.Fatalf("MBR kWh/m3 = %.3f", v)
	}
	var before int64
	if err := db.Model(&model.MetricPoint{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishCockpitDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	if err := db.Model(&model.MetricPoint{}).Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("rerun inserted metric rows: before=%d after=%d", before, after)
	}
}

func TestCkUseCompleteYesterdayFallsBackForSparseDay(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:cockpit_yesterday_test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.MetricPoint{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, ckCST)
	yesterday := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, ckCST)
	prior := yesterday.AddDate(0, 0, -1)
	var rows []model.MetricPoint
	for i := 0; i < 24; i++ {
		rows = append(rows, model.MetricPoint{PlantID: 7, Code: "inflow", TS: prior.Add(time.Duration(i) * time.Hour), Value: 100}, model.MetricPoint{PlantID: 7, Code: "power", TS: prior.Add(time.Duration(i) * time.Hour), Value: 20})
	}
	for i := 0; i < 10; i++ {
		rows = append(rows, model.MetricPoint{PlantID: 7, Code: "inflow", TS: yesterday.Add(time.Duration(i) * time.Hour), Value: 1})
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := map[uint]map[string]any{7: {"plantId": uint(7), "inflow": float64(10)}}
	ckUseCompleteYesterday(db, []uint{7}, out, now)
	if got := out[7]["inflow"]; got != float64(2400) {
		t.Fatalf("fallback inflow = %v, want 2400", got)
	}
	if got := out[7]["power"]; got != float64(480) {
		t.Fatalf("fallback power = %v, want 480", got)
	}
}
