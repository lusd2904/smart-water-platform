package handler

// T22-1 业务系统「我的工作」：原驾驶舱「统一工作台」并入后的预警处置与工单看板
//
// 路由挂在 /api/biz/work 下（ext_biz.go bizRegister 里 bizMenuGuard("work") 的组，由 h.bizRegWork(w) 注册）：
//   GET  /work/stats             工作台概览：预警各状态 / 未处理按级别 / 未关闭按来源，工单各状态与超时数（工单按 bizWoQuery 数据范围）
//   GET  /work/alarms            预警处置列表（status=open|ack|closed|active(未关闭)/source/level/plantId/kw + 分页）+ 同上预警汇总；每条带关联工单
//   GET  /work/alarms/:id        预警研判详情：证据链（指标近 24h 曲线与限值、AI 模型、规程）、关联工单、可执行动作、建单默认值
//   POST /work/alarms/:id/ack    确认预警              bizNeed("work.alarm")
//   POST /work/alarms/:id/close  关闭预警（reason 选填，记入审计）bizNeed("work.alarm")
//   POST /work/alarms/:id/towo   由预警生成工单，填处理人即派发 bizNeed("order.create")；生成后未处理预警自动置为已确认
//   GET  /work/board             工单看板：按状态分 5 列（已结案只列近 30 天），每张卡带当前用户可执行动作
//   POST /work/board/:id/action  看板流转/指派：复用工单中心 bizWoAction（按钮权限与 woFlow 状态机校验完全一致）
//   GET  /work/assignees         处理人候选：复用 bizAssignees（?plantId=）
//
// 数据范围：预警按 mw.Get(c).PlantIDs；工单按 bizWoQuery（PlantIDs，data_scope=self 时只看本人经办）。
// 旧接口 /workbench/summary、/workbench/assignees（ext_workbench.go）保留不动，预警统计逻辑两边共用 wbAlarmCounts。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// bizWorkBtnGrants T22-1 新按钮的默认授权（按钮定义在 ext_biz.go bizButtons）。
// 放在本文件 init 里并入 bizDefaultPerms，避免四路并行时同改 bizDefaultPerms 的同一行；
// 已有库的 biz_role_perms 行由 bizMigrateWorkBtns 一次性追加（sw_migrations: t22_work_alarm_btn）。
var bizWorkBtnGrants = map[string][]string{
	"group_mgr": {"work.alarm"},
	"plant_mgr": {"work.alarm"},
	"operator":  {"work.alarm"},
}

func init() {
	for role, btns := range bizWorkBtnGrants {
		if d, ok := bizDefaultPerms[role]; ok {
			d.buttons = append(append([]string{}, d.buttons...), btns...)
			bizDefaultPerms[role] = d
		}
	}
}

var bizAlarmSrcName = map[string]string{"ai": "AI", "rule": "规则", "video": "视频"}
var bizAlarmLvName = map[int]string{1: "紧急", 2: "重要", 3: "一般"}

func (h *H) bizRegWork(g *gin.RouterGroup) {
	bizR(g, "GET", "/stats", "工作台概览", h.bizWorkStats)
	bizR(g, "GET", "/alarms", "预警处置列表", h.bizWorkAlarms)
	bizR(g, "GET", "/alarms/:id", "预警研判详情", h.bizWorkAlarmDetail)
	bizR(g, "POST", "/alarms/:id/ack", "确认预警", bizNeed("work.alarm"), h.bizWorkAlarmAck)
	bizR(g, "POST", "/alarms/:id/close", "关闭预警", bizNeed("work.alarm"), h.bizWorkAlarmClose)
	bizR(g, "POST", "/alarms/:id/towo", "预警生成工单", bizNeed("order.create"), h.bizWorkAlarmToWo)
	bizR(g, "GET", "/board", "工单看板", h.bizWorkBoard)
	bizR(g, "POST", "/board/:id/action", "看板工单流转", h.bizWoAction)
	bizR(g, "GET", "/assignees", "处理人候选", h.bizAssignees)

	if ok, err := h.bizMigrateWorkBtns(); err != nil {
		fmt.Println("biz migrate work btns:", err)
	} else if ok {
		fmt.Println("biz migrate: work.alarm button granted")
	}
}

// bizMigrateWorkBtns 已有库一次性给默认有该按钮的角色行追加新按钮；不删、不改其他按钮，Buttons="*" 的行跳过。
// 新库的行由 bizSeedCommon 按（已并入新按钮的）bizDefaultPerms 创建。
func (h *H) bizMigrateWorkBtns() (bool, error) {
	return h.migrateOnce("t22_work_alarm_btn", func(tx *gorm.DB) error {
		var rows []BizRolePerm
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			add := bizWorkBtnGrants[r.RoleCode]
			if len(add) == 0 || strings.TrimSpace(r.Buttons) == "*" {
				continue
			}
			bs, have, changed := bizSplit(r.Buttons), map[string]bool{}, false
			for _, x := range bs {
				have[x] = true
			}
			for _, x := range add {
				if !have[x] {
					bs, have[x], changed = append(bs, x), true, true
				}
			}
			if !changed {
				continue
			}
			if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Update("buttons", strings.Join(bs, ",")).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- 概览

func (h *H) bizWorkStats(c *gin.Context) {
	b := bizGet(c)
	al, lv, src := h.wbAlarmCounts(b.sc.PlantIDs)
	wo := []wbKV{}
	h.bizWoQuery(b).Select("status as k, count(*) as n").Group("status").Scan(&wo)
	var overdue int64
	h.bizWoQuery(b).Where("status <> ? AND due_at IS NOT NULL AND due_at < ?", "done", time.Now()).Count(&overdue)
	resp.OK(c, gin.H{"alarmByStatus": al, "openByLevel": lv, "activeBySource": src, "woByStatus": wo, "woOverdue": overdue})
}

// ---------------------------------------------------------------- 预警处置

type bizAlarmRow struct {
	model.Alarm
	WoID     uint   `json:"woId,omitempty"`
	WoCode   string `json:"woCode,omitempty"`
	WoStatus string `json:"woStatus,omitempty"`
}

func (h *H) bizWorkAlarmQuery(c *gin.Context) *gorm.DB {
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", mw.Get(c).PlantIDs)
	switch s := c.Query("status"); s {
	case "":
	case "active": // 未关闭：未处理 + 已确认跟踪中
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

// bizAlarmRows 补厂站名与关联工单（一条预警最多建一张单，取最早的一张）
func (h *H) bizAlarmRows(list []model.Alarm, names map[uint]string) []bizAlarmRow {
	ids := []uint{}
	for _, a := range list {
		ids = append(ids, a.ID)
	}
	wm := map[uint]model.WorkOrder{}
	if len(ids) > 0 {
		var wos []model.WorkOrder
		h.DB.Where("alarm_id IN ?", ids).Order("id").Find(&wos)
		for _, w := range wos {
			if _, ok := wm[w.AlarmID]; !ok {
				wm[w.AlarmID] = w
			}
		}
	}
	out := []bizAlarmRow{}
	for _, a := range list {
		a.PlantName = names[a.PlantID]
		r := bizAlarmRow{Alarm: a}
		if w, ok := wm[a.ID]; ok {
			r.WoID, r.WoCode, r.WoStatus = w.ID, w.Code, w.Status
		}
		out = append(out, r)
	}
	return out
}

func (h *H) bizWorkAlarms(c *gin.Context) {
	sc := mw.Get(c)
	q := h.bizWorkAlarmQuery(c)
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	order := "created_at desc, id desc"
	if c.Query("status") == "open" { // 未处理：紧急优先
		order = "level, created_at desc, id desc"
	}
	var list []model.Alarm
	q.Order(order).Offset((p - 1) * s).Limit(s).Find(&list)
	al, lv, src := h.wbAlarmCounts(sc.PlantIDs)
	resp.OK(c, gin.H{"list": h.bizAlarmRows(list, h.plantNames(sc.PlantIDs)), "total": total,
		"alarmByStatus": al, "openByLevel": lv, "activeBySource": src})
}

// bizEvidence 证据链一项：预警 Evidence JSON 原样字段 + 服务端补充的名称、单位、限值、近 24h 曲线
type bizEvidence struct {
	Type   string   `json:"type"` // metric|model|doc|rule|video
	Ref    string   `json:"ref"`
	Desc   string   `json:"desc"`
	Name   string   `json:"name,omitempty"`
	Detail string   `json:"detail,omitempty"`
	Unit   string   `json:"unit,omitempty"`
	Limit  float64  `json:"limit,omitempty"`
	Latest *float64 `json:"latest,omitempty"`
	Series [][2]any `json:"series,omitempty"`
}

// bizParseEvidence 兼容数组、单个对象与非 JSON 文本（与原工作台前端 parseEv 一致）
func bizParseEvidence(s string) []bizEvidence {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var arr []bizEvidence
	if json.Unmarshal([]byte(s), &arr) == nil {
		return arr
	}
	var one bizEvidence
	if json.Unmarshal([]byte(s), &one) == nil && one.Type != "" {
		return []bizEvidence{one}
	}
	return []bizEvidence{{Type: "doc", Ref: "原始证据", Desc: s}}
}

func bizAlarmWoTypeOf(cat string) string {
	if t := bizAlarmWoType[cat]; t != "" {
		return t
	}
	return "维修"
}

func (h *H) bizWorkAlarmDetail(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	names := h.plantNames(b.sc.PlantIDs)
	a.PlantName = names[a.PlantID]

	// 证据链：无结构化证据时按触发来源给一项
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
			pts, _ := h.TS.Series(a.PlantID, e.Ref, now.Add(-24*time.Hour), now)
			for _, p := range pts {
				e.Series = append(e.Series, [2]any{p.TS.In(bizLoc).Format("01-02 15:04"), p.Value})
			}
			if n := len(pts); n > 0 {
				v := pts[n-1].Value
				e.Latest = &v
			}
		case "model":
			var m model.AIModel
			if h.DB.Where("code = ?", e.Ref).Limit(1).Find(&m); m.ID > 0 {
				e.Name = m.Name
				e.Detail = strings.Trim(m.Algorithm+" · "+m.Scene, " ·")
			}
		}
	}

	// 关联工单：看得见的给详情；建单查重不受 self 范围限制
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
	draft := gin.H{"type": bizAlarmWoTypeOf(a.Category), "title": "处置：" + a.Title, "priority": prio,
		"content":  fmt.Sprintf("%s\n来源：%s · %s预警 · %s", a.Content, a.PlantName, bizAlarmSrcName[a.Source], bizAlarmLvName[a.Level]),
		"dueHours": h.bizFlowHours("workorder", prio)}
	resp.OK(c, gin.H{"alarm": a, "evidence": ev, "derived": derived, "workorder": wo, "hasWorkorder": woN > 0,
		"actions": acts, "woDraft": draft})
}

func (h *H) bizWorkAlarmAck(c *gin.Context) {
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	r := h.DB.Model(&model.Alarm{}).Where("id = ? AND status = ?", a.ID, "open").Update("status", "ack")
	if r.Error != nil {
		resp.Fail(c, 500, r.Error.Error())
		return
	}
	if r.RowsAffected == 0 {
		resp.Fail(c, 400, "该预警已确认或关闭")
		return
	}
	a.Status = "ack"
	resp.OK(c, a)
}

func (h *H) bizWorkAlarmClose(c *gin.Context) {
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"` // 关闭原因：只进审计日志（请求体），预警表无该字段
	}
	c.ShouldBindJSON(&in)
	now := time.Now()
	r := h.DB.Model(&model.Alarm{}).Where("id = ? AND status <> ?", a.ID, "closed").Updates(map[string]any{"status": "closed", "closed_at": now})
	if r.Error != nil {
		resp.Fail(c, 500, r.Error.Error())
		return
	}
	if r.RowsAffected == 0 {
		resp.Fail(c, 400, "该预警已关闭")
		return
	}
	a.Status, a.ClosedAt = "closed", &now
	resp.OK(c, a)
}

// bizWorkAlarmToWo 由预警生成工单（标题/类型/优先级/处理人/时限/内容可改，不填用默认值）；
// 统一走 bizCreateWO：直接进入「待接单」，填了处理人即派发给他，并发站内消息
func (h *H) bizWorkAlarmToWo(c *gin.Context) {
	b := bizGet(c)
	a, ok := h.bizAlarmGet(c)
	if !ok {
		return
	}
	if a.Status == "closed" {
		resp.Fail(c, 400, "预警已关闭，不能生成工单")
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
	c.ShouldBindJSON(&in)
	var n int64
	h.DB.Model(&model.WorkOrder{}).Where("alarm_id = ?", a.ID).Count(&n)
	if n > 0 {
		resp.Fail(c, 400, "该预警已生成过工单")
		return
	}
	typ, title, content, assignee := strings.TrimSpace(in.Type), strings.TrimSpace(in.Title), strings.TrimSpace(in.Content), strings.TrimSpace(in.Assignee)
	if typ == "" {
		typ = bizAlarmWoTypeOf(a.Category)
	}
	if title == "" {
		title = "处置：" + a.Title
	}
	if content == "" {
		content = a.Content
	}
	prio := in.Priority
	if prio == 0 {
		prio = a.Level
	}
	op := "由预警生成工单"
	if assignee != "" {
		op += "，派发给 " + assignee
	}
	w, err := h.bizCreateWO(b, a.PlantID, typ, title, content, prio, assignee, in.DueHours, a.ID, "alarm", op)
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if a.Status == "open" {
		h.DB.Model(&model.Alarm{}).Where("id = ? AND status = ?", a.ID, "open").Update("status", "ack")
	}
	resp.OK(c, w)
}

// ---------------------------------------------------------------- 工单看板

var bizBoardCols = []string{"draft", "pending", "processing", "review", "done"}

const bizBoardDoneDays = 30

type bizBoardCard struct {
	bizWoRow
	Actions []string `json:"actions"`
}

func (h *H) bizWorkBoard(c *gin.Context) {
	b := bizGet(c)
	base := func() *gorm.DB {
		q := h.bizWoQuery(b)
		if n, err := strconv.Atoi(c.Query("plantId")); err == nil && n > 0 {
			q = q.Where("plant_id = ?", n)
		}
		if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
			lk := "%" + kw + "%"
			q = q.Where("(title LIKE ? OR code LIKE ? OR assignee LIKE ?)", lk, lk, lk)
		}
		if c.Query("mine") == "1" {
			q = q.Where("(assignee = ? OR creator = ?)", b.User.Name, b.User.Name)
		}
		return q
	}
	names := h.plantNames(b.sc.PlantIDs)
	since := time.Now().AddDate(0, 0, -bizBoardDoneDays)
	cols, counts := gin.H{}, gin.H{}
	for _, st := range bizBoardCols {
		q := base().Where("status = ?", st)
		lim, order := 60, "priority, created_at desc, id desc"
		if st == "done" {
			q = q.Where("updated_at >= ?", since)
			lim, order = 30, "updated_at desc, id desc"
		}
		var n int64
		q.Count(&n)
		var list []model.WorkOrder
		q.Order(order).Limit(lim).Find(&list)
		cards := []bizBoardCard{}
		for _, r := range h.bizWoRows(list, names) {
			cards = append(cards, bizBoardCard{bizWoRow: r, Actions: b.woActions(r.WorkOrder)})
		}
		cols[st], counts[st] = cards, n
	}
	resp.OK(c, gin.H{"cols": cols, "counts": counts, "doneDays": bizBoardDoneDays})
}
