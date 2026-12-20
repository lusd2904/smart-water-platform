package handler

// ext_dispatch_plan.go 厂站网调度方案库（T29-D3 / A02-3 / T3）。
//
// 覆盖五类调度方案：
//   1. pre_lower       雨前预降（前池/调蓄池预降目标水位、提前时长、放空流速）
//   2. peak_shaving    错峰开泵（峰谷时段启停与负荷调节、泵组均衡）
//   3. storage_enable  调蓄启用（启用水位、安全预留库容率、雨后放空曲线）
//   4. plant_bypass    厂内超越（超越闸门、开度、超越流量、应急消毒与环保报备约束）
//   5. intercept_ratio 截流倍数调整（目标截流倍数 n0、截流堰控制水位、闸门开度曲线）
//
// 职责边界：
//   - 方案编制、升版、会签、审批、启停在 /api/biz/order/dispatch/plans/... 办理；
//   - 驾驶舱通过 /api/drainage/dispatch/plans/... 查询方案并生成「草稿载荷」（orderDraft + simActions），
//     生成结果只返回内存载荷，不写入 dr_dispatch_orders 或 sup_dispatch_orders；
//   - 实时监测优先只读 iot_point_latest（仅 source='mqtt'、q=0 且未过期算 measured），
//     表不存在或查询异常时安全降级为 missing，不返回 500，不编造实测值。

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	t29d3PlanPreLower       = "pre_lower"
	t29d3PlanPeakShaving    = "peak_shaving"
	t29d3PlanStorageEnable  = "storage_enable"
	t29d3PlanPlantBypass    = "plant_bypass"
	t29d3PlanInterceptRatio = "intercept_ratio"

	t29d3StatusDraft         = "draft"
	t29d3StatusPendingReview = "pending_review"
	t29d3StatusCountersign   = "countersigning"
	t29d3StatusApproved      = "approved"
	t29d3StatusActive        = "active"
	t29d3StatusRejected      = "rejected"
	t29d3StatusArchived      = "archived"

	t29d3SrcMeasured  = "measured"
	t29d3SrcEstimated = "estimated"
	t29d3SrcSeed      = "seed"
	t29d3SrcMissing   = "missing"

	t29d3IotFreshness   = 15 * time.Minute
	t29d3BtnPlanEdit    = "order.plan.edit"
	t29d3BtnPlanApprove = "order.plan.approve"
)

var t29d3SchemaOnceMap sync.Map
var t29d3ErrStateChanged = errors.New("方案状态已变更，请刷新")

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29d3RegisterRoutes(a)
	})
}

func (h *H) t29d3RegisterRoutes(a *gin.RouterGroup) {
	h.t29d3Migrate()

	// 驾驶舱只读查询与草稿载荷生成（不写 dr_dispatch_orders）
	dr := a.Group("/drainage/dispatch")
	dr.GET("/plans/types", h.t29d3PlanTypes)
	dr.GET("/plans", h.t29d3PlanList)
	dr.GET("/plans/:id", h.t29d3PlanDetail)
	dr.POST("/plans/draft", h.t29d3GenerateDraft)
	dr.POST("/plans/:id/draft", h.t29d3GenerateDraftByID)

	// 业务端（/biz）方案编制、版本管理、会签与审批
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/order", bizMenuGuard("order"))
	bizR(g, http.MethodGet, "/dispatch/plans", "调度方案列表", h.t29d3PlanList)
	bizR(g, http.MethodGet, "/dispatch/plans/:id", "调度方案详情", h.t29d3PlanDetail)
	bizR(g, http.MethodPost, "/dispatch/plans", "新建调度方案", t29d3NeedBtn(t29d3BtnPlanEdit, "order.dispatch.edit"), h.t29d3PlanCreate)
	bizR(g, http.MethodPut, "/dispatch/plans/:id", "编辑调度方案", t29d3NeedBtn(t29d3BtnPlanEdit, "order.dispatch.edit"), h.t29d3PlanUpdate)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/revise", "调度方案升版", t29d3NeedBtn(t29d3BtnPlanEdit, "order.dispatch.edit"), h.t29d3PlanRevise)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/submit", "提交调度方案审批", t29d3NeedBtn(t29d3BtnPlanEdit, "order.dispatch.edit"), h.t29d3PlanSubmit)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/countersign", "调度方案会签", t29d3NeedBtn(t29d3BtnPlanApprove, "order.dispatch.edit"), h.t29d3PlanCountersign)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/approve", "调度方案审批", t29d3NeedBtn(t29d3BtnPlanApprove, "order.dispatch.edit"), h.t29d3PlanApprove)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/activate", "启用调度方案", t29d3NeedBtn(t29d3BtnPlanApprove, "order.dispatch.exec"), h.t29d3PlanActivate)
	bizR(g, http.MethodPost, "/dispatch/plans/:id/archive", "归档调度方案", t29d3NeedBtn(t29d3BtnPlanEdit, "order.dispatch.edit"), h.t29d3PlanArchive)
}

// t29d3BtnRegistered 检查按钮码是否已在 ext_biz.go bizButtons 中注册。
func t29d3BtnRegistered(code string) bool {
	for _, b := range bizButtons {
		if b.Code == code {
			return true
		}
	}
	return false
}

// t29d3NeedBtn 校验业务按钮权限：若新按钮尚未合入 ext_biz.go，admin 直接放行并回退到现有同级按钮码；
// 一旦主线程将新按钮码合入 bizButtons，即严格按新按钮码鉴权。
func t29d3NeedBtn(code, fallback string) gin.HandlerFunc {
	return func(c *gin.Context) {
		b := bizGet(c)
		if t29d3BtnRegistered(code) {
			if b.can(code) {
				c.Next()
				return
			}
			resp.Fail(c, http.StatusForbidden, "无操作权限："+bizBtnName(code))
			return
		}
		if b.admin() || b.can(code) || (fallback != "" && b.can(fallback)) {
			c.Next()
			return
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限："+code)
	}
}

// ---------------- 数据模型 ----------------

type t29d3TriggerCond struct {
	Metric    string   `json:"metric"`
	Label     string   `json:"label"`
	Op        string   `json:"op"` // gte|gt|lte|lt|eq|in
	Threshold *float64 `json:"threshold,omitempty"`
	TextValue string   `json:"textValue,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	Required  bool     `json:"required"`
}

type t29d3DrainCurvePt struct {
	Hour           int     `json:"hour"`
	TargetLevelM   float64 `json:"targetLevelM"`
	ReleaseRateM3H float64 `json:"releaseRateM3H"`
	GateOpenPct    float64 `json:"gateOpenPct"`
}

type t29d3GateCurvePt struct {
	RainMmH     float64 `json:"rainMmH"`
	LevelM      float64 `json:"levelM"`
	GateOpenPct float64 `json:"gateOpenPct"`
	N0          float64 `json:"n0"`
}

type t29d3PumpSlot struct {
	Window      string  `json:"window"`
	Period      string  `json:"period"` // valley|flat|peak
	TargetPumps int     `json:"targetPumps"`
	LoadPct     float64 `json:"loadPct"`
}

type t29d3TargetValues struct {
	TargetLevelM       *float64            `json:"targetLevelM,omitempty"`
	PreDrawMin         *int                `json:"preDrawMin,omitempty"`
	ReleaseRateM3H     *float64            `json:"releaseRateM3H,omitempty"`
	ValleyWindow       string              `json:"valleyWindow,omitempty"`
	PeakReducePct      *float64            `json:"peakReducePct,omitempty"`
	ValleyBoostPct     *float64            `json:"valleyBoostPct,omitempty"`
	PumpSchedule       []t29d3PumpSlot     `json:"pumpSchedule,omitempty"`
	EnableLevelM       *float64            `json:"enableLevelM,omitempty"`
	KeepRatePct        *float64            `json:"keepRatePct,omitempty"`
	DrainCurve         []t29d3DrainCurvePt `json:"drainCurve,omitempty"`
	PostRainDrainHours *int                `json:"postRainDrainHours,omitempty"`
	GateCode           string              `json:"gateCode,omitempty"`
	GateName           string              `json:"gateName,omitempty"`
	GateOpenPct        *float64            `json:"gateOpenPct,omitempty"`
	BypassFlowM3H      *float64            `json:"bypassFlowM3H,omitempty"`
	BypassRatioPct     *float64            `json:"bypassRatioPct,omitempty"`
	MaxBypassMin       *int                `json:"maxBypassMin,omitempty"`
	EmergencyAction    string              `json:"emergencyAction,omitempty"`
	N0Baseline         *float64            `json:"n0Baseline,omitempty"`
	N0Target           *float64            `json:"n0Target,omitempty"`
	WeirLevelM         *float64            `json:"weirLevelM,omitempty"`
	GateCurve          []t29d3GateCurvePt  `json:"gateCurve,omitempty"`
	Note               string              `json:"note,omitempty"`
}

type t29d3PlanConstraints struct {
	MaxPlantLoadPct           *float64 `json:"maxPlantLoadPct,omitempty"`
	MinRiverMarginM           *float64 `json:"minRiverMarginM,omitempty"`
	CheckRiverBacking         bool     `json:"checkRiverBacking"`
	ForbidKeyOverflow         bool     `json:"forbidKeyOverflow"`
	ForbidDryWeatherBypass    bool     `json:"forbidDryWeatherBypass"`
	RequireEmergencyDisinfect bool     `json:"requireEmergencyDisinfect"`
	RequireApprovalReport     bool     `json:"requireApprovalReport"`
}

type t29d3Plan struct {
	ID               uint                 `gorm:"primaryKey" json:"id"`
	CreatedAt        time.Time            `json:"createdAt"`
	UpdatedAt        time.Time            `json:"updatedAt"`
	Code             string               `gorm:"size:96;uniqueIndex" json:"code"`
	PlanKey          string               `gorm:"size:80;index;uniqueIndex:uk_t29d3_key_version,priority:1" json:"planKey"`
	Version          int                  `gorm:"default:1;uniqueIndex:uk_t29d3_key_version,priority:2" json:"version"`
	IsActiveVersion  bool                 `json:"isActiveVersion"`
	PlantID          uint                 `gorm:"index" json:"plantId"`
	Name             string               `gorm:"size:128" json:"name"`
	PlanType         string               `gorm:"size:32;index" json:"planType"`
	TargetType       string               `gorm:"size:24" json:"targetType"`
	TargetID         uint                 `json:"targetId"`
	TargetCode       string               `gorm:"size:48" json:"targetCode"`
	TargetName       string               `gorm:"size:128" json:"targetName"`
	TriggersJSON     string               `gorm:"column:triggers_json;type:text" json:"-"`
	TargetsJSON      string               `gorm:"column:targets_json;type:text" json:"-"`
	ConstraintsJSON  string               `gorm:"column:constraints_json;type:text" json:"-"`
	ApprovalStatus   string               `gorm:"size:24;index" json:"approvalStatus"`
	EffectiveFrom    *time.Time           `json:"effectiveFrom"`
	EffectiveTo      *time.Time           `json:"effectiveTo"`
	SeasonalRule     string               `gorm:"size:64" json:"seasonalRule"`
	CountersignDepts string               `gorm:"size:255" json:"countersignDepts"`
	CreatedBy        string               `gorm:"size:64" json:"createdBy"`
	SubmittedByID    uint                 `gorm:"default:0" json:"submittedById"`  // 0 表示历史版本提交人未知。
	LastEditedByID   uint                 `gorm:"default:0" json:"lastEditedById"` // 0 表示历史版本最近编辑人未知。
	LastEditedBy     string               `gorm:"size:64" json:"lastEditedBy"`
	UpdatedBy        string               `gorm:"size:64" json:"updatedBy"`
	ApprovedBy       string               `gorm:"size:64" json:"approvedBy"`
	ApprovedAt       *time.Time           `json:"approvedAt"`
	RejectReason     string               `gorm:"size:255" json:"rejectReason"`
	Remark           string               `gorm:"type:text" json:"remark"`
	Source           string               `gorm:"size:24" json:"source"`
	Origin           string               `gorm:"size:24" json:"origin"`
	IsDemo           bool                 `json:"isDemo"`
	AsOf             *time.Time           `json:"asOf"`
	PlantName        string               `gorm:"-" json:"plantName,omitempty"`
	PlanTypeLabel    string               `gorm:"-" json:"planTypeLabel,omitempty"`
	Triggers         []t29d3TriggerCond   `gorm:"-" json:"triggers"`
	TargetValues     t29d3TargetValues    `gorm:"-" json:"targetValues"`
	Constraints      t29d3PlanConstraints `gorm:"-" json:"constraints"`
	CountersignList  []string             `gorm:"-" json:"countersignList"`
}

func (t29d3Plan) TableName() string { return "dr_dispatch_plans" }

type t29d3PlanApproval struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	CreatedAt  time.Time `json:"createdAt"`
	PlanID     uint      `gorm:"index" json:"planId"`
	PlantID    uint      `gorm:"index" json:"plantId"`
	Version    int       `json:"version"`
	Action     string    `gorm:"size:32" json:"action"`
	Department string    `gorm:"size:64" json:"department"`
	Decision   string    `gorm:"size:16" json:"decision"`
	ActorID    uint      `json:"actorId"`
	ActorName  string    `gorm:"size:64" json:"actorName"`
	ActorRole  string    `gorm:"size:32" json:"actorRole"`
	Comment    string    `gorm:"type:text" json:"comment"`
	FromStatus string    `gorm:"size:24" json:"fromStatus"`
	ToStatus   string    `gorm:"size:24" json:"toStatus"`
}

func (t29d3PlanApproval) TableName() string { return "dr_dispatch_plan_approvals" }

// ---------------- 迁移与幂等种子 ----------------

func (h *H) t29d3Migrate() {
	if h == nil || h.DB == nil {
		return
	}
	if _, loaded := t29d3SchemaOnceMap.LoadOrStore(h.DB, true); loaded {
		return
	}
	if err := h.DB.AutoMigrate(&t29d3Plan{}, &t29d3PlanApproval{}); err != nil {
		log.Print("[dispatch-plan] migration failed")
		return
	}
	if h.DemoSeedEnabled() {
		t29d3SeedPlansIfEmpty(h.DB)
	}
}

// 请求路径只检查依赖，不迁移、不生成种子。
func t29d3EnsureDB(db *gorm.DB) error {
	if db == nil {
		return errors.New("方案库暂不可用")
	}
	if !db.Migrator().HasTable(&t29d3Plan{}) || !db.Migrator().HasTable(&t29d3PlanApproval{}) {
		return errors.New("方案库尚未初始化")
	}
	return nil
}

func t29d3F64Ptr(v float64) *float64 { return &v }
func t29d3IntPtr(v int) *int         { return &v }

func t29d3SeedPlansIfEmpty(db *gorm.DB) {
	var cnt int64
	if err := db.Model(&t29d3Plan{}).Count(&cnt).Error; err != nil || cnt > 0 {
		return
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return
	}
	var plants []model.Plant
	db.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	var stations []model.PumpStation
	if db.Migrator().HasTable(&model.PumpStation{}) {
		db.Order("id").Find(&stations)
	}
	var outfalls []model.Outfall
	if db.Migrator().HasTable(&model.Outfall{}) {
		db.Order("id").Find(&outfalls)
	}
	pumpByPlant := map[uint]model.PumpStation{}
	storByPlant := map[uint]model.PumpStation{}
	for _, s := range stations {
		if s.Kind == "storage" {
			if _, ok := storByPlant[s.PlantID]; !ok {
				storByPlant[s.PlantID] = s
			}
		} else if s.Kind == "sewage" || s.Kind == "integrated" {
			if _, ok := pumpByPlant[s.PlantID]; !ok {
				pumpByPlant[s.PlantID] = s
			}
		}
	}
	csoByPlant := map[uint]model.Outfall{}
	for _, o := range outfalls {
		if o.Kind == "cso" {
			if _, ok := csoByPlant[o.PlantID]; !ok {
				csoByPlant[o.PlantID] = o
			}
		}
	}

	now := time.Now().Truncate(time.Minute)
	effFrom := now.Add(-24 * time.Hour)
	effTo := now.Add(180 * 24 * time.Hour)
	var plans []t29d3Plan
	for _, pl := range plants {
		short := pl.ShortName
		if short == "" {
			short = pl.Name
		}

		// 1. 雨前预降
		preTargetType := "pump"
		preTargetID := uint(0)
		preTargetCode := fmt.Sprintf("PUMP-P%d", pl.ID)
		preTargetName := short + "主干提升泵站"
		if s, ok := pumpByPlant[pl.ID]; ok {
			preTargetID, preTargetCode, preTargetName = s.ID, s.Code, s.Name
		}
		preTriggers := []t29d3TriggerCond{
			{Metric: "rain6hMm", Label: "近6h累计降雨", Op: "gte", Threshold: t29d3F64Ptr(10), Unit: "mm", Required: true},
			{Metric: "forebayLevelM", Label: "前池液位", Op: "gte", Threshold: t29d3F64Ptr(2.2), Unit: "m", Required: true},
		}
		preTargets := t29d3TargetValues{
			TargetLevelM:   t29d3F64Ptr(1.4),
			PreDrawMin:     t29d3IntPtr(120),
			ReleaseRateM3H: t29d3F64Ptr(650),
			Note:           "降雨峰值到达前 2h 完成前池预降腾容",
		}
		preCons := t29d3PlanConstraints{
			MaxPlantLoadPct:   t29d3F64Ptr(90),
			MinRiverMarginM:   t29d3F64Ptr(0.15),
			CheckRiverBacking: true,
			ForbidKeyOverflow: true,
		}
		plans = append(plans, t29d3BuildSeedPlan(pl.ID, fmt.Sprintf("DP-P%d-PRE-01", pl.ID), fmt.Sprintf("key-p%d-pre", pl.ID),
			short+"暴雨前预降方案", t29d3PlanPreLower, preTargetType, preTargetID, preTargetCode, preTargetName,
			preTriggers, preTargets, preCons, t29d3StatusActive, &effFrom, &effTo, "汛期 05-01~10-15", "调度中心,生产运行部", now))

		// 2. 错峰开泵
		peakTriggers := []t29d3TriggerCond{
			{Metric: "tariffPeriod", Label: "电价时段", Op: "eq", TextValue: "peak", Required: true},
			{Metric: "rain1hMm", Label: "近1h降雨", Op: "lt", Threshold: t29d3F64Ptr(5), Unit: "mm", Required: true},
			{Metric: "forebayLevelM", Label: "前池液位", Op: "lt", Threshold: t29d3F64Ptr(3.2), Unit: "m", Required: true},
		}
		peakTargets := t29d3TargetValues{
			ValleyWindow:   "00:00-08:00",
			PeakReducePct:  t29d3F64Ptr(25),
			ValleyBoostPct: t29d3F64Ptr(20),
			PumpSchedule: []t29d3PumpSlot{
				{Window: "00:00-08:00", Period: "valley", TargetPumps: 3, LoadPct: 85},
				{Window: "08:00-11:00", Period: "peak", TargetPumps: 1, LoadPct: 50},
				{Window: "11:00-18:00", Period: "flat", TargetPumps: 2, LoadPct: 70},
				{Window: "18:00-22:00", Period: "peak", TargetPumps: 1, LoadPct: 50},
			},
			Note: "非强降雨时段按峰谷电价错峰抽升，保障管网低水位运行",
		}
		peakCons := t29d3PlanConstraints{
			MaxPlantLoadPct:   t29d3F64Ptr(85),
			ForbidKeyOverflow: true,
		}
		plans = append(plans, t29d3BuildSeedPlan(pl.ID, fmt.Sprintf("DP-P%d-PEAK-01", pl.ID), fmt.Sprintf("key-p%d-peak", pl.ID),
			short+"分时电价错峰开泵方案", t29d3PlanPeakShaving, "pump", preTargetID, preTargetCode, preTargetName,
			peakTriggers, peakTargets, peakCons, t29d3StatusApproved, &effFrom, &effTo, "全年峰谷分时", "调度中心,机电运维部", now))

		// 3. 调蓄启用
		storTargetID := uint(0)
		storTargetCode := fmt.Sprintf("STOR-P%d", pl.ID)
		storTargetName := short + "雨水调蓄池"
		if st, ok := storByPlant[pl.ID]; ok {
			storTargetID, storTargetCode, storTargetName = st.ID, st.Code, st.Name
		}
		storTriggers := []t29d3TriggerCond{
			{Metric: "pipeFullnessPct", Label: "骨干管充满度", Op: "gte", Threshold: t29d3F64Ptr(80), Unit: "%", Required: true},
			{Metric: "plantLoadPct", Label: "污水厂负荷率", Op: "gte", Threshold: t29d3F64Ptr(85), Unit: "%", Required: true},
		}
		storTargets := t29d3TargetValues{
			EnableLevelM:       t29d3F64Ptr(3.0),
			KeepRatePct:        t29d3F64Ptr(20),
			PostRainDrainHours: t29d3IntPtr(12),
			DrainCurve: []t29d3DrainCurvePt{
				{Hour: 2, TargetLevelM: 2.6, ReleaseRateM3H: 400, GateOpenPct: 45},
				{Hour: 6, TargetLevelM: 1.8, ReleaseRateM3H: 550, GateOpenPct: 65},
				{Hour: 12, TargetLevelM: 0.9, ReleaseRateM3H: 350, GateOpenPct: 80},
			},
			Note: "调蓄池削峰蓄存，雨后厂负荷降至 70% 以下按放空曲线退水",
		}
		storCons := t29d3PlanConstraints{
			MaxPlantLoadPct:   t29d3F64Ptr(80),
			MinRiverMarginM:   t29d3F64Ptr(0.1),
			CheckRiverBacking: true,
			ForbidKeyOverflow: true,
		}
		plans = append(plans, t29d3BuildSeedPlan(pl.ID, fmt.Sprintf("DP-P%d-STOR-01", pl.ID), fmt.Sprintf("key-p%d-stor", pl.ID),
			short+"调蓄启用与放空曲线方案", t29d3PlanStorageEnable, "storage", storTargetID, storTargetCode, storTargetName,
			storTriggers, storTargets, storCons, t29d3StatusActive, &effFrom, &effTo, "汛期全天候", "调度中心,管网运维部", now))

		// 4. 厂内超越
		bypassTriggers := []t29d3TriggerCond{
			{Metric: "plantLoadPct", Label: "厂进水负荷率", Op: "gte", Threshold: t29d3F64Ptr(115), Unit: "%", Required: true},
			{Metric: "storageFillRatePct", Label: "调蓄库容占用率", Op: "gte", Threshold: t29d3F64Ptr(90), Unit: "%", Required: true},
		}
		bypassFlow := math.Max(150, math.Round(pl.Capacity*10000/24*0.20))
		bypassTargets := t29d3TargetValues{
			GateCode:        fmt.Sprintf("BYP-G-%d", pl.ID),
			GateName:        short + "沉砂池后应急超越闸",
			GateOpenPct:     t29d3F64Ptr(35),
			BypassFlowM3H:   t29d3F64Ptr(bypassFlow),
			BypassRatioPct:  t29d3F64Ptr(20),
			MaxBypassMin:    t29d3IntPtr(90),
			EmergencyAction: "超越支路同步投加次氯酸钠应急消毒并留存水质采样记录，同步向生态环境局报备",
			Note:            "仅限极端暴雨超负荷且调蓄满容时短时启用，禁止旱天超越",
		}
		bypassCons := t29d3PlanConstraints{
			MinRiverMarginM:           t29d3F64Ptr(0.05),
			CheckRiverBacking:         true,
			ForbidDryWeatherBypass:    true,
			RequireEmergencyDisinfect: true,
			RequireApprovalReport:     true,
		}
		plans = append(plans, t29d3BuildSeedPlan(pl.ID, fmt.Sprintf("DP-P%d-BYP-01", pl.ID), fmt.Sprintf("key-p%d-bypass", pl.ID),
			short+"暴雨超负荷厂内超越方案", t29d3PlanPlantBypass, "plant", pl.ID, fmt.Sprintf("PL-%d", pl.ID), pl.Name,
			bypassTriggers, bypassTargets, bypassCons, t29d3StatusPendingReview, &effFrom, &effTo, "汛期应急", "调度中心,生产运行部,安全环保部", now))

		// 5. 截流倍数调整
		csoTargetType := "cso"
		csoTargetID := uint(0)
		csoTargetCode := fmt.Sprintf("CSO-P%d", pl.ID)
		csoTargetName := short + "合流制截流井"
		if cso, ok := csoByPlant[pl.ID]; ok {
			csoTargetID, csoTargetCode = cso.ID, cso.Code
			if strings.TrimSpace(cso.River) != "" {
				csoTargetName = fmt.Sprintf("%s(%s·%s)", short+"合流制截流井", cso.Code, cso.River)
			} else {
				csoTargetName = fmt.Sprintf("%s(%s)", short+"合流制截流井", cso.Code)
			}
		}
		n0Triggers := []t29d3TriggerCond{
			{Metric: "rain1hMm", Label: "近1h降雨", Op: "gte", Threshold: t29d3F64Ptr(10), Unit: "mm", Required: true},
			{Metric: "csoLevelM", Label: "截流井液位", Op: "gte", Threshold: t29d3F64Ptr(2.5), Unit: "m", Required: true},
		}
		n0Targets := t29d3TargetValues{
			GateCode:   fmt.Sprintf("CSO-G-%d", pl.ID),
			GateName:   csoTargetName + "截流闸",
			N0Baseline: t29d3F64Ptr(2.0),
			N0Target:   t29d3F64Ptr(3.0),
			WeirLevelM: t29d3F64Ptr(2.8),
			GateCurve: []t29d3GateCurvePt{
				{RainMmH: 5, LevelM: 2.0, GateOpenPct: 85, N0: 3.0},
				{RainMmH: 15, LevelM: 2.6, GateOpenPct: 60, N0: 2.5},
				{RainMmH: 30, LevelM: 3.2, GateOpenPct: 35, N0: 1.8},
			},
			Note: "按 GB 50014 随降雨强度与厂负荷动态调节截流井闸门开度及 n0，防初雨直排与厂端超载",
		}
		n0Cons := t29d3PlanConstraints{
			MaxPlantLoadPct:   t29d3F64Ptr(95),
			MinRiverMarginM:   t29d3F64Ptr(0.1),
			CheckRiverBacking: true,
			ForbidKeyOverflow: true,
		}
		plans = append(plans, t29d3BuildSeedPlan(pl.ID, fmt.Sprintf("DP-P%d-N0-01", pl.ID), fmt.Sprintf("key-p%d-n0", pl.ID),
			short+"截流倍数(n0)与闸门开度调节方案", t29d3PlanInterceptRatio, csoTargetType, csoTargetID, csoTargetCode, csoTargetName,
			n0Triggers, n0Targets, n0Cons, t29d3StatusActive, &effFrom, &effTo, "汛期合流控制", "调度中心,管网运维部", now))
	}
	if len(plans) > 0 {
		db.CreateInBatches(&plans, 100)
	}
}

func t29d3BuildSeedPlan(plantID uint, code, planKey, name, planType, targetType string, targetID uint, targetCode, targetName string,
	triggers []t29d3TriggerCond, targets t29d3TargetValues, cons t29d3PlanConstraints,
	status string, effFrom, effTo *time.Time, seasonal, depts string, now time.Time) t29d3Plan {
	tj, _ := json.Marshal(triggers)
	vj, _ := json.Marshal(targets)
	cj, _ := json.Marshal(cons)
	p := t29d3Plan{
		Code:             code,
		PlanKey:          planKey,
		Version:          1,
		IsActiveVersion:  status == t29d3StatusActive,
		PlantID:          plantID,
		Name:             name,
		PlanType:         planType,
		TargetType:       targetType,
		TargetID:         targetID,
		TargetCode:       targetCode,
		TargetName:       targetName,
		TriggersJSON:     string(tj),
		TargetsJSON:      string(vj),
		ConstraintsJSON:  string(cj),
		ApprovalStatus:   status,
		EffectiveFrom:    effFrom,
		EffectiveTo:      effTo,
		SeasonalRule:     seasonal,
		CountersignDepts: depts,
		CreatedBy:        "系统预置模板",
		UpdatedBy:        "系统预置模板",
		Source:           t29d3SrcSeed,
		Origin:           "template",
		IsDemo:           true,
		AsOf:             &now,
	}
	if status == t29d3StatusApproved || status == t29d3StatusActive {
		p.ApprovedBy = "调度审核组"
		p.ApprovedAt = &now
	}
	return p
}

// ---------------- 纯逻辑与校验函数 ----------------

type t29d3PlanTypeMeta struct {
	Type          string   `json:"type"`
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	TargetTypes   []string `json:"targetTypes"`
	KeyMetrics    []string `json:"keyMetrics"`
	RequiredNotes string   `json:"requiredNotes"`
}

func t29d3PlanTypeCatalog() []t29d3PlanTypeMeta {
	return []t29d3PlanTypeMeta{
		{
			Type: t29d3PlanPreLower, Label: "雨前预降",
			Description:   "根据降雨预报与前池/调蓄池液位，在雨峰到来前降低水位腾出调蓄容积。",
			TargetTypes:   []string{"pump", "storage"},
			KeyMetrics:    []string{"rain6hMm", "forebayLevelM", "riverMarginM"},
			RequiredNotes: "需指定目标液位 targetLevelM (0~6m) 或预降时长 preDrawMin",
		},
		{
			Type: t29d3PlanPeakShaving, Label: "错峰开泵",
			Description:   "在非强降雨时段结合分时电价与前池余量，错峰调整泵组运行台数与频次。",
			TargetTypes:   []string{"pump"},
			KeyMetrics:    []string{"tariffPeriod", "rain1hMm", "forebayLevelM", "plantLoadPct"},
			RequiredNotes: "需指定谷段窗口 valleyWindow、峰段减载比例 peakReducePct 或时段开泵表 pumpSchedule",
		},
		{
			Type: t29d3PlanStorageEnable, Label: "调蓄启用",
			Description:   "管网高充满度或厂高负荷时启用调蓄池削峰，雨后按放空曲线有序退水并保留安全余量。",
			TargetTypes:   []string{"storage"},
			KeyMetrics:    []string{"pipeFullnessPct", "plantLoadPct", "storageFillRatePct"},
			RequiredNotes: "需指定启用水位 enableLevelM、预留库容率 keepRatePct 与放空曲线 drainCurve",
		},
		{
			Type: t29d3PlanPlantBypass, Label: "厂内超越",
			Description:   "极端暴雨超负荷且调蓄饱和时，按审批与环保报备约束开启超越闸门并同步应急消毒。",
			TargetTypes:   []string{"plant"},
			KeyMetrics:    []string{"plantLoadPct", "storageFillRatePct", "rain1hMm", "riverMarginM"},
			RequiredNotes: "需指定超越闸门 gateCode/gateName、闸门开度 gateOpenPct 及超越流量/比例，严禁旱天超越",
		},
		{
			Type: t29d3PlanInterceptRatio, Label: "截流倍数调整",
			Description:   "依据 GB 50014 动态调节合流制截流井截流倍数 n0 与闸门开度曲线，平衡溢流与进厂负荷。",
			TargetTypes:   []string{"cso", "outfall", "zone"},
			KeyMetrics:    []string{"rain1hMm", "csoLevelM", "plantLoadPct", "riverMarginM"},
			RequiredNotes: "需指定目标截流倍数 n0Target (1~10) 与闸门开度曲线 gateCurve",
		},
	}
}

func t29d3PlanTypeLabel(pt string) string {
	for _, m := range t29d3PlanTypeCatalog() {
		if m.Type == pt {
			return m.Label
		}
	}
	return pt
}

func t29d3ValidPlanType(pt string) bool {
	for _, m := range t29d3PlanTypeCatalog() {
		if m.Type == pt {
			return true
		}
	}
	return false
}

// t29d3CalcInterceptRatio 按 GB 50014 计算截流倍数 n0 = (截流能力 - 旱流污水) / 旱流污水。
func t29d3CalcInterceptRatio(interceptCapM3H, dryFlowM3H float64) (*float64, bool) {
	if dryFlowM3H <= 0 || interceptCapM3H < dryFlowM3H {
		return nil, false
	}
	n0 := math.Round(((interceptCapM3H-dryFlowM3H)/dryFlowM3H)*100) / 100
	return &n0, true
}

// t29d3EvalGateCurve 根据当前雨强与液位从截流闸门曲线挑选或插值目标开度与 n0。
func t29d3EvalGateCurve(curve []t29d3GateCurvePt, rainMmH, levelM *float64) (gateOpenPct *float64, n0 *float64) {
	if len(curve) == 0 || (rainMmH == nil && levelM == nil) {
		return nil, nil
	}
	pts := append([]t29d3GateCurvePt(nil), curve...)
	sort.Slice(pts, func(i, j int) bool { return pts[i].RainMmH < pts[j].RainMmH })
	if rainMmH == nil {
		mid := pts[0]
		if levelM != nil {
			best := pts[0]
			bestDist := math.Abs(pts[0].LevelM - *levelM)
			for _, p := range pts[1:] {
				if d := math.Abs(p.LevelM - *levelM); d < bestDist {
					best, bestDist = p, d
				}
			}
			mid = best
		}
		g, r := mid.GateOpenPct, mid.N0
		return &g, &r
	}
	r := *rainMmH
	if r <= pts[0].RainMmH {
		g, n := pts[0].GateOpenPct, pts[0].N0
		return &g, &n
	}
	last := pts[len(pts)-1]
	if r >= last.RainMmH {
		g, n := last.GateOpenPct, last.N0
		return &g, &n
	}
	for i := 1; i < len(pts); i++ {
		if r <= pts[i].RainMmH {
			span := pts[i].RainMmH - pts[i-1].RainMmH
			ratio := 0.0
			if span > 0 {
				ratio = (r - pts[i-1].RainMmH) / span
			}
			g := math.Round((pts[i-1].GateOpenPct+ratio*(pts[i].GateOpenPct-pts[i-1].GateOpenPct))*10) / 10
			n := math.Round((pts[i-1].N0+ratio*(pts[i].N0-pts[i-1].N0))*100) / 100
			return &g, &n
		}
	}
	return nil, nil
}

func t29d3HydratePlan(p *t29d3Plan, plantNames map[uint]string) {
	if p == nil {
		return
	}
	p.PlantName = plantNames[p.PlantID]
	p.PlanTypeLabel = t29d3PlanTypeLabel(p.PlanType)
	p.Triggers = []t29d3TriggerCond{}
	if strings.TrimSpace(p.TriggersJSON) != "" {
		_ = json.Unmarshal([]byte(p.TriggersJSON), &p.Triggers)
	}
	p.TargetValues = t29d3TargetValues{}
	if strings.TrimSpace(p.TargetsJSON) != "" {
		_ = json.Unmarshal([]byte(p.TargetsJSON), &p.TargetValues)
	}
	p.Constraints = t29d3PlanConstraints{}
	if strings.TrimSpace(p.ConstraintsJSON) != "" {
		_ = json.Unmarshal([]byte(p.ConstraintsJSON), &p.Constraints)
	}
	p.CountersignList = t29d3SplitDepts(p.CountersignDepts)
}

func t29d3SplitDepts(raw string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func t29d3ValidatePlanPayload(planType, targetType string, triggers []t29d3TriggerCond, tv t29d3TargetValues, cons t29d3PlanConstraints) error {
	if !t29d3ValidPlanType(planType) {
		return fmt.Errorf("不支持的方案类型: %s", planType)
	}
	if len(triggers) == 0 {
		return fmt.Errorf("至少配置一条触发条件")
	}
	finiteRange := func(name string, v *float64, lo, hi float64) error {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < lo || *v > hi) {
			return fmt.Errorf("%s 超出允许范围", name)
		}
		return nil
	}
	for _, field := range []struct {
		name   string
		v      *float64
		lo, hi float64
	}{
		{"目标液位", tv.TargetLevelM, 0, 1000}, {"放空流量", tv.ReleaseRateM3H, 0, 1e9},
		{"峰段减载", tv.PeakReducePct, 0, 100}, {"谷段增载", tv.ValleyBoostPct, 0, 100},
		{"调蓄启用液位", tv.EnableLevelM, 0, 1000}, {"预留库容", tv.KeepRatePct, 0, 100},
		{"闸门开度", tv.GateOpenPct, 0, 100}, {"超越流量", tv.BypassFlowM3H, 0, 1e9},
		{"超越比例", tv.BypassRatioPct, 0, 100}, {"基准截流倍数", tv.N0Baseline, 0, 10},
		{"目标截流倍数", tv.N0Target, 0, 10}, {"堰控制水位", tv.WeirLevelM, 0, 1000},
		{"厂负荷上限", cons.MaxPlantLoadPct, 0, 1000}, {"河道安全余量", cons.MinRiverMarginM, 0, 1000},
	} {
		if err := finiteRange(field.name, field.v, field.lo, field.hi); err != nil {
			return err
		}
	}
	for _, v := range []*int{tv.PreDrawMin, tv.PostRainDrainHours, tv.MaxBypassMin} {
		if v != nil && *v <= 0 {
			return errors.New("配置时长必须大于 0")
		}
	}
	lastHour := -1
	for _, point := range tv.DrainCurve {
		if point.Hour <= lastHour || point.TargetLevelM < 0 || point.ReleaseRateM3H < 0 || point.GateOpenPct < 0 || point.GateOpenPct > 100 {
			return errors.New("放空曲线时序或目标值无效")
		}
		lastHour = point.Hour
	}
	seenRain := map[float64]bool{}
	for _, point := range tv.GateCurve {
		if point.RainMmH < 0 || seenRain[point.RainMmH] || point.LevelM < 0 || point.GateOpenPct < 0 || point.GateOpenPct > 100 || point.N0 < 1 || point.N0 > 10 {
			return errors.New("闸门曲线目标值无效或雨强重复")
		}
		seenRain[point.RainMmH] = true
	}
	for _, slot := range tv.PumpSchedule {
		if slot.Window == "" || slot.TargetPumps < 0 || slot.LoadPct < 0 || slot.LoadPct > 100 {
			return errors.New("错峰开泵时段或目标值无效")
		}
	}
	for _, tr := range triggers {
		if strings.TrimSpace(tr.Metric) == "" {
			return fmt.Errorf("触发条件缺少指标 metric")
		}
		switch tr.Op {
		case "gte", "gt", "lte", "lt", "eq", "in":
		default:
			return fmt.Errorf("触发条件 %s 操作符无效", tr.Metric)
		}
		if tr.Threshold != nil && (math.IsNaN(*tr.Threshold) || math.IsInf(*tr.Threshold, 0)) {
			return errors.New("触发阈值须为有限数")
		}
		if tr.TextValue != "" && tr.Op != "eq" && tr.Op != "in" {
			return errors.New("文本触发条件仅支持 eq 或 in")
		}
		if tr.Op == "in" && strings.TrimSpace(tr.TextValue) == "" {
			return errors.New("in 条件须指定文本候选值")
		}
		if tr.Threshold == nil && strings.TrimSpace(tr.TextValue) == "" {
			return fmt.Errorf("触发条件 %s 缺少阈值", tr.Metric)
		}
	}
	switch planType {
	case t29d3PlanPreLower:
		if targetType != "" && targetType != "pump" && targetType != "storage" {
			return fmt.Errorf("雨前预降对象类型须为 pump 或 storage")
		}
		if tv.TargetLevelM == nil && tv.PreDrawMin == nil {
			return fmt.Errorf("雨前预降必须配置目标液位 targetLevelM 或提前时长 preDrawMin")
		}
		if tv.TargetLevelM != nil && (*tv.TargetLevelM <= 0 || *tv.TargetLevelM > 6.0) {
			return fmt.Errorf("雨前预降目标液位须在 (0, 6.0] m 范围内")
		}
	case t29d3PlanPeakShaving:
		if targetType != "" && targetType != "pump" {
			return fmt.Errorf("错峰开泵对象类型须为 pump")
		}
		if tv.PeakReducePct == nil && len(tv.PumpSchedule) == 0 {
			return fmt.Errorf("错峰开泵必须配置 peakReducePct 或时段开泵表 pumpSchedule")
		}
		if tv.PeakReducePct != nil && (*tv.PeakReducePct <= 0 || *tv.PeakReducePct > 60) {
			return fmt.Errorf("错峰峰段降载比例须在 (0, 60]%% 范围内")
		}
	case t29d3PlanStorageEnable:
		if targetType != "" && targetType != "storage" {
			return fmt.Errorf("调蓄启用对象类型须为 storage")
		}
		if tv.EnableLevelM == nil || *tv.EnableLevelM <= 0 {
			return fmt.Errorf("调蓄启用必须配置大于 0 的启用水位 enableLevelM")
		}
		if tv.KeepRatePct == nil {
			return errors.New("调蓄启用必须配置安全预留库容率 keepRatePct")
		}
		if tv.KeepRatePct != nil && (*tv.KeepRatePct < 0 || *tv.KeepRatePct > 50) {
			return fmt.Errorf("调蓄预留库容率须在 [0, 50]%% 范围内")
		}
		if len(tv.DrainCurve) == 0 {
			return fmt.Errorf("调蓄启用必须配置放空曲线 drainCurve")
		}
	case t29d3PlanPlantBypass:
		if targetType != "" && targetType != "plant" {
			return fmt.Errorf("厂内超越对象类型须为 plant")
		}
		if strings.TrimSpace(tv.GateCode) == "" && strings.TrimSpace(tv.GateName) == "" {
			return fmt.Errorf("厂内超越必须指定超越闸门 gateCode 或 gateName")
		}
		if tv.GateOpenPct == nil || *tv.GateOpenPct <= 0 || *tv.GateOpenPct > 100 {
			return fmt.Errorf("厂内超越闸门开度须在 (0, 100]%% 范围内")
		}
		if tv.BypassFlowM3H == nil && tv.BypassRatioPct == nil {
			return fmt.Errorf("厂内超越必须指定超越流量 bypassFlowM3H 或超越比例 bypassRatioPct")
		}
		if !cons.ForbidDryWeatherBypass {
			return fmt.Errorf("厂内超越必须启用旱天禁越约束 forbidDryWeatherBypass")
		}
		if !cons.RequireEmergencyDisinfect || !cons.RequireApprovalReport {
			return errors.New("厂内超越必须要求应急消毒与环保报备")
		}
	case t29d3PlanInterceptRatio:
		if targetType != "" && targetType != "cso" && targetType != "outfall" && targetType != "zone" {
			return fmt.Errorf("截流倍数调整对象类型须为 cso、outfall 或 zone")
		}
		if tv.N0Target == nil || *tv.N0Target < 1.0 || *tv.N0Target > 10.0 {
			return fmt.Errorf("截流倍数目标值 n0Target 须在 [1.0, 10.0] 范围内")
		}
		if len(tv.GateCurve) == 0 {
			return fmt.Errorf("截流倍数调整必须配置闸门开度曲线 gateCurve")
		}
	}
	return nil
}

// ---------------- HTTP 接口：查询与元数据 ----------------

func (h *H) t29d3PlanTypes(c *gin.Context) {
	resp.OK(c, t29d3PlanTypeCatalog())
}

func (h *H) t29d3PlanList(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	q := h.DB.Model(&t29d3Plan{}).Where("plant_id IN ?", ids)
	if v := strings.TrimSpace(c.Query("plantId")); v != "" {
		pid, err := strconv.ParseUint(v, 10, 64)
		if err != nil || !t29d3HasPlant(ids, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站方案")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if pt := strings.TrimSpace(c.Query("planType")); pt != "" {
		q = q.Where("plan_type = ?", pt)
	}
	if st := strings.TrimSpace(c.Query("approvalStatus")); st != "" {
		q = q.Where("approval_status = ?", st)
	}
	if c.Query("activeOnly") == "true" {
		q = q.Where("approval_status = ? AND is_active_version = ?", t29d3StatusActive, true)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(name LIKE ? OR code LIKE ? OR target_name LIKE ?)", like, like, like)
	}
	var rows []t29d3Plan
	if err := q.Order("plant_id asc, plan_type asc, version desc, id desc").Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	names := h.plantNames(ids)
	for i := range rows {
		t29d3HydratePlan(&rows[i], names)
	}
	resp.OK(c, gin.H{
		"list":  rows,
		"total": len(rows),
		"types": t29d3PlanTypeCatalog(),
	})
}

func (h *H) t29d3PlanDetail(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	names := h.plantNames(ids)
	t29d3HydratePlan(&plan, names)

	var versions []t29d3Plan
	h.DB.Where("plan_key = ? AND plant_id IN ?", plan.PlanKey, ids).Order("version desc, id desc").Find(&versions)
	for i := range versions {
		t29d3HydratePlan(&versions[i], names)
	}
	var approvals []t29d3PlanApproval
	h.DB.Where("plan_id = ? AND plant_id IN ?", plan.ID, ids).Order("id asc").Find(&approvals)
	resp.OK(c, gin.H{
		"plan":      plan,
		"versions":  versions,
		"approvals": approvals,
	})
}

// ---------------- HTTP 接口：/biz 编制、升版、会签、审批、启停 ----------------

type t29d3PlanWriteReq struct {
	PlantID          uint                 `json:"plantId"`
	Name             string               `json:"name"`
	PlanType         string               `json:"planType"`
	TargetType       string               `json:"targetType"`
	TargetID         uint                 `json:"targetId"`
	TargetCode       string               `json:"targetCode"`
	TargetName       string               `json:"targetName"`
	Triggers         []t29d3TriggerCond   `json:"triggers"`
	TargetValues     t29d3TargetValues    `json:"targetValues"`
	Constraints      t29d3PlanConstraints `json:"constraints"`
	EffectiveFrom    *time.Time           `json:"effectiveFrom"`
	EffectiveTo      *time.Time           `json:"effectiveTo"`
	SeasonalRule     string               `json:"seasonalRule"`
	CountersignDepts []string             `json:"countersignDepts"`
	Remark           string               `json:"remark"`
}

func t29d3DefaultTargetType(planType string) string {
	switch planType {
	case t29d3PlanPreLower, t29d3PlanPeakShaving:
		return "pump"
	case t29d3PlanStorageEnable:
		return "storage"
	case t29d3PlanPlantBypass:
		return "plant"
	case t29d3PlanInterceptRatio:
		return "cso"
	default:
		return "pump"
	}
}

func t29d3ValidateTarget(db *gorm.DB, plantID uint, targetType string, targetID uint) error {
	if targetID == 0 {
		return nil
	} // 无资产 ID 的演示模板可编制，返回时保留 isDemo 标识。
	var count int64
	var q *gorm.DB
	switch targetType {
	case "plant":
		q = db.Model(&model.Plant{}).Where("id = ?", plantID)
	case "pump":
		q = db.Model(&model.PumpStation{}).Where("plant_id = ? AND kind <> ?", plantID, "storage")
	case "storage":
		q = db.Model(&model.PumpStation{}).Where("plant_id = ? AND kind = ?", plantID, "storage")
	case "cso":
		q = db.Model(&model.Outfall{}).Where("plant_id = ? AND kind = ?", plantID, "cso")
	case "outfall":
		q = db.Model(&model.Outfall{}).Where("plant_id = ?", plantID)
	case "zone":
		q = db.Model(&model.DrainZone{}).Where("plant_id = ?", plantID)
	default:
		return errors.New("不支持的方案对象类型")
	}
	if err := q.Where("id = ?", targetID).Count(&count).Error; err != nil || count != 1 {
		return errors.New("方案对象不在所属厂站范围内或对象类型不符")
	}
	return nil
}

func (h *H) t29d3PlanCreate(c *gin.Context) {
	if err := t29d3EnsureDB(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	var in t29d3PlanWriteReq
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	ids := mw.Get(c).PlantIDs
	if in.PlantID == 0 || !t29d3HasPlant(ids, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "所属水厂不在权限范围内")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, http.StatusBadRequest, "方案名称不能为空")
		return
	}
	targetType := strings.TrimSpace(in.TargetType)
	if targetType == "" {
		targetType = t29d3DefaultTargetType(in.PlanType)
	}
	if err := t29d3ValidatePlanPayload(in.PlanType, targetType, in.Triggers, in.TargetValues, in.Constraints); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := t29d3ValidateTarget(h.DB, in.PlantID, targetType, in.TargetID); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if in.EffectiveFrom != nil && in.EffectiveTo != nil && !in.EffectiveTo.After(*in.EffectiveFrom) {
		resp.Fail(c, http.StatusBadRequest, "生效结束时间必须晚于开始时间")
		return
	}
	now := time.Now()
	actor := t29d3Actor(h, c)
	tj, _ := json.Marshal(in.Triggers)
	vj, _ := json.Marshal(in.TargetValues)
	cj, _ := json.Marshal(in.Constraints)
	depts := strings.Join(t29d3SplitDepts(strings.Join(in.CountersignDepts, ",")), ",")
	planKey := fmt.Sprintf("key-p%d-%s-%d", in.PlantID, in.PlanType, now.UnixNano())
	code := fmt.Sprintf("DP-P%d-%s-%d", in.PlantID, strings.ToUpper(in.PlanType[:3]), now.UnixNano())

	plan := t29d3Plan{
		Code:             code,
		PlanKey:          planKey,
		Version:          1,
		IsActiveVersion:  false,
		PlantID:          in.PlantID,
		Name:             strings.TrimSpace(in.Name),
		PlanType:         in.PlanType,
		TargetType:       targetType,
		TargetID:         in.TargetID,
		TargetCode:       strings.TrimSpace(in.TargetCode),
		TargetName:       strings.TrimSpace(in.TargetName),
		TriggersJSON:     string(tj),
		TargetsJSON:      string(vj),
		ConstraintsJSON:  string(cj),
		ApprovalStatus:   t29d3StatusDraft,
		EffectiveFrom:    in.EffectiveFrom,
		EffectiveTo:      in.EffectiveTo,
		SeasonalRule:     strings.TrimSpace(in.SeasonalRule),
		CountersignDepts: depts,
		CreatedBy:        actor.name,
		LastEditedByID:   actor.id,
		LastEditedBy:     actor.name,
		UpdatedBy:        actor.name,
		Remark:           strings.TrimSpace(in.Remark),
		Source:           t29d3SrcSeed,
		Origin:           "operator",
		IsDemo:           false,
		AsOf:             &now,
	}
	if err := t29d3CreatePlanEvent(h.DB, &plan, "create", "create", actor, "创建调度方案草稿", "", t29d3StatusDraft); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

func (h *H) t29d3PlanUpdate(c *gin.Context) {
	if err := t29d3EnsureDB(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if plan.ApprovalStatus != t29d3StatusDraft && plan.ApprovalStatus != t29d3StatusRejected {
		resp.Fail(c, http.StatusBadRequest, "仅草稿或已驳回状态的方案可直接编辑，已审批方案请先升版")
		return
	}
	var in t29d3PlanWriteReq
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	planType := plan.PlanType
	if strings.TrimSpace(in.PlanType) != "" {
		planType = strings.TrimSpace(in.PlanType)
	}
	targetType := strings.TrimSpace(in.TargetType)
	if targetType == "" {
		targetType = plan.TargetType
	}
	if err := t29d3ValidatePlanPayload(planType, targetType, in.Triggers, in.TargetValues, in.Constraints); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if in.PlantID != 0 && in.PlantID != plan.PlantID {
		resp.Fail(c, http.StatusBadRequest, "编辑不能变更方案所属厂站")
		return
	}
	if err := t29d3ValidateTarget(h.DB, plan.PlantID, targetType, in.TargetID); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if in.EffectiveFrom != nil && in.EffectiveTo != nil && !in.EffectiveTo.After(*in.EffectiveFrom) {
		resp.Fail(c, http.StatusBadRequest, "生效结束时间必须晚于开始时间")
		return
	}
	now := time.Now()
	actor := t29d3Actor(h, c)
	tj, _ := json.Marshal(in.Triggers)
	vj, _ := json.Marshal(in.TargetValues)
	cj, _ := json.Marshal(in.Constraints)
	updates := map[string]any{
		"name":              t29d3FirstNonEmpty(strings.TrimSpace(in.Name), plan.Name),
		"plan_type":         planType,
		"target_type":       targetType,
		"target_id":         in.TargetID,
		"target_code":       strings.TrimSpace(in.TargetCode),
		"target_name":       strings.TrimSpace(in.TargetName),
		"triggers_json":     string(tj),
		"targets_json":      string(vj),
		"constraints_json":  string(cj),
		"effective_from":    in.EffectiveFrom,
		"effective_to":      in.EffectiveTo,
		"seasonal_rule":     strings.TrimSpace(in.SeasonalRule),
		"countersign_depts": strings.Join(t29d3SplitDepts(strings.Join(in.CountersignDepts, ",")), ","),
		"approval_status":   t29d3StatusDraft,
		"reject_reason":     "",
		"last_edited_by_id": actor.id,
		"last_edited_by":    actor.name,
		"updated_by":        actor.name,
		"source":            t29d3SrcSeed,
		"origin":            "operator",
		"is_demo":           false,
		"as_of":             &now,
	}
	if strings.TrimSpace(in.Remark) != "" {
		updates["remark"] = strings.TrimSpace(in.Remark)
	}
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		updates["approved_by"] = ""
		updates["approved_at"] = nil
		return t29d3ChangePlanEvent(tx, current, updates, "update", "", "update", actor, "更新调度方案草稿")
	})
	if t29d3MutationFailed(c, err) {
		return
	}

	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

func (h *H) t29d3PlanRevise(c *gin.Context) {
	if err := t29d3EnsureDB(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ids := mw.Get(c).PlantIDs
	var base t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&base).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	now := time.Now()
	actor := t29d3Actor(h, c)
	rev := t29d3Plan{
		PlanKey: base.PlanKey, PlantID: base.PlantID, Name: base.Name, PlanType: base.PlanType,
		TargetType: base.TargetType, TargetID: base.TargetID, TargetCode: base.TargetCode, TargetName: base.TargetName,
		TriggersJSON: base.TriggersJSON, TargetsJSON: base.TargetsJSON, ConstraintsJSON: base.ConstraintsJSON,
		ApprovalStatus: t29d3StatusDraft, EffectiveFrom: base.EffectiveFrom, EffectiveTo: base.EffectiveTo,
		SeasonalRule: base.SeasonalRule, CountersignDepts: base.CountersignDepts,
		CreatedBy: actor.name, LastEditedByID: actor.id, LastEditedBy: actor.name, UpdatedBy: actor.name, Remark: base.Remark,
		Source: base.Source, Origin: base.Origin, IsDemo: base.IsDemo, AsOf: &now,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var current t29d3Plan
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id IN ?", base.ID, ids).First(&current).Error; err != nil {
			return err
		}
		if !current.UpdatedAt.Equal(base.UpdatedAt) {
			return t29d3ErrStateChanged
		}
		var maxVer int
		if err := tx.Model(&t29d3Plan{}).Where("plant_id = ? AND plan_key = ?", current.PlantID, current.PlanKey).Select("COALESCE(MAX(version), 1)").Scan(&maxVer).Error; err != nil {
			return err
		}
		rev.Version = maxVer + 1
		codeBase := strings.Split(current.Code, "-V")[0]
		rev.Code = fmt.Sprintf("%s-V%d", codeBase, rev.Version)
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		if err := t29d3LogApproval(tx, &rev, "revise", "", "create", actor, fmt.Sprintf("基于 V%d 升版创建 V%d", current.Version, rev.Version), current.ApprovalStatus, t29d3StatusDraft); err != nil {
			return err
		}
		return nil
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&rev, h.plantNames(ids))
	resp.OK(c, rev)
}

// t29d3WithPlanTx 串行化同一方案的操作；读取时的状态或内容已变更则拒绝旧请求。
// 状态、会签意见、审批轨迹、当前生效版本始终在同一事务提交。
func t29d3WithPlanTx(db *gorm.DB, plan *t29d3Plan, fn func(*gorm.DB, *t29d3Plan) error) error {
	var saved t29d3Plan
	err := db.Transaction(func(tx *gorm.DB) error {
		var current t29d3Plan
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", plan.ID, plan.PlantID).First(&current).Error; err != nil {
			return err
		}
		if current.ApprovalStatus != plan.ApprovalStatus || !current.UpdatedAt.Equal(plan.UpdatedAt) {
			return t29d3ErrStateChanged
		}
		if err := fn(tx, &current); err != nil {
			return err
		}
		return tx.Where("id = ? AND plant_id = ?", plan.ID, plan.PlantID).First(&saved).Error
	})
	if err == nil {
		*plan = saved
	}
	return err
}

func t29d3CreatePlanEvent(db *gorm.DB, plan *t29d3Plan, action, decision string, actor t29d3ActorInfo, comment, from, to string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(plan).Error; err != nil {
			return err
		}
		return t29d3LogApproval(tx, plan, action, "", decision, actor, comment, from, to)
	})
}

func t29d3ChangePlanEvent(tx *gorm.DB, plan *t29d3Plan, updates map[string]any, action, dept, decision string, actor t29d3ActorInfo, comment string) error {
	if t29d3saApprovalAction(action) {
		if err := t29d3saCheckSubmitter(plan, actor.id); err != nil {
			return err
		}
	}
	if action == "approve" && decision == "agree" {
		if err := t29d3sbCheckLastEditor(plan, actor.id); err != nil {
			return err
		}
	}
	from := plan.ApprovalStatus
	to := from
	if st, ok := updates["approval_status"].(string); ok {
		to = st
	}
	now := time.Now()
	updates["as_of"] = &now
	updates["updated_by"] = actor.name
	res := tx.Model(&t29d3Plan{}).Where("id = ? AND plant_id = ? AND approval_status = ? AND updated_at = ?", plan.ID, plan.PlantID, from, plan.UpdatedAt).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return t29d3ErrStateChanged
	}
	return t29d3LogApproval(tx, plan, action, dept, decision, actor, comment, from, to)
}

type t29d3InputError string

func (e t29d3InputError) Error() string { return string(e) }

func t29d3MutationFailed(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var invalid t29d3InputError
	switch {
	case errors.Is(err, t29d3saErrSelfApproval), errors.Is(err, t29d3sbErrSelfEditApproval):
		resp.Fail(c, http.StatusForbidden, err.Error())
	case errors.Is(err, t29d3ErrStateChanged):
		resp.Fail(c, http.StatusConflict, err.Error())
	case errors.As(err, &invalid):
		resp.Fail(c, http.StatusBadRequest, invalid.Error())
	default:
		resp.Fail(c, http.StatusInternalServerError, "方案保存失败，事务已回滚")
	}
	return true
}

func (h *H) t29d3PlanSubmit(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if plan.ApprovalStatus != t29d3StatusDraft && plan.ApprovalStatus != t29d3StatusRejected {
		resp.Fail(c, http.StatusBadRequest, "仅草稿或已驳回方案可提交审批")
		return
	}
	var body struct {
		Comment string `json:"comment"`
	}
	_ = c.ShouldBindJSON(&body)
	nextStatus := t29d3StatusPendingReview
	if len(t29d3SplitDepts(plan.CountersignDepts)) > 0 {
		nextStatus = t29d3StatusCountersign
	}
	actor := t29d3Actor(h, c)
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		return t29d3ChangePlanEvent(tx, current, map[string]any{
			"approval_status": nextStatus, "reject_reason": "", "approved_by": "", "approved_at": nil,
			"submitted_by_id": actor.id,
		}, "submit", "", "submit", actor, t29d3FirstNonEmpty(body.Comment, "提交方案审批"))
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

func (h *H) t29d3PlanCountersign(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if t29d3MutationFailed(c, t29d3saCheckSubmitter(&plan, mw.Get(c).UserID)) {
		return
	}
	if plan.ApprovalStatus != t29d3StatusCountersign {
		resp.Fail(c, http.StatusBadRequest, "当前方案不在会签阶段")
		return
	}
	var in struct {
		Department string `json:"department"`
		Decision   string `json:"decision"`
		Comment    string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Department) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写会签部门与会签意见")
		return
	}
	if in.Decision != "agree" && in.Decision != "reject" {
		resp.Fail(c, http.StatusBadRequest, "会签结论须为 agree 或 reject")
		return
	}
	dept := strings.TrimSpace(in.Department)
	required := t29d3SplitDepts(plan.CountersignDepts)
	valid := false
	for _, d := range required {
		if d == dept {
			valid = true
		}
	}
	if !valid {
		resp.Fail(c, http.StatusBadRequest, "部门不在本方案会签清单中")
		return
	}
	actor := t29d3Actor(h, c)
	completed := map[string]bool{}
	remaining := []string{}
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		updates := map[string]any{}
		comment := t29d3FirstNonEmpty(strings.TrimSpace(in.Comment), dept+"会签同意")
		if in.Decision == "reject" {
			comment = t29d3FirstNonEmpty(strings.TrimSpace(in.Comment), dept+"会签驳回")
			updates["approval_status"] = t29d3StatusRejected
			updates["reject_reason"] = comment
		}
		if err := t29d3ChangePlanEvent(tx, current, updates, "countersign", dept, in.Decision, actor, comment); err != nil {
			return err
		}
		if in.Decision == "reject" {
			remaining = required
			return nil
		}
		var err error
		completed, err = t29d3CountersignState(tx, current)
		if err != nil {
			return err
		}
		for _, d := range required {
			if !completed[d] {
				remaining = append(remaining, d)
			}
		}
		if len(remaining) == 0 {
			if err := tx.First(current, current.ID).Error; err != nil {
				return err
			}
			now := time.Now()
			return t29d3ChangePlanEvent(tx, current, map[string]any{
				"approval_status": t29d3StatusApproved, "approved_by": actor.name, "approved_at": &now,
			}, "approve", "", "agree", actor, "全部会签部门同意，审批通过")
		}
		return nil
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	completedList := make([]string, 0, len(completed))
	for d := range completed {
		completedList = append(completedList, d)
	}
	sort.Strings(completedList)
	resp.OK(c, gin.H{"plan": plan, "completedDepts": completedList, "remainingDepts": remaining})
}

func t29d3CountersignState(db *gorm.DB, plan *t29d3Plan) (map[string]bool, error) {
	var logs []t29d3PlanApproval
	err := db.Where("plan_id = ? AND plant_id = ? AND version = ?", plan.ID, plan.PlantID, plan.Version).Order("id asc").Find(&logs).Error
	agreed := map[string]bool{}
	for _, l := range logs {
		if l.Action == "submit" {
			agreed = map[string]bool{}
		}
		if l.Action == "countersign" && l.Department != "" {
			agreed[l.Department] = l.Decision == "agree"
		}
	}
	return agreed, err
}

func (h *H) t29d3PlanApprove(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if t29d3MutationFailed(c, t29d3saCheckSubmitter(&plan, mw.Get(c).UserID)) {
		return
	}
	if plan.ApprovalStatus != t29d3StatusPendingReview && plan.ApprovalStatus != t29d3StatusCountersign {
		resp.Fail(c, http.StatusBadRequest, "仅待审批或会签中方案可执行审批")
		return
	}
	var in struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || (in.Decision != "approve" && in.Decision != "reject") {
		resp.Fail(c, http.StatusBadRequest, "审批结论须为 approve 或 reject")
		return
	}
	actor := t29d3Actor(h, c)
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		if in.Decision == "reject" {
			reason := t29d3FirstNonEmpty(strings.TrimSpace(in.Comment), "审批驳回")
			return t29d3ChangePlanEvent(tx, current, map[string]any{
				"approval_status": t29d3StatusRejected, "reject_reason": reason,
			}, "reject", "", "reject", actor, reason)
		}
		completed, err := t29d3CountersignState(tx, current)
		if err != nil {
			return err
		}
		for _, d := range t29d3SplitDepts(current.CountersignDepts) {
			if !completed[d] {
				return t29d3InputError("尚有部门未完成会签：" + d)
			}
		}
		now := time.Now()
		return t29d3ChangePlanEvent(tx, current, map[string]any{
			"approval_status": t29d3StatusApproved, "approved_by": actor.name, "approved_at": &now, "reject_reason": "",
		}, "approve", "", "agree", actor, t29d3FirstNonEmpty(strings.TrimSpace(in.Comment), "审批通过"))
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

func (h *H) t29d3PlanActivate(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if t29d3MutationFailed(c, t29d3saCheckSubmitter(&plan, mw.Get(c).UserID)) {
		return
	}
	if plan.ApprovalStatus != t29d3StatusApproved && plan.ApprovalStatus != t29d3StatusActive {
		resp.Fail(c, http.StatusBadRequest, "仅已审批通过的方案可启用生效")
		return
	}
	var in struct {
		EffectiveFrom *time.Time `json:"effectiveFrom"`
		EffectiveTo   *time.Time `json:"effectiveTo"`
		SeasonalRule  string     `json:"seasonalRule"`
		Comment       string     `json:"comment"`
	}
	_ = c.ShouldBindJSON(&in)
	effFrom, effTo := plan.EffectiveFrom, plan.EffectiveTo
	if in.EffectiveFrom != nil {
		effFrom = in.EffectiveFrom
	}
	if in.EffectiveTo != nil {
		effTo = in.EffectiveTo
	}
	if effFrom != nil && effTo != nil && !effTo.After(*effFrom) {
		resp.Fail(c, http.StatusBadRequest, "生效结束时间必须晚于开始时间")
		return
	}
	actor := t29d3Actor(h, c)
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		var previous []t29d3Plan
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND plan_key = ? AND id <> ? AND is_active_version = ?", current.PlantID, current.PlanKey, current.ID, true).Find(&previous).Error; err != nil {
			return err
		}
		for i := range previous {
			if err := t29d3ChangePlanEvent(tx, &previous[i], map[string]any{
				"is_active_version": false, "approval_status": t29d3StatusArchived,
			}, "supersede", "", "supersede", actor, "被新启用版本替代"); err != nil {
				return err
			}
		}
		updates := map[string]any{
			"approval_status": t29d3StatusActive, "is_active_version": true, "effective_from": effFrom, "effective_to": effTo,
		}
		if strings.TrimSpace(in.SeasonalRule) != "" {
			updates["seasonal_rule"] = strings.TrimSpace(in.SeasonalRule)
		}
		return t29d3ChangePlanEvent(tx, current, updates, "activate", "", "activate", actor, t29d3FirstNonEmpty(strings.TrimSpace(in.Comment), "方案启用生效"))
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

func (h *H) t29d3PlanArchive(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	if plan.ApprovalStatus == t29d3StatusArchived {
		resp.Fail(c, http.StatusBadRequest, "方案已归档")
		return
	}
	var body struct {
		Comment string `json:"comment"`
	}
	_ = c.ShouldBindJSON(&body)
	actor := t29d3Actor(h, c)
	err := t29d3WithPlanTx(h.DB, &plan, func(tx *gorm.DB, current *t29d3Plan) error {
		return t29d3ChangePlanEvent(tx, current, map[string]any{
			"approval_status": t29d3StatusArchived, "is_active_version": false,
		}, "archive", "", "archive", actor, t29d3FirstNonEmpty(strings.TrimSpace(body.Comment), "方案归档停用"))
	})
	if t29d3MutationFailed(c, err) {
		return
	}
	t29d3HydratePlan(&plan, h.plantNames(ids))
	resp.OK(c, plan)
}

type t29d3ActorInfo struct {
	id   uint
	name string
	role string
}

var t29d3saErrSelfApproval = errors.New("无操作权限：不能审批本人提交的方案")
var t29d3sbErrSelfEditApproval = errors.New("无操作权限：不能审批本人最近编辑的方案")

func t29d3saCheckSubmitter(plan *t29d3Plan, userID uint) error {
	if plan.SubmittedByID != 0 && plan.SubmittedByID == userID {
		return t29d3saErrSelfApproval
	}
	return nil
}

func t29d3sbCheckLastEditor(plan *t29d3Plan, userID uint) error {
	if plan.LastEditedByID != 0 && plan.LastEditedByID == userID {
		return t29d3sbErrSelfEditApproval
	}
	return nil
}

func t29d3saApprovalAction(action string) bool {
	switch action {
	case "countersign", "approve", "reject", "activate":
		return true
	default:
		return false
	}
}

func t29d3Actor(h *H, c *gin.Context) t29d3ActorInfo {
	sc := mw.Get(c)
	info := t29d3ActorInfo{id: sc.UserID, name: fmt.Sprintf("user-%d", sc.UserID), role: sc.Role}
	if h != nil && h.DB != nil && sc.UserID > 0 {
		var u model.User
		if h.DB.Limit(1).Find(&u, sc.UserID).Error == nil && u.ID > 0 {
			if strings.TrimSpace(u.Name) != "" {
				info.name = u.Name
			} else if strings.TrimSpace(u.Username) != "" {
				info.name = u.Username
			}
		}
	}
	return info
}

func t29d3LogApproval(db *gorm.DB, plan *t29d3Plan, action, dept, decision string, actor t29d3ActorInfo, comment, fromStatus, toStatus string) error {
	if db == nil || plan == nil {
		return errors.New("方案审批依赖不可用")
	}
	if plan.SubmittedByID == 0 && t29d3saApprovalAction(action) {
		comment = strings.TrimSpace(comment)
		if comment == "" {
			comment = "提交人未知，未做职责分离校验"
		} else {
			comment += "；提交人未知，未做职责分离校验"
		}
	}
	return db.Create(&t29d3PlanApproval{
		PlanID:     plan.ID,
		PlantID:    plan.PlantID,
		Version:    plan.Version,
		Action:     action,
		Department: dept,
		Decision:   decision,
		ActorID:    actor.id,
		ActorName:  actor.name,
		ActorRole:  actor.role,
		Comment:    comment,
		FromStatus: fromStatus,
		ToStatus:   toStatus,
	}).Error
}

func t29d3FirstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func t29d3HasPlant(ids []uint, target uint) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

// ---------------- 草稿载荷生成（不写 dr_dispatch_orders）----------------

type t29d3ScenarioInput struct {
	Rain1hMm            *float64 `json:"rain1hMm"`
	Rain6hMm            *float64 `json:"rain6hMm"`
	PlantLoadPct        *float64 `json:"plantLoadPct"`
	ForebayLevelM       *float64 `json:"forebayLevelM"`
	PipeFullnessPct     *float64 `json:"pipeFullnessPct"`
	StorageFillRatePct  *float64 `json:"storageFillRatePct"`
	CsoLevelM           *float64 `json:"csoLevelM"`
	RiverMarginM        *float64 `json:"riverMarginM"`
	TariffPeriod        string   `json:"tariffPeriod"`
	KeyZoneOverflowRisk *bool    `json:"keyZoneOverflowRisk"`
}

type t29d3DraftReq struct {
	PlantID           uint               `json:"plantId"`
	PlanType          string             `json:"planType"`
	IncludeUnapproved bool               `json:"includeUnapproved"`
	Scenario          t29d3ScenarioInput `json:"scenario"`
}

type t29d3Signal struct {
	Value    *float64   `json:"value"`
	Text     string     `json:"text,omitempty"`
	Unit     string     `json:"unit,omitempty"`
	Source   string     `json:"source"` // measured | estimated | seed | missing
	IsDemo   bool       `json:"isDemo"`
	AsOf     *time.Time `json:"asOf"`
	PointRef string     `json:"pointRef,omitempty"`
}

type t29d3TriggerEval struct {
	Metric      string     `json:"metric"`
	Label       string     `json:"label"`
	Op          string     `json:"op"`
	Threshold   *float64   `json:"threshold,omitempty"`
	TextValue   string     `json:"textValue,omitempty"`
	Unit        string     `json:"unit,omitempty"`
	ActualValue *float64   `json:"actualValue"`
	ActualText  string     `json:"actualText,omitempty"`
	Source      string     `json:"source"`
	IsDemo      bool       `json:"isDemo"`
	AsOf        *time.Time `json:"asOf"`
	Status      string     `json:"status"` // satisfied | not_satisfied | missing
	Satisfied   bool       `json:"satisfied"`
}

type t29d3ConstraintEval struct {
	Name    string     `json:"name"`
	Passed  bool       `json:"passed"`
	Blocked bool       `json:"blocked"`
	Detail  string     `json:"detail"`
	Source  string     `json:"source"`
	IsDemo  bool       `json:"isDemo"`
	AsOf    *time.Time `json:"asOf"`
}

type t29d3OrderDraftTarget struct {
	Type    string     `json:"type"`
	ID      uint       `json:"id"`
	Code    string     `json:"code,omitempty"`
	Name    string     `json:"name"`
	Command string     `json:"command"`
	Source  string     `json:"source"`
	IsDemo  bool       `json:"isDemo"`
	AsOf    *time.Time `json:"asOf"`
}

type t29d3OrderDraftPayload struct {
	Reason  string                  `json:"reason"`
	FromAI  bool                    `json:"fromAi"`
	Targets []t29d3OrderDraftTarget `json:"targets"`
	Source  string                  `json:"source"`
	IsDemo  bool                    `json:"isDemo"`
	AsOf    *time.Time              `json:"asOf"`
}

type t29d3SourcedSimAction struct {
	drSimActionIn
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
}

type t29d3PlanDraftItem struct {
	PlanID            uint                   `json:"planId"`
	PlanCode          string                 `json:"planCode"`
	PlanKey           string                 `json:"planKey"`
	PlanVersion       int                    `json:"planVersion"`
	PlanName          string                 `json:"planName"`
	PlanType          string                 `json:"planType"`
	PlanTypeLabel     string                 `json:"planTypeLabel"`
	PlantID           uint                   `json:"plantId"`
	PlantName         string                 `json:"plantName"`
	ApprovalStatus    string                 `json:"approvalStatus"`
	Approved          bool                   `json:"approved"`
	InEffectiveWindow bool                   `json:"inEffectiveWindow"`
	TriggerStatus     string                 `json:"triggerStatus"` // triggered | not_triggered | insufficient_data
	Triggered         bool                   `json:"triggered"`
	TriggerEvals      []t29d3TriggerEval     `json:"triggerEvals"`
	ConstraintEvals   []t29d3ConstraintEval  `json:"constraintEvals"`
	Blocked           bool                   `json:"blocked"`
	ReadyForOrder     bool                   `json:"readyForOrder"`
	TargetValues      t29d3TargetValues      `json:"targetValues"`
	DynamicGateCurve  *t29d3GateCurveEval    `json:"dynamicGateCurve,omitempty"`
	OrderTarget       t29d3OrderDraftTarget  `json:"orderTarget"`
	SimAction         *t29d3SourcedSimAction `json:"simAction,omitempty"`
	Source            string                 `json:"source"`
	IsDemo            bool                   `json:"isDemo"`
	AsOf              *time.Time             `json:"asOf"`
}

type t29d3GateCurveEval struct {
	GateOpenPct *float64   `json:"gateOpenPct"`
	N0          *float64   `json:"n0"`
	Source      string     `json:"source"`
	IsDemo      bool       `json:"isDemo"`
	AsOf        *time.Time `json:"asOf"`
}

type t29d3IotLatestRow struct {
	PointID   uint
	PlantID   uint
	PointCode string
	Value     *float64
	Q         int
	DevTS     *time.Time
	RecvTS    time.Time
	Source    string
	SampleSec int
}

// 原生 SQL 只读契约表；缺表、查询异常、重复代码一律缺测。
// 新鲜度采用 max(15 分钟, 3×sample_sec)，兼容只有最低契约列的旧表。
func t29d3ReadIotPointLatest(db *gorm.DB, plantID uint, now time.Time) map[string]t29d3IotLatestRow {
	out := map[string]t29d3IotLatestRow{}
	if db == nil || plantID == 0 {
		return out
	}
	sampleCol := "0 AS sample_sec"
	if db.Migrator().HasColumn("iot_point_latest", "sample_sec") {
		sampleCol = "sample_sec"
	}
	var rows []t29d3IotLatestRow
	if err := db.Raw("SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source, "+sampleCol+" FROM iot_point_latest WHERE plant_id = ?", plantID).Scan(&rows).Error; err != nil {
		return out
	}
	periods := map[uint]int{}
	if db.Migrator().HasTable("iot_bind") && db.Migrator().HasTable("iot_device") && db.Migrator().HasTable("iot_property") {
		var cycles []struct {
			PointID   uint
			SampleSec int
		}
		if err := db.Raw(`SELECT ib.target_id AS point_id, MAX(ip.sample_sec) AS sample_sec
			FROM iot_bind ib JOIN iot_device d ON d.iot_code = ib.iot_code
			JOIN iot_property ip ON ip.product_key = d.product_key AND ip.code = ib.prop_code
			WHERE ib.target = 'monitor' AND d.plant_id = ? GROUP BY ib.target_id`, plantID).Scan(&cycles).Error; err == nil {
			for _, c := range cycles {
				periods[c.PointID] = c.SampleSec
			}
		}
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[strings.ToLower(strings.TrimSpace(row.PointCode))]++
	}
	for _, row := range rows {
		code := strings.ToLower(strings.TrimSpace(row.PointCode))
		if code == "" || counts[code] != 1 || row.Source != "mqtt" || row.Q != 0 || row.Value == nil || math.IsNaN(*row.Value) || math.IsInf(*row.Value, 0) {
			continue
		}
		sec := row.SampleSec
		if periods[row.PointID] > 0 {
			sec = periods[row.PointID]
		}
		limit := t29d3IotFreshness
		if sec > 0 && time.Duration(sec)*3*time.Second > limit {
			limit = time.Duration(sec) * 3 * time.Second
		}
		if row.RecvTS.IsZero() || now.Sub(row.RecvTS) > limit || row.RecvTS.After(now.Add(time.Minute)) {
			continue
		}
		out[code] = row
	}
	return out
}

func (h *H) t29d3ResolveSignals(plantID uint, sc t29d3ScenarioInput, now time.Time) map[string]t29d3Signal {
	sigs := map[string]t29d3Signal{}
	units := map[string]string{
		"rain1hMm": "mm", "rain6hMm": "mm", "plantLoadPct": "%", "forebayLevelM": "m",
		"pipeFullnessPct": "%", "storageFillRatePct": "%", "csoLevelM": "m", "riverMarginM": "m", "tariffPeriod": "",
	}
	for key, unit := range units {
		sigs[key] = t29d3Signal{Unit: unit, Source: t29d3SrcMissing}
	}
	rows := t29d3ReadIotPointLatest(h.DB, plantID, now)
	// 只接受语义明确且唯一的点码，不能随机选中同厂多个泵站的液位。
	match := func(suffixes ...string) *t29d3IotLatestRow {
		var found *t29d3IotLatestRow
		for code, row := range rows {
			matches := false
			for _, suffix := range suffixes {
				if code == suffix || strings.HasSuffix(code, "_"+suffix) || strings.HasSuffix(code, "-"+suffix) {
					matches = true
				}
			}
			if matches {
				if found != nil {
					return nil
				}
				copy := row
				found = &copy
			}
		}
		return found
	}
	setMeasured := func(key string, suffixes ...string) {
		if row := match(suffixes...); row != nil {
			ts := row.RecvTS
			if row.DevTS != nil && !row.DevTS.IsZero() && !row.DevTS.After(now.Add(time.Minute)) {
				ts = *row.DevTS
			}
			sigs[key] = t29d3Signal{Value: row.Value, Unit: units[key], Source: t29d3SrcMeasured, AsOf: &ts, PointRef: row.PointCode}
		}
	}
	setMeasured("rain1hMm", "rain_1h", "rain1h")
	setMeasured("rain6hMm", "rain_6h", "rain6h")
	setMeasured("plantLoadPct", "plant_load_pct", "plant_load")
	setMeasured("forebayLevelM", "forebay_level", "pump_level")
	setMeasured("pipeFullnessPct", "pipe_fullness", "fullness")
	setMeasured("storageFillRatePct", "storage_fill")
	setMeasured("csoLevelM", "cso_level")
	setMeasured("riverMarginM", "river_margin")

	// 负荷由最新实测进水量与台账设计能力换算时明确标 estimated，绝不回读旧 metric_points。
	if sigs["plantLoadPct"].Value == nil && h.DB != nil {
		if row := match("inflow", "flow_in"); row != nil && *row.Value >= 0 {
			var pl model.Plant
			if err := h.DB.Where("id = ?", plantID).First(&pl).Error; err == nil && pl.Capacity > 0 {
				v := *row.Value / (pl.Capacity * 10000 / 24) * 100
				ts := row.RecvTS
				sigs["plantLoadPct"] = t29d3Signal{Value: &v, Unit: "%", Source: t29d3SrcEstimated, AsOf: &ts, PointRef: row.PointCode}
			}
		}
	}
	// 显式场景输入用于推演，不是实测。推演属性需传播到草稿，避免进入告警/考核事实。
	apply := func(key string, v *float64) {
		if v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
			sigs[key] = t29d3Signal{Value: v, Unit: units[key], Source: t29d3SrcEstimated, IsDemo: true, AsOf: &now, PointRef: "scenario_input"}
		}
	}
	apply("rain1hMm", sc.Rain1hMm)
	apply("rain6hMm", sc.Rain6hMm)
	apply("plantLoadPct", sc.PlantLoadPct)
	apply("forebayLevelM", sc.ForebayLevelM)
	apply("pipeFullnessPct", sc.PipeFullnessPct)
	apply("storageFillRatePct", sc.StorageFillRatePct)
	apply("csoLevelM", sc.CsoLevelM)
	apply("riverMarginM", sc.RiverMarginM)
	if strings.TrimSpace(sc.TariffPeriod) != "" {
		sigs["tariffPeriod"] = t29d3Signal{Text: strings.TrimSpace(sc.TariffPeriod), Source: t29d3SrcEstimated, IsDemo: true, AsOf: &now, PointRef: "scenario_input"}
	}
	return sigs
}

func t29d3EvalTriggers(triggers []t29d3TriggerCond, sigs map[string]t29d3Signal) ([]t29d3TriggerEval, string, bool) {
	evals := make([]t29d3TriggerEval, 0, len(triggers))
	allRequiredOK := true
	anyMissingRequired := false
	anyOptionalOK := false
	hasOptional := false

	for _, tr := range triggers {
		if !tr.Required {
			hasOptional = true
		}
		sig, ok := sigs[tr.Metric]
		if !ok {
			sig = t29d3Signal{Unit: tr.Unit, Source: t29d3SrcMissing}
		}
		ev := t29d3TriggerEval{
			Metric:    tr.Metric,
			Label:     tr.Label,
			Op:        tr.Op,
			Threshold: tr.Threshold,
			TextValue: tr.TextValue,
			Unit:      tr.Unit,
			Source:    sig.Source,
			IsDemo:    sig.IsDemo,
			AsOf:      sig.AsOf,
		}
		if sig.Source == t29d3SrcMissing || (sig.Value == nil && sig.Text == "") {
			ev.Status = "missing"
			ev.Satisfied = false
			if tr.Required {
				anyMissingRequired = true
				allRequiredOK = false
			}
			evals = append(evals, ev)
			continue
		}
		ev.ActualValue = sig.Value
		ev.ActualText = sig.Text
		sat := false
		if tr.TextValue != "" {
			sat = strings.EqualFold(sig.Text, tr.TextValue)
			if tr.Op == "in" {
				sat = false
				for _, part := range strings.Split(tr.TextValue, ",") {
					sat = sat || strings.EqualFold(strings.TrimSpace(sig.Text), strings.TrimSpace(part))
				}
			}
		} else if sig.Value != nil && tr.Threshold != nil {
			v, lim := *sig.Value, *tr.Threshold
			switch tr.Op {
			case "gte":
				sat = v >= lim
			case "gt":
				sat = v > lim
			case "lte":
				sat = v <= lim
			case "lt":
				sat = v < lim
			case "eq":
				sat = math.Abs(v-lim) < 1e-9
			}
		}
		ev.Satisfied = sat
		if sat {
			ev.Status = "satisfied"
			if !tr.Required {
				anyOptionalOK = true
			}
		} else {
			ev.Status = "not_satisfied"
			if tr.Required {
				allRequiredOK = false
			}
		}
		if !tr.Required {
			hasOptional = true
		}
		evals = append(evals, ev)
	}

	if len(triggers) == 0 || anyMissingRequired {
		return evals, "insufficient_data", false
	}
	triggered := allRequiredOK && (!hasOptional || anyOptionalOK)
	if triggered {
		return evals, "triggered", true
	}
	return evals, "not_triggered", false
}

func t29d3EvalConstraints(plan t29d3Plan, sigs map[string]t29d3Signal, sc t29d3ScenarioInput) ([]t29d3ConstraintEval, bool) {
	out := []t29d3ConstraintEval{}
	blocked := false
	check := func(name, key, detail string, valid func(float64) bool) {
		sig := sigs[key]
		passed := sig.Value != nil && sig.Source != t29d3SrcMissing && valid(*sig.Value)
		if !passed {
			blocked = true
		}
		if sig.Value == nil {
			detail = "缺测，须核查后才能生成动作草稿"
		}
		out = append(out, t29d3ConstraintEval{Name: name, Passed: passed, Blocked: !passed, Detail: detail, Source: sig.Source, IsDemo: sig.IsDemo, AsOf: sig.AsOf})
	}
	if limit := plan.Constraints.MaxPlantLoadPct; limit != nil {
		check("厂负荷上限校核", "plantLoadPct", fmt.Sprintf("厂负荷不得超过 %.1f%%", *limit), func(v float64) bool { return v <= *limit })
	}
	if plan.Constraints.CheckRiverBacking {
		minM := 0.0
		if plan.Constraints.MinRiverMarginM != nil {
			minM = *plan.Constraints.MinRiverMarginM
		}
		check("河道顶托校核", "riverMarginM", fmt.Sprintf("外江余量须大于 0 且不低于 %.2fm", minM), func(v float64) bool { return v > 0 && v >= minM })
	}
	if plan.Constraints.ForbidKeyOverflow {
		passed := sc.KeyZoneOverflowRisk != nil && !*sc.KeyZoneOverflowRisk
		source, detail := t29d3SrcMissing, "重点区冒溢风险缺测，需人工复核"
		var asOf *time.Time
		if sc.KeyZoneOverflowRisk != nil {
			source, detail = t29d3SrcEstimated, "按显式场景输入核查重点区冒溢风险"
			ts := time.Now()
			asOf = &ts
		}
		out = append(out, t29d3ConstraintEval{Name: "重点区禁冒溢校核", Passed: passed, Blocked: !passed, Detail: detail, Source: source, IsDemo: sc.KeyZoneOverflowRisk != nil, AsOf: asOf})
		blocked = blocked || !passed
	}
	if plan.PlanType == t29d3PlanPlantBypass && plan.Constraints.ForbidDryWeatherBypass {
		r1, r6 := sigs["rain1hMm"], sigs["rain6hMm"]
		wet := (r1.Value != nil && *r1.Value > 0.1) || (r6.Value != nil && *r6.Value > 0.1)
		source, asOf := r1.Source, r1.AsOf
		if r6.Value != nil && (r1.Value == nil || *r6.Value > *r1.Value) {
			source, asOf = r6.Source, r6.AsOf
		}
		out = append(out, t29d3ConstraintEval{Name: "旱天禁越约束", Passed: wet, Blocked: !wet, Detail: "需有雨天证据；旱天或降雨缺测均禁止超越", Source: source, IsDemo: r1.IsDemo || r6.IsDemo, AsOf: asOf})
		blocked = blocked || !wet
		if plan.Constraints.RequireEmergencyDisinfect {
			out = append(out, t29d3ConstraintEval{Name: "应急消毒要求", Passed: true, Detail: "草稿动作携带应急消毒要求，现场执行前须确认", Source: plan.Source, IsDemo: plan.IsDemo, AsOf: plan.AsOf})
		}
		if plan.Constraints.RequireApprovalReport {
			out = append(out, t29d3ConstraintEval{Name: "环保报备要求", Passed: true, Detail: "草稿携带报备要求，生成草稿不代表报备完成", Source: plan.Source, IsDemo: plan.IsDemo, AsOf: plan.AsOf})
		}
	}
	return out, blocked
}

func t29d3BuildPlanDraftItem(plan t29d3Plan, sigs map[string]t29d3Signal, sc t29d3ScenarioInput, now time.Time) t29d3PlanDraftItem {
	inWindow := true
	if plan.EffectiveFrom != nil && now.Before(*plan.EffectiveFrom) {
		inWindow = false
	}
	if plan.EffectiveTo != nil && !now.Before(*plan.EffectiveTo) {
		inWindow = false
	}
	evals, triStatus, triggered := t29d3EvalTriggers(plan.Triggers, sigs)
	consEvals, blocked := t29d3EvalConstraints(plan, sigs, sc)
	approved := plan.ApprovalStatus == t29d3StatusApproved || plan.ApprovalStatus == t29d3StatusActive

	var gateEval *t29d3GateCurveEval
	if plan.PlanType == t29d3PlanInterceptRatio && len(plan.TargetValues.GateCurve) > 0 {
		rain, level := sigs["rain1hMm"], sigs["csoLevelM"]
		g, n := t29d3EvalGateCurve(plan.TargetValues.GateCurve, rain.Value, level.Value)
		source, asOf := t29d3SrcMissing, (*time.Time)(nil)
		if g != nil && n != nil {
			source, asOf = t29d3SrcEstimated, &now
		}
		gateEval = &t29d3GateCurveEval{GateOpenPct: g, N0: n, Source: source, IsDemo: plan.IsDemo || rain.IsDemo || level.IsDemo, AsOf: asOf}
	}
	isDemo := plan.IsDemo || sc.KeyZoneOverflowRisk != nil
	for _, sig := range sigs {
		isDemo = isDemo || sig.IsDemo
	}

	cmdText, simAct := t29d3FormatAction(plan, gateEval)
	target := t29d3OrderDraftTarget{
		Type:    plan.TargetType,
		ID:      plan.TargetID,
		Code:    plan.TargetCode,
		Name:    t29d3FirstNonEmpty(plan.TargetName, plan.PlantName),
		Command: cmdText,
		Source:  plan.Source,
		IsDemo:  isDemo,
		AsOf:    &now,
	}
	return t29d3PlanDraftItem{
		PlanID:            plan.ID,
		PlanCode:          plan.Code,
		PlanKey:           plan.PlanKey,
		PlanVersion:       plan.Version,
		PlanName:          plan.Name,
		PlanType:          plan.PlanType,
		PlanTypeLabel:     plan.PlanTypeLabel,
		PlantID:           plan.PlantID,
		PlantName:         plan.PlantName,
		ApprovalStatus:    plan.ApprovalStatus,
		Approved:          approved,
		InEffectiveWindow: inWindow,
		TriggerStatus:     triStatus,
		Triggered:         triggered,
		TriggerEvals:      evals,
		ConstraintEvals:   consEvals,
		Blocked:           blocked,
		ReadyForOrder:     approved && inWindow && !blocked && triggered,
		TargetValues:      plan.TargetValues,
		DynamicGateCurve:  gateEval,
		OrderTarget:       target,
		SimAction: func() *t29d3SourcedSimAction {
			if simAct == nil {
				return nil
			}
			return &t29d3SourcedSimAction{drSimActionIn: *simAct, Source: plan.Source, IsDemo: isDemo, AsOf: &now}
		}(),
		Source: plan.Source,
		IsDemo: isDemo,
		AsOf:   &now,
	}
}

// 动作只使用已保存的目标值；未配置的可选量不补固定比例或默认液位。
func t29d3FormatAction(plan t29d3Plan, gateEval *t29d3GateCurveEval) (string, *drSimActionIn) {
	tv := plan.TargetValues
	prefix := fmt.Sprintf("[%s V%d] ", plan.Code, plan.Version)
	switch plan.PlanType {
	case t29d3PlanPreLower:
		parts := []string{"雨前预降"}
		if tv.TargetLevelM != nil {
			parts = append(parts, fmt.Sprintf("目标液位 %.2fm", *tv.TargetLevelM))
		}
		if tv.PreDrawMin != nil {
			parts = append(parts, fmt.Sprintf("提前 %d 分钟", *tv.PreDrawMin))
		}
		if tv.ReleaseRateM3H != nil {
			parts = append(parts, fmt.Sprintf("放空流量 %.0f m³/h", *tv.ReleaseRateM3H))
		}
		var sim *drSimActionIn
		if plan.TargetID > 0 && tv.TargetLevelM != nil {
			sim = &drSimActionIn{TargetType: plan.TargetType, TargetID: plan.TargetID, Action: "预降", Params: drSimParams{TargetLevelM: *tv.TargetLevelM}}
		}
		return prefix + strings.Join(parts, "；"), sim
	case t29d3PlanPeakShaving:
		parts := []string{"错峰开泵"}
		if tv.PeakReducePct != nil {
			parts = append(parts, fmt.Sprintf("峰段减泵 %.0f%%", *tv.PeakReducePct))
		}
		if tv.ValleyWindow != "" {
			parts = append(parts, "谷段("+tv.ValleyWindow+")均衡补抽")
		}
		if len(tv.PumpSchedule) > 0 {
			schedule, _ := json.Marshal(tv.PumpSchedule)
			parts = append(parts, "时段开泵表 "+string(schedule))
		}
		var sim *drSimActionIn
		if plan.TargetID > 0 && tv.PeakReducePct != nil {
			sim = &drSimActionIn{TargetType: "pump", TargetID: plan.TargetID, Action: "减泵", Params: drSimParams{ReducePct: *tv.PeakReducePct}}
		}
		return prefix + strings.Join(parts, "；"), sim
	case t29d3PlanStorageEnable:
		parts := []string{"调蓄启用"}
		if tv.EnableLevelM != nil {
			parts = append(parts, fmt.Sprintf("%.2fm 启用削峰", *tv.EnableLevelM))
		}
		if tv.KeepRatePct != nil {
			parts = append(parts, fmt.Sprintf("保留 %.0f%% 安全库容", *tv.KeepRatePct))
		}
		if len(tv.DrainCurve) > 0 {
			curve, _ := json.Marshal(tv.DrainCurve)
			parts = append(parts, "雨后放空曲线 "+string(curve))
		}
		// 现有模拟器的“调蓄”动作实际是放空，不把“启用蓄水”映射成放空。
		return prefix + strings.Join(parts, "；"), nil
	case t29d3PlanPlantBypass:
		parts := []string{"厂内超越：" + t29d3FirstNonEmpty(tv.GateName, tv.GateCode)}
		if tv.GateOpenPct != nil {
			parts = append(parts, fmt.Sprintf("闸门开度 %.0f%%", *tv.GateOpenPct))
		}
		if tv.BypassFlowM3H != nil {
			parts = append(parts, fmt.Sprintf("超越流量 %.0f m³/h", *tv.BypassFlowM3H))
		}
		if tv.BypassRatioPct != nil {
			parts = append(parts, fmt.Sprintf("超越比例 %.0f%%", *tv.BypassRatioPct))
		}
		if tv.MaxBypassMin != nil {
			parts = append(parts, fmt.Sprintf("最长 %d 分钟", *tv.MaxBypassMin))
		}
		if tv.EmergencyAction != "" {
			parts = append(parts, tv.EmergencyAction)
		}
		if plan.Constraints.RequireEmergencyDisinfect {
			parts = append(parts, "同步应急消毒并采样留痕")
		}
		if plan.Constraints.RequireApprovalReport {
			parts = append(parts, "执行前完成环保报备")
		}
		// “厂内超越”不是跨厂分流，现有模拟器没有等价动作。
		return prefix + strings.Join(parts, "；"), nil
	case t29d3PlanInterceptRatio:
		n0, open := tv.N0Target, tv.GateOpenPct
		if gateEval != nil && gateEval.Source != t29d3SrcMissing {
			n0, open = gateEval.N0, gateEval.GateOpenPct
		}
		parts := []string{"截流倍数调整：" + t29d3FirstNonEmpty(tv.GateName, tv.GateCode)}
		if n0 != nil {
			parts = append(parts, fmt.Sprintf("目标 n0=%.2f", *n0))
		}
		if open != nil {
			parts = append(parts, fmt.Sprintf("闸门开度 %.0f%%", *open))
		}
		return prefix + strings.Join(parts, "；"), nil
	default:
		return prefix + plan.Name, nil
	}
}

func t29d3HasScenario(sc t29d3ScenarioInput) bool {
	return sc.Rain1hMm != nil || sc.Rain6hMm != nil || sc.PlantLoadPct != nil || sc.ForebayLevelM != nil || sc.PipeFullnessPct != nil || sc.StorageFillRatePct != nil || sc.CsoLevelM != nil || sc.RiverMarginM != nil || sc.TariffPeriod != "" || sc.KeyZoneOverflowRisk != nil
}

func (h *H) t29d3GenerateDraft(c *gin.Context) {
	if err := t29d3EnsureDB(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	var in t29d3DraftReq
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	ids := mw.Get(c).PlantIDs
	targetPlants := ids
	if in.PlantID > 0 {
		if !t29d3HasPlant(ids, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "所属水厂不在权限范围内")
			return
		}
		targetPlants = []uint{in.PlantID}
	}
	if t29d3HasScenario(in.Scenario) && len(targetPlants) != 1 {
		resp.Fail(c, http.StatusBadRequest, "场景推演须明确一个权限内厂站")
		return
	}
	q := h.DB.Model(&t29d3Plan{}).Where("plant_id IN ?", targetPlants)
	if strings.TrimSpace(in.PlanType) != "" {
		q = q.Where("plan_type = ?", strings.TrimSpace(in.PlanType))
	}
	if !in.IncludeUnapproved {
		q = q.Where("approval_status IN ?", []string{t29d3StatusApproved, t29d3StatusActive})
	}
	var plans []t29d3Plan
	if err := q.Order("plant_id asc, is_active_version desc, version desc, id desc").Find(&plans).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	names := h.plantNames(ids)
	sigsByPlant := map[uint]map[string]t29d3Signal{}
	items := make([]t29d3PlanDraftItem, 0, len(plans))
	orderTargets := make([]t29d3OrderDraftTarget, 0)
	simActions := make([]t29d3SourcedSimAction, 0)
	draftDemo := false
	var reasonParts []string

	seen := map[string]bool{}
	for i := range plans {
		key := fmt.Sprintf("%d:%s", plans[i].PlantID, plans[i].PlanKey)
		if seen[key] {
			continue
		}
		seen[key] = true
		t29d3HydratePlan(&plans[i], names)
		sigs, ok := sigsByPlant[plans[i].PlantID]
		if !ok {
			sigs = h.t29d3ResolveSignals(plans[i].PlantID, in.Scenario, now)
			sigsByPlant[plans[i].PlantID] = sigs
		}
		item := t29d3BuildPlanDraftItem(plans[i], sigs, in.Scenario, now)
		items = append(items, item)
		if item.ReadyForOrder {
			draftDemo = draftDemo || item.IsDemo
			orderTargets = append(orderTargets, item.OrderTarget)
			if item.SimAction != nil {
				simActions = append(simActions, *item.SimAction)
			}
			reasonParts = append(reasonParts, fmt.Sprintf("%s(%s)", item.PlanName, item.PlanCode))
		}
	}
	reason := "依据调度方案库匹配生成草稿载荷（未写入指令表）"
	if len(reasonParts) > 0 {
		reason = "方案库触发生成草稿：" + strings.Join(reasonParts, "、")
	}
	resp.OK(c, gin.H{
		"persistedToOrders": false,
		"note":              "生成结果仅为调度草稿载荷，未写入 dr_dispatch_orders；请由值班员在驾驶舱确认或转入 /biz 审核下发。",
		"asOf":              now,
		"signalsByPlant":    sigsByPlant,
		"matchedPlans":      items,
		"orderDraft": t29d3OrderDraftPayload{
			Reason:  reason,
			FromAI:  false,
			Targets: orderTargets,
			Source:  t29d3SrcEstimated, IsDemo: draftDemo, AsOf: &now,
		},
		"simActions": simActions,
	})
}

func (h *H) t29d3GenerateDraftByID(c *gin.Context) {
	if err := t29d3EnsureDB(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ids := mw.Get(c).PlantIDs
	var plan t29d3Plan
	if err := h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&plan).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "调度方案不存在或无权访问")
		return
	}
	var in struct {
		Scenario t29d3ScenarioInput `json:"scenario"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	now := time.Now()
	names := h.plantNames(ids)
	t29d3HydratePlan(&plan, names)
	sigs := h.t29d3ResolveSignals(plan.PlantID, in.Scenario, now)
	item := t29d3BuildPlanDraftItem(plan, sigs, in.Scenario, now)
	simActions := []t29d3SourcedSimAction{}
	targets := []t29d3OrderDraftTarget{}
	if item.ReadyForOrder {
		targets = append(targets, item.OrderTarget)
	}
	if item.ReadyForOrder && item.SimAction != nil {
		simActions = append(simActions, *item.SimAction)
	}
	resp.OK(c, gin.H{
		"persistedToOrders": false,
		"note":              "生成结果仅为调度草稿载荷，未写入 dr_dispatch_orders。",
		"asOf":              now,
		"signals":           sigs,
		"planDraft":         item,
		"orderDraft": t29d3OrderDraftPayload{
			Reason:  fmt.Sprintf("方案 %s(V%d) 生成调度草稿", plan.Name, plan.Version),
			FromAI:  false,
			Targets: targets,
			Source:  t29d3SrcEstimated, IsDemo: item.IsDemo, AsOf: &now,
		},
		"simActions": simActions,
	})
}
