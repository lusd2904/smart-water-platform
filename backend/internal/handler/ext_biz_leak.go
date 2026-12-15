package handler

import (
	"net/http"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ============================================================================
// T22-3 业务系统 · 工单任务（/api/biz/order/...）：漏损工单、调度指令台账
//
// 漏损工单：来源 sup_leak_orders（驾驶舱 供水 › 漏损控制 研判发起），业务端负责确认/维修/核销流转。
//   流转合法性仍按 supLeakFlow，落库复用 supLeakApply（乐观并发、核销扣减 DMA 漏失）；
//   权限改用按钮码：确认/驳回/维修/完成 = order.leak.handle，核销 = order.leak.verify。
// 调度指令台账：合并 sup_dispatch_orders（供水）与 dr_dispatch_orders（排水），带 source 字段区分。
//   指令起草仍在驾驶舱（AI 建议 → 草稿）；业务端负责下达/驳回（order.dispatch.edit）与执行/完成（order.dispatch.exec）。
//   供水落库复用 supDispApply；排水按 drDispFlow 校验后乐观更新。
// 数据一律按 mw.Get(c).PlantIDs 过滤；原 /api/supply/*、/api/drainage/* 保留不动。
// ============================================================================

func (h *H) bizRegOrderT223(g *gin.RouterGroup) {
	bizR(g, "GET", "/leaks", "漏损工单列表", h.bizLeakList)
	bizR(g, "POST", "/leaks/:id/status", "漏损工单流转", h.bizLeakStatus)
	bizR(g, "GET", "/dispatch", "调度指令台账", h.bizDispList)
	bizR(g, "POST", "/dispatch/:source/:id/status", "调度指令流转", h.bizDispStatus)
}

// ---------------------------------------------------------------- 公共

type bizKvN struct {
	K string `json:"k"`
	N int64  `json:"n"`
}

func bizBtnName(code string) string {
	for _, b := range bizButtons {
		if b.Code == code {
			return b.Name
		}
	}
	return code
}

// bizCheckBtn 按流转目标动态判定按钮码（同一路由对应多个按钮时用，单按钮路由直接挂 bizNeed）
func bizCheckBtn(c *gin.Context, code string) bool {
	if bizGet(c).btns[code] {
		return true
	}
	resp.Fail(c, http.StatusForbidden, "当前角色无此操作权限（"+bizBtnName(code)+"）")
	return false
}

// bizDrDispatchApplyStatus applies the shared drainage dispatch state flow and button permission.
func (h *H) bizDrDispatchApplyStatus(c *gin.Context, o *DrDispatchOrder, target string) bool {
	allowed := false
	for _, status := range drDispFlow[o.Status] {
		allowed = allowed || status == target
	}
	if !allowed {
		resp.Fail(c, http.StatusBadRequest, "当前状态不能执行该操作")
		return false
	}

	permission := "order.dispatch.exec"
	if target == "issued" || target == "rejected" {
		permission = "order.dispatch.edit"
	}
	if !bizCheckBtn(c, permission) {
		return false
	}

	ids := mw.Get(c).PlantIDs
	result := h.DB.Model(&DrDispatchOrder{}).
		Where("id = ? AND plant_id IN ? AND status = ?", o.ID, ids, o.Status).
		Updates(map[string]any{"status": target, "updated_at": time.Now()})
	if result.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, result.Error.Error())
		return false
	}
	if result.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "指令状态已变化，请刷新")
		return false
	}
	if err := h.DB.Where("id = ? AND plant_id IN ?", o.ID, ids).Limit(1).First(o).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "指令不存在或无权访问")
		return false
	}
	return true
}

// bizPlantScope plant_id IN PlantIDs，并处理可选 ?plantId=；越权返回 false（已写 403）
func bizPlantScope(c *gin.Context, q *gorm.DB) (*gorm.DB, bool) {
	q = q.Where("plant_id IN ?", mw.Get(c).PlantIDs)
	if v := c.Query("plantId"); v != "" {
		pid, ok := bizPlantIDArg(c, v)
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站")
			return nil, false
		}
		q = q.Where("plant_id = ?", pid)
	}
	return q, true
}

func bizLike(s string) string { return "%" + s + "%" }

// ---------------------------------------------------------------- 漏损工单

type bizLeakRow struct {
	SupLeakOrder
	PlantName string `json:"plantName"`
}

// bizLeakList ?status=（open=未结 pending/confirmed/repairing/done）&kind&kw&plantId&page&size；status 为各状态计数（不受 status 筛选影响）
func (h *H) bizLeakList(c *gin.Context) {
	q, ok := bizPlantScope(c, h.DB.Model(&SupLeakOrder{}))
	if !ok {
		return
	}
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		q = q.Where("(code LIKE ? OR dma_name LIKE ? OR location LIKE ?)", bizLike(kw), bizLike(kw), bizLike(kw))
	}
	q = q.Session(&gorm.Session{})
	var st []bizKvN
	q.Select("status as k, count(*) as n").Group("status").Scan(&st)
	switch s := c.Query("status"); s {
	case "":
	case "open":
		q = q.Where("status IN ?", []string{"pending", "confirmed", "repairing", "done"})
	default:
		q = q.Where("status = ?", s)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []SupLeakOrder
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(mw.Get(c).PlantIDs)
	out := make([]bizLeakRow, 0, len(list))
	for _, o := range list {
		out = append(out, bizLeakRow{o, names[o.PlantID]})
	}
	resp.OK(c, gin.H{"list": out, "total": total, "status": st})
}

// bizLeakStatus 流转 {status, remark}：pending→confirmed/rejected、confirmed→repairing、repairing→done（order.leak.handle）；done→closed 核销（order.leak.verify）
func (h *H) bizLeakStatus(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
		Remark string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	ids := mw.Get(c).PlantIDs
	var o SupLeakOrder
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工单不存在或无权访问")
		return
	}
	cp, ok := supLeakFlow[o.Status][in.Status]
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "当前状态不能执行该操作")
		return
	}
	btn := "order.leak.handle"
	if cp == "leakVerify" {
		btn = "order.leak.verify"
	}
	if !bizCheckBtn(c, btn) {
		return
	}
	if in.Status == "rejected" && strings.TrimSpace(in.Remark) == "" {
		resp.Fail(c, http.StatusBadRequest, "驳回需填写原因")
		return
	}
	if err := h.supLeakApply(&o, in.Status, strings.TrimSpace(in.Remark), supUserName(h, c)); err != nil {
		resp.Fail(c, http.StatusConflict, err.Error())
		return
	}
	resp.OK(c, bizLeakRow{o, h.plantNames(ids)[o.PlantID]})
}

// ---------------------------------------------------------------- 调度指令台账

type bizDispRow struct {
	Source     string    `json:"source"` // supply|drainage
	ID         uint      `json:"id"`
	Code       string    `json:"code"`
	PlantID    uint      `json:"plantId"`
	PlantName  string    `json:"plantName"`
	TargetType string    `json:"targetType"`
	TargetName string    `json:"targetName"`
	Command    string    `json:"command"`
	Reason     string    `json:"reason"`
	Issuer     string    `json:"issuer"`
	Approver   string    `json:"approver"`
	Executor   string    `json:"executor"`
	Status     string    `json:"status"`
	FromAI     bool      `json:"fromAi"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func bizSupDispRow(o SupDispatchOrder) bizDispRow {
	return bizDispRow{Source: "supply", ID: o.ID, Code: o.Code, PlantID: o.PlantID, TargetType: o.TargetType, TargetName: o.TargetName,
		Command: o.Command, Reason: o.Reason, Issuer: o.Issuer, Approver: o.Approver, Executor: o.Executor, Status: o.Status, FromAI: o.FromAI,
		CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
}

func bizDrDispRow(o DrDispatchOrder) bizDispRow {
	return bizDispRow{Source: "drainage", ID: o.ID, Code: o.Code, PlantID: o.PlantID, TargetType: o.TargetType, TargetName: o.TargetName,
		Command: o.Command, Reason: o.Reason, Issuer: o.Issuer, Status: o.Status, FromAI: o.FromAI, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
}

// bizDispList ?source=supply|drainage &status &plantId &kw &page &size：两表各取前 page*size 条按创建时间合并分页（最多翻到第 2000 条）
func (h *H) bizDispList(c *gin.Context) {
	src := c.Query("source")
	if src != "" && src != "supply" && src != "drainage" {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	kw := strings.TrimSpace(c.Query("kw"))
	status := c.Query("status")
	p, s := bizPageArgs(c)
	need := p * s
	if need > 2000 {
		need = 2000
	}
	base := func(m any) (*gorm.DB, bool) {
		q, ok := bizPlantScope(c, h.DB.Model(m))
		if !ok {
			return nil, false
		}
		if kw != "" {
			q = q.Where("(code LIKE ? OR target_name LIKE ? OR command LIKE ?)", bizLike(kw), bizLike(kw), bizLike(kw))
		}
		return q.Session(&gorm.Session{}), true
	}
	st := map[string]int64{}
	var total int64
	var rows []bizDispRow
	collect := func(q *gorm.DB) *gorm.DB {
		var kv []bizKvN
		q.Select("status as k, count(*) as n").Group("status").Scan(&kv)
		for _, x := range kv {
			st[x.K] += x.N
		}
		if status != "" {
			q = q.Where("status = ?", status)
		}
		q = q.Session(&gorm.Session{})
		var n int64
		q.Count(&n)
		total += n
		return q.Order("created_at desc, id desc").Limit(need)
	}
	if src != "drainage" {
		q, ok := base(&SupDispatchOrder{})
		if !ok {
			return
		}
		var list []SupDispatchOrder
		collect(q).Find(&list)
		for _, o := range list {
			rows = append(rows, bizSupDispRow(o))
		}
	}
	if src != "supply" {
		q, ok := base(&DrDispatchOrder{})
		if !ok {
			return
		}
		var list []DrDispatchOrder
		collect(q).Find(&list)
		for _, o := range list {
			rows = append(rows, bizDrDispRow(o))
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
	from, to := (p-1)*s, p*s
	if from > len(rows) {
		from = len(rows)
	}
	if to > len(rows) {
		to = len(rows)
	}
	page := rows[from:to]
	names := h.plantNames(mw.Get(c).PlantIDs)
	for i := range page {
		page[i].PlantName = names[page[i].PlantID]
	}
	resp.OK(c, gin.H{"list": page, "total": total, "status": st})
}

// bizDispStatus 流转 {status}：draft→issued/rejected（order.dispatch.edit）；issued→executing、executing→done（order.dispatch.exec）
func (h *H) bizDispStatus(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	ids := mw.Get(c).PlantIDs
	btnOf := func(target string) string {
		if target == "issued" || target == "rejected" {
			return "order.dispatch.edit"
		}
		return "order.dispatch.exec"
	}
	var row bizDispRow
	switch c.Param("source") {
	case "supply":
		var o SupDispatchOrder
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&o); o.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "指令不存在或无权访问")
			return
		}
		cp, ok := supDispFlow[o.Status][in.Status]
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "当前状态不能执行该操作")
			return
		}
		if !bizCheckBtn(c, btnOf(in.Status)) {
			return
		}
		if err := h.supDispApply(&o, in.Status, cp, supUserName(h, c)); err != nil {
			resp.Fail(c, http.StatusConflict, err.Error())
			return
		}
		row = bizSupDispRow(o)
	case "drainage":
		var o DrDispatchOrder
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&o); o.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "指令不存在或无权访问")
			return
		}
		if !h.bizDrDispatchApplyStatus(c, &o, in.Status) {
			return
		}
		row = bizDrDispRow(o)
	default:
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	row.PlantName = h.plantNames(ids)[row.PlantID]
	resp.OK(c, row)
}
