package ruralrevital

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&GridSteward{}, &FeeCollect{}, &FundGrant{}, &QualityAudit{})
}
func apiFail(c *gin.Context, err error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bindJSON(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := middleware.Get(c)
	if sc.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return sc.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	_ = h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error
	return ids
}
func (h *Handler) scoped(c *gin.Context, model any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, m any, out any) {
	q, e := h.scoped(c, m)
	if e != nil {
		apiFail(c, e)
		return
	}
	if e = q.Order("id DESC").Find(out).Error; e != nil {
		apiFail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) stewards(c *gin.Context) { var rows []GridSteward; h.list(c, &GridSteward{}, &rows) }
func (h *Handler) fees(c *gin.Context)     { var rows []FeeCollect; h.list(c, &FeeCollect{}, &rows) }
func (h *Handler) grants(c *gin.Context)   { var rows []FundGrant; h.list(c, &FundGrant{}, &rows) }
func (h *Handler) audits(c *gin.Context)   { var rows []QualityAudit; h.list(c, &QualityAudit{}, &rows) }
func allowed(c *gin.Context, ids []uint, id uint) error {
	if id == 0 || !httputil.ContainsPlant(ids, id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func (h *Handler) createSteward(c *gin.Context) {
	var row GridSteward
	if !bindJSON(c, &row) {
		return
	}
	if e := allowed(c, h.plantIDs(c), row.PlantID); e != nil {
		apiFail(c, e)
		return
	}
	row.ID = 0
	row.StewardCode = strings.TrimSpace(row.StewardCode)
	row.StewardName = strings.TrimSpace(row.StewardName)
	row.VillageName = strings.TrimSpace(row.VillageName)
	if row.StewardCode == "" || row.StewardName == "" || row.VillageName == "" || !finite(row.AnnualFundWan) || row.AnnualFundWan < 0 {
		apiFail(c, invalid("请填写有效管护员及年度预算"))
		return
	}
	row.UsedFundWan = 0
	row.AssessStatus = "合格"
	if e := h.DB.WithContext(c.Request.Context()).Create(&row).Error; e != nil {
		apiFail(c, e)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) restoreAssessment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		apiFail(c, invalid("记录编号无效"))
		return
	}
	var in struct {
		AssessStatus string `json:"assessStatus"`
	}
	if !bindJSON(c, &in) {
		return
	}
	if strings.TrimSpace(in.AssessStatus) != "合格" {
		apiFail(c, invalid("整改复核后方可恢复为合格"))
		return
	}
	q, err := h.scoped(c, &GridSteward{})
	if err != nil {
		apiFail(c, err)
		return
	}
	res := q.Where("id = ?", uint(id)).Update("assess_status", "合格")
	if res.Error != nil {
		apiFail(c, res.Error)
		return
	}
	if res.RowsAffected != 1 {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	var row GridSteward
	if err = h.DB.WithContext(c.Request.Context()).First(&row, uint(id)).Error; err != nil {
		apiFail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createFee(c *gin.Context) {
	var row FeeCollect
	if !bindJSON(c, &row) {
		return
	}
	if e := allowed(c, h.plantIDs(c), row.PlantID); e != nil {
		apiFail(c, e)
		return
	}
	if e := CreateFeeCollect(h.DB.WithContext(c.Request.Context()), &row); e != nil {
		apiFail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createGrant(c *gin.Context) {
	var row FundGrant
	if !bindJSON(c, &row) {
		return
	}
	if e := allowed(c, h.plantIDs(c), row.PlantID); e != nil {
		apiFail(c, e)
		return
	}
	if e := CreateFundGrant(h.DB.WithContext(c.Request.Context()), &row); e != nil {
		apiFail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) disburse(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || id == 0 {
		apiFail(c, invalid("记录编号无效"))
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !bindJSON(c, &in) {
		return
	}
	var row FundGrant
	if e = h.DB.WithContext(c.Request.Context()).First(&row, uint(id)).Error; e != nil {
		apiFail(c, e)
		return
	}
	if e = allowed(c, h.plantIDs(c), row.PlantID); e != nil {
		apiFail(c, e)
		return
	}
	if e = DisburseFundGrant(h.DB.WithContext(c.Request.Context()), uint(id), in.Approver); e != nil {
		apiFail(c, e)
		return
	}
	_ = h.DB.WithContext(c.Request.Context()).First(&row, uint(id)).Error
	resp.OK(c, row)
}
func (h *Handler) createAudit(c *gin.Context) {
	var row QualityAudit
	if !bindJSON(c, &row) {
		return
	}
	if e := allowed(c, h.plantIDs(c), row.PlantID); e != nil {
		apiFail(c, e)
		return
	}
	if e := CreateQualityAudit(h.DB.WithContext(c.Request.Context()), &row); e != nil {
		apiFail(c, e)
		return
	}
	resp.OK(c, row)
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/grid-stewards", h.stewards)
	g.POST("/grid-stewards", h.createSteward)
	g.PUT("/grid-stewards/:id/assess-status", h.restoreAssessment)
	g.GET("/fee-collects", h.fees)
	g.POST("/fee-collects", h.createFee)
	g.GET("/fund-grants", h.grants)
	g.POST("/fund-grants", h.createGrant)
	g.PUT("/fund-grants/:id/disburse", h.disburse)
	g.GET("/quality-audits", h.audits)
	g.POST("/quality-audits", h.createAudit)
}
