package piperehab

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct {
	DB *gorm.DB
	mu sync.Mutex
}
type permitInput struct {
	PlantID   uint   `json:"plantId"`
	ProjectID uint   `json:"projectId"`
	PermitNo  string `json:"permitNo"`
	Applicant string `json:"applicant"`
}
type issueInput struct {
	Approver string `json:"approver"`
}
type closeInput struct {
	Verifier string `json:"verifier"`
	Note     string `json:"note"`
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	if err := EnsureSchema(db); err != nil {
		return
	}
	(&Handler{DB: db}).Routes(g)
}

func fail(c *gin.Context, err error) {
	var re requestError
	if errors.As(err, &re) {
		resp.Fail(c, re.status, re.message)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	resp.Fail(c, 500, "数据库操作失败")
}
func (h *Handler) allowed(c *gin.Context, id uint) error {
	sc := middleware.Get(c)
	if sc.PlantIDs != nil && len(sc.PlantIDs) > 0 {
		for _, v := range sc.PlantIDs {
			if v == id {
				return nil
			}
		}
		return requestError{403, "无权访问该厂站数据"}
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || sc.PlantIDs != nil {
		return requestError{403, "无权访问该厂站数据"}
	}
	if !h.DB.Migrator().HasTable("plants") {
		return requestError{403, "无权访问该厂站数据"}
	}
	var n int64
	if err := h.DB.Table("plants").Where("id = ?", id).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func (h *Handler) scope(c *gin.Context, model any) (*gorm.DB, error) {
	sc := middleware.Get(c)
	q := h.DB.WithContext(c.Request.Context())
	if !(strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil) {
		q = q.Where("plant_id IN ?", sc.PlantIDs)
	}
	if raw := c.Query("plantId"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if err := h.allowed(c, uint(n)); err != nil {
			return nil, err
		}
		q = q.Where("plant_id = ?", n)
	}
	return q.Model(model), nil
}
func (h *Handler) list(c *gin.Context, model any, rows any) {
	q, err := h.scope(c, model)
	if err == nil {
		err = q.Order("id DESC").Find(rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) Routes(g *gin.RouterGroup) {
	g.GET("/projects", func(c *gin.Context) { rows := []RehabProject{}; h.list(c, &RehabProject{}, &rows) })
	g.POST("/projects", h.createProject)
	g.GET("/gas-checks", func(c *gin.Context) { rows := []GasCheck{}; h.list(c, &GasCheck{}, &rows) })
	g.POST("/gas-checks", h.createGas)
	g.GET("/entry-permits", func(c *gin.Context) { rows := []EntryPermit{}; h.list(c, &EntryPermit{}, &rows) })
	g.POST("/entry-permits", h.createPermit)
	g.PUT("/entry-permits/:id/issue", h.issue)
	g.GET("/acceptances", func(c *gin.Context) { rows := []RehabAcceptance{}; h.list(c, &RehabAcceptance{}, &rows) })
	g.POST("/acceptances", h.createAcceptance)
	g.PUT("/acceptances/:id/close", h.close)
}
func (h *Handler) createProject(c *gin.Context) {
	var in RehabProject
	if !bind(c, &in) {
		return
	}
	if err := h.allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if strings.TrimSpace(in.ProjectNo) == "" || strings.TrimSpace(in.PipeSegmentCode) == "" || in.DefectLevel < 1 || in.DefectLevel > 4 || !finite(in.LengthM) || in.LengthM <= 0 || (in.Method != "CIPP紫外光固化" && in.Method != "局部树脂固化" && in.Method != "不锈钢双胀环") {
		fail(c, invalid("请填写有效项目编号、管段、缺陷等级、修复方法及长度"))
		return
	}
	p := RehabProject{PlantID: in.PlantID, ProjectNo: strings.TrimSpace(in.ProjectNo), PipeSegmentCode: strings.TrimSpace(in.PipeSegmentCode), DefectLevel: in.DefectLevel, Method: in.Method, LengthM: in.LengthM, Status: "待开工"}
	if err := h.DB.Create(&p).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, p)
}
func (h *Handler) project(c *gin.Context, id uint) (RehabProject, error) {
	var p RehabProject
	err := h.DB.WithContext(c.Request.Context()).First(&p, id).Error
	if err == nil {
		err = h.allowed(c, p.PlantID)
	}
	return p, err
}
func (h *Handler) createGas(c *gin.Context) {
	var in GasCheck
	if !bind(c, &in) {
		return
	}
	p, err := h.project(c, in.ProjectID)
	if err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != p.PlantID {
		fail(c, requestError{403, "厂站与项目不匹配"})
		return
	}
	g := GasCheck{PlantID: p.PlantID, ProjectID: p.ID, CheckNo: strings.TrimSpace(in.CheckNo), O2Pct: in.O2Pct, H2SPpm: in.H2SPpm, CH4LelPct: in.CH4LelPct, COPpm: in.COPpm, Tester: strings.TrimSpace(in.Tester), CheckedAt: time.Now()}
	if g.CheckNo == "" || g.Tester == "" {
		fail(c, invalid("检测编号和检测人不能为空"))
		return
	}
	evaluateGas(&g)
	if err = h.DB.Create(&g).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, g)
}
func (h *Handler) createPermit(c *gin.Context) {
	var in permitInput
	if !bind(c, &in) {
		return
	}
	p, err := h.project(c, in.ProjectID)
	if err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != p.PlantID {
		fail(c, requestError{403, "厂站与项目不匹配"})
		return
	}
	if strings.TrimSpace(in.PermitNo) == "" || strings.TrimSpace(in.Applicant) == "" {
		fail(c, invalid("许可编号和申请人不能为空"))
		return
	}
	x := EntryPermit{PlantID: p.PlantID, ProjectID: p.ID, PermitNo: strings.TrimSpace(in.PermitNo), Applicant: strings.TrimSpace(in.Applicant), Status: "待签发"}
	if err = h.DB.Create(&x).Error; err != nil {
		fail(c, err)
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
func (h *Handler) issue(c *gin.Context) {
	var in issueInput
	if !bind(c, &in) {
		return
	}
	id, err := h.actionID(c)
	if err != nil {
		fail(c, err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var x EntryPermit
		if err := lock(tx).First(&x, id).Error; err != nil {
			return err
		}
		if err := h.allowed(c, x.PlantID); err != nil {
			return err
		}
		var p RehabProject
		if err := lock(tx).Where("id = ? AND plant_id = ?", x.ProjectID, x.PlantID).First(&p).Error; err != nil {
			return err
		}
		return issuePermit(tx, &x, &p, in.Approver, time.Now())
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"message": "许可已签发"})
}
func (h *Handler) createAcceptance(c *gin.Context) {
	var in RehabAcceptance
	if !bind(c, &in) {
		return
	}
	p, err := h.project(c, in.ProjectID)
	if err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != p.PlantID {
		fail(c, requestError{403, "厂站与项目不匹配"})
		return
	}
	if strings.TrimSpace(in.AcceptNo) == "" || strings.TrimSpace(in.Operator) == "" {
		fail(c, invalid("验收编号和施工操作人不能为空"))
		return
	}
	x := RehabAcceptance{PlantID: p.PlantID, ProjectID: p.ID, AcceptNo: strings.TrimSpace(in.AcceptNo), WaterTightPassed: in.WaterTightPassed, CctvPassed: in.CctvPassed, Operator: strings.TrimSpace(in.Operator), Status: "待复核"}
	if err = h.DB.Create(&x).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) close(c *gin.Context) {
	var in closeInput
	if !bind(c, &in) {
		return
	}
	id, err := h.actionID(c)
	if err != nil {
		fail(c, err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var a RehabAcceptance
		if err := lock(tx).First(&a, id).Error; err != nil {
			return err
		}
		if err := h.allowed(c, a.PlantID); err != nil {
			return err
		}
		var p RehabProject
		if err := lock(tx).Where("id = ? AND plant_id = ?", a.ProjectID, a.PlantID).First(&p).Error; err != nil {
			return err
		}
		return closeAcceptance(tx, &a, &p, in.Verifier, in.Note, time.Now())
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"message": "验收已销号"})
}
