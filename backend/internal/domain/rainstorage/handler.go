package rainstorage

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
	return db.AutoMigrate(&StorageTank{}, &CaptureEvent{}, &DrainOrder{}, &FlushRecord{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{db}
	g.GET("/tanks", h.listTanks)
	g.POST("/tanks", h.createTank)
	g.PUT("/tanks/:id/ready", h.ready)
	g.GET("/captures", h.listCaptures)
	g.POST("/captures", h.createCapture)
	g.GET("/drains", h.listDrains)
	g.POST("/drains", h.createDrain)
	g.PUT("/drains/:id/execute", h.executeDrain)
	g.GET("/flushes", h.listFlushes)
	g.POST("/flushes", h.createFlush)
	g.PUT("/flushes/:id/accept", h.acceptFlush)
}
func (h Handler) scope(c *gin.Context) []uint { return scopeIDs(h.DB, mw.Get(c)) }
func fail(c *gin.Context, e error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(e, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h Handler) allowed(c *gin.Context, p uint) bool {
	ids := h.scope(c)
	if p > 0 && httputil.ContainsPlant(ids, p) && h.DB.Migrator().HasTable(&model.Plant{}) {
		var plant model.Plant
		if e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}), "id", ids).First(&plant, p).Error; e == nil {
			return true
		}
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, m, out any) {
	ids := h.scope(c)
	if len(ids) == 0 {
		if c.Query("plantId") != "" {
			resp.Fail(c, 403, "无权访问该厂站数据")
		} else {
			resp.OK(c, gin.H{"list": []any{}})
		}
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
		q = q.Where("plant_id = ?", uint(n))
	}
	if e := q.Order("id DESC").Limit(500).Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listTanks(c *gin.Context)    { var x []StorageTank; h.list(c, &StorageTank{}, &x) }
func (h Handler) listCaptures(c *gin.Context) { var x []CaptureEvent; h.list(c, &CaptureEvent{}, &x) }
func (h Handler) listDrains(c *gin.Context)   { var x []DrainOrder; h.list(c, &DrainOrder{}, &x) }
func (h Handler) listFlushes(c *gin.Context)  { var x []FlushRecord; h.list(c, &FlushRecord{}, &x) }
func (h Handler) bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	fail(c, invalid("请求参数格式错误"))
	return false
}
func (h Handler) createTank(c *gin.Context) {
	var x StorageTank
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if x.CapacityM3 <= 0 || !finite(x.CapacityM3) || x.InflowCODMgL < 0 || !finite(x.InflowCODMgL) || x.InflowSSMgL < 0 || !finite(x.InflowSSMgL) || strings.TrimSpace(x.TankCode) == "" {
		fail(c, invalid("调蓄池基础信息无效"))
		return
	}
	x.ID = 0
	x.CurrentVolM3 = 0
	x.LevelPct = 0
	x.Status = "汛前就绪"
	x.LastVacatedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func id(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h Handler) ready(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x StorageTank
	ids := h.scope(c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&StorageTank{}), "plant_id", ids).First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if e = setReady(h.DB.WithContext(c.Request.Context()), n, x.PlantID); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "汛前就绪"})
}
func (h Handler) createCapture(c *gin.Context) {
	var x CaptureEvent
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if strings.TrimSpace(x.EventNo) == "" {
		fail(c, invalid("截流事件编号不能为空"))
		return
	}
	_, tankErr := h.getTank(c, x.TankID, x.PlantID)
	if tankErr != nil {
		fail(c, tankErr)
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.UserID = a.UserID
	x.Recorder = a.Name
	if strings.TrimSpace(x.Recorder) == "" {
		x.Recorder = a.Username
	}
	if x.UserID == 0 || strings.TrimSpace(x.Recorder) == "" {
		fail(c, invalid("无法识别当前记录人"))
		return
	}
	if e := capture(h.DB.WithContext(c.Request.Context()), &x, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) related(c *gin.Context, id, plant uint) bool {
	if _, e := h.getTank(c, id, plant); e != nil {
		fail(c, e)
		return false
	}
	return true
}
func (h Handler) getTank(c *gin.Context, id, plant uint) (StorageTank, error) {
	var t StorageTank
	ids := h.scope(c)
	if !httputil.ContainsPlant(ids, plant) {
		return t, requestError{403, "无权访问该厂站数据"}
	}
	e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&StorageTank{}), "plant_id", ids).Where("id = ? AND plant_id = ?", id, plant).First(&t).Error
	return t, e
}
func (h Handler) createDrain(c *gin.Context) {
	var x DrainOrder
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if strings.TrimSpace(x.OrderNo) == "" {
		fail(c, invalid("放空调度单号不能为空"))
		return
	}
	if !h.related(c, x.TankID, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.DispatcherUserID = a.UserID
	x.Dispatcher = a.Name
	if strings.TrimSpace(x.Dispatcher) == "" {
		x.Dispatcher = a.Username
	}
	if x.DispatcherUserID == 0 || strings.TrimSpace(x.Dispatcher) == "" {
		fail(c, invalid("无法识别当前调度人"))
		return
	}
	if e := createDrain(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) executeDrain(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x DrainOrder
	ids := h.scope(c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&DrainOrder{}), "plant_id", ids).First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = executeDrain(h.DB.WithContext(c.Request.Context()), n, x.PlantID, a, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "已放空"})
}
func (h Handler) createFlush(c *gin.Context) {
	var x FlushRecord
	if !h.bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if strings.TrimSpace(x.FlushNo) == "" {
		fail(c, invalid("清淤记录单号不能为空"))
		return
	}
	tank, tankErr := h.getTank(c, x.TankID, x.PlantID)
	if tankErr != nil {
		fail(c, tankErr)
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.ExecutorUserID = a.UserID
	x.Executor = a.Name
	if strings.TrimSpace(x.Executor) == "" {
		x.Executor = a.Username
	}
	if x.ExecutorUserID == 0 || strings.TrimSpace(x.Executor) == "" {
		fail(c, invalid("无法识别当前执行人"))
		return
	}
	x.ID = 0
	x.PostFlushLevelPct = tank.LevelPct
	x.Status = "待复核"
	x.Reviewer = ""
	x.ReviewerUserID = 0
	x.AcceptedAt = nil
	if x.SludgeTon < 0 || !finite(x.SludgeTon) {
		fail(c, invalid("清淤泥量无效"))
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) acceptFlush(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var x FlushRecord
	ids := h.scope(c)
	if len(ids) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&FlushRecord{}), "plant_id", ids).First(&x, n).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = acceptFlush(h.DB.WithContext(c.Request.Context()), n, x.PlantID, a, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "已验收"})
}
