package handler

// ext_drainage_flood.go 排水防汛排涝扩展接口（T25 第 2b 批）：
// 覆盖 F01(标准降雨等级 GB/T 28592-2012)、F02(易涝点分级/一点一策/视频)、F03(内涝网格推演)、
// F04(雷达短临格点)、F05(雨前预排空)、F06(布防签到)、F07(积水事件闭环)、
// X36(易涝点与周边窨井液位超前关联)、X41(台风路径叠加)，以及补齐 dr_flood_launches 演示场次。
// 同时提供供第 4 批水利联排(Y10)直接消费的 GET /drainage/flood/waterlog 与 h.drWaterlogSnapshot。

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type t29dr3GridResult struct {
	Source             string     `json:"source"`
	IsDemo             bool       `json:"isDemo"`
	AsOf               *time.Time `json:"asOf"`
	ResolutionM        *float64   `json:"resolutionM"`
	Degraded           bool       `json:"degraded"`
	DegradationReason  string     `json:"degradationReason"`
	Zones              []gin.H    `json:"zones"`
	Cells              []gin.H    `json:"cells"`
	RunID              string     `json:"runId"`
	Calibrated         bool       `json:"calibrated"`
	CanTriggerRealPlan bool       `json:"canTriggerRealPlan"`
}

// 离线模型适配器的结果契约；启动仅建空表，不生成结果，不读取预报表或规则表。
type t29dr3GridRecord struct {
	ID          uint   `gorm:"primaryKey"`
	PlantID     uint   `gorm:"uniqueIndex:t29dr3_grid_run"`
	RunID       string `gorm:"size:64;uniqueIndex:t29dr3_grid_run"`
	RainMm      float64
	Hours       float64
	Source      string `gorm:"size:16"`
	IsDemo      bool
	AsOf        time.Time
	ResolutionM float64
	Degraded    bool
	Calibrated  bool
	CellsJSON   string `gorm:"type:text"`
}

func (h *H) t29dr3ReadGrid(ids []uint, rain, hours float64, runID string) t29dr3GridResult {
	missing := t29dr3MissingGridResult()
	if len(ids) == 0 || !t29dr3Finite(rain) || !t29dr3Finite(hours) || rain <= 0 || hours <= 0 {
		return missing
	}
	if runID == "" {
		var newest t29dr3GridRecord
		if h.DB.Table("dr_flood_grid_results_t29dr3").Where("plant_id IN ? AND rain_mm = ? AND hours = ?", ids, rain, hours).
			Order("as_of desc, id desc").First(&newest).Error != nil {
			return missing
		}
		runID = newest.RunID
	}
	if runID == "" {
		return missing
	}
	var rows []t29dr3GridRecord
	if h.DB.Table("dr_flood_grid_results_t29dr3").Where("plant_id IN ? AND run_id = ?", ids, runID).Order("plant_id").Find(&rows).Error != nil {
		return missing
	}
	result := t29dr3GridResult{RunID: runID, Source: "measured", Calibrated: true, Cells: []gin.H{}, Zones: []gin.H{}}
	covered := map[uint]bool{}
	zoneDepths := map[uint]float64{}
	var zones []model.DrainZone
	if h.DB.Where("plant_id IN ?", ids).Find(&zones).Error != nil {
		return missing
	}
	zonePlants := map[uint]uint{}
	for _, z := range zones {
		zonePlants[z.ID] = z.PlantID
	}
	now := time.Now()
	for _, row := range rows {
		if row.Source != "measured" && row.Source != "estimated" && row.Source != "seed" {
			return missing
		}
		if row.AsOf.IsZero() || row.ResolutionM <= 0 || !t29dr3Finite(row.ResolutionM*row.ResolutionM) {
			return missing
		}
		if row.RainMm != rain || row.Hours != hours {
			return missing
		}
		var cells []gin.H
		if json.Unmarshal([]byte(row.CellsJSON), &cells) != nil || len(cells) == 0 {
			return missing
		}
		for cellIndex, cell := range cells {
			lng, lngOK := cell["lng"].(float64)
			lat, latOK := cell["lat"].(float64)
			depth, depthOK := cell["depthCm"].(float64)
			zone, zoneOK := cell["zoneId"].(float64)
			if !lngOK || !latOK || !depthOK || !zoneOK || zone != math.Trunc(zone) ||
				zone < 1 || zone > 9007199254740991 || zonePlants[uint(zone)] != row.PlantID ||
				!t29dr3Finite(lng) || !t29dr3Finite(lat) || !t29dr3Finite(depth*100) ||
				lng < -180 || lng > 180 || lat < -90 || lat > 90 || depth < 0 {
				return missing
			}
			// 只输出契约字段，适配器的额外厂站标签不得穿透响应。
			cell = gin.H{"id": fmt.Sprintf("%s-%d-%d", runID, row.PlantID, cellIndex), "zoneId": zone, "lng": lng, "lat": lat, "depthCm": depth}
			cell["plantId"], cell["source"], cell["isDemo"], cell["asOf"] = row.PlantID, row.Source, row.IsDemo || row.Source == "seed", row.AsOf
			cell["level"] = drDepthLevel(depth)
			cell["resolutionM"] = row.ResolutionM
			cell["dLng"] = row.ResolutionM / (2 * 111320 * math.Max(0.01, math.Cos(lat*math.Pi/180)))
			cell["dLat"] = row.ResolutionM / (2 * 111320)
			result.Cells = append(result.Cells, cell)
			zoneDepths[uint(zone)] = math.Max(zoneDepths[uint(zone)], depth)
		}
		covered[row.PlantID] = true
		if result.AsOf == nil || row.AsOf.Before(*result.AsOf) {
			asOf := row.AsOf
			result.AsOf = &asOf
		}
		if result.ResolutionM == nil || row.ResolutionM > *result.ResolutionM {
			resolution := row.ResolutionM
			result.ResolutionM = &resolution
		}
		if row.Source == "seed" || result.Source == "seed" {
			result.Source = "seed"
		} else if row.Source == "estimated" {
			result.Source = "estimated"
		}
		result.IsDemo = result.IsDemo || row.IsDemo || row.Source == "seed"
		result.Degraded = result.Degraded || row.Degraded || row.AsOf.After(now) || now.Sub(row.AsOf) > 15*time.Minute
		result.Calibrated = result.Calibrated && row.Calibrated
	}
	for _, id := range ids {
		if !covered[id] {
			return missing
		}
	}
	result.CanTriggerRealPlan = result.Source == "measured" && !result.IsDemo && !result.Degraded && result.Calibrated
	if !result.CanTriggerRealPlan {
		result.Degraded = true
		result.DegradationReason = "网格含演示、估算、过期、未校准或降级结果，仅供研判建议"
	}
	for _, z := range zones {
		if depth, ok := zoneDepths[z.ID]; ok {
			level := "低"
			if depth > 27 {
				level = "高"
			} else if depth > 15 {
				level = "中"
			}
			result.Zones = append(result.Zones, gin.H{"zoneId": z.ID, "zoneName": z.Name, "plantId": z.PlantID,
				"lng": z.Lng, "lat": z.Lat, "maxDepth": depth, "level": level, "source": result.Source, "isDemo": result.IsDemo, "asOf": result.AsOf})
		}
	}
	return result
}

func t29dr3Finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func t29dr3EstimatedDemoGridResult(asOf time.Time, zones, cells []gin.H) t29dr3GridResult {
	resolutionM := 120.0
	for _, items := range [][]gin.H{zones, cells} {
		for _, item := range items {
			item["source"], item["isDemo"], item["asOf"] = "estimated", true, asOf
			item["resolutionM"], item["degraded"] = resolutionM, true
		}
	}
	return t29dr3GridResult{
		Source:            "estimated",
		IsDemo:            true,
		AsOf:              &asOf,
		ResolutionM:       &resolutionM,
		Degraded:          true,
		DegradationReason: "当前仅有规则代理演示输出，缺少经校准的水动力网格结果",
		Zones:             zones,
		Cells:             cells,
	}
}

func t29dr3MissingGridResult() t29dr3GridResult {
	return t29dr3GridResult{
		Source:            "missing",
		Degraded:          true,
		DegradationReason: "当前范围没有可用的网格结果",
		Zones:             []gin.H{},
		Cells:             []gin.H{},
	}
}

type t29dr3LaunchEvidence struct {
	ID      uint   `gorm:"primaryKey"`
	Batch   string `gorm:"size:64;uniqueIndex:t29dr3_launch_scope"`
	PlantID uint   `gorm:"uniqueIndex:t29dr3_launch_scope"`
	RunID   string `gorm:"size:64"`
	IsDemo  bool
	RainMm  float64
	Hours   float64
	AsOf    time.Time
}

// 坐标只属于一次人工签到事件，不代表连续定位；演示布防的签到始终保留 isDemo。
type t29dr3CheckIn struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	PlantID  uint      `gorm:"index" json:"plantId"`
	DeployID uint      `gorm:"index" json:"deployId"`
	EventID  uint      `json:"eventId"`
	Qty      float64   `json:"qty"`
	Lng      *float64  `json:"lng"`
	Lat      *float64  `json:"lat"`
	Source   string    `gorm:"size:16" json:"source"`
	IsDemo   bool      `json:"isDemo"`
	AsOf     time.Time `json:"asOf"`
	UserID   uint      `json:"userId"`
}

func t29dr3LegacyLaunchNotice(c *gin.Context) {
	resp.Fail(c, 410, "防汛预案写操作已迁移，请使用 /api/biz/drainage/flood/launches；驾驶舱仅提供研判建议")
}

func (h *H) t29dr3RegisterBizFlood(a *gin.RouterGroup) {
	g := a.Group("/biz/drainage/flood", h.bizAudit(), h.bizLoad(), bizMenuGuard("safety"))
	bizR(g, "GET", "/launches", "防汛启动单列表", h.t29dr3BizFloodLaunches)
	bizR(g, "POST", "/launches", "防汛启动草稿", bizNeed(t29fluFloodPermission), h.t29dr3BizFloodLaunch)
	bizR(g, "PATCH", "/launches/:batch", "防汛确认撤销解除", h.t29dr3BizFloodLaunchUpdate)
	bizR(g, "POST", "/deploys/:id/check-in", "防汛队伍事件签到", bizNeed(t29fluFloodPermission), h.t29dr3FloodCheckIn)
}

func (h *H) t29dr3BizFloodLaunch(c *gin.Context) {
	var in struct {
		Level     int     `json:"level"`
		Reason    string  `json:"reason"`
		GridRunID string  `json:"gridRunId"`
		RainMm    float64 `json:"rainMm"`
		Hours     float64 `json:"hours"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Level < 1 || in.Level > 4 || strings.TrimSpace(in.Reason) == "" || utf8.RuneCountInString(in.Reason) > 255 || len(in.GridRunID) > 64 ||
		in.RainMm <= 0 || in.RainMm > 300 || in.Hours <= 0 || in.Hours > 24 {
		resp.Fail(c, 400, "预案等级或原因非法")
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.GridRunID = strings.TrimSpace(in.GridRunID)
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前范围没有可办理的厂站")
		return
	}
	grid := h.t29dr3ReadGrid(ids, in.RainMm, in.Hours, in.GridRunID)
	if !grid.CanTriggerRealPlan {
		resp.Fail(c, 409, "网格缺失或降级，不能创建真实预案启动单")
		return
	}
	batch := "YA" + time.Now().Format("060102150405.000000000")
	issuer := drUserName(h, c)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			row := DrFloodLaunch{Batch: batch, PlantID: id, Level: in.Level, Reason: in.Reason, Issuer: issuer, Status: "draft"}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if err := tx.Table("dr_flood_launch_evidence_t29dr3").Create(&t29dr3LaunchEvidence{Batch: batch, PlantID: id, RunID: grid.RunID, RainMm: in.RainMm, Hours: in.Hours, AsOf: *grid.AsOf}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, "启动草稿保存失败")
		return
	}
	resp.OK(c, gin.H{"batch": batch, "plants": len(ids), "status": "draft", "source": grid.Source,
		"isDemo": false, "asOf": grid.AsOf, "canConfirm": true, "gridRunId": grid.RunID})
}

func (h *H) t29dr3BizFloodLaunches(c *gin.Context) {
	ids := drScopePlantIDs(c)
	var rows []DrFloodLaunch
	if h.DB.Where("plant_id IN ?", ids).Order("id desc").Limit(200).Find(&rows).Error != nil {
		resp.Fail(c, 500, "启动单读取失败")
		return
	}
	var evidence []t29dr3LaunchEvidence
	// 只读取当前列表的证据；缺失证据的历史场次继续标为演示，不能确认。
	t29fluBatches := []string{}
	for _, row := range rows {
		t29fluBatches = append(t29fluBatches, row.Batch)
	}
	if len(t29fluBatches) > 0 {
		h.DB.Table("dr_flood_launch_evidence_t29dr3").Where("plant_id IN ? AND batch IN ?", ids, t29fluBatches).Order("plant_id").Find(&evidence)
	}
	byBatch := map[string]map[uint]t29dr3LaunchEvidence{}
	for _, e := range evidence {
		if byBatch[e.Batch] == nil {
			byBatch[e.Batch] = map[uint]t29dr3LaunchEvidence{}
		}
		byBatch[e.Batch][e.PlantID] = e
	}
	out := []gin.H{}
	grouped := map[string]gin.H{}
	for _, row := range rows {
		item := grouped[row.Batch]
		e, hasEvidence := byBatch[row.Batch][row.PlantID]
		isDemo := !hasEvidence || e.IsDemo
		if item == nil {
			item = gin.H{"batch": row.Batch, "level": row.Level, "reason": row.Reason, "issuer": row.Issuer,
				"status": row.Status, "createdAt": row.CreatedAt, "plants": 0,
				"source": "measured", "isDemo": false, "asOf": e.AsOf, "gridRunId": e.RunID,
				"rainMm": e.RainMm, "hours": e.Hours, "evidence": []gin.H{}}
			grouped[row.Batch] = item
			out = append(out, item)
		}
		item["plants"] = item["plants"].(int) + 1
		if hasEvidence {
			t29fluSource := "measured"
			if e.IsDemo {
				t29fluSource = "seed"
			}
			item["evidence"] = append(item["evidence"].([]gin.H), gin.H{
				"plantId": e.PlantID, "gridRunId": e.RunID, "rainMm": e.RainMm, "hours": e.Hours,
				"source": t29fluSource, "isDemo": e.IsDemo, "asOf": e.AsOf,
			})
		}
		if isDemo {
			item["source"], item["isDemo"], item["asOf"] = "seed", true, row.CreatedAt
		}
	}
	resp.OK(c, out)
}

func (h *H) t29dr3BizFloodLaunchUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "confirmed" && in.Status != "cancelled" && in.Status != "closed") {
		resp.Fail(c, 400, "状态非法")
		return
	}
	if !bizCheckBtn(c, t29fluFloodPermission) {
		return
	}
	ids := drScopePlantIDs(c)
	var rows []DrFloodLaunch
	if h.DB.Where("batch = ? AND plant_id IN ?", c.Param("batch"), ids).Find(&rows).Error != nil {
		resp.Fail(c, 500, "启动单读取失败")
		return
	}
	if len(rows) == 0 {
		resp.Fail(c, 404, "启动单不存在或无权访问")
		return
	}
	pids := []uint{}
	cur := rows[0].Status
	for _, row := range rows {
		if row.Status != cur {
			resp.Fail(c, 409, "各厂站状态不一致，请按厂站办理")
			return
		}
		pids = append(pids, row.PlantID)
	}
	if !((cur == "draft" && (in.Status == "confirmed" || in.Status == "cancelled")) || (cur == "confirmed" && in.Status == "closed")) {
		resp.Fail(c, 409, "当前状态不能执行该操作")
		return
	}
	if in.Status == "confirmed" {
		var evidence []t29dr3LaunchEvidence
		if h.DB.Table("dr_flood_launch_evidence_t29dr3").Where("batch = ? AND plant_id IN ?", c.Param("batch"), pids).Find(&evidence).Error != nil || len(evidence) != len(rows) {
			resp.Fail(c, 409, "演示启动单无真实网格依据，不能确认")
			return
		}
		runID := evidence[0].RunID
		for _, e := range evidence {
			if e.IsDemo || e.RunID == "" || e.RunID != runID || e.RainMm <= 0 || e.Hours <= 0 || e.RainMm != evidence[0].RainMm || e.Hours != evidence[0].Hours {
				resp.Fail(c, 409, "演示启动单不能确认真实预案")
				return
			}
		}
		if !h.t29dr3ReadGrid(pids, evidence[0].RainMm, evidence[0].Hours, runID).CanTriggerRealPlan {
			resp.Fail(c, 409, "网格结果已缺失、过期或降级，不能确认真实预案")
			return
		}
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&DrFloodLaunch{}).Where("batch = ? AND plant_id IN ? AND status = ?", c.Param("batch"), pids, cur).
			Updates(map[string]any{"status": in.Status, "updated_at": time.Now()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != int64(len(rows)) {
			return errors.New("启动单状态已变化")
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 409, "启动单流转失败，请刷新后重试")
		return
	}
	resp.OK(c, gin.H{"batch": c.Param("batch"), "status": in.Status})
}

func (h *H) t29dr3FloodCheckIn(c *gin.Context) {
	var in struct {
		EventID uint     `json:"eventId"`
		Qty     float64  `json:"qty"`
		Lng     *float64 `json:"lng"`
		Lat     *float64 `json:"lat"`
	}
	if c.ShouldBindJSON(&in) != nil || in.EventID == 0 || in.Qty <= 0 || !t29dr3Finite(in.Qty) ||
		(in.Lng == nil) != (in.Lat == nil) || (in.Lng != nil && (!t29dr3Finite(*in.Lng) || !t29dr3Finite(*in.Lat) || *in.Lng < -180 || *in.Lng > 180 || *in.Lat < -90 || *in.Lat > 90)) {
		resp.Fail(c, 400, "必须指定事件、有效数量及完整签到坐标（可不填坐标）")
		return
	}
	var deploy DrFloodDeploy
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), drScopePlantIDs(c)).First(&deploy).Error != nil {
		resp.Fail(c, 404, "布防记录不存在或无权访问")
		return
	}
	var event DrFloodEvent
	if h.DB.Where("id = ? AND plant_id = ?", in.EventID, deploy.PlantID).First(&event).Error != nil ||
		(deploy.WaterlogPointID != 0 && event.WaterlogPointID != deploy.WaterlogPointID) {
		resp.Fail(c, 404, "事件与布防厂站或易涝点不匹配")
		return
	}
	if event.Status == "drained" || in.Qty > deploy.AssignedQty {
		resp.Fail(c, 409, "事件已结束或签到数量超过布防数量")
		return
	}
	// 现有布防和积水事件均为种子，人工签到不能把演示任务提升为考核事实。
	source, isDemo := "missing", true
	if in.Lng != nil {
		source = "measured"
	}
	checkIn := t29dr3CheckIn{PlantID: deploy.PlantID, DeployID: deploy.ID, EventID: event.ID, Qty: in.Qty,
		Lng: in.Lng, Lat: in.Lat, Source: source, IsDemo: isDemo, AsOf: time.Now(), UserID: mw.Get(c).UserID}
	if h.DB.Table("dr_flood_checkins_t29dr3").Create(&checkIn).Error != nil {
		resp.Fail(c, 500, "签到事件保存失败")
		return
	}
	resp.OK(c, checkIn)
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drFloodExtMigrate(h)
		h.t29dr3RegisterBizFlood(a)
		g := a.Group("/drainage/flood")
		g.GET("/waterlog", h.drFloodWaterlog)
		g.GET("/waterlog/:id/manhole-series", h.drFloodManholeSeries)
		g.GET("/rain-grade", h.drFloodRainGrade)
		g.GET("/inundation", h.drFloodInundation)
		g.GET("/radar", h.drFloodRadar)
		g.GET("/typhoon", h.drFloodTyphoon)
		g.GET("/ops", h.drFloodOps)
	})
}

// ---------- 共用基础辅助（排水 2b 包内复用）----------

func drScopePlantIDs(c *gin.Context) []uint {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		return nil
	}
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return nil
		}
		pid := uint(v)
		for _, id := range ids {
			if id == pid {
				return []uint{pid}
			}
		}
		return nil
	}
	return ids
}

func drHash01(seed uint64) float64 {
	x := seed*6364136223846793005 + 1442695040888963407
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	return float64(x%10000) / 10000.0
}

func drHaversineM(lng1, lat1, lng2, lat2 float64) float64 {
	if (lng1 == 0 && lat1 == 0) || (lng2 == 0 && lat2 == 0) {
		return 0
	}
	const R = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * R * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func (h *H) drStorageCurvesMap(ids []uint) map[uint][]drCurvePt {
	out := map[uint][]drCurvePt{}
	if len(ids) == 0 {
		return out
	}
	var rows []DrStorageCurve
	h.DB.Where("plant_id IN ?", ids).Order("pool_id, level").Find(&rows)
	for _, r := range rows {
		out[r.PoolID] = append(out[r.PoolID], drCurvePt{Level: r.Level, Volume: r.Volume})
	}
	return out
}

// ---------- 新表定义（F02/X36/F06/F07/X41/Y10 联排字段）----------

// DrWaterlogExt 易涝点扩展档案：一点一策、外江停排水位（供第4批联排 Y10）、关联窨井与视频通道
type DrWaterlogExt struct {
	ID              uint    `gorm:"primaryKey" json:"id"`
	PlantID         uint    `gorm:"index" json:"plantId"`
	PointID         uint    `gorm:"uniqueIndex" json:"pointId"`
	OnePointPolicy  string  `gorm:"size:255" json:"onePointPolicy"`
	PolicyStatus    string  `gorm:"size:16" json:"policyStatus"` // 已完成|实施中|待改造
	StopDrainLevelM float64 `json:"stopDrainLevelM"`             // 外江顶托停排水位 m（供第 4 批 Y10）
	River           string  `gorm:"size:32" json:"river"`
	ManholeID       uint    `gorm:"index" json:"manholeId"`
	ManholePointID  uint    `gorm:"index" json:"manholePointId"`
	ManholeDistM    float64 `json:"manholeDistM"`
	LeadMinutes     int     `json:"leadMinutes"` // 窨井液位上涨超前于地面积水的分钟数
	CameraCode      string  `gorm:"size:32" json:"cameraCode"`
	CameraName      string  `gorm:"size:96" json:"cameraName"`
	CameraOnline    bool    `json:"cameraOnline"`
}

func (DrWaterlogExt) TableName() string { return "dr_waterlog_ext" }

// DrFloodDeploy 防汛队伍与泵车布防签到（F06）
type DrFloodDeploy struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	ResourceID      uint       `gorm:"index" json:"resourceId"`
	WaterlogPointID uint       `gorm:"index" json:"waterlogPointId"`
	EventID         uint       `gorm:"-" json:"eventId"`
	ResourceName    string     `gorm:"size:64" json:"resourceName"`
	Kind            string     `gorm:"size:16" json:"kind"`
	TargetPointName string     `gorm:"size:64" json:"targetPointName"`
	AssignedQty     float64    `json:"assignedQty"`
	CheckedInQty    float64    `json:"checkedInQty"`
	Status          string     `gorm:"size:16" json:"status"` // 待命|赴援中|已到岗|抽排中
	CheckedInAt     *time.Time `json:"checkedInAt"`
	Lng             float64    `json:"lng"`
	Lat             float64    `json:"lat"`
	Source          string     `gorm:"-" json:"source"` // 当前仅有种子布防记录。
	LocationSource  string     `gorm:"-" json:"locationSource"`
	Location        gin.H      `gorm:"-" json:"location"`
	IsDemo          bool       `gorm:"-" json:"isDemo"`
	AsOf            *time.Time `gorm:"-" json:"asOf"`
}

func (DrFloodDeploy) TableName() string { return "dr_flood_deploy" }

// DrFloodEvent 积水事件闭环记录（F07）
type DrFloodEvent struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	WaterlogPointID uint       `gorm:"index" json:"waterlogPointId"`
	Code            string     `gorm:"size:32;uniqueIndex" json:"code"`
	PointName       string     `gorm:"size:64" json:"pointName"`
	Road            string     `gorm:"size:32" json:"road"`
	MaxDepthCm      float64    `json:"maxDepthCm"`
	Status          string     `gorm:"size:16" json:"status"` // discovered|dispatched|pumping|drained
	FoundAt         time.Time  `json:"foundAt"`
	DispatchedAt    *time.Time `json:"dispatchedAt"`
	ArrivedAt       *time.Time `json:"arrivedAt"`
	DrainedAt       *time.Time `json:"drainedAt"`
	DurationMin     int        `json:"durationMin"`
	TeamName        string     `gorm:"size:64" json:"teamName"`
	PumpFlowM3h     float64    `json:"pumpFlowM3h"`
	Note            string     `gorm:"size:255" json:"note"`
	Source          string     `gorm:"-" json:"source"` // 当前仅有种子事件记录。
}

func (DrFloodEvent) TableName() string { return "dr_flood_events" }

// DrTyphoonTrack 台风路径与预报（X41）
type DrTyphoonTrack struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	StormCode  string    `gorm:"size:32;index" json:"stormCode"`
	StormName  string    `gorm:"size:64" json:"stormName"`
	Step       int       `json:"step"`
	Forecast   bool      `json:"forecast"` // false 实况 / true 预报
	PointTime  time.Time `json:"pointTime"`
	Lng        float64   `json:"lng"`
	Lat        float64   `json:"lat"`
	PressureHp int       `json:"pressureHpa"`
	WindMs     float64   `json:"windMs"`
	Grade      string    `gorm:"size:16" json:"grade"`
	Radius7Km  float64   `json:"radius7Km"`
	Radius10Km float64   `json:"radius10Km"`
}

func (DrTyphoonTrack) TableName() string { return "dr_typhoon_tracks" }

// ---------- 迁移与幂等种子 ----------

func drFloodExtMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrWaterlogExt{}, &DrFloodDeploy{}, &DrFloodEvent{}, &DrTyphoonTrack{}); err != nil {
		log.Printf("[drainage-flood] automigrate: %v", err)
		return
	}
	for _, tableModel := range []struct {
		table string
		model any
	}{{"dr_flood_grid_results_t29dr3", &t29dr3GridRecord{}}, {"dr_flood_launch_evidence_t29dr3", &t29dr3LaunchEvidence{}}, {"dr_flood_checkins_t29dr3", &t29dr3CheckIn{}}} {
		if err := h.DB.Table(tableModel.table).AutoMigrate(tableModel.model); err != nil {
			log.Printf("[drainage-flood] %s automigrate: %v", tableModel.table, err)
			return
		}
	}
	if !h.DemoSeedEnabled() {
		return
	}
	drSeedFloodLaunchesIfEmpty(h)
	drSeedWaterlogExtIfEmpty(h)
	drSeedFloodDeployIfEmpty(h)
	drSeedFloodEventsIfEmpty(h)
	drSeedTyphoonIfEmpty(h)
}

func drSeedFloodLaunchesIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrFloodLaunch{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	now := time.Now()
	hist := []struct {
		batch  string
		level  int
		reason string
		issuer string
		status string
		ago    time.Duration
	}{
		{"YA2611240900", 4, "前期锋面降雨1h雨强达24.6mm/h，4处下穿立交积水超15cm（历史演练复盘场次）", "集团防汛值班室", "closed", 16 * 24 * time.Hour},
		{"YA2612021430", 3, "受强对流雨带影响，24h累计雨量62.5mm，7处易涝点超警戒并启动移动泵车", "苏水智脑·防汛指挥", "closed", 8 * 24 * time.Hour},
		{"YA2612100815", 4, "近6h面雨量持续增加，周边窨井液位多点超限，待防汛指挥人工确认启动Ⅳ级响应", "苏水智脑·防汛指挥", "draft", 2 * time.Hour},
	}
	var rows []DrFloodLaunch
	for _, s := range hist {
		for _, p := range plants {
			r := DrFloodLaunch{
				Batch:   s.batch,
				PlantID: p.ID,
				Level:   s.level,
				Reason:  s.reason,
				Issuer:  s.issuer,
				Status:  s.status,
			}
			r.CreatedAt = now.Add(-s.ago)
			rows = append(rows, r)
		}
	}
	h.DB.CreateInBatches(&rows, 100)
}

func drSeedWaterlogExtIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrWaterlogExt{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var pts []DrWaterlogPoint
	h.DB.Order("id").Find(&pts)
	if len(pts) == 0 {
		return
	}
	var mps []model.MonitorPoint
	h.DB.Where("kind = ? AND target = ?", "level", "manhole").Order("id").Find(&mps)
	mpByPlant := map[uint][]model.MonitorPoint{}
	for _, mp := range mps {
		mpByPlant[mp.PlantID] = append(mpByPlant[mp.PlantID], mp)
	}
	var mhs []model.Manhole
	h.DB.Where("kind IN ?", []string{"YS", "HL"}).Order("id").Find(&mhs)
	mhByPlant := map[uint][]model.Manhole{}
	for _, m := range mhs {
		mhByPlant[m.PlantID] = append(mhByPlant[m.PlantID], m)
	}
	var cams []AICamera
	if h.DB.Migrator().HasTable(&AICamera{}) {
		h.DB.Order("id").Find(&cams)
	}
	camByPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		camByPlant[cm.PlantID] = append(camByPlant[cm.PlantID], cm)
	}
	var outs []model.Outfall
	h.DB.Select("id, plant_id, zone_id, river").Order("id").Find(&outs)
	riverByZone := map[uint]string{}
	riverByPlant := map[uint]string{}
	for _, o := range outs {
		if o.River != "" {
			if riverByZone[o.ZoneID] == "" {
				riverByZone[o.ZoneID] = o.River
			}
			if riverByPlant[o.PlantID] == "" {
				riverByPlant[o.PlantID] = o.River
			}
		}
	}
	policies := []string{
		"增设双箅雨水口与截水沟，强降雨前前置 1000m³/h 移动泵车值守",
		"改造下游 DN1000 雨水联络管并加装防倒灌拍门",
		"新建 1500m³ 地下雨水调蓄模块，与上游雨水泵站联调预降",
		"下穿通道加装液位声光限行杆及自动强排潜污泵 2 台",
	}
	statuses := []string{"已完成", "已完成", "实施中", "待改造"}
	rivers := []string{"京杭运河", "外城河", "娄江", "斜塘河", "元和塘", "胥江"}

	rows := make([]DrWaterlogExt, 0, len(pts))
	for i, p := range pts {
		var mpID, mhID uint
		bestDist := 1e9
		for _, mp := range mpByPlant[p.PlantID] {
			d := drHaversineM(p.Lng, p.Lat, mp.Lng, mp.Lat)
			if d < bestDist {
				bestDist = d
				mpID = mp.ID
				mhID = mp.TargetID
			}
		}
		if mpID == 0 {
			for _, mp := range mps {
				d := drHaversineM(p.Lng, p.Lat, mp.Lng, mp.Lat)
				if d < bestDist {
					bestDist = d
					mpID = mp.ID
					mhID = mp.TargetID
				}
			}
		}
		if mhID == 0 && len(mhByPlant[p.PlantID]) > 0 {
			cand := mhByPlant[p.PlantID]
			for _, m := range cand {
				d := drHaversineM(p.Lng, p.Lat, m.Lng, m.Lat)
				if d < bestDist {
					bestDist = d
					mhID = m.ID
				}
			}
		}
		if bestDist > 1e8 {
			bestDist = 65 + drHash01(uint64(p.ID)*11)*120
		}
		rv := riverByZone[p.ZoneID]
		if rv == "" {
			rv = riverByPlant[p.PlantID]
		}
		if rv == "" {
			rv = rivers[i%len(rivers)]
		}
		camCode := fmt.Sprintf("CAM-YL-%03d", p.ID)
		camName := p.Name + "视频监控"
		camOn := drHash01(uint64(p.ID)*19) > 0.08
		if cs := camByPlant[p.PlantID]; len(cs) > 0 {
			c := cs[i%len(cs)]
			camCode = c.Code
			camName = c.Name
			camOn = c.Online
		}
		rows = append(rows, DrWaterlogExt{
			PlantID:         p.PlantID,
			PointID:         p.ID,
			OnePointPolicy:  policies[i%len(policies)],
			PolicyStatus:    statuses[i%len(statuses)],
			StopDrainLevelM: drRound2(3.45 + drHash01(uint64(p.ID)*23)*0.75),
			River:           rv,
			ManholeID:       mhID,
			ManholePointID:  mpID,
			ManholeDistM:    drRound2(bestDist),
			LeadMinutes:     15 + int(drHash01(uint64(p.ID)*29)*30),
			CameraCode:      camCode,
			CameraName:      camName,
			CameraOnline:    camOn,
		})
	}
	h.DB.CreateInBatches(&rows, 100)
}

func drSeedFloodDeployIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrFloodDeploy{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var res []DrFloodResource
	h.DB.Order("plant_id, id").Find(&res)
	if len(res) == 0 {
		return
	}
	var pts []DrWaterlogPoint
	h.DB.Order("id").Find(&pts)
	ptByPlant := map[uint][]DrWaterlogPoint{}
	for _, p := range pts {
		ptByPlant[p.PlantID] = append(ptByPlant[p.PlantID], p)
	}
	now := time.Now()
	var rows []DrFloodDeploy
	for i, r := range res {
		if r.Kind == "防汛物资" {
			continue
		}
		targetName := r.Name + "片区值守点"
		var wpID uint
		if ps := ptByPlant[r.PlantID]; len(ps) > 0 {
			wp := ps[i%len(ps)]
			wpID = wp.ID
			targetName = wp.Name
		}
		roll := drHash01(uint64(r.ID) * 31)
		st := "已到岗"
		checkedQty := r.Qty
		t := now.Add(-time.Duration(20+int(roll*90)) * time.Minute)
		checkedAt := &t
		switch {
		case roll < 0.15:
			st = "待命"
			checkedQty = 0
			checkedAt = nil
		case roll < 0.35:
			st = "赴援中"
			checkedQty = math.Round(r.Qty * 0.5)
		case roll > 0.78 && r.Kind == "移动泵车":
			st = "抽排中"
		}
		rows = append(rows, DrFloodDeploy{
			PlantID:         r.PlantID,
			ResourceID:      r.ID,
			WaterlogPointID: wpID,
			ResourceName:    r.Name,
			Kind:            r.Kind,
			TargetPointName: targetName,
			AssignedQty:     r.Qty,
			CheckedInQty:    checkedQty,
			Status:          st,
			CheckedInAt:     checkedAt,
			Lng:             0,
			Lat:             0,
		})
	}
	if len(rows) > 0 {
		h.DB.CreateInBatches(&rows, 100)
	}
}

func drSeedFloodEventsIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrFloodEvent{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var pts []DrWaterlogPoint
	h.DB.Order("id").Find(&pts)
	if len(pts) == 0 {
		return
	}
	now := time.Now()
	maxEvents := 18
	if len(pts) < maxEvents {
		maxEvents = len(pts)
	}
	var rows []DrFloodEvent
	for i := 0; i < maxEvents; i++ {
		p := pts[(i*3)%len(pts)]
		daysAgo := (i * 11) % 140
		found := now.Add(-time.Duration(daysAgo+6) * time.Hour)
		disp := found.Add(9 * time.Minute)
		arr := disp.Add(18 * time.Minute)
		status := "drained"
		var drained *time.Time
		durMin := 52 + (i*17)%95
		if i < 3 {
			found = now.Add(-time.Duration(15+i*22) * time.Minute)
			d := found.Add(6 * time.Minute)
			disp = d
			switch i {
			case 0:
				status = "pumping"
				a := disp.Add(11 * time.Minute)
				arr = a
				durMin = int(now.Sub(found).Minutes())
			case 1:
				status = "dispatched"
				durMin = int(now.Sub(found).Minutes())
			case 2:
				status = "discovered"
				durMin = int(now.Sub(found).Minutes())
			}
		} else {
			dr := found.Add(time.Duration(durMin) * time.Minute)
			drained = &dr
		}
		var dispPtr, arrPtr *time.Time
		if status != "discovered" {
			dispPtr = &disp
		}
		if status == "pumping" || status == "drained" {
			arrPtr = &arr
		}
		depth := drRound2(16.5 + drHash01(uint64(p.ID)*41+uint64(i))*22.0)
		rows = append(rows, DrFloodEvent{
			PlantID:         p.PlantID,
			WaterlogPointID: p.ID,
			Code:            fmt.Sprintf("JS%s%03d", found.Format("060102"), i+1),
			PointName:       p.Name,
			Road:            p.Road,
			MaxDepthCm:      depth,
			Status:          status,
			FoundAt:         found,
			DispatchedAt:    dispPtr,
			ArrivedAt:       arrPtr,
			DrainedAt:       drained,
			DurationMin:     durMin,
			TeamName:        fmt.Sprintf("防汛抢险%d组 / 1000m³/h泵车", (i%4)+1),
			PumpFlowM3h:     float64([]int{500, 1000, 1500, 3000}[i%4]),
			Note:            "强降雨短时积水，泵车抽排并清理雨水箅子后消退",
		})
	}
	h.DB.CreateInBatches(&rows, 100)
}

func drSeedTyphoonIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrTyphoonTrack{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	base := time.Now().Truncate(time.Hour)
	// 从东南海面趋近太湖/苏州区域的演示台风路径（8 个实况点 + 5 个预报点）
	pts := []struct {
		fc       bool
		offH     int
		lng, lat float64
		pres     int
		wind     float64
		grade    string
		r7, r10  float64
	}{
		{false, -42, 125.6, 26.2, 982, 28, "强热带风暴", 220, 60},
		{false, -36, 124.8, 27.1, 976, 32, "强热带风暴", 240, 80},
		{false, -30, 124.0, 28.0, 968, 35, "台风", 260, 90},
		{false, -24, 123.3, 28.8, 965, 36, "台风", 260, 95},
		{false, -18, 122.7, 29.5, 970, 33, "台风", 250, 85},
		{false, -12, 122.1, 30.1, 975, 30, "强热带风暴", 220, 70},
		{false, -6, 121.6, 30.6, 980, 26, "强热带风暴", 200, 50},
		{false, 0, 121.2, 31.0, 985, 24, "热带风暴", 180, 0},
		{true, 6, 120.9, 31.4, 988, 21, "热带风暴", 160, 0},
		{true, 12, 120.5, 31.8, 992, 18, "热带风暴", 140, 0},
		{true, 18, 120.2, 32.3, 996, 15, "热带低压", 110, 0},
		{true, 24, 120.0, 32.9, 998, 13, "热带低压", 90, 0},
		{true, 36, 120.3, 33.8, 1002, 11, "减弱消散", 60, 0},
	}
	rows := make([]DrTyphoonTrack, 0, len(pts))
	for i, p := range pts {
		rows = append(rows, DrTyphoonTrack{
			StormCode:  "TY2609",
			StormName:  "第9号台风「清岚」（演示）",
			Step:       i + 1,
			Forecast:   p.fc,
			PointTime:  base.Add(time.Duration(p.offH) * time.Hour),
			Lng:        p.lng,
			Lat:        p.lat,
			PressureHp: p.pres,
			WindMs:     p.wind,
			Grade:      p.grade,
			Radius7Km:  p.r7,
			Radius10Km: p.r10,
		})
	}
	h.DB.CreateInBatches(&rows, 50)
}

// ---------- 供第 4 批水利联排(Y10)及本页复用的易涝点快照 ----------

// DrWaterlogManholeSnap 易涝点关联周边窨井（X36）
type DrWaterlogManholeSnap struct {
	ManholeID   uint       `json:"manholeId"`
	PointID     uint       `json:"pointId"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	DistM       float64    `json:"distM"`
	LevelM      float64    `json:"levelM"`
	LimitM      float64    `json:"limitM"`
	Online      bool       `json:"online"`
	Over        bool       `json:"over"`
	LeadMinutes int        `json:"leadMinutes"`
	WarnAhead   bool       `json:"warnAhead"` // 窨井已超限且地面尚未严重积水(<=15cm)
	Source      string     `json:"source"`
	IsDemo      bool       `json:"isDemo"`
	AsOf        *time.Time `json:"asOf"`
	Observation gin.H      `json:"observation"`
}

// DrWaterlogCamSnap 易涝点关联视频通道（F02）
type DrWaterlogCamSnap struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

// DrWaterlogSnap 易涝点完整结构化快照（F02/X36 + 供第 4 批水利联排 Y10 消费）
type DrWaterlogSnap struct {
	ID                uint                  `json:"id"`
	Code              string                `json:"code"`
	Name              string                `json:"name"`
	Road              string                `json:"road"`
	PlantID           uint                  `json:"plantId"`
	Plant             string                `json:"plant"`
	ZoneID            uint                  `json:"zoneId"`
	Lng               float64               `json:"lng"`
	Lat               float64               `json:"lat"`
	DepthCm           float64               `json:"depthCm"`
	DurationMin       int                   `json:"durationMin"`
	Max7dCm           float64               `json:"max7dCm"`
	Source            string                `json:"source"` // iot=新鲜物联网读数 | stale=过期物联网读数 | seed=演示种子读数
	MeasurementSource string                `json:"measurementSource"`
	IsDemo            bool                  `json:"isDemo"`
	ObservedAt        *time.Time            `json:"observedAt"`
	AsOf              *time.Time            `json:"asOf"`
	History           gin.H                 `json:"history"`
	Observation       gin.H                 `json:"observation"`
	Freshness         string                `json:"freshness"` // fresh|stale|demo，与 source 共同说明可用性
	FreshnessMinutes  *int                  `json:"freshnessMinutes"`
	HistMaxCm         float64               `json:"histMaxCm"`
	Level             string                `json:"level"`      // none|blue|yellow|red
	LevelLabel        string                `json:"levelLabel"` // 无积水|蓝色轻度|黄色中度|红色重度
	PumpID            uint                  `json:"pumpId"`
	PumpName          string                `json:"pumpName"`
	Imperv            float64               `json:"imperv"`
	River             string                `json:"river"`
	StopDrainLevelM   float64               `json:"stopDrainLevelM"` // 外江顶托停排水位 m（Y10 联排使用）
	OnePointPolicy    string                `json:"onePointPolicy"`
	PolicyStatus      string                `json:"policyStatus"`
	Camera            DrWaterlogCamSnap     `json:"camera"`
	Manhole           DrWaterlogManholeSnap `json:"manhole"`
}

const (
	drFloodSourceIoT   = "iot"
	drFloodSourceSeed  = "seed"
	drFloodSourceStale = "stale"

	// 水深分级阈值与 drDepthLevel（ext_drainage.go）保持一致；实时预警计数只使用新鲜 IoT 读数。
	drFloodWetDepthCm    = 0.5
	drFloodYellowDepthCm = 15.0
	drFloodRedDepthCm    = 27.0
	drFloodIoTFreshAfter = 15 * time.Minute // 最小新鲜度窗口；有采集周期时取其 3 倍与该窗口的大者。
)

func drFloodObservationSource(hasIoT bool, observedAt, now time.Time) string {
	if !hasIoT {
		return drFloodSourceSeed
	}
	if observedAt.IsZero() || observedAt.After(now) || now.Sub(observedAt) > drFloodIoTFreshAfter {
		return drFloodSourceStale
	}
	return drFloodSourceIoT
}

func drFloodFreshnessMinutes(observedAt, now time.Time) int {
	if observedAt.IsZero() || !now.After(observedAt) {
		return 0
	}
	return int(math.Ceil(now.Sub(observedAt).Minutes()))
}

func drFloodFreshnessLabel(source string) string {
	switch source {
	case drFloodSourceIoT:
		return "fresh"
	case drFloodSourceStale:
		return "stale"
	case "missing":
		return "missing"
	default:
		return "demo"
	}
}

func drFloodDepthLevel(depthCm float64) string {
	// 分级边界统一引用命名阈值，0.5/15/27cm 与现有雨水深度口径一致。
	switch {
	case depthCm <= drFloodWetDepthCm:
		return "none"
	case depthCm <= drFloodYellowDepthCm:
		return "blue"
	case depthCm <= drFloodRedDepthCm:
		return "yellow"
	default:
		return "red"
	}
}

var drDepthLabels = map[string]string{
	"missing": "缺测",
	"none":    "无积水",
	"blue":    "蓝色轻度(0.5–15cm)",
	"yellow":  "黄色中度(15–27cm)",
	"red":     "红色重度(>27cm)",
}

// t29dr3MeasuredLatest 仅接受同厂、同点编码、质量正常且未过期的 MQTT 最新值。
// 绑定的采集周期可放宽窗口至 3 个周期；所有依赖表均只读，缺表或读失败不报 500。
func (h *H) t29dr3MeasuredLatest(points []model.MonitorPoint) map[uint]drWlIot {
	out := map[uint]drWlIot{}
	if len(points) == 0 || !h.DB.Migrator().HasTable("iot_point_latest") {
		return out
	}
	ids := make([]uint, 0, len(points))
	byID := map[uint]model.MonitorPoint{}
	for _, point := range points {
		ids = append(ids, point.ID)
		byID[point.ID] = point
	}
	sampleSecs := map[uint]int64{}
	if h.DB.Migrator().HasTable("iot_bind") && h.DB.Migrator().HasTable("iot_device") && h.DB.Migrator().HasTable("iot_property") {
		var cycles []struct {
			PointID   uint
			SampleSec int64
		}
		if h.DB.Raw("SELECT b.target_id AS point_id, MAX(p.sample_sec) AS sample_sec FROM iot_bind b JOIN monitor_points m ON m.id = b.target_id AND m.code = b.target_code JOIN iot_device d ON d.iot_code = b.iot_code AND d.plant_id = m.plant_id AND d.product_key = b.product_key JOIN iot_property p ON p.product_key = b.product_key AND p.code = b.prop_code WHERE b.target = 'monitor' AND b.target_id IN ? GROUP BY b.target_id", ids).Scan(&cycles).Error == nil {
			for _, cycle := range cycles {
				sampleSecs[cycle.PointID] = cycle.SampleSec
			}
		}
	}
	var rows []struct {
		PointID   uint
		PlantID   uint
		PointCode string
		Value     *float64
		RecvTS    time.Time
	}
	if h.DB.Raw("SELECT point_id, plant_id, point_code, value, recv_ts FROM iot_point_latest WHERE point_id IN ? AND source = 'mqtt' AND q = 0 AND value IS NOT NULL", ids).Scan(&rows).Error != nil {
		return out
	}
	now := time.Now()
	for _, row := range rows {
		point, ok := byID[row.PointID]
		maxAgeSeconds := math.Max(15*60, 3*float64(sampleSecs[row.PointID]))
		if !ok || row.PlantID != point.PlantID || row.PointCode != point.Code || row.Value == nil ||
			!t29dr3Finite(*row.Value*100) || row.RecvTS.IsZero() || row.RecvTS.After(now) || now.Sub(row.RecvTS).Seconds() > maxAgeSeconds {
			continue
		}
		out[row.PointID] = drWlIot{Depth: *row.Value, At: row.RecvTS}
	}
	return out
}

// drWaterlogIotLatest 保留原签名，仅从最新值表取水深；历史续写不再代表实时读数。
func (h *H) drWaterlogIotLatest(wids []uint) map[uint]drWlIot {
	out := map[uint]drWlIot{}
	if len(wids) == 0 {
		return out
	}
	var waterlogs []DrWaterlogPoint
	if h.DB.Select("id, plant_id").Where("id IN ?", wids).Find(&waterlogs).Error != nil {
		return out
	}
	byCode := map[string]DrWaterlogPoint{}
	codes := make([]string, 0, len(waterlogs))
	for _, waterlog := range waterlogs {
		code := iotPtCode("W", waterlog.ID, "d")
		byCode[code] = waterlog
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return out
	}
	var points []model.MonitorPoint
	if h.DB.Where("code IN ?", codes).Find(&points).Error != nil {
		return out
	}
	valid := make([]model.MonitorPoint, 0, len(points))
	waterlogByMonitor := map[uint]uint{}
	for _, point := range points {
		waterlog := byCode[point.Code]
		if point.PlantID == waterlog.PlantID && point.Kind == "iot" && point.Target == "waterlog" && point.TargetID == waterlog.ID && point.Unit == "cm" {
			valid = append(valid, point)
			waterlogByMonitor[point.ID] = waterlog.ID
		}
	}
	for pointID, reading := range h.t29dr3MeasuredLatest(valid) {
		if reading.Depth >= 0 {
			out[waterlogByMonitor[pointID]] = reading
		}
	}
	return out
}

// drWaterlogSnapshot 内部共用查询：供 /drainage/flood/waterlog 与第 4 批水利联排(Y10)调用。
// 有效 MQTT 最新值优先；不可用时仅展示明确标注的种子，连种子也没有则缺测。
func (h *H) drWaterlogSnapshot(ids []uint) ([]DrWaterlogSnap, time.Time) {
	if len(ids) == 0 {
		return []DrWaterlogSnap{}, time.Time{}
	}
	var pts []DrWaterlogPoint
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&pts)
	if len(pts) == 0 {
		return []DrWaterlogSnap{}, time.Time{}
	}
	pids := make([]uint, 0, len(pts))
	for _, p := range pts {
		pids = append(pids, p.ID)
	}
	var exts []DrWaterlogExt
	h.DB.Where("point_id IN ?", pids).Find(&exts)
	extMap := map[uint]DrWaterlogExt{}
	mpIDs := []uint{}
	for _, e := range exts {
		extMap[e.PointID] = e
		if e.ManholePointID > 0 {
			mpIDs = append(mpIDs, e.ManholePointID)
		}
	}
	mpMap := map[uint]model.MonitorPoint{}
	var manholePoints []model.MonitorPoint
	if len(mpIDs) > 0 {
		h.DB.Where("id IN ? AND plant_id IN ?", mpIDs, ids).Find(&manholePoints)
		for _, mp := range manholePoints {
			mpMap[mp.ID] = mp
		}
	}
	manholeLatest := h.t29dr3MeasuredLatest(manholePoints)
	// 取最近 72h 读数算当前积水深度、持续分钟与 7 日峰值
	var rds []DrWaterlogReading
	h.DB.Where("point_id IN ?", pids).Order("point_id, ts desc").Find(&rds)
	latestMap := map[uint]float64{}
	max7dMap := map[uint]float64{}
	durMinMap := map[uint]int{}
	observedAtMap := map[uint]time.Time{}
	byPt := map[uint][]DrWaterlogReading{}
	var asOf time.Time
	for _, r := range rds {
		if r.TS.After(asOf) {
			asOf = r.TS
		}
		if r.Depth > max7dMap[r.PointID] {
			max7dMap[r.PointID] = r.Depth
		}
		byPt[r.PointID] = append(byPt[r.PointID], r)
	}
	for pid, arr := range byPt {
		if len(arr) > 0 {
			latestMap[pid] = arr[0].Depth
			observedAtMap[pid] = arr[0].TS
			// 连续积水(>0.5cm)小时段数 × 60 分钟
			hrs := 0
			for _, x := range arr {
				if x.Depth > drFloodWetDepthCm {
					hrs++
				} else {
					break
				}
			}
			durMinMap[pid] = hrs * 60
		}
	}
	now := time.Now()
	srcMap := map[uint]string{}
	for wid, iv := range h.drWaterlogIotLatest(pids) {
		src := drFloodSourceIoT // 最新值查询已按 max(15分钟, 3倍采集周期) 校验。
		latestMap[wid] = iv.Depth
		max7dMap[wid], durMinMap[wid] = 0, 0 // 实测最新值不拼接种子峰值和持续时长。
		srcMap[wid] = src
		observedAtMap[wid] = iv.At
		if iv.At.After(asOf) {
			asOf = iv.At
		}
	}
	names := h.plantNames(ids)
	out := make([]DrWaterlogSnap, 0, len(pts))
	for _, p := range pts {
		d := drRound2(latestMap[p.ID])
		src := srcMap[p.ID]
		if src == "" {
			src = drFloodSourceSeed
			if observedAtMap[p.ID].IsZero() {
				src = "missing"
			}
		}
		measurementSource := src
		if src == drFloodSourceIoT {
			measurementSource = "measured"
		}
		history := gin.H{"max7dCm": drRound2(max7dMap[p.ID]), "durationMin": durMinMap[p.ID],
			"source": "seed", "isDemo": true, "asOf": observedAtMap[p.ID]}
		if measurementSource == "measured" || measurementSource == "missing" {
			history = gin.H{"max7dCm": nil, "durationMin": nil, "source": "missing", "isDemo": false, "asOf": nil}
		}
		observedAt := observedAtMap[p.ID]
		var observedAtPtr *time.Time
		var freshnessMinutes *int
		if !observedAt.IsZero() {
			observedAtPtr = &observedAt
			minutes := drFloodFreshnessMinutes(observedAt, now)
			freshnessMinutes = &minutes
		}
		lv := drFloodDepthLevel(d)
		observation := gin.H{"depthCm": d, "source": measurementSource, "isDemo": src == drFloodSourceSeed, "asOf": observedAtPtr}
		if measurementSource == "missing" {
			observation["depthCm"] = nil
			lv = "missing"
		}
		e := extMap[p.ID]
		mhSnap := DrWaterlogManholeSnap{
			ManholeID:   e.ManholeID,
			PointID:     e.ManholePointID,
			DistM:       e.ManholeDistM,
			LeadMinutes: e.LeadMinutes,
			Source:      "missing",
			Observation: gin.H{"levelM": nil, "source": "missing", "isDemo": false, "asOf": nil},
		}
		if mp, ok := mpMap[e.ManholePointID]; ok && mp.PlantID == p.PlantID && mp.Target == "manhole" && mp.TargetID == e.ManholeID && mp.Unit == "m" {
			mhSnap.Code = mp.Code
			mhSnap.Name = mp.Name
			mhSnap.LevelM = drRound2(mp.Last)
			mhSnap.LimitM = drRound2(mp.Limit)
			mhSnap.Source, mhSnap.IsDemo = "seed", true
			mhSnap.Observation = gin.H{"levelM": mhSnap.LevelM, "source": "seed", "isDemo": true, "asOf": nil}
			if reading, ok := manholeLatest[mp.ID]; ok {
				mhSnap.LevelM, mhSnap.Online = drRound2(reading.Depth), true
				mhSnap.Source, mhSnap.IsDemo, mhSnap.AsOf = "measured", false, &reading.At
				mhSnap.Observation = gin.H{"levelM": mhSnap.LevelM, "source": "measured", "isDemo": false, "asOf": reading.At}
				mhSnap.Over = mp.Limit > 0 && reading.Depth > mp.Limit
				mhSnap.WarnAhead = mhSnap.Over && src == drFloodSourceIoT && d <= drFloodYellowDepthCm
			}
		}
		out = append(out, DrWaterlogSnap{
			ID:                p.ID,
			Code:              p.Code,
			Name:              p.Name,
			Road:              p.Road,
			PlantID:           p.PlantID,
			Plant:             names[p.PlantID],
			ZoneID:            p.ZoneID,
			Lng:               p.Lng,
			Lat:               p.Lat,
			DepthCm:           d,
			DurationMin:       durMinMap[p.ID],
			Max7dCm:           drRound2(max7dMap[p.ID]),
			Source:            src,
			MeasurementSource: measurementSource,
			IsDemo:            src == drFloodSourceSeed || src == drFloodSourceStale,
			ObservedAt:        observedAtPtr,
			AsOf:              observedAtPtr,
			History:           history,
			Observation:       observation,
			Freshness:         drFloodFreshnessLabel(src),
			FreshnessMinutes:  freshnessMinutes,
			HistMaxCm:         p.HistMax,
			Level:             lv,
			LevelLabel:        drDepthLabels[lv],
			PumpID:            p.PumpID,
			PumpName:          p.PumpName,
			Imperv:            p.Imperv,
			River:             e.River,
			StopDrainLevelM:   e.StopDrainLevelM,
			OnePointPolicy:    e.OnePointPolicy,
			PolicyStatus:      e.PolicyStatus,
			Camera: DrWaterlogCamSnap{
				Code:   e.CameraCode,
				Name:   e.CameraName,
				Online: e.CameraOnline,
			},
			Manhole: mhSnap,
		})
	}
	return out, asOf
}

// ---------- 接口 1：GET /drainage/flood/waterlog（F02 + X36 + 第4批联排 Y10）----------

func (h *H) drFloodWaterlog(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"points": []DrWaterlogSnap{}, "source": "missing", "isDemo": false, "asOf": nil, "summary": gin.H{"total": 0, "source": "missing", "isDemo": false, "asOf": nil}})
		return
	}
	snaps, asOf := h.drWaterlogSnapshot(ids)
	lvFilt := strings.TrimSpace(c.Query("level"))
	rvFilt := strings.TrimSpace(c.Query("river"))
	minDepth, _ := strconv.ParseFloat(c.DefaultQuery("minDepth", "-1"), 64)

	filtered := []DrWaterlogSnap{}
	var measuredAt *time.Time
	source, isDemo := "missing", false
	cntLv := map[string]int{"none": 0, "blue": 0, "yellow": 0, "red": 0}
	displayCntLv := map[string]int{"none": 0, "blue": 0, "yellow": 0, "red": 0}
	sourceCounts := map[string]int{drFloodSourceIoT: 0, drFloodSourceSeed: 0, drFloodSourceStale: 0}
	aheadCount, camOn, policyDone := 0, 0, 0
	for _, s := range snaps {
		displayCntLv[s.Level]++
		sourceCounts[s.Source]++
		if s.IsDemo {
			source, isDemo = "seed", true
		}
		if s.Source == drFloodSourceIoT {
			if !isDemo {
				source = "measured"
			}
			if measuredAt == nil || (s.AsOf != nil && s.AsOf.After(*measuredAt)) {
				measuredAt = s.AsOf
			}
			cntLv[s.Level]++
		}
		if s.Manhole.WarnAhead {
			aheadCount++
		}
		if s.Camera.Online {
			camOn++
		}
		if s.PolicyStatus == "已完成" {
			policyDone++
		}
		if lvFilt != "" && s.Level != lvFilt {
			continue
		}
		if rvFilt != "" && s.River != rvFilt {
			continue
		}
		if minDepth >= 0 && s.DepthCm < minDepth {
			continue
		}
		filtered = append(filtered, s)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].DepthCm != filtered[j].DepthCm {
			return filtered[i].DepthCm > filtered[j].DepthCm
		}
		return filtered[i].ID < filtered[j].ID
	})
	assessment := gin.H{"source": "missing", "isDemo": false, "asOf": nil, "red": nil, "yellow": nil, "blue": nil, "none": nil, "eligiblePoints": 0}
	if measuredAt != nil {
		assessment = gin.H{"source": "measured", "isDemo": false, "asOf": measuredAt, "red": cntLv["red"], "yellow": cntLv["yellow"], "blue": cntLv["blue"], "none": cntLv["none"], "eligiblePoints": sourceCounts[drFloodSourceIoT]}
	}
	var displayAt *time.Time
	if !asOf.IsZero() {
		displayAt = &asOf
	}
	resp.OK(c, gin.H{
		"note":       "易涝点分级标准：无积水≤0.5cm、蓝色(轻度)0.5–15cm、黄色(中度)15–27cm、红色(重度)>27cm；实时预警只统计 freshness=fresh 的 iot 读数，seed 为演示、stale 为陈旧；窨井液位先于地面积水上涨（X36）",
		"dataSource": "iot_point_latest（MQTT/q=0/同厂同点/新鲜）+ dr_waterlog_readings（seed 演示）+ dr_waterlog_ext",
		"asOf":       displayAt,
		"source":     source,
		"isDemo":     isDemo,
		"thresholds": gin.H{"blueCm": drFloodWetDepthCm, "yellowCm": drFloodYellowDepthCm, "redCm": drFloodRedDepthCm, "iotFreshMinutes": int(drFloodIoTFreshAfter / time.Minute)},
		"summary": gin.H{
			"total":          len(snaps),
			"red":            cntLv["red"],
			"yellow":         cntLv["yellow"],
			"blue":           cntLv["blue"],
			"none":           cntLv["none"],
			"displayCounts":  displayCntLv,
			"sourceCounts":   sourceCounts,
			"manholeAhead":   aheadCount,
			"cameraOnline":   camOn,
			"policyDoneRate": nil,
			"assessment":     assessment,
			"source":         "seed", "isDemo": true, "asOf": nil,
			"demoSummary": gin.H{"policyDoneRate": drRound2(float64(policyDone) / math.Max(1, float64(len(snaps))) * 100), "source": "seed", "isDemo": true, "asOf": nil},
		},
		"points": filtered,
	})
}

// ---------- 接口 2：GET /drainage/flood/waterlog/:id/manhole-series（X36 关联曲线）----------

func (h *H) drFloodManholeSeries(c *gin.Context) {
	ids := drScopePlantIDs(c)
	var point DrWaterlogPoint
	if len(ids) == 0 || h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&point).Error != nil {
		resp.Fail(c, 404, "易涝点不存在")
		return
	}
	var ext DrWaterlogExt
	h.DB.Where("point_id = ?", point.ID).First(&ext)
	var monitor model.MonitorPoint
	if ext.ManholePointID > 0 {
		h.DB.Where("id = ? AND plant_id = ? AND target = ? AND target_id = ? AND unit = ?", ext.ManholePointID, point.PlantID, "manhole", ext.ManholeID, "m").First(&monitor)
	}
	since := time.Now().Add(-72 * time.Hour)
	var waterlogs []DrWaterlogReading
	h.DB.Where("point_id = ? AND ts >= ?", point.ID, since).Order("ts").Find(&waterlogs)
	var manholes []model.MonitorReading
	if monitor.ID > 0 {
		h.DB.Where("point_id = ? AND ts >= ?", monitor.ID, since).Order("ts").Find(&manholes)
	}
	// 旧历史表没有 MQTT 来源凭据，只能展示为演示；缺小时不插值、不用 last 回填。
	keys := map[int64]bool{}
	waterlogByHour, manholeByHour := map[int64]drWlIot{}, map[int64]drWlIot{}
	for _, reading := range waterlogs {
		if !t29dr3Finite(reading.Depth*100) || reading.Depth < 0 {
			continue
		}
		key := reading.TS.Truncate(time.Hour).Unix()
		keys[key] = true
		waterlogByHour[key] = drWlIot{Depth: reading.Depth, At: reading.TS}
	}
	for _, reading := range manholes {
		if !t29dr3Finite(reading.Value * 100) {
			continue
		}
		key := reading.TS.Truncate(time.Hour).Unix()
		keys[key] = true
		manholeByHour[key] = drWlIot{Depth: reading.Value, At: reading.TS}
	}
	ordered := make([]int64, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	series := make([]gin.H, 0, len(ordered))
	for _, key := range ordered {
		depth := gin.H{"depthCm": nil, "source": "missing", "isDemo": false, "asOf": nil}
		level := gin.H{"levelM": nil, "source": "missing", "isDemo": false, "asOf": nil}
		if reading, ok := waterlogByHour[key]; ok {
			depth = gin.H{"depthCm": drRound2(reading.Depth), "source": "seed", "isDemo": true, "asOf": reading.At}
		}
		if reading, ok := manholeByHour[key]; ok {
			level = gin.H{"levelM": drRound2(reading.Depth), "source": "seed", "isDemo": true, "asOf": reading.At}
		}
		series = append(series, gin.H{"ts": time.Unix(key, 0), "depthCm": depth["depthCm"], "manholeLevel": level["levelM"],
			"manholeLimit": monitor.Limit, "source": "seed", "isDemo": true, "asOf": time.Unix(key, 0), "depthObservation": depth, "manholeObservation": level})
	}
	manhole := gin.H{"manholeId": ext.ManholeID, "pointId": monitor.ID, "code": monitor.Code, "name": monitor.Name,
		"distM": ext.ManholeDistM, "leadMinutes": ext.LeadMinutes, "limitM": monitor.Limit, "lastM": nil, "online": false,
		"source": "missing", "isDemo": false, "asOf": nil,
		"leadTime": gin.H{"minutes": ext.LeadMinutes, "source": "seed", "isDemo": true, "asOf": nil}}
	if monitor.ID > 0 {
		if reading, ok := h.t29dr3MeasuredLatest([]model.MonitorPoint{monitor})[monitor.ID]; ok {
			manhole["lastM"], manhole["online"], manhole["source"], manhole["asOf"] = drRound2(reading.Depth), true, "measured", reading.At
		}
	}
	resp.OK(c, gin.H{"point": point, "manhole": manhole, "series": series, "source": "seed", "isDemo": true, "asOf": nil,
		"note": "历史曲线仅作演示，缺测小时返回 null；实时窨井液位只认有效 MQTT 最新值，演示超前时间不作为告警事实"})
}

// ---------- 接口 3：GET /drainage/flood/rain-grade（F01 GB/T 28592-2012）----------

func (h *H) drFloodRainGrade(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"standard": hydRainStandard, "series": []gin.H{}, "rain_quality": drRainQuality{Source: "stale", Stale: true}})
		return
	}
	keys, rain, stations, rainQuality := h.drRainHourlyQuality(ids, 7*24)
	series := make([]gin.H, 0, len(keys))
	for i, k := range keys {
		t := time.Unix(k, 0)
		var sum12, sum24 float64
		for j := i; j >= 0; j-- {
			dt := t.Sub(time.Unix(keys[j], 0))
			if dt < 12*time.Hour {
				sum12 += rain[keys[j]]
			}
			if dt < 24*time.Hour {
				sum24 += rain[keys[j]]
			} else {
				break
			}
		}
		g12 := hydRainClass12(sum12)
		g24 := hydRainClass24(sum24)
		series = append(series, gin.H{
			"ts":       t,
			"rain1h":   drRound2(rain[k]),
			"cum12h":   drRound2(sum12),
			"cum24h":   drRound2(sum24),
			"grade12h": g12,
			"grade24h": g24,
			"color12h": hydRainColorOf(g12),
			"color24h": hydRainColorOf(g24),
		})
	}
	var last1h, cur12h, cur24h, cur72h, max1h float64
	if len(series) > 0 {
		last := series[len(series)-1]
		last1h = last["rain1h"].(float64)
		cur12h = last["cum12h"].(float64)
		cur24h = last["cum24h"].(float64)
		now := time.Unix(keys[len(keys)-1], 0)
		for _, k := range keys {
			if now.Sub(time.Unix(k, 0)) < 72*time.Hour {
				cur72h += rain[k]
			}
			if rain[k] > max1h {
				max1h = rain[k]
			}
		}
	}
	g12Now := hydRainClass12(cur12h)
	g24Now := hydRainClass24(cur24h)
	palette := make([]gin.H, 0, len(hydRainClasses))
	rules24 := map[string]string{"无雨": "<0.1", "小雨": "0.1–9.9", "中雨": "10–24.9", "大雨": "25–49.9", "暴雨": "50–99.9", "大暴雨": "100–249.9", "特大暴雨": "≥250"}
	rules12 := map[string]string{"无雨": "<0.1", "小雨": "0.1–4.9", "中雨": "5–14.9", "大雨": "15–29.9", "暴雨": "30–69.9", "大暴雨": "70–139.9", "特大暴雨": "≥140"}
	for _, cls := range hydRainClasses {
		palette = append(palette, gin.H{
			"name":    cls,
			"color":   hydRainColorOf(cls),
			"range24": rules24[cls],
			"range12": rules12[cls],
		})
	}
	resp.OK(c, gin.H{
		"standard":     hydRainStandard,
		"note":         "降雨等级严格按 GB/T 28592-2012《降水量等级》12h / 24h 两套阈值着色，同时保留 1h 雨强（mm/h）",
		"stations":     stations,
		"rain_quality": rainQuality,
		"summary": gin.H{
			"rain1h":   drRound2(last1h),
			"max1h":    drRound2(max1h),
			"cum12h":   drRound2(cur12h),
			"cum24h":   drRound2(cur24h),
			"cum72h":   drRound2(cur72h),
			"grade12h": g12Now,
			"color12h": hydRainColorOf(g12Now),
			"grade24h": g24Now,
			"color24h": hydRainColorOf(g24Now),
		},
		"palette": palette,
		"series":  series,
	})
}

// ---------- 接口 4：GET /drainage/flood/inundation（F03 内涝预计算网格推演）----------

func (h *H) drFloodInundation(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"cells": []gin.H{}, "zones": []gin.H{}, "gridResult": t29dr3MissingGridResult()})
		return
	}
	rain, _ := strconv.ParseFloat(c.DefaultQuery("rain", "50"), 64)
	dur, _ := strconv.ParseFloat(c.DefaultQuery("hours", "2"), 64)
	if !t29dr3Finite(rain) || rain <= 0 || rain > 300 {
		rain = 50
	}
	if !t29dr3Finite(dur) || dur <= 0 || dur > 24 {
		dur = 2
	}
	intensity := rain / dur
	grid := h.t29dr3ReadGrid(ids, rain, dur, "")
	if grid.Source != "missing" {
		maxDepth, areaKm2 := 0.0, 0.0
		zoneCount := map[uint]int{}
		zoneArea := map[uint]float64{}
		zoneDepth := map[uint]float64{}
		for _, cell := range grid.Cells {
			zoneID := uint(cell["zoneId"].(float64))
			depth := cell["depthCm"].(float64)
			if depth > maxDepth {
				maxDepth = depth
			}
			zoneCount[zoneID]++
			resolution := cell["resolutionM"].(float64)
			area := resolution * resolution / 1_000_000
			zoneArea[zoneID] += area
			areaKm2 += area
			zoneDepth[zoneID] = math.Max(zoneDepth[zoneID], depth)
		}
		for _, zone := range grid.Zones {
			id := zone["zoneId"].(uint)
			zone["cells"], zone["areaKm2"], zone["maxDepth"] = zoneCount[id], drRound2(zoneArea[id]), drRound2(zoneDepth[id])
		}
		resp.OK(c, gin.H{
			"caliber":    "导入网格结果（适用性见来源、校准与降级标识）",
			"gridResult": grid,
			"note":       "外部网格结果，按来源、分辨率、时间和降级状态展示。",
			"scenario":   gin.H{"rainMm": rain, "hours": dur, "intensity": drRound2(intensity)},
			"summary":    gin.H{"gridCells": len(grid.Cells), "areaKm2": drRound2(areaKm2), "maxDepthCm": drRound2(maxDepth), "peakMin": nil, "source": grid.Source, "isDemo": grid.IsDemo, "asOf": grid.AsOf},
			"zones":      grid.Zones, "cells": grid.Cells,
		})
		return
	}

	var pts []DrWaterlogPoint
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&pts)
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)

	type zstat struct {
		MaxDepth float64
		AreaKm2  float64
		Count    int
	}
	zm := map[uint]*zstat{}
	// 为每个易涝点生成以点为中心的 3×3 预计算网格（每格约 120m × 120m = 0.0144 km²）
	const dLng = 0.00126
	const dLat = 0.00108
	const cellAreaKm2 = 0.0144
	cells := make([]gin.H, 0, len(pts)*5)
	var maxDepthAll, totalAreaKm2 float64
	peakMinBest := 999
	for _, p := range pts {
		if p.Lng == 0 || p.Lat == 0 {
			continue
		}
		baseD := math.Max(0, (intensity-6.5)*p.Sens*p.Imperv*1.45)
		baseD = math.Min(p.HistMax*1.25, baseD)
		if baseD <= 0.5 {
			continue
		}
		peakMin := int(math.Max(20, dur*60*0.65-p.Imperv*18+drHash01(uint64(p.ID)*5)*15))
		if peakMin < peakMinBest {
			peakMinBest = peakMin
		}
		st := zm[p.ZoneID]
		if st == nil {
			st = &zstat{}
			zm[p.ZoneID] = st
		}
		offsets := [][3]float64{
			{0, 0, 1.0},
			{1, 0, 0.72},
			{-1, 0, 0.68},
			{0, 1, 0.65},
			{0, -1, 0.70},
		}
		for idx, off := range offsets {
			d := drRound2(baseD * off[2])
			if d < 1.0 {
				continue
			}
			cLng := p.Lng + off[0]*dLng
			cLat := p.Lat + off[1]*dLat
			cells = append(cells, gin.H{
				"id":      fmt.Sprintf("%d-%d", p.ID, idx),
				"pointId": p.ID,
				"name":    p.Name,
				"zoneId":  p.ZoneID,
				"lng":     cLng,
				"lat":     cLat,
				"dLng":    dLng * 0.46,
				"dLat":    dLat * 0.46,
				"depthCm": d,
				"level":   drDepthLevel(d),
				"peakMin": peakMin + idx*4,
			})
			totalAreaKm2 += cellAreaKm2
			st.AreaKm2 += cellAreaKm2
			st.Count++
			if d > st.MaxDepth {
				st.MaxDepth = d
			}
			if d > maxDepthAll {
				maxDepthAll = d
			}
		}
	}
	if peakMinBest == 999 {
		peakMinBest = int(dur * 30)
	}
	zOut := make([]gin.H, 0, len(zones))
	for _, z := range zones {
		st := zm[z.ID]
		if st == nil {
			st = &zstat{}
		}
		lv := "低"
		if st.MaxDepth > 27 {
			lv = "高"
		} else if st.MaxDepth > 15 {
			lv = "中"
		}
		zOut = append(zOut, gin.H{
			"zoneId":   z.ID,
			"zoneName": z.Name,
			"lng":      z.Lng,
			"lat":      z.Lat,
			"maxDepth": drRound2(st.MaxDepth),
			"areaKm2":  drRound2(st.AreaKm2),
			"cells":    st.Count,
			"level":    lv,
		})
	}
	sort.Slice(zOut, func(i, j int) bool { return zOut[i]["maxDepth"].(float64) > zOut[j]["maxDepth"].(float64) })
	resp.OK(c, gin.H{
		"caliber":    "预计算网格代理模型（演示口径，非水动力实测）",
		"gridResult": t29dr3EstimatedDemoGridResult(time.Now(), zOut, cells),
		"note":       fmt.Sprintf("%.0fmm/%.0fh（平均雨强 %.1f mm/h）情景预计算淹没网格：累计淹没网格面积 %.2f km²，最大水深 %.1f cm，最早峰现 %d min", rain, dur, intensity, totalAreaKm2, maxDepthAll, peakMinBest),
		"scenario": gin.H{
			"rainMm":    rain,
			"hours":     dur,
			"intensity": drRound2(intensity),
		},
		"summary": gin.H{
			"gridCells":  len(cells),
			"source":     "estimated",
			"isDemo":     true,
			"areaKm2":    drRound2(totalAreaKm2),
			"maxDepthCm": drRound2(maxDepthAll),
			"peakMin":    peakMinBest,
		},
		"zones": zOut,
		"cells": cells,
	})
}

// ---------- 接口 5：GET /drainage/flood/radar（F04 短临雷达格点 0-180min）----------

func (h *H) drFloodRadar(c *gin.Context) {
	ids := drScopePlantIDs(c)
	// 取当前区域中心作为格点中心
	var zones []model.DrainZone
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&zones)
	}
	cLng, cLat := 120.62, 31.31
	if len(zones) > 0 {
		var sl, st float64
		var n int
		for _, z := range zones {
			if z.Lng != 0 && z.Lat != 0 {
				sl += z.Lng
				st += z.Lat
				n++
			}
		}
		if n > 0 {
			cLng = sl / float64(n)
			cLat = st / float64(n)
		}
	}
	now := time.Now().Truncate(time.Minute)
	// 7 帧：0, 30, 60, 90, 120, 150, 180 分钟；每帧 7×7 格点（约 3.5km 网格覆盖主城区）
	frames := make([]gin.H, 0, 7)
	for fi := 0; fi < 7; fi++ {
		lead := fi * 30
		// 回波中心随时间自西南向东北移动
		echoLng := cLng - 0.14 + float64(fi)*0.045
		echoLat := cLat - 0.10 + float64(fi)*0.032
		cells := make([]gin.H, 0, 49)
		var maxDbz, maxRate, sumRate float64
		for gx := -3; gx <= 3; gx++ {
			for gy := -3; gy <= 3; gy++ {
				lng := cLng + float64(gx)*0.05
				lat := cLat + float64(gy)*0.042
				d := math.Hypot((lng-echoLng)/0.095, (lat-echoLat)/0.075)
				dbz := 48.0*math.Exp(-d*d*0.9) + 12.0*drHash01(uint64(fi*100+(gx+5)*10+(gy+5)))
				if dbz < 15 {
					continue
				}
				// Z-R 关系换算雨强 mm/h：Z = 200 * R^1.6
				zLin := math.Pow(10, dbz/10)
				rate := math.Pow(zLin/200.0, 1.0/1.6)
				if dbz > maxDbz {
					maxDbz = dbz
				}
				if rate > maxRate {
					maxRate = rate
				}
				sumRate += rate
				cells = append(cells, gin.H{
					"lng":  drRound2(lng*1000) / 1000,
					"lat":  drRound2(lat*1000) / 1000,
					"dbz":  drRound2(dbz),
					"rate": drRound2(rate),
				})
			}
		}
		avgRate := 0.0
		if len(cells) > 0 {
			avgRate = sumRate / float64(len(cells))
		}
		frames = append(frames, gin.H{
			"leadMin": lead,
			"label":   fmt.Sprintf("+%d min", lead),
			"ts":      now.Add(time.Duration(lead) * time.Minute),
			"maxDbz":  drRound2(maxDbz),
			"maxRate": drRound2(maxRate),
			"avgRate": drRound2(avgRate),
			"cells":   cells,
		})
	}
	resp.OK(c, gin.H{
		"note":       "雷达回波与 0–3h 短临雨强格点（Z=200·R^1.6 外推演示格点，待接入气象部门实况雷达拼图）",
		"dataSource": "radar_grid_demo",
		"center":     gin.H{"lng": drRound2(cLng*100) / 100, "lat": drRound2(cLat*100) / 100},
		"frames":     frames,
	})
}

// ---------- 接口 6：GET /drainage/flood/typhoon（X41 台风路径叠加）----------

func (h *H) drFloodTyphoon(c *gin.Context) {
	var pts []DrTyphoonTrack
	h.DB.Order("step").Find(&pts)
	if len(pts) == 0 {
		resp.OK(c, gin.H{"track": []DrTyphoonTrack{}})
		return
	}
	// 取最新实况点计算距苏州中心(120.62, 31.31)距离
	var cur DrTyphoonTrack
	for _, p := range pts {
		if !p.Forecast {
			cur = p
		}
	}
	if cur.ID == 0 {
		cur = pts[0]
	}
	distKm := drRound2(drHaversineM(cur.Lng, cur.Lat, 120.62, 31.31) / 1000.0)
	resp.OK(c, gin.H{
		"note":      "台风路径与 7/10 级风圈叠加热带系统影响评估（外部气象报文演示数据，X41）",
		"stormCode": cur.StormCode,
		"stormName": cur.StormName,
		"current":   cur,
		"distKm":    distKm,
		"impact":    fmt.Sprintf("台风中心距本市约 %.0f km，预计未来 12h 内带来明显风雨过程，需关注太湖/外江顶托与低洼下穿积水", distKm),
		"track":     pts,
	})
}

// ---------- 接口 7：GET /drainage/flood/ops（F05 预排空 + F06 布防签到 + F07 闭环时间轴）----------

func (h *H) drFloodOps(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"preEmpty": gin.H{"items": []gin.H{}}, "deploy": gin.H{"source": "demo", "items": []DrFloodDeploy{}}, "events": gin.H{"source": "demo", "items": []DrFloodEvent{}}, "rain_quality": drRainQuality{Source: "stale", Stale: true}})
		return
	}
	// 1) F05 雨前预排空（复用 dispRainWindow 与 DrStorageCurve）
	rain := h.dispRainWindow(ids, time.Now().Truncate(time.Hour))
	_, _, _, rainQuality := h.drRainHourlyQuality(ids, 6)
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ? AND kind IN ?", ids, []string{"storage", "rain", "integrated"}).Order("id").Find(&stations)
	lvPts := h.dispLevelPoints(ids)
	curves := h.drStorageCurvesMap(ids)
	names := h.plantNames(ids)
	preItems := []gin.H{}
	var totalReleaseM3 float64
	for _, s := range stations {
		lv, alert, _, _, _ := dispStationLevel(s, lvPts)
		if s.Kind == "storage" {
			pts := curves[s.ID]
			if len(pts) == 0 {
				pts = func() []drCurvePt {
					raw := drStorageCurvePoints(s.ID, s.PlantID, s.Capacity)
					res := make([]drCurvePt, 0, len(raw))
					for _, x := range raw {
						res = append(res, drCurvePt{Level: x.Level, Volume: x.Volume})
					}
					return res
				}()
			}
			curVol := drCurveVolume(pts, lv, s.Capacity)
			targetLv := 0.9
			targetVol := drCurveVolume(pts, targetLv, s.Capacity)
			release := math.Max(0, curVol-targetVol)
			if release <= 10 && lv < 1.2 {
				continue
			}
			totalReleaseM3 += release
			preItems = append(preItems, gin.H{
				"targetType":    "storage",
				"targetId":      s.ID,
				"plantId":       s.PlantID,
				"plantName":     names[s.PlantID],
				"name":          s.Name,
				"kind":          s.Kind,
				"currentLevelM": drRound2(lv),
				"targetLevelM":  targetLv,
				"alertLevelM":   drRound2(alert),
				"releaseM3":     drRound2(release),
				"command":       fmt.Sprintf("雨前放空预排至 %.1fm（腾出库容 %.0f m³）", targetLv, release),
				"reason":        fmt.Sprintf("未来6h预报降雨 %.1fmm，当前蓄量 %.0f m³，建议雨前预排空腾容", rain.Forecast6h, curVol),
			})
			continue
		}
		if lv >= 2.4 {
			targetLv := 1.5
			preItems = append(preItems, gin.H{
				"targetType":    "pump",
				"targetId":      s.ID,
				"plantId":       s.PlantID,
				"plantName":     names[s.PlantID],
				"name":          s.Name,
				"kind":          s.Kind,
				"currentLevelM": drRound2(lv),
				"targetLevelM":  targetLv,
				"alertLevelM":   drRound2(alert),
				"releaseM3":     drRound2((lv - targetLv) * 180),
				"command":       fmt.Sprintf("前池液位预降至 %.1fm 运行", targetLv),
				"reason":        fmt.Sprintf("未来6h预报降雨 %.1fmm，前池当前 %.2fm（警戒 %.1fm）", rain.Forecast6h, lv, alert),
			})
		}
	}
	sort.Slice(preItems, func(i, j int) bool {
		return preItems[i]["releaseM3"].(float64) > preItems[j]["releaseM3"].(float64)
	})
	if len(preItems) > 15 {
		preItems = preItems[:15]
	}

	// 2) F06 布防签到
	var deploys []DrFloodDeploy
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&deploys)
	deployIDs := make([]uint, 0, len(deploys))
	for _, deploy := range deploys {
		deployIDs = append(deployIDs, deploy.ID)
	}
	var checkIns []t29dr3CheckIn
	if len(deployIDs) > 0 {
		h.DB.Table("dr_flood_checkins_t29dr3").Where("deploy_id IN ? AND plant_id IN ?", deployIDs, ids).Order("as_of desc, id desc").Find(&checkIns)
	}
	latestCheckIn := map[uint]t29dr3CheckIn{}
	for _, checkIn := range checkIns {
		if _, ok := latestCheckIn[checkIn.DeployID]; !ok {
			latestCheckIn[checkIn.DeployID] = checkIn
		}
	}
	for i := range deploys {
		deploys[i].Source = "demo"
		deploys[i].Lng, deploys[i].Lat = 0, 0
		deploys[i].CheckedInAt = nil
		deploys[i].CheckedInQty, deploys[i].EventID = 0, 0
		deploys[i].Status = "待命"
		deploys[i].LocationSource = "missing"
		deploys[i].IsDemo = true
		deploys[i].Location = gin.H{"lng": nil, "lat": nil, "source": "missing", "isDemo": false, "asOf": nil}
		if checkIn, ok := latestCheckIn[deploys[i].ID]; ok {
			deploys[i].EventID = checkIn.EventID
			deploys[i].CheckedInAt = &checkIn.AsOf
			deploys[i].CheckedInQty = checkIn.Qty
			deploys[i].LocationSource = checkIn.Source
			deploys[i].IsDemo = checkIn.IsDemo
			deploys[i].AsOf = &checkIn.AsOf
			deploys[i].Status = "已到岗"
			if checkIn.Lng != nil && checkIn.Lat != nil {
				deploys[i].Lng, deploys[i].Lat = *checkIn.Lng, *checkIn.Lat
				deploys[i].Location = gin.H{"lng": checkIn.Lng, "lat": checkIn.Lat, "source": checkIn.Source, "isDemo": checkIn.IsDemo, "asOf": checkIn.AsOf}
			}
		}
	}
	checkedIn, pumping, totalAssigned, totalChecked := 0, 0, 0.0, 0.0
	for _, d := range deploys {
		totalAssigned += d.AssignedQty
		totalChecked += d.CheckedInQty
		if d.Status == "已到岗" || d.Status == "抽排中" {
			checkedIn++
		}
		if d.Status == "抽排中" {
			pumping++
		}
	}
	checkRate := 0.0
	if len(deploys) > 0 {
		checkRate = drRound2(float64(checkedIn) / float64(len(deploys)) * 100)
	}

	// 3) F07 积水事件闭环
	var events []DrFloodEvent
	h.DB.Where("plant_id IN ?", ids).Order("found_at desc").Find(&events)
	for i := range events {
		events[i].Source = "demo"
	}
	openCnt, sumDur, closedCnt := 0, 0, 0
	for _, ev := range events {
		if ev.Status != "drained" {
			openCnt++
		} else {
			closedCnt++
			sumDur += ev.DurationMin
		}
	}
	avgDur := 0.0
	if closedCnt > 0 {
		avgDur = drRound2(float64(sumDur) / float64(closedCnt))
	}

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"preEmpty": gin.H{
			"note":           "仅生成调度指令草稿（POST /drainage/dispatch/orders），不直接下发 PLC（F05）",
			"forecast6hMm":   rain.Forecast6h,
			"totalReleaseM3": drRound2(totalReleaseM3),
			"items":          preItems,
		},
		"deploy": gin.H{
			"source":            "demo",
			"measurementSource": "seed",
			"isDemo":            true,
			"asOf":              nil,
			"total":             len(deploys),
			"checkedIn":         checkedIn,
			"pumping":           pumping,
			"checkRatePct":      nil,
			"demoSummary":       gin.H{"checkRatePct": checkRate, "source": "seed", "isDemo": true, "asOf": nil},
			"assessment":        gin.H{"checkRatePct": nil, "eligibleDeploys": 0, "source": "missing", "isDemo": false, "asOf": nil},
			"assignedQty":       totalAssigned,
			"checkedInQty":      totalChecked,
			"items":             deploys,
		},
		"events": gin.H{
			"source":            "demo",
			"measurementSource": "seed",
			"isDemo":            true,
			"asOf":              nil,
			"total":             len(events),
			"openCount":         openCnt,
			"closedCount":       closedCnt,
			"avgDurationMin":    nil,
			"demoSummary":       gin.H{"avgDurationMin": avgDur, "source": "seed", "isDemo": true, "asOf": nil},
			"items":             events,
		},
	})
}
