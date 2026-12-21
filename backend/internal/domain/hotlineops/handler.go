package hotlineops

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
	return db.AutoMigrate(&HotlineTicket{}, &TicketDispatch{}, &CitizenCallback{}, &SlaEval{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/tickets", h.tickets)
	g.POST("/tickets", h.createTicket)
	g.GET("/dispatches", h.dispatches)
	g.POST("/dispatches", h.createDispatch)
	g.PUT("/dispatches/:id/finish", h.finishDispatch)
	g.GET("/callbacks", h.callbacks)
	g.POST("/callbacks", h.createCallback)
	g.PUT("/callbacks/:id/review", h.reviewCallback)
	g.GET("/sla-evals", h.evals)
	g.POST("/sla-evals", h.createEval)
	g.PUT("/sla-evals/:id/finalize", h.finalizeEval)
}
func scope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	v, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	s, _ := v.(*mw.Scope)
	return s
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	s := scope(c)
	if s == nil || db == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(s.Role), "admin") && s.PlantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return s.PlantIDs
}
func (h *Handler) plantIDs(c *gin.Context) []uint { return scopePlantIDs(h.DB, c) }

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
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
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
func (h *Handler) tickets(c *gin.Context) { var v []HotlineTicket; h.list(c, &HotlineTicket{}, &v) }
func (h *Handler) dispatches(c *gin.Context) {
	var v []TicketDispatch
	h.list(c, &TicketDispatch{}, &v)
}
func (h *Handler) callbacks(c *gin.Context) {
	var v []CitizenCallback
	h.list(c, &CitizenCallback{}, &v)
}
func (h *Handler) evals(c *gin.Context) { var v []SlaEval; h.list(c, &SlaEval{}, &v) }
func (h *Handler) authorized(c *gin.Context, p uint) bool {
	return p > 0 && httputil.ContainsPlant(h.plantIDs(c), p)
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), scope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createTicket(c *gin.Context) {
	var r HotlineTicket
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.CreatedAt = time.Time{}
	r.UpdatedAt = time.Time{}
	r.DueAt = nil
	r.ResolvedAt = nil
	r.ReceiverUserID, r.Receiver = h.actor(c)
	if r.Receiver == "" {
		fail(c, invalid("无法识别当前受理人"))
		return
	}
	if e := createTicket(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createDispatch(c *gin.Context) {
	var r TicketDispatch
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.CreatedAt = time.Time{}
	r.UpdatedAt = time.Time{}
	r.DispatcherUserID, r.Dispatcher = h.actor(c)
	r.DispatchedAt = nil
	r.Resolver = ""
	r.ResolverUserID = 0
	r.FinishedAt = nil
	r.ResultNote = ""
	r.Escalated = false
	if r.Dispatcher == "" {
		fail(c, invalid("无法识别当前派单人"))
		return
	}
	if e := createDispatch(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) finishDispatch(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前结单人"))
		return
	}
	var in struct{ ResultNote string }
	if !bind(c, &in) {
		return
	}
	if e = finishDispatch(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ResultNote); e != nil {
		fail(c, e)
		return
	}
	var row TicketDispatch
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TicketDispatch{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createCallback(c *gin.Context) {
	var r CitizenCallback
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.CreatedAt = time.Time{}
	r.UpdatedAt = time.Time{}
	r.CallerUserID, r.Caller = h.actor(c)
	r.CalledAt = nil
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.ArchivedAt = nil
	if r.Caller == "" {
		fail(c, invalid("无法识别当前回访人"))
		return
	}
	if e := createCallback(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewCallback(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = reviewCallback(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	var row CitizenCallback
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&CitizenCallback{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createEval(c *gin.Context) {
	var r SlaEval
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.CreatedAt = time.Time{}
	r.UpdatedAt = time.Time{}
	r.CalculatorUserID, r.Calculator = h.actor(c)
	if r.Calculator == "" {
		fail(c, invalid("无法识别当前核算人"))
		return
	}
	if e := createSlaEval(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	var out SlaEval
	if e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SlaEval{}), "plant_id", []uint{r.PlantID}).First(&out, r.ID).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, out)
}
func (h *Handler) finalizeEval(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = finalizeSlaEval(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	var row SlaEval
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SlaEval{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
