package watershedbio

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func (h *Handler) ids(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	_ = h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error
	return ids
}
func (h *Handler) scoped(c *gin.Context, m any) (*gorm.DB, int) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, 400
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, 403
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, 0
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, code := h.scoped(c, m)
	if code != 0 {
		resp.Fail(c, code, "厂站参数或权限错误")
		return
	}
	if e := q.Order("id DESC").Find(out).Error; e != nil {
		resp.Fail(c, 500, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) stations(c *gin.Context)    { var v []BioStation; h.list(c, &BioStation{}, &v) }
func (h *Handler) alerts(c *gin.Context)      { var v []BloomAlert; h.list(c, &BloomAlert{}, &v) }
func (h *Handler) salvage(c *gin.Context)     { var v []SalvageTask; h.list(c, &SalvageTask{}, &v) }
func (h *Handler) replenishes(c *gin.Context) { var v []EcoReplenish; h.list(c, &EcoReplenish{}, &v) }
func (h *Handler) createAlert(c *gin.Context) {
	var v BloomAlert
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	ids := h.ids(c)
	if v.PlantID == 0 || !httputil.ContainsPlant(ids, v.PlantID) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	uid := mw.Get(c).UserID
	v.ID = 0
	if e := CreateBloomAlert(h.DB.WithContext(c.Request.Context()), &v, uid); e != nil {
		if errors.Is(e, ErrDenied) {
			resp.Fail(c, 400, "指标或参数不符合门禁")
		} else if errors.Is(e, gorm.ErrRecordNotFound) {
			resp.Fail(c, 404, "断面不存在或已停测")
		} else {
			resp.Fail(c, 500, "创建失败")
		}
		return
	}
	resp.OK(c, v)
}
func (h *Handler) closeSalvage(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	var in struct {
		WetWeightT  float64 `json:"wetWeightT"`
		DisposalWay string  `json:"disposalWay"`
		Verifier    string  `json:"verifier"`
	}
	if e != nil || id == 0 || c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if e = CloseSalvage(h.DB.WithContext(c.Request.Context()), uint(id), h.ids(c), in.WetWeightT, in.DisposalWay, in.Verifier); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已核销"})
}
func (h *Handler) approve(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	var in struct {
		Approver string `json:"approver"`
	}
	if e != nil || id == 0 || c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = ApproveReplenishWithActor(h.DB.WithContext(c.Request.Context()), uint(id), h.ids(c), in.Approver, actor); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已批复"})
}
func fail(c *gin.Context, e error) {
	switch {
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	case errors.Is(e, ErrDenied):
		resp.Fail(c, 400, "业务门禁未通过")
	default:
		resp.Fail(c, 500, "处理失败")
	}
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/stations", h.stations)
	g.GET("/bloom-alerts", h.alerts)
	g.POST("/bloom-alerts", h.createAlert)
	g.GET("/salvage-tasks", h.salvage)
	g.PUT("/salvage-tasks/:id/close", h.closeSalvage)
	g.GET("/eco-replenish", h.replenishes)
	g.POST("/eco-replenish", func(c *gin.Context) {
		var v EcoReplenish
		if c.ShouldBindJSON(&v) != nil {
			resp.Fail(c, 400, "请求参数格式错误")
			return
		}
		if v.PlantID == 0 || !httputil.ContainsPlant(h.ids(c), v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), mw.Get(c))
		v.IssuerUserID = actor.UserID
		if actor.UserID > 0 {
			if n := actorDisplay(actor); n != "" {
				v.Issuer = n
			}
		}
		if v.StationID == 0 || math.IsNaN(v.FlowM3S) || math.IsInf(v.FlowM3S, 0) || math.IsNaN(v.TargetLevelM) || math.IsInf(v.TargetLevelM, 0) || v.FlowM3S <= 0 || v.TargetLevelM <= 0 || strings.TrimSpace(v.Issuer) == "" {
			resp.Fail(c, 400, "补水方案参数无效")
			return
		}
		var s BioStation
		if e := db.WithContext(c.Request.Context()).Where("id = ? AND plant_id = ? AND status = ?", v.StationID, v.PlantID, "在运").First(&s).Error; e != nil {
			resp.Fail(c, 400, "断面不存在或已停测")
			return
		}
		v.ID = 0
		v.Approver = ""
		v.ApproverUserID = 0
		v.ApprovedAt = nil
		v.Status = "待审批"
		if e := db.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
			resp.Fail(c, 500, "创建失败")
			return
		}
		resp.OK(c, v)
	})
	g.PUT("/eco-replenish/:id/approve", h.approve)
}
