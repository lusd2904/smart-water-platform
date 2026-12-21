package iotfirmware

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/packages", h.packages)
	g.POST("/packages", h.createPackage)
	g.PUT("/packages/:id/review", h.reviewPackage)
	g.GET("/rollouts", h.rollouts)
	g.POST("/rollouts", h.createRollout)
	g.PUT("/rollouts/:id/expand", h.expand)
	g.GET("/jobs", h.jobs)
	g.POST("/jobs", h.job)
	g.GET("/rollbacks", h.rollbacks)
	g.POST("/rollbacks", h.createRollback)
	g.PUT("/rollbacks/:id/approve", h.approveRollback)
}

func scope(c *gin.Context) *mw.Scope {
	v, ok := c.Get("sw.scope")
	if !ok || v == nil {
		return nil
	}
	sc, _ := v.(*mw.Scope)
	return sc
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := scope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil || len(ids) == 0 {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}
func fail(c *gin.Context, e error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(e, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if s := strings.TrimSpace(c.Query("plantId")); s != "" {
		n, e := strconv.ParseUint(s, 10, 32)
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
func (h *Handler) packages(c *gin.Context) {
	var x []FirmwarePackage
	h.list(c, &FirmwarePackage{}, &x)
}
func (h *Handler) rollouts(c *gin.Context) { var x []OtaRollout; h.list(c, &OtaRollout{}, &x) }
func (h *Handler) jobs(c *gin.Context)     { var x []DeviceOtaJob; h.list(c, &DeviceOtaJob{}, &x) }
func (h *Handler) rollbacks(c *gin.Context) {
	var x []FirmwareRollback
	h.list(c, &FirmwareRollback{}, &x)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), scope(c))
	n := a.Name
	if n == "" {
		n = a.Username
	}
	return a.UserID, strings.TrimSpace(n)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createPackage(c *gin.Context) {
	var r FirmwarePackage
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.UploaderUserID, r.Uploader = h.actor(c)
	if r.Uploader == "" {
		fail(c, invalid("无法识别当前上传人"))
		return
	}
	if e := CreatePackage(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewPackage(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审核人"))
		return
	}
	ctx := c.Request.Context()
	if e = ReviewPackage(h.DB.WithContext(ctx), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	var r FirmwarePackage
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&FirmwarePackage{}), "plant_id", ids).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createRollout(c *gin.Context) {
	var r OtaRollout
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.CreatorUserID, r.Creator = h.actor(c)
	if r.Creator == "" {
		fail(c, invalid("无法识别当前创建人"))
		return
	}
	if e := CreateRollout(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) expand(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	ctx := c.Request.Context()
	if e == nil {
		e = ExpandRollout(h.DB.WithContext(ctx), id, ids)
	}
	if e != nil {
		fail(c, e)
		return
	}
	var r OtaRollout
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&OtaRollout{}), "plant_id", ids).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) job(c *gin.Context) {
	var r DeviceOtaJob
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	now := time.Now()
	r.ReportedAt = &now
	if e := RecordJob(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createRollback(c *gin.Context) {
	var r FirmwareRollback
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	if e := CreateRollback(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approveRollback(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	ctx := c.Request.Context()
	if e == nil {
		uid, name := h.actor(c)
		if name == "" {
			e = invalid("无法识别当前审批人")
		} else {
			e = ApproveRollback(h.DB.WithContext(ctx), id, ids, name, uid)
		}
	}
	if e != nil {
		fail(c, e)
		return
	}
	var r FirmwareRollback
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&FirmwareRollback{}), "plant_id", ids).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
