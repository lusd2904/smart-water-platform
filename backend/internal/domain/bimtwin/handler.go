package bimtwin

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
	return db.AutoMigrate(&BimModel{}, &HandoverCheck{}, &AssetLink{}, &ChangeRelease{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/models", h.models)
	g.POST("/models", h.createModel)
	g.GET("/checks", h.checks)
	g.POST("/checks", h.createCheck)
	g.GET("/asset-links", h.assetLinks)
	g.POST("/asset-links", h.createAssetLink)
	g.PUT("/asset-links/:id/review", h.reviewAsset)
	g.GET("/releases", h.releases)
	g.POST("/releases", h.createRelease)
	g.PUT("/releases/:id/approve", h.approveRelease)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil || len(ids) == 0 {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}
func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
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
func (h *Handler) models(c *gin.Context)     { var x []BimModel; h.list(c, &BimModel{}, &x) }
func (h *Handler) checks(c *gin.Context)     { var x []HandoverCheck; h.list(c, &HandoverCheck{}, &x) }
func (h *Handler) assetLinks(c *gin.Context) { var x []AssetLink; h.list(c, &AssetLink{}, &x) }
func (h *Handler) releases(c *gin.Context)   { var x []ChangeRelease; h.list(c, &ChangeRelease{}, &x) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	n := a.Name
	if n == "" {
		n = a.Username
	}
	return a.UserID, strings.TrimSpace(n)
}
func (h *Handler) createModel(c *gin.Context) {
	var r BimModel
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.CreatorUserID, r.Creator = h.actor(c)
	if r.Creator == "" {
		fail(c, invalid("无法识别当前创建人"))
		return
	}
	if e := createModel(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createCheck(c *gin.Context) {
	var r HandoverCheck
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := ensureModelBelongs(h.DB.WithContext(c.Request.Context()), r.PlantID, r.ModelID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	now := time.Now()
	r.CheckedAt = &now
	r.CheckerUserID, r.Checker = h.actor(c)
	if r.Checker == "" {
		fail(c, invalid("无法识别当前质检人"))
		return
	}
	if e := createCheck(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createAssetLink(c *gin.Context) {
	var r AssetLink
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if strings.TrimSpace(r.ElementCode) == "" || strings.TrimSpace(r.AssetCode) == "" {
		fail(c, invalid("构件编码和资产编码不能为空"))
		return
	}
	r.CreatorUserID, r.Creator = h.actor(c)
	if r.Creator == "" {
		fail(c, invalid("无法识别当前创建人"))
		return
	}
	if e := createAssetLink(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) reviewAsset(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if e = reviewAssetLink(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	var row AssetLink
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&AssetLink{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createRelease(c *gin.Context) {
	var r ChangeRelease
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ProposerUserID, r.Proposer = h.actor(c)
	if r.Proposer == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	if e := createRelease(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approveRelease(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前批准人"))
		return
	}
	if e = approveRelease(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	var row ChangeRelease
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ChangeRelease{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
