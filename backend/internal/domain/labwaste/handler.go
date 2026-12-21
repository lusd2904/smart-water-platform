package labwaste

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
	return db.AutoMigrate(&LabReagent{}, &ReagentTxn{}, &WasteDrum{}, &WasteManifest{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/reagents", h.reagents)
	g.POST("/reagents", h.createReagent)
	g.PUT("/reagents/:id/stock", h.adjustStock)
	g.GET("/reagent-txns", h.txns)
	g.POST("/reagent-txns", h.createTxn)
	g.PUT("/reagent-txns/:id/confirm", h.confirmTxn)
	g.GET("/drums", h.drums)
	g.POST("/drums", h.createDrum)
	g.POST("/drums/:id/dump", h.dump)
	g.GET("/manifests", h.manifests)
	g.POST("/manifests", h.createManifest)
	g.PUT("/manifests/:id/close", h.closeManifest)
}
func (h *Handler) scope(c *gin.Context) (sc *mw.Scope) {
	defer func() {
		if recover() != nil {
			sc = nil
		}
	}()
	return mw.Get(c)
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := h.scope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}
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
func (h *Handler) allowed(c *gin.Context, id uint) bool {
	return h.scope(c) != nil && id > 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	sc := h.scope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
func (h *Handler) reagents(c *gin.Context)  { var x []LabReagent; h.list(c, &LabReagent{}, &x) }
func (h *Handler) txns(c *gin.Context)      { var x []ReagentTxn; h.list(c, &ReagentTxn{}, &x) }
func (h *Handler) drums(c *gin.Context)     { var x []WasteDrum; h.list(c, &WasteDrum{}, &x) }
func (h *Handler) manifests(c *gin.Context) { var x []WasteManifest; h.list(c, &WasteManifest{}, &x) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), h.scope(c))
	n := a.Name
	if n == "" {
		n = a.Username
	}
	return a.UserID, strings.TrimSpace(n)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createReagent(c *gin.Context) {
	var r LabReagent
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	if e := createReagent(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) adjustStock(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var r struct {
		Delta float64 `json:"delta"`
	}
	if !bind(c, &r) {
		return
	}
	if e = adjustStock(h.DB.WithContext(c.Request.Context()), id, ids, r.Delta); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"updated": true})
}
func (h *Handler) createTxn(c *gin.Context) {
	var r ReagentTxn
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	now := time.Now()
	r.RequestedAt = &now
	if e := createTxn(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) confirmTxn(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	ctx := c.Request.Context()
	e = confirmTxn(h.DB.WithContext(ctx), id, ids, name, uid, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	var row ReagentTxn
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&ReagentTxn{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createDrum(c *gin.Context) {
	var r WasteDrum
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	if r.CurrentKg == 0 {
		r.FirstFillAt = nil
	}
	if e := createDrum(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) dump(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var r struct {
		AddKg float64 `json:"addKg"`
	}
	if !bind(c, &r) {
		return
	}
	ctx := c.Request.Context()
	e = dumpWaste(h.DB.WithContext(ctx), id, ids, r.AddKg, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	var row WasteDrum
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&WasteDrum{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createManifest(c *gin.Context) {
	var r WasteManifest
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ID = 0
	r.ReviewNote = ""
	r.CreatorUserID, r.Creator = h.actor(c)
	if r.Creator == "" {
		fail(c, invalid("无法识别当前联单创建人"))
		return
	}
	if e := createManifest(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) closeManifest(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var r struct {
		ReviewNote string `json:"reviewNote"`
	}
	if !bind(c, &r) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	ctx := c.Request.Context()
	e = closeManifest(h.DB.WithContext(ctx), id, ids, name, uid, r.ReviewNote, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	var row WasteManifest
	if e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&WasteManifest{}), "plant_id", ids).First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
