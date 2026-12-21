package rdinnov

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"sync"
	"time"
)

var writeMu sync.Mutex

type Handler struct{ DB *gorm.DB }

func scopePlantIDs(db *gorm.DB, s *mw.Scope) []uint {
	if s == nil {
		return []uint{}
	}
	if strings.EqualFold(strings.TrimSpace(s.Role), "admin") && s.PlantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return []uint{}
		}
		var ids []uint
		if db.Table("plants").Pluck("id", &ids).Error != nil {
			return []uint{}
		}
		return ids
	}
	if len(s.PlantIDs) == 0 {
		return []uint{}
	}
	return s.PlantIDs
}
func fail(c *gin.Context, e error) {
	var re requestError
	if errors.As(e, &re) {
		resp.Fail(c, re.status, re.message)
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		resp.Fail(c, 404, "记录不存在")
	} else {
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) ids(c *gin.Context) []uint {
	return scopePlantIDs(h.DB.WithContext(c.Request.Context()), mw.Get(c))
}
func (h *Handler) allowed(c *gin.Context, id uint) error {
	if !httputil.ContainsPlant(h.ids(c), id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func (h *Handler) list(c *gin.Context, m, out any) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			fail(c, invalid("厂站编号无效"))
			return
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			fail(c, requestError{403, "无权访问该厂站数据"})
			return
		}
		q = q.Where("plant_id = ?", n)
	}
	if e := q.Order("id DESC").Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) Routes(g *gin.RouterGroup) {
	g.GET("/projects", func(c *gin.Context) { x := []RdProject{}; h.list(c, &RdProject{}, &x) })
	g.POST("/projects", h.createProject)
	g.GET("/expenses", func(c *gin.Context) { x := []RdExpenseLedger{}; h.list(c, &RdExpenseLedger{}, &x) })
	g.POST("/expenses", h.createExpense)
	g.PUT("/expenses/:id/approve", h.approveExpense)
	g.GET("/patents", func(c *gin.Context) { x := []PatentAsset{}; h.list(c, &PatentAsset{}, &x) })
	g.POST("/patents", h.createPatent)
	g.GET("/closures", func(c *gin.Context) { x := []ProjectClosure{}; h.list(c, &ProjectClosure{}, &x) })
	g.POST("/closures", h.createClosure)
	g.PUT("/closures/:id/approve", h.approveClosure)
}
func oneOf(s string, a ...string) bool {
	for _, v := range a {
		if s == v {
			return true
		}
	}
	return false
}
func (h *Handler) project(c *gin.Context, id uint) (RdProject, error) {
	var p RdProject
	e := h.DB.WithContext(c.Request.Context()).First(&p, id).Error
	if e == nil {
		e = h.allowed(c, p.PlantID)
	}
	return p, e
}
func (h *Handler) createProject(c *gin.Context) {
	var in RdProject
	if !bind(c, &in) {
		return
	}
	if e := h.allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	if strings.TrimSpace(in.ProjectCode) == "" || strings.TrimSpace(in.ProjectName) == "" || strings.TrimSpace(in.LeadDept) == "" || !finite(in.BudgetWan) || in.BudgetWan <= 0 || !oneOf(in.Category, "膜材料", "智慧算法", "节能降碳", "管网装备") {
		fail(c, invalid("请填写有效课题信息及正数预算"))
		return
	}
	x := RdProject{PlantID: in.PlantID, ProjectCode: strings.TrimSpace(in.ProjectCode), ProjectName: strings.TrimSpace(in.ProjectName), LeadDept: strings.TrimSpace(in.LeadDept), Category: in.Category, BudgetWan: in.BudgetWan, SpentWan: 0, Status: "立项在研"}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, invalid("课题编号冲突或保存失败"))
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createExpense(c *gin.Context) {
	var in RdExpenseLedger
	if !bind(c, &in) {
		return
	}
	if e := h.allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	p, e := h.project(c, in.ProjectID)
	if e != nil {
		fail(c, e)
		return
	}
	if p.PlantID != in.PlantID {
		fail(c, requestError{403, "厂站与课题不匹配"})
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name, uid := strings.TrimSpace(in.Collector), in.CollectorUserID
	if a.UserID > 0 {
		name, uid = strings.TrimSpace(a.Name), a.UserID
		if name == "" {
			name = strings.TrimSpace(a.Username)
		}
	}
	if !finite(in.AmountWan) || in.AmountWan <= 0 || strings.TrimSpace(in.VoucherNo) == "" || name == "" || !oneOf(in.CostType, "人员人工", "直接投入", "折旧摊销", "委托研发") {
		fail(c, invalid("费用、凭证号、归集人或费用类型无效"))
		return
	}
	x := RdExpenseLedger{PlantID: p.PlantID, ProjectID: p.ID, VoucherNo: strings.TrimSpace(in.VoucherNo), CostType: in.CostType, AmountWan: in.AmountWan, Collector: name, CollectorUserID: uid, Status: "待复核"}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e = h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, invalid("凭证号已存在或保存失败"))
		return
	}
	resp.OK(c, x)
}
func (h *Handler) actionID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) approveExpense(c *gin.Context) {
	id, e := h.actionID(c)
	if e != nil {
		fail(c, e)
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var x RdExpenseLedger
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&x, id).Error; e != nil {
			return e
		}
		if e := h.allowed(c, x.PlantID); e != nil {
			return e
		}
		var p RdProject
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", x.ProjectID, x.PlantID).First(&p).Error; e != nil {
			return e
		}
		a := httputil.ResolveActor(tx, mw.Get(c))
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = strings.TrimSpace(a.Username)
		}
		return approveExpense(tx, &x, &p, name, a.UserID, time.Now())
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"message": "费用已入账"})
}
func (h *Handler) createPatent(c *gin.Context) {
	var in PatentAsset
	if !bind(c, &in) {
		return
	}
	p, e := h.project(c, in.ProjectID)
	if e != nil {
		fail(c, e)
		return
	}
	if in.PlantID != 0 && in.PlantID != p.PlantID {
		fail(c, requestError{403, "厂站与课题不匹配"})
		return
	}
	if strings.TrimSpace(in.AppNo) == "" || strings.TrimSpace(in.PatentName) == "" || strings.TrimSpace(in.FirstInventor) == "" || !oneOf(in.PatentType, "发明专利", "实用新型", "软件著作权") {
		fail(c, invalid("专利信息无效"))
		return
	}
	x := PatentAsset{PlantID: p.PlantID, ProjectID: p.ID, AppNo: strings.TrimSpace(in.AppNo), PatentName: strings.TrimSpace(in.PatentName), PatentType: in.PatentType, FirstInventor: strings.TrimSpace(in.FirstInventor), Status: "受理中"}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e = h.DB.Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createClosure(c *gin.Context) {
	var in ProjectClosure
	if !bind(c, &in) {
		return
	}
	p, e := h.project(c, in.ProjectID)
	if e != nil {
		fail(c, e)
		return
	}
	if in.PlantID != 0 && in.PlantID != p.PlantID {
		fail(c, requestError{403, "厂站与课题不匹配"})
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name, uid := strings.TrimSpace(in.Applicant), in.ApplicantUserID
	if a.UserID > 0 {
		name, uid = strings.TrimSpace(a.Name), a.UserID
		if name == "" {
			name = strings.TrimSpace(a.Username)
		}
	}
	if strings.TrimSpace(in.ClosureNo) == "" || name == "" || !finite(in.AchieveRatePct) {
		fail(c, invalid("验收编号、申报人和成果达成率无效"))
		return
	}
	x := ProjectClosure{PlantID: p.PlantID, ProjectID: p.ID, ClosureNo: strings.TrimSpace(in.ClosureNo), AchieveRatePct: in.AchieveRatePct, Applicant: name, ApplicantUserID: uid, Status: "待验收"}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e = h.DB.Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) approveClosure(c *gin.Context) {
	id, e := h.actionID(c)
	if e != nil {
		fail(c, e)
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var x ProjectClosure
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&x, id).Error; e != nil {
			return e
		}
		if e := h.allowed(c, x.PlantID); e != nil {
			return e
		}
		var p RdProject
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", x.ProjectID, x.PlantID).First(&p).Error; e != nil {
			return e
		}
		a := httputil.ResolveActor(tx, mw.Get(c))
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = strings.TrimSpace(a.Username)
		}
		return approveClosure(tx, &x, &p, name, a.UserID, time.Now())
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"message": "课题结题验收通过"})
}
func Register(g *gin.RouterGroup, db *gorm.DB) { _ = EnsureSchema(db); (&Handler{DB: db}).Routes(g) }
