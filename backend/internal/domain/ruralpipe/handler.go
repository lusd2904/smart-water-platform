package ruralpipe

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
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func requestScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	v, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, _ := v.(*mw.Scope)
	return sc
}

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&RuralPipeSegment{}, &FreezeCheck{}, &BurstRepair{}, &DroughtPlan{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/segments", h.segments)
	g.POST("/segments", h.createSegment)
	g.GET("/checks", h.checks)
	g.POST("/checks", h.createCheck)
	g.PUT("/checks/:id/review", h.reviewCheck)
	g.GET("/repairs", h.repairs)
	g.POST("/repairs", h.createRepair)
	g.PUT("/repairs/:id/restore", h.restoreRepair)
	g.GET("/drought-plans", h.plans)
	g.POST("/drought-plans", h.createPlan)
	g.PUT("/drought-plans/:id/approve", h.approvePlan)
	g.PUT("/drought-plans/:id/close", h.closePlan)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	sc := requestScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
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
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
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
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), requestScope(c))
	n := a.Name
	if strings.TrimSpace(n) == "" {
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
func (h *Handler) related(c *gin.Context, id, plant uint) error {
	q, e := h.query(c, &RuralPipeSegment{})
	if e != nil {
		return e
	}
	var row RuralPipeSegment
	return q.First(&row, "id = ? AND plant_id = ?", id, plant).Error
}
func (h *Handler) segments(c *gin.Context) {
	var x []RuralPipeSegment
	h.list(c, &RuralPipeSegment{}, &x)
}
func (h *Handler) checks(c *gin.Context)  { var x []FreezeCheck; h.list(c, &FreezeCheck{}, &x) }
func (h *Handler) repairs(c *gin.Context) { var x []BurstRepair; h.list(c, &BurstRepair{}, &x) }
func (h *Handler) plans(c *gin.Context)   { var x []DroughtPlan; h.list(c, &DroughtPlan{}, &x) }
func (h *Handler) createSegment(c *gin.Context) {
	var r RuralPipeSegment
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	if e := createSegment(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createCheck(c *gin.Context) {
	var r FreezeCheck
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.SegmentID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	now := time.Now()
	r.CheckedAt = &now
	r.ReviewedAt = nil
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.RectifyMeasure = ""
	r.InspectorUserID, r.Inspector = h.actor(c)
	if r.Inspector == "" {
		fail(c, invalid("无法识别当前排查人"))
		return
	}
	if e := createFreezeCheck(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewCheck(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	var b struct {
		RectifyMeasure string `json:"rectifyMeasure"`
	}
	if !bind(c, &b) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = reviewFreeze(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, b.RectifyMeasure); e != nil {
		fail(c, e)
		return
	}
	var row FreezeCheck
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&FreezeCheck{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createRepair(c *gin.Context) {
	var r BurstRepair
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.SegmentID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	now := time.Now()
	r.StartedAt = &now
	r.RestoredAt = nil
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.PressureTestMpa = 0
	r.PressurePassed = false
	r.OperatorUserID, r.Operator = h.actor(c)
	if r.Operator == "" {
		fail(c, invalid("无法识别当前抢修人"))
		return
	}
	if e := createBurstRepair(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) restoreRepair(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	var b struct {
		PressureTestMpa float64 `json:"pressureTestMpa"`
	}
	if !bind(c, &b) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = restoreBurstRepair(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, b.PressureTestMpa); e != nil {
		fail(c, e)
		return
	}
	var row BurstRepair
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BurstRepair{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createPlan(c *gin.Context) {
	var r DroughtPlan
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	r.Approver = ""
	r.ApproverUserID = 0
	r.Closer = ""
	r.CloserUserID = 0
	r.ApprovedAt = nil
	r.ClosedAt = nil
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	if e := createDroughtPlan(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approvePlan(c *gin.Context) { h.updatePlan(c, true) }
func (h *Handler) closePlan(c *gin.Context)   { h.updatePlan(c, false) }
func (h *Handler) updatePlan(c *gin.Context, approve bool) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	var b struct {
		ActualM3 float64 `json:"actualM3"`
	}
	if !approve && !bind(c, &b) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前办理人"))
		return
	}
	if approve {
		e = approveDrought(h.DB.WithContext(c.Request.Context()), id, ids, name, uid)
	} else {
		e = closeDrought(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, b.ActualM3)
	}
	if e != nil {
		fail(c, e)
		return
	}
	var row DroughtPlan
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&DroughtPlan{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
