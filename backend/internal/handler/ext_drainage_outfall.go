package handler

// ext_drainage_outfall.go 排水排口与河道扩展接口（T25 第 2b 批）：
// 覆盖 O01(排查整治销号漏斗)、O02(旱天排水)、O03(排口视频与水量)、
// O04(断面按 GB 3838 目标类含 DO 达标)、O05(黑臭四指标分级)、O06(断面→排口→管段→户逐级溯源 + X39 水质指纹)。

import (
	"database/sql"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drOutfallExtMigrate(h)
		g := a.Group("/drainage")
		g.GET("/outfalls/overview-ext", h.drOutfallOverviewExt)
		g.GET("/outfalls/:id/detail", h.drOutfallDetail)
		g.GET("/rivers/sections/:id/trace", h.drRiverSectionTrace)
	})
}

// ---------- 新表定义（O01 整治台账 / O02 旱天 / O03 视频 / O05 黑臭水体）----------

// DrOutfallMeta 排口排查整治阶段、责任主体、旱天流量与视频通道（O01/O02/O03）
type DrOutfallMeta struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	OutfallID    uint       `gorm:"uniqueIndex" json:"outfallId"`
	Stage        string     `gorm:"size:16" json:"stage"` // pending|investigated|monitored|rectified|closed
	Owner        string     `gorm:"size:32" json:"owner"`
	DryFlowM3h   float64    `json:"dryFlowM3h"`
	DryDurationH float64    `json:"dryDurationH"`
	EstDailyM3   float64    `json:"estDailyM3"`
	CameraCode   string     `gorm:"size:32" json:"cameraCode"`
	CameraName   string     `gorm:"size:96" json:"cameraName"`
	CameraOnline bool       `json:"cameraOnline"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	Source       string     `gorm:"-" json:"source"`
	IsDemo       bool       `gorm:"-" json:"isDemo"`
	AsOf         *time.Time `gorm:"-" json:"asOf"`
}

func (DrOutfallMeta) TableName() string { return "dr_outfall_meta" }

// DrBlackOdor 河道黑臭水体四指标监测（O05）
type DrBlackOdor struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	PlantID        uint      `gorm:"index" json:"plantId"`
	SectionID      uint      `gorm:"index" json:"sectionId"`
	Code           string    `gorm:"size:32;uniqueIndex" json:"code"`
	WaterName      string    `gorm:"size:64" json:"waterName"`
	River          string    `gorm:"size:32" json:"river"`
	Lng            float64   `json:"lng"`
	Lat            float64   `json:"lat"`
	TransparencyCm float64   `json:"transparencyCm"`       // 透明度 cm
	DO             float64   `json:"do"`                   // 溶解氧 mg/L
	ORP            float64   `json:"orp"`                  // 氧化还原电位 mV
	NH3            float64   `json:"nh3"`                  // 氨氮 mg/L
	Grade          string    `gorm:"size:16" json:"grade"` // none|mild|severe
	TriggerFactors string    `gorm:"size:128" json:"triggerFactors"`
	SampledAt      time.Time `json:"sampledAt"`
}

func (DrBlackOdor) TableName() string { return "dr_black_odor" }

// ---------- 纯函数：GB 3838-2002（含 DO 四项）与黑臭水体分级 ----------

type drGB3838TargetLimit struct {
	DO  float64 `json:"do"`  // 下限 ≥
	COD float64 `json:"cod"` // 上限 ≤
	NH3 float64 `json:"nh3"` // 上限 ≤
	TP  float64 `json:"tp"`  // 上限 ≤ (河流)
}

func drGB3838Limits(target int) drGB3838TargetLimit {
	switch target {
	case 1:
		return drGB3838TargetLimit{DO: 7.5, COD: 15, NH3: 0.15, TP: 0.02}
	case 2:
		return drGB3838TargetLimit{DO: 6.0, COD: 15, NH3: 0.5, TP: 0.1}
	case 3:
		return drGB3838TargetLimit{DO: 5.0, COD: 20, NH3: 1.0, TP: 0.2}
	case 4:
		return drGB3838TargetLimit{DO: 3.0, COD: 30, NH3: 1.5, TP: 0.3}
	default:
		return drGB3838TargetLimit{DO: 2.0, COD: 40, NH3: 2.0, TP: 0.4}
	}
}

// drWaterClassGB3838 返回四项(COD/氨氮/总磷/DO)按 GB 3838 判定的综合类别(1..6，6为劣Ⅴ类)与相对 target 类的超标因子。
func drWaterClassGB3838(target int, cod, nh3, tp, doVal float64) (cls int, reach bool, over []string) {
	cls = drWaterClass(cod, nh3, tp)
	// DO 单独判类（≥7.5→Ⅰ, ≥6→Ⅱ, ≥5→Ⅲ, ≥3→Ⅳ, ≥2→Ⅴ, <2→劣Ⅴ）
	doCls := 6
	switch {
	case doVal >= 7.5:
		doCls = 1
	case doVal >= 6.0:
		doCls = 2
	case doVal >= 5.0:
		doCls = 3
	case doVal >= 3.0:
		doCls = 4
	case doVal >= 2.0:
		doCls = 5
	}
	if doCls > cls {
		cls = doCls
	}
	lim := drGB3838Limits(target)
	if cod > lim.COD {
		over = append(over, fmt.Sprintf("COD(%.1f>%.0f)", cod, lim.COD))
	}
	if nh3 > lim.NH3 {
		over = append(over, fmt.Sprintf("氨氮(%.2f>%.1f)", nh3, lim.NH3))
	}
	if tp > lim.TP {
		over = append(over, fmt.Sprintf("总磷(%.2f>%.1f)", tp, lim.TP))
	}
	if doVal < lim.DO {
		over = append(over, fmt.Sprintf("DO(%.2f<%.1f)", doVal, lim.DO))
	}
	reach = len(over) == 0 && cls <= target
	return cls, reach, over
}

// drBlackOdorGrade 依据住建部/原环保部《城市黑臭水体整治工作指南》(2015) 分级。
// 重度：透明度<10cm 或 DO<0.2mg/L 或 ORP<-200mV 或 氨氮>15mg/L；
// 轻度：透明度10–25cm 或 DO 0.2–2.0mg/L 或 ORP -200–50mV 或 氨氮 8–15mg/L；
func drBlackOdorGrade(trans, doVal, orp, nh3 float64) (grade string, factors []string) {
	sev := false
	mild := false
	if trans < 10 {
		sev = true
		factors = append(factors, fmt.Sprintf("透明度 %.0fcm(<10)", trans))
	} else if trans <= 25 {
		mild = true
		factors = append(factors, fmt.Sprintf("透明度 %.0fcm(10–25)", trans))
	}
	if doVal < 0.2 {
		sev = true
		factors = append(factors, fmt.Sprintf("DO %.2fmg/L(<0.2)", doVal))
	} else if doVal <= 2.0 {
		mild = true
		factors = append(factors, fmt.Sprintf("DO %.2fmg/L(0.2–2.0)", doVal))
	}
	if orp < -200 {
		sev = true
		factors = append(factors, fmt.Sprintf("ORP %.0fmV(<-200)", orp))
	} else if orp <= 50 {
		mild = true
		factors = append(factors, fmt.Sprintf("ORP %.0fmV(-200–50)", orp))
	}
	if nh3 > 15 {
		sev = true
		factors = append(factors, fmt.Sprintf("氨氮 %.1fmg/L(>15)", nh3))
	} else if nh3 >= 8 {
		mild = true
		factors = append(factors, fmt.Sprintf("氨氮 %.1fmg/L(8–15)", nh3))
	}
	switch {
	case sev:
		return "severe", factors
	case mild:
		return "mild", factors
	default:
		return "none", factors
	}
}

func outfallIDs(outfalls []model.Outfall) []uint {
	ids := make([]uint, 0, len(outfalls))
	for _, outfall := range outfalls {
		ids = append(ids, outfall.ID)
	}
	return ids
}

func drOutfallAlarmCounts(dryOutfalls []model.Outfall, realIOT map[uint]bool) (realAlarmCount, demoSampleCount int) {
	for _, outfall := range dryOutfalls {
		if realIOT[outfall.ID] {
			realAlarmCount++
		} else if outfall.DryFlow {
			demoSampleCount++
		}
	}
	return
}

type t29dr2LatestValue struct {
	Value  float64
	AsOf   time.Time
	RecvTS time.Time
}

type t29dr2LatestRow struct {
	TargetID  uint
	PropCode  string
	Value     sql.NullFloat64
	DevTS     *time.Time
	RecvTS    time.Time
	SampleSec int
}

// t29dr2ReadLatest loads only fresh, normal MQTT values bound to the requested product.
// Missing tables and query failures are treated as unavailable measurements.
func (h *H) t29dr2ReadLatest(plantIDs, targetIDs []uint, target, kind, product string, properties []string, now time.Time) map[uint]map[string]t29dr2LatestValue {
	out := map[uint]map[string]t29dr2LatestValue{}
	if h == nil || h.DB == nil || len(plantIDs) == 0 || len(targetIDs) == 0 || len(properties) == 0 {
		return out
	}
	for _, table := range []string{"monitor_points", "iot_bind", "iot_property", "iot_point_latest"} {
		if !h.DB.Migrator().HasTable(table) {
			return out
		}
	}
	var rows []t29dr2LatestRow
	err := h.DB.Raw(`SELECT mp.target_id AS target_id, ib.prop_code AS prop_code, l.value AS value,
		l.dev_ts AS dev_ts, l.recv_ts AS recv_ts, ip.sample_sec AS sample_sec
		FROM monitor_points mp
		JOIN iot_bind ib ON ib.target = 'monitor' AND ib.target_id = mp.id AND ib.target_code = mp.code AND ib.product_key = ?
		JOIN iot_property ip ON ip.product_key = ib.product_key AND ip.code = ib.prop_code
		JOIN iot_point_latest l ON l.point_id = mp.id AND l.plant_id = mp.plant_id AND l.point_code = mp.code
		WHERE mp.plant_id IN ? AND mp.target = ? AND mp.kind = ? AND mp.target_id IN ?
		AND ib.prop_code IN ? AND l.q = 0 AND l.source = 'mqtt'`,
		product, plantIDs, target, kind, targetIDs, properties).Scan(&rows).Error
	if err != nil {
		return out
	}
	for _, row := range rows {
		if !row.Value.Valid || math.IsNaN(row.Value.Float64) || math.IsInf(row.Value.Float64, 0) || row.RecvTS.IsZero() || row.RecvTS.After(now) {
			continue
		}
		freshness := 15 * time.Minute
		if row.SampleSec > 0 && time.Duration(row.SampleSec)*3*time.Second > freshness {
			freshness = time.Duration(row.SampleSec) * 3 * time.Second
		}
		if now.Sub(row.RecvTS) > freshness {
			continue
		}
		asOf := row.RecvTS
		if row.DevTS != nil && !row.DevTS.IsZero() {
			asOf = *row.DevTS
		}
		if asOf.After(now) {
			continue
		}
		if out[row.TargetID] == nil {
			out[row.TargetID] = map[string]t29dr2LatestValue{}
		}
		old, exists := out[row.TargetID][row.PropCode]
		if !exists || row.RecvTS.After(old.RecvTS) {
			out[row.TargetID][row.PropCode] = t29dr2LatestValue{Value: row.Value.Float64, AsOf: asOf, RecvTS: row.RecvTS}
		}
	}
	return out
}

func t29dr2SectionMeasurement(values map[string]t29dr2LatestValue) (cod, nh3, tp, doVal *float64, asOf *time.Time, complete bool) {
	if value, ok := values["cod"]; ok {
		v := value.Value
		cod = &v
	}
	if value, ok := values["nh3"]; ok {
		v := value.Value
		nh3 = &v
	}
	if value, ok := values["tp"]; ok {
		v := value.Value
		tp = &v
	}
	if value, ok := values["do"]; ok {
		v := value.Value
		doVal = &v
	}
	complete = cod != nil && nh3 != nil && tp != nil && doVal != nil
	if complete {
		earliest := values["cod"].AsOf
		for _, property := range []string{"nh3", "tp", "do"} {
			if values[property].AsOf.Before(earliest) {
				earliest = values[property].AsOf
			}
		}
		asOf = &earliest
	}
	return
}

func t29dr2MeasurementField(values map[string]t29dr2LatestValue, property string) gin.H {
	measurement, ok := values[property]
	if !ok {
		return gin.H{"value": nil, "source": "missing", "isDemo": false, "asOf": nil}
	}
	return gin.H{"value": measurement.Value, "source": "measured", "isDemo": false, "asOf": measurement.AsOf}
}

func t29dr2ReachRate(reach, measured int) any {
	if measured == 0 {
		return nil
	}
	return drRound2(float64(reach) / float64(measured) * 100)
}

// ---------- 迁移与幂等种子 ----------

func drOutfallExtMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrOutfallMeta{}, &DrBlackOdor{}); err != nil {
		log.Printf("[drainage-outfall] automigrate: %v", err)
		return
	}
	if !h.DemoSeedEnabled() {
		return
	}
	drSeedOutfallMetaIfEmpty(h)
	drSeedBlackOdorIfEmpty(h)
}

func drSeedOutfallMetaIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrOutfallMeta{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var outs []model.Outfall
	h.DB.Order("id").Find(&outs)
	if len(outs) == 0 {
		return
	}
	var cams []AICamera
	if h.DB.Migrator().HasTable(&AICamera{}) {
		h.DB.Where("location = ?", "排口").Order("id").Find(&cams)
	}
	camByPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		camByPlant[cm.PlantID] = append(camByPlant[cm.PlantID], cm)
	}
	owners := []string{"排水公司运维部", "区住建排水科", "属地街道河长办", "厂区环保管理组"}
	now := time.Now().Truncate(time.Minute)
	rows := make([]DrOutfallMeta, 0, len(outs))
	for i, o := range outs {
		roll := drHash01(uint64(o.ID) * 19)
		stage := "closed"
		switch {
		case o.DryFlow && roll < 0.55:
			stage = "monitored"
		case o.DryFlow:
			stage = "rectified"
		case roll < 0.08:
			stage = "pending"
		case roll < 0.22:
			stage = "investigated"
		case roll < 0.42:
			stage = "monitored"
		case roll < 0.65:
			stage = "rectified"
		default:
			stage = "closed"
		}
		if o.Kind == "plant" {
			stage = "closed"
		}
		dryFlowM3h := 0.0
		dryDur := 0.0
		estDaily := drRound2(float64(o.Diameter) * 0.18)
		if o.DryFlow {
			dryFlowM3h = drRound2(12 + drHash01(uint64(o.ID)*23)*48)
			dryDur = drRound2(3 + drHash01(uint64(o.ID)*29)*16)
			estDaily = drRound2(dryFlowM3h * dryDur)
		} else if o.Kind == "plant" {
			estDaily = drRound2(1800 + drHash01(uint64(o.ID)*31)*2400)
		}
		camCode := ""
		camName := ""
		camOn := false
		if o.DryFlow || o.Kind == "cso" || o.Kind == "plant" || i%6 == 0 {
			camCode = fmt.Sprintf("CAM-PK-%03d", o.ID)
			camName = o.Code + "排口视频"
			camOn = drHash01(uint64(o.ID)*37) > 0.07
			if cs := camByPlant[o.PlantID]; len(cs) > 0 {
				cm := cs[i%len(cs)]
				camCode = cm.Code
				camName = cm.Name
				camOn = cm.Online
			}
		}
		owner := owners[i%3]
		if o.Kind == "plant" {
			owner = owners[3]
		}
		rows = append(rows, DrOutfallMeta{
			PlantID:      o.PlantID,
			OutfallID:    o.ID,
			Stage:        stage,
			Owner:        owner,
			DryFlowM3h:   dryFlowM3h,
			DryDurationH: dryDur,
			EstDailyM3:   estDaily,
			CameraCode:   camCode,
			CameraName:   camName,
			CameraOnline: camOn,
			UpdatedAt:    now,
		})
	}
	h.DB.CreateInBatches(&rows, 200)
}

func drSeedBlackOdorIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrBlackOdor{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var secs []DrRiverSection
	h.DB.Order("id").Find(&secs)
	if len(secs) == 0 {
		return
	}
	now := time.Now().Truncate(time.Hour)
	suffixes := []string{"支浜段", "古河道", "内港", "河口支流"}
	rows := make([]DrBlackOdor, 0, len(secs))
	for i, s := range secs {
		trans := drRound2(36 + drHash01(uint64(s.ID)*11)*28)
		doVal := drRound2(4.2 + drHash01(uint64(s.ID)*13)*2.5)
		orp := drRound2(85 + drHash01(uint64(s.ID)*17)*90)
		nh3 := drRound2(0.8 + drHash01(uint64(s.ID)*19)*1.6)
		// 注入少部分轻度/重度风险水体样本
		switch i % 7 {
		case 1:
			trans, doVal, orp, nh3 = 18, 1.4, 15, 9.2
		case 4:
			trans, doVal, orp, nh3 = 21, 1.8, -45, 7.6
		case 6:
			trans, doVal, orp, nh3 = 8, 0.15, -225, 16.4
		}
		grade, factors := drBlackOdorGrade(trans, doVal, orp, nh3)
		rows = append(rows, DrBlackOdor{
			PlantID:        s.PlantID,
			SectionID:      s.ID,
			Code:           fmt.Sprintf("HC-%s", s.Code),
			WaterName:      s.River + suffixes[i%len(suffixes)],
			River:          s.River,
			Lng:            s.Lng + (drHash01(uint64(s.ID)*3)-0.5)*0.008,
			Lat:            s.Lat + (drHash01(uint64(s.ID)*5)-0.5)*0.006,
			TransparencyCm: trans,
			DO:             doVal,
			ORP:            orp,
			NH3:            nh3,
			Grade:          grade,
			TriggerFactors: strings.Join(factors, "；"),
			SampledAt:      now,
		})
	}
	h.DB.CreateInBatches(&rows, 100)
}

// ---------- 接口 1：GET /drainage/outfalls/overview-ext（O01-O05 全量态势）----------

func (h *H) drOutfallOverviewExt(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"funnel": gin.H{}, "dryFlow": gin.H{}, "video": gin.H{}, "sections": gin.H{}, "blackOdor": gin.H{}})
		return
	}
	// 1) O01 排查整治销号漏斗 + O02 旱天排水 + O03 视频水量
	var outs []model.Outfall
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&outs)
	outMap := make(map[uint]model.Outfall, len(outs))
	for _, o := range outs {
		outMap[o.ID] = o
	}
	var metas []DrOutfallMeta
	h.DB.Where("plant_id IN ?", ids).Find(&metas)
	metaMap := make(map[uint]DrOutfallMeta, len(metas))
	for _, m := range metas {
		metaMap[m.OutfallID] = m
	}

	// 漏斗累积口算：已排查 >= 已监测 >= 已整治 >= 已销号
	stageRank := map[string]int{"pending": 0, "investigated": 1, "monitored": 2, "rectified": 3, "closed": 4}
	totalOut := len(outs)
	var invCnt, monCnt, recCnt, cloCnt int
	ownerAgg := map[string][2]int{} // total, closed
	dryItems := []gin.H{}
	var dryEstTotal, totalDailyM3 float64
	var camBound, camOnline int
	outfallIDsInScope := outfallIDs(outs)
	now := time.Now()
	measuredOutfalls := h.t29dr2ReadLatest(ids, outfallIDsInScope, "outfall", "flow", "outfall_monitor", []string{"flow"}, now)
	realIOT := map[uint]bool{}
	for outfallID, values := range measuredOutfalls {
		if flow, ok := values["flow"]; ok && flow.Value > 0 {
			realIOT[outfallID] = true
		}
	}
	// 查当前 24h 累计雨量判断今日是否旱天（<1.0mm）
	keys, rain, _, rainQuality := h.drRainHourlyQuality(ids, 24)
	var rain24h float64
	for _, k := range keys {
		rain24h += rain[k]
	}
	isDryDay := rain24h < 1.0
	realAlarmCount, demoSampleCount := 0, 0
	if rainQuality.Source == "iot" && !rainQuality.Stale && isDryDay {
		realAlarmCount, demoSampleCount = drOutfallAlarmCounts(outs, realIOT)
	} else {
		// Seed rainfall cannot establish a dry-day alarm condition.
		for _, outfall := range outs {
			if outfall.DryFlow {
				demoSampleCount++
			}
		}
	}

	for _, o := range outs {
		m := metaMap[o.ID]
		rk := stageRank[m.Stage]
		if rk >= 1 {
			invCnt++
		}
		if rk >= 2 {
			monCnt++
		}
		if rk >= 3 {
			recCnt++
		}
		if rk >= 4 {
			cloCnt++
		}
		if m.Owner != "" {
			oa := ownerAgg[m.Owner]
			oa[0]++
			if m.Stage == "closed" {
				oa[1]++
			}
			ownerAgg[m.Owner] = oa
		}
		totalDailyM3 += m.EstDailyM3
		if m.CameraCode != "" {
			camBound++
			if m.CameraOnline {
				camOnline++
			}
		}
		if o.DryFlow || realIOT[o.ID] {
			flowMeasurement, measured := measuredOutfalls[o.ID]["flow"]
			source, isDemo := "estimated", true
			var flowValue, flowAsOf any
			if measured {
				source, isDemo = "estimated", true
				flowValue, flowAsOf = flowMeasurement.Value, flowMeasurement.AsOf
			} else {
				flowValue = nil
				flowAsOf = nil
				dryEstTotal += m.EstDailyM3
			}
			if len(dryItems) < 50 {
				dryItems = append(dryItems, gin.H{
					"id": o.ID, "code": o.Code, "kind": o.Kind, "river": o.River, "diameter": o.Diameter,
					"lng": o.Lng, "lat": o.Lat, "status": o.Status, "dryFlow": o.DryFlow, "stage": m.Stage, "owner": m.Owner,
					"dryFlowM3h": m.DryFlowM3h, "dryDurationH": m.DryDurationH, "estDailyM3": m.EstDailyM3,
					"cameraCode": m.CameraCode, "cameraOnline": m.CameraOnline,
					"source": source, "isDemo": isDemo, "asOf": m.UpdatedAt, "valid": false, "quality": gin.H{"status": source},
					"flow": gin.H{"value": flowValue, "source": map[bool]string{true: "measured", false: "missing"}[measured], "isDemo": false, "asOf": flowAsOf, "valid": measured},
				})
			}
		}
	}
	sort.Slice(dryItems, func(i, j int) bool {
		return dryItems[i]["estDailyM3"].(float64) > dryItems[j]["estDailyM3"].(float64)
	})
	ownersOut := []gin.H{}
	for k, v := range ownerAgg {
		ownersOut = append(ownersOut, gin.H{
			"owner": k, "total": v[0], "closed": v[1],
			"closeRate": drRound2(float64(v[1]) / math.Max(1, float64(v[0])) * 100),
		})
	}
	sort.Slice(ownersOut, func(i, j int) bool { return ownersOut[i]["total"].(int) > ownersOut[j]["total"].(int) })

	// 2) O04 河道断面按目标类（GB 3838 含 DO 四项）达标判定
	var secs []DrRiverSection
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&secs)
	sids := make([]uint, 0, len(secs))
	for _, s := range secs {
		sids = append(sids, s.ID)
	}
	sectionValues := h.t29dr2ReadLatest(ids, sids, "river", "quality", "river_section", []string{"cod", "nh3", "tp", "do"}, now)
	names := h.plantNames(ids)
	secList := make([]gin.H, 0, len(secs))
	secReach, measuredSections, unmeasuredSections := 0, 0, 0
	var sectionsAsOf *time.Time
	byTarget := map[string][3]int{} // total, measured, reach
	for _, s := range secs {
		cod, nh3, tp, doVal, asOf, measured := t29dr2SectionMeasurement(sectionValues[s.ID])
		var cls, className, reach, over any
		var reachValue bool
		if measured {
			clsValue, reaches, overFactors := drWaterClassGB3838(s.Target, *cod, *nh3, *tp, *doVal)
			cls, className, reach, over = clsValue, drClassName[clsValue], reaches, overFactors
			reachValue = reaches
			secReach++
			measuredSections++
			if sectionsAsOf == nil || asOf.Before(*sectionsAsOf) {
				sectionsAsOf = asOf
			}
		} else {
			over = []string{}
			unmeasuredSections++
		}
		tn := drClassName[s.Target]
		bt := byTarget[tn]
		bt[0]++
		if measured {
			bt[1]++
		}
		if measured && reachValue {
			bt[2]++
		}
		byTarget[tn] = bt
		secList = append(secList, gin.H{
			"id": s.ID, "code": s.Code, "river": s.River, "name": s.Name, "plant": names[s.PlantID],
			"lng": s.Lng, "lat": s.Lat, "target": s.Target, "targetName": tn,
			"targetLimits": drGB3838Limits(s.Target),
			"cls":          cls, "className": className, "reach": reach, "overFactors": over,
			"cod": cod, "nh3": nh3, "tp": tp, "do": doVal, "ts": asOf,
			"source": map[bool]string{true: "measured", false: "missing"}[measured], "isDemo": false, "asOf": asOf, "valid": measured,
		})
	}
	targetBreakdown := []gin.H{}
	for k, v := range byTarget {
		targetBreakdown = append(targetBreakdown, gin.H{"target": k, "total": v[0], "measured": v[1], "unmeasured": v[0] - v[1], "reach": v[2]})
	}

	// 3) O05 黑臭四指标清单
	var bos []DrBlackOdor
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&bos)
	boCnt := map[string]int{"none": 0, "mild": 0, "severe": 0}
	for _, b := range bos {
		boCnt[b.Grade]++
	}

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"funnel": gin.H{
			"total":        totalOut,
			"investigated": invCnt,
			"monitored":    monCnt,
			"rectified":    recCnt,
			"closed":       cloCnt,
			"closeRate":    drRound2(float64(cloCnt) / math.Max(1, float64(totalOut)) * 100),
			"stages": []gin.H{
				{"key": "total", "name": "建档总数", "n": totalOut, "pct": 100},
				{"key": "investigated", "name": "已排查", "n": invCnt, "pct": drRound2(float64(invCnt) / math.Max(1, float64(totalOut)) * 100)},
				{"key": "monitored", "name": "已监测", "n": monCnt, "pct": drRound2(float64(monCnt) / math.Max(1, float64(totalOut)) * 100)},
				{"key": "rectified", "name": "已整治", "n": recCnt, "pct": drRound2(float64(recCnt) / math.Max(1, float64(totalOut)) * 100)},
				{"key": "closed", "name": "已销号", "n": cloCnt, "pct": drRound2(float64(cloCnt) / math.Max(1, float64(totalOut)) * 100)},
			},
			"owners": ownersOut,
		},
		"dryFlow": gin.H{
			"rain24hMm":  drRound2(rain24h),
			"isDryDay":   isDryDay,
			"rule":       "24h 累计雨量 < 1.0 mm 判定为旱天；雨水口有持续出流即报异常（O02）",
			"count":      len(dryItems),
			"estDailyM3": drRound2(dryEstTotal),
			"items":      dryItems,
			"source":     "estimated", "isDemo": true, "asOf": time.Now(), "valid": false,
			"realAlarmCount": realAlarmCount, "demoSampleCount": demoSampleCount,
		},
		"video": gin.H{
			"boundCount":   camBound,
			"onlineCount":  camOnline,
			"onlineRate":   drRound2(float64(camOnline) / math.Max(1, float64(camBound)) * 100),
			"totalDailyM3": drRound2(totalDailyM3),
			"source":       "seed", "isDemo": true, "asOf": time.Now(), "valid": false,
		},
		"sections": gin.H{
			"standard":   "GB 3838-2002（按断面目标类同时判定 DO、COD、氨氮、总磷四项）",
			"total":      len(secList),
			"measured":   measuredSections,
			"unmeasured": unmeasuredSections,
			"reach":      secReach,
			"reachRate":  t29dr2ReachRate(secReach, measuredSections),
			"source":     map[bool]string{true: "measured", false: "missing"}[measuredSections > 0],
			"isDemo":     false,
			"asOf":       sectionsAsOf,
			"valid":      measuredSections > 0,
			"byTarget":   targetBreakdown,
			"list":       secList,
		},
		"blackOdor": gin.H{
			"standard": "住建部《城市黑臭水体整治工作指南》(2015)：透明度/DO/ORP/氨氮四指标",
			"total":    len(bos),
			"counts":   boCnt,
			"items":    bos,
		},
	})
}

// ---------- 接口 2：GET /drainage/outfalls/:id/detail（O01 整治进度 + O02 旱天 + O03 视频水量）----------

func (h *H) drOutfallDetail(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "排口不存在")
		return
	}
	var of model.Outfall
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&of).Error != nil {
		resp.Fail(c, 404, "排口不存在")
		return
	}
	var meta DrOutfallMeta
	h.DB.Where("outfall_id = ?", of.ID).First(&meta)
	if meta.ID > 0 {
		meta.Source = "seed"
		meta.IsDemo = true
		meta.AsOf = &meta.UpdatedAt
	}
	var pts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = ? AND target_id = ?", ids, "outfall", of.ID).Find(&pts)
	stageNames := map[string]string{"pending": "待排查", "investigated": "已排查", "monitored": "已监测", "rectified": "已整治", "closed": "已销号"}
	resp.OK(c, gin.H{
		"outfall":    of,
		"meta":       meta,
		"stageLabel": stageNames[meta.Stage],
		"points":     pts,
	})
}

// ---------- 接口 3：GET /drainage/rivers/sections/:id/trace（O06 断面→排口→管段→户逐级溯源 + X39 水质指纹）----------

func (h *H) drRiverSectionTrace(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "断面不存在")
		return
	}
	var sec DrRiverSection
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&sec).Error != nil {
		resp.Fail(c, 404, "断面不存在")
		return
	}
	now := time.Now()
	sectionValues := h.t29dr2ReadLatest(ids, []uint{sec.ID}, "river", "quality", "river_section", []string{"cod", "nh3", "tp", "do"}, now)[sec.ID]
	cod, nh3, tp, doVal, sectionAsOf, sectionMeasured := t29dr2SectionMeasurement(sectionValues)
	var className, reach any
	var over []string
	if sectionMeasured {
		classValue, reaches, overFactors := drWaterClassGB3838(sec.Target, *cod, *nh3, *tp, *doVal)
		className, reach, over = drClassName[classValue], reaches, overFactors
	} else {
		over = []string{}
	}

	// 1) 寻找同河道排口（优先同厂且同河道，其次权限范围内同河道，按晴天出流/距离排序）
	var outs []model.Outfall
	h.DB.Where("plant_id IN ? AND river = ?", ids, sec.River).Find(&outs)
	if len(outs) == 0 {
		h.DB.Where("plant_id = ?", sec.PlantID).Limit(20).Find(&outs)
	}
	type candOut struct {
		Outfall model.Outfall
		DistM   float64
		Score   float64
	}
	cands := make([]candOut, 0, len(outs))
	for _, o := range outs {
		d := drHaversineM(sec.Lng, sec.Lat, o.Lng, o.Lat)
		sc := 100000.0 / (d + 100.0)
		if o.Kind == "cso" {
			sc += 250
		}
		if o.Status != "normal" {
			sc += 120
		}
		cands = append(cands, candOut{Outfall: o, DistM: d, Score: sc})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if len(cands) > 5 {
		cands = cands[:5]
	}

	outList := make([]gin.H, 0, len(cands))
	for _, co := range cands {
		outList = append(outList, gin.H{
			"id": co.Outfall.ID, "code": co.Outfall.Code, "kind": co.Outfall.Kind,
			"dryFlow": co.Outfall.DryFlow, "status": co.Outfall.Status,
			"lng": co.Outfall.Lng, "lat": co.Outfall.Lat, "distM": drRound2(co.DistM),
			"source": "seed", "isDemo": true, "asOf": nil,
		})
	}

	// 2) 对头号嫌疑排口执行上游管段与排水户追溯
	var lines [][5]any
	var riverOutLink [2][2]float64
	var hhSuspects []gin.H
	var mainOutfall model.Outfall
	segCount, mhCount, hhTotal := 0, 0, 0
	var lengthKm float64

	if len(cands) > 0 {
		mainOutfall = cands[0].Outfall
		riverOutLink = [2][2]float64{{sec.Lng, sec.Lat}, {mainOutfall.Lng, mainOutfall.Lat}}
		seen := map[uint]bool{}
		mhs := []uint{}
		if mainOutfall.ManholeID > 0 {
			seen[mainOutfall.ManholeID] = true
			mhs = append(mhs, mainOutfall.ManholeID)
		}
		frontier := append([]uint(nil), mhs...)
		type segRow struct {
			ID                     uint
			UpID                   uint
			Kind                   string
			Diameter               int
			Length                 float64
			Lng1, Lat1, Lng2, Lat2 float64
		}
		for depth := 0; depth < 40 && len(frontier) > 0 && len(mhs) < 2000; depth++ {
			var ss []segRow
			h.DB.Model(&model.PipeSegment{}).Select("id, up_id, kind, diameter, length, lng1, lat1, lng2, lat2").
				Where("down_id IN ? AND plant_id IN ?", frontier, ids).Scan(&ss)
			frontier = frontier[:0:0]
			for _, s := range ss {
				segCount++
				lengthKm += s.Length / 1000.0
				if len(lines) < 600 {
					lines = append(lines, [5]any{s.ID, s.Kind, s.Diameter, depth, [4]float64{s.Lng1, s.Lat1, s.Lng2, s.Lat2}})
				}
				if s.UpID > 0 && !seen[s.UpID] {
					seen[s.UpID] = true
					mhs = append(mhs, s.UpID)
					frontier = append(frontier, s.UpID)
				}
			}
		}
		mhCount = len(mhs)
		var hhs []model.Household
		if len(mhs) > 0 {
			for i := 0; i < len(mhs); i += 900 {
				j := i + 900
				if j > len(mhs) {
					j = len(mhs)
				}
				var part []model.Household
				h.DB.Where("plant_id IN ? AND manhole_id IN ?", ids, mhs[i:j]).Find(&part)
				hhs = append(hhs, part...)
			}
		}
		if len(hhs) == 0 {
			// 若雨水排口无直连污水户，按邻近片区混接候选补充
			h.DB.Where("plant_id = ? AND zone_id = ?", mainOutfall.PlantID, mainOutfall.ZoneID).Order("daily_flow desc").Limit(12).Find(&hhs)
		}
		hhTotal = len(hhs)
		sort.Slice(hhs, func(i, j int) bool {
			wi := drIndW[hhs[i].Industry]
			wj := drIndW[hhs[j].Industry]
			if wi != wj {
				return wi > wj
			}
			return hhs[i].DailyFlow > hhs[j].DailyFlow
		})
		for i, hh := range hhs {
			if i >= 12 {
				break
			}
			hhSuspects = append(hhSuspects, gin.H{
				"id": hh.ID, "code": hh.Code, "name": hh.Name, "industry": hh.Industry,
				"level": hh.Level, "permit": hh.Permit, "risk": hh.Risk, "dailyFlow": hh.DailyFlow,
				"lng": hh.Lng, "lat": hh.Lat,
			})
		}
	}

	// 3) 水质指纹尚无独立实测输入，保留旧字段为空。
	var fpMatches []drFingerprintMatch

	// 四级沿程剖面（户 → 管段 → 排口 → 断面）
	profile := []gin.H{
		{"stage": "household", "label": "重点排水户汇水", "count": hhTotal, "cod": nil, "nh3": nil, "source": "missing", "isDemo": false, "asOf": nil},
		{"stage": "pipe", "label": "上游管网输送", "count": segCount, "cod": nil, "nh3": nil, "source": "missing", "isDemo": false, "asOf": nil},
		{"stage": "outfall", "label": "入河排口 " + mainOutfall.Code, "count": len(outList), "cod": nil, "nh3": nil, "source": "missing", "isDemo": false, "asOf": nil},
		{"stage": "section", "label": "考核断面 " + sec.Name, "count": 1, "cod": cod, "nh3": nh3, "source": map[bool]string{true: "measured", false: "missing"}[sectionMeasured], "isDemo": false, "asOf": sectionAsOf},
	}

	resp.OK(c, gin.H{
		"section": gin.H{
			"id": sec.ID, "code": sec.Code, "name": sec.Name, "river": sec.River,
			"lng": sec.Lng, "lat": sec.Lat, "target": drClassName[sec.Target],
			"className": className, "reach": reach, "overFactors": over,
			"cod": cod, "nh3": nh3, "tp": tp, "do": doVal,
			"measurements": gin.H{"cod": t29dr2MeasurementField(sectionValues, "cod"), "nh3": t29dr2MeasurementField(sectionValues, "nh3"), "tp": t29dr2MeasurementField(sectionValues, "tp"), "do": t29dr2MeasurementField(sectionValues, "do")},
			"source":       map[bool]string{true: "measured", false: "missing"}[sectionMeasured], "isDemo": false, "asOf": sectionAsOf, "valid": sectionMeasured,
		},
		"outfalls":           outList,
		"primaryOutfall":     mainOutfall,
		"riverOutfallLink":   riverOutLink,
		"segments":           segCount,
		"lengthKm":           drRound2(lengthKm),
		"manholes":           mhCount,
		"lines":              lines,
		"householdsTotal":    hhTotal,
		"suspects":           hhSuspects,
		"profile":            profile,
		"fingerprintMatches": fpMatches,
		"fingerprintSource":  "missing",
		"fingerprintIsDemo":  false,
		"fingerprintAsOf":    nil,
	})
}
