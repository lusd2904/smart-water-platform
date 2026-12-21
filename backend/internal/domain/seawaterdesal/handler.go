package seawaterdesal

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&SwroTrain{}, &RoLog{}, &CipOrder{}, &BrineDischarge{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/trains", h.listTrains)
	g.GET("/ro-logs", h.listLogs)
	g.GET("/cip-orders", h.listCIP)
	g.GET("/brine-discharges", h.listBrine)
	g.POST("/ro-logs", h.createLog)
	g.PUT("/cip-orders/:id/verify", h.verify)
	g.POST("/brine-discharges", h.createBrine)
}
func (h Handler) scope(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return sc.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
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
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) plant(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scope(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, model any, out any) {
	ids := h.scope(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(id)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", id)
	}
	if err := q.Order("id DESC").Limit(300).Find(out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listTrains(c *gin.Context) { rows := []SwroTrain{}; h.list(c, &SwroTrain{}, &rows) }
func (h Handler) listLogs(c *gin.Context)   { rows := []RoLog{}; h.list(c, &RoLog{}, &rows) }
func (h Handler) listCIP(c *gin.Context)    { rows := []CipOrder{}; h.list(c, &CipOrder{}, &rows) }
func (h Handler) listBrine(c *gin.Context) {
	rows := []BrineDischarge{}
	h.list(c, &BrineDischarge{}, &rows)
}
func (h Handler) createLog(c *gin.Context) {
	var r RoLog
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.TrainID == 0 {
		fail(c, invalid("膜列编号无效"))
		return
	}
	actor := httputil.ResolveActor(h.DB, mw.Get(c))
	who := actor.Name
	if strings.TrimSpace(who) == "" {
		who = actor.Username
	}
	if strings.TrimSpace(who) == "" && actor.UserID > 0 {
		who = strconv.Itoa(int(actor.UserID))
	}
	if err := recordROLog(h.DB.WithContext(c.Request.Context()), &r, who); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) verify(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("工单编号无效"))
		return
	}
	var in struct {
		Verifier      string  `json:"verifier"`
		PostDeltaPBar float64 `json:"postDeltaPBar"`
	}
	if !bind(c, &in) {
		return
	}
	var order CipOrder
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&CipOrder{}), "plant_id", h.scope(c))
	if err = q.First(&order, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	if !h.plant(c, order.PlantID) {
		return
	}
	if err = verifyCIP(h.DB.WithContext(c.Request.Context()), uint(id), in.Verifier, in.PostDeltaPBar); err != nil {
		fail(c, err)
		return
	}
	var out CipOrder
	if err = h.DB.First(&out, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h Handler) createBrine(c *gin.Context) {
	var r BrineDischarge
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.TrainID == 0 {
		fail(c, invalid("膜列编号无效"))
		return
	}
	var train SwroTrain
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SwroTrain{}), "plant_id", h.scope(c)).Where("plant_id = ?", r.PlantID).First(&train, r.TrainID).Error; err != nil {
		fail(c, err)
		return
	}
	if err := prepareBrine(&r); err != nil {
		fail(c, err)
		return
	}
	r.ID = 0
	if err := h.DB.WithContext(c.Request.Context()).Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
