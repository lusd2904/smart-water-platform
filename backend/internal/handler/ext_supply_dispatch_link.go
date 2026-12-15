package handler

// ext_supply_dispatch_link.go 供水调度联动数据只读接口（T29-D7 / A02-6）。
// 同时返回：水厂出厂压力和流量、加压站状态、DMA 夜间最小流量及合法夜间用水、
// CJJ 92 漏损、出厂和管网水质超限，以及跨环节联动草稿建议（只读，不落库）。
// 沿用现有 supDmaMnf、calcCjj92（只调用不修改）；实时点位只读 iot_point_latest，
// 仅 source='mqtt' && q=0 && 未过期算 measured，缺测返回 null + source:"missing"。

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const t29d7DefaultLatestTTL = 15 * time.Minute

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/supply/dispatch/link", h.t29d7SupplyDispatchLink)
	})
}

// t29d7MetricVal 统一实时/估算指标值结构，遵循来源与缺测规范。
type t29d7MetricVal struct {
	Value     *float64   `json:"value"`
	Unit      string     `json:"unit"`
	Source    string     `json:"source"` // measured | estimated | seed | missing
	IsDemo    bool       `json:"isDemo"`
	AsOf      *time.Time `json:"asOf"`
	PointCode string     `json:"pointCode,omitempty"`
}

type t29d7IotLatestRow struct {
	PointID   int64      `gorm:"column:point_id"`
	PlantID   uint       `gorm:"column:plant_id"`
	PointCode string     `gorm:"column:point_code"`
	Value     *float64   `gorm:"column:value"`
	Q         int        `gorm:"column:q"`
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    *time.Time `gorm:"column:recv_ts"`
	Source    string     `gorm:"column:source"`
}

type t29d7BindTarget struct {
	TargetType string
	TargetID   uint
	PropCode   string
}

type t29d7IotLookup struct {
	byPlantCode map[string]t29d7IotLatestRow
	byCodeOnly  map[string]t29d7IotLatestRow
	boundCodes  map[t29d7BindTarget][]string
	sampleSec   map[string]int
}

func t29d7OrgPrefix(root string) string {
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return root + "%"
}

func t29d7HasPlant(ids []uint, id uint) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func t29d7Scope(sc *mw.Scope, plantID uint) func(*gorm.DB) *gorm.DB {
	ids := append([]uint(nil), sc.PlantIDs...)
	path := sc.Org.Path
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 || path == "" {
			return db.Where("1 = 0")
		}
		q := db.Where("plant_id IN ? AND org_path LIKE ?", ids, t29d7OrgPrefix(path))
		if plantID != 0 {
			q = q.Where("plant_id = ?", plantID)
		}
		return q
	}
}

func t29d7MissingVal(unit string) t29d7MetricVal {
	return t29d7MetricVal{
		Value:  nil,
		Unit:   unit,
		Source: "missing",
		IsDemo: false,
		AsOf:   nil,
	}
}

func t29d7EstimatedVal(v float64, unit string, decimals int, asOf *time.Time) t29d7MetricVal {
	r := supR(v, decimals)
	return t29d7MetricVal{
		Value:  &r,
		Unit:   unit,
		Source: "estimated",
		IsDemo: true,
		AsOf:   asOf,
	}
}

func t29d7MeasuredVal(v float64, unit string, decimals int, asOf *time.Time, pointCode string) t29d7MetricVal {
	r := supR(v, decimals)
	return t29d7MetricVal{
		Value:     &r,
		Unit:      unit,
		Source:    "measured",
		IsDemo:    false,
		AsOf:      asOf,
		PointCode: pointCode,
	}
}

// t29d7LoadIotLookup 原生 SQL 只读查询 iot_point_latest，并尽力加载 iot_device/iot_bind/iot_property。
// 任何表不存在或查询报错均静默降级为缺测，绝不返回 500。
func t29d7LoadIotLookup(db *gorm.DB, plantIDs []uint) *t29d7IotLookup {
	lk := &t29d7IotLookup{
		byPlantCode: map[string]t29d7IotLatestRow{},
		byCodeOnly:  map[string]t29d7IotLatestRow{},
		boundCodes:  map[t29d7BindTarget][]string{},
		sampleSec:   map[string]int{},
	}
	if db == nil || len(plantIDs) == 0 {
		return lk
	}

	var rows []t29d7IotLatestRow
	err := db.Raw(
		"SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source FROM iot_point_latest WHERE plant_id IN ?",
		plantIDs,
	).Scan(&rows).Error
	if err != nil {
		// 表不存在或查询失败时按缺测处理
		return lk
	}
	for _, r := range rows {
		if r.PointCode == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", r.PlantID, r.PointCode)
		lk.byPlantCode[key] = r
		if _, dup := lk.byCodeOnly[r.PointCode]; !dup {
			lk.byCodeOnly[r.PointCode] = r
		}
	}

	// 可选加载 iot_property / iot_device / iot_bind 获取点位绑定与采集周期
	type propRow struct {
		ProductKey string `gorm:"column:product_key"`
		Code       string `gorm:"column:code"`
		SampleSec  int    `gorm:"column:sample_sec"`
	}
	propSec := map[string]int{}
	var props []propRow
	if err := db.Raw("SELECT product_key, code, sample_sec FROM iot_property").Scan(&props).Error; err == nil {
		for _, p := range props {
			propSec[p.ProductKey+":"+p.Code] = p.SampleSec
		}
	}

	type devRow struct {
		IotCode    string `gorm:"column:iot_code"`
		ProductKey string `gorm:"column:product_key"`
		TargetType string `gorm:"column:target_type"`
		TargetID   uint   `gorm:"column:target_id"`
	}
	devMap := map[string]devRow{}
	var devs []devRow
	if err := db.Raw(
		"SELECT iot_code, product_key, target_type, target_id FROM iot_device WHERE plant_id IN ? AND target_type LIKE 'sup_%'",
		plantIDs,
	).Scan(&devs).Error; err == nil {
		for _, d := range devs {
			devMap[d.IotCode] = d
		}
	}

	type bindRow struct {
		IotCode    string `gorm:"column:iot_code"`
		ProductKey string `gorm:"column:product_key"`
		PropCode   string `gorm:"column:prop_code"`
		TargetCode string `gorm:"column:target_code"`
	}
	var binds []bindRow
	if len(devMap) > 0 {
		if err := db.Raw("SELECT iot_code, product_key, prop_code, target_code FROM iot_bind WHERE target = 'monitor'").Scan(&binds).Error; err == nil {
			for _, b := range binds {
				d, ok := devMap[b.IotCode]
				if !ok || b.TargetCode == "" {
					continue
				}
				tgt := t29d7BindTarget{TargetType: d.TargetType, TargetID: d.TargetID, PropCode: b.PropCode}
				lk.boundCodes[tgt] = append(lk.boundCodes[tgt], b.TargetCode)
				pk := b.ProductKey
				if pk == "" {
					pk = d.ProductKey
				}
				if sec := propSec[pk+":"+b.PropCode]; sec > 0 {
					if cur := lk.sampleSec[b.TargetCode]; sec > cur {
						lk.sampleSec[b.TargetCode] = sec
					}
				}
			}
		}
	}
	return lk
}

func (lk *t29d7IotLookup) candidates(targetType string, targetID uint, props []string, fallbacks []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(c string) {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, prop := range props {
		for _, c := range lk.boundCodes[t29d7BindTarget{TargetType: targetType, TargetID: targetID, PropCode: prop}] {
			add(c)
		}
	}
	for _, c := range fallbacks {
		add(c)
	}
	return out
}

func (lk *t29d7IotLookup) resolve(plantID uint, codes []string, unit string, decimals int, now time.Time) t29d7MetricVal {
	for _, code := range codes {
		r, ok := lk.byPlantCode[fmt.Sprintf("%d:%s", plantID, code)]
		if !ok {
			if rc, okCode := lk.byCodeOnly[code]; okCode && rc.PlantID == plantID {
				r = rc
				ok = true
			}
		}
		if !ok {
			continue
		}
		if r.Value == nil || math.IsNaN(*r.Value) || math.IsInf(*r.Value, 0) {
			continue
		}
		if r.Source != "mqtt" || r.Q != 0 || r.RecvTS == nil {
			continue
		}
		ttl := t29d7DefaultLatestTTL
		if sec := lk.sampleSec[code]; sec > 0 {
			if cand := time.Duration(sec) * 3 * time.Second; cand > ttl {
				ttl = cand
			}
		}
		if now.Sub(*r.RecvTS) > ttl {
			continue
		}
		asOf := r.DevTS
		if asOf == nil {
			asOf = r.RecvTS
		}
		return t29d7MeasuredVal(*r.Value, unit, decimals, asOf, code)
	}
	return t29d7MissingVal(unit)
}

func t29d7PtrFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func t29d7BuildDispatchLink(h *H, c *gin.Context, sc *mw.Scope) {
	if h.DB == nil {
		resp.Fail(c, 500, "数据库未初始化")
		return
	}
	if raw := strings.TrimSpace(c.GetHeader("X-Org-ID")); raw != "" {
		oid, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || uint(oid) != sc.Org.ID {
			resp.Fail(c, 403, "无权访问该组织")
			return
		}
	}

	var plantID uint
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || parsed == 0 {
			resp.Fail(c, 400, "plantId 参数错误")
			return
		}
		if !t29d7HasPlant(sc.PlantIDs, uint(parsed)) {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		plantID = uint(parsed)
	}

	var supPlantID uint
	if raw := strings.TrimSpace(c.Query("supPlantId")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || parsed == 0 {
			resp.Fail(c, 400, "supPlantId 参数错误")
			return
		}
		supPlantID = uint(parsed)
	}

	day := supToday().AddDate(0, 0, -1)
	if raw := strings.TrimSpace(c.Query("date")); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.Local)
		if err != nil {
			resp.Fail(c, 400, "date 格式应为 YYYY-MM-DD")
			return
		}
		day = parsed
	}

	now := time.Now()
	scope := t29d7Scope(sc, plantID)

	var plants []SupPlant
	if h.DB.Migrator().HasTable(&SupPlant{}) {
		pq := h.DB.Scopes(scope)
		if supPlantID != 0 {
			pq = pq.Where("id = ?", supPlantID)
		}
		pq.Order("id").Find(&plants)
	}
	if supPlantID != 0 && len(plants) == 0 {
		resp.Fail(c, 404, "水厂不存在或无权访问")
		return
	}

	var dmas []SupDma
	if h.DB.Migrator().HasTable(&SupDma{}) {
		dq := h.DB.Scopes(scope)
		if supPlantID != 0 {
			dq = dq.Where("sup_plant = ?", supPlantID)
		}
		dq.Order("id").Find(&dmas)
	}

	extMap := map[uint]SupDmaExt{}
	if h.DB.Migrator().HasTable(&SupDmaExt{}) {
		var exts []SupDmaExt
		h.DB.Scopes(scope).Find(&exts)
		for _, ex := range exts {
			extMap[ex.DmaID] = ex
		}
	}

	var phs []SupPumphouse
	if h.DB.Migrator().HasTable(&SupPumphouse{}) {
		h.DB.Scopes(scope).Order("id").Find(&phs)
	}

	var qps []SupQualityPoint
	if h.DB.Migrator().HasTable(&SupQualityPoint{}) {
		h.DB.Scopes(scope).Order("id").Find(&qps)
	}

	var labFails []SupPlantLabItem
	if h.DB.Migrator().HasTable(&SupPlantLabItem{}) {
		lq := h.DB.Scopes(scope).Where("pass = ?", false)
		if supPlantID != 0 {
			lq = lq.Where("sup_plant_id = ?", supPlantID)
		}
		lq.Order("sup_plant_id, id").Find(&labFails)
	}

	queryPlantIDs := append([]uint(nil), sc.PlantIDs...)
	if plantID != 0 {
		queryPlantIDs = []uint{plantID}
	}
	lk := t29d7LoadIotLookup(h.DB, queryPlantIDs)

	// ---------------- 1. 出厂及管网水质超限判定 ----------------
	factoryPoints := []gin.H{}
	networkPoints := []gin.H{}
	exceedances := []gin.H{}
	qualityAlerts := []gin.H{}

	var qMeasured, qFactoryMeasured, qNetworkMeasured int
	var qPass, qExceed, qFactoryPass, qNetworkPass int
	factoryQualByPlantID := map[uint]gin.H{}

	for _, q := range qps {
		clVal := lk.resolve(q.PlantID, lk.candidates("sup_quality", q.ID, []string{"cl"}, []string{fmt.Sprintf("IOTU%dcl", q.ID)}), "mg/L", 3, now)
		turbVal := lk.resolve(q.PlantID, lk.candidates("sup_quality", q.ID, []string{"turb"}, []string{fmt.Sprintf("IOTU%dtb", q.ID)}), "NTU", 2, now)
		phVal := lk.resolve(q.PlantID, lk.candidates("sup_quality", q.ID, []string{"ph"}, []string{fmt.Sprintf("IOTU%dph", q.ID)}), "", 2, now)

		hasMeasured := clVal.Source == "measured" || turbVal.Source == "measured" || phVal.Source == "measured"
		var issues []string
		if clVal.Source == "measured" && clVal.Value != nil && *clVal.Value < supClMin(q.Kind) {
			issues = append(issues, fmt.Sprintf("余氯不足(%.3f < %.2f mg/L)", *clVal.Value, supClMin(q.Kind)))
		}
		if turbVal.Source == "measured" && turbVal.Value != nil && *turbVal.Value > supTurbMax {
			issues = append(issues, fmt.Sprintf("浊度超标(%.2f > %.1f NTU)", *turbVal.Value, supTurbMax))
		}
		if phVal.Source == "measured" && phVal.Value != nil && (*phVal.Value < 6.5 || *phVal.Value > 8.5) {
			issues = append(issues, fmt.Sprintf("pH超限(%.2f)", *phVal.Value))
		}

		measuredStatus := "missing"
		var exceeded any = nil
		if hasMeasured {
			qMeasured++
			if len(issues) > 0 {
				measuredStatus = "exceed"
				exceeded = true
				qExceed++
			} else {
				measuredStatus = "pass"
				exceeded = false
				qPass++
			}
			if q.Kind == "factory" {
				qFactoryMeasured++
				if len(issues) == 0 {
					qFactoryPass++
				}
			} else {
				qNetworkMeasured++
				if len(issues) == 0 {
					qNetworkPass++
				}
			}
		}

		row := gin.H{
			"id":             q.ID,
			"code":           q.Code,
			"name":           q.Name,
			"kind":           q.Kind,
			"plantId":        q.PlantID,
			"cl":             clVal,
			"turb":           turbVal,
			"ph":             phVal,
			"clMin":          supClMin(q.Kind),
			"turbMax":        supTurbMax,
			"phRange":        []float64{6.5, 8.5},
			"measuredStatus": measuredStatus,
			"exceeded":       exceeded,
			"issues":         issues,
			"source":         t29d7MeasuredOrMissing(hasMeasured),
			"isDemo":         false,
		}
		if q.Kind == "factory" {
			factoryPoints = append(factoryPoints, row)
			if _, ok := factoryQualByPlantID[q.PlantID]; !ok || len(issues) > 0 {
				factoryQualByPlantID[q.PlantID] = row
			}
		} else {
			networkPoints = append(networkPoints, row)
		}

		if len(issues) > 0 {
			exc := gin.H{
				"pointId": q.ID,
				"code":    q.Code,
				"name":    q.Name,
				"kind":    q.Kind,
				"plantId": q.PlantID,
				"issues":  issues,
				"cl":      clVal,
				"turb":    turbVal,
				"ph":      phVal,
				"source":  "measured",
				"isDemo":  false,
			}
			exceedances = append(exceedances, exc)
			qualityAlerts = append(qualityAlerts, exc)
		}
	}

	labFailureRows := make([]gin.H, 0, len(labFails))
	for _, lf := range labFails {
		labFailureRows = append(labFailureRows, gin.H{
			"id":          lf.ID,
			"supPlantId":  lf.SupPlantID,
			"plantId":     lf.PlantID,
			"itemCode":    lf.ItemCode,
			"itemName":    lf.ItemName,
			"category":    lf.Category,
			"sourceType":  lf.SourceType,
			"value":       lf.Value,
			"unit":        lf.Unit,
			"limitText":   lf.LimitText,
			"sampledAt":   lf.SampledAt,
			"standardRef": lf.StandardRef,
			"source":      "seed",
			"isDemo":      true,
		})
	}

	qPassRate := t29d7MissingVal("%")
	if qMeasured > 0 {
		qPassRate = t29d7MeasuredVal(float64(qPass)/float64(qMeasured)*100, "%", 1, &now, "")
	}
	qFactoryPassRate := t29d7MissingVal("%")
	if qFactoryMeasured > 0 {
		qFactoryPassRate = t29d7MeasuredVal(float64(qFactoryPass)/float64(qFactoryMeasured)*100, "%", 1, &now, "")
	}
	qNetworkPassRate := t29d7MissingVal("%")
	if qNetworkMeasured > 0 {
		qNetworkPassRate = t29d7MeasuredVal(float64(qNetworkPass)/float64(qNetworkMeasured)*100, "%", 1, &now, "")
	}

	// ---------------- 2. DMA 夜间最小流量及合法夜间用水 + CJJ 92 漏损 ----------------
	dmasBySupPlant := map[uint][]SupDma{}
	dmaRows := make([]gin.H, 0, len(dmas))
	mnfAlerts := []gin.H{}
	dmaMeasuredByPlant := map[uint][]t29d7MetricVal{}
	dmaPressByPlant := map[uint][]float64{}
	var dmasMeasuredCount, dmaPressPassCount, dmaPressMeasuredCount int
	var dmasMnfSurgeCount, dmasCjj92FailCount int

	dayPtr := &day
	for _, d := range dmas {
		dmasBySupPlant[d.SupPlant] = append(dmasBySupPlant[d.SupPlant], d)
		ex := extMap[d.ID]
		supply, sales := supDmaDay(d, day)
		mnf := supDmaMnf(d, day)
		nightLegit := ex.NightLegitM3h + ex.NightBigUserM3h
		nightLegitBasis := "ext_night_legit"
		if nightLegit <= 0 {
			noLeak := d
			noLeak.Leak = 0
			nightLegit = supDmaMnf(noLeak, day)
			nightLegitBasis = "dma_no_leak_mnf_baseline"
		}
		netLeak := math.Max(0, mnf-nightLegit)
		mnfRatio := 0.0
		if supply > 0 {
			mnfRatio = mnf / (supply / 24.0) * 100
		}
		mnfLimit := ex.MnfRatioLimit
		if mnfLimit <= 0 {
			mnfLimit = 25.0
		}
		mnfSurge := mnfRatio > mnfLimit || (nightLegit > 0 && netLeak/nightLegit > 0.25)
		if mnfSurge {
			dmasMnfSurgeCount++
		}

		cjj := calcCjj92(
			supply, sales,
			ex.FreeAuthM3d, ex.FreeUnmeteredM3d,
			ex.ApparentMeterDiffMd, ex.ApparentEstimateMd,
			ex.CorrMeterPct, ex.CorrLenPct, ex.CorrPressPct, ex.CorrFrostPct,
		)
		if cjj.Grade == "未达标" {
			dmasCjj92FailCount++
		}

		liveFlow := lk.resolve(d.PlantID, lk.candidates("sup_dma", d.ID, []string{"flow"}, []string{
			fmt.Sprintf("IOTX%dfl", d.ID), fmt.Sprintf("IOTD%dfl", d.ID),
		}), "m³/h", 2, now)
		livePress := lk.resolve(d.PlantID, lk.candidates("sup_dma", d.ID, []string{"press"}, []string{
			fmt.Sprintf("IOTX%dpr", d.ID), fmt.Sprintf("IOTD%dpr", d.ID),
		}), "MPa", 3, now)
		liveNoise := lk.resolve(d.PlantID, lk.candidates("sup_dma", d.ID, []string{"noise"}, []string{
			fmt.Sprintf("IOTN%dn", d.ID),
		}), "dB", 1, now)

		if liveFlow.Source == "measured" || livePress.Source == "measured" {
			dmasMeasuredCount++
		}
		if liveFlow.Source == "measured" {
			dmaMeasuredByPlant[d.SupPlant] = append(dmaMeasuredByPlant[d.SupPlant], liveFlow)
		}
		var pressBelowMin any = nil
		if livePress.Source == "measured" && livePress.Value != nil {
			dmaPressMeasuredCount++
			below := *livePress.Value < supPressMin
			pressBelowMin = below
			if !below {
				dmaPressPassCount++
			}
			dmaPressByPlant[d.SupPlant] = append(dmaPressByPlant[d.SupPlant], *livePress.Value)
		}

		dmaRow := gin.H{
			"id":              d.ID,
			"code":            d.Code,
			"name":            d.Name,
			"grade":           d.Grade,
			"plantId":         d.PlantID,
			"supPlantId":      d.SupPlant,
			"users":           d.Users,
			"pipeKm":          d.PipeKm,
			"liveFlow":        liveFlow,
			"livePress":       livePress,
			"liveNoise":       liveNoise,
			"pressBelowMin":   pressBelowMin,
			"pressMinLimit":   supPressMin,
			"mnfM3h":          supR(mnf, 2),
			"nightLegitM3h":   supR(nightLegit, 2),
			"nightLegitBasis": nightLegitBasis,
			"netLeakM3h":      supR(netLeak, 2),
			"mnfRatioPct":     supR(mnfRatio, 1),
			"mnfLimitPct":     supR(mnfLimit, 1),
			"mnfSurge":        mnfSurge,
			"cjj92":           cjj,
			"modelSource":     "estimated",
			"isDemo":          true,
			"asOf":            dayPtr,
		}
		dmaRows = append(dmaRows, dmaRow)

		if mnfSurge || cjj.Grade == "未达标" {
			mnfAlerts = append(mnfAlerts, gin.H{
				"dmaId":         d.ID,
				"code":          d.Code,
				"name":          d.Name,
				"supPlantId":    d.SupPlant,
				"plantId":       d.PlantID,
				"mnfM3h":        supR(mnf, 2),
				"nightLegitM3h": supR(nightLegit, 2),
				"netLeakM3h":    supR(netLeak, 2),
				"mnfRatioPct":   supR(mnfRatio, 1),
				"mnfLimitPct":   supR(mnfLimit, 1),
				"mnfSurge":      mnfSurge,
				"cjj92RblPct":   cjj.RblPct,
				"cjj92Grade":    cjj.Grade,
				"source":        "estimated",
				"isDemo":        true,
				"asOf":          dayPtr,
			})
		}
	}

	cjj92GroupRes, cjj92GroupCorr := supCalcGroupCjj92(dmas, extMap, day)
	cjj92Group := gin.H{
		"result":     cjj92GroupRes,
		"correction": cjj92GroupCorr,
		"source":     "estimated",
		"isDemo":     true,
		"asOf":       dayPtr,
	}

	// ---------------- 3. 加压站（二供泵房）状态 ----------------
	boosterRows := make([]gin.H, 0, len(phs))
	boosterByPlant := map[uint][]gin.H{}
	var boosterMeasuredCount, boosterFaultSeedCount int
	for _, ph := range phs {
		outPress := lk.resolve(ph.PlantID, lk.candidates("sup_pumphouse", ph.ID, []string{"out_press", "press"}, []string{
			fmt.Sprintf("IOTK%dpr", ph.ID), fmt.Sprintf("IOTK%dop", ph.ID),
		}), "MPa", 3, now)
		inPress := lk.resolve(ph.PlantID, lk.candidates("sup_pumphouse", ph.ID, []string{"in_press"}, []string{
			fmt.Sprintf("IOTK%dip", ph.ID),
		}), "MPa", 3, now)
		tankLevel := lk.resolve(ph.PlantID, lk.candidates("sup_pumphouse", ph.ID, []string{"level", "tank_level"}, []string{
			fmt.Sprintf("IOTK%dlv", ph.ID),
		}), "%", 1, now)
		cl := lk.resolve(ph.PlantID, lk.candidates("sup_pumphouse", ph.ID, []string{"cl"}, []string{
			fmt.Sprintf("IOTK%dcl", ph.ID),
		}), "mg/L", 3, now)
		turb := lk.resolve(ph.PlantID, lk.candidates("sup_pumphouse", ph.ID, []string{"turb"}, []string{
			fmt.Sprintf("IOTK%dtb", ph.ID),
		}), "NTU", 2, now)

		if outPress.Source == "measured" || inPress.Source == "measured" || tankLevel.Source == "measured" || cl.Source == "measured" {
			boosterMeasuredCount++
		}
		if ph.Status == "fault" {
			boosterFaultSeedCount++
		}

		var pressDiff any = nil
		if outPress.Source == "measured" && outPress.Value != nil {
			pressDiff = supR(*outPress.Value-ph.SetP, 3)
		}
		cleanDays, cleanOverdue := supCleanOverdue(ph.LastClean, now)
		row := gin.H{
			"id":               ph.ID,
			"code":             ph.Code,
			"name":             ph.Name,
			"plantId":          ph.PlantID,
			"mode":             ph.Mode,
			"households":       ph.Households,
			"status":           ph.Status,
			"statusSource":     "seed",
			"isDemo":           true,
			"setPressMPa":      ph.SetP,
			"designInPressMPa": ph.InP,
			"pressDiffMPa":     pressDiff,
			"door":             ph.Door,
			"lastClean":        ph.LastClean,
			"cleanDays":        cleanDays,
			"cleanOverdue":     cleanOverdue,
			"outPress":         outPress,
			"inPress":          inPress,
			"tankLevel":        tankLevel,
			"cl":               cl,
			"turb":             turb,
		}
		boosterRows = append(boosterRows, row)
		boosterByPlant[ph.PlantID] = append(boosterByPlant[ph.PlantID], row)
	}

	// ---------------- 4. 水厂出厂压力和流量 + 联动比对 ----------------
	plantRows := make([]gin.H, 0, len(plants))
	pressureComparisons := make([]gin.H, 0, len(plants))
	suggestions := []gin.H{}
	var plantsMeasuredPressCount, plantsMeasuredFlowCount int

	for _, p := range plants {
		outPress := lk.resolve(p.PlantID, lk.candidates("sup_plant", p.ID, []string{"out_press", "press"}, []string{
			fmt.Sprintf("IOTP%dpr", p.ID),
		}), "MPa", 3, now)
		outFlow := lk.resolve(p.PlantID, lk.candidates("sup_plant", p.ID, []string{"out_flow", "flow"}, []string{
			fmt.Sprintf("IOTP%dfl", p.ID),
		}), "m³/h", 1, now)
		clearLevel := lk.resolve(p.PlantID, lk.candidates("sup_plant", p.ID, []string{"clear_level"}, []string{
			fmt.Sprintf("IOTP%dlv", p.ID),
		}), "m", 2, now)
		pumpFreq := lk.resolve(p.PlantID, lk.candidates("sup_plant", p.ID, []string{"pump_freq"}, []string{
			fmt.Sprintf("IOTP%dfq", p.ID),
		}), "Hz", 1, now)

		if outPress.Source == "measured" {
			plantsMeasuredPressCount++
		}
		if outFlow.Source == "measured" {
			plantsMeasuredFlowCount++
		}

		modelFlow := t29d7MissingVal("m³/h")
		if ds := dmasBySupPlant[p.ID]; len(ds) > 0 {
			var modelFlowSum float64
			for _, d := range ds {
				modelFlowSum += supDmaFlow(d, now)
			}
			modelFlow = t29d7EstimatedVal(modelFlowSum, "m³/h", 1, &now)
		}

		dmaFlows := dmaMeasuredByPlant[p.ID]
		dmaFlowSum := t29d7MissingVal("m³/h")
		if len(dmaFlows) > 0 {
			var sum float64
			var latest *time.Time
			for _, mv := range dmaFlows {
				if mv.Value != nil {
					sum += *mv.Value
				}
				if mv.AsOf != nil && (latest == nil || mv.AsOf.After(*latest)) {
					latest = mv.AsOf
				}
			}
			r := supR(sum, 1)
			dmaFlowSum = t29d7MetricVal{
				Value:  &r,
				Unit:   "m³/h",
				Source: "measured",
				IsDemo: false,
				AsOf:   latest,
			}
		}

		var minDmaPress any = nil
		if ps := dmaPressByPlant[p.ID]; len(ps) > 0 {
			minV := ps[0]
			for _, x := range ps[1:] {
				if x < minV {
					minV = x
				}
			}
			minDmaPress = supR(minV, 3)
		}

		var pressDevFromSet any = nil
		if outPress.Source == "measured" && outPress.Value != nil {
			pressDevFromSet = supR(*outPress.Value-p.OutPress, 3)
		}

		plantBoosters := boosterByPlant[p.PlantID]
		faultBoosters := 0
		for _, br := range plantBoosters {
			if br["status"] == "fault" {
				faultBoosters++
			}
		}

		plantRows = append(plantRows, gin.H{
			"id":                   p.ID,
			"code":                 p.Code,
			"name":                 p.Name,
			"plantId":              p.PlantID,
			"outPress":             outPress,
			"outFlow":              outFlow,
			"clearTankLevel":       clearLevel,
			"pumpFreq":             pumpFreq,
			"dmaMeasuredFlowCount": len(dmaFlows),
			"dmaTotalCount":        len(dmasBySupPlant[p.ID]),
			"dmaMeasuredFlowSum":   dmaFlowSum,
			"modelOutFlow":         modelFlow,
			"setOutPressMPa":       p.OutPress,
			"pressDevFromSetMPa":   pressDevFromSet,
			"designCapacityM3d":    supR(p.Capacity*1e4, 0),
			"designCapacityM3h":    supR(p.Capacity*1e4/24.0, 1),
			"pumpsTotal":           p.Pumps,
			"pumpsOn":              p.PumpsOn,
			"pumpsConfigSource":    "seed",
			"factoryQuality":       factoryQualByPlantID[p.PlantID],
			"boosterCount":         len(plantBoosters),
			"boosterFaultCount":    faultBoosters,
		})

		compStatus := "missing"
		if minVal, ok := minDmaPress.(float64); ok {
			if minVal < supPressMin {
				compStatus = "low_pressure"
				suggestions = append(suggestions, gin.H{
					"level":       "yellow",
					"draftType":   "dispatch_order",
					"basisSource": "measured",
					"isDemo":      false,
					"conclusion":  fmt.Sprintf("%s 下游实测最不利点压力 %.3f MPa 低于下限 %.2f MPa", p.Name, minVal, supPressMin),
					"evidence":    fmt.Sprintf("水厂出厂压力设定 %.2f MPa，实测出厂压力 %v", p.OutPress, t29d7PtrFloat(outPress.Value)),
					"action":      "建议适度抬升水厂出厂压力设定 +0.02 MPa，并核查下游加压站进水压力",
					"draftPayload": gin.H{
						"reason": "下游实测最不利点压力低于服务下限",
						"fromAi": true,
						"targets": []gin.H{{
							"type":    "plant",
							"id":      p.ID,
							"name":    p.Name,
							"command": fmt.Sprintf("出厂压力设定由 %.2f 提升至 %.2f MPa", p.OutPress, p.OutPress+0.02),
						}},
					},
				})
			} else {
				compStatus = "normal"
			}
		} else if outPress.Source == "measured" {
			compStatus = "plant_only"
		}

		pressureComparisons = append(pressureComparisons, gin.H{
			"supPlantId":             p.ID,
			"plantId":                p.PlantID,
			"plantName":              p.Name,
			"measuredOutPressMPa":    outPress,
			"setOutPressMPa":         p.OutPress,
			"minMeasuredDmaPressMPa": minDmaPress,
			"servicePressMinMPa":     supPressMin,
			"boosterCount":           len(plantBoosters),
			"boosterFaultSeedCount":  faultBoosters,
			"comparisonStatus":       compStatus,
		})
	}

	// ---------------- 5. 联动草稿建议汇总 ----------------
	// 5.1 实测水质超限 -> 调度/排查草稿（非演示，基于实测事实）
	for _, qa := range qualityAlerts {
		issues, _ := qa["issues"].([]string)
		kind, _ := qa["kind"].(string)
		ptName, _ := qa["name"].(string)
		pid, _ := qa["plantId"].(uint)
		action := "建议开展管网节点排查、阀门冲洗及加压站二次补氯核查"
		targetType := "plant"
		var targetID uint
		targetName := ptName
		for _, p := range plants {
			if p.PlantID == pid {
				targetID = p.ID
				targetName = p.Name
				break
			}
		}
		if kind == "factory" {
			action = "建议立即核查水厂出厂加氯投加量、滤池出水浊度及清水池消毒接触时间"
		}
		suggestions = append(suggestions, gin.H{
			"level":       "orange",
			"draftType":   "dispatch_order",
			"basisSource": "measured",
			"isDemo":      false,
			"conclusion":  fmt.Sprintf("%s 实测水质超限：%s", ptName, strings.Join(issues, "；")),
			"evidence":    fmt.Sprintf("点位类型 %s，实测触发 GB 5749-2022 限值告警", kind),
			"action":      action,
			"draftPayload": gin.H{
				"reason": fmt.Sprintf("%s 实测水质超限联动处置", ptName),
				"fromAi": true,
				"targets": []gin.H{{
					"type":    targetType,
					"id":      targetID,
					"name":    targetName,
					"command": action,
				}},
			},
		})
	}

	// 5.2 MNF 突增 / CJJ 92 未达标 -> 漏损工单草稿（标明 isDemo:true / estimated）
	for _, ma := range mnfAlerts {
		dmaName, _ := ma["name"].(string)
		dmaID, _ := ma["dmaId"].(uint)
		netLeak, _ := ma["netLeakM3h"].(float64)
		rblPct, _ := ma["cjj92RblPct"].(float64)
		grade, _ := ma["cjj92Grade"].(string)
		mnfVal, _ := ma["mnfM3h"].(float64)
		legitVal, _ := ma["nightLegitM3h"].(float64)
		suggestions = append(suggestions, gin.H{
			"level":       "yellow",
			"draftType":   "leak_order",
			"basisSource": "estimated",
			"isDemo":      true,
			"conclusion":  fmt.Sprintf("%s 夜间净漏失 %.1f m³/h，CJJ 92 修正漏损率 %.2f%%（%s）", dmaName, netLeak, rblPct, grade),
			"evidence":    fmt.Sprintf("MNF %.1f m³/h − 合法夜间用水 %.1f m³/h（模型估算口径）", mnfVal, legitVal),
			"action":      "建议下发夜间听漏与 DMA 分区检漏工单草稿",
			"draftPayload": gin.H{
				"dmaId":    dmaID,
				"dmaName":  dmaName,
				"kind":     "暗漏",
				"loss":     supR(math.Max(1, netLeak*0.6), 1),
				"source":   "夜间流量分析",
				"location": dmaName + " 主干管段",
			},
		})
	}

	// 5.3 加压站故障台账 -> 调度草稿（标明 isDemo:true / seed）
	for _, br := range boosterRows {
		if br["status"] == "fault" {
			phID, _ := br["id"].(uint)
			phName, _ := br["name"].(string)
			hh, _ := br["households"].(int)
			suggestions = append(suggestions, gin.H{
				"level":       "orange",
				"draftType":   "dispatch_order",
				"basisSource": "seed",
				"isDemo":      true,
				"conclusion":  fmt.Sprintf("%s 泵组故障（台账状态），影响 %d 户", phName, hh),
				"evidence":    fmt.Sprintf("设定压力 %.2f MPa（台账演示状态）", br["setPressMPa"]),
				"action":      "建议切换备用泵组运行并安排现场抢修",
				"draftPayload": gin.H{
					"reason": phName + " 泵组故障应急切泵",
					"fromAi": true,
					"targets": []gin.H{{
						"type":    "pumphouse",
						"id":      phID,
						"name":    phName,
						"command": "切换备用泵组运行，核查进水与出水压力",
					}},
				},
			})
		}
	}

	sort.SliceStable(suggestions, func(i, j int) bool {
		di, _ := suggestions[i]["isDemo"].(bool)
		dj, _ := suggestions[j]["isDemo"].(bool)
		return !di && dj
	})

	dmaPressRate := t29d7MissingVal("%")
	if dmaPressMeasuredCount > 0 {
		dmaPressRate = t29d7MeasuredVal(float64(dmaPressPassCount)/float64(dmaPressMeasuredCount)*100, "%", 1, &now, "")
	}

	resp.OK(c, gin.H{
		"readOnly": true,
		"date":     day.Format("2006-01-02"),
		"asOf":     now,
		"summary": gin.H{
			"plantsCount":                len(plants),
			"plantsMeasuredPressCount":   plantsMeasuredPressCount,
			"plantsMeasuredFlowCount":    plantsMeasuredFlowCount,
			"boosterCount":               len(phs),
			"boosterMeasuredCount":       boosterMeasuredCount,
			"boosterFaultSeedCount":      boosterFaultSeedCount,
			"dmasCount":                  len(dmas),
			"dmasMeasuredCount":          dmasMeasuredCount,
			"dmasMnfSurgeCount":          dmasMnfSurgeCount,
			"dmasCjj92FailCount":         dmasCjj92FailCount,
			"qualityPointsCount":         len(qps),
			"qualityMeasuredCount":       qMeasured,
			"qualityMeasuredExceedCount": qExceed,
			"measuredQualityPassRate":    qPassRate,
			"measuredDmaPressPassRate":   dmaPressRate,
		},
		"plants":          plantRows,
		"boosterStations": boosterRows,
		"dmas":            dmaRows,
		"cjj92Group":      cjj92Group,
		"quality": gin.H{
			"summary": gin.H{
				"totalPoints":             len(qps),
				"factoryTotal":            len(factoryPoints),
				"networkTotal":            len(networkPoints),
				"measuredPoints":          qMeasured,
				"measuredFactoryPoints":   qFactoryMeasured,
				"measuredNetworkPoints":   qNetworkMeasured,
				"measuredPassCount":       qPass,
				"measuredExceedCount":     qExceed,
				"measuredPassRate":        qPassRate,
				"factoryMeasuredPassRate": qFactoryPassRate,
				"networkMeasuredPassRate": qNetworkPassRate,
			},
			"factoryPoints": factoryPoints,
			"networkPoints": networkPoints,
			"exceedances":   exceedances,
			"labFailures":   labFailureRows,
		},
		"linkage": gin.H{
			"pressureComparisons": pressureComparisons,
			"mnfAlerts":           mnfAlerts,
			"qualityAlerts":       qualityAlerts,
			"suggestions":         suggestions,
		},
	})
}

func (h *H) t29d7SupplyDispatchLink(c *gin.Context) {
	sc := mw.Get(c)
	t29d7BuildDispatchLink(h, c, sc)
}

func t29d7MeasuredOrMissing(ok bool) string {
	if ok {
		return "measured"
	}
	return "missing"
}
