package ruralsewage

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&RuralSewageSite{}, &SiteInspectLog{}, &VendorDeduction{}, &SiteResumeOrder{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/sites", h.sites)
	g.POST("/sites", h.createSite)
	g.GET("/inspects", h.inspects)
	g.POST("/inspects", h.createInspect)
	g.GET("/deductions", h.deductions)
	g.POST("/deductions", h.createDeduction)
	g.PUT("/deductions/:id/settle", h.settle)
	g.GET("/resumes", h.resumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approve)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
			return nil
		}
		var ids []uint
		_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
		return ids
	}
	return sc.PlantIDs
}
func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) query(c *gin.Context, model any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	if raw := strings.TrimSpace(c.Query("siteId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("站点编号无效")
		}
		q = q.Where("site_id = ?", uint(n))
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Find(out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) sites(c *gin.Context)    { var x []RuralSewageSite; h.list(c, &RuralSewageSite{}, &x) }
func (h *Handler) inspects(c *gin.Context) { var x []SiteInspectLog; h.list(c, &SiteInspectLog{}, &x) }
func (h *Handler) deductions(c *gin.Context) {
	var x []VendorDeduction
	h.list(c, &VendorDeduction{}, &x)
}
func (h *Handler) resumes(c *gin.Context) { var x []SiteResumeOrder; h.list(c, &SiteResumeOrder{}, &x) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}
func (h *Handler) related(c *gin.Context, siteID, plantID uint) error {
	q, e := h.query(c, &RuralSewageSite{})
	if e != nil {
		return e
	}
	var s RuralSewageSite
	return q.First(&s, "id = ? AND plant_id = ?", siteID, plantID).Error
}
func (h *Handler) createSite(c *gin.Context) {
	var r RuralSewageSite
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if strings.TrimSpace(r.SiteCode) == "" || (r.ProcessType != "A2O微动力" && r.ProcessType != "人工湿地" && r.ProcessType != "净化槽") || !finite(r.DesignM3Day) || r.DesignM3Day < 0 || !finite(r.MonthlyFeeYuan) || r.MonthlyFeeYuan < 0 {
		fail(c, invalid("农污站基础信息无效"))
		return
	}
	r.ID = 0
	r.Status = "正常运行"
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Create(&r).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createInspect(c *gin.Context) {
	var r SiteInspectLog
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.SiteID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	now := time.Now()
	r.InspectedAt = &now
	r.InspectorUserID, r.Inspector = h.actor(c)
	if r.Inspector == "" {
		fail(c, invalid("无法识别当前巡检人"))
		return
	}
	if e := createInspect(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createDeduction(c *gin.Context) {
	var r VendorDeduction
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.SiteID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.CalculatorUserID, r.Calculator = h.actor(c)
	if r.Calculator == "" {
		fail(c, invalid("无法识别当前核算人"))
		return
	}
	if !finite(r.BaseFeeYuan) || !finite(r.DeductYuan) || !finite(r.PayableYuan) {
		fail(c, invalid("扣款金额无效"))
		return
	}
	if e := createDeduction(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) settle(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = settleDeduction(h.DB.WithContext(c.Request.Context()), id, scopePlantIDs(h.DB, c), name, uid); e != nil {
		fail(c, e)
		return
	}
	var row VendorDeduction
	q, e := h.query(c, &VendorDeduction{})
	if e == nil {
		e = q.First(&row, id).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createResume(c *gin.Context) {
	var r SiteResumeOrder
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.SiteID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	r.Approver = ""
	r.ApproverUserID = 0
	r.ApprovedAt = nil
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	if e := createResume(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approve(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	if e = approveResume(h.DB.WithContext(c.Request.Context()), id, scopePlantIDs(h.DB, c), name, uid); e != nil {
		fail(c, e)
		return
	}
	var row SiteResumeOrder
	q, e := h.query(c, &SiteResumeOrder{})
	if e == nil {
		e = q.First(&row, id).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
