package dataops

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	model "swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/pipelines", h.pipelines)
	g.POST("/pipelines", h.createPipeline)
	g.GET("/runs", h.runs)
	g.POST("/runs", h.createRun)
	g.GET("/incidents", h.incidents)
	g.PUT("/incidents/:id/close", h.closeIncident)
	g.GET("/releases", h.releases)
	g.POST("/releases", h.createRelease)
	g.PUT("/releases/:id/approve", h.approveRelease)
}
func scopePlantIDs(db *gorm.DB, role string, ids []uint) []uint {
	if strings.EqualFold(strings.TrimSpace(role), "admin") && ids == nil {
		if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
			return []uint{}
		}
		var all []uint
		_ = db.Model(&model.Plant{}).Pluck("id", &all).Error
		return all
	}
	return ids
}
func (h *Handler) ids(c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return nil
	}
	return scopePlantIDs(h.DB.WithContext(c.Request.Context()), s.Role, s.PlantIDs)
}
func (h *Handler) list(c *gin.Context, m any, out any) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", h.ids(c))
	if p := c.Query("plantId"); p != "" {
		n, e := strconv.ParseUint(p, 10, 32)
		if e != nil || n == 0 || !httputil.ContainsPlant(h.ids(c), uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", n)
	}
	if e := q.Order("id DESC").Find(out).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) pipelines(c *gin.Context) {
	var v []DataPipelineSla
	h.list(c, &DataPipelineSla{}, &v)
}
func (h *Handler) runs(c *gin.Context) { var v []QualityCheckRun; h.list(c, &QualityCheckRun{}, &v) }
func (h *Handler) incidents(c *gin.Context) {
	var v []QualityIncident
	h.list(c, &QualityIncident{}, &v)
}
func (h *Handler) releases(c *gin.Context) {
	var v []PipelineRelease
	h.list(c, &PipelineRelease{}, &v)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func idParam(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func fail(c *gin.Context, e error) {
	var r requestError
	switch {
	case errors.As(e, &r):
		resp.Fail(c, r.status, r.message)
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在或无权访问")
	default:
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func (h *Handler) allowed(c *gin.Context, plant uint) bool {
	if plant == 0 || !httputil.ContainsPlant(h.ids(c), plant) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
		return false
	}
	return true
}
func (h *Handler) createPipeline(c *gin.Context) {
	var v DataPipelineSla
	if !bind(c, &v) || !h.allowed(c, v.PlantID) {
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return createPipeline(tx, &v) })
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createRun(c *gin.Context) {
	var v QualityCheckRun
	if !bind(c, &v) || !h.allowed(c, v.PlantID) {
		return
	}
	now := time.Now()
	v.ExecutedAt = &now
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return createRun(tx, &v) })
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) closeIncident(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		RectifyAction string `json:"rectifyAction"`
	}
	if !bind(c, &in) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	ids := h.ids(c)
	writeMu.Lock()
	defer writeMu.Unlock()
	e = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		return closeIncident(tx, id, ids, in.RectifyAction, actor.Name, actor.UserID, 0, "")
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已闭环"})
}
func (h *Handler) createRelease(c *gin.Context) {
	var v PipelineRelease
	if !bind(c, &v) || !h.allowed(c, v.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" {
		resp.Fail(c, 403, "无法识别申请人身份")
		return
	}
	v.Applicant = actor.Name
	v.ApplicantUserID = actor.UserID
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return createRelease(tx, &v) })
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) approveRelease(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	ids := h.ids(c)
	writeMu.Lock()
	defer writeMu.Unlock()
	e = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return approveRelease(tx, id, ids, actor) })
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已解封"})
}
