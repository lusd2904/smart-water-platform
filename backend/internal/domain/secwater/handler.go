package secwater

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

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/tanks", h.tanks)
	g.POST("/tanks", h.createTank)
	g.POST("/tanks/scan-overdue", h.scanOverdue)
	g.GET("/wash-orders", h.washOrders)
	g.POST("/wash-orders", h.createWashOrder)
	g.GET("/quality-checks", h.qualityChecks)
	g.POST("/quality-checks", h.createQualityCheck)
	g.PUT("/wash-orders/:id/verify", h.verifyWashOrder)
	g.GET("/public-signs", h.publicSigns)
}

func fail(c *gin.Context, err error) {
	var re requestError
	code, message := http.StatusInternalServerError, "数据库操作失败"
	if errors.As(err, &re) {
		code, message = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, message = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, message)
}

func scopePlantIDs(c *gin.Context, db *gorm.DB) []uint {
	var sc *mw.Scope
	if v, ok := c.Get("sw.scope"); ok {
		sc, _ = v.(*mw.Scope)
	}
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return sc.PlantIDs
	}
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
	return ids
}

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := scopePlantIDs(c, h.DB)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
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
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if err = q.Order("id DESC").Find(out).Error; err != nil {
		fail(c, err)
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

func (h *Handler) tanks(c *gin.Context) {
	var rows []SecWaterTank
	h.list(c, &SecWaterTank{}, &rows)
}
func (h *Handler) washOrders(c *gin.Context) {
	var rows []WashOrder
	h.list(c, &WashOrder{}, &rows)
}
func (h *Handler) qualityChecks(c *gin.Context) {
	var rows []TankQualityCheck
	h.list(c, &TankQualityCheck{}, &rows)
}
func (h *Handler) publicSigns(c *gin.Context) {
	var rows []TankPublicSign
	h.list(c, &TankPublicSign{}, &rows)
}

func (h *Handler) allowed(c *gin.Context, plantID uint) bool {
	if plantID > 0 && httputil.ContainsPlant(scopePlantIDs(c, h.DB), plantID) {
		return true
	}
	fail(c, requestError{403, "无权访问该厂站数据"})
	return false
}

func (h *Handler) createTank(c *gin.Context) {
	var row SecWaterTank
	if !bind(c, &row) || !h.allowed(c, row.PlantID) {
		return
	}
	_ = httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if err := createTank(h.DB.WithContext(c.Request.Context()), &row, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) scanOverdue(c *gin.Context) {
	if _, err := scanOverdue(h.DB.WithContext(c.Request.Context()), scopePlantIDs(c, h.DB), time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"scannedAt": time.Now()})
}

func (h *Handler) createWashOrder(c *gin.Context) {
	var row WashOrder
	if !bind(c, &row) || !h.allowed(c, row.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if err := createWashOrder(h.DB.WithContext(c.Request.Context()), &row, actor, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createQualityCheck(c *gin.Context) {
	var row TankQualityCheck
	if !bind(c, &row) || !h.allowed(c, row.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if err := createQualityCheck(h.DB.WithContext(c.Request.Context()), &row, actor, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyWashOrder(c *gin.Context) {
	id, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("工单编号无效"))
		return
	}
	var in struct {
		Verifier string `json:"verifier"`
	}
	if !bind(c, &in) {
		return
	}
	var row WashOrder
	if err = h.DB.WithContext(c.Request.Context()).First(&row, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	if !httputil.ContainsPlant(scopePlantIDs(c, h.DB), row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if err = verifyWashOrder(h.DB.WithContext(c.Request.Context()), uint(id), in.Verifier, actor, time.Now(), scopePlantIDs(c, h.DB)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"id": uint(id), "status": "已验收公示"})
}
