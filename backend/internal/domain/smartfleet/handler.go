package smartfleet

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	"swplatform/internal/model"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

var errForbidden = invalid("无权访问该厂站数据")

func plantAllowed(ids []uint, id uint) bool { return id != 0 && httputil.ContainsPlant(ids, id) }

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) { code, msg := errorResponse(err); resp.Fail(c, code, msg) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func idParam(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) scope(c *gin.Context, model any) (*gorm.DB, error) {
	ids := mw.Get(c).PlantIDs
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !plantAllowed(ids, uint(n)) {
			return nil, errForbidden
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, model, rows any) {
	q, e := h.scope(c, model)
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.Order("id DESC").Find(rows).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) vehicles(c *gin.Context)   { var r []Vehicle; h.list(c, &Vehicle{}, &r) }
func (h *Handler) dispatches(c *gin.Context) { var r []Dispatch; h.list(c, &Dispatch{}, &r) }
func (h *Handler) fuels(c *gin.Context)      { var r []FuelLog; h.list(c, &FuelLog{}, &r) }
func (h *Handler) maints(c *gin.Context)     { var r []MaintRecord; h.list(c, &MaintRecord{}, &r) }
func (h *Handler) createVehicle(c *gin.Context) {
	var v Vehicle
	if !bind(c, &v) {
		return
	}
	if !plantAllowed(mw.Get(c).PlantIDs, v.PlantID) {
		fail(c, errForbidden)
		return
	}
	if e := normalizeVehicle(&v); e != nil {
		fail(c, e)
		return
	}
	v.Base = model.Base{}
	v.FaultLocked = false
	v.Status = "待命"
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createDispatch(c *gin.Context) {
	var d Dispatch
	if !bind(c, &d) {
		return
	}
	if !plantAllowed(mw.Get(c).PlantIDs, d.PlantID) {
		fail(c, errForbidden)
		return
	}
	if e := dispatchVehicle(h.DB.WithContext(c.Request.Context()), &d, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, d)
}
func (h *Handler) returnDispatch(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		EndKm float64 `json:"endKm"`
	}
	if !bind(c, &in) {
		return
	}
	if e = returnDispatch(h.DB.WithContext(c.Request.Context()), id, mw.Get(c).PlantIDs, in.EndKm, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已归队"})
}
func (h *Handler) createFuelLog(c *gin.Context) {
	var in FuelLog
	if !bind(c, &in) {
		return
	}
	if !plantAllowed(mw.Get(c).PlantIDs, in.PlantID) {
		fail(c, errForbidden)
		return
	}
	if e := createFuel(h.DB.WithContext(c.Request.Context()), &in); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) settleFuelLog(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Reviewer  string `json:"reviewer"`
		AuditNote string `json:"auditNote"`
	}
	if !bind(c, &in) {
		return
	}
	row, e := settleFuel(h.DB.WithContext(c.Request.Context()), id, mw.Get(c).PlantIDs, in.Reviewer, in.AuditNote, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createMaintRecord(c *gin.Context) {
	var in MaintRecord
	if !bind(c, &in) {
		return
	}
	if !plantAllowed(mw.Get(c).PlantIDs, in.PlantID) {
		fail(c, errForbidden)
		return
	}
	if e := createMaint(h.DB.WithContext(c.Request.Context()), &in); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) closeMaintRecord(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Inspector string `json:"inspector"`
	}
	if !bind(c, &in) {
		return
	}
	if e = closeMaint(h.DB.WithContext(c.Request.Context()), id, mw.Get(c).PlantIDs, in.Inspector, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "closed": true})
}

// Register 只初始化结构并挂载读写接口，不在路由注册时写入业务数据。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	h := &Handler{DB: db}
	schemaErr := EnsureSchema(db)
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, 500, "车队领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/vehicles", h.vehicles)
	g.POST("/vehicles", h.createVehicle)
	g.GET("/dispatches", h.dispatches)
	g.POST("/dispatches", h.createDispatch)
	g.PUT("/dispatches/:id/return", h.returnDispatch)
	g.GET("/fuel-logs", h.fuels)
	g.POST("/fuel-logs", h.createFuelLog)
	g.PUT("/fuel-logs/:id/settle", h.settleFuelLog)
	g.GET("/maint-records", h.maints)
	g.POST("/maint-records", h.createMaintRecord)
	g.PUT("/maint-records/:id/close", h.closeMaintRecord)
}
