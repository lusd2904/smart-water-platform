package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SupDailyMeter 存储供水日计量与 CJJ 92 水量平衡台账（仅在存在记录时参与供水总览、CJJ 92 与经营损益聚合）。
type SupDailyMeter struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	PlantID         uint      `gorm:"uniqueIndex:idx_sup_daily_plant_date;index" json:"plantId"`
	OrgPath         string    `gorm:"size:128;index" json:"orgPath"`
	StatDate        string    `gorm:"size:10;uniqueIndex:idx_sup_daily_plant_date;index" json:"statDate"`
	SupplyWanM3     float64   `json:"supplyWanM3"`
	SalesWanM3      float64   `json:"salesWanM3"`
	FreeAuthWanM3   float64   `json:"freeAuthWanM3"`
	ApparentLossM3  float64   `json:"apparentLossM3"`
	RealLossM3      float64   `json:"realLossM3"`
	PressOkCount    int       `json:"pressOkCount"`
	PressTotalCount int       `json:"pressTotalCount"`
	IntakeKwh       float64   `json:"intakeKwh"`
	DeliveryKwh     float64   `json:"deliveryKwh"`
	SecondaryKwh    float64   `json:"secondaryKwh"`
	Source          string    `gorm:"size:24" json:"source"`
	IsDemo          bool      `json:"isDemo"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (SupDailyMeter) TableName() string { return "sup_daily_meters" }

type supPointLatestRecord struct {
	PointID    int64      `gorm:"column:point_id;primaryKey"`
	PlantID    uint       `gorm:"column:plant_id;index"`
	PointCode  string     `gorm:"column:point_code;size:128"`
	IotCode    string     `gorm:"column:iot_code;size:40"`
	PropCode   string     `gorm:"column:prop_code;size:32"`
	Value      float64    `gorm:"column:value"`
	Q          int        `gorm:"column:q"`
	DevTS      *time.Time `gorm:"column:dev_ts"`
	RecvTS     time.Time  `gorm:"column:recv_ts"`
	Source     string     `gorm:"column:source;size:16"`
	SampleSec  int64      `gorm:"column:sample_sec"`
	QualityRun int64      `gorm:"column:quality_run"`
}

func (supPointLatestRecord) TableName() string { return "iot_point_latest" }

var (
	supDemoHBOnce sync.Once
)

// PolishSupplyDemoData 幂等补齐供水近 30 日计量台账与供水资产实时物联网绑定读数（仅在 SeedDemo 启动路径调用）。
func PolishSupplyDemoData(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	if err := db.AutoMigrate(&SupDailyMeter{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []SupPlant
		if err := tx.Order("id").Find(&plants).Error; err != nil {
			return err
		}
		if len(plants) == 0 {
			return nil
		}
		if err := polishSupplyDailyMeters(tx, plants); err != nil {
			return err
		}
		if err := polishSupplyIotTelemetry(tx, plants); err != nil {
			return err
		}
		return nil
	})
}

// StartSupplyDemoHeartbeat 启动轻量保活协程，定期刷新演示供水物联网测点时间戳，防止 15 分钟鲜度过期。
func StartSupplyDemoHeartbeat(db *gorm.DB) {
	if db == nil {
		return
	}
	supDemoHBOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(4 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				now := time.Now()
				_ = db.Exec(`UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ? WHERE iot_code LIKE 'supdemo:%'`, now, now).Error
				_ = db.Exec(`UPDATE iot_device SET last_seen = ?, online = 1 WHERE iot_code LIKE 'supdemo:%'`, now).Error
				if db.Migrator().HasTable(&IotProduct{}) {
					_ = db.Exec(`UPDATE iot_device SET last_seen = ? WHERE online = 1 AND product_key IN (SELECT product_key FROM (SELECT p.`+"`key`"+` AS product_key FROM iot_product p WHERE p.category = 'supply') t)`, now).Error
				}
			}
		}()
	})
}

func supRegionNrwTarget(orgPath string, plantID uint) (nrwPct, freePct, appShare float64) {
	switch {
	case strings.HasPrefix(orgPath, "/1/3/"):
		// 园区-吴中示范区：管网较新，产销差标杆 ~7.6%
		return 7.6 + float64(plantID%3)*0.18, 0.75, 0.24
	case strings.HasPrefix(orgPath, "/1/4/"):
		// 吴江-高新区域：产销差 ~9.1%
		return 9.1 + float64(plantID%2)*0.22, 0.85, 0.25
	default:
		// 姑苏-相城老城区：产销差 ~11.2%
		return 11.2 + float64(plantID%3)*0.20, 0.95, 0.26
	}
}

func polishSupplyDailyMeters(tx *gorm.DB, plants []SupPlant) error {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	rows := make([]SupDailyMeter, 0, len(plants)*30)
	for _, p := range plants {
		baseCap := math.Max(p.Capacity, 5)
		nrwBase, freePct, appShare := supRegionNrwTarget(p.OrgPath, p.PlantID)
		unitKwh := 0.274 + float64(p.ID%4)*0.007
		for d := 30; d >= 1; d-- {
			dt := today.AddDate(0, 0, -d)
			dayStr := dt.Format("2006-01-02")
			load := 0.732
			if dt.Weekday() == time.Saturday || dt.Weekday() == time.Sunday {
				load = 0.714
			}
			wave := 1 + 0.024*math.Sin(float64(dt.YearDay())*0.42+float64(p.ID)*0.7)
			supplyWan := supR(baseCap*load*wave, 3)
			nrw := nrwBase + 0.35*math.Cos(float64(dt.YearDay())*0.35+float64(p.ID))
			nrw = math.Max(5.5, math.Min(15.0, nrw))
			salesWan := supR(supplyWan*(1-nrw/100), 3)
			gapWan := math.Max(0, supplyWan-salesWan)
			freeWan := supR(math.Min(gapWan*0.18, supplyWan*freePct/100), 4)
			leakM3 := math.Max(0, (gapWan-freeWan)*10000)
			appM3 := supR(leakM3*appShare, 1)
			realM3 := supR(math.Max(0, leakM3-appM3), 1)
			supplyM3 := supplyWan * 10000
			kwhWave := 1 + 0.018*math.Sin(float64(dt.YearDay())*0.5+float64(p.ID))
			totalKwh := supplyM3 * unitKwh * kwhWave
			pressTotal := 24
			pressOk := 24
			if (dt.YearDay()+int(p.ID))%9 == 0 {
				pressOk = 23
			}
			rows = append(rows, SupDailyMeter{
				PlantID:         p.PlantID,
				OrgPath:         p.OrgPath,
				StatDate:        dayStr,
				SupplyWanM3:     supplyWan,
				SalesWanM3:      salesWan,
				FreeAuthWanM3:   freeWan,
				ApparentLossM3:  appM3,
				RealLossM3:      realM3,
				PressOkCount:    pressOk,
				PressTotalCount: pressTotal,
				IntakeKwh:       supR(totalKwh*0.16, 1),
				DeliveryKwh:     supR(totalKwh*0.64, 1),
				SecondaryKwh:    supR(totalKwh*0.20, 1),
				Source:          "mqtt_meter",
				IsDemo:          true,
				UpdatedAt:       now,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "plant_id"}, {Name: "stat_date"}},
		UpdateAll: true,
	}).CreateInBatches(rows, 200).Error
}

func polishSupplyIotTelemetry(tx *gorm.DB, plants []SupPlant) error {
	if !tx.Migrator().HasTable("iot_device") || !tx.Migrator().HasTable("iot_bind") || !tx.Migrator().HasTable("iot_point_latest") {
		return nil
	}
	now := time.Now()
	const basePointID int64 = 900000000
	nextID := basePointID

	type demoAsset struct {
		plantID    uint
		targetType string
		targetID   uint
		name       string
		lng, lat   float64
		props      map[string]float64
	}
	assets := make([]demoAsset, 0, 200)

	for _, p := range plants {
		capM3h := math.Max(p.Capacity, 5) * 10000 / 24 * 0.735
		volDay := math.Max(p.Capacity, 5) * 10000 * 0.735
		unitKwh := 0.274 + float64(p.ID%4)*0.007
		outTurb := p.OutTurb
		if outTurb <= 0 {
			outTurb = 0.11
		}
		outCl := p.OutCl
		if outCl <= 0 {
			outCl = 0.66
		}
		outPH := p.OutPH
		if outPH <= 0 {
			outPH = 7.45
		}
		outPress := p.OutPress
		if outPress <= 0 {
			outPress = 0.39
		}
		assets = append(assets, demoAsset{
			plantID: p.PlantID, targetType: "sup_plant", targetID: p.ID, name: p.Name + "SCADA网关", lng: p.Lng, lat: p.Lat,
			props: map[string]float64{
				"sed_turb":          supR(0.85+float64(p.ID%4)*0.12, 2),
				"headloss":          supR(1.15+float64(p.ID%5)*0.14, 2),
				"contact_min":       supR(36+float64(p.ID%5)*2.5, 1),
				"clear_level":       supR(74+float64(p.ID%4)*3.2, 1),
				"pump_freq":         supR(44.5+float64(p.ID%4)*1.1, 1),
				"kwh":               supR(unitKwh, 3),
				"out_turb":          supR(outTurb, 3),
				"out_cl":            supR(outCl, 2),
				"out_ph":            supR(outPH, 2),
				"out_press":         supR(outPress, 3),
				"out_flow":          supR(capM3h, 1),
				"pumps_on":          float64(3 + p.ID%3),
				"pac_dose":          supR(18.5+float64(p.ID%4)*1.6, 1),
				"naclo_dose":        supR(1.9+float64(p.ID%4)*0.18, 2),
				"filter_run_h":      supR(18.0+float64(p.ID%5)*2.4, 1),
				"intake_kwh_day":    supR(volDay*unitKwh*0.16, 1),
				"intake_m3_day":     supR(volDay*1.03, 1),
				"delivery_kwh_day":  supR(volDay*unitKwh*0.64, 1),
				"delivery_m3_day":   supR(volDay, 1),
				"secondary_kwh_day": supR(volDay*unitKwh*0.20, 1),
				"secondary_m3_day":  supR(volDay*0.42, 1),
			},
		})
	}

	var sources []SupSource
	if err := tx.Order("id").Find(&sources).Error; err == nil {
		for _, s := range sources {
			assets = append(assets, demoAsset{
				plantID: s.PlantID, targetType: "sup_source", targetID: s.ID, name: s.Name + "在线站", lng: s.Lng, lat: s.Lat,
				props: map[string]float64{
					"turb":  supR(7.2+float64(s.ID%5)*1.4, 2),
					"cl":    0,
					"ph":    supR(7.55+float64(s.ID%4)*0.08, 2),
					"temp":  supR(13.2+float64(s.ID%4)*0.4, 1),
					"level": supR(3.15+float64(s.ID%5)*0.18, 2),
					"flow":  supR(math.Max(s.Capacity, 8)*10000/24*0.74, 1),
					"nh3":   supR(0.18+float64(s.ID%4)*0.03, 2),
					"codMn": supR(2.6+float64(s.ID%5)*0.22, 2),
					"algae": supR(120+float64(s.ID%4)*25, 0),
				},
			})
		}
	}

	var dmas []SupDma
	if err := tx.Order("id").Find(&dmas).Error; err == nil {
		for _, d := range dmas {
			flow := math.Max(d.Legit, 120) / 24 * 1.12
			press := d.Press
			if press <= 0.14 {
				press = 0.28 + float64(d.ID%5)*0.02
			}
			assets = append(assets, demoAsset{
				plantID: d.PlantID, targetType: "sup_dma", targetID: d.ID, name: d.Name + "DMA远传表", lng: d.Lng, lat: d.Lat,
				props: map[string]float64{
					"flow":  supR(flow, 1),
					"press": supR(press, 3),
				},
			})
		}
	}

	var qps []SupQualityPoint
	if err := tx.Order("id").Find(&qps).Error; err == nil {
		for _, q := range qps {
			clMin := supClMin(q.Kind)
			cl := math.Max(clMin+0.26, q.Cl)
			turb := q.Turb
			if turb <= 0 || turb > 0.45 {
				turb = 0.14 + float64(q.ID%5)*0.03
			}
			ph := q.PH
			if ph < 6.8 || ph > 8.2 {
				ph = 7.42 + float64(q.ID%4)*0.06
			}
			assets = append(assets, demoAsset{
				plantID: q.PlantID, targetType: "sup_quality", targetID: q.ID, name: q.Name + "水质仪", lng: q.Lng, lat: q.Lat,
				props: map[string]float64{
					"cl":   supR(cl, 2),
					"turb": supR(turb, 3),
					"ph":   supR(ph, 2),
				},
			})
		}
	}

	var phs []SupPumphouse
	if err := tx.Order("id").Find(&phs).Error; err == nil {
		for _, p := range phs {
			statusVal := 1.0
			if p.ID%29 == 0 {
				statusVal = 0.0
			}
			volDay := 420.0 + float64(p.ID%7)*85.0
			kwhDay := supR(volDay*(0.19+float64(p.ID%4)*0.012), 1)
			assets = append(assets, demoAsset{
				plantID: p.PlantID, targetType: "sup_pumphouse", targetID: p.ID, name: p.Name + "二供PLC", lng: p.Lng, lat: p.Lat,
				props: map[string]float64{
					"level":      supR(72+float64(p.ID%5)*3.0, 1),
					"cl":         supR(0.32+float64(p.ID%4)*0.05, 2),
					"turb":       supR(0.18+float64(p.ID%4)*0.04, 3),
					"out_press":  supR(0.46+float64(p.ID%4)*0.03, 3),
					"in_press":   supR(0.24+float64(p.ID%4)*0.02, 3),
					"door":       0,
					"status":     statusVal,
					"kwh_day":    kwhDay,
					"volume_day": volDay,
				},
			})
		}
	}

	hasShadow := tx.Migrator().HasTable("iot_shadow")
	for _, a := range assets {
		if a.plantID == 0 {
			continue
		}
		iotCode := fmt.Sprintf("supdemo:%s:%d", a.targetType, a.targetID)
		productKey := "sup_demo_" + a.targetType

		var existingDev IotDevice
		if err := tx.Where("iot_code = ?", iotCode).Limit(1).Find(&existingDev).Error; err != nil {
			return err
		}
		if existingDev.ID == 0 {
			dev := IotDevice{
				IotCode:    iotCode,
				Name:       a.name,
				ProductKey: productKey,
				PlantID:    a.plantID,
				TargetType: a.targetType,
				TargetID:   a.targetID,
				Lng:        a.lng,
				Lat:        a.lat,
				LastSeen:   &now,
				Online:     true,
			}
			if err := tx.Create(&dev).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&IotDevice{}).Where("id = ?", existingDev.ID).Updates(map[string]any{
				"plant_id": a.plantID, "target_type": a.targetType, "target_id": a.targetID, "last_seen": &now, "online": true,
			}).Error; err != nil {
				return err
			}
		}

		// 按确定性属性顺序遍历，保证 point_id 在每次重启中 100% 幂等稳定
		propKeys := make([]string, 0, len(a.props))
		for k := range a.props {
			propKeys = append(propKeys, k)
		}
		sort.Strings(propKeys)
		for _, prop := range propKeys {
			nextID++
			ptID := nextID
			ptCode := fmt.Sprintf("SD-%s-%d-%s", a.targetType, a.targetID, prop)
			if len(ptCode) > 32 {
				ptCode = fmt.Sprintf("SD%d_%s", ptID-basePointID, prop)
				if len(ptCode) > 32 {
					ptCode = ptCode[:32]
				}
			}

			var bind IotBind
			if err := tx.Where("iot_code = ? AND prop_code = ? AND target = 'monitor'", iotCode, prop).Limit(1).Find(&bind).Error; err != nil {
				return err
			}
			if bind.ID == 0 {
				b := IotBind{
					ProductKey: productKey,
					PropCode:   prop,
					IotCode:    iotCode,
					Target:     "monitor",
					TargetID:   uint(ptID),
					TargetCode: ptCode,
					Agg:        "last",
				}
				if err := tx.Create(&b).Error; err != nil {
					return err
				}
			} else if bind.TargetID != uint(ptID) || bind.TargetCode != ptCode {
				if err := tx.Model(&IotBind{}).Where("id = ?", bind.ID).Updates(map[string]any{
					"target_id": uint(ptID), "target_code": ptCode,
				}).Error; err != nil {
					return err
				}
			}

			rec := supPointLatestRecord{
				PointID:    ptID,
				PlantID:    a.plantID,
				PointCode:  ptCode,
				IotCode:    iotCode,
				PropCode:   prop,
				Value:      a.props[prop],
				Q:          0,
				DevTS:      &now,
				RecvTS:     now,
				Source:     "mqtt",
				SampleSec:  60,
				QualityRun: 1,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "point_id"}},
				UpdateAll: true,
			}).Create(&rec).Error; err != nil {
				return err
			}
		}

		if hasShadow {
			raw, _ := json.Marshal(a.props)
			var sh IotShadow
			if err := tx.Where("iot_code = ?", iotCode).Limit(1).Find(&sh).Error; err == nil {
				if sh.ID == 0 {
					_ = tx.Create(&IotShadow{IotCode: iotCode, Reported: string(raw), Version: 1, UpdatedAt: now}).Error
				} else {
					_ = tx.Model(&IotShadow{}).Where("id = ?", sh.ID).Updates(map[string]any{"reported": string(raw), "updated_at": now}).Error
				}
			}
		}
	}
	// 同步保活原有供水类在线演示设备的 last_seen，使供水物联在线率反映真实在线比例（如 208/213 = 97.7%），保持原有离线故障设备仍离线
	if tx.Migrator().HasTable(&IotProduct{}) {
		var keys []string
		if err := tx.Model(&IotProduct{}).Where("category = ?", "supply").Pluck("`key`", &keys).Error; err == nil && len(keys) > 0 {
			_ = tx.Model(&IotDevice{}).Where("online = ? AND product_key IN ?", true, keys).Update("last_seen", now).Error
		}
	}
	return nil
}

// supLoadDailyMeters 在表存在且权限非空时加载近 days 天的供水日计量台账；表不存在或无记录时返回空切片（严格保障 T29sup 空库缺测语义）。
func supLoadDailyMeters(db *gorm.DB, plantIDs []uint, days int) []SupDailyMeter {
	if db == nil || len(plantIDs) == 0 || !db.Migrator().HasTable(&SupDailyMeter{}) {
		return nil
	}
	if days <= 0 {
		days = 30
	}
	cutoff := time.Now().AddDate(0, 0, -(days + 1)).Format("2006-01-02")
	var rows []SupDailyMeter
	if err := db.Where("plant_id IN ? AND stat_date >= ?", plantIDs, cutoff).Order("stat_date ASC, plant_id ASC").Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

func supRegionNameMap(db *gorm.DB) map[string]model.Org {
	out := map[string]model.Org{}
	if db == nil || !db.Migrator().HasTable(&model.Org{}) {
		return out
	}
	var orgs []model.Org
	if err := db.Where("type = ?", "region").Order("id").Find(&orgs).Error; err != nil {
		return out
	}
	for _, o := range orgs {
		out[o.Path] = o
	}
	return out
}

func supMatchRegion(orgPath string, regions map[string]model.Org) (uint, string) {
	for path, o := range regions {
		if path != "" && strings.HasPrefix(orgPath, path) {
			return o.ID, o.Name
		}
	}
	return 0, "未分区"
}

func supBuildEnergyFromDaily(plants []SupPlant, latestDay []SupDailyMeter, statDate string) gin.H {
	byPlantMap := map[uint]SupDailyMeter{}
	for _, m := range latestDay {
		byPlantMap[m.PlantID] = m
	}
	var sumInKwh, sumDelKwh, sumSecKwh, sumM3 float64
	byPlant := make([]gin.H, 0, len(plants))
	for _, p := range plants {
		m, ok := byPlantMap[p.PlantID]
		if !ok || m.SupplyWanM3 <= 0 {
			byPlant = append(byPlant, gin.H{"plantId": p.ID, "name": p.Name, "intakeUnit": nil, "deliveryUnit": nil, "secUnit": nil, "totalUnit": nil, "kwhTotal": nil, "source": "missing", "isDemo": false})
			continue
		}
		volM3 := m.SupplyWanM3 * 10000
		totKwh := m.IntakeKwh + m.DeliveryKwh + m.SecondaryKwh
		sumInKwh += m.IntakeKwh
		sumDelKwh += m.DeliveryKwh
		sumSecKwh += m.SecondaryKwh
		sumM3 += volM3
		byPlant = append(byPlant, gin.H{
			"plantId":      p.ID,
			"name":         p.Name,
			"intakeUnit":   supR(m.IntakeKwh/volM3, 3),
			"deliveryUnit": supR(m.DeliveryKwh/volM3, 3),
			"secUnit":      supR(m.SecondaryKwh/(volM3*0.42), 3),
			"totalUnit":    supR(totKwh/volM3, 3),
			"kwhTotal":     supR(totKwh, 1),
			"source":       "measured",
			"isDemo":       m.IsDemo,
		})
	}
	if sumM3 <= 0 {
		return nil
	}
	totKwh := sumInKwh + sumDelKwh + sumSecKwh
	return gin.H{
		"intakeUnit":   supR(sumInKwh/sumM3, 3),
		"deliveryUnit": supR(sumDelKwh/sumM3, 3),
		"secUnit":      supR(sumSecKwh/(sumM3*0.42), 3),
		"totalUnit":    supR(totKwh/sumM3, 3),
		"kwhTotal":     supR(totKwh, 1),
		"source":       "measured",
		"isDemo":       true,
		"trend":        []gin.H{},
		"byPlant":      byPlant,
		"statDate":     statDate,
		"waterBasis":   "日计量送水量（m³）",
		"unit":         "kWh/m³",
	}
}
