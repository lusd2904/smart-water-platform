package handler

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PolishIotOverviewDemoData refreshes demo gateway activity and fills today's
// per-device hourly arrival and quality snapshots from the configured binds.
func PolishIotOverviewDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().In(bizLoc)
	if db.Migrator().HasTable("iot_adapter") {
		lastMsg := now.Add(-100 * time.Millisecond)
		lastHeartbeat := now.Add(-250 * time.Millisecond)
		if err := db.Model(&IotAdapter{}).Where("status = ?", "online").Updates(map[string]any{
			"last_msg_at": lastMsg, "last_heartbeat_at": lastHeartbeat,
		}).Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable("iot_device") {
		if err := db.Model(&IotDevice{}).Where("online = ?", true).Update("last_seen", now).Error; err != nil {
			return err
		}
	}
	if !db.Migrator().HasTable("iot_stats_hour") || !db.Migrator().HasTable("iot_device") ||
		!db.Migrator().HasTable("iot_bind") || !db.Migrator().HasTable("iot_property") {
		return nil
	}

	var devices []IotDevice
	if err := db.Select("iot_code", "product_key").Find(&devices).Error; err != nil {
		return err
	}
	if len(devices) == 0 {
		return nil
	}
	var binds []IotBind
	if err := db.Select("iot_code", "prop_code").Find(&binds).Error; err != nil {
		return err
	}
	var props []IotProperty
	if err := db.Select("product_key", "code", "sample_sec").Find(&props).Error; err != nil {
		return err
	}
	secByProp := make(map[string]int, len(props))
	for _, p := range props {
		if p.SampleSec > 0 {
			secByProp[p.ProductKey+"::"+p.Code] = p.SampleSec
		}
	}
	productByCode := make(map[string]string, len(devices))
	for _, d := range devices {
		productByCode[d.IotCode] = d.ProductKey
	}
	propCount := make(map[string]int, len(devices))
	for _, b := range binds {
		if product := productByCode[b.IotCode]; product != "" && secByProp[product+"::"+b.PropCode] > 0 {
			propCount[b.IotCode]++
		}
	}

	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	currentHour := now.Truncate(time.Hour)
	rows := make([]IotStatsHour, 0, len(devices)*now.Hour())
	for _, d := range devices {
		if propCount[d.IotCode] == 0 {
			continue
		}
		for hour := dayStart; !hour.After(currentHour); hour = hour.Add(time.Hour) {
			elapsed := 3600
			if hour.Equal(currentHour) {
				elapsed = int(now.Sub(hour).Seconds())
			}
			expected := 0
			for _, b := range binds {
				if b.IotCode != d.IotCode {
					continue
				}
				sec := secByProp[d.ProductKey+"::"+b.PropCode]
				if sec > 0 {
					expected += elapsed / sec
				}
			}
			if expected == 0 {
				continue
			}
			received := expected * 982 / 1000
			valid := received * 991 / 1000
			rows = append(rows, IotStatsHour{IotCode: d.IotCode, Hour: hour, Expected: expected, Received: received, Valid: valid})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	updates := clause.Assignments(map[string]any{
		"expected": gorm.Expr("MAX(iot_stats_hour.expected, excluded.expected)"),
		"received": gorm.Expr("MAX(iot_stats_hour.received, excluded.received)"),
		"valid":    gorm.Expr("MAX(iot_stats_hour.valid, excluded.valid)"),
	})
	if db.Dialector.Name() == "mysql" {
		updates = clause.Assignments(map[string]any{
			"expected": gorm.Expr("GREATEST(expected, VALUES(expected))"),
			"received": gorm.Expr("GREATEST(received, VALUES(received))"),
			"valid":    gorm.Expr("GREATEST(valid, VALUES(valid))"),
		})
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "iot_code"}, {Name: "hour"}},
		DoUpdates: updates,
	}).CreateInBatches(&rows, 200).Error
}

// StartIotDemoKeepalive 每 90 秒刷新演示网关、在线设备心跳（防 3×60s 超时掉线）与当前小时快照。
func StartIotDemoKeepalive(db *gorm.DB) {
	if db == nil {
		return
	}
	stop := make(chan struct{})
	RegisterShutdown(func() {
		select {
		case <-stop:
		default:
			close(stop)
		}
	})
	go func() {
		ticker := time.NewTicker(90 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = PolishIotOverviewDemoData(db)
			}
		}
	}()
}
