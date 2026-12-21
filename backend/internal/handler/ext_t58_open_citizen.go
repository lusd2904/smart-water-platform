package handler

import (
	"crypto/rand"
	"encoding/hex"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/domain/publicopen"
	"swplatform/internal/httputil"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

func init() { AddPublicRoutes(func(h *H, p *gin.RouterGroup) { h.t58OpenRegister(p) }) }

func (h *H) t58OpenRegister(p *gin.RouterGroup) {
	query := publicopen.RateLimitMiddleware(publicopen.NewSlidingLimiter(pubQueryPerMin, time.Minute), nil, "查询过于频繁，请稍后再试")
	submit := publicopen.RateLimitMiddleware(publicopen.NewSlidingLimiter(pubSubmitPerMin, time.Minute), publicopen.NewSlidingLimiter(pubGlobalPerMin, time.Minute), "提交过于频繁，请稍后再试")
	g := p.Group("/t58")
	g.GET("/tariffs", query, h.t58OpenTariffs)
	g.POST("/tariff-calc", pubBodyLimit(pubBodyMax), query, h.t58OpenTariffCalc)
	g.GET("/sec-clean", query, h.t58OpenSecClean)
	g.POST("/install/apply", pubBodyLimit(pubBodyMax), submit, h.t58OpenInstallApply)
}

type t58OpenTariffDTO struct {
	PlanCode        string  `json:"planCode"`
	PlanName        string  `json:"planName"`
	UserCategory    string  `json:"userCategory"`
	PeriodUnit      string  `json:"periodUnit"`
	Tier1LimitM3    float64 `json:"tier1LimitM3"`
	Tier2LimitM3    float64 `json:"tier2LimitM3"`
	Tier1BasePrice  float64 `json:"tier1BasePrice"`
	Tier2BasePrice  float64 `json:"tier2BasePrice"`
	Tier3BasePrice  float64 `json:"tier3BasePrice"`
	SewageFeeRate   float64 `json:"sewageFeeRate"`
	ResourceFeeRate float64 `json:"resourceFeeRate"`
	EffectiveFrom   string  `json:"effectiveFrom"`
}

func (h *H) t58OpenTariffs(c *gin.Context) {
	var rows []T48CisTariffPlan
	if err := h.DB.Where("status = ? AND (effective_from = '' OR effective_from <= ?)", "active", time.Now().Format("2006-01-02")).Order("user_category, plan_code").Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "水价方案暂不可用")
		return
	}
	out := make([]t58OpenTariffDTO, 0, len(rows))
	for _, x := range rows {
		out = append(out, t58OpenTariffDTO{x.PlanCode, x.PlanName, x.UserCategory, x.PeriodUnit, x.Tier1LimitM3, x.Tier2LimitM3, x.Tier1BasePrice, x.Tier2BasePrice, x.Tier3BasePrice, x.SewageFeeRate, x.ResourceFeeRate, x.EffectiveFrom})
	}
	resp.OK(c, out)
}

func (h *H) t58OpenTariffCalc(c *gin.Context) {
	var in struct {
		PlanCode      string  `json:"planCode"`
		UserCategory  string  `json:"userCategory"`
		VolumeM3      float64 `json:"volumeM3"`
		HouseholdSize int     `json:"householdSize"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.PlanCode = strings.TrimSpace(in.PlanCode)
	in.UserCategory = strings.TrimSpace(in.UserCategory)
	if in.PlanCode == "" && in.UserCategory == "" {
		resp.Fail(c, http.StatusBadRequest, "请选择水价方案或用水性质")
		return
	}
	if in.VolumeM3 < 0 || math.IsNaN(in.VolumeM3) || math.IsInf(in.VolumeM3, 0) || in.HouseholdSize < 0 || in.HouseholdSize > 100 {
		resp.Fail(c, http.StatusBadRequest, "用水量或家庭人口参数不正确")
		return
	}
	var plan T48CisTariffPlan
	q := h.DB.Where("status = ? AND (effective_from = '' OR effective_from <= ?)", "active", time.Now().Format("2006-01-02"))
	if in.PlanCode != "" {
		q = q.Where("plan_code = ?", in.PlanCode)
	}
	if in.UserCategory != "" {
		q = q.Where("user_category = ?", in.UserCategory)
	}
	if err := q.Order("effective_from desc, id desc").First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到有效水价方案")
		return
	}
	if in.HouseholdSize > 4 && plan.UserCategory == "resident" {
		extra := float64(in.HouseholdSize-4) * 5
		plan.Tier1LimitM3 = httputil.Round2(plan.Tier1LimitM3 + extra)
		plan.Tier2LimitM3 = httputil.Round2(plan.Tier2LimitM3 + extra)
	}
	calc := t48CisSplitTariff(plan, in.VolumeM3, 0)
	resp.OK(c, gin.H{"planCode": plan.PlanCode, "userCategory": plan.UserCategory, "volumeM3": calc.UsageM3, "householdSize": in.HouseholdSize, "tier1LimitM3": plan.Tier1LimitM3, "tier2LimitM3": plan.Tier2LimitM3, "tier1M3": calc.Tier1M3, "tier2M3": calc.Tier2M3, "tier3M3": calc.Tier3M3, "baseWaterFee": calc.BaseWaterFee, "sewageFee": calc.SewageFee, "resourceFee": calc.ResourceFee, "totalAmount": calc.TotalAmount})
}

func (h *H) t58OpenSecClean(c *gin.Context) {
	q := h.DB.Model(&T50SecCleanRecord{}).Select("t50_sec_clean_records.clean_code, t50_sec_clean_records.room_code, t50_sec_clean_records.clean_date, t50_sec_clean_records.rinse_turbidity_ntu, t50_sec_clean_records.rinse_cl_mg_l, t50_sec_clean_records.coliform_pass, t50_sec_clean_records.clean_status, t50_sec_pump_handovers.community_name").Joins("LEFT JOIN t50_sec_pump_handovers ON t50_sec_pump_handovers.room_code = t50_sec_clean_records.room_code AND t50_sec_pump_handovers.plant_id = t50_sec_clean_records.plant_id").Where("t50_sec_clean_records.clean_status IN ?", []string{"qualified", "failed"})
	if key := strings.TrimSpace(c.Query("keyword")); key != "" {
		like := "%" + key + "%"
		q = q.Where("t50_sec_pump_handovers.community_name LIKE ? OR t50_sec_clean_records.room_code LIKE ?", like, like)
	}
	rows := make([]struct {
		CleanCode         string  `json:"cleanCode"`
		RoomCode          string  `json:"roomCode"`
		CleanDate         string  `json:"cleanDate"`
		RinseTurbidityNtu float64 `json:"rinseTurbidityNtu"`
		RinseClMgL        float64 `json:"rinseClMgL"`
		ColiformPass      bool    `json:"coliformPass"`
		CleanStatus       string  `json:"cleanStatus"`
		CommunityName     string  `json:"communityName"`
	}, 0)
	if err := q.Order("t50_sec_clean_records.clean_date desc").Limit(100).Scan(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "洗消公示暂不可用")
		return
	}
	resp.OK(c, rows)
}

func (h *H) t58OpenInstallApply(c *gin.Context) {
	var in struct {
		Name            string  `json:"name"`
		Phone           string  `json:"phone"`
		Address         string  `json:"address"`
		UserCategory    string  `json:"userCategory"`
		PipeDnMm        int     `json:"pipeDnMm"`
		ExpectedFlowTpd float64 `json:"expectedFlowTpd"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Name = pubClean(in.Name, false)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Address = pubClean(in.Address, false)
	in.UserCategory = strings.TrimSpace(in.UserCategory)
	if !pubNameRe.MatchString(in.Name) || !pubPhoneRe.MatchString(in.Phone) || !pubLenOK(in.Address, 4, 255) || !pubIn([]string{"resident", "non_resident", "special", "public_welfare"}, in.UserCategory) || in.PipeDnMm < 15 || in.PipeDnMm > 300 || in.ExpectedFlowTpd <= 0 || math.IsNaN(in.ExpectedFlowTpd) || math.IsInf(in.ExpectedFlowTpd, 0) {
		resp.Fail(c, http.StatusBadRequest, "报装信息不完整或格式不正确")
		return
	}
	if !h.DB.Migrator().HasTable(&T42CisInstallApp{}) || !h.DB.Migrator().HasTable(&model.Plant{}) {
		resp.Fail(c, http.StatusServiceUnavailable, "报装服务暂不可用")
		return
	}
	var plant model.Plant
	err := h.DB.Where("status = ? AND biz_type IN ?", "active", []string{"water_supply", "wwtp"}).Order("id").First(&plant).Error
	if err != nil {
		err = h.DB.Order("id").First(&plant).Error
	}
	if err != nil {
		resp.Fail(c, http.StatusServiceUnavailable, "当前暂无可受理供水厂站")
		return
	}
	now := time.Now()
	app := T42CisInstallApp{PlantID: plant.ID, ApplicantName: in.Name, Phone: in.Phone, ProjectAddr: in.Address, CustomerType: in.UserCategory, PipeDnMm: in.PipeDnMm, ExpectedFlowTpd: in.ExpectedFlowTpd, Status: "applied", AppliedAt: &now}
	for i := 0; i < 3; i++ {
		var b [3]byte
		if _, err = rand.Read(b[:]); err != nil {
			break
		}
		app.AppCode = "T58-BZ-" + now.Format("20060102") + "-" + strings.ToUpper(hex.EncodeToString(b[:]))
		if err = h.DB.Create(&app).Error; err == nil {
			break
		}
	}
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交失败，请稍后再试")
		return
	}
	resp.OK(c, gin.H{"appCode": app.AppCode, "status": app.Status, "statusLabel": t44OpenInstallSteps[0], "phone4": in.Phone[len(in.Phone)-4:], "appliedAt": now})
}

var _ = gorm.ErrRecordNotFound
