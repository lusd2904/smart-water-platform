package handler

import (
	"sync"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPolishDrainageDemoDataIdempotentAndFresh(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:polish_drainage_idempotent?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&IotProduct{}, &IotDevice{}, &t29i7IotPointLatest{}, &model.MonitorPoint{}, &model.RuralStation{}, &DrRuralSample{}); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := db.Create(&IotProduct{Key: "dr-demo", Category: "drainage"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "dr-demo-1", ProductKey: "dr-demo", Online: true, LastSeen: &stale}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "dr-demo-offline", ProductKey: "dr-demo", Online: false, LastSeen: &stale}).Error; err != nil {
		t.Fatal(err)
	}
	value := 12.0
	if err := db.Create(&t29i7IotPointLatest{PointID: 4, PlantID: 1, PointCode: "dr-point", IotCode: "dr-demo-1", PropCode: "level", Value: &value, Q: 0, DevTS: &stale, RecvTS: stale, Source: "mqtt"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RuralStation{Base: model.Base{ID: 9}, PlantID: 1, Code: "rural-9", Status: "running", Compliant: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&DrRuralSample{PlantID: 1, StationID: 9, SampledAt: stale, Source: "seed", COD: 33, NH3: 2, TP: 0.3, Pass: true}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := PolishDrainageDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	var online, offline IotDevice
	if err := db.Where("iot_code = ?", "dr-demo-1").First(&online).Error; err != nil {
		t.Fatal(err)
	}
	if online.LastSeen == nil || time.Since(*online.LastSeen) > time.Minute {
		t.Fatalf("online device timestamp not refreshed: %+v", online.LastSeen)
	}
	if err := db.Where("iot_code = ?", "dr-demo-offline").First(&offline).Error; err != nil {
		t.Fatal(err)
	}
	if offline.Online || offline.LastSeen == nil || !offline.LastSeen.Equal(stale) {
		t.Fatalf("offline device changed: %+v", offline)
	}
	var latest t29i7IotPointLatest
	if err := db.First(&latest, "point_id = ?", 4).Error; err != nil {
		t.Fatal(err)
	}
	if latest.DevTS == nil || time.Since(*latest.DevTS) > time.Minute || time.Since(latest.RecvTS) > time.Minute {
		t.Fatalf("latest point not refreshed: %+v", latest)
	}
	var samples int64
	if err := db.Model(&DrRuralSample{}).Where("station_id = ?", 9).Count(&samples).Error; err != nil {
		t.Fatal(err)
	}
	if samples != 1 {
		t.Fatalf("expected one idempotently refreshed sample, got %d", samples)
	}
	var sample DrRuralSample
	if err := db.First(&sample, "station_id = ?", 9).Error; err != nil {
		t.Fatal(err)
	}
	if time.Since(sample.SampledAt) > time.Minute {
		t.Fatalf("sample timestamp not refreshed: %v", sample.SampledAt)
	}
}

func TestPolishDrainageDemoDataConcurrent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:polish_drainage_concurrent?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.RuralStation{}, &DrRuralSample{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RuralStation{Base: model.Base{ID: 21}, PlantID: 1, Code: "rural-21", Status: "running", Compliant: true}).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := 0; i < cap(errCh); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errCh <- PolishDrainageDemoData(db) }()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Model(&DrRuralSample{}).Where("station_id = ?", 21).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("concurrent polish inserted duplicate samples: %d", count)
	}
}
