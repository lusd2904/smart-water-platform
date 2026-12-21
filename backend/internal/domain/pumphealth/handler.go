package pumphealth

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
	"time"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	if err := EnsureSchema(db); err != nil {
		g.Use(func(c *gin.Context) { resp.Fail(c, 503, "泵健康领域表结构初始化失败"); c.Abort() })
		return
	}
	h := &Handler{DB: db}
	g.GET("/profiles", h.listProfiles)
	g.GET("/vib-samples", h.listVibs)
	g.GET("/eff-audits", h.listEffs)
	g.GET("/overhaul-orders", h.listOrders)
	g.POST("/profiles", h.createProfile)
	g.POST("/vib-samples", h.createVib)
	g.POST("/eff-audits", h.createEff)
	g.POST("/overhaul-orders", h.createOrder)
	g.PUT("/overhaul-orders/:id/close", h.closeOrder)
}
func (h *Handler) scoped(c *gin.Context, model any) *gorm.DB {
	return httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", plantIDs(c, h.DB))
}

func plantIDs(c *gin.Context, db *gorm.DB) []uint {
	scope := mw.Get(c)
	if scope.PlantIDs != nil || scope.Role != "admin" {
		return scope.PlantIDs
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if db.WithContext(c.Request.Context()).Raw("SELECT id FROM plants").Scan(&ids).Error != nil {
		return nil
	}
	return ids
}
func (h *Handler) query(c *gin.Context, model any) (*gorm.DB, bool) {
	q := h.scoped(c, model)
	if raw := c.Query("plantId"); raw != "" {
		id, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || id == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return q, false
		}
		if !httputil.ContainsPlant(plantIDs(c, h.DB), uint(id)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return q, false
		}
		q = q.Where("plant_id = ?", uint(id))
	}
	return q, true
}
func writeAllowed(c *gin.Context, db *gorm.DB, id uint) bool {
	if id == 0 || !httputil.ContainsPlant(plantIDs(c, db), id) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func bad(c *gin.Context, msg string) { resp.Fail(c, 400, msg) }
func dbFail(c *gin.Context, e error) {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	resp.Fail(c, 500, "数据库操作失败")
}
func readID(c *gin.Context) (uint, bool) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || id == 0 {
		bad(c, "记录编号无效")
		return 0, false
	}
	return uint(id), true
}
func list[T any](h *Handler, c *gin.Context, model any) {
	q, ok := h.query(c, model)
	if !ok {
		return
	}
	var rows []T
	if e := q.Order("id DESC").Find(&rows).Error; e != nil {
		dbFail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) listProfiles(c *gin.Context) { list[PumpProfile](h, c, &PumpProfile{}) }
func (h *Handler) listVibs(c *gin.Context)     { list[VibSample](h, c, &VibSample{}) }
func (h *Handler) listEffs(c *gin.Context)     { list[EffAudit](h, c, &EffAudit{}) }
func (h *Handler) listOrders(c *gin.Context)   { list[OverhaulOrder](h, c, &OverhaulOrder{}) }
func decode(c *gin.Context, v any) bool {
	if e := c.ShouldBindJSON(v); e != nil {
		bad(c, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) profile(c *gin.Context, id, plant uint) (PumpProfile, error) {
	var p PumpProfile
	if id == 0 {
		return p, errors.New("关联泵组不能为空")
	}
	e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()), "plant_id", plantIDs(c, h.DB)).First(&p, id).Error
	if e != nil {
		return p, e
	}
	if p.PlantID != plant {
		return p, errors.New("泵组与业务记录厂站不一致")
	}
	return p, nil
}
func (h *Handler) createProfile(c *gin.Context) {
	var in PumpProfile
	if !decode(c, &in) {
		return
	}
	if !writeAllowed(c, h.DB, in.PlantID) {
		return
	}
	in.ID = 0
	in.CreatedAt = time.Time{}
	in.UpdatedAt = time.Time{}
	in.AssetCode = strings.TrimSpace(in.AssetCode)
	in.AssetName = strings.TrimSpace(in.AssetName)
	if in.AssetCode == "" || in.AssetName == "" || in.DesignEffPct <= 0 || in.DesignEffPct > 100 || in.RatedFlowM3H <= 0 || in.RatedHeadM <= 0 {
		bad(c, "泵组档案参数无效")
		return
	}
	if in.Status != "在运" && in.Status != "检修" && in.Status != "停用" {
		bad(c, "泵组状态无效")
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&in).Error; e != nil {
		dbFail(c, e)
		return
	}
	resp.OK(c, in)
}

type vibInput struct {
	PlantID      uint       `json:"plantId"`
	ProfileID    uint       `json:"profileId"`
	SampleNo     string     `json:"sampleNo"`
	RmsVelMmS    float64    `json:"rmsVelMmS"`
	BearingTempC float64    `json:"bearingTempC"`
	SampledAt    *time.Time `json:"sampledAt"`
}

func (h *Handler) createVib(c *gin.Context) {
	var in vibInput
	if !decode(c, &in) {
		return
	}
	if !writeAllowed(c, h.DB, in.PlantID) {
		return
	}
	p, e := h.profile(c, in.ProfileID, in.PlantID)
	if e != nil {
		dbFail(c, e)
		return
	}
	if in.RmsVelMmS < 0 || in.BearingTempC < 0 || math.IsNaN(in.RmsVelMmS) || math.IsNaN(in.BearingTempC) || math.IsInf(in.RmsVelMmS, 0) || math.IsInf(in.BearingTempC, 0) {
		bad(c, "振动与温度数值无效")
		return
	}
	z, a := AssessVibration(in.RmsVelMmS, in.BearingTempC)
	at := time.Now()
	if in.SampledAt != nil {
		at = *in.SampledAt
	}
	row := VibSample{PlantID: p.PlantID, ProfileID: p.ID, SampleNo: strings.TrimSpace(in.SampleNo), RmsVelMmS: in.RmsVelMmS, BearingTempC: in.BearingTempC, IsoZone: z, AlertLevel: a, SampledAt: at}
	if row.SampleNo == "" {
		bad(c, "采样编号不能为空")
		return
	}
	if e = h.DB.WithContext(c.Request.Context()).Create(&row).Error; e != nil {
		dbFail(c, e)
		return
	}
	resp.OK(c, row)
}

type effInput struct {
	PlantID      uint       `json:"plantId"`
	ProfileID    uint       `json:"profileId"`
	AuditNo      string     `json:"auditNo"`
	FlowM3H      float64    `json:"flowM3H"`
	HeadM        float64    `json:"headM"`
	ShaftPowerKW float64    `json:"shaftPowerKW"`
	AuditedAt    *time.Time `json:"auditedAt"`
}

func (h *Handler) createEff(c *gin.Context) {
	var in effInput
	if !decode(c, &in) {
		return
	}
	if !writeAllowed(c, h.DB, in.PlantID) {
		return
	}
	p, e := h.profile(c, in.ProfileID, in.PlantID)
	if e != nil {
		dbFail(c, e)
		return
	}
	actual, decay, recommend, e := CalculateEfficiency(in.FlowM3H, in.HeadM, in.ShaftPowerKW, p.DesignEffPct)
	if e != nil {
		bad(c, e.Error())
		return
	}
	at := time.Now()
	if in.AuditedAt != nil {
		at = *in.AuditedAt
	}
	row := EffAudit{PlantID: p.PlantID, ProfileID: p.ID, AuditNo: strings.TrimSpace(in.AuditNo), FlowM3H: in.FlowM3H, HeadM: in.HeadM, ShaftPowerKW: in.ShaftPowerKW, ActualEffPct: actual, DesignEffPct: p.DesignEffPct, DecayPct: decay, RecommendOverhaul: recommend, AuditedAt: at}
	if row.AuditNo == "" {
		bad(c, "核算编号不能为空")
		return
	}
	if e = h.DB.WithContext(c.Request.Context()).Create(&row).Error; e != nil {
		dbFail(c, e)
		return
	}
	resp.OK(c, row)
}

type orderInput struct {
	PlantID     uint   `json:"plantId"`
	ProfileID   uint   `json:"profileId"`
	OrderNo     string `json:"orderNo"`
	TriggerType string `json:"triggerType"`
	Maintainer  string `json:"maintainer"`
}

func (h *Handler) createOrder(c *gin.Context) {
	var in orderInput
	if !decode(c, &in) {
		return
	}
	if !writeAllowed(c, h.DB, in.PlantID) {
		return
	}
	p, e := h.profile(c, in.ProfileID, in.PlantID)
	if e != nil {
		dbFail(c, e)
		return
	}
	if strings.TrimSpace(in.OrderNo) == "" || (in.TriggerType != "振动D区" && in.TriggerType != "效率衰减" && in.TriggerType != "综合预警") || strings.TrimSpace(in.Maintainer) == "" {
		bad(c, "检修工单参数无效")
		return
	}
	row := OverhaulOrder{PlantID: p.PlantID, ProfileID: p.ID, OrderNo: strings.TrimSpace(in.OrderNo), TriggerType: in.TriggerType, Maintainer: strings.TrimSpace(in.Maintainer), Status: "待检修"}
	if e = h.DB.WithContext(c.Request.Context()).Create(&row).Error; e != nil {
		dbFail(c, e)
		return
	}
	resp.OK(c, row)
}

type closeInput struct {
	Verifier   string  `json:"verifier"`
	PostVibMmS float64 `json:"postVibMmS"`
}

func (h *Handler) closeOrder(c *gin.Context) {
	id, ok := readID(c)
	if !ok {
		return
	}
	var in closeInput
	if !decode(c, &in) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var saved OverhaulOrder
	e := db.Transaction(func(tx *gorm.DB) error {
		q := httputil.ApplyPlantScope(tx, "plant_id", plantIDs(c, tx))
		if x := q.First(&saved, id).Error; x != nil {
			return x
		}
		if !httputil.ContainsPlant(plantIDs(c, tx), saved.PlantID) {
			return gorm.ErrInvalidData
		}
		verifier := strings.TrimSpace(in.Verifier)
		if verifier == "" || verifier == strings.TrimSpace(saved.Maintainer) {
			return errors.New("核验人须填写且不得与检修人相同")
		}
		if in.PostVibMmS < 0 || math.IsNaN(in.PostVibMmS) || math.IsInf(in.PostVibMmS, 0) {
			return errors.New("检修后振动值无效")
		}
		z := assessZone(in.PostVibMmS)
		if z != "A" && z != "B" {
			return errors.New("检修后振动须低于4.5毫米每秒方可闭环")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&OverhaulOrder{}), "plant_id", plantIDs(c, tx)).Where("id = ? AND plant_id = ? AND status = ?", id, saved.PlantID, "待检修").Updates(map[string]any{"verifier": verifier, "post_vib_mm_s": in.PostVibMmS, "post_iso_zone": z, "status": "已闭环", "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("工单已处理，请刷新后重试")
		}
		saved.Verifier = verifier
		saved.PostVibMmS = in.PostVibMmS
		saved.PostIsoZone = z
		saved.Status = "已闭环"
		saved.ClosedAt = &now
		return nil
	})
	if e != nil {
		if errors.Is(e, gorm.ErrInvalidData) {
			resp.Fail(c, 403, "无权访问该厂站数据")
		} else if errors.Is(e, gorm.ErrRecordNotFound) {
			resp.Fail(c, 404, "记录不存在或无权访问")
		} else {
			bad(c, e.Error())
		}
		return
	}
	resp.OK(c, saved)
}
