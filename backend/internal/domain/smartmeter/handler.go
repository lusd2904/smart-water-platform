package smartmeter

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
	"swplatform/pkg/resp"
)

var errForbidden = errors.New("无权访问该厂站数据")

type Handler struct {
	DB *gorm.DB
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errForbidden):
		resp.Fail(c, http.StatusForbidden, errForbidden.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		resp.Fail(c, http.StatusNotFound, "未找到记录")
	case errors.Is(err, ErrDenied):
		resp.Fail(c, http.StatusBadRequest, "业务门禁未通过")
	default:
		resp.Fail(c, http.StatusInternalServerError, "处理请求失败")
	}
}

func (h Handler) ids(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return nil
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var all []uint
	if h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &all).Error != nil {
		return nil
	}
	return all
}

func (h Handler) scoped(c *gin.Context, model any) (*gorm.DB, error) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, ErrDenied
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, errForbidden
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func (h Handler) list(c *gin.Context, model, rows any) {
	q, err := h.scoped(c, model)
	if err == nil {
		err = q.Order("id DESC").Find(rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h Handler) devices(c *gin.Context) {
	var rows []MeterDevice
	h.list(c, &MeterDevice{}, &rows)
}

func (h Handler) alerts(c *gin.Context) {
	var rows []MeterAlert
	h.list(c, &MeterAlert{}, &rows)
}

func (h Handler) orders(c *gin.Context) {
	var rows []ReplaceOrder
	h.list(c, &ReplaceOrder{}, &rows)
}

func (h Handler) stats(c *gin.Context) {
	var rows []CommStat
	h.list(c, &CommStat{}, &rows)
}

func (h Handler) createDevice(c *gin.Context) {
	var row MeterDevice
	if c.ShouldBindJSON(&row) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(h.ids(c), row.PlantID) {
		fail(c, errForbidden)
		return
	}
	if strings.TrimSpace(row.MeterCode) == "" || (row.Protocol != "NB-IoT" && row.Protocol != "LoRa" && row.Protocol != "4G") || row.DnMM <= 0 {
		fail(c, ErrDenied)
		return
	}
	row.Status = "在运"
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) createAlert(c *gin.Context) {
	var row MeterAlert
	if c.ShouldBindJSON(&row) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(h.ids(c), row.PlantID) {
		fail(c, errForbidden)
		return
	}
	if err := CreateAlert(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) closeAlert(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, ErrDenied)
		return
	}
	var row MeterAlert
	q, err := h.scoped(c, &MeterAlert{})
	if err == nil {
		err = q.Where("id = ?", uint(id)).First(&row).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	if err = CloseAlert(h.DB.WithContext(c.Request.Context()), uint(id), h.ids(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已闭环"})
}

func (h Handler) createOrder(c *gin.Context) {
	var row ReplaceOrder
	if c.ShouldBindJSON(&row) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(h.ids(c), row.PlantID) {
		fail(c, errForbidden)
		return
	}
	if err := CreateReplaceOrder(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) completeOrder(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, ErrDenied)
		return
	}
	if err = CompleteReplaceOrder(h.DB.WithContext(c.Request.Context()), uint(id), h.ids(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已完成", "completedAt": time.Now()})
}

func (h Handler) createStat(c *gin.Context) {
	var row CommStat
	if c.ShouldBindJSON(&row) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(h.ids(c), row.PlantID) {
		fail(c, errForbidden)
		return
	}
	if err := NormalizeCommStat(&row); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	initErr := EnsureSchema(db)
	h := Handler{DB: db}
	g.Use(func(c *gin.Context) {
		if initErr != nil {
			resp.Fail(c, http.StatusInternalServerError, "远传水表领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/devices", h.devices)
	g.POST("/devices", h.createDevice)
	g.GET("/alerts", h.alerts)
	g.POST("/alerts", h.createAlert)
	g.PUT("/alerts/:id/close", h.closeAlert)
	g.GET("/replace-orders", h.orders)
	g.POST("/replace-orders", h.createOrder)
	g.PUT("/replace-orders/:id/complete", h.completeOrder)
	g.GET("/comm-stats", h.stats)
	g.POST("/comm-stats", h.createStat)
}
