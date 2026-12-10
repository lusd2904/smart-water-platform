// 只读数据库加载器：优先从 iot_device / iot_property 读取点表，表空或未建时优雅降级到内置物模型目录
package main

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// OpenReadOnlyDB 按配置打开数据库连接，不执行任何建表或 AutoMigrate
func OpenReadOnlyDB(driver, dsn string) (*gorm.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, nil
	}
	var dialector gorm.Dialector
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite":
		dialector = sqlite.Open(dsn)
	case "mysql":
		dialector = mysql.Open(dsn)
	default:
		return nil, fmt.Errorf("不支持的数据库驱动: %s", driver)
	}
	return gorm.Open(dialector, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
}

type plantRow struct {
	ID       uint    `gorm:"column:id"`
	Code     string  `gorm:"column:code"`
	Name     string  `gorm:"column:name"`
	Process  string  `gorm:"column:process"`
	Capacity float64 `gorm:"column:capacity"`
}

type productRow struct {
	Key      string `gorm:"column:key"`
	Name     string `gorm:"column:name"`
	Protocol string `gorm:"column:protocol"`
	Category string `gorm:"column:category"`
}

type propertyRow struct {
	ProductKey string  `gorm:"column:product_key"`
	Code       string  `gorm:"column:code"`
	Name       string  `gorm:"column:name"`
	Unit       string  `gorm:"column:unit"`
	RangeLo    float64 `gorm:"column:range_lo"`
	RangeHi    float64 `gorm:"column:range_hi"`
	SampleSec  int     `gorm:"column:sample_sec"`
	Kind       string  `gorm:"column:kind"`
}

type deviceRow struct {
	IOTCode    string  `gorm:"column:iot_code"`
	ProductKey string  `gorm:"column:product_key"`
	PlantID    uint    `gorm:"column:plant_id"`
	TargetType string  `gorm:"column:target_type"`
	TargetID   uint    `gorm:"column:target_id"`
	Lng        float64 `gorm:"column:lng"`
	Lat        float64 `gorm:"column:lat"`
}

type adapterRow struct {
	Name      string `gorm:"column:name"`
	Protocol  string `gorm:"column:protocol"`
	SampleSec int    `gorm:"column:sample_sec"`
}

type outfallKindRow struct {
	ID   uint   `gorm:"column:id"`
	Kind string `gorm:"column:kind"`
}

// LoadSnapshot 优先从库内 iot_device 与 iot_property 装配点表，缺失或为空时按配置降级
func LoadSnapshot(db *gorm.DB, cfg Config, rng *rand.Rand) (Snapshot, error) {
	if rng == nil {
		rng = rand.New(rand.NewSource(cfg.Seed))
	}

	var plants []PlantInfo
	var plantByID map[uint]PlantInfo
	if db != nil {
		plants, plantByID = loadPlants(db)
	}
	if len(plants) == 0 {
		plants = DefaultPlants
		plantByID = make(map[uint]PlantInfo, len(plants))
		for _, pl := range plants {
			plantByID[pl.ID] = pl
		}
	}

	if db != nil && db.Migrator().HasTable("iot_device") && db.Migrator().HasTable("iot_property") {
		snap, ok, err := loadFromIOTTables(db, cfg, plantByID)
		if err != nil {
			return Snapshot{}, err
		}
		if ok {
			return snap, nil
		}
	}

	if !cfg.FallbackCatalog {
		return Snapshot{
			Source:         "db-empty",
			Products:       map[string]ProductSpec{},
			PropsByProduct: map[string][]PropertySpec{},
			Adapters:       DefaultAdapters(),
		}, nil
	}
	return BuildFallbackSnapshot(plants, cfg.DeviceScale, cfg.MaxDevices, rng), nil
}

func loadPlants(db *gorm.DB) ([]PlantInfo, map[uint]PlantInfo) {
	if !db.Migrator().HasTable("plants") {
		return nil, nil
	}
	var rows []plantRow
	var err error
	if db.Migrator().HasTable("orgs") {
		err = db.Raw(`
			SELECT p.id, COALESCE(o.code, '') AS code, p.name, p.process, p.capacity
			FROM plants p
			LEFT JOIN orgs o ON o.id = p.org_id
			ORDER BY p.id
		`).Scan(&rows).Error
	} else {
		err = db.Raw(`SELECT id, '' AS code, name, process, capacity FROM plants ORDER BY id`).Scan(&rows).Error
	}
	if err != nil || len(rows) == 0 {
		return nil, nil
	}

	out := make([]PlantInfo, 0, len(rows))
	byID := make(map[uint]PlantInfo, len(rows))
	for _, r := range rows {
		code := strings.TrimSpace(r.Code)
		if code == "" {
			code = fmt.Sprintf("P-%d", r.ID)
		}
		pl := PlantInfo{
			ID:       r.ID,
			Code:     code,
			Name:     r.Name,
			Process:  r.Process,
			Capacity: r.Capacity,
		}
		out = append(out, pl)
		byID[pl.ID] = pl
	}
	return out, byID
}

func loadFromIOTTables(db *gorm.DB, cfg Config, plantByID map[uint]PlantInfo) (Snapshot, bool, error) {
	var propRows []propertyRow
	if err := db.Raw(`
		SELECT product_key, code, name, unit, range_lo, range_hi, sample_sec, kind
		FROM iot_property
		ORDER BY id
	`).Scan(&propRows).Error; err != nil {
		return Snapshot{}, false, err
	}
	var devRows []deviceRow
	if err := db.Raw(`
		SELECT iot_code, product_key, plant_id, target_type, target_id, lng, lat
		FROM iot_device
		ORDER BY id
	`).Scan(&devRows).Error; err != nil {
		return Snapshot{}, false, err
	}
	if len(propRows) == 0 || len(devRows) == 0 {
		return Snapshot{}, false, nil
	}

	products := make(map[string]ProductSpec)
	// 先预置默认产品元信息，再用数据库 iot_product 覆盖
	for _, spec := range DefaultCatalog() {
		products[spec.Key] = ProductSpec{
			Key:            spec.Key,
			Name:           spec.Name,
			Protocol:       spec.Protocol,
			Category:       spec.Category,
			BatteryPowered: spec.BatteryPowered,
		}
	}
	if db.Migrator().HasTable("iot_product") {
		var prodRows []productRow
		if err := db.Raw("SELECT `key`, name, protocol, category FROM iot_product").Scan(&prodRows).Error; err == nil {
			for _, pr := range prodRows {
				key := strings.TrimSpace(pr.Key)
				if key == "" {
					continue
				}
				spec := products[key]
				spec.Key = key
				if strings.TrimSpace(pr.Name) != "" {
					spec.Name = pr.Name
				}
				if strings.TrimSpace(pr.Protocol) != "" {
					spec.Protocol = pr.Protocol
				}
				if strings.TrimSpace(pr.Category) != "" {
					spec.Category = pr.Category
				}
				spec.BatteryPowered = spec.BatteryPowered || IsBatteryProduct(key)
				products[key] = spec
			}
		}
	}

	// 建立默认属性进程约束映射（例如 wwtp_unit 专用属性），DB 属性可继承按工艺过滤
	processRules := make(map[string][]string)
	for _, spec := range DefaultCatalog() {
		for _, prop := range spec.Properties {
			if len(prop.Processes) > 0 {
				processRules[spec.Key+"."+prop.Code] = prop.Processes
			}
		}
	}

	propsByProd := make(map[string][]PropertySpec)
	for _, pr := range propRows {
		pk := strings.TrimSpace(pr.ProductKey)
		code := strings.TrimSpace(pr.Code)
		if pk == "" || code == "" {
			continue
		}
		sec := pr.SampleSec
		if sec <= 0 {
			sec = 60
		}
		hi := pr.RangeHi
		if hi <= pr.RangeLo {
			hi = pr.RangeLo + 100
		}
		propsByProd[pk] = append(propsByProd[pk], PropertySpec{
			ProductKey: pk,
			Code:       code,
			Name:       pr.Name,
			Unit:       pr.Unit,
			RangeLo:    pr.RangeLo,
			RangeHi:    hi,
			SampleSec:  sec,
			Kind:       pr.Kind,
			Processes:  processRules[pk+"."+code],
		})
	}

	// 电池终端统一合入 device_selfcheck 属性组（X15）
	if selfCheck := propsByProd["device_selfcheck"]; len(selfCheck) > 0 {
		for pk, list := range propsByProd {
			if pk == "device_selfcheck" {
				continue
			}
			if spec, ok := products[pk]; (ok && spec.BatteryPowered) || IsBatteryProduct(pk) {
				propsByProd[pk] = MergeBatterySelfCheck(list, selfCheck)
			}
		}
	}

	// 可选加载排口类型，确保雨水口晴天流量为 0
	outfallKinds := make(map[uint]string)
	if db.Migrator().HasTable("outfalls") {
		var oRows []outfallKindRow
		if err := db.Raw(`SELECT id, kind FROM outfalls`).Scan(&oRows).Error; err == nil {
			for _, o := range oRows {
				outfallKinds[o.ID] = strings.ToLower(strings.TrimSpace(o.Kind))
			}
		}
	}

	devices := make([]SimDevice, 0, len(devRows))
	for _, dr := range devRows {
		pk := strings.TrimSpace(dr.ProductKey)
		code := strings.TrimSpace(dr.IOTCode)
		if pk == "" || code == "" || len(propsByProd[pk]) == 0 {
			continue
		}
		pl := plantByID[dr.PlantID]
		plantCode := pl.Code
		if plantCode == "" {
			if dr.PlantID == 0 {
				plantCode = "GROUP"
			} else {
				plantCode = fmt.Sprintf("P-%d", dr.PlantID)
			}
		}
		battery := IsBatteryProduct(pk)
		if spec, ok := products[pk]; ok && spec.BatteryPowered {
			battery = true
		}

		var meta map[string]string
		tt := strings.ToLower(strings.TrimSpace(dr.TargetType))
		if pk == "outfall_monitor" {
			kind := outfallKinds[dr.TargetID]
			if tt == "outfall_rain" || kind == "rain" {
				meta = map[string]string{"outfall_kind": "rain"}
			} else if tt == "outfall_dry_mix" {
				meta = map[string]string{"outfall_kind": "dry_mix"}
			} else if kind != "" {
				meta = map[string]string{"outfall_kind": kind}
			}
		}

		devices = append(devices, SimDevice{
			IOTCode:        code,
			ProductKey:     pk,
			PlantID:        dr.PlantID,
			PlantCode:      plantCode,
			PlantProcess:   pl.Process,
			PlantCapacity:  pl.Capacity,
			TargetType:     dr.TargetType,
			TargetID:       dr.TargetID,
			Lng:            dr.Lng,
			Lat:            dr.Lat,
			BatteryPowered: battery,
			Meta:           meta,
		})
	}
	if len(devices) == 0 {
		return Snapshot{}, false, nil
	}

	devices = ApplyDeviceScale(devices, cfg.DeviceScale, cfg.MaxDevices)

	adapters := loadAdapters(db)
	return Snapshot{
		Source:         "db",
		Products:       products,
		PropsByProduct: propsByProd,
		Devices:        devices,
		Adapters:       adapters,
	}, true, nil
}

func loadAdapters(db *gorm.DB) []AdapterSpec {
	if db == nil || !db.Migrator().HasTable("iot_adapter") {
		return DefaultAdapters()
	}
	var rows []adapterRow
	if err := db.Raw(`SELECT name, protocol, sample_sec FROM iot_adapter ORDER BY id`).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return DefaultAdapters()
	}
	seen := make(map[string]struct{}, len(rows))
	out := make([]AdapterSpec, 0, len(rows))
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		sec := r.SampleSec
		if sec <= 0 {
			sec = 60
		}
		out = append(out, AdapterSpec{Name: name, Protocol: r.Protocol, SampleSec: sec})
	}
	if len(out) == 0 {
		return DefaultAdapters()
	}
	return out
}
