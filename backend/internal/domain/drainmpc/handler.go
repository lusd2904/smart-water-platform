package drainmpc

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct{ DB *gorm.DB }

func NewHandler(db *gorm.DB) *Handler { return &Handler{DB: db} }
func (h *Handler) RegisterDrain(g *gin.RouterGroup) {
	g.GET("/gas", h.listGas)
	g.POST("/gas", h.saveGas)
	g.PUT("/gas/:id/reset", h.resetGas)
	g.GET("/cso", h.listCSO)
	g.POST("/cso", h.saveCSO)
	g.PUT("/cso/:id/approve", h.approveCSO)
}
func (h *Handler) RegisterWWTP(g *gin.RouterGroup) {
	g.GET("/mpc", h.listMPC)
	g.POST("/mpc", h.saveMPC)
	g.PUT("/mpc/:id/approve", h.approveMPC)
	g.GET("/shocks", h.listShock)
	g.POST("/shocks", h.saveShock)
	g.PUT("/shocks/:id/approve", h.approveShock)
	g.GET("/chp", h.listCHP)
	g.POST("/chp", h.saveCHP)
	g.PUT("/chp/:id/confirm", h.confirmCHP)
}
func scoped(c *gin.Context, db *gorm.DB) (*gorm.DB, bool) {
	sc := mw.Get(c)
	q := httputil.ApplyPlantScope(db, "plant_id", sc.PlantIDs)
	raw := c.Query("plantId")
	if raw == "" {
		return q, true
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || id == 0 || !httputil.ContainsPlant(sc.PlantIDs, uint(id)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(id)), true
}
func (h *Handler) list(c *gin.Context, model any, dst any) {
	q, ok := scoped(c, h.DB.Model(model))
	if !ok {
		return
	}
	if err := q.Order("id DESC").Limit(100).Find(dst).Error; err != nil {
		resp.Fail(c, 500, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": dst})
}
func (h *Handler) listGas(c *gin.Context)   { var v []GasInterlock; h.list(c, &GasInterlock{}, &v) }
func (h *Handler) listCSO(c *gin.Context)   { var v []CSOSchedule; h.list(c, &CSOSchedule{}, &v) }
func (h *Handler) listMPC(c *gin.Context)   { var v []MPCRun; h.list(c, &MPCRun{}, &v) }
func (h *Handler) listShock(c *gin.Context) { var v []InfluentShock; h.list(c, &InfluentShock{}, &v) }
func (h *Handler) listCHP(c *gin.Context)   { var v []CHPBalance; h.list(c, &CHPBalance{}, &v) }
func plantAllowed(c *gin.Context, id uint) bool {
	if id == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
		return false
	}
	return true
}
func bind(c *gin.Context, dst any) bool {
	if c.ShouldBindJSON(dst) != nil {
		resp.Fail(c, 400, "请求参数无效")
		return false
	}
	return true
}
func save[T any](h *Handler, c *gin.Context, row *T, plant uint) {
	if !plantAllowed(c, plant) {
		return
	}
	if err := h.DB.Create(row).Error; err != nil {
		resp.Fail(c, 500, "保存失败")
		return
	}
	resp.OK(c, row)
}
func (h *Handler) saveGas(c *gin.Context) {
	var x GasInterlock
	if bind(c, &x) {
		if x.H2S < 0 || x.CH4 < 0 || x.CO < 0 || x.O2 < 0 || x.O2 > 25 {
			resp.Fail(c, http.StatusBadRequest, "气体测值超出有效量程")
			return
		}
		x.MeasurementValid = true
		x.Status = GasLevel(x)
		save(h, c, &x, x.PlantID)
	}
}
func (h *Handler) saveCSO(c *gin.Context) {
	var x CSOSchedule
	if bind(c, &x) {
		x = ScheduleCSO(x)
		save(h, c, &x, x.PlantID)
	}
}
func (h *Handler) saveMPC(c *gin.Context) {
	var x MPCRun
	if bind(c, &x) {
		x = SimulateMPC(x)
		save(h, c, &x, x.PlantID)
	}
}
func (h *Handler) saveShock(c *gin.Context) {
	var x InfluentShock
	if bind(c, &x) {
		x = ShockPlan(x)
		save(h, c, &x, x.PlantID)
	}
}
func (h *Handler) saveCHP(c *gin.Context) {
	var x CHPBalance
	if bind(c, &x) {
		x = BalanceCHP(x)
		save(h, c, &x, x.PlantID)
	}
}
func idParam(c *gin.Context) (uint, bool) {
	v, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(v), e == nil && v > 0
}
func update[T any](h *Handler, c *gin.Context, dst *T, apply func(*T) error) {
	id, ok := idParam(c)
	if !ok {
		resp.Fail(c, 400, "记录编号无效")
		return
	}
	q, ok := scoped(c, h.DB.Model(dst))
	if !ok {
		return
	}
	var row T
	if q.First(&row, id).Error != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if err := apply(&row); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	if h.DB.Save(&row).Error != nil {
		resp.Fail(c, 500, "更新失败")
		return
	}
	resp.OK(c, &row)
}
func (h *Handler) resetGas(c *gin.Context) {
	update(h, c, &GasInterlock{}, func(x *GasInterlock) error {
		var in struct {
			Retested          bool    `json:"retested"`
			VentConfirmed     bool    `json:"ventConfirmed"`
			EvacuationCounted bool    `json:"evacuationCounted"`
			H2S               float64 `json:"h2s"`
			CH4               float64 `json:"ch4"`
			CO                float64 `json:"co"`
			O2                float64 `json:"o2"`
		}
		if c.ShouldBindJSON(&in) != nil {
			return errBind
		}
		x.Retested = in.Retested
		if in.H2S < 0 || in.CH4 < 0 || in.CO < 0 || in.O2 < 0 || in.O2 > 25 {
			return errors.New("复测气体值超出有效量程")
		}
		x.H2S, x.CH4, x.CO, x.O2 = in.H2S, in.CH4, in.CO, in.O2
		x.MeasurementValid = true
		x.VentConfirmed = in.VentConfirmed
		x.EvacuationCounted = in.EvacuationCounted
		if e := ResetGas(*x); e != nil {
			return e
		}
		x.Status = "released"
		return nil
	})
}

var errBind = errors.New("请求参数无效")
var errApprovalGate = errors.New("安全门禁未通过，需保持人工处置")

func (h *Handler) approveCSO(c *gin.Context) {
	update(h, c, &CSOSchedule{}, func(x *CSOSchedule) error {
		x.Approved = true
		*x = ScheduleCSO(*x)
		if x.Status != "ready" {
			return errApprovalGate
		}
		return nil
	})
}
func (h *Handler) approveMPC(c *gin.Context) {
	update(h, c, &MPCRun{}, func(x *MPCRun) error {
		if !x.WithinBounds {
			return errApprovalGate
		}
		x.Approved = true
		x.Status = "approved"
		return nil
	})
}
func (h *Handler) approveShock(c *gin.Context) {
	update(h, c, &InfluentShock{}, func(x *InfluentShock) error {
		var in struct {
			ApproverOne string `json:"approverOne"`
			ApproverTwo string `json:"approverTwo"`
		}
		if c.ShouldBindJSON(&in) != nil {
			return errBind
		}
		in.ApproverOne = strings.TrimSpace(in.ApproverOne)
		in.ApproverTwo = strings.TrimSpace(in.ApproverTwo)
		if in.ApproverOne == "" || in.ApproverTwo == "" || in.ApproverOne == in.ApproverTwo {
			return errApprovalGate
		}
		x.ApproverOne = in.ApproverOne
		x.ApproverTwo = in.ApproverTwo
		x.Status = "manual_dual_approved"
		return nil
	})
}
func (h *Handler) confirmCHP(c *gin.Context) {
	update(h, c, &CHPBalance{}, func(x *CHPBalance) error {
		*x = BalanceCHP(*x)
		if e := ConfirmCHP(*x); e != nil {
			return e
		}
		x.Confirmed = true
		x.Status = "confirmed"
		return nil
	})
}
