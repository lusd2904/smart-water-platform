package energymgt

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	return db.AutoMigrate(&PumpPlan{}, &DemandRecord{}, &VPPResponse{}, &EnPIReview{})
}
func ids(c *gin.Context) []uint { v, _ := c.Get("energymgt.plant_ids"); r, _ := v.([]uint); return r }
func scope(c *gin.Context) ([]uint, bool) {
	p := ids(c)
	if s := strings.TrimSpace(c.Query("plantId")); s != "" {
		n, e := strconv.ParseUint(s, 10, 32)
		if e != nil || n == 0 || !httputil.ContainsPlant(p, uint(n)) {
			resp.Fail(c, 403, "厂站参数无效或超出数据权限范围")
			return nil, false
		}
		return []uint{uint(n)}, true
	}
	return p, true
}
func fail(c *gin.Context, s string) { resp.Fail(c, 400, s) }
func (h *Handler) Register(g *gin.RouterGroup) {
	if h.DB != nil {
		_ = EnsureSchema(h.DB)
	}
	g.GET("/pump-plans", func(c *gin.Context) {
		var r []PumpPlan
		if p, o := scope(c); o {
			httputil.ApplyPlantScope(h.DB.Model(&PumpPlan{}), "plant_id", p).Order("id desc").Find(&r)
			resp.OK(c, gin.H{"list": r})
		}
	})
	g.POST("/pump-plans", h.pump)
	g.PUT("/pump-plans/:id/publish", h.publish)
	g.GET("/demand-records", func(c *gin.Context) {
		var r []DemandRecord
		if p, o := scope(c); o {
			httputil.ApplyPlantScope(h.DB.Model(&DemandRecord{}), "plant_id", p).Order("id desc").Find(&r)
			resp.OK(c, gin.H{"list": r})
		}
	})
	g.POST("/demand-records", h.demand)
	g.PUT("/demand-records/:id/archive", h.archive)
	g.GET("/vpp-responses", func(c *gin.Context) {
		var r []VPPResponse
		if p, o := scope(c); o {
			httputil.ApplyPlantScope(h.DB.Model(&VPPResponse{}), "plant_id", p).Order("id desc").Find(&r)
			resp.OK(c, gin.H{"list": r})
		}
	})
	g.POST("/vpp-responses", h.vpp)
	g.PUT("/vpp-responses/:id/settle", h.settle)
	g.GET("/enpi-reviews", func(c *gin.Context) {
		var r []EnPIReview
		if p, o := scope(c); o {
			httputil.ApplyPlantScope(h.DB.Model(&EnPIReview{}), "plant_id", p).Order("id desc").Find(&r)
			resp.OK(c, gin.H{"list": r})
		}
	})
	g.POST("/enpi-reviews", h.enpi)
	g.PUT("/enpi-reviews/:id/approve", h.approve)
}
func (h *Handler) pump(c *gin.Context) {
	var r PumpPlan
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(ids(c), r.PlantID) {
		fail(c, "参数无效或厂站越权")
		return
	}
	if e := ValidatePump(r); e != nil {
		fail(c, e.Error())
		return
	}
	r.SavingEstimate = PumpSaving(r.PeakPrice, r.FlatPrice, r.ValleyPrice, r.PlannedVolume)
	r.Status = "已编计划"
	if h.DB.Create(&r).Error != nil {
		fail(c, "保存抽水计划失败")
		return
	}
	resp.OK(c, r)
}
func (h *Handler) publish(c *gin.Context) {
	p, o := scope(c)
	if !o {
		return
	}
	var r PumpPlan
	if httputil.ApplyPlantScope(h.DB, "plant_id", p).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "抽水计划不存在")
		return
	}
	if e := ValidatePump(r); e != nil {
		fail(c, e.Error())
		return
	}
	r.Status = "已发布"
	h.DB.Model(&r).Update("status", r.Status)
	resp.OK(c, r)
}
func (h *Handler) demand(c *gin.Context) {
	var r DemandRecord
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(ids(c), r.PlantID) {
		fail(c, "参数无效或厂站越权")
		return
	}
	rate, s, e := AssessDemand(r.ContractKW, r.MeasuredKW)
	if e != nil {
		fail(c, e.Error())
		return
	}
	r.LoadRate = rate
	r.Status = s
	if h.DB.Create(&r).Error != nil {
		fail(c, "保存需量记录失败")
		return
	}
	resp.OK(c, r)
}
func (h *Handler) archive(c *gin.Context) {
	p, o := scope(c)
	if !o {
		return
	}
	var r DemandRecord
	if httputil.ApplyPlantScope(h.DB, "plant_id", p).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "需量记录不存在")
		return
	}
	if r.Status != "normal" && strings.TrimSpace(r.PeakShaving) == "" {
		fail(c, "预警或告警状态须填写削峰措施后方可归档")
		return
	}
	r.Archived = true
	h.DB.Model(&r).Update("archived", true)
	resp.OK(c, r)
}
func (h *Handler) vpp(c *gin.Context) {
	var r VPPResponse
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(ids(c), r.PlantID) {
		fail(c, "参数无效或厂站越权")
		return
	}
	rate, amt, e := AssessVPP(r.DeclaredKW, r.DurationHours, r.SubsidyRate, r.MeasuredKW)
	if e != nil {
		fail(c, e.Error())
		return
	}
	r.AchievementRate = rate
	r.SubsidyAmount = amt
	r.Status = "待核准"
	if h.DB.Create(&r).Error != nil {
		fail(c, "保存需求响应失败")
		return
	}
	resp.OK(c, r)
}
func (h *Handler) settle(c *gin.Context) {
	p, o := scope(c)
	if !o {
		return
	}
	var r VPPResponse
	if httputil.ApplyPlantScope(h.DB, "plant_id", p).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "需求响应记录不存在")
		return
	}
	rate, amt, e := AssessVPP(r.DeclaredKW, r.DurationHours, r.SubsidyRate, r.MeasuredKW)
	if e != nil {
		fail(c, e.Error())
		return
	}
	if rate < 80 {
		fail(c, "达标率低于80%，禁止全额确认补贴")
		return
	}
	r.AchievementRate = rate
	r.SubsidyAmount = amt
	r.Status = "已结算"
	h.DB.Model(&r).Updates(map[string]any{"achievement_rate": rate, "subsidy_amount": amt, "status": r.Status})
	resp.OK(c, r)
}
func (h *Handler) enpi(c *gin.Context) {
	var r EnPIReview
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(ids(c), r.PlantID) {
		fail(c, "参数无效或厂站越权")
		return
	}
	d, e := EnPIDeviation(r.Baseline, r.Measured)
	if e != nil {
		fail(c, e.Error())
		return
	}
	if strings.TrimSpace(r.ProcessSection) == "" || (d > 0 && strings.TrimSpace(r.Cause) == "") {
		fail(c, "工艺段不能为空，超基线须填写原因分析")
		return
	}
	r.DeviationRate = d
	r.Status = "待评审"
	if d > 0 {
		r.Status = "待改进审批"
	}
	if h.DB.Create(&r).Error != nil {
		fail(c, "保存能效评审失败")
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approve(c *gin.Context) {
	p, o := scope(c)
	if !o {
		return
	}
	var r EnPIReview
	if httputil.ApplyPlantScope(h.DB, "plant_id", p).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "能效评审不存在")
		return
	}
	if r.DeviationRate > 0 && strings.TrimSpace(r.Improvement) == "" {
		fail(c, "超基线审批须填写改进措施")
		return
	}
	r.Status = "已批准"
	h.DB.Model(&r).Update("status", r.Status)
	resp.OK(c, r)
}
