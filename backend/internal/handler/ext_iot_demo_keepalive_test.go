package handler

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func demoKeepaliveDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + ".db"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPolishIotDemoKeepaliveEmptyDatabase(t *testing.T) {
	if err := PolishIotOverviewDemoData(demoKeepaliveDB(t)); err != nil {
		t.Fatalf("empty database should be safe: %v", err)
	}
	if err := PolishIotOverviewDemoData(nil); err != nil {
		t.Fatalf("nil database should be safe: %v", err)
	}
}

func TestPolishIotDemoKeepaliveIdempotentAndAggregates(t *testing.T) {
	db := demoKeepaliveDB(t)
	if err := db.AutoMigrate(&IotAdapter{}, &IotStatsHour{}, &IotDevice{}, &IotBind{}, &IotProperty{}); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-time.Hour)
	if err := db.Create(&IotAdapter{Protocol: "mqtt", Status: "online", LastMsgAt: &stale, LastHeartbeatAt: &stale}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "P01-TEST", ProductKey: "flow"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProperty{ProductKey: "flow", Code: "a", SampleSec: 60}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "P01-TEST", PropCode: "a"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishIotOverviewDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishIotOverviewDemoData(db); err != nil {
		t.Fatal(err)
	}
	var adapter IotAdapter
	if err := db.First(&adapter).Error; err != nil {
		t.Fatal(err)
	}
	if adapter.LastMsgAt == nil || adapter.LastHeartbeatAt == nil || time.Since(*adapter.LastMsgAt) > time.Second || time.Since(*adapter.LastHeartbeatAt) > time.Second {
		t.Fatalf("adapter timestamps not refreshed: %+v", adapter)
	}
	var rows []IotStatsHour
	if err := db.Order("hour").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("expected today's hourly records")
	}
	for _, row := range rows {
		if row.Expected <= 0 || row.Received != row.Expected*982/1000 || row.Valid != row.Received*991/1000 {
			t.Fatalf("unexpected aggregate: %+v", row)
		}
	}
	var count int64
	if err := db.Model(&IotStatsHour{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != int64(len(rows)) {
		t.Fatalf("duplicate rows after repeated call: %d != %d", count, len(rows))
	}
}
