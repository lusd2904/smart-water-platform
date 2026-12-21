package odorcontrol

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/units", h.units)
	g.GET("/monitor-logs", h.logs)
	g.POST("/monitor-logs", h.createMonitor)
	g.GET("/carbon-replaces", h.replaces)
	g.PUT("/carbon-replaces/:id/verify", h.verify)
	g.GET("/complaints", h.complaints)
	g.POST("/complaints", h.createComplaint)
	g.PUT("/complaints/:id/close", h.close)
}
func fail(c *gin.Context, e error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(e, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		h.DB.WithContext(c.Request.Context()).Table("plants").Pluck("id", &ids)
		return ids
	}
	return sc.PlantIDs
}
func (h *Handler) listQuery(c *gin.Context, model any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	q := scoped(h.DB.WithContext(c.Request.Context()), ids, model)
	raw := c.Query("plantId")
	if raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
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
func (h *Handler) list(c *gin.Context, model any, out any) {
	q, e := h.listQuery(c, model)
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
func (h *Handler) units(c *gin.Context) { var rows []OdorUnit; h.list(c, &OdorUnit{}, &rows) }
func (h *Handler) logs(c *gin.Context)  { var rows []MonitorLog; h.list(c, &MonitorLog{}, &rows) }
func (h *Handler) replaces(c *gin.Context) {
	var rows []CarbonReplace
	h.list(c, &CarbonReplace{}, &rows)
}
func (h *Handler) complaints(c *gin.Context) {
	var rows []OdorComplaint
	h.list(c, &OdorComplaint{}, &rows)
}
func (h *Handler) checkPlant(c *gin.Context, id uint) bool {
	if id == 0 {
		fail(c, invalid("请选择厂站"))
		return false
	}
	if !httputil.ContainsPlant(h.plantIDs(c), id) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return false
	}
	return true
}
func (h *Handler) createMonitor(c *gin.Context) {
	var row MonitorLog
	if !bind(c, &row) {
		return
	}
	if !h.checkPlant(c, row.PlantID) {
		return
	}
	sc := mw.Get(c)
	operator := ""
	if sc.UserID > 0 {
		operator = strconv.FormatUint(uint64(sc.UserID), 10)
	}
	if e := RecordMonitor(h.DB.WithContext(c.Request.Context()), &row, operator); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) verify(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		CertNo   string `json:"certNo"`
		Verifier string `json:"verifier"`
	}
	if !bind(c, &in) {
		return
	}
	var row CarbonReplace
	q, e := h.listQuery(c, &CarbonReplace{})
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if e = VerifyReplace(h.DB.WithContext(c.Request.Context()), id, in.CertNo, in.Verifier); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已验收"})
}
func (h *Handler) createComplaint(c *gin.Context) {
	var row OdorComplaint
	if !bind(c, &row) {
		return
	}
	if !h.checkPlant(c, row.PlantID) {
		return
	}
	if strings.TrimSpace(row.ComplaintNo) == "" || strings.TrimSpace(row.LocationDesc) == "" {
		fail(c, invalid("请填写投诉编号及发生位置"))
		return
	}
	row.ID = 0
	row.MeasureDesc = ""
	row.Satisfaction = ""
	row.Reviewer = ""
	row.ClosedAt = nil
	row.Status = "待处置"
	if e := h.DB.WithContext(c.Request.Context()).Create(&row).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) close(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		MeasureDesc  string `json:"measureDesc"`
		Satisfaction string `json:"satisfaction"`
		Reviewer     string `json:"reviewer"`
	}
	if !bind(c, &in) {
		return
	}
	q, e := h.listQuery(c, &OdorComplaint{})
	if e != nil {
		fail(c, e)
		return
	}
	var row OdorComplaint
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if e = CloseComplaint(h.DB.WithContext(c.Request.Context()), id, in.MeasureDesc, in.Satisfaction, in.Reviewer, row.Handler); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已闭环", "closedAt": time.Now()})
}
