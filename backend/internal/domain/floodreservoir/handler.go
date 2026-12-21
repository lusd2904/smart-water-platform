package floodreservoir

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&ReservoirAsset{}, &PreReleaseCalc{}, &DispatchOrder{}, &DownstreamAck{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/reservoirs", h.reservoirs)
	g.GET("/pre-releases", h.preReleases)
	g.POST("/pre-releases", h.createPreRelease)
	g.GET("/dispatch-orders", h.orders)
	g.POST("/dispatch-orders", h.createOrder)
	g.PUT("/dispatch-orders/:id/issue", h.issueOrder)
	g.GET("/downstream-acks", h.acks)
	g.POST("/downstream-acks", h.createAck)
	g.PUT("/downstream-acks/:id/ack", h.acknowledge)
}
func (h Handler) scope(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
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
func (h Handler) bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) allowed(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scope(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, m, out any) {
	ids := h.scope(c)
	if len(ids) == 0 {
		if strings.TrimSpace(c.Query("plantId")) != "" {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		resp.OK(c, gin.H{"list": []any{}})
		return
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", n)
	}
	if e := q.Order("id DESC").Limit(500).Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) reservoirs(c *gin.Context) { var x []ReservoirAsset; h.list(c, &ReservoirAsset{}, &x) }
func (h Handler) preReleases(c *gin.Context) {
	var x []PreReleaseCalc
	h.list(c, &PreReleaseCalc{}, &x)
}
func (h Handler) orders(c *gin.Context) { var x []DispatchOrder; h.list(c, &DispatchOrder{}, &x) }
func (h Handler) acks(c *gin.Context)   { var x []DownstreamAck; h.list(c, &DownstreamAck{}, &x) }
func (h Handler) createPreRelease(c *gin.Context) {
	var x PreReleaseCalc
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if e := calculate(h.DB.WithContext(c.Request.Context()), &x, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) createOrder(c *gin.Context) {
	var x DispatchOrder
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.DrafterUserID = actor.UserID
	if actor.UserID > 0 {
		if n := actorDisplay(actor); n != "" {
			x.Drafter = n
		}
	}
	if !finite(x.TargetOutflowM3S) || x.TargetOutflowM3S <= 0 || strings.TrimSpace(x.Drafter) == "" {
		fail(c, invalid("泄洪流量须为有限正数且起草人不能为空"))
		return
	}
	var a ReservoirAsset
	if e := h.DB.WithContext(c.Request.Context()).Where("plant_id = ?", x.PlantID).First(&a, x.ReservoirID).Error; e != nil {
		fail(c, e)
		return
	}
	x.ID = 0
	x.Reviewer = ""
	x.ReviewerUserID = 0
	x.Status = "待双签"
	x.IssuedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) issueOrder(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		fail(c, invalid("调度令编号无效"))
		return
	}
	var in struct {
		Reviewer string `json:"reviewer"`
	}
	if !h.bind(c, &in) {
		return
	}
	var x DispatchOrder
	if e = h.DB.WithContext(c.Request.Context()).First(&x, uint(n)).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = issueWithActor(h.DB.WithContext(c.Request.Context()), uint(n), in.Reviewer, actor, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": uint(n), "status": "已签发"})
}
func (h Handler) createAck(c *gin.Context) {
	var x DownstreamAck
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	issueMu.Lock()
	defer issueMu.Unlock()
	err := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var o DispatchOrder
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", x.PlantID).First(&o, x.OrderID).Error; e != nil {
			return e
		}
		x.ID = 0
		x.Status = "待叫应"
		x.AckNote = ""
		x.AckedAt = nil
		return tx.Create(&x).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, x)
}
func (h Handler) acknowledge(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		fail(c, invalid("叫应记录编号无效"))
		return
	}
	var in struct {
		AckNote string `json:"ackNote"`
	}
	if !h.bind(c, &in) {
		return
	}
	var x DownstreamAck
	if e = h.DB.WithContext(c.Request.Context()).First(&x, uint(n)).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if e = acknowledge(h.DB.WithContext(c.Request.Context()), uint(n), in.AckNote, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": uint(n), "status": "已叫应"})
}
