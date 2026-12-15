package handler

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Serialize local command transitions; durable event keys also reject duplicate ACKs.
var t29cmdTransitionMu sync.Mutex

type t29cmdDispatchReviewEvent struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"index:idx_t29cmd_review_scope,priority:1" json:"plantId"`
	Source      string    `gorm:"size:16;index:idx_t29cmd_review_scope,priority:2" json:"source"`
	OrderID     uint      `gorm:"index:idx_t29cmd_review_scope,priority:3" json:"orderId"`
	CommandID   string    `gorm:"size:64;index" json:"commandId,omitempty"`
	EventKey    *string   `gorm:"size:96;uniqueIndex" json:"-"`
	Event       string    `gorm:"size:32" json:"event"`
	Status      string    `gorm:"size:16" json:"status"`
	EventSource string    `gorm:"size:16" json:"eventSource"`
	ActorID     uint      `json:"actorId,omitempty"`
	ActorName   string    `gorm:"size:64" json:"actorName,omitempty"`
	Note        string    `gorm:"type:text" json:"note,omitempty"`
	Remark      string    `gorm:"type:text" json:"remark,omitempty"`
	Reason      string    `gorm:"type:text" json:"reason,omitempty"`
	OccurredAt  time.Time `gorm:"index" json:"occurredAt"`
}

func (t29cmdDispatchReviewEvent) TableName() string { return "t29cmd_dispatch_review_events" }

// One durable session per order; effect snapshots are archived explicitly after the window closes.
type t29cmdReviewRecord struct {
	SessionKey     string     `gorm:"size:40;primaryKey" json:"sessionKey"`
	Source         string     `gorm:"size:16;index" json:"source"`
	OrderID        uint       `gorm:"index" json:"id"`
	Code           string     `gorm:"size:32" json:"code"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	TargetType     string     `gorm:"size:16" json:"targetType"`
	TargetID       uint       `json:"targetId"`
	TargetName     string     `gorm:"size:128" json:"targetName"`
	Command        string     `gorm:"type:text" json:"command"`
	Status         string     `gorm:"size:16" json:"status"`
	CommandID      string     `gorm:"size:64" json:"commandId,omitempty"`
	CommandStatus  string     `gorm:"size:16" json:"commandStatus,omitempty"`
	CreatedAt      time.Time  `gorm:"index" json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	ExecutionAt    *time.Time `json:"executionAt"`
	ArchivedAt     *time.Time `json:"archivedAt"`
	EffectsPayload string     `gorm:"type:longtext" json:"-"`
}

func (t29cmdReviewRecord) TableName() string { return "t29cmd_dispatch_reviews" }

type t29cmdReviewNumber struct {
	Value  *float64   `json:"value"`
	Unit   string     `json:"unit"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
}
type t29cmdCodLoadWindow struct {
	InKgH      t29cmdReviewNumber `json:"inKgH"`
	OutKgH     t29cmdReviewNumber `json:"outKgH"`
	RemovedKgH t29cmdReviewNumber `json:"removedKgH"`
	CoverageH  int                `json:"coverageHours"`
}
type t29cmdCodLoadEffect struct {
	Unit   string              `json:"unit"`
	Note   string              `json:"note"`
	Before t29cmdCodLoadWindow `json:"before"`
	After  t29cmdCodLoadWindow `json:"after"`
}
type t29cmdWaterDepthPoint struct {
	PointID  uint               `json:"pointId"`
	Name     string             `json:"name"`
	Before   t29cmdReviewNumber `json:"before"`
	After    t29cmdReviewNumber `json:"after"`
	ChangeCm t29cmdReviewNumber `json:"changeCm"`
	Current  t29cmdReviewNumber `json:"current"`
}
type t29cmdWaterDepthEffect struct {
	Unit   string                  `json:"unit"`
	Note   string                  `json:"note"`
	Points []t29cmdWaterDepthPoint `json:"points"`
}
type t29cmdDispatchEffects struct {
	Anchor       time.Time              `json:"anchor"`
	AnchorSource string                 `json:"anchorSource"`
	WindowHours  int                    `json:"windowHours"`
	CodLoad      t29cmdCodLoadEffect    `json:"codLoad"`
	WaterDepth   t29cmdWaterDepthEffect `json:"waterDepth"`
}
type t29cmdReviewSession struct {
	t29cmdReviewRecord
	PlantName string                      `json:"plantName"`
	Events    []t29cmdDispatchReviewEvent `json:"events"`
	Effects   t29cmdDispatchEffects       `json:"effects"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if h != nil && h.DB != nil {
			if err := h.DB.AutoMigrate(&t29cmdDispatchReviewEvent{}, &t29cmdReviewRecord{}); err != nil {
				log.Printf("[dispatch] 复盘表初始化失败: %v", err)
			} else {
				dispatchCmdStart(h)
			}
		}
		g := a.Group("/biz", h.bizAudit(), h.bizLoad()).Group("/order", bizMenuGuard("order"))
		bizR(g, http.MethodGet, "/dispatch/reviews", "调度场次复盘", h.t29cmdDispatchReviewList)
		bizR(g, http.MethodGet, "/dispatch/:source/:id/review", "调度复盘详情", h.t29cmdDispatchReviewDetail)
		bizR(g, http.MethodPost, "/dispatch/:source/:id/archive", "调度复盘归档", h.t29cmdDispatchReviewArchive)
	})
}

func t29cmdSessionKey(source string, id uint) string {
	return source + "-" + strconv.FormatUint(uint64(id), 10)
}
func t29cmdRecordForOrder(o dispatchCmdOrder) t29cmdReviewRecord {
	return t29cmdReviewRecord{SessionKey: t29cmdSessionKey(o.Source, o.ID), Source: o.Source, OrderID: o.ID, Code: o.Code, PlantID: o.PlantID, TargetType: o.TargetType, TargetID: o.TargetID, TargetName: o.TargetName, Command: o.Command, Status: o.Status, CreatedAt: o.CreatedAt}
}

// The caller owns a transaction, so order, session and event either all commit or all roll back.
func t29cmdAppendDispatchReviewEvent(db *gorm.DB, event t29cmdDispatchReviewEvent) error {
	if db == nil {
		return errors.New("dispatch review storage unavailable")
	}
	order, err := dispatchCmdLoadOrder(&H{DB: db}, event.Source, strconv.FormatUint(uint64(event.OrderID), 10), []uint{event.PlantID})
	if err != nil {
		return err
	}
	record := t29cmdRecordForOrder(order)
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&record).Error; err != nil {
		return err
	}
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_key = ? AND plant_id = ?", record.SessionKey, event.PlantID).First(&record).Error; err != nil {
		return err
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now()
	}
	if event.CommandID != "" && record.CommandID != "" {
		if event.CommandID != record.CommandID {
			return errors.New("command session changed")
		}
		previous := dispatchCommand{Status: record.CommandStatus}
		if !dispatchCmdTransition(&previous, event.Status, event.EventSource, event.OccurredAt, event.Note) {
			return errors.New("command state changed")
		}
	}
	if err := db.Create(&event).Error; err != nil {
		return err
	}
	updates := map[string]any{"status": order.Status, "updated_at": time.Now()}
	if event.CommandID != "" {
		updates["command_id"] = event.CommandID
		updates["command_status"] = event.Status
	}
	if event.Status == "executing" && (record.ExecutionAt == nil || event.OccurredAt.Before(*record.ExecutionAt)) {
		updates["execution_at"] = event.OccurredAt
	}
	return db.Model(&record).Updates(updates).Error
}

func t29cmdReviewEvents(db *gorm.DB, source string, orderID, plantID uint) []t29cmdDispatchReviewEvent {
	events := []t29cmdDispatchReviewEvent{}
	if db != nil && db.Migrator().HasTable(&t29cmdDispatchReviewEvent{}) {
		db.Where("source = ? AND order_id = ? AND plant_id = ?", source, orderID, plantID).Order("occurred_at asc, id asc").Find(&events)
	}
	return events
}

func (h *H) t29cmdExecutionAnchor(source string, orderID uint, fallback time.Time) (time.Time, string) {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&t29cmdDispatchReviewEvent{}) {
		return fallback, "createdAt"
	}
	var event t29cmdDispatchReviewEvent
	if err := h.DB.Where("source = ? AND order_id = ? AND status = ?", source, orderID, "executing").Order("occurred_at asc, id asc").First(&event).Error; err == nil {
		return event.OccurredAt, "executionAt"
	}
	// Completion without a start is an explicitly labelled proxy, never an invented start time.
	if err := h.DB.Where("source = ? AND order_id = ? AND status = ?", source, orderID, "done").Order("occurred_at asc, id asc").First(&event).Error; err == nil {
		return event.OccurredAt, "completedAt"
	}
	return fallback, "createdAt"
}

func (h *H) t29cmdSession(record t29cmdReviewRecord) t29cmdReviewSession {
	anchor, src := h.t29cmdExecutionAnchor(record.Source, record.OrderID, record.CreatedAt)
	result := t29cmdReviewSession{t29cmdReviewRecord: record, PlantName: h.plantNames([]uint{record.PlantID})[record.PlantID], Events: t29cmdReviewEvents(h.DB, record.Source, record.OrderID, record.PlantID)}
	if record.ArchivedAt != nil && json.Unmarshal([]byte(record.EffectsPayload), &result.Effects) == nil {
		return result
	}
	result.Effects = t29cmdDispatchEffectsFor(h.DB, record.PlantID, record.TargetType, record.TargetID, anchor, src)
	return result
}

func (h *H) t29cmdDispatchReviewList(c *gin.Context) {
	source := c.Query("source")
	if source != "" && source != "supply" && source != "drainage" {
		resp.Fail(c, 400, "参数错误")
		return
	}
	q, ok := bizPlantScope(c, h.DB.Model(&t29cmdReviewRecord{}))
	if !ok {
		return
	}
	if source != "" {
		q = q.Where("source = ?", source)
	}
	from, to, ok := t29cmdReviewDateRange(c.Query("from"), c.Query("to"))
	if !ok {
		resp.Fail(c, 400, "时间范围格式应为 YYYY-MM-DD 或 RFC3339")
		return
	}
	if from != nil {
		q = q.Where("created_at >= ?", *from)
	}
	if to != nil {
		q = q.Where("created_at < ?", *to)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		resp.Fail(c, 503, "复盘记录表不可用")
		return
	}
	p, size := bizPageArgs(c)
	if p > 100000 {
		resp.Fail(c, 400, "页码过大")
		return
	}
	var records []t29cmdReviewRecord
	if err := q.Order("created_at desc, session_key asc").Offset((p - 1) * size).Limit(size).Find(&records).Error; err != nil {
		resp.Fail(c, 500, "复盘查询失败")
		return
	}
	sessions := make([]t29cmdReviewSession, 0, len(records))
	for _, record := range records {
		sessions = append(sessions, h.t29cmdSession(record))
	}
	resp.OK(c, gin.H{"list": sessions, "total": total})
}
func (h *H) t29cmdScopedReview(c *gin.Context) (t29cmdReviewRecord, error) {
	order, err := dispatchCmdLoadOrder(h, c.Param("source"), c.Param("id"), mw.Get(c).PlantIDs)
	if err != nil {
		return t29cmdReviewRecord{}, err
	}
	record := t29cmdRecordForOrder(order)
	var saved t29cmdReviewRecord
	err = h.DB.Where("session_key = ? AND plant_id = ?", record.SessionKey, record.PlantID).First(&saved).Error
	if err == nil {
		saved.Status = order.Status
		return saved, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return record, err
	}
	return record, nil
}
func (h *H) t29cmdDispatchReviewDetail(c *gin.Context) {
	record, err := h.t29cmdScopedReview(c)
	if err != nil {
		resp.Fail(c, 404, "复盘不存在或无权访问")
		return
	}
	resp.OK(c, h.t29cmdSession(record))
}
func (h *H) t29cmdDispatchReviewArchive(c *gin.Context) {
	if !bizCheckBtn(c, "order.dispatch.exec") {
		return
	}
	record, err := h.t29cmdScopedReview(c)
	if err != nil {
		resp.Fail(c, 404, "复盘不存在或无权访问")
		return
	}
	if record.Status != "done" && record.Status != "rejected" {
		resp.Fail(c, 409, "仅完成或驳回的场次可归档")
		return
	}
	if record.ArchivedAt != nil {
		resp.OK(c, h.t29cmdSession(record))
		return
	}
	session := h.t29cmdSession(record)
	if record.Status == "done" && (session.Effects.AnchorSource == "createdAt" || time.Now().Before(session.Effects.Anchor.Add(6*time.Hour))) {
		resp.Fail(c, 409, "执行后 6 小时窗口尚未结束，暂不能归档")
		return
	}
	payload, err := json.Marshal(session.Effects)
	if err != nil {
		resp.Fail(c, 500, "复盘归档失败")
		return
	}
	now := time.Now()
	record.ArchivedAt = &now
	record.EffectsPayload = string(payload)
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&record).Error; err != nil {
			return err
		}
		return tx.Model(&t29cmdReviewRecord{}).Where("session_key = ? AND plant_id = ? AND archived_at IS NULL", record.SessionKey, record.PlantID).Updates(map[string]any{"archived_at": now, "effects_payload": string(payload)}).Error
	})
	if err != nil {
		resp.Fail(c, 500, "复盘归档失败")
		return
	}
	resp.OK(c, h.t29cmdSession(record))
}
func t29cmdReviewDateRange(rawFrom, rawTo string) (*time.Time, *time.Time, bool) {
	parse := func(raw string, end bool) (*time.Time, bool) {
		if strings.TrimSpace(raw) == "" {
			return nil, true
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
			if v, err := time.Parse(layout, raw); err == nil {
				if end && layout == "2006-01-02" {
					v = v.AddDate(0, 0, 1)
				}
				return &v, true
			}
		}
		return nil, false
	}
	f, ok := parse(rawFrom, false)
	if !ok {
		return nil, nil, false
	}
	t, ok := parse(rawTo, true)
	if !ok || (f != nil && t != nil && !f.Before(*t)) {
		return nil, nil, false
	}
	return f, t, true
}

func t29cmdMissingNumber(unit string) t29cmdReviewNumber {
	return t29cmdReviewNumber{Unit: unit, Source: "missing"}
}
func t29cmdNumber(value float64, unit, source string, at time.Time) t29cmdReviewNumber {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return t29cmdMissingNumber(unit)
	}
	return t29cmdReviewNumber{Value: &value, Unit: unit, Source: source, IsDemo: source == "seed" || source == "estimated", AsOf: &at}
}
func t29cmdDispatchEffectsFor(db *gorm.DB, plantID uint, targetType string, targetID uint, anchor time.Time, anchorSource string) t29cmdDispatchEffects {
	return t29cmdDispatchEffects{Anchor: anchor, AnchorSource: anchorSource, WindowHours: 6, CodLoad: t29cmdCodLoad(db, plantID, anchor), WaterDepth: t29cmdWaterDepth(db, plantID, targetType, targetID, anchor)}
}

// Legacy history does not retain transport provenance. Its values remain illustrative
// estimates; they cannot become measured facts or assessment totals.
func t29cmdCodLoad(db *gorm.DB, plantID uint, anchor time.Time) t29cmdCodLoadEffect {
	result := t29cmdCodLoadEffect{Unit: "kg/h", Note: "负荷 = 同小时流量(m³/h) × COD(mg/L) ÷ 1000；出水负荷暂用同一进水流量估算。历史表无传输来源，标为估算，不用于考核。", Before: t29cmdMissingCodWindow(), After: t29cmdMissingCodWindow()}
	if db == nil || !db.Migrator().HasTable(&model.MetricPoint{}) {
		return result
	}
	var rows []model.MetricPoint
	if err := db.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts < ?", plantID, []string{"inflow", "cod_in", "cod_out"}, anchor.Add(-6*time.Hour), anchor.Add(6*time.Hour)).Order("ts,id").Find(&rows).Error; err != nil {
		return result
	}
	// Bucket relative to the exact execution time, preserving half-open before/after windows.
	buckets := map[int]map[string][]model.MetricPoint{}
	for _, row := range rows {
		if row.Value < 0 || math.IsNaN(row.Value) || math.IsInf(row.Value, 0) {
			continue
		}
		k := int(math.Floor(row.TS.Sub(anchor).Hours()))
		if buckets[k] == nil {
			buckets[k] = map[string][]model.MetricPoint{}
		}
		buckets[k][row.Code] = append(buckets[k][row.Code], row)
	}
	result.Before = t29cmdCodWindowFor(buckets, -6, 0)
	result.After = t29cmdCodWindowFor(buckets, 0, 6)
	return result
}
func t29cmdMissingCodWindow() t29cmdCodLoadWindow {
	return t29cmdCodLoadWindow{InKgH: t29cmdMissingNumber("kg/h"), OutKgH: t29cmdMissingNumber("kg/h"), RemovedKgH: t29cmdMissingNumber("kg/h")}
}
func t29cmdCodWindowFor(buckets map[int]map[string][]model.MetricPoint, from, to int) t29cmdCodLoadWindow {
	result := t29cmdMissingCodWindow()
	inSum, outSum := 0.0, 0.0
	var asOf time.Time
	avg := func(rows []model.MetricPoint) float64 {
		sum := 0.0
		for _, r := range rows {
			sum += r.Value
			if r.TS.After(asOf) {
				asOf = r.TS
			}
		}
		return sum / float64(len(rows))
	}
	for k := from; k < to; k++ {
		b := buckets[k]
		if len(b["inflow"]) == 0 || len(b["cod_in"]) == 0 || len(b["cod_out"]) == 0 {
			continue
		}
		q := avg(b["inflow"])
		inSum += q * avg(b["cod_in"]) / 1000
		outSum += q * avg(b["cod_out"]) / 1000
		result.CoverageH++
	}
	if result.CoverageH > 0 {
		n := float64(result.CoverageH)
		result.InKgH = t29cmdNumber(inSum/n, "kg/h", "estimated", asOf)
		result.OutKgH = t29cmdNumber(outSum/n, "kg/h", "estimated", asOf)
		result.RemovedKgH = t29cmdNumber((inSum-outSum)/n, "kg/h", "estimated", asOf)
	}
	return result
}

type t29cmdSamplingPeriod struct {
	PointCode string
	SampleSec int
}

type t29cmdLatestPoint struct {
	PointCode string
	Value     *float64
	Q         int
	DevTS     *time.Time
	RecvTS    time.Time
	Source    string
}

// Latest telemetry is a separate observation, never a substitute for either 6h average.
func t29cmdLatest(db *gorm.DB, plantID uint, codes []string) map[string]t29cmdReviewNumber {
	result := map[string]t29cmdReviewNumber{}
	if db == nil || len(codes) == 0 || !db.Migrator().HasTable("iot_point_latest") {
		return result
	}
	periods := map[string]time.Duration{}
	if db.Migrator().HasTable(&IotBind{}) && db.Migrator().HasTable(&IotProperty{}) && db.Migrator().HasTable(&IotDevice{}) {
		var configs []t29cmdSamplingPeriod
		err := db.Raw("SELECT b.target_code AS point_code,MAX(p.sample_sec) AS sample_sec FROM iot_bind b JOIN iot_device d ON d.iot_code=b.iot_code AND d.product_key=b.product_key JOIN iot_property p ON p.product_key=b.product_key AND p.code=b.prop_code WHERE d.plant_id = ? AND b.target = ? AND b.target_code IN ? GROUP BY b.target_code", plantID, "monitor", codes).Scan(&configs).Error
		if err == nil {
			for _, config := range configs {
				if config.SampleSec > 0 && config.SampleSec <= 86400 {
					periods[config.PointCode] = time.Duration(config.SampleSec) * 3 * time.Second
				}
			}
		}
	}
	var rows []t29cmdLatestPoint
	now := time.Now()
	if err := db.Raw("SELECT point_code,value,q,dev_ts,recv_ts,source FROM iot_point_latest WHERE plant_id = ? AND point_code IN ?", plantID, codes).Scan(&rows).Error; err != nil {
		return result
	}
	for _, row := range rows {
		freshFor := 15 * time.Minute
		if periods[row.PointCode] > freshFor {
			freshFor = periods[row.PointCode]
		}
		if row.Value == nil || row.Q != 0 || row.RecvTS.Before(now.Add(-freshFor)) || row.RecvTS.After(now.Add(time.Minute)) {
			continue
		}
		src := "seed"
		switch row.Source {
		case "mqtt":
			src = "measured"
		case "simulated", "demo_feed", "seed":
		default:
			continue
		}
		at := row.RecvTS
		if row.DevTS != nil && !row.DevTS.IsZero() {
			at = *row.DevTS
		}
		if at.After(now.Add(time.Minute)) {
			continue
		}
		result[row.PointCode] = t29cmdNumber(*row.Value, "cm", src, at)
	}
	return result
}
func t29cmdWaterDepth(db *gorm.DB, plantID uint, targetType string, targetID uint, anchor time.Time) t29cmdWaterDepthEffect {
	result := t29cmdWaterDepthEffect{Unit: "cm", Note: "前后各 6 小时平均水深；历史易涝点读数为演示种子。当前物联网值单列，不能替代历史窗口。", Points: []t29cmdWaterDepthPoint{}}
	if db == nil || !db.Migrator().HasTable(&DrWaterlogPoint{}) {
		return result
	}
	var points []DrWaterlogPoint
	q := db.Where("plant_id = ?", plantID)
	if targetType == "pump" && targetID != 0 {
		q = q.Where("pump_id = ?", targetID)
	}
	if err := q.Order("id").Limit(100).Find(&points).Error; err != nil {
		return result
	}
	ids := []uint{}
	codes := []string{}
	for _, p := range points {
		ids = append(ids, p.ID)
		codes = append(codes, iotPtCode("W", p.ID, "d"))
	}
	latest := t29cmdLatest(db, plantID, codes)
	readings := []DrWaterlogReading{}
	if len(ids) > 0 && db.Migrator().HasTable(&DrWaterlogReading{}) {
		db.Where("point_id IN ? AND ts >= ? AND ts < ?", ids, anchor.Add(-6*time.Hour), anchor.Add(6*time.Hour)).Order("ts").Find(&readings)
	}
	before, after := map[uint][]DrWaterlogReading{}, map[uint][]DrWaterlogReading{}
	for _, r := range readings {
		if r.Depth < 0 {
			continue
		}
		if r.TS.Before(anchor) {
			before[r.PointID] = append(before[r.PointID], r)
		} else {
			after[r.PointID] = append(after[r.PointID], r)
		}
	}
	for _, p := range points {
		b, a := t29cmdDepthAverage(before[p.ID]), t29cmdDepthAverage(after[p.ID])
		change := t29cmdMissingNumber("cm")
		if b.Value != nil && a.Value != nil {
			change = t29cmdNumber(*a.Value-*b.Value, "cm", "seed", *a.AsOf)
		}
		current := t29cmdMissingNumber("cm")
		if v, ok := latest[iotPtCode("W", p.ID, "d")]; ok {
			current = v
		}
		result.Points = append(result.Points, t29cmdWaterDepthPoint{PointID: p.ID, Name: p.Name, Before: b, After: a, ChangeCm: change, Current: current})
	}
	return result
}
func t29cmdDepthAverage(rows []DrWaterlogReading) t29cmdReviewNumber {
	if len(rows) == 0 {
		return t29cmdMissingNumber("cm")
	}
	sum := 0.0
	var at time.Time
	for _, r := range rows {
		sum += r.Depth
		if r.TS.After(at) {
			at = r.TS
		}
	}
	return t29cmdNumber(sum/float64(len(rows)), "cm", "seed", at)
}

func (h *H) t29cmdApplyManualDispatchStatus(tx *gorm.DB, c *gin.Context, source string, orderID uint, status, note, remark, reason string, at time.Time) (bizDispRow, error) {
	ids := mw.Get(c).PlantIDs
	actor := bizGet(c)
	username := actor.User.Name
	var row bizDispRow
	switch source {
	case "supply":
		var order SupDispatchOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id IN ?", orderID, ids).First(&order).Error; err != nil {
			return row, err
		}
		capability, ok := supDispFlow[order.Status][status]
		if !ok {
			return row, errors.New("当前状态不能执行该操作")
		}
		updates := map[string]any{"status": status, "updated_at": at}
		if capability == "dispIssue" {
			updates["approver"] = username
		} else {
			updates["executor"] = username
		}
		r := tx.Model(&order).Where("status = ?", order.Status).Updates(updates)
		if r.Error != nil {
			return row, r.Error
		}
		if r.RowsAffected == 0 {
			return row, errors.New("指令状态已变化，请刷新")
		}
		if err := tx.First(&order, order.ID).Error; err != nil {
			return row, err
		}
		row = bizSupDispRow(order)
	case "drainage":
		var order DrDispatchOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id IN ?", orderID, ids).First(&order).Error; err != nil {
			return row, err
		}
		allowed := false
		for _, next := range drDispFlow[order.Status] {
			allowed = allowed || next == status
		}
		if !allowed {
			return row, errors.New("当前状态不能执行该操作")
		}
		r := tx.Model(&order).Where("status = ?", order.Status).Updates(map[string]any{"status": status, "updated_at": at})
		if r.Error != nil {
			return row, r.Error
		}
		if r.RowsAffected == 0 {
			return row, errors.New("指令状态已变化，请刷新")
		}
		if err := tx.First(&order, order.ID).Error; err != nil {
			return row, err
		}
		row = bizDrDispRow(order)
	default:
		return row, errors.New("参数错误")
	}
	err := t29cmdAppendDispatchReviewEvent(tx, t29cmdDispatchReviewEvent{PlantID: row.PlantID, Source: source, OrderID: row.ID, Event: "manual_status", Status: status, EventSource: "manual", ActorID: mw.Get(c).UserID, ActorName: username, Note: note, Remark: remark, Reason: reason, OccurredAt: at})
	return row, err
}
