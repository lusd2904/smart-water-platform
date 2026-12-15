package handler

// T29-B5 告警留痕、工单结案自动消警与驾驶舱指挥控制只读台账（A05 Task-5）
//
// 路由挂在 /api/biz/work 下，复用 h.bizAudit()、h.bizLoad()、bizMenuGuard("work")：
//   GET  /api/biz/work/alarms-enriched       只读查询带确认/关闭留痕字段的预警列表与汇总
//   GET  /api/biz/work/alarm-traces/:id      预警研判详情（含确认/关闭留痕、证据链、关联工单与可执行动作）
//   POST /api/biz/work/alarm-traces/:id/ack  确认预警并持久化 ackBy/ackAt
//   POST /api/biz/work/alarm-traces/:id/close 关闭预警并持久化 closer/closeReason/closedAt
//   POST /api/biz/work/alarm-traces/:id/towo 预警生成工单，未处理自动确认并记录确认与工单留痕
//   POST /api/biz/work/workorders/:id/sync-alarm 按已结案工单 ID 精确同步关联告警关闭留痕
//   GET  /api/biz/work/cockpit-cmds/summary  驾驶舱控制采纳/防汛响应/AI视觉处置汇总计数
//   GET  /api/biz/work/cockpit-cmds/controls 污水厂智能控制采纳日志（WwControlLog，按 PlantIDs 过滤）
//   GET  /api/biz/work/cockpit-cmds/floods   防汛应急响应与过程日志（HydFloodResponse + HydFloodLog，按 hydFloodResponseScope 过滤）
//   GET  /api/biz/work/cockpit-cmds/vision   AI 视觉事件处置台账（AIVisionEvent，按 PlantIDs 过滤）

import (
	"bytes"
	"fmt"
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

type t29b5SchemaState struct {
	workOrder bool
	alarm     bool
	trace     bool
	woLog     bool
	plant     bool
	org       bool
	control   bool
	flood     bool
	floodLog  bool
	vision    bool
}

var t29b5SchemaCache sync.Map // map[*gorm.DB]t29b5SchemaState, populated once during route registration.
var t29b5SchemaCacheInstall sync.Once

// t29b5AlarmTrace 告警确认/关闭/工单联动消警留痕扩展表（不修改 model.Alarm）
type t29b5AlarmTrace struct {
	model.Base
	AlarmID     uint       `gorm:"uniqueIndex" json:"alarmId"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	AckByID     uint       `json:"ackById"`
	AckBy       string     `gorm:"size:64" json:"ackBy"`
	AckAt       *time.Time `json:"ackAt"`
	CloseByID   uint       `json:"closeById"`
	Closer      string     `gorm:"size:64" json:"closer"`
	CloseReason string     `gorm:"type:text" json:"closeReason"`
	ClosedAt    *time.Time `json:"closedAt"`
	AutoClosed  bool       `json:"autoClosed"`
	WoID        uint       `json:"woId"`
	WoCode      string     `gorm:"size:32" json:"woCode"`
}

func (t29b5AlarmTrace) TableName() string { return "t29b5_alarm_traces" }

type t29b5AlarmRow struct {
	bizAlarmRow
	AckBy       string     `json:"ackBy,omitempty"`
	AckAt       *time.Time `json:"ackAt,omitempty"`
	Closer      string     `json:"closer,omitempty"`
	CloseReason string     `json:"closeReason,omitempty"`
	AutoClosed  bool       `json:"autoClosed,omitempty"`
}

type t29b5AlarmDetailData struct {
	model.Alarm
	AckBy       string     `json:"ackBy,omitempty"`
	AckAt       *time.Time `json:"ackAt,omitempty"`
	Closer      string     `json:"closer,omitempty"`
	CloseReason string     `json:"closeReason,omitempty"`
	AutoClosed  bool       `json:"autoClosed,omitempty"`
}

type t29b5FloodRow struct {
	HydFloodResponse
	Logs []HydFloodLog `json:"logs"`
}

type t29b5VisionRow struct {
	AIVisionEvent
	WoCode   string `json:"woCode,omitempty"`
	WoStatus string `json:"woStatus,omitempty"`
}

func init() {
	// Install before existing business routes are registered; only the two
	// work-order action paths below perform the targeted completion write.
	extRoutes = append([]func(*H, *gin.RouterGroup){func(h *H, a *gin.RouterGroup) {
		a.Use(h.t29b5WorkOrderTraceMiddleware())
	}}, extRoutes...)
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29b5Register(a)
	})
}

type t29b5ResponseWriter struct {
	gin.ResponseWriter
	body    bytes.Buffer
	status  int
	written bool
}

func (w *t29b5ResponseWriter) WriteHeader(status int) {
	if !w.written {
		w.status = status
	}
}
func (w *t29b5ResponseWriter) WriteHeaderNow() { w.written = true }
func (w *t29b5ResponseWriter) Write(b []byte) (int, error) {
	w.WriteHeaderNow()
	return w.body.Write(b)
}
func (w *t29b5ResponseWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *t29b5ResponseWriter) Status() int                       { return w.status }
func (w *t29b5ResponseWriter) Size() int {
	if !w.written {
		return -1
	}
	return w.body.Len()
}
func (w *t29b5ResponseWriter) Written() bool { return w.written }
func (w *t29b5ResponseWriter) Flush()        { w.WriteHeaderNow() }

func (h *H) t29b5WorkOrderTraceMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		if c.Request.Method != http.MethodPost || (path != "/api/biz/order/workorders/:id/action" && path != "/api/biz/work/board/:id/action") {
			c.Next()
			return
		}
		original := c.Writer
		captured := &t29b5ResponseWriter{ResponseWriter: original, status: http.StatusOK}
		c.Writer = captured
		defer func() { c.Writer = original }()
		c.Next()
		if captured.Status() >= 200 && captured.Status() < 300 {
			if _, err := h.t29b5SyncDoneWorkOrder(c); err != nil {
				captured.body.Reset()
				captured.written = false
				resp.Fail(c, 500, "工单已更新，关联告警同步失败，请重试同步")
			}
		}
		original.WriteHeader(captured.Status())
		_, _ = original.Write(captured.body.Bytes())
	}
}

func (h *H) t29b5Register(a *gin.RouterGroup) {
	if h.DB == nil {
		return
	}
	if err := h.DB.AutoMigrate(&t29b5AlarmTrace{}); err != nil {
		fmt.Println("t29b5 automigrate:", err)
	}
	t29b5InstallSchemaCache()

	w := a.Group("/biz/work", h.bizAudit(), h.bizLoad(), bizMenuGuard("work"))
	bizR(w, "GET", "/alarms-enriched", "预警留痕列表", h.t29b5AlarmsList)
	bizR(w, "GET", "/alarm-traces/:id", "预警留痕详情", h.t29b5AlarmDetail)
	bizR(w, "POST", "/alarm-traces/:id/ack", "确认预警(留痕)", bizNeed("work.alarm"), h.t29b5AlarmAck)
	bizR(w, "POST", "/alarm-traces/:id/close", "关闭预警(留痕)", bizNeed("work.alarm"), h.t29b5AlarmClose)
	bizR(w, "POST", "/alarm-traces/:id/towo", "预警生成工单(留痕)", bizNeed("order.create"), h.t29b5AlarmToWo)
	bizR(w, "POST", "/workorders/:id/sync-alarm", "工单结案同步消警", bizNeed("work.alarm"), h.t29b5SyncWorkOrderAlarm)

	bizR(w, "GET", "/cockpit-cmds/summary", "驾驶舱指挥台账汇总", h.t29b5CockpitSummary)
	bizR(w, "GET", "/cockpit-cmds/controls", "智能控制采纳台账", h.t29b5ControlLogs)
	bizR(w, "GET", "/cockpit-cmds/floods", "防汛应急响应台账", h.t29b5FloodResponses)
	bizR(w, "GET", "/cockpit-cmds/vision", "AI视觉处置台账", h.t29b5VisionEvents)
}

// Route modules migrate their own tables during registration. Wrap the final
// route callback so optional-table presence is cached after those migrations.
func t29b5InstallSchemaCache() {
	t29b5SchemaCacheInstall.Do(func() {
		if len(extRoutes) == 0 {
			return
		}
		idx := len(extRoutes) - 1
		last := extRoutes[idx]
		extRoutes[idx] = func(h *H, a *gin.RouterGroup) {
			last(h, a)
			t29b5CacheSchema(h.DB)
		}
	})
}

func t29b5CacheSchema(db *gorm.DB) {
	if db == nil {
		return
	}
	if _, loaded := t29b5SchemaCache.Load(db); loaded {
		return
	}
	state := t29b5SchemaState{
		workOrder: db.Migrator().HasTable(&model.WorkOrder{}),
		alarm:     db.Migrator().HasTable(&model.Alarm{}),
		trace:     db.Migrator().HasTable(&t29b5AlarmTrace{}),
		woLog:     db.Migrator().HasTable(&BizWoLog{}),
		plant:     db.Migrator().HasTable(&model.Plant{}),
		org:       db.Migrator().HasTable(&model.Org{}),
		control:   db.Migrator().HasTable(&WwControlLog{}),
		flood:     db.Migrator().HasTable(&HydFloodResponse{}),
		floodLog:  db.Migrator().HasTable(&HydFloodLog{}),
		vision:    db.Migrator().HasTable(&AIVisionEvent{}),
	}
	t29b5SchemaCache.LoadOrStore(db, state)
}

func t29b5Schema(db *gorm.DB) t29b5SchemaState {
	if db == nil {
		return t29b5SchemaState{}
	}
	if state, ok := t29b5SchemaCache.Load(db); ok {
		return state.(t29b5SchemaState)
	}
	return t29b5SchemaState{}
}

// ---------------------------------------------------------------- 告警留痕与工单结案联动消警

func t29b5ResolveWoDoneActor(tx *gorm.DB, w model.WorkOrder, hasWoLog bool) (string, uint, string) {
	reason := "关联工单 " + w.Code + " 已结案，系统自动消警"
	if hasWoLog {
		var lg BizWoLog
		if tx.Where("work_order_id = ? AND to_status = ?", w.ID, "done").Order("id desc").Limit(1).Find(&lg).Error == nil && lg.ID > 0 {
			if op := strings.TrimSpace(lg.Opinion); op != "" {
				reason += "（" + op + "）"
			}
			return lg.Actor, lg.ActorID, reason
		}
	}
	if w.Assignee != "" {
		return w.Assignee, 0, reason
	}
	return "系统联动", 0, reason
}

func (h *H) t29b5SyncDoneWorkOrder(c *gin.Context) (bool, error) {
	b := bizGet(c)
	schema := t29b5Schema(h.DB)
	if !schema.workOrder || !schema.alarm || !schema.trace {
		return false, fmt.Errorf("告警留痕表不可用")
	}
	var synced bool
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var w model.WorkOrder
		q := tx.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs)
		if b.self() {
			q = q.Where("(creator = ? OR assignee = ? OR assignee = '')", b.User.Name, b.User.Name)
		}
		if err := q.Limit(1).Find(&w).Error; err != nil {
			return err
		}
		if w.ID == 0 {
			return gorm.ErrRecordNotFound
		}
		if w.Status != "done" || w.AlarmID == 0 {
			return nil
		}
		actor, actorID, reason := t29b5ResolveWoDoneActor(tx, w, schema.woLog)
		if err := t29b5CloseAlarmByWO(tx, w, actor, actorID, reason); err != nil {
			return err
		}
		synced = true
		return nil
	})
	return synced, err
}

func (h *H) t29b5SyncWorkOrderAlarm(c *gin.Context) {
	synced, err := h.t29b5SyncDoneWorkOrder(c)
	if err == gorm.ErrRecordNotFound {
		resp.Fail(c, 404, "工单不存在或无权查看")
		return
	}
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"synced": synced})
}

func t29b5CloseAlarmByWO(tx *gorm.DB, w model.WorkOrder, closer string, closerID uint, reason string) error {
	if w.AlarmID == 0 {
		return nil
	}
	var a model.Alarm
	if err := tx.Where("id = ? AND plant_id = ?", w.AlarmID, w.PlantID).Limit(1).Find(&a).Error; err != nil {
		return err
	}
	if a.ID == 0 || a.Status == "closed" {
		return nil
	}
	now := time.Now()
	r := tx.Model(&model.Alarm{}).Where("id = ? AND status <> ?", a.ID, "closed").
		Updates(map[string]any{"status": "closed", "closed_at": now})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return nil
	}
	if strings.TrimSpace(closer) == "" {
		closer = "系统联动"
	}
	tr, err := t29b5UpsertTraceBaseE(tx, a.ID, a.PlantID)
	if err != nil {
		return err
	}
	upd := map[string]any{
		"close_by_id":  closerID,
		"closer":       closer,
		"close_reason": reason,
		"closed_at":    now,
		"auto_closed":  true,
		"wo_id":        w.ID,
		"wo_code":      w.Code,
	}
	if tr.AckAt == nil {
		upd["ack_by_id"] = closerID
		upd["ack_by"] = closer
		upd["ack_at"] = now
	}
	return tx.Model(&t29b5AlarmTrace{}).Where("id = ?", tr.ID).Updates(upd).Error
}

func t29b5UpsertTraceBaseE(tx *gorm.DB, alarmID, plantID uint) (t29b5AlarmTrace, error) {
	var tr t29b5AlarmTrace
	if err := tx.Where("alarm_id = ?", alarmID).Limit(1).Find(&tr).Error; err != nil {
		return tr, err
	}
	if tr.ID > 0 {
		return tr, nil
	}
	tr = t29b5AlarmTrace{AlarmID: alarmID, PlantID: plantID}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "alarm_id"}}, DoNothing: true}).Create(&tr).Error; err != nil {
		return tr, err
	}
	err := tx.Where("alarm_id = ?", alarmID).Limit(1).Find(&tr).Error
	return tr, err
}

func t29b5TraceMap(db *gorm.DB, alarmIDs []uint) map[uint]t29b5AlarmTrace {
	out := map[uint]t29b5AlarmTrace{}
	if db == nil || len(alarmIDs) == 0 || !t29b5Schema(db).trace {
		return out
	}
	var rows []t29b5AlarmTrace
	db.Where("alarm_id IN ?", alarmIDs).Find(&rows)
	for _, r := range rows {
		out[r.AlarmID] = r
	}
	return out
}

func t29b5EnrichAlarmRows(db *gorm.DB, base []bizAlarmRow) []t29b5AlarmRow {
	ids := make([]uint, 0, len(base))
	for _, r := range base {
		ids = append(ids, r.ID)
	}
	tm := t29b5TraceMap(db, ids)
	out := make([]t29b5AlarmRow, 0, len(base))
	for _, r := range base {
		row := t29b5AlarmRow{bizAlarmRow: r}
		if tr, ok := tm[r.ID]; ok {
			row.AckBy = tr.AckBy
			row.AckAt = tr.AckAt
			row.Closer = tr.Closer
			row.CloseReason = tr.CloseReason
			row.AutoClosed = tr.AutoClosed
			if row.ClosedAt == nil && tr.ClosedAt != nil {
				row.ClosedAt = tr.ClosedAt
			}
			if row.WoID == 0 && tr.WoID > 0 {
				row.WoID = tr.WoID
				row.WoCode = tr.WoCode
			}
		}
		out = append(out, row)
	}
	return out
}

func (h *H) t29b5WorkAlarmQuery(c *gin.Context) *gorm.DB {
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", mw.Get(c).PlantIDs)
	switch s := strings.TrimSpace(c.Query("status")); s {
	case "", "all":
	case "active":
		q = q.Where("status <> ?", "closed")
	default:
		q = q.Where("status = ?", s)
	}
	if s := c.Query("source"); s != "" {
		q = q.Where("source = ?", s)
	}
	if n, err := strconv.Atoi(c.Query("level")); err == nil && n > 0 {
		q = q.Where("level = ?", n)
	}
	if n, err := strconv.Atoi(c.Query("plantId")); err == nil && n > 0 {
		q = q.Where("plant_id = ?", n)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(title LIKE ? OR content LIKE ? OR category LIKE ?)", lk, lk, lk)
	}
	return q
}

func (h *H) t29b5AlarmsList(c *gin.Context) {
	sc := mw.Get(c)

	q := h.t29b5WorkAlarmQuery(c)
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	order := "created_at desc, id desc"
	if c.Query("status") == "open" {
		order = "level, created_at desc, id desc"
	}
	var list []model.Alarm
	q.Order(order).Offset((p - 1) * s).Limit(s).Find(&list)
	base := h.bizAlarmRows(list, h.plantNames(sc.PlantIDs))
	al, lv, src := h.wbAlarmCounts(sc.PlantIDs)
	resp.OK(c, gin.H{
		"list":           t29b5EnrichAlarmRows(h.DB, base),
		"total":          total,
		"alarmByStatus":  al,
		"openByLevel":    lv,
		"activeBySource": src,
	})
}

func (h *H) t29b5AlarmDetail(c *gin.Context) {
	b := bizGet(c)

	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	names := h.plantNames(b.sc.PlantIDs)
	a.PlantName = names[a.PlantID]

	ev := bizParseEvidence(a.Evidence)
	derived := len(ev) == 0
	if derived {
		if a.Source == "video" {
			ev = []bizEvidence{{Type: "video", Ref: "视觉识别告警", Desc: a.Content}}
		} else {
			ev = []bizEvidence{{Type: "rule", Ref: a.Category + "类阈值规则", Desc: a.Content}}
		}
	}
	now := time.Now()
	for i := range ev {
		e := &ev[i]
		switch e.Type {
		case "metric":
			var d model.MetricDef
			if h.DB.Where("code = ?", e.Ref).Limit(1).Find(&d); d.ID > 0 {
				e.Name, e.Unit, e.Limit = d.Name, d.Unit, d.Limit
			}
			if h.TS != nil {
				pts, _ := h.TS.Series(a.PlantID, e.Ref, now.Add(-24*time.Hour), now)
				for _, p := range pts {
					e.Series = append(e.Series, [2]any{p.TS.In(bizLoc).Format("01-02 15:04"), p.Value})
				}
				if n := len(pts); n > 0 {
					v := pts[n-1].Value
					e.Latest = &v
				}
			}
		case "model":
			var m model.AIModel
			if h.DB.Where("code = ?", e.Ref).Limit(1).Find(&m); m.ID > 0 {
				e.Name = m.Name
				e.Detail = strings.Trim(m.Algorithm+" · "+m.Scene, " ·")
			}
		}
	}

	var wo *bizWoRow
	var ws []model.WorkOrder
	h.bizWoQuery(b).Where("alarm_id = ?", a.ID).Order("id").Limit(1).Find(&ws)
	if len(ws) > 0 {
		r := h.bizWoRows(ws, names)[0]
		wo = &r
	}
	var woN int64
	h.DB.Model(&model.WorkOrder{}).Where("alarm_id = ?", a.ID).Count(&woN)

	acts := []string{}
	if b.can("work.alarm") {
		if a.Status == "open" {
			acts = append(acts, "ack")
		}
		if a.Status != "closed" {
			acts = append(acts, "close")
		}
	}
	if b.can("order.create") && woN == 0 && a.Status != "closed" {
		acts = append(acts, "towo")
	}

	prio := a.Level
	if prio < 1 || prio > 3 {
		prio = 2
	}
	draft := gin.H{
		"type":     bizAlarmWoTypeOf(a.Category),
		"title":    "处置：" + a.Title,
		"priority": prio,
		"content":  fmt.Sprintf("%s\n来源：%s · %s预警 · %s", a.Content, a.PlantName, bizAlarmSrcName[a.Source], bizAlarmLvName[a.Level]),
		"dueHours": h.bizFlowHours("workorder", prio),
	}

	var tr t29b5AlarmTrace
	if t29b5Schema(h.DB).trace {
		h.DB.Where("alarm_id = ?", a.ID).Limit(1).Find(&tr)
	}
	detail := t29b5AlarmDetailData{
		Alarm:       a,
		AckBy:       tr.AckBy,
		AckAt:       tr.AckAt,
		Closer:      tr.Closer,
		CloseReason: tr.CloseReason,
		AutoClosed:  tr.AutoClosed,
	}
	if detail.ClosedAt == nil && tr.ClosedAt != nil {
		detail.ClosedAt = tr.ClosedAt
	}

	resp.OK(c, gin.H{
		"alarm":        detail,
		"trace":        tr,
		"evidence":     ev,
		"derived":      derived,
		"workorder":    wo,
		"hasWorkorder": woN > 0,
		"actions":      acts,
		"woDraft":      draft,
	})
}

func (h *H) t29b5AlarmAck(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	now := time.Now()
	var tr t29b5AlarmTrace
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&model.Alarm{}).Where("id = ? AND status = ?", a.ID, "open").Update("status", "ack")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		var err error
		tr, err = t29b5UpsertTraceBaseE(tx, a.ID, a.PlantID)
		if err != nil {
			return err
		}
		return tx.Model(&t29b5AlarmTrace{}).Where("id = ?", tr.ID).Updates(map[string]any{
			"ack_by_id": b.User.ID,
			"ack_by":    b.User.Name,
			"ack_at":    now,
		}).Error
	})
	if err == gorm.ErrRecordNotFound {
		resp.Fail(c, 400, "该预警已确认或关闭")
		return
	}
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Where("alarm_id = ?", a.ID).Limit(1).Find(&tr)
	a.Status = "ack"
	resp.OK(c, t29b5AlarmDetailData{
		Alarm: a,
		AckBy: tr.AckBy,
		AckAt: tr.AckAt,
	})
}

func (h *H) t29b5AlarmClose(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&in)
	reason := strings.TrimSpace(in.Reason)
	now := time.Now()
	var tr t29b5AlarmTrace
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&model.Alarm{}).Where("id = ? AND status <> ?", a.ID, "closed").
			Updates(map[string]any{"status": "closed", "closed_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		var err error
		tr, err = t29b5UpsertTraceBaseE(tx, a.ID, a.PlantID)
		if err != nil {
			return err
		}
		return tx.Model(&t29b5AlarmTrace{}).Where("id = ?", tr.ID).Updates(map[string]any{
			"close_by_id":  b.User.ID,
			"closer":       b.User.Name,
			"close_reason": reason,
			"closed_at":    now,
			"auto_closed":  false,
		}).Error
	})
	if err == gorm.ErrRecordNotFound {
		resp.Fail(c, 400, "该预警已关闭")
		return
	}
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Where("alarm_id = ?", a.ID).Limit(1).Find(&tr)
	a.Status, a.ClosedAt = "closed", &now
	resp.OK(c, t29b5AlarmDetailData{
		Alarm:       a,
		AckBy:       tr.AckBy,
		AckAt:       tr.AckAt,
		Closer:      tr.Closer,
		CloseReason: tr.CloseReason,
		AutoClosed:  tr.AutoClosed,
	})
}

func (h *H) t29b5AlarmToWo(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	var in struct {
		Type     string  `json:"type"`
		Title    string  `json:"title"`
		Content  string  `json:"content"`
		Priority int     `json:"priority"`
		Assignee string  `json:"assignee"`
		DueHours float64 `json:"dueHours"`
	}
	_ = c.ShouldBindJSON(&in)
	typ, title, content, assignee := strings.TrimSpace(in.Type), strings.TrimSpace(in.Title), strings.TrimSpace(in.Content), strings.TrimSpace(in.Assignee)
	op := "由预警生成工单"
	if assignee != "" {
		op += "，派发给 " + assignee
	}
	var w model.WorkOrder
	now := time.Now()
	prio := in.Priority
	if prio == 0 {
		prio = a.Level
	}
	if prio < 1 || prio > 3 {
		prio = 2
	}
	dueHours := in.DueHours
	if dueHours <= 0 {
		dueHours = h.bizFlowHours("workorder", prio)
	}
	dueAt := now.Add(time.Duration(dueHours * float64(time.Hour)))
	orgPath := h.bizPlantOrgPath(a.PlantID)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var current model.Alarm
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", a.ID, a.PlantID).Limit(1).Find(&current).Error; err != nil {
			return err
		}
		if current.ID == 0 || current.Status == "closed" {
			return gorm.ErrRecordNotFound
		}
		var count int64
		if err := tx.Model(&model.WorkOrder{}).Where("alarm_id = ?", current.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return gorm.ErrDuplicatedKey
		}
		if typ == "" {
			typ = bizAlarmWoTypeOf(current.Category)
		}
		if title == "" {
			title = "处置：" + current.Title
		}
		if content == "" {
			content = current.Content
		}
		w = model.WorkOrder{Code: bizWoCode(), PlantID: current.PlantID, OrgPath: orgPath, AlarmID: current.ID,
			Type: typ, Title: title, Content: content, Priority: prio, Status: "pending", Assignee: assignee, Creator: b.User.Name, DueAt: &dueAt}
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		if err := tx.Create(&BizWoLog{WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title, Action: "alarm", ToStatus: "pending",
			ActorID: b.User.ID, Actor: b.User.Name, Opinion: op}).Error; err != nil {
			return err
		}
		updAlarm := map[string]any{}
		if current.Status == "open" {
			result := tx.Model(&model.Alarm{}).Where("id = ? AND status = ?", current.ID, "open").Update("status", "ack")
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			updAlarm["ack_by_id"], updAlarm["ack_by"], updAlarm["ack_at"] = b.User.ID, b.User.Name, now
		}
		tr, err := t29b5UpsertTraceBaseE(tx, current.ID, current.PlantID)
		if err != nil {
			return err
		}
		updAlarm["wo_id"], updAlarm["wo_code"] = w.ID, w.Code
		result := tx.Model(&t29b5AlarmTrace{}).Where("id = ?", tr.ID).Updates(updAlarm)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			resp.Fail(c, 400, "预警已关闭、不可见或已生成工单")
			return
		}
		if err == gorm.ErrDuplicatedKey {
			resp.Fail(c, 400, "该预警已生成过工单")
			return
		}
		resp.Fail(c, 500, err.Error())
		return
	}
	h.bizNotify(w.OrgPath, b.User.ID, "workorder", "新工单待接单："+w.Title, fmt.Sprintf("%s 发起，处理时限 %s。", b.User.Name, dueAt.In(bizLoc).Format("01-02 15:04")),
		fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), b.User.Name)
	resp.OK(c, w)
}

// ---------------------------------------------------------------- 驾驶舱指挥与控制采纳统一台账（只读）

func (h *H) t29b5PlantFilter(c *gin.Context, sc *mw.Scope) ([]uint, bool) {
	p := strings.TrimSpace(c.Query("plantId"))
	if p == "" {
		return sc.PlantIDs, true
	}
	id, err := strconv.ParseUint(p, 10, 32)
	if err != nil || id == 0 || !bizHasPlant(sc, uint(id)) {
		resp.Fail(c, 403, "无权访问该厂站")
		return nil, false
	}
	return []uint{uint(id)}, true
}

func (h *H) t29b5CockpitSummary(c *gin.Context) {
	sc := mw.Get(c)

	var ctrlTotal, ctrlAdopt, ctrlModify int64
	var avgSaving float64
	if len(sc.PlantIDs) > 0 && t29b5Schema(h.DB).control {
		h.DB.Model(&WwControlLog{}).Where("plant_id IN ?", sc.PlantIDs).Count(&ctrlTotal)
		h.DB.Model(&WwControlLog{}).Where("plant_id IN ? AND mode = ?", sc.PlantIDs, "采纳建议").Count(&ctrlAdopt)
		h.DB.Model(&WwControlLog{}).Where("plant_id IN ? AND mode = ?", sc.PlantIDs, "人工修改").Count(&ctrlModify)
		if ctrlTotal > 0 {
			h.DB.Model(&WwControlLog{}).Where("plant_id IN ?", sc.PlantIDs).Select("COALESCE(AVG(saving_pct), 0)").Scan(&avgSaving)
		}
	}

	var floodTotal, floodActive, floodLifted int64
	schema := t29b5Schema(h.DB)
	if schema.flood && schema.plant && schema.org {
		scope := hydFloodResponseScope(h, c)
		h.DB.Model(&HydFloodResponse{}).Scopes(scope).Count(&floodTotal)
		h.DB.Model(&HydFloodResponse{}).Scopes(scope).Where("status = ?", "active").Count(&floodActive)
		h.DB.Model(&HydFloodResponse{}).Scopes(scope).Where("status = ?", "lifted").Count(&floodLifted)
	}

	var visTotal, visPending, visConfirmed, visWo, visFalse int64
	if len(sc.PlantIDs) > 0 && t29b5Schema(h.DB).vision {
		h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ?", sc.PlantIDs).Count(&visTotal)
		h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "pending").Count(&visPending)
		h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "confirmed").Count(&visConfirmed)
		h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "workorder").Count(&visWo)
		h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "false").Count(&visFalse)
	}

	resp.OK(c, gin.H{
		"control": gin.H{
			"total":        ctrlTotal,
			"adoptCount":   ctrlAdopt,
			"modifyCount":  ctrlModify,
			"avgSavingPct": avgSaving,
		},
		"flood": gin.H{
			"total":       floodTotal,
			"activeCount": floodActive,
			"liftedCount": floodLifted,
		},
		"vision": gin.H{
			"total":          visTotal,
			"pendingCount":   visPending,
			"confirmedCount": visConfirmed,
			"workorderCount": visWo,
			"falseCount":     visFalse,
		},
	})
}

func (h *H) t29b5ControlLogs(c *gin.Context) {
	sc := mw.Get(c)
	pids, ok := h.t29b5PlantFilter(c, sc)
	if !ok {
		return
	}
	if len(pids) == 0 || !t29b5Schema(h.DB).control {
		resp.OK(c, gin.H{"list": []gin.H{}, "total": 0})
		return
	}
	q := h.DB.Model(&WwControlLog{}).Where("plant_id IN ?", pids)
	if v := strings.TrimSpace(c.Query("loop")); v != "" {
		q = q.Where("ctrl_loop = ?", v)
	}
	if v := strings.TrimSpace(c.Query("mode")); v != "" {
		q = q.Where("mode = ?", v)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(loop_name LIKE ? OR param LIKE ? OR user LIKE ? OR reason LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var rows []WwControlLog
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&rows)
	names := h.plantNames(sc.PlantIDs)
	out := make([]gin.H, 0, len(rows))
	for _, x := range rows {
		out = append(out, gin.H{
			"id":         x.ID,
			"plantId":    x.PlantID,
			"plantName":  names[x.PlantID],
			"loop":       x.Loop,
			"loopName":   x.LoopName,
			"param":      x.Param,
			"unit":       x.Unit,
			"before":     x.Before,
			"after":      x.After,
			"suggest":    x.Suggest,
			"savingPct":  x.SavingPct,
			"confidence": x.Confidence,
			"mode":       x.Mode,
			"user":       x.User,
			"reason":     x.Reason,
			"status":     x.Status,
			"createdAt":  x.CreatedAt,
		})
	}
	resp.OK(c, gin.H{"list": out, "total": total})
}

func (h *H) t29b5FloodResponses(c *gin.Context) {
	schema := t29b5Schema(h.DB)
	if !schema.flood || !schema.plant || !schema.org {
		resp.OK(c, gin.H{"list": []t29b5FloodRow{}, "total": 0})
		return
	}
	q := h.DB.Model(&HydFloodResponse{}).Scopes(hydFloodResponseScope(h, c))
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if lv, err := strconv.Atoi(c.Query("level")); err == nil && lv > 0 {
		q = q.Where("level = ?", lv)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(code LIKE ? OR org_name LIKE ? OR reason LIKE ? OR launcher LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var rows []HydFloodResponse
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&rows)

	ids := make([]uint, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	logMap := map[uint][]HydFloodLog{}
	if len(ids) > 0 && schema.floodLog {
		var logs []HydFloodLog
		h.DB.Where("response_id IN ?", ids).Order("created_at asc, id asc").Find(&logs)
		for _, lg := range logs {
			logMap[lg.ResponseID] = append(logMap[lg.ResponseID], lg)
		}
	}
	out := make([]t29b5FloodRow, 0, len(rows))
	for _, r := range rows {
		ls := logMap[r.ID]
		if ls == nil {
			ls = []HydFloodLog{}
		}
		out = append(out, t29b5FloodRow{HydFloodResponse: r, Logs: ls})
	}
	resp.OK(c, gin.H{"list": out, "total": total})
}

func (h *H) t29b5VisionEvents(c *gin.Context) {
	sc := mw.Get(c)
	pids, ok := h.t29b5PlantFilter(c, sc)
	if !ok {
		return
	}
	if len(pids) == 0 || !t29b5Schema(h.DB).vision {
		resp.OK(c, gin.H{"list": []t29b5VisionRow{}, "total": 0})
		return
	}
	q := h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ?", pids)
	if a := strings.TrimSpace(c.Query("algo")); a != "" {
		q = q.Where("algo = ?", a)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(camera_name LIKE ? OR algo_name LIKE ? OR location LIKE ? OR reviewer LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var rows []AIVisionEvent
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&rows)

	names := h.plantNames(sc.PlantIDs)
	woIDs := []uint{}
	for _, r := range rows {
		if r.WoID > 0 {
			woIDs = append(woIDs, r.WoID)
		}
	}
	woMap := map[uint]model.WorkOrder{}
	if len(woIDs) > 0 && t29b5Schema(h.DB).workOrder {
		var wos []model.WorkOrder
		h.DB.Where("id IN ? AND plant_id IN ?", woIDs, sc.PlantIDs).Find(&wos)
		for _, w := range wos {
			woMap[w.ID] = w
		}
	}
	out := make([]t29b5VisionRow, 0, len(rows))
	for _, r := range rows {
		r.PlantName = names[r.PlantID]
		row := t29b5VisionRow{AIVisionEvent: r}
		if w, ok := woMap[r.WoID]; ok {
			row.WoCode = w.Code
			row.WoStatus = w.Status
		}
		out = append(out, row)
	}
	resp.OK(c, gin.H{"list": out, "total": total})
}
