package projsettle

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	Handler{DB: db}.registerRoutes(g)
}
func (h Handler) Register(g *gin.RouterGroup) { Register(g, h.DB) }
func (h Handler) registerRoutes(g *gin.RouterGroup) {
	g.GET("/projects", h.projects)
	g.POST("/projects", h.createProject)
	g.PUT("/projects/:id/complete", h.complete)
	g.GET("/changes", h.changes)
	g.POST("/changes", h.createChange)
	g.PUT("/changes/:id/approve", h.approveChange)
	g.GET("/settlements", h.settlements)
	g.POST("/settlements", h.createSettlement)
	g.PUT("/settlements/:id/approve", h.approveSettlement)
	g.GET("/payments", h.payments)
	g.POST("/payments", h.createPayment)
}
func (h Handler) scopePlantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
func (h Handler) allowed(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scopePlantIDs(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func fail(c *gin.Context, e error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(e, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) list(c *gin.Context, modelValue, out any) {
	ids := h.scopePlantIDs(c)
	if len(ids) == 0 {
		if strings.TrimSpace(c.Query("plantId")) != "" {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		resp.OK(c, gin.H{"list": []any{}})
		return
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(modelValue), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	if e := q.Order("id DESC").Limit(500).Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) projects(c *gin.Context) { var x []CapitalProject; h.list(c, &CapitalProject{}, &x) }
func (h Handler) changes(c *gin.Context) {
	var x []DesignChangeOrder
	h.list(c, &DesignChangeOrder{}, &x)
}
func (h Handler) settlements(c *gin.Context) {
	var x []FinalSettlement
	h.list(c, &FinalSettlement{}, &x)
}
func (h Handler) payments(c *gin.Context) { var x []SettlePayment; h.list(c, &SettlePayment{}, &x) }
func (h Handler) createProject(c *gin.Context) {
	var x CapitalProject
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if !finite(x.ApprovedBudgetWan) || x.ApprovedBudgetWan <= 0 || strings.TrimSpace(x.ProjectCode) == "" || strings.TrimSpace(x.ProjectName) == "" {
		fail(c, invalid("项目编号、名称不能为空，批复概算须为有限正数"))
		return
	}
	x.ID = 0
	x.ApprovedChangeWan = 0
	x.PaidWan = 0
	x.Status = "在建"
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return tx.Create(&x).Error }); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) complete(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x CapitalProject
	if e = h.DB.WithContext(c.Request.Context()).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p CapitalProject
		if er := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; er != nil {
			return er
		}
		r := tx.Model(&CapitalProject{}).Where("id = ? AND status = ?", id, "在建").Update("status", "已竣工待决算")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("项目状态已变化，无法竣工")
		}
		return nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已竣工待决算"})
}
func (h Handler) createChange(c *gin.Context) {
	var x DesignChangeOrder
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if !finite(x.ChangeAmountWan) || x.ChangeAmountWan <= 0 || strings.TrimSpace(x.ChangeNo) == "" {
		fail(c, invalid("变更编号不能为空，变更金额须为有限正数"))
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if a.UserID == 0 {
		fail(c, invalid("无法解析已认证变更发起人"))
		return
	}
	x.ID = 0
	x.Status = "待审定"
	x.Approver = ""
	x.ApproverUserID = 0
	x.ApprovedAt = nil
	x.ProposerUserID = a.UserID
	x.Proposer = a.Name
	if x.Proposer == "" {
		x.Proposer = a.Username
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p CapitalProject
		if er := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", x.PlantID).First(&p, x.ProjectID).Error; er != nil {
			return er
		}
		if p.Status == "已决算归档" {
			return invalid("已决算归档项目不能新增变更")
		}
		return tx.Create(&x).Error
	}); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) approveChange(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x DesignChangeOrder
	if e = h.DB.WithContext(c.Request.Context()).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	var in struct {
		BoardResolutionNo string `json:"boardResolutionNo"`
	}
	if !bind(c, &in) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = ApproveChange(h.DB.WithContext(c.Request.Context()), id, in.BoardResolutionNo, a, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已审定"})
}
func (h Handler) createSettlement(c *gin.Context) {
	var x FinalSettlement
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if !finite(x.SubmittedWan) || !finite(x.AuditedWan) || x.SubmittedWan <= 0 || x.AuditedWan <= 0 || x.AuditedWan > x.SubmittedWan || strings.TrimSpace(x.SettleNo) == "" {
		fail(c, invalid("决算编号不能为空，且须满足0 < 审定金额 <= 送审金额"))
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if a.UserID == 0 {
		fail(c, invalid("无法解析已认证送审人"))
		return
	}
	x.ID = 0
	x.Status = "待终审"
	x.ReductionRatePct = 0
	x.FinalApprover = ""
	x.FinalApproverUserID = 0
	x.ApprovedAt = nil
	x.SubmitterUserID = a.UserID
	x.Submitter = a.Name
	if x.Submitter == "" {
		x.Submitter = a.Username
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p CapitalProject
		if er := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", x.PlantID).First(&p, x.ProjectID).Error; er != nil {
			return er
		}
		if p.Status == "已决算归档" {
			return invalid("项目已决算归档")
		}
		return tx.Create(&x).Error
	}); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) approveSettlement(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x FinalSettlement
	if e = h.DB.WithContext(c.Request.Context()).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = ApproveSettlement(h.DB.WithContext(c.Request.Context()), id, a, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已审定"})
}
func (h Handler) createPayment(c *gin.Context) {
	var x SettlePayment
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if a.UserID == 0 {
		fail(c, invalid("无法解析已认证付款审批人"))
		return
	}
	x.Approver = a.Name
	if x.Approver == "" {
		x.Approver = a.Username
	}
	x.ApproverUserID = a.UserID
	var u model.User
	if x.HandlerUserID == 0 || h.DB.WithContext(c.Request.Context()).Select("id", "username", "name").First(&u, x.HandlerUserID).Error != nil {
		fail(c, invalid("付款经办人须为有效用户"))
		return
	}
	x.Handler = u.Name
	if x.Handler == "" {
		x.Handler = u.Username
	}
	if e := CreatePayment(h.DB.WithContext(c.Request.Context()), &x, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
