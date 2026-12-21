package groupfinance

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/instruments", h.listInstruments)
	g.GET("/drawdowns", h.listDrawdowns)
	g.POST("/drawdowns", h.createDrawdown)
	g.PUT("/drawdowns/:id/approve", h.approveDrawdown)
	g.GET("/repayments", h.listRepayments)
	g.PUT("/repayments/:id/pay", h.payRepayment)
	g.GET("/dscr-tests", h.listDscr)
	g.POST("/dscr-tests", h.createDscr)
}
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
func (h *Handler) plants(c *gin.Context) []uint {
	sc := mw.Get(c)
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		var ids []uint
		if h.DB != nil && h.DB.Migrator().HasTable("plants") {
			_ = h.DB.WithContext(c.Request.Context()).Raw("SELECT id FROM plants ORDER BY id").Scan(&ids).Error
		}
		return ids
	}
	return sc.PlantIDs
}
func (h *Handler) allowed(c *gin.Context, id uint) error {
	if id == 0 || !httputil.ContainsPlant(h.plants(c), id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func (h *Handler) scoped(c *gin.Context) (*gorm.DB, error) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()), "plant_id", h.plants(c))
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if e = h.allowed(c, uint(n)); e != nil {
			return nil, e
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) listInstruments(c *gin.Context) {
	var rows []CapInstrument
	q, e := h.scoped(c)
	if e == nil {
		e = q.Order("id DESC").Find(&rows).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) listDrawdowns(c *gin.Context) {
	var rows []Drawdown
	q, e := h.scoped(c)
	if e == nil {
		e = q.Order("id DESC").Find(&rows).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) listRepayments(c *gin.Context) {
	var rows []Repayment
	q, e := h.scoped(c)
	if e == nil {
		e = q.Order("id DESC").Find(&rows).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) listDscr(c *gin.Context) {
	var rows []DscrTest
	q, e := h.scoped(c)
	if e == nil {
		e = q.Order("id DESC").Find(&rows).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) createDrawdown(c *gin.Context) {
	var in Drawdown
	if !bind(c, &in) {
		return
	}
	if e := h.allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e := submitDrawdown(h.DB.WithContext(c.Request.Context()), &in, actor); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) approveDrawdown(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		fail(c, invalid("拨付单编号无效"))
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !bind(c, &in) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	row, e := approveDrawdown(h.DB.WithContext(c.Request.Context()), uint(n), h.plants(c), in.Approver, actor)
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) payRepayment(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		fail(c, invalid("还款编号无效"))
		return
	}
	var in struct {
		Payer string `json:"payer"`
	}
	if !bind(c, &in) {
		return
	}
	var before Repayment
	if e = h.DB.WithContext(c.Request.Context()).First(&before, uint(n)).Error; e != nil {
		fail(c, e)
		return
	}
	if e = h.allowed(c, before.PlantID); e != nil {
		fail(c, e)
		return
	}
	row, e := payRepayment(h.DB.WithContext(c.Request.Context()), uint(n), in.Payer)
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createDscr(c *gin.Context) {
	var in DscrTest
	if !bind(c, &in) {
		return
	}
	if e := h.allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	var cap CapInstrument
	if e := h.DB.WithContext(c.Request.Context()).Where("id = ? AND plant_id = ?", in.InstrumentID, in.PlantID).First(&cap).Error; e != nil {
		fail(c, e)
		return
	}
	in.ID = 0
	row, e := buildDscr(in)
	if e == nil {
		e = h.DB.WithContext(c.Request.Context()).Create(&row).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
