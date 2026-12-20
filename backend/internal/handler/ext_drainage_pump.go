package handler

// ext_drainage_pump.go 排水泵站组态、调蓄池、截流溢流与环境安防接口（T25 第 2b 批）：
// 覆盖 B01(单站组态)、B02(调蓄池库容曲线与冲洗放空)、B03(截流与溢流记录)、
// B04(扬程单耗 kWh/(m³·m))、B05(雨前预降联动预报)、B06(峰谷电量与错峰建议)、
// X40(泵站温湿度/烟感/水淹/风机/门禁/视频)。

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drPumpExtMigrate(h)
		g := a.Group("/drainage/pumps")
		g.GET("/:id/scada", h.drPumpScada)
		g.GET("/overview-ext", h.drPumpOverviewExt)
	})
}

// ---------- 新表定义（X40 泵站环境安防、B03 截流溢流）----------

// DrPumpEnv 泵站与调蓄池环境量、闸门、调蓄工况及视频通道（B01/B02/X40）
type DrPumpEnv struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	PlantID      uint      `gorm:"index" json:"plantId"`
	StationID    uint      `gorm:"uniqueIndex" json:"stationId"`
	GateInPct    float64   `json:"gateInPct"`
	GateOutPct   float64   `json:"gateOutPct"`
	InstFlow     float64   `json:"instFlow"`                    // m³/h
	StorageState string    `gorm:"size:16" json:"storageState"` // standby|filling|flushing|emptying|full
	InFlow       float64   `json:"inFlow"`
	OutFlow      float64   `json:"outFlow"`
	TempC        float64   `json:"tempC"`
	Humidity     float64   `json:"humidity"`
	SmokeAlarm   bool      `json:"smokeAlarm"`
	FloodAlarm   bool      `json:"floodAlarm"`
	FanOn        bool      `json:"fanOn"`
	DoorStatus   string    `gorm:"size:16" json:"doorStatus"` // closed|open|alarm
	CameraCode   string    `gorm:"size:32" json:"cameraCode"`
	CameraName   string    `gorm:"size:96" json:"cameraName"`
	CameraOnline bool      `json:"cameraOnline"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (DrPumpEnv) TableName() string { return "dr_pump_env" }

// DrOverflowEvent 合流制截流井溢流记录（B03）
type DrOverflowEvent struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	ZoneID      uint       `gorm:"index" json:"zoneId"`
	OutfallID   uint       `gorm:"index" json:"outfallId"`
	Code        string     `gorm:"size:32;uniqueIndex" json:"code"`
	WellName    string     `gorm:"size:64" json:"wellName"`
	River       string     `gorm:"size:32" json:"river"`
	GateOpenPct float64    `json:"gateOpenPct"`
	PeakLevel   float64    `json:"peakLevel"`
	StartAt     time.Time  `json:"startAt"`
	EndAt       *time.Time `json:"endAt"`
	DurationMin int        `json:"durationMin"`
	VolumeM3    float64    `json:"volumeM3"`
	RainMm      float64    `json:"rainMm"`
	Reason      string     `gorm:"size:128" json:"reason"`
	Active      bool       `json:"active"`
	Source      string     `gorm:"size:16;index" json:"source"`
	IsDemo      bool       `json:"isDemo"`
	Valid       bool       `json:"valid"`
	VolumeKnown bool       `json:"volumeKnown"`
	AsOf        *time.Time `json:"asOf"`
	FlowPointID uint       `json:"-"`
	LastFlow    *float64   `json:"-"`
	LastFlowAt  *time.Time `json:"-"`
	HasGap      bool       `json:"-"`
}

func (DrOverflowEvent) TableName() string { return "dr_overflow_events" }

func drPumpOverflowDemoItems(events []DrOverflowEvent) []gin.H {
	items := make([]gin.H, 0, len(events))
	for _, event := range events {
		source := event.Source
		if source == "" {
			source = "seed" // 旧版历史种子没有来源字段，绝不升级为实测。
		}
		valid := event.Valid && source == "measured" && !event.IsDemo
		var volume any
		if valid && event.VolumeKnown {
			volume = drRound2(event.VolumeM3)
		}
		grade := ""
		if valid && event.Active {
			grade = "overflow"
		}
		items = append(items, gin.H{
			"id": event.ID, "plantId": event.PlantID, "zoneId": event.ZoneID, "outfallId": event.OutfallID,
			"code": event.Code, "wellName": event.WellName, "river": event.River, "gateOpenPct": event.GateOpenPct,
			"peakLevel": event.PeakLevel, "startAt": event.StartAt, "endAt": event.EndAt, "durationMin": event.DurationMin,
			"volumeM3": volume, "rainMm": nil, "reason": event.Reason, "active": event.Active,
			"source": source, "isDemo": event.IsDemo || source == "seed", "asOf": event.AsOf, "valid": valid,
			"alarmGrade": grade, "volumeKnown": valid && event.VolumeKnown,
			"quality": gin.H{"status": source, "note": "按连续实测过程计次；流量缺测或观测断档时体积为空"},
		})
	}
	return items
}

// ---------- 迁移与幂等种子 ----------

func drPumpExtMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrPumpEnv{}, &DrOverflowEvent{}, &t29dr4PumpMeter{}); err != nil {
		log.Printf("[drainage-pump] automigrate: %v", err)
		return
	}
	if h.DemoSeedEnabled() {
		drSeedPumpEnvIfEmpty(h)
	}
}

// 仅在接口读取时消费新的实测快照；不启动轮询器，不修改物联网最新值表。
var t29dr4ObservationMu sync.Mutex

type t29dr4Latest struct {
	PointID   uint
	PlantID   uint
	PointCode string
	Value     *float64
	Q         int
	DevTS     *time.Time
	RecvTS    time.Time
	Source    string
}

type t29dr4Point struct {
	Point  model.MonitorPoint
	At     time.Time
	Value  float64
	MaxGap time.Duration
}

type t29dr4Target struct {
	PlantID uint
	Kind    string
	ID      uint
}

type t29dr4Points map[t29dr4Target]map[string]t29dr4Point

func t29dr4Role(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "overflow_flow":
		return "overflow_flow"
	case "intercept_flow", "interception_flow":
		return "intercept_flow"
	case "level", "forebay_level":
		return "level"
	case "gate_open":
		return "gate_open"
	case "energy_total", "total_kwh", "kwh_total":
		return "energy_total"
	case "volume_total", "total_volume", "flow_total":
		return "volume_total"
	case "out_flow", "flow":
		return "flow"
	case "head", "head_m", "water_diff":
		return "head"
	}
	return ""
}

func t29dr4Unit(role, unit string) (float64, bool) {
	unit = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(unit)), "³", "3")
	switch role {
	case "overflow_flow", "intercept_flow", "flow":
		switch unit {
		case "m3/h":
			return 1, true
		case "m3/s":
			return 3600, true
		case "l/s":
			return 3.6, true
		}
	case "level", "head":
		return 1, unit == "m"
	case "energy_total":
		return 1, unit == "kwh"
	case "volume_total":
		return 1, unit == "m3"
	case "gate_open":
		return 1, unit == "%"
	}
	return 0, false
}

func (h *H) t29dr4ReadPoints(ids []uint, now time.Time) t29dr4Points {
	out := t29dr4Points{}
	if len(ids) == 0 {
		return out
	}
	// 缺表和查询失败均降为缺测；只读原生 SQL，禁止回退演示 monitor_readings。
	db := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	var rows []t29dr4Latest
	if db.Raw(`SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source FROM iot_point_latest WHERE plant_id IN ? AND source = 'mqtt' AND q = 0`, ids).Scan(&rows).Error != nil {
		return out
	}
	var points []model.MonitorPoint
	if db.Where("plant_id IN ? AND target IN ?", ids, []string{"outfall", "cso", "pump"}).Find(&points).Error != nil {
		return out
	}
	type t29dr4Binding struct {
		PointID   uint
		PropCode  string
		SampleSec int
	}
	var binds []t29dr4Binding
	// 点位、绑定和设备均须属于同一厂、同一对象，避免借绑定串厂。
	db.Raw(`SELECT b.target_id AS point_id, b.prop_code, p.sample_sec
		FROM iot_bind b JOIN monitor_points m ON m.id=b.target_id
		JOIN iot_device d ON d.iot_code=b.iot_code AND d.product_key=b.product_key AND d.plant_id=m.plant_id AND d.target_id=m.target_id
		LEFT JOIN iot_property p ON p.product_key=d.product_key AND p.code=b.prop_code
		WHERE b.target='monitor' AND b.target_code=m.code AND m.plant_id IN ?
		AND (d.target_type=m.target OR (d.target_type='cso' AND m.target='outfall'))`, ids).Scan(&binds)
	meta := map[uint]t29dr4Binding{}
	for _, b := range binds {
		if old, ok := meta[b.PointID]; ok && (old.PropCode != b.PropCode || old.SampleSec != b.SampleSec) {
			b.PropCode = "ambiguous"
		}
		meta[b.PointID] = b
	}
	latest := map[uint]t29dr4Latest{}
	for _, row := range rows {
		latest[row.PointID] = row
	}
	ambiguous := map[t29dr4Target]map[string]bool{}
	for _, p := range points {
		r, ok := latest[p.ID]
		if !ok || r.PlantID != p.PlantID || r.PointCode != p.Code || r.Source != "mqtt" || r.Q != 0 || r.Value == nil {
			continue
		}
		role := t29dr4Role(p.Kind)
		if b, ok := meta[p.ID]; ok {
			role = t29dr4Role(b.PropCode)
		}
		if role == "" {
			continue
		}
		// 普通排口流量不是溢流，必须显式绑定 overflow_flow。
		factor, ok := t29dr4Unit(role, p.Unit)
		if !ok || math.IsNaN(*r.Value) || math.IsInf(*r.Value, 0) || *r.Value < 0 {
			continue
		}
		maxGap := 15 * time.Minute
		if sec := meta[p.ID].SampleSec; sec > 0 && time.Duration(sec)*3*time.Second > maxGap {
			maxGap = time.Duration(sec) * 3 * time.Second
		}
		at := r.RecvTS
		if r.DevTS != nil {
			at = *r.DevTS
		}
		if r.RecvTS.IsZero() || at.IsZero() || r.RecvTS.After(now) || at.After(now) || now.Sub(r.RecvTS) > maxGap || now.Sub(at) > maxGap {
			continue
		}
		kind := p.Target
		if kind == "cso" {
			kind = "outfall"
		}
		key := t29dr4Target{p.PlantID, kind, p.TargetID}
		if out[key] == nil {
			out[key] = map[string]t29dr4Point{}
			ambiguous[key] = map[string]bool{}
		}
		if _, exists := out[key][role]; exists || ambiguous[key][role] {
			delete(out[key], role)
			ambiguous[key][role] = true
			continue
		}
		value := *r.Value * factor
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		out[key][role] = t29dr4Point{Point: p, At: at, Value: value, MaxGap: maxGap}
	}
	return out
}

func t29dr4SameTime(a, b time.Time) bool { return a.Equal(b) }

func t29dr4AdvanceEvent(event *DrOverflowEvent, outfall model.Outfall, points map[string]t29dr4Point) bool {
	flow, hasFlow := points["overflow_flow"]
	level, hasLevel := points["level"]
	hasLevel = hasLevel && level.Point.Limit > 0
	if !hasFlow && !hasLevel {
		if event.ID > 0 && event.Active && !event.HasGap {
			event.HasGap = true
			event.Valid = false
			event.VolumeKnown = false
			return true
		}
		return false
	}
	at := flow.At
	if !hasFlow || (hasLevel && level.At.After(at)) {
		at = level.At
	}
	if hasFlow && !t29dr4SameTime(flow.At, at) {
		hasFlow = false
	}
	if hasLevel && !t29dr4SameTime(level.At, at) {
		hasLevel = false
	}
	active := (hasFlow && flow.Value > 0) || (hasLevel && level.Value > level.Point.Limit)
	if event.AsOf != nil && !at.After(*event.AsOf) {
		return false
	}
	if event.ID == 0 || !event.Active {
		if !active {
			return false
		}
		*event = DrOverflowEvent{PlantID: outfall.PlantID, ZoneID: outfall.ZoneID, OutfallID: outfall.ID,
			Code: fmt.Sprintf("DR4-%x-%x", outfall.ID, at.UnixMilli()), WellName: outfall.Code + " 截流井", River: outfall.River,
			StartAt: at, Active: true, Source: "measured", Reason: "实测溢流流量为正或液位超过配置堰顶"}
	} else if hasFlow && event.LastFlow != nil && event.LastFlowAt != nil && event.FlowPointID == flow.Point.ID && at.Sub(*event.LastFlowAt) <= flow.MaxGap {
		event.VolumeM3 += (*event.LastFlow + flow.Value) / 2 * at.Sub(*event.LastFlowAt).Hours()
		event.VolumeKnown = !event.HasGap
	} else {
		event.HasGap = true
		event.VolumeKnown = false
	}
	if !hasFlow || (active && flow.Value == 0) {
		event.HasGap = true
		event.VolumeKnown = false
	}
	if hasFlow {
		event.LastFlow = &flow.Value
		event.LastFlowAt = &at
		event.FlowPointID = flow.Point.ID
	} else {
		event.LastFlow = nil
		event.LastFlowAt = nil
	}
	if hasLevel {
		event.PeakLevel = math.Max(event.PeakLevel, level.Value)
	}
	if gate, ok := points["gate_open"]; ok && t29dr4SameTime(gate.At, at) {
		event.GateOpenPct = gate.Value
	}
	event.AsOf = &at
	event.DurationMin = int(at.Sub(event.StartAt).Minutes())
	event.Active = active
	if !active {
		event.EndAt = &at
	}
	event.Valid = event.VolumeKnown && !event.HasGap
	return true
}

func (h *H) t29dr4SyncOverflows(ids []uint, points t29dr4Points) error {
	if len(ids) == 0 {
		return nil
	}
	t29dr4ObservationMu.Lock()
	defer t29dr4ObservationMu.Unlock()
	var outfalls []model.Outfall
	if err := h.DB.Where("plant_id IN ? AND kind = ?", ids, "cso").Find(&outfalls).Error; err != nil {
		return err
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for _, outfall := range outfalls {
			var event DrOverflowEvent
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND outfall_id = ? AND source = ? AND is_demo = ?", outfall.PlantID, outfall.ID, "measured", false).Order("start_at desc").Limit(1).Find(&event).Error; err != nil {
				return err
			}
			oldID, oldAt := event.ID, event.AsOf
			if !t29dr4AdvanceEvent(&event, outfall, points[t29dr4Target{outfall.PlantID, "outfall", outfall.ID}]) {
				continue
			}
			if event.ID == 0 {
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event).Error; err != nil {
					return err
				}
			} else {
				q := tx.Model(&DrOverflowEvent{}).Where("id = ? AND plant_id = ?", oldID, outfall.PlantID)
				if oldAt != nil {
					q = q.Where("as_of = ?", *oldAt)
				} else {
					q = q.Where("as_of IS NULL")
				}
				if err := q.Select("*").Updates(&event).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// 累计电表/水表的上次快照及最后一个完整区间；重启后仍能去重。
type t29dr4PumpMeter struct {
	StationID     uint `gorm:"primaryKey;autoIncrement:false"`
	PlantID       uint `gorm:"index"`
	At            time.Time
	EnergyPointID uint
	VolumePointID uint
	HeadPointID   uint
	EnergyTotal   float64
	VolumeTotal   float64
	Head          float64
	FromAt        *time.Time
	IntervalKwh   *float64
	IntervalM3    *float64
	MeanHead      *float64
	BaselineValid bool
}

func (t29dr4PumpMeter) TableName() string { return "dr_pump_meter_windows" }

func t29dr4MissingEnergy() gin.H {
	out := gin.H{}
	for _, key := range []string{"headM", "waterDiffM", "etaPct", "unitKwhPerKm3", "headUnitKwh", "benchHeadUnit", "totalKwh", "totalVolM3", "totalCostYuan", "peakKwh", "flatKwh", "valleyKwh", "peakSharePct", "flatSharePct", "valleySharePct", "estSaveYuan"} {
		out[key] = nil
	}
	out["shiftWindow"], out["advice"], out["series"] = "", "电表、水量累计表及扬程须同期有效；无完整计量区间不参与排行", []gin.H{}
	out["source"], out["isDemo"], out["asOf"], out["valid"] = "missing", false, nil, false
	out["tariffSource"] = "missing"
	return out
}

func (h *H) t29dr4PumpEnergy(station model.PumpStation, points map[string]t29dr4Point) gin.H {
	out := t29dr4MissingEnergy()
	energy, hasEnergy := points["energy_total"]
	volume, hasVolume := points["volume_total"]
	head, hasHead := points["head"]
	t29dr4ObservationMu.Lock()
	defer t29dr4ObservationMu.Unlock()
	db := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	if !hasEnergy || !hasVolume || !hasHead || head.Value <= 0 || !t29dr4SameTime(energy.At, volume.At) || !t29dr4SameTime(energy.At, head.At) {
		// 读到质量问题后不能再跨过该快照累积电量或水量。
		db.Model(&t29dr4PumpMeter{}).Where("station_id = ? AND plant_id = ? AND baseline_valid = ?", station.ID, station.PlantID, true).Update("baseline_valid", false)
		return out
	}
	var meter t29dr4PumpMeter
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("station_id = ? AND plant_id = ?", station.ID, station.PlantID).Limit(1).Find(&meter).Error; err != nil {
			return err
		}
		if meter.StationID > 0 && !energy.At.After(meter.At) {
			if !energy.At.Equal(meter.At) || energy.Point.ID != meter.EnergyPointID || volume.Point.ID != meter.VolumePointID || head.Point.ID != meter.HeadPointID || energy.Value != meter.EnergyTotal || volume.Value != meter.VolumeTotal || head.Value != meter.Head || !meter.BaselineValid {
				meter.IntervalKwh = nil
			}
			return nil
		}
		previous := meter
		meter = t29dr4PumpMeter{StationID: station.ID, PlantID: station.PlantID, At: energy.At,
			EnergyPointID: energy.Point.ID, VolumePointID: volume.Point.ID, HeadPointID: head.Point.ID,
			EnergyTotal: energy.Value, VolumeTotal: volume.Value, Head: head.Value, BaselineValid: true}
		maxGap := min(energy.MaxGap, volume.MaxGap, head.MaxGap)
		if previous.StationID > 0 && previous.BaselineValid && previous.EnergyPointID == energy.Point.ID && previous.VolumePointID == volume.Point.ID && previous.HeadPointID == head.Point.ID && energy.At.Sub(previous.At) <= maxGap {
			kwh, m3 := energy.Value-previous.EnergyTotal, volume.Value-previous.VolumeTotal
			meanHead := (previous.Head + head.Value) / 2
			if kwh >= 0 && m3 > 0 && meanHead > 0 {
				meter.FromAt = &previous.At
				meter.IntervalKwh = &kwh
				meter.IntervalM3 = &m3
				meter.MeanHead = &meanHead
			}
		}
		// 回零、换表、断档只更新基线，不生成负电耗或虚构补量。
		if previous.StationID == 0 {
			return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&meter).Error
		}
		return tx.Model(&t29dr4PumpMeter{}).Where("station_id = ? AND plant_id = ? AND at = ?", station.ID, station.PlantID, previous.At).Select("*").Updates(&meter).Error
	})
	if err != nil || meter.IntervalKwh == nil || meter.IntervalM3 == nil || meter.MeanHead == nil {
		return out
	}
	out["headM"], out["waterDiffM"] = *meter.MeanHead, *meter.MeanHead
	out["totalKwh"], out["totalVolM3"] = drRound2(*meter.IntervalKwh), drRound2(*meter.IntervalM3)
	out["unitKwhPerKm3"] = drRound2(*meter.IntervalKwh / *meter.IntervalM3 * 1000)
	out["headUnitKwh"] = *meter.IntervalKwh / (*meter.IntervalM3 * *meter.MeanHead)
	out["source"], out["asOf"], out["valid"] = "measured", meter.At, true
	out["fromAt"] = meter.FromAt
	out["advice"] = "按相邻同期累计表差值计算；扬程取该区间两端实测均值；分时电量及电价未接入"
	out["series"] = []gin.H{{"ts": meter.At, "fromAt": meter.FromAt, "kwh": out["totalKwh"], "volumeM3": out["totalVolM3"], "flow": *meter.IntervalM3 / meter.At.Sub(*meter.FromAt).Hours(), "level": nil, "tariff": "", "source": "measured", "isDemo": false, "asOf": meter.At}}
	return out
}

func t29dr4EnergyCoverageStatus(points map[string]t29dr4Point, energy gin.H) (string, string) {
	if energy["valid"] == true {
		return "eligible_not_ranked", "有效计量区间未进入前 12 名"
	}
	if len(points) == 0 {
		return "missing", "无电表读数；非 mqtt、q≠0 或数据过期按缺测处理"
	}
	if _, ok := points["energy_total"]; !ok {
		return "missing", "无电表读数"
	}
	if _, ok := points["volume_total"]; !ok {
		return "missing", "IntervalM3 缺失"
	}
	if _, ok := points["head"]; !ok {
		return "missing", "MeanHead 缺失"
	}
	if head := points["head"]; head.Value <= 0 {
		return "invalid", "MeanHead 缺失或无效"
	}
	if volume := points["volume_total"]; volume.Value <= 0 {
		return "invalid", "IntervalM3 为 0 或缺失"
	}
	if energy["totalVolM3"] == nil {
		return "invalid", "IntervalM3 为 0 或缺失"
	}
	if _, ok := energy["totalVolM3"]; !ok || energy["totalVolM3"] == nil {
		return "invalid", "IntervalM3 为 0 或缺失"
	}
	return "invalid", "电表、水量累计表及扬程未形成同期完整计量区间"
}

func t29dr4EnergyCoverageItem(station model.PumpStation, points map[string]t29dr4Point, energy gin.H) gin.H {
	status, reason := t29dr4EnergyCoverageStatus(points, energy)
	source := "missing"
	isDemo := false
	var asOf any
	for _, point := range points {
		if asOf == nil || point.At.After(asOf.(time.Time)) {
			asOf = point.At
		}
	}
	if len(points) > 0 {
		source = "measured"
	}
	if energy["source"] == "seed" || energy["source"] == "estimated" {
		source = energy["source"].(string)
		isDemo = true
		reason = "演示或种子数据"
		status = "missing"
	}
	return gin.H{
		"id": station.ID, "name": station.Name, "kind": station.Kind, "status": status,
		"reason": reason, "source": source, "isDemo": isDemo, "asOf": asOf,
	}
}

func t29dr4EnergyCoverage(candidates []model.PumpStation, energies map[uint]gin.H, points map[t29dr4Target]map[string]t29dr4Point, ranked []gin.H) gin.H {
	rankedIDs := map[uint]bool{}
	for _, item := range ranked {
		if id, ok := item["id"].(uint); ok {
			rankedIDs[id] = true
		}
	}
	items := make([]gin.H, 0, len(candidates))
	eligible, invalid, missing := 0, 0, 0
	var asOf *time.Time
	hasEvidence := false
	for _, station := range candidates {
		energy := energies[station.ID]
		stationPoints := points[t29dr4Target{station.PlantID, "pump", station.ID}]
		if len(stationPoints) > 0 {
			hasEvidence = true
		}
		if rankedIDs[station.ID] {
			continue
		}
		item := t29dr4EnergyCoverageItem(station, stationPoints, energy)
		items = append(items, item)
		switch item["status"] {
		case "eligible_not_ranked":
			eligible++
		case "invalid":
			invalid++
		case "missing":
			missing++
		}
		if value, ok := item["asOf"].(time.Time); ok && !value.IsZero() && (asOf == nil || value.After(*asOf)) {
			copy := value
			asOf = &copy
		}
	}
	if !hasEvidence {
		return gin.H{"candidateCount": nil, "rankedCount": nil, "eligibleCount": nil, "invalidCount": nil, "missingCount": nil, "items": items, "source": "missing", "isDemo": false, "asOf": nil}
	}
	source := "missing"
	if len(ranked) > 0 || eligible > 0 || invalid > 0 {
		source = "measured"
	}
	return gin.H{
		"candidateCount": len(candidates), "rankedCount": len(ranked), "eligibleCount": eligible,
		"invalidCount": invalid, "missingCount": missing, "items": items,
		"source": source, "isDemo": false, "asOf": asOf,
	}
}

func t29dr4Interception(outfalls []model.Outfall, points t29dr4Points) gin.H {
	items := []gin.H{}
	sumIntercept, sumOverflow := 0.0, 0.0
	var at *time.Time
	complete := len(outfalls) > 0
	for _, o := range outfalls {
		p := points[t29dr4Target{o.PlantID, "outfall", o.ID}]
		intercept, hasIntercept := p["intercept_flow"]
		overflow, hasOverflow := p["overflow_flow"]
		item := gin.H{"outfallId": o.ID, "plantId": o.PlantID, "interceptFlowM3h": nil, "overflowFlowM3h": nil, "ratePct": nil, "source": "missing", "isDemo": false, "asOf": nil, "valid": false}
		if hasIntercept && hasOverflow && t29dr4SameTime(intercept.At, overflow.At) {
			item["interceptFlowM3h"], item["overflowFlowM3h"] = intercept.Value, overflow.Value
			item["asOf"], item["source"] = intercept.At, "measured"
			if intercept.Value+overflow.Value > 0 {
				item["ratePct"] = drRound2(intercept.Value / (intercept.Value + overflow.Value) * 100)
				item["valid"] = true
			}
			if at == nil {
				t := intercept.At
				at = &t
			} else if !t29dr4SameTime(*at, intercept.At) {
				complete = false
			}
			sumIntercept += intercept.Value
			sumOverflow += overflow.Value
		} else {
			complete = false
		}
		items = append(items, item)
	}
	out := gin.H{"ratePct": nil, "interceptFlowM3h": nil, "overflowFlowM3h": nil, "source": "missing", "isDemo": false, "asOf": nil, "valid": false, "items": items, "caliber": "同期瞬时截流量/(截流量+溢流量)×100%；单位m³/h，不能当作全日累计截流率"}
	if complete {
		out["interceptFlowM3h"], out["overflowFlowM3h"], out["asOf"], out["source"] = sumIntercept, sumOverflow, at, "measured"
		if sumIntercept+sumOverflow > 0 {
			out["ratePct"] = drRound2(sumIntercept / (sumIntercept + sumOverflow) * 100)
			out["valid"] = true
		}
	}
	return out
}

func (h *H) t29dr4OverflowSummary(ids []uint, points t29dr4Points, available bool) gin.H {
	out := gin.H{"totalCount": nil, "activeCount": nil, "totalDurMin": nil, "totalVolM3": nil, "items": []gin.H{}, "source": "missing", "isDemo": false, "asOf": nil, "valid": false, "alarmGrade": "", "alarmCount": 0, "interceptionRatePct": nil, "caliber": "仅累计本接口已观测的连续实测溢流过程；历史种子不计入；断档不推算体积"}
	var outfalls []model.Outfall
	if len(ids) == 0 {
		return out
	}
	if h.DB.Where("plant_id IN ? AND kind = ?", ids, "cso").Find(&outfalls).Error != nil {
		return out
	}
	interception := t29dr4Interception(outfalls, points)
	out["interception"], out["interceptionRatePct"] = interception, interception["ratePct"]
	var events []DrOverflowEvent
	if h.DB.Where("plant_id IN ? AND source = ? AND is_demo = ?", ids, "measured", false).Order("active desc, start_at desc").Find(&events).Error != nil {
		return out
	}
	live := len(outfalls) > 0
	var latest *time.Time
	for _, o := range outfalls {
		p := points[t29dr4Target{o.PlantID, "outfall", o.ID}]
		f, flow := p["overflow_flow"]
		l, level := p["level"]
		if !flow && !(level && l.Point.Limit > 0) {
			live = false
		}
		if flow && (latest == nil || f.At.After(*latest)) {
			t := f.At
			latest = &t
		}
		if level && l.Point.Limit > 0 && (latest == nil || l.At.After(*latest)) {
			t := l.At
			latest = &t
		}
	}
	if len(events) == 0 && (!available || !live) {
		return out
	}
	active, duration, alarms := 0, 0, 0
	volume := 0.0
	valid := available && live
	for i := range events {
		e := &events[i]
		p := points[t29dr4Target{e.PlantID, "outfall", e.OutfallID}]
		_, hasFlow := p["overflow_flow"]
		level, hasLevel := p["level"]
		hasLevel = hasLevel && level.Point.Limit > 0
		if e.Active && (!available || (!hasFlow && !hasLevel)) {
			e.Valid = false
			e.VolumeKnown = false
		}
		duration += e.DurationMin
		if e.Active {
			active++
			if e.Valid {
				alarms++
			}
		}
		if !e.Valid || !e.VolumeKnown {
			valid = false
		} else {
			volume += e.VolumeM3
		}
		if e.AsOf != nil && (latest == nil || e.AsOf.After(*latest)) {
			latest = e.AsOf
		}
	}
	out["totalCount"], out["activeCount"], out["totalDurMin"] = len(events), active, duration
	out["source"], out["asOf"], out["valid"], out["items"] = "measured", latest, valid, drPumpOverflowDemoItems(events)
	if valid {
		out["totalVolM3"], out["alarmCount"] = drRound2(volume), alarms
		if alarms > 0 {
			out["alarmGrade"] = "overflow"
		}
	}
	return out
}

func drSeedPumpEnvIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrPumpEnv{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var stations []model.PumpStation
	h.DB.Order("id").Find(&stations)
	if len(stations) == 0 {
		return
	}
	var cams []AICamera
	if h.DB.Migrator().HasTable(&AICamera{}) {
		h.DB.Where("location = ?", "泵站").Order("id").Find(&cams)
	}
	camByPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		camByPlant[cm.PlantID] = append(camByPlant[cm.PlantID], cm)
	}
	now := time.Now().Truncate(time.Minute)
	storStates := []string{"filling", "emptying", "flushing", "standby", "full"}
	rows := make([]DrPumpEnv, 0, len(stations))
	for i, s := range stations {
		gateIn := 85.0
		gateOut := 90.0
		if s.Status == "standby" {
			gateIn, gateOut = 35, 10
		} else if s.Status == "fault" {
			gateIn, gateOut = 20, 0
		}
		instFlow := 0.0
		if s.Status == "running" && s.Kind != "storage" {
			instFlow = drRound2(s.Capacity * (0.45 + drHash01(uint64(s.ID)*7)*0.4))
		}
		storState := "standby"
		inFlow, outFlow := 0.0, 0.0
		if s.Kind == "storage" {
			storState = storStates[i%len(storStates)]
			switch storState {
			case "filling":
				inFlow = drRound2(800 + drHash01(uint64(s.ID)*11)*1200)
			case "emptying":
				outFlow = drRound2(650 + drHash01(uint64(s.ID)*13)*900)
			case "flushing":
				inFlow = 120
				outFlow = 280
			}
		}
		temp := drRound2(21 + drHash01(uint64(s.ID)*17)*13)
		hum := drRound2(54 + drHash01(uint64(s.ID)*19)*32)
		floodAlarm := s.Level >= 3.65 && drHash01(uint64(s.ID)*23) > 0.72
		smokeAlarm := drHash01(uint64(s.ID)*29) > 0.985
		door := "closed"
		if drHash01(uint64(s.ID)*31) > 0.92 {
			door = "open"
		}
		if s.Status == "fault" && drHash01(uint64(s.ID)*37) > 0.85 {
			door = "alarm"
		}
		camCode := fmt.Sprintf("CAM-BZ-%03d", s.ID)
		camName := s.Name + "视频监控"
		camOn := drHash01(uint64(s.ID)*41) > 0.05
		if cs := camByPlant[s.PlantID]; len(cs) > 0 {
			c := cs[i%len(cs)]
			camCode = c.Code
			camName = c.Name
			camOn = c.Online
		}
		rows = append(rows, DrPumpEnv{
			PlantID:      s.PlantID,
			StationID:    s.ID,
			GateInPct:    gateIn,
			GateOutPct:   gateOut,
			InstFlow:     instFlow,
			StorageState: storState,
			InFlow:       inFlow,
			OutFlow:      outFlow,
			TempC:        temp,
			Humidity:     hum,
			SmokeAlarm:   smokeAlarm,
			FloodAlarm:   floodAlarm,
			FanOn:        s.Status == "running" || temp >= 28 || hum >= 75,
			DoorStatus:   door,
			CameraCode:   camCode,
			CameraName:   camName,
			CameraOnline: camOn,
			UpdatedAt:    now,
		})
	}
	h.DB.CreateInBatches(&rows, 200)
}

// ---------- 接口 1：GET /drainage/pumps/:id/scada（B01 单站组态 + B02 调蓄 + B04 扬程单耗 + B06 峰谷 + X40 环境安防）----------

func (h *H) drPumpScada(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "泵站不存在")
		return
	}
	var ps model.PumpStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&ps).Error != nil {
		resp.Fail(c, 404, "泵站不存在")
		return
	}
	var env DrPumpEnv
	h.DB.Where("station_id = ?", ps.ID).First(&env)

	// 1) 前池液位与运行模式（复用 ext_drainage_dispatch 的 dispLevelPoints / dispStationLevel / dispPumpMode）
	lvPts := h.dispLevelPoints([]uint{ps.PlantID})
	lv, alert, lvSrc, online, hasPt := dispStationLevel(ps, lvPts)
	rain := h.dispRainWindow([]uint{ps.PlantID}, time.Now().Truncate(time.Hour))
	_, _, _, rainQuality := h.drRainHourlyQuality([]uint{ps.PlantID}, 6)
	modeKey := dispPumpMode(ps, lv, hasPt && !online, rain.Recent6h+rain.Forecast6h)
	modeNames := map[string]string{
		"economic": "经济恒液位", "full": "暴雨全负荷", "joint": "联调", "preset": "断网预置", "local": "本地",
	}

	// 2) 泵组设备与实时电流/频率
	// [IOT-HOOK: pump_rtu.pump_current / pump_freq 已接入] 各泵按 (device_id, code) 取最新 device_readings；被物联网 pump_rtu
	// 绑定的泵只认 30 分钟内的实时读数（过期则按状态/功率估算）。pumps[].source 标明 iot|seed|est
	var devs []model.Device
	h.DB.Where("plant_id = ? AND station_type = ? AND station_id = ? AND category = ?", ps.PlantID, "pump", ps.ID, "水泵").Order("id").Find(&devs)
	devIDs := make([]uint, 0, len(devs))
	for _, d := range devs {
		devIDs = append(devIDs, d.ID)
	}
	latestDR, iotDR := h.drPumpRtuLatest(devIDs, time.Now())
	pumpsOut := make([]gin.H, 0, len(devs))
	runCount, pumpCount := 0, len(devs)
	for i, d := range devs {
		cur := 0.0
		freq := 0.0
		est := false
		if m := latestDR[d.ID]; m != nil {
			cur = m["current"]
			freq = m["freq"]
		}
		if d.Status == "running" {
			runCount++
			if cur == 0 {
				cur = drRound2(d.PowerKW * 1.85)
				est = true
			}
			if freq == 0 {
				freq = drRound2(43.5 + drHash01(uint64(d.ID)*3)*6.0)
				est = true
			}
		}
		src := "seed"
		if iotDR[d.ID] {
			src = "iot"
		} else if est {
			src = "est"
		}
		pFlow := 0.0
		if d.Status == "running" && ps.Capacity > 0 && pumpCount > 0 {
			pFlow = drRound2((ps.Capacity / float64(pumpCount)) * (freq / 50.0))
		}
		pumpsOut = append(pumpsOut, gin.H{
			"id":           d.ID,
			"seq":          i + 1,
			"code":         d.Code,
			"name":         d.Name,
			"status":       d.Status,
			"powerKw":      d.PowerKW,
			"currentA":     drRound2(cur),
			"freqHz":       drRound2(freq),
			"flowM3h":      pFlow,
			"health":       d.Health,
			"runHours":     d.RunHours,
			"est":          est,
			"source":       src,
			"statusSource": "seed",
			"flowSource":   "estimated",
			"isDemo":       true,
			"asOf":         time.Now(),
			"valid":        false,
			"quality":      gin.H{"status": map[bool]string{true: "partial_iot", false: "demo_or_estimated"}[src == "iot"], "note": "仅电流/频率可能来自 IoT；启停状态来自档案，流量按容量与频率估算"},
		})
	}
	if pumpCount == 0 {
		pumpCount = ps.PumpCount
	}

	// 3) B04 同期累计电表、水表差值；没有表计或完整窗口时保持缺测。
	now := time.Now()
	measuredPoints := h.t29dr4ReadPoints([]uint{ps.PlantID}, now)
	energy := h.t29dr4PumpEnergy(ps, measuredPoints[t29dr4Target{ps.PlantID, "pump", ps.ID}])
	runRatio := float64(runCount) / math.Max(1, float64(pumpCount))

	// 4) B02 调蓄池库容曲线与当前蓄量
	var storageInfo any
	if ps.Kind == "storage" {
		curves := h.drStorageCurvesMap([]uint{ps.PlantID})
		pts := curves[ps.ID]
		if len(pts) == 0 {
			for _, x := range drStorageCurvePoints(ps.ID, ps.PlantID, ps.Capacity) {
				pts = append(pts, drCurvePt{Level: x.Level, Volume: x.Volume})
			}
		}
		curVol := drCurveVolume(pts, lv, ps.Capacity)
		availVol := math.Max(0, ps.Capacity-curVol)
		fillRate := 0.0
		if ps.Capacity > 0 {
			fillRate = drRound2(curVol / ps.Capacity * 100)
		}
		stateLabel := map[string]string{
			"standby": "待命蓄空", "filling": "进水蓄存中", "flushing": "冲洗清淤中", "emptying": "雨后放空中", "full": "满容警戒",
		}[env.StorageState]
		if stateLabel == "" {
			stateLabel = "待命蓄空"
		}
		storageInfo = gin.H{
			"capacityM3":   ps.Capacity,
			"currentVolM3": drRound2(curVol),
			"availVolM3":   drRound2(availVol),
			"fillRatePct":  fillRate,
			"availRatePct": drRound2(100 - fillRate),
			"state":        env.StorageState,
			"stateLabel":   stateLabel,
			"inFlowM3h":    env.InFlow,
			"outFlowM3h":   env.OutFlow,
			"curve":        pts,
			"source":       "estimated",
			"isDemo":       true,
			"asOf":         time.Now(),
			"valid":        false,
			"quality":      gin.H{"status": "estimated", "note": "液位/蓄量由档案液位与库容曲线推算"},
		}
	}

	instFlow := env.InstFlow
	if instFlow == 0 && ps.Status == "running" && ps.Kind != "storage" {
		instFlow = drRound2(ps.Capacity * runRatio * 0.72)
	}

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"caliber":      "扬程单耗 = 同期累计电表差值/(累计水表差值×区间实测平均扬程) [kWh/(m³·m)]；缺表或缺测不排行；分时计量缺失时峰平谷为空",
		"station":      ps,
		"forebay": gin.H{
			"levelM":      drRound2(lv),
			"alertM":      drRound2(alert),
			"highAlertM":  drRound2(alert + 0.5),
			"source":      lvSrc,
			"online":      online,
			"modeKey":     modeKey,
			"modeName":    modeNames[modeKey],
			"gateInPct":   env.GateInPct,
			"gateOutPct":  env.GateOutPct,
			"instFlowM3h": instFlow,
			"isDemo":      lvSrc != "iot",
			"asOf":        time.Now(),
			"valid":       lvSrc == "iot",
			"quality":     gin.H{"status": lvSrc, "note": "液位来源以 source 为准；推算值不代表现场 SCADA 实测"},
		},
		"pumps":  pumpsOut,
		"energy": energy,
		"env": gin.H{
			"tempC":        env.TempC,
			"humidityPct":  env.Humidity,
			"smokeAlarm":   env.SmokeAlarm,
			"floodAlarm":   env.FloodAlarm,
			"fanOn":        env.FanOn,
			"doorStatus":   env.DoorStatus,
			"cameraCode":   env.CameraCode,
			"cameraName":   env.CameraName,
			"cameraOnline": env.CameraOnline,
		},
		"storage":     storageInfo,
		"dataQuality": gin.H{"source": "estimated", "isDemo": true, "asOf": time.Now(), "valid": false, "note": "演示/估算口径，非现场 SCADA 实测"},
	})
}

// ---------- 接口 2：GET /drainage/pumps/overview-ext（B02 调蓄总览 / B03 截流溢流 / B04 扬程单耗榜 / B05 雨前预降 / B06 峰谷总览）----------

func (h *H) drPumpOverviewExt(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"storages": gin.H{}, "overflows": h.t29dr4OverflowSummary(nil, nil, false), "interceptionRatePct": nil, "energyRank": []gin.H{}, "energyCoverage": gin.H{"candidateCount": nil, "rankedCount": nil, "eligibleCount": nil, "invalidCount": nil, "missingCount": nil, "items": []gin.H{}, "source": "missing", "isDemo": false, "asOf": nil}, "prelower": gin.H{}, "tariffSummary": gin.H{}, "rain_quality": drRainQuality{Source: "stale", Stale: true}})
		return
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	lvPts := h.dispLevelPoints(ids)
	curves := h.drStorageCurvesMap(ids)
	names := h.plantNames(ids)
	rain := h.dispRainWindow(ids, time.Now().Truncate(time.Hour))
	_, _, _, rainQuality := h.drRainHourlyQuality(ids, 6)

	var envs []DrPumpEnv
	h.DB.Where("plant_id IN ?", ids).Find(&envs)
	envMap := map[uint]DrPumpEnv{}
	envAlarmCnt := 0
	for _, e := range envs {
		envMap[e.StationID] = e
		if e.SmokeAlarm || e.FloodAlarm || e.DoorStatus == "alarm" {
			envAlarmCnt++
		}
	}

	// 1) B02 调蓄池与 B05 雨前预降
	storageItems := []gin.H{}
	var storCap, storVol, storAvail float64
	preItems := []gin.H{}
	for _, s := range stations {
		lv, alert, _, _, _ := dispStationLevel(s, lvPts)
		e := envMap[s.ID]
		if s.Kind == "storage" {
			pts := curves[s.ID]
			if len(pts) == 0 {
				for _, x := range drStorageCurvePoints(s.ID, s.PlantID, s.Capacity) {
					pts = append(pts, drCurvePt{Level: x.Level, Volume: x.Volume})
				}
			}
			curV := drCurveVolume(pts, lv, s.Capacity)
			availV := math.Max(0, s.Capacity-curV)
			fillRate := 0.0
			if s.Capacity > 0 {
				fillRate = drRound2(curV / s.Capacity * 100)
			}
			storCap += s.Capacity
			storVol += curV
			storAvail += availV
			storageItems = append(storageItems, gin.H{
				"id": s.ID, "code": s.Code, "name": s.Name, "plantId": s.PlantID, "plant": names[s.PlantID],
				"lng": s.Lng, "lat": s.Lat, "status": s.Status, "capacityM3": s.Capacity,
				"levelM": drRound2(lv), "currentVolM3": drRound2(curV), "availVolM3": drRound2(availV),
				"fillRatePct": fillRate, "availRatePct": drRound2(100 - fillRate),
				"state": e.StorageState, "inFlowM3h": e.InFlow, "outFlowM3h": e.OutFlow,
				"source": "estimated", "isDemo": true, "asOf": e.UpdatedAt, "valid": false,
				"quality": gin.H{"status": "estimated", "note": "档案液位与库容曲线推算"},
			})
			targetLv := 0.9
			rel := math.Max(0, curV-drCurveVolume(pts, targetLv, s.Capacity))
			if rel > 10 || lv >= 1.2 {
				preItems = append(preItems, gin.H{
					"targetType": "storage", "targetId": s.ID, "plantId": s.PlantID, "plant": names[s.PlantID],
					"name": s.Name, "kind": s.Kind, "levelM": drRound2(lv), "targetLevelM": targetLv,
					"releaseM3": drRound2(rel),
					"command":   fmt.Sprintf("雨前放空预排至 %.1fm（腾容 %.0f m³）", targetLv, rel),
					"reason":    fmt.Sprintf("未来6h预报降雨 %.1fmm，调蓄池蓄水率 %.0f%%", rain.Forecast6h, fillRate),
				})
			}
		} else if lv >= 2.4 {
			targetLv := 1.5
			preItems = append(preItems, gin.H{
				"targetType": "pump", "targetId": s.ID, "plantId": s.PlantID, "plant": names[s.PlantID],
				"name": s.Name, "kind": s.Kind, "levelM": drRound2(lv), "targetLevelM": targetLv,
				"releaseM3": drRound2((lv - targetLv) * 160),
				"command":   fmt.Sprintf("雨前预降前池至 %.1fm", targetLv),
				"reason":    fmt.Sprintf("未来6h预报降雨 %.1fmm，当前液位 %.2fm（警戒 %.1fm）", rain.Forecast6h, lv, alert),
			})
		}
	}
	sort.Slice(preItems, func(i, j int) bool {
		return preItems[i]["releaseM3"].(float64) > preItems[j]["releaseM3"].(float64)
	})
	if len(preItems) > 12 {
		preItems = preItems[:12]
	}
	storAvailRate := 0.0
	if storCap > 0 {
		storAvailRate = drRound2(storAvail / storCap * 100)
	}

	// 2) 读取限定厂范围的最新值，幂等落地连续实测事件。
	measuredPoints := h.t29dr4ReadPoints(ids, time.Now())
	overflowErr := h.t29dr4SyncOverflows(ids, measuredPoints)
	overflows := h.t29dr4OverflowSummary(ids, measuredPoints, overflowErr == nil)

	// 3) 只有电表、水表、扬程同一采样时刻且有完整区间才入榜。
	energyRank := []gin.H{}
	energyCandidates := make([]model.PumpStation, 0)
	energyByStation := map[uint]gin.H{}
	for _, station := range stations {
		if station.Kind != "sewage" && station.Kind != "integrated" && station.Kind != "rain" {
			continue
		}
		energyCandidates = append(energyCandidates, station)
		energy := h.t29dr4PumpEnergy(station, measuredPoints[t29dr4Target{station.PlantID, "pump", station.ID}])
		energyByStation[station.ID] = energy
		if energy["valid"] != true || energy["source"] == "seed" || energy["source"] == "estimated" || energy["isDemo"] == true {
			continue
		}
		energy["id"], energy["name"], energy["kind"], energy["plantId"], energy["plant"] = station.ID, station.Name, station.Kind, station.PlantID, names[station.PlantID]
		energy["intensity"] = energy["unitKwhPerKm3"]
		energy["overPct"], energy["running"], energy["pumps"] = nil, nil, station.PumpCount
		energyRank = append(energyRank, energy)
	}
	sort.Slice(energyRank, func(i, j int) bool {
		return energyRank[i]["headUnitKwh"].(float64) > energyRank[j]["headUnitKwh"].(float64)
	})
	if len(energyRank) > 12 {
		energyRank = energyRank[:12]
	}
	energyCoverage := t29dr4EnergyCoverage(energyCandidates, energyByStation, measuredPoints, energyRank)

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"envAlarms":    envAlarmCnt,
		"storages": gin.H{
			"count":        len(storageItems),
			"capacityM3":   drRound2(storCap),
			"currentVolM3": drRound2(storVol),
			"availVolM3":   drRound2(storAvail),
			"availRatePct": storAvailRate,
			"items":        storageItems,
		},
		"overflows":           overflows,
		"interceptionRatePct": overflows["interceptionRatePct"],
		"energyRank":          energyRank,
		"energyCoverage":      energyCoverage,
		"prelower": gin.H{
			"forecast6hMm": rain.Forecast6h,
			"note":         "联动未来 6h 降雨预报与调蓄库容曲线，一键生成调度草稿（POST /drainage/dispatch/orders）",
			"items":        preItems,
		},
		"tariffSummary": gin.H{
			"note":         "未接入同期分时电表，不估算峰平谷占比或节费建议",
			"peakSharePct": nil, "flatSharePct": nil, "valleySharePct": nil,
			"highPeakList": []gin.H{}, "source": "missing", "isDemo": false, "asOf": nil, "valid": false,
		},
	})
}
