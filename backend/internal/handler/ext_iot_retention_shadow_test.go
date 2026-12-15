package handler

import (
	"testing"
	"time"

	"gorm.io/gorm"
)

func iotRetentionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	h := demoFeedTestDB(t)
	for _, stmt := range []string{
		"CREATE TABLE iot_stats_hour (id INTEGER PRIMARY KEY, iot_code TEXT, hour DATETIME)",
	} {
		if err := h.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	return h.DB
}

func TestIotRetentionShadowPrunesIoTTablesByKeepDays(t *testing.T) {
	t.Setenv("SW_DEMO_FEED", "false")
	t.Setenv("SW_IOT_RETENTION_ENABLE", "true")
	t.Setenv("SW_IOT_KEEP_DAYS", "14")
	t.Setenv("SW_DB_DRIVER", "mysql")
	t.Setenv("SW_DSN", "tcp(localhost:")
	h := &H{DB: iotRetentionTestDB(t)}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, table := range []struct{ name, col string }{{"device_readings", "ts"}, {"monitor_readings", "ts"}, {"iot_stats_hour", "hour"}} {
		for _, daysAgo := range []int{50, 20, 13, 0} {
			at := now.AddDate(0, 0, -daysAgo).Format(demoFeedLayout)
			if err := h.DB.Exec("INSERT INTO "+table.name+" ("+table.col+") VALUES (?)", at).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if n, err := h.iotRetentionPrune(now); err != nil || n != 6 {
		t.Fatalf("deleted=%d err=%v, want six expired rows", n, err)
	}
	for _, table := range []struct{ name, col string }{{"device_readings", "ts"}, {"monitor_readings", "ts"}, {"iot_stats_hour", "hour"}} {
		var kept int64
		if err := h.DB.Table(table.name).Where(table.col+" >= ?", now.AddDate(0, 0, -14).Format(demoFeedLayout)).Count(&kept).Error; err != nil || kept != 2 {
			t.Fatalf("%s kept=%d err=%v, want recent 2 rows", table.name, kept, err)
		}
	}
}

func TestIotRetentionShadowMinimumAndSwitches(t *testing.T) {
	t.Setenv("SW_DEMO_FEED", "false")
	t.Setenv("SW_IOT_RETENTION_ENABLE", "true")
	t.Setenv("SW_IOT_KEEP_DAYS", "1")
	t.Setenv("SW_DB_DRIVER", "mysql")
	t.Setenv("SW_DSN", "tcp(localhost:")
	h := &H{DB: iotRetentionTestDB(t)}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, daysAgo := range []int{15, 14, 13} {
		if err := h.DB.Exec("INSERT INTO iot_stats_hour (hour) VALUES (?)", now.AddDate(0, 0, -daysAgo).Format(demoFeedLayout)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if n, err := h.iotRetentionPrune(now); err != nil || n != 1 {
		t.Fatalf("14-day floor deleted=%d err=%v, want only the 15-day row", n, err)
	}
	t.Setenv("SW_IOT_RETENTION_ENABLE", "false")
	if n, err := h.iotRetentionPrune(now); err != nil || n != 0 {
		t.Fatalf("disabled retention deleted=%d err=%v", n, err)
	}
}

func TestIotRetentionShadowEnableDefaultsToDemoFeed(t *testing.T) {
	t.Setenv("SW_DEMO_FEED", "false")
	t.Setenv("SW_IOT_RETENTION_ENABLE", "")
	if iotRetentionEnabled() {
		t.Fatal("retention should inherit the disabled demo-feed default")
	}
	t.Setenv("SW_DEMO_FEED", "true")
	if !iotRetentionEnabled() {
		t.Fatal("retention should inherit enabled demo-feed")
	}
}

func TestIotRetentionShadowSeparatesDemoAndIoTPruning(t *testing.T) {
	t.Setenv("SW_DEMO_FEED", "true")
	t.Setenv("SW_IOT_RETENTION_ENABLE", "true")
	t.Setenv("SW_DEMO_FEED_KEEP_DAYS", "14")
	t.Setenv("SW_IOT_KEEP_DAYS", "60")
	t.Setenv("SW_DB_DRIVER", "mysql")
	t.Setenv("SW_DSN", "tcp(localhost:")
	h := demoFeedTestDB(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, bind := range []IotBind{
		{IotCode: "DEV-1", PropCode: "flow", Target: "device", TargetID: 1, TargetCode: "flow"},
		{IotCode: "MON-1", PropCode: "flow", Target: "monitor", TargetID: 1},
	} {
		if err := h.DB.Create(&bind).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []demoFeedTable{demoFeedTables[1], demoFeedTables[2]} {
		demoFeedSeedRow(t, h, table, now.AddDate(0, 0, -30), 1, "flow", 1)
		demoFeedSeedRow(t, h, table, now.AddDate(0, 0, -30), 2, "flow", 1)
		demoFeedSeedRow(t, h, table, now, 3, "flow", 1)
	}
	if n, err := h.demoFeedPrune(now); err != nil || n != 2 {
		t.Fatalf("demo prune deleted=%d err=%v, want only two unbound rows", n, err)
	}
	for _, name := range []string{"device_readings", "monitor_readings"} {
		var count int64
		if err := h.DB.Table(name).Count(&count).Error; err != nil || count != 2 {
			t.Fatalf("demo prune should preserve bound history and recent row in %s: count=%d err=%v", name, count, err)
		}
	}
	if n, err := h.iotRetentionPrune(now); err != nil || n != 0 {
		t.Fatalf("60-day IoT retention should keep 30-day readings: deleted=%d err=%v", n, err)
	}
}

func TestIotRetentionShadowAckTimeoutAndTransitions(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	oldDesired := now.Add(-2 * time.Hour)
	updatedAt := now.Add(-time.Minute) // reported telemetry refreshed UpdatedAt.
	if got := f4Ack(false, 0, 3, oldDesired, now, 15*time.Minute); got != "timeout" {
		t.Fatalf("old desired clock with fresh reported clock = %q, want timeout", got)
	}
	freshDesired := now.Add(-time.Minute)
	if got := f4Ack(false, 0, 4, freshDesired, now, 15*time.Minute); got != "pending" {
		t.Fatalf("fresh desired clock = %q, want pending", got)
	}
	if got := f4Ack(true, 4, 4, freshDesired, now, 15*time.Minute); got != "acked" {
		t.Fatalf("matching receipt = %q, want acked", got)
	}
	if got := f4Ack(true, 3, 4, freshDesired, now, 15*time.Minute); got != "pending" {
		t.Fatalf("stale receipt = %q, want pending", got)
	}
	_ = updatedAt // UpdatedAt is intentionally irrelevant to these assertions.
}

func TestIotRetentionShadowGormCallback(t *testing.T) {
	db := iotRetentionTestDB(t)
	if err := db.AutoMigrate(&IotShadow{}); err != nil {
		t.Fatal(err)
	}
	installIotShadowDesiredAtCallbacks(db)
	shadow := IotShadow{IotCode: "SHADOW-1", Desired: "{\"sampleSec\":60}", UpdatedAt: time.Now().Add(-time.Hour)}
	if err := db.Create(&shadow).Error; err != nil {
		t.Fatal(err)
	}
	if shadow.DesiredAt == nil {
		t.Fatal("create did not set desiredAt")
	}
	createdAt := *shadow.DesiredAt
	reportedUpdate := time.Now().Add(time.Minute)
	if err := db.Model(&shadow).Updates(map[string]any{"reported": "{\"props\":{\"x\":1}}", "updated_at": reportedUpdate}).Error; err != nil {
		t.Fatal(err)
	}
	var afterReported IotShadow
	if err := db.First(&afterReported, shadow.ID).Error; err != nil {
		t.Fatal(err)
	}
	if afterReported.DesiredAt == nil || !afterReported.DesiredAt.Equal(createdAt) {
		t.Fatalf("reported update changed desiredAt: got %v want %v", afterReported.DesiredAt, createdAt)
	}
	if err := db.Model(&afterReported).Updates(map[string]any{"desired": "{\"sampleSec\":30}"}).Error; err != nil {
		t.Fatal(err)
	}
	var afterDesired IotShadow
	if err := db.First(&afterDesired, shadow.ID).Error; err != nil {
		t.Fatal(err)
	}
	if afterDesired.DesiredAt == nil || !afterDesired.DesiredAt.After(createdAt) {
		t.Fatalf("desired update did not advance desiredAt: got %v old %v", afterDesired.DesiredAt, createdAt)
	}
}
