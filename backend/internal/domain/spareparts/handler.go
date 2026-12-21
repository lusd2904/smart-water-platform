package spareparts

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
	g.GET("/catalogs", h.listCatalogs)
	g.POST("/catalogs", h.createCatalog)
	g.GET("/issues", h.listIssues)
	g.POST("/issues", h.createIssue)
	g.PUT("/issues/:id/approve", h.approveIssue)
	g.GET("/returns", h.listReturns)
	g.POST("/returns", h.createReturn)
	g.GET("/replenish", h.listReplenish)
	g.POST("/replenish", h.createReplenish)
	g.PUT("/replenish/:id/approve", h.approveReplenish)
}

func fail(c *gin.Context, err error) {
	var re requestError
	if errors.As(err, &re) {
		resp.Fail(c, re.status, re.message)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		resp.Fail(c, http.StatusNotFound, "记录不存在")
		return
	}
	resp.Fail(c, http.StatusInternalServerError, "数据库操作失败")
}

func (h Handler) scopePlantIDs(c *gin.Context) []uint {
	if c == nil {
		return nil
	}
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil && h.DB != nil && h.DB.Migrator().HasTable(&model.Plant{}) {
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

func (h Handler) allowed(c *gin.Context, plantID uint) error {
	if plantID == 0 || !httputil.ContainsPlant(h.scopePlantIDs(c), plantID) {
		return forbidden("无权访问该厂站数据")
	}
	return nil
}

func (h Handler) scoped(c *gin.Context, value any) (*gorm.DB, error) {
	ids := h.scopePlantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(value), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func (h Handler) list(c *gin.Context, value any, out any) {
	q, err := h.scoped(c, value)
	if err == nil {
		err = q.Order("id DESC").Limit(500).Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h Handler) actor(c *gin.Context, supplied string) (string, uint) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	if name == "" {
		name = strings.TrimSpace(supplied)
	}
	return name, a.UserID
}

func bind(c *gin.Context, value any) bool {
	if c.ShouldBindJSON(value) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h Handler) listCatalogs(c *gin.Context) {
	rows := []SpareCatalog{}
	h.list(c, &SpareCatalog{}, &rows)
}
func (h Handler) listIssues(c *gin.Context) {
	rows := []StockIssueOrder{}
	h.list(c, &StockIssueOrder{}, &rows)
}
func (h Handler) listReturns(c *gin.Context) {
	rows := []OldPartReturn{}
	h.list(c, &OldPartReturn{}, &rows)
}
func (h Handler) listReplenish(c *gin.Context) {
	rows := []ReplenishReq{}
	h.list(c, &ReplenishReq{}, &rows)
}

func (h Handler) createCatalog(c *gin.Context) {
	var row SpareCatalog
	if !bind(c, &row) {
		return
	}
	if err := h.allowed(c, row.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := createCatalog(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) createIssue(c *gin.Context) {
	var row StockIssueOrder
	if !bind(c, &row) {
		return
	}
	if err := h.allowed(c, row.PlantID); err != nil {
		fail(c, err)
		return
	}
	name, uid := h.actor(c, row.Applicant)
	if err := createIssue(h.DB.WithContext(c.Request.Context()), &row, name, uid, h.scopePlantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) approveIssue(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct{ Approver string }
	if !bind(c, &in) {
		return
	}
	name, uid := h.actor(c, in.Approver)
	if err := approveIssue(h.DB.WithContext(c.Request.Context()), id, name, uid, h.scopePlantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	var row StockIssueOrder
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&StockIssueOrder{}), "plant_id", h.scopePlantIDs(c)).First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) createReturn(c *gin.Context) {
	var row OldPartReturn
	if !bind(c, &row) {
		return
	}
	name, uid := h.actor(c, row.Receiver)
	if err := createReturn(h.DB.WithContext(c.Request.Context()), &row, name, uid, h.scopePlantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) createReplenish(c *gin.Context) {
	var row ReplenishReq
	if !bind(c, &row) {
		return
	}
	if err := h.allowed(c, row.PlantID); err != nil {
		fail(c, err)
		return
	}
	name, uid := h.actor(c, row.Proposer)
	if err := createReplenish(h.DB.WithContext(c.Request.Context()), &row, name, uid, h.scopePlantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h Handler) approveReplenish(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct{ Approver string }
	if !bind(c, &in) {
		return
	}
	name, uid := h.actor(c, in.Approver)
	if err := approveReplenish(h.DB.WithContext(c.Request.Context()), id, name, uid, h.scopePlantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	var row ReplenishReq
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ReplenishReq{}), "plant_id", h.scopePlantIDs(c)).First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
