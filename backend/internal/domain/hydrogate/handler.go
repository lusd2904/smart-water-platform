package hydrogate

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/gates", h.gates)
	g.GET("/orders", h.orders)
	g.GET("/flow-calcs", h.flows)
	g.GET("/patrols", h.patrols)
	g.POST("/gates", h.createGate)
	g.POST("/orders", h.createOrder)
	g.POST("/flow-calcs", h.createFlow)
	g.POST("/patrols", h.createPatrol)
	g.PUT("/orders/:id/execute", h.execute)
	g.PUT("/patrols/:id/close", h.closePatrol)
}
func (h *Handler) plants(c *gin.Context) []uint {
	s := mw.Get(c)
	if s.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(s.Role), "admin") {
		return s.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.WithContext(c.Request.Context()).Raw("SELECT id FROM plants").Scan(&ids).Error != nil {
		return nil
	}
	return ids
}
func (h *Handler) scope(c *gin.Context, m any) (*gorm.DB, bool) {
	ids := h.plants(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return q, false
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return q, false
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, true
}
func (h *Handler) allow(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.plants(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h *Handler) list(c *gin.Context, m any, v any) {
	q, ok := h.scope(c, m)
	if !ok {
		return
	}
	if e := q.Order("id DESC").Limit(200).Find(v).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, gin.H{"list": v})
}
func (h *Handler) gates(c *gin.Context)   { var v []GateAsset; h.list(c, &GateAsset{}, &v) }
func (h *Handler) orders(c *gin.Context)  { var v []GateOrder; h.list(c, &GateOrder{}, &v) }
func (h *Handler) flows(c *gin.Context)   { var v []FlowCalc; h.list(c, &FlowCalc{}, &v) }
func (h *Handler) patrols(c *gin.Context) { var v []GatePatrol; h.list(c, &GatePatrol{}, &v) }
func gate(db *gorm.DB, p, id uint) (GateAsset, error) {
	var g GateAsset
	e := db.Where("plant_id = ? AND id = ?", p, id).First(&g).Error
	return g, e
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type gateIn struct {
	PlantID      uint    `json:"plantId"`
	GateCode     string  `json:"gateCode"`
	GateName     string  `json:"gateName"`
	WidthM       float64 `json:"widthM"`
	MaxOpenM     float64 `json:"maxOpenM"`
	CurrentOpenM float64 `json:"currentOpenM"`
	ControlMode  string  `json:"controlMode"`
	Status       string  `json:"status"`
}

func (h *Handler) createGate(c *gin.Context) {
	var x gateIn
	if !bind(c, &x) {
		return
	}
	if !h.allow(c, x.PlantID) {
		return
	}
	if strings.TrimSpace(x.GateCode) == "" || strings.TrimSpace(x.GateName) == "" || !finite(x.WidthM) || !finite(x.MaxOpenM) || !finite(x.CurrentOpenM) || x.WidthM <= 0 || x.MaxOpenM <= 0 || x.CurrentOpenM < 0 || x.CurrentOpenM > x.MaxOpenM || (x.ControlMode != "远控" && x.ControlMode != "现地") {
		resp.Fail(c, 400, "闸门参数无效")
		return
	}
	if x.Status == "" {
		x.Status = "正常"
	}
	if x.Status != "正常" && x.Status != "检修锁定" {
		resp.Fail(c, 400, "闸门状态无效")
		return
	}
	r := GateAsset{PlantID: x.PlantID, GateCode: strings.TrimSpace(x.GateCode), GateName: strings.TrimSpace(x.GateName), WidthM: x.WidthM, MaxOpenM: x.MaxOpenM, CurrentOpenM: x.CurrentOpenM, ControlMode: x.ControlMode, Status: x.Status}
	if e := h.DB.Create(&r).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, r)
}

type flowIn struct {
	PlantID        uint       `json:"plantId"`
	GateID         uint       `json:"gateId"`
	CalcNo         string     `json:"calcNo"`
	OpenM          float64    `json:"openM"`
	HeadDiffM      float64    `json:"headDiffM"`
	DischargeCoeff float64    `json:"dischargeCoeff"`
	CalcAt         *time.Time `json:"calcAt"`
}

func (h *Handler) createFlow(c *gin.Context) {
	var x flowIn
	if !bind(c, &x) {
		return
	}
	if !h.allow(c, x.PlantID) {
		return
	}
	g, e := gate(h.DB, x.PlantID, x.GateID)
	if e != nil {
		resp.Fail(c, 404, "闸门不存在")
		return
	}
	f, e := CalculateFlow(x.DischargeCoeff, g.WidthM, x.OpenM, x.HeadDiffM, g.MaxOpenM)
	if e != nil || strings.TrimSpace(x.CalcNo) == "" {
		resp.Fail(c, 400, "水力核算参数无效")
		return
	}
	at := time.Now()
	if x.CalcAt != nil {
		at = *x.CalcAt
	}
	r := FlowCalc{PlantID: x.PlantID, GateID: g.ID, CalcNo: strings.TrimSpace(x.CalcNo), OpenM: x.OpenM, HeadDiffM: x.HeadDiffM, DischargeCoeff: x.DischargeCoeff, CalcFlowM3S: f, CalcAt: at}
	if e = h.DB.Create(&r).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, r)
}

type orderIn struct {
	PlantID     uint    `json:"plantId"`
	GateID      uint    `json:"gateId"`
	OrderNo     string  `json:"orderNo"`
	TargetOpenM float64 `json:"targetOpenM"`
	Reason      string  `json:"reason"`
	Issuer      string  `json:"issuer"`
}

func (h *Handler) createOrder(c *gin.Context) {
	var x orderIn
	if !bind(c, &x) {
		return
	}
	if !h.allow(c, x.PlantID) {
		return
	}
	g, e := gate(h.DB, x.PlantID, x.GateID)
	if e != nil {
		resp.Fail(c, 404, "闸门不存在")
		return
	}
	if !finite(x.TargetOpenM) || x.TargetOpenM < 0 || x.TargetOpenM > g.MaxOpenM || strings.TrimSpace(x.OrderNo) == "" || strings.TrimSpace(x.Issuer) == "" {
		resp.Fail(c, 400, "启闭指令参数无效")
		return
	}
	r := GateOrder{PlantID: x.PlantID, GateID: g.ID, OrderNo: strings.TrimSpace(x.OrderNo), TargetOpenM: x.TargetOpenM, DeltaOpenM: Round2(math.Abs(x.TargetOpenM - g.CurrentOpenM)), Reason: x.Reason, Issuer: strings.TrimSpace(x.Issuer), Status: "待执行"}
	if e = h.DB.Create(&r).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, r)
}

type patrolIn struct {
	PlantID     uint       `json:"plantId"`
	GateID      uint       `json:"gateId"`
	PatrolNo    string     `json:"patrolNo"`
	DefectLevel string     `json:"defectLevel"`
	Description string     `json:"description"`
	Inspector   string     `json:"inspector"`
	Status      string     `json:"status"`
	PatrolledAt *time.Time `json:"patrolledAt"`
}

func (h *Handler) createPatrol(c *gin.Context) {
	var x patrolIn
	if !bind(c, &x) {
		return
	}
	if !h.allow(c, x.PlantID) {
		return
	}
	g, e := gate(h.DB, x.PlantID, x.GateID)
	if e != nil {
		resp.Fail(c, 404, "闸门不存在")
		return
	}
	if x.DefectLevel != "无缺陷" && x.DefectLevel != "一般" && x.DefectLevel != "严重" || strings.TrimSpace(x.PatrolNo) == "" || strings.TrimSpace(x.Inspector) == "" {
		resp.Fail(c, 400, "巡闸参数无效")
		return
	}
	if x.Status == "" {
		x.Status = "正常"
		if x.DefectLevel != "无缺陷" {
			x.Status = "待整改"
		}
	}
	if x.Status != "正常" && x.Status != "待整改" && x.Status != "已闭环" {
		resp.Fail(c, 400, "巡闸状态无效")
		return
	}
	at := time.Now()
	if x.PatrolledAt != nil {
		at = *x.PatrolledAt
	}
	r := GatePatrol{PlantID: g.PlantID, GateID: g.ID, PatrolNo: x.PatrolNo, DefectLevel: x.DefectLevel, Description: x.Description, Inspector: x.Inspector, Status: x.Status, PatrolledAt: at}
	if e = h.DB.Create(&r).Error; e != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, r)
}
func (h *Handler) execute(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	var x struct {
		Reviewer string `json:"reviewer"`
	}
	if e != nil || id == 0 || !bind(c, &x) {
		if e != nil || id == 0 {
			resp.Fail(c, 400, "记录编号无效")
		}
		return
	}
	e = ExecuteOrder(h.DB, uint(id), x.Reviewer, h.plants(c))
	if e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			resp.Fail(c, 404, "记录不存在或无权访问")
		} else {
			resp.Fail(c, 400, e.Error())
		}
		return
	}
	resp.OK(c, gin.H{"status": "已执行"})
}
func (h *Handler) closePatrol(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || id == 0 {
		resp.Fail(c, 400, "记录编号无效")
		return
	}
	r := httputil.ApplyPlantScope(h.DB.Model(&GatePatrol{}), "plant_id", h.plants(c)).Where("id = ? AND status = ?", ""+strconv.FormatUint(id, 10), "待整改").Updates(map[string]any{"status": "已闭环", "closed_at": time.Now()})
	if r.Error != nil {
		resp.Fail(c, 500, "数据库操作失败")
		return
	}
	if r.RowsAffected != 1 {
		resp.Fail(c, 400, "仅待整改巡闸记录可闭环")
		return
	}
	resp.OK(c, gin.H{"status": "已闭环"})
}

var _ = clause.Locking{}
