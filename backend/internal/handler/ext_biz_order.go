package handler

// T17 业务办理端 —— 工单任务：工单办理（列表/详情/流转/督办/退回）、任务中心（我的任务、周期任务模板、超时督办）
//
// 工单状态流转复用 handler.go 的 woFlow（draft→pending→processing→review→done，review 可退回 processing），
// 本文件只定义「动作 → 目标状态 + 所需按钮」，状态是否可达一律以 woFlow 为准；每个动作写一条 biz_wo_logs。

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BizWoLog 工单流转日志
type BizWoLog struct {
	model.Base
	WorkOrderID uint   `gorm:"index" json:"workOrderId"`
	PlantID     uint   `gorm:"index" json:"plantId"`
	WoCode      string `gorm:"size:32" json:"woCode"`
	WoTitle     string `gorm:"size:255" json:"woTitle"`
	Action      string `gorm:"size:16;index" json:"action"`
	FromStatus  string `gorm:"size:16" json:"fromStatus"`
	ToStatus    string `gorm:"size:16" json:"toStatus"`
	ActorID     uint   `gorm:"index" json:"actorId"`
	Actor       string `gorm:"size:64" json:"actor"`
	Opinion     string `gorm:"type:text" json:"opinion"`
}

func (BizWoLog) TableName() string { return "biz_wo_logs" }

// BizTaskTemplate 周期任务模板（挂在组织节点上，对该节点以下全部厂站生效）
type BizTaskTemplate struct {
	model.Base
	OrgPath string `gorm:"size:255;index" json:"-"`
	OrgName string `gorm:"size:128" json:"orgName"`
	Title   string `gorm:"size:255" json:"title"`
	Kind    string `gorm:"size:16" json:"kind"`  // 化验|巡检|保养|安全|加药
	Cycle   string `gorm:"size:16" json:"cycle"` // daily|weekly|monthly
	DueHour int    `json:"dueHour"`              // 截止钟点（周期首日起算）
	Detail  string `gorm:"type:text" json:"detail"`
	Enabled bool   `json:"enabled"`
	Creator string `gorm:"size:64" json:"creator"`
}

func (BizTaskTemplate) TableName() string { return "biz_task_templates" }

// BizTask 由模板按周期生成的任务实例（模板+厂+周期唯一，生成幂等）
type BizTask struct {
	model.Base
	TemplateID uint       `gorm:"uniqueIndex:idx_biz_task_once,priority:1" json:"templateId"`
	PlantID    uint       `gorm:"uniqueIndex:idx_biz_task_once,priority:2;index" json:"plantId"`
	Period     string     `gorm:"size:16;uniqueIndex:idx_biz_task_once,priority:3" json:"period"`
	Title      string     `gorm:"size:255" json:"title"`
	Kind       string     `gorm:"size:16" json:"kind"`
	DueAt      time.Time  `gorm:"index" json:"dueAt"`
	Status     string     `gorm:"size:16;index" json:"status"` // todo|done
	Assignee   string     `gorm:"size:64" json:"assignee"`
	DoneByID   uint       `gorm:"index" json:"doneById"`
	DoneBy     string     `gorm:"size:64" json:"doneBy"`
	DoneAt     *time.Time `json:"doneAt"`
	Result     string     `gorm:"type:text" json:"result"`
	Supervise  int        `json:"supervise"`
	PlantName  string     `gorm:"-" json:"plantName,omitempty"`
	Overdue    bool       `gorm:"-" json:"overdue"`
}

func (BizTask) TableName() string { return "biz_tasks" }

var bizWoActionName = map[string]string{"create": "发起工单", "confirm": "确认派发", "accept": "接单", "submit": "提交审核", "approve": "审核结案",
	"reject": "退回重办", "supervise": "督办", "comment": "处理意见", "assign": "改派", "towo": "巡检转工单", "alarm": "预警转工单"}

// bizWoActs 动作定义：to 非空的动作改状态，且 from→to 必须是 woFlow 中的合法流转
var bizWoActs = []struct{ code, from, to, btn string }{
	{"confirm", "draft", "pending", "order.handle"},
	{"accept", "pending", "processing", "order.handle"},
	{"submit", "processing", "review", "order.handle"},
	{"approve", "review", "done", "order.review"},
	{"reject", "review", "processing", "order.review"},
	{"assign", "", "", "order.handle"},
	{"supervise", "", "", "order.supervise"},
	{"comment", "", "", "order.comment"},
}

var bizAlarmWoType = map[string]string{"设备": "维修", "管网": "养护", "排水户": "执法检查", "排口": "溯源排查", "水质": "工艺调整", "工艺": "工艺调整", "安全": "安全", "能耗": "工艺调整"}

func bizWoFlowOK(from, to string) bool {
	for _, s := range woFlow[from] {
		if s == to {
			return true
		}
	}
	return false
}

// woActions 当前用户对该工单可执行的动作（前端按此显示按钮，后端按此校验）
func (b *bizCtx) woActions(w model.WorkOrder) []string {
	out := []string{}
	for _, a := range bizWoActs {
		if !b.can(a.btn) {
			continue
		}
		if a.to != "" {
			if w.Status != a.from || !bizWoFlowOK(a.from, a.to) {
				continue
			}
		} else if w.Status == "done" && a.code != "comment" {
			continue
		}
		if a.code == "assign" && w.Status != "pending" && w.Status != "processing" {
			continue
		}
		out = append(out, a.code)
	}
	return out
}

// ---------------------------------------------------------------- 注册

func (h *H) bizRegOrder(g *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizWoLog{}, &BizTaskTemplate{}, &BizTask{}); err != nil {
		fmt.Println("biz order automigrate:", err)
	}
	bizR(g, "GET", "/workorders", "工单列表", h.bizWoList)
	bizR(g, "GET", "/workorders/:id", "工单详情", h.bizWoDetail)
	bizR(g, "POST", "/workorders", "新建工单", bizNeed("order.create"), h.bizWoCreate)
	bizR(g, "POST", "/workorders/:id/action", "工单流转", h.bizWoAction)
	bizR(g, "GET", "/assignees", "处理人候选", h.bizAssignees)
	bizR(g, "GET", "/overdue", "超时督办清单", h.bizOverdue)
	bizR(g, "GET", "/tasks", "任务列表", h.bizTasks)
	bizR(g, "POST", "/tasks/:id/done", "完成任务", bizNeed("task.done"), h.bizTaskDone)
	h.bizRegOrderT223(g) // T22-3：漏损工单、调度指令台账
	bizR(g, "POST", "/tasks/:id/supervise", "任务督办", bizNeed("task.supervise"), h.bizTaskSupervise)
	bizR(g, "GET", "/templates", "周期任务模板", h.bizTemplates)
	bizR(g, "POST", "/templates", "新增任务模板", bizNeed("task.template.edit"), h.bizTemplateSave)
	bizR(g, "PUT", "/templates/:id", "修改任务模板", bizNeed("task.template.edit"), h.bizTemplateSave)
	bizR(g, "POST", "/alarms/:id/ack", "确认预警", h.bizAlarmAck) // 函数内校验 order.handle 或 order.supervise
	bizR(g, "POST", "/alarms/:id/towo", "预警转工单", bizNeed("order.create"), h.bizAlarmToWo)
	if h.DemoSeedEnabled() {
		h.bizSeedOrder()
	}
}

// ---------------------------------------------------------------- 工单

func (h *H) bizWoQuery(b *bizCtx) *gorm.DB {
	q := h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if b.self() {
		q = q.Where("(creator = ? OR assignee = ? OR assignee = '')", b.User.Name, b.User.Name)
	}
	return q
}

type bizWoRow struct {
	model.WorkOrder
	StatusName string `json:"statusName"`
	Overdue    bool   `json:"overdue"`
	Supervise  int64  `json:"supervise"`
}

func (h *H) bizWoRows(list []model.WorkOrder, names map[uint]string) []bizWoRow {
	ids := []uint{}
	for _, w := range list {
		ids = append(ids, w.ID)
	}
	type cnt struct {
		WorkOrderID uint
		N           int64
	}
	var cs []cnt
	if len(ids) > 0 {
		h.DB.Model(&BizWoLog{}).Select("work_order_id, count(*) as n").Where("work_order_id IN ? AND action = ?", ids, "supervise").Group("work_order_id").Scan(&cs)
	}
	cm := map[uint]int64{}
	for _, x := range cs {
		cm[x.WorkOrderID] = x.N
	}
	now := time.Now()
	out := []bizWoRow{}
	for _, w := range list {
		w.PlantName = names[w.PlantID]
		out = append(out, bizWoRow{WorkOrder: w, StatusName: bizWoStatusName[w.Status], Overdue: w.Status != "done" && w.DueAt != nil && w.DueAt.Before(now), Supervise: cm[w.ID]})
	}
	return out
}

func (h *H) bizWoList(c *gin.Context) {
	b := bizGet(c)
	q := h.bizWoQuery(b)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(title LIKE ? OR code LIKE ? OR assignee LIKE ?)", lk, lk, lk)
	}
	if c.Query("overdue") == "1" {
		q = q.Where("status <> ? AND due_at IS NOT NULL AND due_at < ?", "done", time.Now())
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []model.WorkOrder
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	var cnt []kv
	h.bizWoQuery(b).Select("status as k, count(*) as n").Group("status").Scan(&cnt)
	var overdue int64
	h.bizWoQuery(b).Where("status <> ? AND due_at IS NOT NULL AND due_at < ?", "done", time.Now()).Count(&overdue)
	resp.OK(c, gin.H{"list": h.bizWoRows(list, h.plantNames(b.sc.PlantIDs)), "total": total, "statusCount": cnt, "overdue": overdue})
}

func (h *H) bizWoGet(c *gin.Context, b *bizCtx) (model.WorkOrder, bool) {
	var w model.WorkOrder
	h.bizWoQuery(b).Where("id = ?", c.Param("id")).Limit(1).Find(&w)
	if w.ID == 0 {
		resp.Fail(c, 404, "工单不存在或无权查看")
		return w, false
	}
	return w, true
}

func (h *H) bizWoDetail(c *gin.Context) {
	b := bizGet(c)
	w, ok := h.bizWoGet(c, b)
	if !ok {
		return
	}
	var logs []BizWoLog
	h.DB.Where("work_order_id = ?", w.ID).Order("created_at, id").Find(&logs)
	var alarm any
	if w.AlarmID > 0 {
		var a model.Alarm
		if h.DB.Limit(1).Find(&a, w.AlarmID); a.ID > 0 {
			alarm = a
		}
	}
	rows := h.bizWoRows([]model.WorkOrder{w}, h.plantNames(b.sc.PlantIDs))
	resp.OK(c, gin.H{"workorder": rows[0], "logs": logs, "actions": b.woActions(w), "alarm": alarm, "flow": h.bizFlowDef("workorder").Nodes})
}

var bizWoSeq uint32

func bizWoCode() string {
	n := atomic.AddUint32(&bizWoSeq, 1) % 100
	return fmt.Sprintf("WO%s%02d", bizNow().Format("060102150405"), n)
}

// bizCreateWO 业务端统一建单：直接进入 pending（已确认派发），时限取「流程配置-工单流程」的节点时限之和
func (h *H) bizCreateWO(b *bizCtx, pid uint, typ, title, content string, prio int, assignee string, dueHours float64, alarmID uint, logAct, opinion string) (model.WorkOrder, error) {
	if prio < 1 || prio > 3 {
		prio = 2
	}
	if dueHours <= 0 {
		dueHours = h.bizFlowHours("workorder", prio)
	}
	due := time.Now().Add(time.Duration(dueHours * float64(time.Hour)))
	w := model.WorkOrder{Code: bizWoCode(), PlantID: pid, OrgPath: h.bizPlantOrgPath(pid), AlarmID: alarmID, Type: typ, Title: title, Content: content,
		Priority: prio, Status: "pending", Assignee: assignee, Creator: b.User.Name, DueAt: &due}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		return tx.Create(&BizWoLog{WorkOrderID: w.ID, PlantID: pid, WoCode: w.Code, WoTitle: w.Title, Action: logAct, ToStatus: "pending",
			ActorID: b.User.ID, Actor: b.User.Name, Opinion: opinion}).Error
	})
	if err == nil {
		h.bizNotify(w.OrgPath, b.User.ID, "workorder", "新工单待接单："+w.Title, fmt.Sprintf("%s 发起，处理时限 %s。", b.User.Name, due.In(bizLoc).Format("01-02 15:04")),
			fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), b.User.Name)
	}
	return w, err
}

func (h *H) bizWoCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID  uint    `json:"plantId"`
		Type     string  `json:"type"`
		Title    string  `json:"title"`
		Content  string  `json:"content"`
		Priority int     `json:"priority"`
		Assignee string  `json:"assignee"`
		DueHours float64 `json:"dueHours"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Title) == "" {
		resp.Fail(c, 400, "工单标题必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站创建工单")
		return
	}
	if in.Type == "" {
		in.Type = "维修"
	}
	w, err := h.bizCreateWO(b, in.PlantID, in.Type, strings.TrimSpace(in.Title), in.Content, in.Priority, strings.TrimSpace(in.Assignee), in.DueHours, 0, "create", "")
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, w)
}

func (h *H) bizWoAction(c *gin.Context) {
	b := bizGet(c)
	w, ok := h.bizWoGet(c, b)
	if !ok {
		return
	}
	var in struct {
		Action   string `json:"action"`
		Opinion  string `json:"opinion"`
		Assignee string `json:"assignee"`
	}
	c.ShouldBindJSON(&in)
	in.Opinion, in.Assignee = strings.TrimSpace(in.Opinion), strings.TrimSpace(in.Assignee)
	idx := -1
	for i, a := range bizWoActs {
		if a.code == in.Action {
			idx = i
		}
	}
	if idx < 0 {
		resp.Fail(c, 400, "未知动作："+in.Action)
		return
	}
	def := bizWoActs[idx]
	if !b.can(def.btn) {
		resp.Fail(c, 403, "无操作权限："+bizWoActionName[def.code])
		return
	}
	allowed := false
	for _, a := range b.woActions(w) {
		allowed = allowed || a == def.code
	}
	if !allowed {
		resp.Fail(c, 400, fmt.Sprintf("工单当前为「%s」，不能执行「%s」", bizWoStatusName[w.Status], bizWoActionName[def.code]))
		return
	}
	upd := map[string]any{}
	switch def.code {
	case "accept":
		if w.Assignee == "" { // 未指派时由接单人承接；已指派的保持原处理人
			upd["assignee"] = b.User.Name
		}
	case "assign":
		if in.Assignee == "" {
			resp.Fail(c, 400, "请填写改派的处理人")
			return
		}
		upd["assignee"] = in.Assignee
		in.Opinion = strings.TrimSpace("改派给 " + in.Assignee + "。" + in.Opinion)
	case "reject", "supervise", "comment":
		if in.Opinion == "" {
			resp.Fail(c, 400, "请填写"+map[string]string{"reject": "退回原因", "supervise": "督办意见", "comment": "处理意见"}[def.code])
			return
		}
	case "submit":
		if in.Opinion == "" {
			resp.Fail(c, 400, "请填写处理结果")
			return
		}
	}
	if def.to != "" {
		upd["status"] = def.to
	}
	to := w.Status
	if def.to != "" {
		to = def.to
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if len(upd) > 0 {
			r := tx.Model(&model.WorkOrder{}).Where("id = ? AND status = ?", w.ID, w.Status).Updates(upd)
			if r.Error != nil {
				return r.Error
			}
			if def.to != "" && r.RowsAffected == 0 {
				return fmt.Errorf("工单状态已被他人更新，请刷新后重试")
			}
		}
		return tx.Create(&BizWoLog{WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title, Action: def.code, FromStatus: w.Status, ToStatus: to,
			ActorID: b.User.ID, Actor: b.User.Name, Opinion: in.Opinion}).Error
	})
	if err != nil {
		resp.Fail(c, 409, err.Error())
		return
	}
	switch def.code {
	case "submit", "approve", "reject", "supervise", "assign":
		h.bizNotify(w.OrgPath, b.User.ID, "workorder", fmt.Sprintf("工单%s：%s", bizWoActionName[def.code], w.Title), b.User.Name+"："+in.Opinion,
			fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), b.User.Name)
	}
	h.DB.Limit(1).Find(&w, w.ID)
	resp.OK(c, gin.H{"workorder": w, "actions": b.woActions(w)})
}

func (h *H) bizAssignees(c *gin.Context) {
	names, seen := []string{}, map[string]bool{}
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if pid, ok := bizPlantIDArg(c, c.Query("plantId")); ok {
		var us []model.User
		h.DB.Joins("JOIN orgs ON orgs.id = users.org_id").Where("orgs.path LIKE ?", h.bizPlantOrgPath(pid)+"%").Find(&us)
		for _, u := range us {
			add(u.Name)
		}
		var as []string
		h.DB.Model(&model.WorkOrder{}).Where("plant_id = ? AND assignee <> ''", pid).Distinct("assignee").Pluck("assignee", &as)
		for _, a := range as {
			add(a)
		}
	}
	resp.OK(c, names)
}

// ---------------------------------------------------------------- 预警（我的工作-待办）

func (h *H) bizAlarmGet(c *gin.Context) (model.Alarm, bool) {
	var a model.Alarm
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).Limit(1).Find(&a)
	if a.ID == 0 {
		resp.Fail(c, 404, "预警不存在或无权查看")
		return a, false
	}
	return a, true
}

func (h *H) bizAlarmAck(c *gin.Context) {
	b := bizGet(c)
	if !b.can("order.handle") && !b.can("order.supervise") {
		resp.Fail(c, 403, "无操作权限：确认预警")
		return
	}
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	if a.Status != "open" {
		resp.Fail(c, 400, "该预警已确认或关闭")
		return
	}
	h.DB.Model(&a).Update("status", "ack")
	resp.OK(c, a)
}

func (h *H) bizAlarmToWo(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	var n int64
	h.DB.Model(&model.WorkOrder{}).Where("alarm_id = ?", a.ID).Count(&n)
	if n > 0 {
		resp.Fail(c, 400, "该预警已生成过工单")
		return
	}
	typ := bizAlarmWoType[a.Category]
	if typ == "" {
		typ = "维修"
	}
	w, err := h.bizCreateWO(b, a.PlantID, typ, "处置："+a.Title, a.Content, a.Level, "", 0, a.ID, "alarm", "由预警转工单")
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if a.Status == "open" {
		h.DB.Model(&a).Update("status", "ack")
	}
	resp.OK(c, w)
}

// ---------------------------------------------------------------- 超时督办

func (h *H) bizOverdue(c *gin.Context) {
	b := bizGet(c)
	h.bizTaskGenerate()
	now := time.Now()
	names := h.plantNames(b.sc.PlantIDs)
	var wos []model.WorkOrder
	h.bizWoQuery(b).Where("status <> ? AND due_at IS NOT NULL AND due_at < ?", "done", now).Order("due_at").Limit(200).Find(&wos)
	var ts []BizTask
	h.bizMyTaskQuery(b).Where("status = ? AND due_at < ?", "todo", now).Order("due_at").Limit(200).Find(&ts)
	for i := range ts {
		ts[i].PlantName, ts[i].Overdue = names[ts[i].PlantID], true
	}
	resp.OK(c, gin.H{"workorders": h.bizWoRows(wos, names), "tasks": ts})
}

// ---------------------------------------------------------------- 任务中心

func (h *H) bizMyTaskQuery(b *bizCtx) *gorm.DB {
	q := h.DB.Model(&BizTask{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if b.self() {
		q = q.Where("(assignee = ? OR assignee = '')", b.User.Name)
	}
	return q
}

var (
	bizTaskMu     sync.Mutex
	bizTaskGenDay string
)

// bizTaskGenerate 每天首次访问时按模板生成当期任务（幂等）
func (h *H) bizTaskGenerate() {
	bizTaskMu.Lock()
	defer bizTaskMu.Unlock()
	if d := bizToday(); bizTaskGenDay != d {
		h.bizTaskGenFor(bizNow())
		bizTaskGenDay = d
	}
}

func bizTaskGenReset() {
	bizTaskMu.Lock()
	bizTaskGenDay = ""
	bizTaskMu.Unlock()
}

// bizPeriodOf 周期标识与周期起点：日=当天；周=本周一（截止为周五）；月=本月 1 日（截止为 10 日）
func bizPeriodOf(cycle string, t time.Time) (string, time.Time) {
	t = t.In(bizLoc)
	d0 := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, bizLoc)
	switch cycle {
	case "weekly":
		mon := d0.AddDate(0, 0, -((int(d0.Weekday()) + 6) % 7))
		return "W" + mon.Format("2006-01-02"), mon.AddDate(0, 0, 4)
	case "monthly":
		m1 := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, bizLoc)
		return "M" + m1.Format("2006-01"), m1.AddDate(0, 0, 9)
	}
	return d0.Format("2006-01-02"), d0
}

func (h *H) bizTaskGenFor(t time.Time) {
	var tps []BizTaskTemplate
	h.DB.Where("enabled = ?", true).Find(&tps)
	if len(tps) == 0 {
		return
	}
	periods := []string{}
	for _, tp := range tps {
		p, _ := bizPeriodOf(tp.Cycle, t)
		periods = append(periods, p)
	}
	var ex []BizTask
	h.DB.Select("template_id, plant_id, period").Where("period IN ?", periods).Find(&ex)
	have := map[string]bool{}
	for _, e := range ex {
		have[fmt.Sprintf("%d/%d/%s", e.TemplateID, e.PlantID, e.Period)] = true
	}
	var add []BizTask
	for _, tp := range tps {
		p, start := bizPeriodOf(tp.Cycle, t)
		for _, pl := range h.bizPlantsUnder(tp.OrgPath) {
			if have[fmt.Sprintf("%d/%d/%s", tp.ID, pl.ID, p)] {
				continue
			}
			add = append(add, BizTask{TemplateID: tp.ID, PlantID: pl.ID, Period: p, Title: tp.Title, Kind: tp.Kind,
				DueAt: start.Add(time.Duration(tp.DueHour) * time.Hour), Status: "todo"})
		}
	}
	if len(add) > 0 {
		h.DB.CreateInBatches(add, 200)
	}
}

func (h *H) bizTasks(c *gin.Context) {
	b := bizGet(c)
	h.bizTaskGenerate()
	now := time.Now()
	q := h.bizMyTaskQuery(b)
	switch c.Query("status") {
	case "todo":
		q = q.Where("status = ? AND due_at >= ?", "todo", now)
	case "overdue":
		q = q.Where("status = ? AND due_at < ?", "todo", now)
	case "done":
		q = q.Where("status = ?", "done")
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizTask
	q.Order("status desc, due_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].Overdue = list[i].Status == "todo" && list[i].DueAt.Before(now)
	}
	var todo, overdue, doneToday int64
	h.bizMyTaskQuery(b).Where("status = ? AND due_at >= ?", "todo", now).Count(&todo)
	h.bizMyTaskQuery(b).Where("status = ? AND due_at < ?", "todo", now).Count(&overdue)
	_, d0 := bizPeriodOf("daily", bizNow())
	h.bizMyTaskQuery(b).Where("status = ? AND done_at >= ?", "done", d0).Count(&doneToday)
	resp.OK(c, gin.H{"list": list, "total": total, "stats": gin.H{"todo": todo, "overdue": overdue, "doneToday": doneToday}})
}

func (h *H) bizTaskGet(c *gin.Context, b *bizCtx) (BizTask, bool) {
	var t BizTask
	h.bizMyTaskQuery(b).Where("id = ?", c.Param("id")).Limit(1).Find(&t)
	if t.ID == 0 {
		resp.Fail(c, 404, "任务不存在或无权查看")
		return t, false
	}
	return t, true
}

func (h *H) bizTaskDone(c *gin.Context) {
	b := bizGet(c)
	t, ok := h.bizTaskGet(c, b)
	if !ok {
		return
	}
	if t.Status != "todo" {
		resp.Fail(c, 400, "任务已完成")
		return
	}
	var in struct {
		Result string `json:"result"`
	}
	c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Result) == "" {
		in.Result = "已按要求完成"
	}
	now := time.Now()
	r := h.DB.Model(&BizTask{}).Where("id = ? AND status = ?", t.ID, "todo").
		Updates(map[string]any{"status": "done", "done_by_id": b.User.ID, "done_by": b.User.Name, "done_at": now, "result": strings.TrimSpace(in.Result)})
	if r.RowsAffected == 0 {
		resp.Fail(c, 409, "任务状态已变化，请刷新")
		return
	}
	resp.OK(c, gin.H{"id": t.ID})
}

func (h *H) bizTaskSupervise(c *gin.Context) {
	b := bizGet(c)
	t, ok := h.bizTaskGet(c, b)
	if !ok {
		return
	}
	if t.Status != "todo" {
		resp.Fail(c, 400, "任务已完成，无需督办")
		return
	}
	var in struct {
		Opinion string `json:"opinion"`
	}
	c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Opinion) == "" {
		in.Opinion = "请尽快完成并反馈"
	}
	h.DB.Model(&BizTask{}).Where("id = ?", t.ID).Update("supervise", gorm.Expr("supervise + 1"))
	h.bizNotify(h.bizPlantOrgPath(t.PlantID), b.User.ID, "task", "任务督办："+t.Title, b.User.Name+"："+strings.TrimSpace(in.Opinion), "/biz/order/tasks", b.User.Name)
	resp.OK(c, gin.H{"id": t.ID})
}

// ---------------------------------------------------------------- 周期任务模板

func (h *H) bizTemplates(c *gin.Context) {
	sc := mw.Get(c)
	var list []BizTaskTemplate
	bizOrgScope(h.DB.Model(&BizTaskTemplate{}), sc.RootPath).Order("id").Find(&list)
	out := []gin.H{}
	for _, t := range list {
		out = append(out, gin.H{"id": t.ID, "orgName": t.OrgName, "title": t.Title, "kind": t.Kind, "cycle": t.Cycle, "dueHour": t.DueHour, "detail": t.Detail,
			"enabled": t.Enabled, "creator": t.Creator, "updatedAt": t.UpdatedAt, "plants": len(h.bizPlantsUnder(t.OrgPath)), "writable": bizOrgWritable(sc.RootPath, t.OrgPath)})
	}
	resp.OK(c, out)
}

func (h *H) bizTemplateSave(c *gin.Context) {
	b := bizGet(c)
	sc := b.sc
	var in struct {
		Title   string `json:"title"`
		Kind    string `json:"kind"`
		Cycle   string `json:"cycle"`
		DueHour int    `json:"dueHour"`
		Detail  string `json:"detail"`
		Enabled *bool  `json:"enabled"`
		OrgID   uint   `json:"orgId"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Title) == "" {
		resp.Fail(c, 400, "任务名称必填")
		return
	}
	var t BizTaskTemplate
	if id := c.Param("id"); id != "" {
		if h.DB.Limit(1).Find(&t, id); t.ID == 0 {
			resp.Fail(c, 404, "模板不存在")
			return
		}
		if !bizOrgWritable(sc.RootPath, t.OrgPath) {
			resp.Fail(c, 403, "上级下发的模板不可修改")
			return
		}
	}
	if in.OrgID > 0 {
		var o model.Org
		if h.DB.Limit(1).Find(&o, in.OrgID); o.ID == 0 || !strings.HasPrefix(o.Path, sc.RootPath) {
			resp.Fail(c, 400, "适用组织不在权限范围内")
			return
		}
		t.OrgPath, t.OrgName = o.Path, o.Name
	} else if t.ID == 0 {
		t.OrgPath, t.OrgName = sc.Org.Path, sc.Org.Name
	}
	if in.Cycle != "weekly" && in.Cycle != "monthly" {
		in.Cycle = "daily"
	}
	if in.DueHour < 1 || in.DueHour > 24 {
		in.DueHour = 17
	}
	if in.Kind == "" {
		in.Kind = "巡检"
	}
	t.Title, t.Kind, t.Cycle, t.DueHour, t.Detail = strings.TrimSpace(in.Title), in.Kind, in.Cycle, in.DueHour, in.Detail
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	} else if t.ID == 0 {
		t.Enabled = true
	}
	if t.ID == 0 {
		t.Creator = b.User.Name
	}
	if err := h.DB.Save(&t).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	bizTaskGenReset()
	resp.OK(c, gin.H{"id": t.ID})
}

// ---------------------------------------------------------------- 演示数据

func (h *H) bizSeedOrder() {
	db := h.DB
	var grp model.Org
	if db.Where("type = ?", "group").Order("id").Limit(1).Find(&grp); grp.ID == 0 {
		return
	}
	r := rand.New(rand.NewSource(20261210))
	workers := []string{"王工", "李班长", "张工", "陈工", "周师傅"}
	var n int64
	db.Model(&BizTaskTemplate{}).Count(&n)
	if n == 0 {
		tpls := []BizTaskTemplate{
			{Title: "进出水化验采样", Kind: "化验", Cycle: "daily", DueHour: 10, Detail: "按化验规程采集进水、出水瞬时样与 24h 混合样，送化验室并登记。"},
			{Title: "全厂巡检（白班）", Kind: "巡检", Cycle: "daily", DueHour: 11, Detail: "按巡检路线完成预处理、生物、深度、污泥、加药各区巡检并登记。"},
			{Title: "全厂巡检（夜班）", Kind: "巡检", Cycle: "daily", DueHour: 23, Detail: "夜班重点检查鼓风机、提升泵与在线仪表运行状态。"},
			{Title: "加药量核查", Kind: "加药", Cycle: "daily", DueHour: 16, Detail: "核对 PAC、碳源实际投加量与设定值，偏差超过 10% 需上报。"},
			{Title: "二沉池出水堰清洁", Kind: "保养", Cycle: "weekly", DueHour: 12, Detail: "清理出水堰藻类与浮渣。"},
			{Title: "鼓风机保养检查", Kind: "保养", Cycle: "weekly", DueHour: 17, Detail: "检查进风过滤器压差、润滑油位、振动与温度。"},
			{Title: "加药间安全检查", Kind: "安全", Cycle: "weekly", DueHour: 15, Detail: "检查药剂泄漏、洗眼器、防护用品与通风。"},
			{Title: "在线仪表比对校验", Kind: "化验", Cycle: "weekly", DueHour: 16, Detail: "COD、氨氮、总磷在线仪表与化验值比对，偏差超标需校准。"},
			{Title: "月度设备润滑", Kind: "保养", Cycle: "monthly", DueHour: 17, Detail: "按润滑台账完成全厂转动设备润滑。"},
			{Title: "月度安全生产检查", Kind: "安全", Cycle: "monthly", DueHour: 17, Detail: "有限空间、用电、消防、危化品专项检查。"},
		}
		for i := range tpls {
			tpls[i].OrgPath, tpls[i].OrgName, tpls[i].Enabled, tpls[i].Creator = grp.Path, grp.Name, true, "系统初始化"
		}
		db.Create(&tpls)
		now := bizNow()
		for d := 7; d >= 0; d-- {
			h.bizTaskGenFor(now.AddDate(0, 0, -d))
		}
		var ts []BizTask
		db.Find(&ts)
		for _, t := range ts {
			if t.DueAt.After(time.Now()) || r.Float64() < 0.1 {
				continue
			}
			at := t.DueAt.Add(-time.Duration(r.Intn(180)) * time.Minute)
			db.Model(&BizTask{}).Where("id = ?", t.ID).Updates(map[string]any{"status": "done", "done_by": workers[r.Intn(len(workers))], "done_at": at, "result": "已按要求完成"})
		}
	}

	db.Model(&BizWoLog{}).Count(&n)
	if n > 0 {
		return
	}
	var plants []model.Plant
	db.Order("id").Find(&plants)
	var users []model.User
	db.Find(&users)
	var roles []model.Role
	db.Find(&roles)
	roleOf := map[uint]string{}
	for _, x := range roles {
		roleOf[x.ID] = x.Code
	}
	mgrOf, sup := map[uint]model.User{}, model.User{}
	for _, u := range users {
		switch roleOf[u.RoleID] {
		case "plant_mgr":
			mgrOf[u.OrgID] = u
		case "group_mgr":
			if u.OrgID == grp.ID {
				sup = u
			}
		}
	}
	now := time.Now()
	demo := []struct {
		t, typ, c string
		prio      int
		due       time.Duration
		st        string
	}{
		{"1# 粗格栅耙齿断裂更换", "维修", "1# 粗格栅耙齿断裂 3 根，需停机更换并检查链条。", 1, -6 * time.Hour, "processing"},
		{"二沉池刮泥机链条张紧", "保养", "刮泥机运行异响，检查链条张紧度并润滑。", 2, 20 * time.Hour, "pending"},
	}
	plantOrg := map[uint]uint{}
	for i, p := range plants {
		plantOrg[p.ID] = p.OrgID
		var o model.Org
		db.Limit(1).Find(&o, p.OrgID)
		for j, d := range demo {
			due := now.Add(d.due)
			w := model.WorkOrder{Code: fmt.Sprintf("WOB%s%02d%d", now.Format("0601"), i, j), PlantID: p.ID, OrgPath: o.Path, Type: d.typ, Title: d.t, Content: d.c,
				Priority: d.prio, Status: d.st, Assignee: workers[(i+j)%len(workers)], Creator: "运行班组", DueAt: &due}
			w.CreatedAt = due.Add(-48 * time.Hour)
			w.UpdatedAt = w.CreatedAt
			db.Create(&w)
		}
	}
	var wos []model.WorkOrder
	db.Find(&wos)
	steps := map[string][]string{"pending": {"create"}, "processing": {"create", "accept"}, "review": {"create", "accept", "submit"}, "done": {"create", "accept", "submit", "approve"}}
	fromSt := map[string]string{"accept": "pending", "submit": "processing", "approve": "review"}
	toSt := map[string]string{"create": "pending", "accept": "processing", "submit": "review", "approve": "done"}
	opinion := map[string]string{"create": "", "accept": "已接单，前往现场", "submit": "已处理完毕，现场恢复正常，请审核", "approve": "处理到位，同意结案"}
	var logs []BizWoLog
	for _, w := range wos {
		t := w.CreatedAt
		for _, a := range steps[w.Status] {
			l := BizWoLog{WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title, Action: a, FromStatus: fromSt[a], ToStatus: toSt[a], Actor: w.Assignee, Opinion: opinion[a]}
			switch a {
			case "create":
				l.Actor = w.Creator
			case "approve":
				if m := mgrOf[plantOrg[w.PlantID]]; m.ID > 0 {
					l.ActorID, l.Actor = m.ID, m.Name
				} else {
					l.Actor = "厂长"
				}
			}
			l.CreatedAt, l.UpdatedAt = t, t
			logs = append(logs, l)
			t = t.Add(time.Duration(20+r.Intn(240)) * time.Minute)
		}
		if w.Status != "done" && w.DueAt != nil && w.DueAt.Before(now) && sup.ID > 0 {
			l := BizWoLog{WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title, Action: "supervise", FromStatus: w.Status, ToStatus: w.Status,
				ActorID: sup.ID, Actor: sup.Name, Opinion: "已超过处理时限，请今日 18:00 前完成并反馈"}
			l.CreatedAt, l.UpdatedAt = now.Add(-time.Hour), now.Add(-time.Hour)
			logs = append(logs, l)
		}
	}
	if len(logs) > 0 {
		db.CreateInBatches(logs, 200)
	}
}
