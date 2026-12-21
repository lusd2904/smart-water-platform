package shiftdispatch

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

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ShiftHandover{}, &EventBulletin{}, &DispatchDirective{}, &DutyEscalation{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/handovers", h.handovers)
	g.POST("/handovers", h.createHandover)
	g.PUT("/handovers/:id/receive", h.receiveHandover)
	g.GET("/bulletins", h.bulletins)
	g.POST("/bulletins", h.createBulletin)
	g.GET("/directives", h.directives)
	g.POST("/directives", h.createDirective)
	g.PUT("/directives/:id/accept", h.acceptDirective)
	g.PUT("/directives/:id/finish", h.finishDirective)
	g.GET("/escalations", h.escalations)
	g.POST("/escalations", h.createEscalation)
	g.PUT("/escalations/:id/close", h.closeEscalation)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	value, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, _ := value.(*mw.Scope)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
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
	q := plantQuery(h.DB.WithContext(c.Request.Context()), m, ids)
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
func (h *Handler) handovers(c *gin.Context) { var x []ShiftHandover; h.list(c, &ShiftHandover{}, &x) }
func (h *Handler) bulletins(c *gin.Context) { var x []EventBulletin; h.list(c, &EventBulletin{}, &x) }
func (h *Handler) directives(c *gin.Context) {
	var x []DispatchDirective
	h.list(c, &DispatchDirective{}, &x)
}
func (h *Handler) escalations(c *gin.Context) {
	var x []DutyEscalation
	h.list(c, &DutyEscalation{}, &x)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	value, _ := c.Get("sw.scope")
	sc, _ := value.(*mw.Scope)
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createHandover(c *gin.Context) {
	var x ShiftHandover
	if !bind(c, &x) {
		return
	}
	if !h.authorized(c, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.ID = 0
	x.HandoverUserID, x.HandoverBy = h.actor(c)
	x.Receiver = ""
	x.ReceiverUserID = 0
	x.ReceivedAt = nil
	if e := createHandover(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) receiveHandover(c *gin.Context) {
	ids := scopePlantIDs(h.DB, c)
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
	ctx := c.Request.Context()
	e = receiveHandover(h.DB.WithContext(ctx), id, ids, name, uid)
	if e != nil {
		fail(c, e)
		return
	}
	var x ShiftHandover
	if e = plantQuery(h.DB.WithContext(ctx), &ShiftHandover{}, ids).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createBulletin(c *gin.Context) {
	var x EventBulletin
	if !bind(c, &x) {
		return
	}
	if !h.authorized(c, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.ID = 0
	x.ReportedAt = nil
	x.Overdue = false
	x.ReporterUserID, x.Reporter = h.actor(c)
	if x.Reporter == "" {
		fail(c, invalid("无法识别当前上报人"))
		return
	}
	now := time.Now()
	x.ReportedAt = &now
	if e := createBulletin(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createDirective(c *gin.Context) {
	var x DispatchDirective
	if !bind(c, &x) {
		return
	}
	if !h.authorized(c, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.ID = 0
	x.IssuerUserID, x.Issuer = h.actor(c)
	x.Acceptor = ""
	x.AcceptorUserID = 0
	x.Executor = ""
	x.ExecutorUserID = 0
	x.AcceptedAt = nil
	x.FinishedAt = nil
	if e := createDirective(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) acceptDirective(c *gin.Context) { h.directiveAction(c, false) }
func (h *Handler) finishDirective(c *gin.Context) { h.directiveAction(c, true) }
func (h *Handler) directiveAction(c *gin.Context, finish bool) {
	ids := scopePlantIDs(h.DB, c)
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
	ctx := c.Request.Context()
	if finish {
		e = finishDirective(h.DB.WithContext(ctx), id, ids, name, uid)
	} else {
		e = acceptDirective(h.DB.WithContext(ctx), id, ids, name, uid)
	}
	if e != nil {
		fail(c, e)
		return
	}
	var x DispatchDirective
	if e = plantQuery(h.DB.WithContext(ctx), &DispatchDirective{}, ids).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createEscalation(c *gin.Context) {
	var x DutyEscalation
	if !bind(c, &x) {
		return
	}
	if !h.authorized(c, x.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x.ID = 0
	x.CreatorUserID, x.Creator = h.actor(c)
	x.Closer = ""
	x.CloserUserID = 0
	x.ClosedAt = nil
	x.Conclusion = ""
	if e := createEscalation(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h *Handler) closeEscalation(c *gin.Context) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var body struct {
		Conclusion string `json:"conclusion"`
	}
	if !bind(c, &body) {
		return
	}
	uid, name := h.actor(c)
	ctx := c.Request.Context()
	e = closeEscalation(h.DB.WithContext(ctx), id, ids, name, body.Conclusion, uid)
	if e != nil {
		fail(c, e)
		return
	}
	var x DutyEscalation
	if e = plantQuery(h.DB.WithContext(ctx), &DutyEscalation{}, ids).First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
