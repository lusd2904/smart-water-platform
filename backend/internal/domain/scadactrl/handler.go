package scadactrl

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) scope(c *gin.Context, m any) (*gorm.DB, error) {
	ids := mw.Get(c).PlantIDs
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if p := c.Query("plantId"); p != "" {
		n, e := strconv.ParseUint(p, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func id(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) list(c *gin.Context, m any, out any) {
	q, e := h.scope(c, m)
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.Order("id DESC").Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) rules(c *gin.Context)    { var x []InterlockRule; h.list(c, &InterlockRule{}, &x) }
func (h *Handler) tickets(c *gin.Context)  { var x []ControlTicket; h.list(c, &ControlTicket{}, &x) }
func (h *Handler) commands(c *gin.Context) { var x []CommandReceipt; h.list(c, &CommandReceipt{}, &x) }
func (h *Handler) audits(c *gin.Context)   { var x []OverrideAudit; h.list(c, &OverrideAudit{}, &x) }
func (h *Handler) createRule(c *gin.Context) {
	var x InterlockRule
	if !h.bind(c, &x) {
		return
	}
	if x.PlantID == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.RuleCode = strings.TrimSpace(x.RuleCode)
	x.DeviceTag = strings.TrimSpace(x.DeviceTag)
	x.MetricName = strings.TrimSpace(x.MetricName)
	if x.RuleCode == "" || x.DeviceTag == "" || x.MetricName == "" || x.MinLimit > x.MaxLimit {
		fail(c, invalid("请填写规则编号、设备位号、指标名称及有效范围"))
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) updateRule(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in InterlockRule
	if !h.bind(c, &in) {
		return
	}
	q, e := h.scope(c, &InterlockRule{})
	if e != nil {
		fail(c, e)
		return
	}
	var x InterlockRule
	if e = q.First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if in.PlantID != 0 && in.PlantID != x.PlantID {
		fail(c, requestError{403, "禁止转移厂站数据"})
		return
	}
	in.PlantID = x.PlantID
	in.ID = x.ID
	if in.RuleCode == "" {
		in.RuleCode = x.RuleCode
	}
	if in.DeviceTag == "" {
		in.DeviceTag = x.DeviceTag
	}
	if in.MetricName == "" {
		in.MetricName = x.MetricName
	}
	if in.MinLimit > in.MaxLimit {
		fail(c, invalid("联锁范围无效"))
		return
	}
	e = h.DB.WithContext(c.Request.Context()).Model(&x).Updates(map[string]any{"rule_code": in.RuleCode, "device_tag": in.DeviceTag, "metric_name": in.MetricName, "unit": in.Unit, "min_limit": in.MinLimit, "max_limit": in.MaxLimit, "enabled": in.Enabled, "description": in.Description}).Error
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) createTicket(c *gin.Context) {
	var x ControlTicket
	if !h.bind(c, &x) {
		return
	}
	if x.PlantID == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.TicketNo = strings.TrimSpace(x.TicketNo)
	x.DeviceTag = strings.TrimSpace(x.DeviceTag)
	x.Operator = strings.TrimSpace(x.Operator)
	x.Reason = strings.TrimSpace(x.Reason)
	if x.TicketNo == "" || x.DeviceTag == "" || x.Operator == "" || x.Reason == "" || (x.ActionType != "遥控分合" && x.ActionType != "遥调设定") {
		fail(c, invalid("请填写操作票、设备、操作人、原因及有效操作类型"))
		return
	}
	x.Status = "待复核"
	x.Guardian = ""
	x.ReviewedAt = nil
	x.ExecutedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) updateTicket(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in ControlTicket
	if !h.bind(c, &in) {
		return
	}
	q, e := h.scope(c, &ControlTicket{})
	if e != nil {
		fail(c, e)
		return
	}
	var x ControlTicket
	if e = q.First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if in.PlantID != 0 && in.PlantID != x.PlantID {
		fail(c, requestError{403, "禁止转移厂站数据"})
		return
	}
	if x.Status != "待复核" {
		fail(c, invalid("仅待复核操作票允许修改"))
		return
	}
	res := h.DB.WithContext(c.Request.Context()).Model(&ControlTicket{}).
		Where("id = ? AND plant_id = ? AND status = ?", x.ID, x.PlantID, "待复核").
		Updates(map[string]any{
			"ticket_no":         in.TicketNo,
			"device_tag":        in.DeviceTag,
			"action_type":       in.ActionType,
			"target_value":      in.TargetValue,
			"unit":              in.Unit,
			"interlock_rule_id": in.InterlockRuleID,
			"operator":          in.Operator,
			"reason":            in.Reason,
			"guardian":          "",
			"status":            "待复核",
		})
	if res.Error != nil {
		fail(c, res.Error)
		return
	}
	if res.RowsAffected != 1 {
		fail(c, invalid("仅待复核操作票允许修改，请刷新重试"))
		return
	}
	x.TicketNo = in.TicketNo
	x.DeviceTag = in.DeviceTag
	x.ActionType = in.ActionType
	x.TargetValue = in.TargetValue
	x.Unit = in.Unit
	x.InterlockRuleID = in.InterlockRuleID
	x.Operator = in.Operator
	x.Reason = in.Reason
	x.Guardian = ""
	x.Status = "待复核"
	resp.OK(c, x)
}
func (h *Handler) reviewTicket(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Guardian string `json:"guardian"`
	}
	if !h.bind(c, &in) {
		return
	}
	q, e := h.scope(c, &ControlTicket{})
	if e != nil {
		fail(c, e)
		return
	}
	var x ControlTicket
	if e = q.First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if e = review(h.DB.WithContext(c.Request.Context()), n, in.Guardian, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": n, "status": "已复核"})
}
func (h *Handler) executeTicket(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	q, e := h.scope(c, &ControlTicket{})
	if e != nil {
		fail(c, e)
		return
	}
	var x ControlTicket
	if e = q.First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	r, e := execute(h.DB.WithContext(c.Request.Context()), n, x.Operator, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) rejectTicket(c *gin.Context) {
	h.changeStatus(c, &ControlTicket{}, "已驳回", "待复核")
}
func (h *Handler) createAudit(c *gin.Context) {
	var x OverrideAudit
	if !h.bind(c, &x) {
		return
	}
	if x.PlantID == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.Status = "待审批"
	x.Approver = ""
	x.ApprovedAt = nil
	if strings.TrimSpace(x.Applicant) == "" || strings.TrimSpace(x.Reason) == "" || x.AuditNo == "" || !x.ExpiresAt.After(time.Now()) {
		fail(c, invalid("请填写申请人、原因、审批单号和未来有效期"))
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) auditDecision(c *gin.Context, approve bool) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Approver string `json:"approver"`
		Reason   string `json:"reason"`
	}
	if !h.bind(c, &in) {
		return
	}
	q, e := h.scope(c, &OverrideAudit{})
	if e != nil {
		fail(c, e)
		return
	}
	var x OverrideAudit
	if e = q.First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	in.Approver = strings.TrimSpace(in.Approver)
	in.Reason = strings.TrimSpace(in.Reason)
	if approve && (in.Approver == "" || in.Reason == "" || strings.EqualFold(in.Approver, strings.TrimSpace(x.Applicant))) {
		fail(c, invalid("审批人和审批意见不能为空，且审批人与申请人必须不同"))
		return
	}
	status := "已驳回"
	var at any
	if approve {
		status = "已批准"
		t := time.Now()
		at = t
	}
	r := h.DB.WithContext(c.Request.Context()).Model(&OverrideAudit{}).Where("id = ? AND status = ?", n, "待审批").Updates(map[string]any{"status": status, "approver": in.Approver, "reason": in.Reason, "approved_at": at})
	if r.Error != nil {
		fail(c, r.Error)
		return
	}
	if r.RowsAffected != 1 {
		fail(c, invalid("审批单已处理或状态已变化"))
		return
	}
	resp.OK(c, gin.H{"id": n, "status": status})
}
func (h *Handler) approveAudit(c *gin.Context) { h.auditDecision(c, true) }
func (h *Handler) rejectAudit(c *gin.Context)  { h.auditDecision(c, false) }
func (h *Handler) changeStatus(c *gin.Context, m any, status, from string) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	q, e := h.scope(c, m)
	if e != nil {
		fail(c, e)
		return
	}
	r := q.Where("id = ? AND status = ?", n, from).Update("status", status)
	if r.Error != nil {
		fail(c, r.Error)
		return
	}
	if r.RowsAffected != 1 {
		fail(c, requestError{http.StatusBadRequest, "记录状态已变化，无法处理"})
		return
	}
	resp.OK(c, gin.H{"id": n, "status": status})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	h := &Handler{DB: db}
	if e := EnsureSchema(db); e != nil {
		g.Use(func(c *gin.Context) { resp.Fail(c, 500, "SCADA领域初始化失败") })
		return
	}
	g.GET("/rules", h.rules)
	g.POST("/rules", h.createRule)
	g.PUT("/rules/:id", h.updateRule)
	g.GET("/tickets", h.tickets)
	g.POST("/tickets", h.createTicket)
	g.PUT("/tickets/:id", h.updateTicket)
	g.PUT("/tickets/:id/review", h.reviewTicket)
	g.POST("/tickets/:id/execute", h.executeTicket)
	g.PUT("/tickets/:id/reject", func(c *gin.Context) { h.changeStatus(c, &ControlTicket{}, "已驳回", "待复核") })
	g.GET("/commands", h.commands)
	g.GET("/audits", h.audits)
	g.POST("/audits", h.createAudit)
	g.PUT("/audits/:id/approve", h.approveAudit)
	g.PUT("/audits/:id/reject", h.rejectAudit)
}
