package smartvalve

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/assets", h.listAssets)
	g.GET("/hammer-events", h.listHammerEvents)
	g.POST("/hammer-events", h.createHammer)
	g.GET("/hydrant-checks", h.listHydrantChecks)
	g.POST("/hydrant-checks", h.createHydrant)
	g.GET("/work-orders", h.listWorkOrders)
	g.PUT("/work-orders/:id/close", h.closeWorkOrder)
}

func fail(c *gin.Context, code int, msg string) { resp.Fail(c, code, msg) }

func (h Handler) plantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil && h.DB != nil && h.DB.Migrator().HasTable("plants") {
		var ids []uint
		if err := h.DB.Model(&model.Plant{}).Select("id").Order("id").Find(&ids).Error; err != nil {
			return nil
		}
		return ids
	}
	if len(sc.PlantIDs) == 0 {
		return nil
	}
	return sc.PlantIDs
}

func (h Handler) validPlant(c *gin.Context, id uint) bool {
	return id != 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}

func (h Handler) scoped(c *gin.Context, modelValue any) (*gorm.DB, bool) {
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(modelValue), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || !httputil.ContainsPlant(ids, uint(id)) {
			fail(c, http.StatusForbidden, "无权访问该厂站数据")
			return nil, false
		}
		q = q.Where("plant_id = ?", uint(id))
	}
	return q, true
}

func (h Handler) list(c *gin.Context, modelValue any, out any) {
	q, ok := h.scoped(c, modelValue)
	if !ok {
		return
	}
	if err := q.Order("id DESC").Limit(500).Find(out).Error; err != nil {
		fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h Handler) listAssets(c *gin.Context) { rows := []ValveAsset{}; h.list(c, &ValveAsset{}, &rows) }
func (h Handler) listHammerEvents(c *gin.Context) {
	rows := []HammerEvent{}
	h.list(c, &HammerEvent{}, &rows)
}
func (h Handler) listHydrantChecks(c *gin.Context) {
	rows := []HydrantCheck{}
	h.list(c, &HydrantCheck{}, &rows)
}
func (h Handler) listWorkOrders(c *gin.Context) {
	rows := []ValveWorkOrder{}
	h.list(c, &ValveWorkOrder{}, &rows)
}

func (h Handler) createHammer(c *gin.Context) {
	var event HammerEvent
	if c.ShouldBindJSON(&event) != nil {
		fail(c, http.StatusBadRequest, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, event.PlantID) {
		fail(c, http.StatusForbidden, "无权写入该厂站数据")
		return
	}
	if err := createHammerEvent(h.DB, &event); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.OK(c, event)
}

func (h Handler) createHydrant(c *gin.Context) {
	var check HydrantCheck
	if c.ShouldBindJSON(&check) != nil {
		fail(c, http.StatusBadRequest, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, check.PlantID) {
		fail(c, http.StatusForbidden, "无权写入该厂站数据")
		return
	}
	if err := createHydrantCheck(h.DB, &check); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.OK(c, check)
}

func (h Handler) closeWorkOrder(c *gin.Context) {
	raw, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || raw == 0 {
		fail(c, http.StatusBadRequest, "工单编号不正确")
		return
	}
	var order ValveWorkOrder
	if err := h.DB.First(&order, uint(raw)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, "工单不存在")
		} else {
			fail(c, http.StatusInternalServerError, "查询工单失败")
		}
		return
	}
	if !h.validPlant(c, order.PlantID) {
		fail(c, http.StatusForbidden, "无权写入该厂站数据")
		return
	}
	var in struct {
		CheckNote string `json:"checkNote"`
		Verifier  string `json:"verifier"`
	}
	if c.ShouldBindJSON(&in) != nil {
		fail(c, http.StatusBadRequest, "提交数据格式不正确")
		return
	}
	if err := closeWorkOrder(h.DB, uint(raw), in.CheckNote, in.Verifier); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	var saved ValveWorkOrder
	if err := h.DB.First(&saved, uint(raw)).Error; err != nil {
		fail(c, http.StatusInternalServerError, "查询闭环工单失败")
		return
	}
	resp.OK(c, saved)
}
