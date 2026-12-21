package biosolids

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/kilns", h.kilns)
	g.GET("/flue-logs", h.flueLogs)
	g.POST("/flue-logs", h.createFlue)
	g.PUT("/kilns/:id/unlock", h.unlock)
	g.GET("/ash-batches", h.ashBatches)
	g.POST("/ash-batches", h.createAsh)
	g.PUT("/ash-batches/:id/verify", h.verifyAsh)
	g.GET("/unlock-audits", h.audits)
}
func fail(c *gin.Context, e error) {
	var re requestError
	switch {
	case errors.As(e, &re):
		resp.Fail(c, re.status, re.message)
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	default:
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !h.DB.Migrator().HasTable("plants") {
			return []uint{}
		}
		var ids []uint
		_ = h.DB.WithContext(c.Request.Context()).Table("plants").Pluck("id", &ids).Error
		return ids
	}
	return sc.PlantIDs
}
func (h *Handler) scoped(c *gin.Context, model any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return h.DB.WithContext(c.Request.Context()).Where("1 = 0"), nil
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	raw := c.Query("plantId")
	if raw != "" {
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
func (h *Handler) list(c *gin.Context, m any, out any) {
	q, e := h.scoped(c, m)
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
func (h *Handler) kilns(c *gin.Context)      { var a []KilnUnit; h.list(c, &KilnUnit{}, &a) }
func (h *Handler) flueLogs(c *gin.Context)   { var a []FlueLog; h.list(c, &FlueLog{}, &a) }
func (h *Handler) ashBatches(c *gin.Context) { var a []AshBatch; h.list(c, &AshBatch{}, &a) }
func (h *Handler) audits(c *gin.Context)     { var a []UnlockAudit; h.list(c, &UnlockAudit{}, &a) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) checkPlant(c *gin.Context, id uint) bool {
	if id == 0 {
		fail(c, invalid("请选择厂站"))
		return false
	}
	if !httputil.ContainsPlant(h.plantIDs(c), id) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return false
	}
	return true
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createFlue(c *gin.Context) {
	var r FlueLog
	if !bind(c, &r) {
		return
	}
	if !h.checkPlant(c, r.PlantID) {
		return
	}
	if e := RecordFlueLog(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) unlock(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		AuditNo     string
		RectifyNote string
		Approver    string
	}
	if !bind(c, &in) {
		return
	}
	var k KilnUnit
	q, e := h.scoped(c, &KilnUnit{})
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.First(&k, id).Error; e != nil {
		fail(c, e)
		return
	}
	if e = UnlockKiln(h.DB.WithContext(c.Request.Context()), id, in.AuditNo, in.RectifyNote, in.Approver); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "正常运行"})
}
func (h *Handler) createAsh(c *gin.Context) {
	var r AshBatch
	if !bind(c, &r) {
		return
	}
	if !h.checkPlant(c, r.PlantID) {
		return
	}
	if e := CreateAshBatch(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) verifyAsh(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct{ Verifier string }
	if !bind(c, &in) {
		return
	}
	var a AshBatch
	q, e := h.scoped(c, &AshBatch{})
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.First(&a, id).Error; e != nil {
		fail(c, e)
		return
	}
	if e = VerifyAshBatch(h.DB.WithContext(c.Request.Context()), id, in.Verifier); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已核销"})
}
