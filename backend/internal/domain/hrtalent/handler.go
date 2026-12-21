package hrtalent

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	code, message := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, message = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, message = 404, "记录不存在"
	}
	resp.Fail(c, code, message)
}

func allowed(c *gin.Context, id uint) error {
	if id == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		return requestError{status: 403, message: "无权访问该厂站数据"}
	}
	return nil
}

func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}

func recordID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) scope(c *gin.Context, model any) (*gorm.DB, error) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", mw.Get(c).PlantIDs)
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			return nil, invalid("厂站编号无效")
		}
		if err = allowed(c, uint(id)); err != nil {
			return nil, err
		}
		q = q.Where("plant_id = ?", id)
	}
	return q, nil
}

func list(c *gin.Context, rows any, q *gorm.DB) {
	if err := q.Order("id DESC").Find(rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) certificates(c *gin.Context) {
	var rows []Certificate
	q, err := h.scope(c, &Certificate{})
	if err != nil {
		fail(c, err)
		return
	}
	if err = q.Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	for i := range rows {
		rows[i].Status, rows[i].RemainingDays = certificateStatus(rows[i].ValidUntil, rows[i].Status, now)
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) shifts(c *gin.Context) {
	var rows []Shift
	q, err := h.scope(c, &Shift{})
	if err != nil {
		fail(c, err)
		return
	}
	list(c, &rows, q)
}
func (h *Handler) skills(c *gin.Context) {
	var rows []SkillAssessment
	q, err := h.scope(c, &SkillAssessment{})
	if err != nil {
		fail(c, err)
		return
	}
	list(c, &rows, q)
}
func (h *Handler) allowances(c *gin.Context) {
	var rows []PieceworkAllowance
	q, err := h.scope(c, &PieceworkAllowance{})
	if err != nil {
		fail(c, err)
		return
	}
	list(c, &rows, q)
}

func (h *Handler) createCertificate(c *gin.Context) {
	var in Certificate
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeCertificate(&in, time.Now()); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}

func (h *Handler) updateCertificate(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in Certificate
	if !bind(c, &in) {
		return
	}
	q, err := h.scope(c, &Certificate{})
	if err != nil {
		fail(c, err)
		return
	}
	var row Certificate
	if err = q.First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{status: 403, message: "禁止转移厂站数据"})
		return
	}
	if strings.TrimSpace(in.PersonName) != "" {
		row.PersonName = in.PersonName
	}
	if strings.TrimSpace(in.CertificateType) != "" {
		row.CertificateType = in.CertificateType
	}
	if strings.TrimSpace(in.CertificateNo) != "" {
		row.CertificateNo = in.CertificateNo
	}
	if strings.TrimSpace(in.IssuingAuthority) != "" {
		row.IssuingAuthority = in.IssuingAuthority
	}
	if !in.ValidUntil.IsZero() {
		row.ValidUntil = in.ValidUntil
	}
	if strings.TrimSpace(in.Status) != "" {
		row.Status = in.Status
	}
	if err = normalizeCertificate(&row, time.Now()); err != nil {
		fail(c, err)
		return
	}
	if err = h.DB.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createShift(c *gin.Context) {
	var in Shift
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeShift(&in); err != nil {
		fail(c, err)
		return
	}
	if err := shiftGate(h.DB.WithContext(c.Request.Context()), &in, 0, time.Now()); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}

func (h *Handler) updateShift(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in Shift
	if !bind(c, &in) {
		return
	}
	q, err := h.scope(c, &Shift{})
	if err != nil {
		fail(c, err)
		return
	}
	var row Shift
	if err = q.First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{status: 403, message: "禁止转移厂站数据"})
		return
	}
	in.PlantID = row.PlantID
	if err = normalizeShift(&in); err != nil {
		fail(c, err)
		return
	}
	if err = shiftGate(h.DB.WithContext(c.Request.Context()), &in, row.ID, time.Now()); err != nil {
		fail(c, err)
		return
	}
	row.PersonName, row.JobName, row.IsSpecial, row.StartAt, row.EndAt, row.Hours, row.Status = in.PersonName, in.JobName, in.IsSpecial, in.StartAt, in.EndAt, in.Hours, in.Status
	if err = h.DB.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createSkill(c *gin.Context) {
	var in SkillAssessment
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeSkill(&in); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}

func (h *Handler) updateSkill(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in SkillAssessment
	if !bind(c, &in) {
		return
	}
	q, err := h.scope(c, &SkillAssessment{})
	if err != nil {
		fail(c, err)
		return
	}
	var row SkillAssessment
	if err = q.First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{status: 403, message: "禁止转移厂站数据"})
		return
	}
	in.PlantID = row.PlantID
	if err = normalizeSkill(&in); err != nil {
		fail(c, err)
		return
	}
	row.PersonName, row.CurrentLevel, row.AppliedLevel, row.PracticalScore, row.Assessor, row.PromotionResult, row.Status = in.PersonName, in.CurrentLevel, in.AppliedLevel, in.PracticalScore, in.Assessor, in.PromotionResult, in.Status
	if err = h.DB.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createAllowance(c *gin.Context) {
	var in PieceworkAllowance
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeAllowance(&in); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}

func (h *Handler) updateAllowance(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in PieceworkAllowance
	if !bind(c, &in) {
		return
	}
	q, err := h.scope(c, &PieceworkAllowance{})
	if err != nil {
		fail(c, err)
		return
	}
	var row PieceworkAllowance
	if err = q.First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{status: 403, message: "禁止转移厂站数据"})
		return
	}
	in.PlantID = row.PlantID
	if err = normalizeAllowance(&in); err != nil {
		fail(c, err)
		return
	}
	row.WorkOrderNo, row.WorkerName, row.Quantity, row.UnitPrice, row.Amount, row.Preparer, row.Reviewer, row.Status = in.WorkOrderNo, in.WorkerName, in.Quantity, in.UnitPrice, in.Amount, in.Preparer, in.Reviewer, in.Status
	if err = h.DB.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

// Register 挂载人力领域路由并按配置初始化表结构。
func Register(g *gin.RouterGroup, db *gorm.DB, seed bool) {
	h := &Handler{DB: db}
	var schemaErr error
	if seed {
		schemaErr = PolishDemoData(db)
	} else {
		schemaErr = EnsureSchema(db)
	}
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, 500, "人力领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/certificates", h.certificates)
	g.POST("/certificates", h.createCertificate)
	g.PUT("/certificates/:id", h.updateCertificate)
	g.GET("/shifts", h.shifts)
	g.POST("/shifts", h.createShift)
	g.PUT("/shifts/:id", h.updateShift)
	g.GET("/skills", h.skills)
	g.POST("/skills", h.createSkill)
	g.PUT("/skills/:id", h.updateSkill)
	g.GET("/allowances", h.allowances)
	g.POST("/allowances", h.createAllowance)
	g.PUT("/allowances/:id", h.updateAllowance)
}
