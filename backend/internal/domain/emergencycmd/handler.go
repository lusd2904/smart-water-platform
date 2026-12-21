package emergencycmd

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

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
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
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, model any, out any) {
	q, e := h.scope(c, model)
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.Order("id DESC").Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) incidents(c *gin.Context)  { var v []Incident; h.list(c, &Incident{}, &v) }
func (h *Handler) warehouses(c *gin.Context) { var v []WarehouseItem; h.list(c, &WarehouseItem{}, &v) }
func (h *Handler) transfers(c *gin.Context) {
	var v []TransferOrder
	q, err := h.scope(c, &TransferOrder{})
	if err != nil {
		fail(c, err)
		return
	}
	q = httputil.ApplyPlantScope(q, "to_plant_id", mw.Get(c).PlantIDs)
	if err = q.Order("id DESC").Find(&v).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": v})
}
func (h *Handler) actions(c *gin.Context) { var v []AfterAction; h.list(c, &AfterAction{}, &v) }
func allowed(c *gin.Context, id uint) error {
	if id == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func (h *Handler) createIncident(c *gin.Context) {
	var v Incident
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	v.Title, v.Category, v.Reporter, v.Commander = strings.TrimSpace(v.Title), strings.TrimSpace(v.Category), strings.TrimSpace(v.Reporter), strings.TrimSpace(v.Commander)
	if v.Title == "" || v.Reporter == "" || v.IncidentNo == "" {
		fail(c, invalid("请填写事件编号、标题和报告人"))
		return
	}
	if e := commandGate(v.Level, v.Reporter, v.Commander); e != nil {
		fail(c, e)
		return
	}
	if v.StartedAt.IsZero() {
		v.StartedAt = time.Now()
	}
	v.Status = "处置中"
	v.ClosedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) upgrade(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Level     string `json:"level"`
		Commander string `json:"commander"`
	}
	if !bind(c, &in) {
		return
	}
	q, e := h.scope(c, &Incident{})
	if e != nil {
		fail(c, e)
		return
	}
	var row Incident
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if row.Status != "处置中" {
		fail(c, invalid("已结案事件不能调整响应等级"))
		return
	}
	in.Level = strings.TrimSpace(in.Level)
	if e = commandGate(in.Level, row.Reporter, in.Commander); e != nil {
		fail(c, e)
		return
	}
	from := row.Level
	row.Level = in.Level
	if strings.TrimSpace(in.Commander) != "" {
		row.Commander = strings.TrimSpace(in.Commander)
	}
	row.Summary = appendUpgradeTrail(row.Summary, from, row.Level)
	if e = h.DB.Save(&row).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) closeIncident(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	q, e := h.scope(c, &Incident{})
	if e != nil {
		fail(c, e)
		return
	}
	var row Incident
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if row.Status == "已结案" {
		fail(c, invalid("事件已结案"))
		return
	}
	if e = closeIncident(h.DB.WithContext(c.Request.Context()), &row); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createWarehouse(c *gin.Context) {
	var v WarehouseItem
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	v.ItemCode, v.ItemName, v.Category, v.Unit = strings.TrimSpace(v.ItemCode), strings.TrimSpace(v.ItemName), strings.TrimSpace(v.Category), strings.TrimSpace(v.Unit)
	if v.ItemCode == "" || v.ItemName == "" || v.TotalQty < 0 {
		fail(c, invalid("请填写物资名称、编码和有效库存"))
		return
	}
	v.AvailableQty = v.TotalQty
	v.Status = "可用"
	if e := h.DB.Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createTransfer(c *gin.Context) {
	var v TransferOrder
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := allowed(c, v.ToPlantID); e != nil {
		fail(c, e)
		return
	}
	if v.IncidentID > 0 {
		var incident Incident
		if e := httputil.ApplyPlantScope(h.DB.Model(&Incident{}), "plant_id", mw.Get(c).PlantIDs).Where("plant_id = ?", v.PlantID).First(&incident, v.IncidentID).Error; e != nil {
			fail(c, e)
			return
		}
	}
	if e := CreateTransfer(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) returnTransfer(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	if e = ReturnTransfer(h.DB.WithContext(c.Request.Context()), id, mw.Get(c).PlantIDs); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已归还"})
}
func (h *Handler) createAction(c *gin.Context) {
	var v AfterAction
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	var inc Incident
	if e := httputil.ApplyPlantScope(h.DB.Model(&Incident{}), "plant_id", mw.Get(c).PlantIDs).First(&inc, v.IncidentID).Error; e != nil {
		fail(c, e)
		return
	}
	if inc.PlantID != v.PlantID {
		fail(c, invalid("复盘厂站必须与事件厂站一致"))
		return
	}
	v.Archived = false
	v.ArchivedAt = nil
	v.Reviewer = ""
	if strings.TrimSpace(v.Author) == "" {
		fail(c, invalid("请填写复盘作者"))
		return
	}
	if e := h.DB.Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) archiveAction(c *gin.Context) {
	id, e := idParam(c)
	if e != nil {
		fail(c, e)
		return
	}
	q, e := h.scope(c, &AfterAction{})
	if e != nil {
		fail(c, e)
		return
	}
	var row AfterAction
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Reviewer  string `json:"reviewer"`
		RootCause string `json:"rootCause"`
		Measures  string `json:"measures"`
	}
	if !bind(c, &in) {
		return
	}
	row.Reviewer, row.RootCause, row.Measures = in.Reviewer, in.RootCause, in.Measures
	if e = archiveAfterAction(h.DB.WithContext(c.Request.Context()), &row); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&Incident{}, &WarehouseItem{}, &TransferOrder{}, &AfterAction{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	h := &Handler{DB: db}
	err := EnsureSchema(db)
	g.Use(func(c *gin.Context) {
		if err != nil {
			resp.Fail(c, 500, "应急指挥领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/incidents", h.incidents)
	g.POST("/incidents", h.createIncident)
	g.PUT("/incidents/:id/upgrade", h.upgrade)
	g.PUT("/incidents/:id/close", h.closeIncident)
	g.GET("/warehouses", h.warehouses)
	g.POST("/warehouses", h.createWarehouse)
	g.GET("/transfers", h.transfers)
	g.POST("/transfers", h.createTransfer)
	g.PUT("/transfers/:id/return", h.returnTransfer)
	g.GET("/after-actions", h.actions)
	g.POST("/after-actions", h.createAction)
	g.PUT("/after-actions/:id/archive", h.archiveAction)
}
