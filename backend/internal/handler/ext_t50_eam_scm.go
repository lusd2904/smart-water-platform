package handler

// ============================================================================
// T50-03：EAM 固定资产全生命周期折旧卡片/资本化与 RCM 旋转机械油液寿命预测
//        + 水务供应链招采多维评分比价矩阵/供应商 ABCD 绩效冻结/药剂 VMI 再订货点智补
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-eam-scm/*；
//   - 挂载 h.bizAudit()、h.bizLoad()、bizMenuGuardAny("equip", "material")；
//   - 全部非导出符号以 t50EamScm 为前缀，杜绝包内命名冲突；
//   - 全部显式安全列名避开 MySQL 8.0 保留字，兼容 MySQL 8.0 与 SQLite；
//   - 导出 PolishT50EamScmDemoData(db *gorm.DB) error，严格空库守卫且幂等写入。
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50EamScm(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T50FixedAssetCard 水务固定资产财务一体化卡片与折旧计提台账
type T50FixedAssetCard struct {
	model.Base
	AssetCode            string  `gorm:"size:48;uniqueIndex" json:"assetCode"`
	PlantID              uint    `gorm:"index" json:"plantId"`
	AssetName            string  `gorm:"size:128" json:"assetName"`
	AssetCategory        string  `gorm:"size:24;index" json:"assetCategory"` // process_equip|power_equip|pipe_civil|instrument_it
	OriginalValWan       float64 `json:"originalValWan"`
	SalvageRatePct       float64 `json:"salvageRatePct"`
	UsefulYears          int     `json:"usefulYears"`
	DepMethod            string  `gorm:"size:24;index" json:"depMethod"` // straight_line|double_declining
	CommissionDate       string  `gorm:"size:10" json:"commissionDate"`
	DepreciatedMonths    int     `json:"depreciatedMonths"`
	MonthlyDepWan        float64 `json:"monthlyDepWan"`
	AccumDepWan          float64 `json:"accumDepWan"`
	NetBookValWan        float64 `json:"netBookValWan"`
	CapitalizedRepairWan float64 `json:"capitalizedRepairWan"`
	AssetStatus          string  `gorm:"size:24;index" json:"assetStatus"` // in_use|idle|capital_repair|scrapped
	CustodianName        string  `gorm:"size:64" json:"custodianName"`
	Note                 string  `gorm:"size:512" json:"note"`
	EquipmentID          uint    `gorm:"column:equipment_id;index" json:"equipmentId"`
	EquipmentCode        string  `gorm:"column:equipment_code;size:64;index" json:"equipmentCode"`
	ProjectID            uint    `gorm:"column:project_id;index" json:"projectId"`
	ProjectCode          string  `gorm:"column:project_code;size:64;index" json:"projectCode"`
	PlantName            string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50FixedAssetCard) TableName() string { return "t50_fixed_asset_cards" }

// T50RcmOilHealth 关键旋转机械 RCM 可靠性评估（MTBF/MTTR/OEE）与润滑油液铁谱化验台账
type T50RcmOilHealth struct {
	model.Base
	RecordCode      string  `gorm:"size:48;uniqueIndex" json:"recordCode"`
	PlantID         uint    `gorm:"index" json:"plantId"`
	AssetID         uint    `gorm:"index" json:"assetId"`
	AssetCode       string  `gorm:"size:48;index" json:"assetCode"`
	AssetName       string  `gorm:"size:128" json:"assetName"`
	PeriodMonth     string  `gorm:"size:7;index" json:"periodMonth"`
	RunHours        float64 `json:"runHours"`
	FailureCount    int     `json:"failureCount"`
	DowntimeHours   float64 `json:"downtimeHours"`
	MtbfHours       float64 `json:"mtbfHours"`
	MttrHours       float64 `json:"mttrHours"`
	AvailRatePct    float64 `json:"availRatePct"`
	OeePct          float64 `json:"oeePct"`
	OilSampleDate   string  `gorm:"size:10" json:"oilSampleDate"`
	OilViscosityCst float64 `json:"oilViscosityCst"`
	OilWaterPpm     float64 `json:"oilWaterPpm"`
	IronWearPpm     float64 `json:"ironWearPpm"`
	BearingTempC    float64 `json:"bearingTempC"`
	RcmGrade        string  `gorm:"size:24;index" json:"rcmGrade"` // A_normal|B_watch|C_plan_overhaul|D_immediate_stop
	FmeaMode        string  `gorm:"size:255" json:"fmeaMode"`
	ActionAdvice    string  `gorm:"size:512" json:"actionAdvice"`
	WorkOrderID     uint    `json:"workOrderId"`
	WorkOrderCode   string  `gorm:"size:48" json:"workOrderCode"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50RcmOilHealth) TableName() string { return "t50_rcm_oil_healths" }

// T50ScmSupplier 水务供应链合格供应商准入、四维年审绩效与 ABCD 自动评级/冻结台账
type T50ScmSupplier struct {
	model.Base
	SupplierCode      string  `gorm:"size:48;uniqueIndex" json:"supplierCode"`
	PlantID           uint    `gorm:"index" json:"plantId"` // 0 表示集团共享准入
	SupplierName      string  `gorm:"size:128" json:"supplierName"`
	Category          string  `gorm:"size:24;index" json:"category"` // chemical|equipment|meter_iot|sludge_service
	CreditCode        string  `gorm:"size:32" json:"creditCode"`
	QualityScore      float64 `json:"qualityScore"`
	DeliveryScore     float64 `json:"deliveryScore"`
	PriceScore        float64 `json:"priceScore"`
	ServiceScore      float64 `json:"serviceScore"`
	TotalScore        float64 `json:"totalScore"`
	RatingGrade       string  `gorm:"size:4;index" json:"ratingGrade"` // A|B|C|D
	FrozenFlag        bool    `gorm:"index" json:"frozenFlag"`
	FreezeReason      string  `gorm:"size:255" json:"freezeReason"`
	AnnualContractWan float64 `json:"annualContractWan"`
	ContactName       string  `gorm:"size:64" json:"contactName"`
	Status            string  `gorm:"size:16;index" json:"status"` // active|probation|frozen
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50ScmSupplier) TableName() string { return "t50_scm_suppliers" }

// T50ScmBidding 水务招采询比价多供应商评分决策矩阵与定标台账
type T50ScmBidding struct {
	model.Base
	BidCode        string  `gorm:"size:48;uniqueIndex" json:"bidCode"`
	PlantID        uint    `gorm:"index" json:"plantId"`
	BidTitle       string  `gorm:"size:160" json:"bidTitle"`
	Category       string  `gorm:"size:24;index" json:"category"` // chemical|equipment|meter_iot|sludge_service
	BudgetCapWan   float64 `json:"budgetCapWan"`
	WeightTechPct  float64 `json:"weightTechPct"`
	WeightBizPct   float64 `json:"weightBizPct"`
	WeightPricePct float64 `json:"weightPricePct"`
	QuotesJson     string  `gorm:"type:text" json:"quotesJson"`
	WinnerCode     string  `gorm:"size:48" json:"winnerCode"`
	WinnerName     string  `gorm:"size:128" json:"winnerName"`
	WinQuoteWan    float64 `json:"winQuoteWan"`
	SaveAmountWan  float64 `json:"saveAmountWan"`
	SaveRatePct    float64 `json:"saveRatePct"`
	ApplicantName  string  `gorm:"size:64" json:"applicantName"`
	ApproverName   string  `gorm:"size:64" json:"approverName"`
	BidStatus      string  `gorm:"size:24;index" json:"bidStatus"` // evaluating|recommended|awarded|cancelled
	AwardNote      string  `gorm:"size:512" json:"awardNote"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50ScmBidding) TableName() string { return "t50_scm_biddings" }

// T50ChemVmiStock 水务药剂 VMI 智能安全库存与再订货点（ROP）补货引擎台账
type T50ChemVmiStock struct {
	model.Base
	StockCode         string  `gorm:"size:48;uniqueIndex" json:"stockCode"`
	PlantID           uint    `gorm:"index" json:"plantId"`
	ChemName          string  `gorm:"size:64" json:"chemName"`
	SpecGrade         string  `gorm:"size:64" json:"specGrade"`
	SupplierCode      string  `gorm:"size:48;index" json:"supplierCode"`
	SupplierName      string  `gorm:"size:128" json:"supplierName"`
	CurrentStockT     float64 `json:"currentStockT"`
	AvgDailyUseT      float64 `json:"avgDailyUseT"`
	LeadTimeDays      float64 `json:"leadTimeDays"`
	SafetyDays        float64 `json:"safetyDays"`
	RopPointT         float64 `json:"ropPointT"`
	MaxCapT           float64 `json:"maxCapT"`
	DaysOfSupply      float64 `json:"daysOfSupply"`
	SuggestedOrderT   float64 `json:"suggestedOrderT"`
	UnitPriceYuanT    float64 `json:"unitPriceYuanT"`
	StockAlert        string  `gorm:"size:24;index" json:"stockAlert"` // normal|rop_reorder|critical_low
	LastReplenishDate string  `gorm:"size:10" json:"lastReplenishDate"`
	PendingOrderT     float64 `json:"pendingOrderT"`
	LastPurchaseCode  string  `gorm:"column:last_purchase_code;size:48" json:"lastPurchaseCode"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50ChemVmiStock) TableName() string { return "t50_chem_vmi_stocks" }

// ---------------------------------------------------------------- 常量、字典与计算结构

const (
	t50EamScmNominalViscosityCst = 46.0 // ISO VG 46 工业透平/齿轮润滑油基准运动粘度（40℃）
	t50EamScmDefaultPerfRate     = 0.96
	t50EamScmDefaultQualRate     = 0.992
)

type t50EamScmBidQuote struct {
	SupplierCode string  `json:"supplierCode"`
	SupplierName string  `json:"supplierName"`
	QuoteWan     float64 `json:"quoteWan"`
	TechScore    float64 `json:"techScore"`
	BizScore     float64 `json:"bizScore"`
	PriceScore   float64 `json:"priceScore"`
	TotalScore   float64 `json:"totalScore"`
	Disqualified bool    `json:"disqualified"`
	Reason       string  `json:"reason,omitempty"`
	RatingGrade  string  `json:"ratingGrade,omitempty"`
	FrozenFlag   bool    `json:"frozenFlag,omitempty"`
	IsWinner     bool    `json:"isWinner,omitempty"`
}

type t50EamScmDepScheduleItem struct {
	MonthSeq     int     `json:"monthSeq"`
	Label        string  `json:"label"`
	DepWan       float64 `json:"depWan"`
	AccumDepWan  float64 `json:"accumDepWan"`
	NetBookWan   float64 `json:"netBookWan"`
	SwitchStraight bool  `json:"switchStraight,omitempty"`
}

var (
	t50EamScmSeq uint32

	t50EamScmAssetCats = map[string]string{
		"process_equip": "工艺主机",
		"power_equip":   "变配电设备",
		"pipe_civil":    "构筑物与管网",
		"instrument_it": "仪表自控",
	}

	t50EamScmAssetStatuses = map[string]bool{
		"in_use":         true,
		"idle":           true,
		"capital_repair": true,
		"scrapped":       true,
	}

	t50EamScmDepMethods = map[string]bool{
		"straight_line":    true,
		"double_declining": true,
	}

	t50EamScmSupCats = map[string]string{
		"chemical":       "药剂化工",
		"equipment":      "机电主机",
		"meter_iot":      "表计仪表",
		"sludge_service": "污泥与外包服务",
	}

	t50EamScmRcmLabels = map[string]string{
		"A_normal":         "A级 · 运行健康",
		"B_watch":          "B级 · 加密监测",
		"C_plan_overhaul":  "C级 · 计划检修",
		"D_immediate_stop": "D级 · 立即停机",
	}

	t50EamScmGradeOrder = []string{"A", "B", "C", "D"}
)

// ---------------------------------------------------------------- 工具函数

func t50EamScmRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t50EamScmRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t50EamScmFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t50EamScmClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t50EamScmNextCode(prefix string) string {
	n := atomic.AddUint32(&t50EamScmSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t50EamScmID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50EamScmActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "业务管理员"
}

func t50EamScmValidPeriod(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 7 {
		return false
	}
	_, err := time.ParseInLocation("2006-01", s, bizLoc)
	return err == nil
}

func t50EamScmValidDate(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	return err == nil
}

func t50EamScmPlantMap(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	var ps []model.Plant
	db.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		name := strings.TrimSpace(p.ShortName)
		if name == "" {
			name = strings.TrimSpace(p.Name)
		}
		out[p.ID] = name
	}
	return out
}

func t50EamScmOrgPath(db *gorm.DB, plantID uint) string {
	if db == nil || plantID == 0 || !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&model.Org{}) {
		return ""
	}
	var p model.Plant
	if db.Select("id, org_id").Limit(1).Find(&p, plantID); p.ID == 0 || p.OrgID == 0 {
		return ""
	}
	var o model.Org
	if db.Select("id, path").Limit(1).Find(&o, p.OrgID); o.ID == 0 {
		return ""
	}
	return o.Path
}

func t50EamScmCheckPlantQuery(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || v == 0 || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", v), true
}

func t50EamScmPageSlice[T any](all []T, page, size int) []T {
	start := (page - 1) * size
	if start >= len(all) {
		return []T{}
	}
	end := start + size
	if end > len(all) {
		end = len(all)
	}
	out := make([]T, 0, end-start)
	return append(out, all[start:end]...)
}

func t50EamScmParsePage(c *gin.Context) (int, int) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(c.DefaultQuery("size", "20"))
	if err != nil || size < 1 || size > 100 {
		size = 20
	}
	return page, size
}

// ---------------------------------------------------------------- 核心财务与工程精算引擎

// t50EamScmSalvageWan 预计净残值（万元）
func t50EamScmSalvageWan(a *T50FixedAssetCard) float64 {
	return t50EamScmRound4(a.OriginalValWan * a.SalvageRatePct / 100.0)
}

// t50EamScmComputeNextDep 按企业会计准则（CAS 4）计算下一期月折旧额（万元）
func t50EamScmComputeNextDep(originalWan, salvagePct float64, usefulYears, depreciatedMonths int, accumDepWan float64, method string) (float64, bool) {
	if usefulYears <= 0 || originalWan <= 0 {
		return 0, false
	}
	totalMonths := usefulYears * 12
	salvageWan := originalWan * salvagePct / 100.0
	maxDep := originalWan - salvageWan
	if maxDep < 0 {
		maxDep = 0
	}
	netBook := originalWan - accumDepWan
	remDep := maxDep - accumDepWan
	remMonths := totalMonths - depreciatedMonths
	if remMonths <= 0 || remDep <= 0.00005 {
		return 0, false
	}

	var monthly float64
	switchStraight := false
	if method == "double_declining" {
		if totalMonths > 24 && remMonths <= 24 {
			monthly = remDep / float64(remMonths)
			switchStraight = true
		} else if totalMonths <= 24 {
			monthly = remDep / float64(remMonths)
			switchStraight = true
		} else {
			monthly = netBook * (2.0 / float64(totalMonths))
		}
	} else {
		monthly = maxDep / float64(totalMonths)
	}
	if monthly > remDep {
		monthly = remDep
	}
	if monthly < 0 {
		monthly = 0
	}
	return t50EamScmRound4(monthly), switchStraight
}

// t50EamScmSyncAssetMetrics 同步账面净值与当月折旧额，确保残值下限严格成立
func t50EamScmSyncAssetMetrics(a *T50FixedAssetCard) {
	if a.UsefulYears < 1 {
		a.UsefulYears = 1
	}
	if a.SalvageRatePct < 0 {
		a.SalvageRatePct = 0
	}
	if a.SalvageRatePct > 30 {
		a.SalvageRatePct = 30
	}
	if a.DepreciatedMonths < 0 {
		a.DepreciatedMonths = 0
	}
	totalMonths := a.UsefulYears * 12
	salvageWan := a.OriginalValWan * a.SalvageRatePct / 100.0
	maxDep := a.OriginalValWan - salvageWan
	if maxDep < 0 {
		maxDep = 0
	}
	if a.AccumDepWan < 0 {
		a.AccumDepWan = 0
	}
	if a.AccumDepWan > maxDep {
		a.AccumDepWan = maxDep
	}
	a.AccumDepWan = t50EamScmRound4(a.AccumDepWan)
	a.NetBookValWan = t50EamScmRound4(a.OriginalValWan - a.AccumDepWan)
	if a.NetBookValWan < salvageWan {
		a.NetBookValWan = t50EamScmRound4(salvageWan)
	}
	if a.DepreciatedMonths > totalMonths {
		a.DepreciatedMonths = totalMonths
	}
	mDep, _ := t50EamScmComputeNextDep(a.OriginalValWan, a.SalvageRatePct, a.UsefulYears, a.DepreciatedMonths, a.AccumDepWan, a.DepMethod)
	a.MonthlyDepWan = mDep
}

// t50EamScmProjectSchedule 生成未来 12 期折旧摊销预测曲线
func t50EamScmProjectSchedule(a *T50FixedAssetCard, periods int) []t50EamScmDepScheduleItem {
	out := make([]t50EamScmDepScheduleItem, 0, periods)
	acc := a.AccumDepWan
	depM := a.DepreciatedMonths
	salvageWan := a.OriginalValWan * a.SalvageRatePct / 100.0
	for i := 1; i <= periods; i++ {
		if depM >= a.UsefulYears*12 || a.OriginalValWan-acc <= salvageWan+0.00005 {
			break
		}
		dep, sw := t50EamScmComputeNextDep(a.OriginalValWan, a.SalvageRatePct, a.UsefulYears, depM, acc, a.DepMethod)
		if dep <= 0 {
			break
		}
		acc = t50EamScmRound4(acc + dep)
		nbv := t50EamScmRound4(math.Max(salvageWan, a.OriginalValWan-acc))
		depM++
		out = append(out, t50EamScmDepScheduleItem{
			MonthSeq:       depM,
			Label:          fmt.Sprintf("第%d期", depM),
			DepWan:         dep,
			AccumDepWan:    acc,
			NetBookWan:     nbv,
			SwitchStraight: sw,
		})
	}
	return out
}

// t50EamScmCalcRcm 计算 MTBF / MTTR / 可用率 / OEE 并按油液铁谱与轴温自动评级
func t50EamScmCalcRcm(r *T50RcmOilHealth) {
	if r.RunHours < 0 {
		r.RunHours = 0
	}
	if r.FailureCount < 0 {
		r.FailureCount = 0
	}
	if r.DowntimeHours < 0 {
		r.DowntimeHours = 0
	}
	denom := r.FailureCount
	if denom < 1 {
		denom = 1
	}
	r.MtbfHours = t50EamScmRound2(r.RunHours / float64(denom))
	r.MttrHours = t50EamScmRound2(r.DowntimeHours / float64(denom))
	totalSpan := r.RunHours + r.DowntimeHours
	if totalSpan > 0 {
		r.AvailRatePct = t50EamScmRound2(r.RunHours / totalSpan * 100.0)
	} else {
		r.AvailRatePct = 0
	}
	// 性能开动率与合格率按油液劣化系数微调，形成可复核的综合设备效率 OEE
	viscDev := math.Abs(r.OilViscosityCst-t50EamScmNominalViscosityCst) / t50EamScmNominalViscosityCst * 100.0
	perfFactor := t50EamScmDefaultPerfRate
	if viscDev > 15 || r.IronWearPpm > 100 {
		perfFactor -= 0.04
	}
	if r.BearingTempC >= 85 || r.OilWaterPpm > 500 {
		perfFactor -= 0.03
	}
	if r.FailureCount >= 2 {
		perfFactor -= 0.02
	}
	if perfFactor < 0.72 {
		perfFactor = 0.72
	}
	r.OeePct = t50EamScmRound2(r.AvailRatePct * perfFactor * t50EamScmDefaultQualRate)
	if r.OeePct > 100 {
		r.OeePct = 100
	}

	// 自动 RCM 评级（按油液水分/铁谱磨粒/运动粘度偏差/轴承温度/MTBF）
	var advices []string
	switch {
	case r.IronWearPpm >= 180 || r.OilWaterPpm >= 800 || r.BearingTempC >= 95 || viscDev >= 25 || (r.FailureCount >= 3 && r.MtbfHours < 160):
		r.RcmGrade = "D_immediate_stop"
		advices = append(advices, "触发立即停机红线：需第一时间停机泄油解体检查轴承、机械密封与联轴器对中，严禁带病运行。")
	case r.IronWearPpm > 100 || r.OilWaterPpm > 500 || r.BearingTempC >= 85 || viscDev > 15 || r.MtbfHours < 240:
		r.RcmGrade = "C_plan_overhaul"
		advices = append(advices, "纳入最近窗口计划性检修：安排真空滤油脱水或全量换油，同步开展振动频谱与内窥镜复检。")
	case r.IronWearPpm > 60 || r.OilWaterPpm > 250 || r.BearingTempC >= 75 || viscDev > 8 || r.FailureCount >= 1 || r.MtbfHours < 450:
		r.RcmGrade = "B_watch"
		advices = append(advices, "加密监测观察：将油液铁谱取样与轴承测温周期缩短至 15 天，关注磨粒增长斜率。")
	default:
		r.RcmGrade = "A_normal"
		advices = append(advices, "关键旋转机械润滑与可靠性状态优良，保持常规季度铁谱取样与在线巡检即可。")
	}
	if r.OilWaterPpm > 500 {
		advices = append(advices, fmt.Sprintf("水分 %.0f ppm（超 500 ppm 乳化阈值）", r.OilWaterPpm))
	}
	if r.IronWearPpm > 100 {
		advices = append(advices, fmt.Sprintf("铁谱磨粒 %.0f ppm（超 100 ppm 异常磨损线）", r.IronWearPpm))
	}
	if viscDev > 15 {
		advices = append(advices, fmt.Sprintf("40℃粘度偏差 %.1f%%（超 ±15%% 警戒线）", viscDev))
	}
	if strings.TrimSpace(r.ActionAdvice) == "" {
		r.ActionAdvice = t50EamScmClip(strings.Join(advices, "；"), 500)
	}
}

// t50EamScmCalcSupplier 严格按 40%/25%/20%/15% 加权计算总分、ABCD 评级与自动冻结
func t50EamScmCalcSupplier(s *T50ScmSupplier, customFreezeReason string) {
	total := s.QualityScore*0.40 + s.DeliveryScore*0.25 + s.PriceScore*0.20 + s.ServiceScore*0.15
	s.TotalScore = t50EamScmRound2(total)
	switch {
	case s.TotalScore >= 88:
		s.RatingGrade = "A"
		s.FrozenFlag = false
		s.Status = "active"
		s.FreezeReason = ""
	case s.TotalScore >= 75:
		s.RatingGrade = "B"
		s.FrozenFlag = false
		s.Status = "active"
		s.FreezeReason = ""
	case s.TotalScore >= 60:
		s.RatingGrade = "C"
		s.FrozenFlag = false
		s.Status = "probation"
		s.FreezeReason = ""
	default:
		s.RatingGrade = "D"
		s.FrozenFlag = true
		s.Status = "frozen"
		if strings.TrimSpace(customFreezeReason) != "" {
			s.FreezeReason = t50EamScmClip(customFreezeReason, 250)
		} else if strings.TrimSpace(s.FreezeReason) == "" {
			s.FreezeReason = fmt.Sprintf("四维综合绩效 %.2f 分（低于 60 分 D 级红线），系统自动冻结禁发订单", s.TotalScore)
		}
	}
}

// t50EamScmEvalBidding 服务端按最低有效报价基准法计算价格分，自动淘汰超限价或 D 级冻结供应商
func t50EamScmEvalBidding(db *gorm.DB, b *T50ScmBidding, quotes []t50EamScmBidQuote) ([]t50EamScmBidQuote, int, error) {
	if math.Abs(b.WeightTechPct+b.WeightBizPct+b.WeightPricePct-100.0) > 0.01 {
		return nil, 0, fmt.Errorf("技术、商务、价格三项权重之和必须严格等于 100%%（当前 %.2f%%）", b.WeightTechPct+b.WeightBizPct+b.WeightPricePct)
	}
	if b.BudgetCapWan <= 0 {
		return nil, 0, fmt.Errorf("最高招标限价必须大于 0 万元")
	}

	codes := make([]string, 0, len(quotes))
	for _, q := range quotes {
		if sc := strings.TrimSpace(q.SupplierCode); sc != "" {
			codes = append(codes, sc)
		}
	}
	supMap := map[string]T50ScmSupplier{}
	if db != nil && len(codes) > 0 && db.Migrator().HasTable(&T50ScmSupplier{}) {
		var sups []T50ScmSupplier
		db.Where("supplier_code IN ?", codes).Find(&sups)
		for _, s := range sups {
			supMap[s.SupplierCode] = s
		}
	}

	evaluated := make([]t50EamScmBidQuote, 0, len(quotes))
	minValidQuote := math.MaxFloat64
	validCount := 0

	for _, raw := range quotes {
		q := t50EamScmBidQuote{
			SupplierCode: t50EamScmClip(raw.SupplierCode, 48),
			SupplierName: t50EamScmClip(raw.SupplierName, 128),
			QuoteWan:     t50EamScmRound2(raw.QuoteWan),
			TechScore:    t50EamScmRound2(raw.TechScore),
			BizScore:     t50EamScmRound2(raw.BizScore),
		}
		if q.SupplierCode == "" && q.SupplierName == "" {
			continue
		}
		if q.TechScore < 0 {
			q.TechScore = 0
		}
		if q.TechScore > 100 {
			q.TechScore = 100
		}
		if q.BizScore < 0 {
			q.BizScore = 0
		}
		if q.BizScore > 100 {
			q.BizScore = 100
		}

		var reasons []string
		if sup, ok := supMap[q.SupplierCode]; ok {
			q.SupplierName = sup.SupplierName
			q.RatingGrade = sup.RatingGrade
			q.FrozenFlag = sup.FrozenFlag || sup.RatingGrade == "D"
			if q.FrozenFlag {
				q.Disqualified = true
				reasons = append(reasons, "D级冻结供应商禁止投标")
			}
		}
		if q.QuoteWan <= 0 {
			q.Disqualified = true
			reasons = append(reasons, "报价金额须大于0")
		} else if q.QuoteWan > b.BudgetCapWan+0.0001 {
			q.Disqualified = true
			reasons = append(reasons, fmt.Sprintf("报价 %.2f 万超最高限价 %.2f 万", q.QuoteWan, b.BudgetCapWan))
		}
		if q.Disqualified {
			q.Reason = strings.Join(reasons, "；")
			q.PriceScore = 0
			q.TotalScore = 0
		} else {
			q.Reason = ""
			validCount++
			if q.QuoteWan < minValidQuote {
				minValidQuote = q.QuoteWan
			}
		}
		evaluated = append(evaluated, q)
	}

	bestIdx := -1
	bestScore := -1.0
	for i := range evaluated {
		if evaluated[i].Disqualified {
			continue
		}
		pScore := minValidQuote / evaluated[i].QuoteWan * 100.0
		if pScore > 100 {
			pScore = 100
		}
		evaluated[i].PriceScore = t50EamScmRound2(pScore)
		tot := evaluated[i].TechScore*(b.WeightTechPct/100.0) +
			evaluated[i].BizScore*(b.WeightBizPct/100.0) +
			evaluated[i].PriceScore*(b.WeightPricePct/100.0)
		evaluated[i].TotalScore = t50EamScmRound2(tot)
		if evaluated[i].TotalScore > bestScore || (math.Abs(evaluated[i].TotalScore-bestScore) < 0.001 && bestIdx >= 0 && evaluated[i].QuoteWan < evaluated[bestIdx].QuoteWan) {
			bestScore = evaluated[i].TotalScore
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		for i := range evaluated {
			evaluated[i].IsWinner = (i == bestIdx)
		}
		b.WinnerCode = evaluated[bestIdx].SupplierCode
		b.WinnerName = evaluated[bestIdx].SupplierName
		b.WinQuoteWan = evaluated[bestIdx].QuoteWan
		b.SaveAmountWan = t50EamScmRound2(b.BudgetCapWan - b.WinQuoteWan)
		b.SaveRatePct = t50EamScmRound2(b.SaveAmountWan / b.BudgetCapWan * 100.0)
		if b.BidStatus != "awarded" && b.BidStatus != "cancelled" {
			if validCount >= 2 {
				b.BidStatus = "recommended"
			} else {
				b.BidStatus = "evaluating"
			}
		}
	} else {
		b.WinnerCode = ""
		b.WinnerName = ""
		b.WinQuoteWan = 0
		b.SaveAmountWan = 0
		b.SaveRatePct = 0
		if b.BidStatus != "awarded" && b.BidStatus != "cancelled" {
			b.BidStatus = "evaluating"
		}
	}

	rawJSON, err := json.Marshal(evaluated)
	if err != nil {
		return nil, 0, err
	}
	b.QuotesJson = string(rawJSON)
	return evaluated, validCount, nil
}

// t50EamScmCalcVmi 计算再订货点 ROP、可用天数、建议补货量与告警级别
func t50EamScmCalcVmi(s *T50ChemVmiStock) {
	if s.CurrentStockT < 0 {
		s.CurrentStockT = 0
	}
	if s.AvgDailyUseT < 0 {
		s.AvgDailyUseT = 0
	}
	if s.LeadTimeDays < 0 {
		s.LeadTimeDays = 0
	}
	if s.SafetyDays < 0 {
		s.SafetyDays = 0
	}
	if s.PendingOrderT < 0 {
		s.PendingOrderT = 0
	}
	s.RopPointT = t50EamScmRound2(s.AvgDailyUseT * (s.LeadTimeDays + s.SafetyDays))
	if s.AvgDailyUseT > 0 {
		s.DaysOfSupply = t50EamScmRound2(s.CurrentStockT / s.AvgDailyUseT)
	} else {
		s.DaysOfSupply = 999
	}
	if s.CurrentStockT <= s.RopPointT {
		target := s.MaxCapT * 0.85
		sug := target - s.CurrentStockT - s.PendingOrderT
		if sug < 0 {
			sug = 0
		}
		s.SuggestedOrderT = t50EamScmRound2(sug)
	} else {
		s.SuggestedOrderT = 0
	}

	switch {
	case s.AvgDailyUseT > 0 && s.DaysOfSupply < s.SafetyDays:
		s.StockAlert = "critical_low"
	case s.CurrentStockT <= s.RopPointT:
		s.StockAlert = "rop_reorder"
	default:
		s.StockAlert = "normal"
	}
}

func t50EamScmParseQuotes(raw string) ([]t50EamScmBidQuote, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []t50EamScmBidQuote{}, nil
	}
	var out []t50EamScmBidQuote
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("供应商报价清单 JSON 格式不正确")
	}
	return out, nil
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50EamScm(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50FixedAssetCard{},
			&T50RcmOilHealth{},
			&T50ScmSupplier{},
			&T50ScmBidding{},
			&T50ChemVmiStock{},
		); err != nil {
			fmt.Println("t50eamscm automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50EamScmDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t50-eam-scm", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "material"))

	// 综合总览（按 equip / material 权限裁剪）
	bizR(g, "GET", "/overview", "EAM资产折旧RCM与供应链招采VMI总览", h.t50EamScmOverview)
	bizR(g, "GET", "/link-options", "查询EAM关联设备与工程下拉选项", h.t50EamScmLinkOptions)

	// 1. EAM 固定资产全生命周期折旧卡片与大修资本化
	needEquipWrite := bizNeedAny("equip.inspect.edit", "equip.spare.txn", "equip.asset.edit")
	needEquipWo := bizNeedAny("equip.inspect.towo", "equip.inspect.edit", "equip.spare.txn")
	bizR(g, "GET", "/assets", "查询固定资产折旧卡片台账", bizMenuGuard("equip"), h.t50EamScmAssetList)
	bizR(g, "GET", "/assets/:id/detail", "查询固定资产卡片折旧详情与预测曲线", bizMenuGuard("equip"), h.t50EamScmAssetDetail)
	bizR(g, "POST", "/assets", "新增固定资产卡片", bizMenuGuard("equip"), needEquipWrite, h.t50EamScmAssetCreate)
	bizR(g, "POST", "/assets/sync-from-projects", "从已转固工程幂等补建折旧卡片", bizMenuGuard("equip"), needEquipWrite, h.t50EamScmSyncAssetsFromProjects)
	bizR(g, "POST", "/assets/:id/depreciate", "按月计提固定资产折旧", bizMenuGuard("equip"), needEquipWrite, h.t50EamScmAssetDepreciate)
	bizR(g, "POST", "/assets/:id/capitalize", "固定资产大修支出资本化判定与入账", bizMenuGuard("equip"), needEquipWrite, h.t50EamScmAssetCapitalize)

	// 2. RCM 旋转机械可靠性（MTBF/MTTR/OEE）与润滑油液铁谱化验
	bizR(g, "GET", "/rcm-healths", "查询RCM可靠性与油液铁谱台账", bizMenuGuard("equip"), h.t50EamScmRcmList)
	bizR(g, "GET", "/rcm-healths/:id/detail", "查询RCM油液诊断详情与历史曲线", bizMenuGuard("equip"), h.t50EamScmRcmDetail)
	bizR(g, "POST", "/rcm-healths", "录入RCM油液铁谱检测记录", bizMenuGuard("equip"), needEquipWrite, h.t50EamScmRcmCreate)
	bizR(g, "POST", "/rcm-healths/:id/create-wo", "RCM高风险设备一键派预测性检修工单", bizMenuGuard("equip"), needEquipWo, h.t50EamScmRcmCreateWO)

	// 3. 水务供应链合格供应商绩效与自动冻结
	needScmSupWrite := bizNeedAny("material.supplier.edit", "material.purchase.approve")
	needScmBidWrite := bizNeedAny("material.purchase.apply", "material.purchase.approve", "material.supplier.edit")
	needScmAward := bizNeedAny("material.purchase.approve", "material.supplier.edit")
	needScmVmiWrite := bizNeedAny("material.txn", "material.purchase.apply", "material.item.edit")

	bizR(g, "GET", "/suppliers", "查询合格供应商绩效与ABCD冻结台账", bizMenuGuard("material"), h.t50EamScmSupplierList)
	bizR(g, "POST", "/suppliers", "新增供应商并自动计算ABCD评级", bizMenuGuard("material"), needScmSupWrite, h.t50EamScmSupplierCreate)
	bizR(g, "POST", "/suppliers/:id/rate", "更新供应商四维评分与自动冻结", bizMenuGuard("material"), needScmSupWrite, h.t50EamScmSupplierRate)

	// 4. 招采比价多供应商评分矩阵与定标
	bizR(g, "GET", "/biddings", "查询招采比价项目台账", bizMenuGuard("material"), h.t50EamScmBiddingList)
	bizR(g, "GET", "/biddings/:id/detail", "查询招采综合评分比价矩阵详情", bizMenuGuard("material"), h.t50EamScmBiddingDetail)
	bizR(g, "POST", "/biddings", "新建招采比价评分项目", bizMenuGuard("material"), needScmBidWrite, h.t50EamScmBiddingCreate)
	bizR(g, "POST", "/biddings/:id/award", "招采项目异人定标审批", bizMenuGuard("material"), needScmAward, h.t50EamScmBiddingAward)

	// 5. 药剂 VMI 安全库存与再订货点（ROP）智补
	bizR(g, "GET", "/vmi-stocks", "查询药剂VMI再订货点智补台账", bizMenuGuard("material"), h.t50EamScmVmiList)
	bizR(g, "POST", "/vmi-stocks", "新增药剂VMI库存监控条目", bizMenuGuard("material"), needScmVmiWrite, h.t50EamScmVmiCreate)
	bizR(g, "POST", "/vmi-stocks/:id/replenish", "触发药剂VMI安全补货下单", bizMenuGuard("material"), needScmVmiWrite, h.t50EamScmVmiReplenish)
}

// ---------------------------------------------------------------- 综合总览

func (h *H) t50EamScmOverview(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	canEquip := b.admin() || b.menus["equip"]
	canMat := b.admin() || b.menus["material"]

	plantIDs := sc.PlantIDs
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || v == 0 || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站综合总览数据")
			return
		}
		plantIDs = []uint{uint(v)}
	}

	charts := gin.H{}
	out := gin.H{"charts": charts}

	if canEquip {
		var totalOrigWan, totalAccumWan, totalNetWan, totalMonthlyDepWan, totalCapRepairWan float64
		var assetCount, rcmAlertCount, rcmDCnt, rcmCCnt int
		var oeeSum, mtbfSum float64
		var rcmCount int
		catOrder := []string{"process_equip", "power_equip", "pipe_civil", "instrument_it"}
		catAgg := map[string]*struct{ orig, accum, net float64 }{}
		for _, k := range catOrder {
			catAgg[k] = &struct{ orig, accum, net float64 }{}
		}
		rcmChart := []gin.H{}

		if len(plantIDs) > 0 {
			var assets []T50FixedAssetCard
			h.DB.Where("plant_id IN ?", plantIDs).Order("id ASC").Find(&assets)
			assetCount = len(assets)
			for _, a := range assets {
				totalOrigWan += a.OriginalValWan
				totalAccumWan += a.AccumDepWan
				totalNetWan += a.NetBookValWan
				totalMonthlyDepWan += a.MonthlyDepWan
				totalCapRepairWan += a.CapitalizedRepairWan
				if bucket, ok := catAgg[a.AssetCategory]; ok {
					bucket.orig += a.OriginalValWan
					bucket.accum += a.AccumDepWan
					bucket.net += a.NetBookValWan
				}
			}

			var rcms []T50RcmOilHealth
			h.DB.Where("plant_id IN ?", plantIDs).Order("iron_wear_ppm DESC, id DESC").Find(&rcms)
			rcmCount = len(rcms)
			for _, r := range rcms {
				oeeSum += r.OeePct
				mtbfSum += r.MtbfHours
				if r.RcmGrade == "D_immediate_stop" {
					rcmDCnt++
					rcmAlertCount++
				} else if r.RcmGrade == "C_plan_overhaul" {
					rcmCCnt++
					rcmAlertCount++
				}
				if len(rcmChart) < 12 {
					rcmChart = append(rcmChart, gin.H{
						"id":          r.ID,
						"assetCode":   r.AssetCode,
						"assetName":   r.AssetName,
						"mtbfHours":   r.MtbfHours,
						"oeePct":      r.OeePct,
						"ironWearPpm": r.IronWearPpm,
						"oilWaterPpm": r.OilWaterPpm,
						"rcmGrade":    r.RcmGrade,
					})
				}
			}
		}

		assetCatChart := make([]gin.H, 0, len(catOrder))
		for _, k := range catOrder {
			agg := catAgg[k]
			assetCatChart = append(assetCatChart, gin.H{
				"category":   k,
				"label":      t50EamScmAssetCats[k],
				"origWan":    t50EamScmRound2(agg.orig),
				"accumWan":   t50EamScmRound2(agg.accum),
				"netBookWan": t50EamScmRound2(agg.net),
			})
		}

		avgOee := 0.0
		avgMtbf := 0.0
		if rcmCount > 0 {
			avgOee = t50EamScmRound2(oeeSum / float64(rcmCount))
			avgMtbf = t50EamScmRound2(mtbfSum / float64(rcmCount))
		}
		depRatioPct := 0.0
		if totalOrigWan > 0 {
			depRatioPct = t50EamScmRound2(totalAccumWan / totalOrigWan * 100.0)
		}

		out["eam"] = gin.H{
			"assetCount":         assetCount,
			"totalOriginalWan":   t50EamScmRound2(totalOrigWan),
			"totalAccumDepWan":   t50EamScmRound2(totalAccumWan),
			"totalNetBookWan":    t50EamScmRound2(totalNetWan),
			"totalMonthlyDepWan": t50EamScmRound2(totalMonthlyDepWan),
			"totalCapRepairWan":  t50EamScmRound2(totalCapRepairWan),
			"depRatioPct":        depRatioPct,
			"rcmCount":           rcmCount,
			"rcmAlertCount":      rcmAlertCount,
			"rcmGradeDCount":     rcmDCnt,
			"rcmGradeCCount":     rcmCCnt,
			"avgOeePct":          avgOee,
			"avgMtbfHours":       avgMtbf,
		}
		charts["assetByCategory"] = assetCatChart
		charts["rcmHealth"] = rcmChart
	}

	if canMat {
		gradeCounts := map[string]int{"A": 0, "B": 0, "C": 0, "D": 0}
		frozenCount := 0
		var sups []T50ScmSupplier
		if len(plantIDs) > 0 {
			h.DB.Where("plant_id = 0 OR plant_id IN ?", plantIDs).Order("total_score DESC, id ASC").Find(&sups)
		} else {
			h.DB.Where("plant_id = 0").Order("total_score DESC, id ASC").Find(&sups)
		}
		for _, s := range sups {
			gradeCounts[s.RatingGrade]++
			if s.FrozenFlag {
				frozenCount++
			}
		}

		var bidCount, awardedCount int
		var totalSaveWan, saveRateSum float64
		var awardedRateCnt int
		bidChart := []gin.H{}
		vmiChart := []gin.H{}
		var vmiCount, vmiRopCount, vmiCriticalCount int
		var totalSuggestedWan float64

		if len(plantIDs) > 0 {
			var bids []T50ScmBidding
			h.DB.Where("plant_id IN ?", plantIDs).Order("id DESC").Find(&bids)
			bidCount = len(bids)
			for _, bd := range bids {
				if bd.BidStatus == "awarded" {
					awardedCount++
				}
				if bd.WinQuoteWan > 0 {
					totalSaveWan += bd.SaveAmountWan
					saveRateSum += bd.SaveRatePct
					awardedRateCnt++
				}
				if len(bidChart) < 10 {
					bidChart = append(bidChart, gin.H{
						"bidCode":       bd.BidCode,
						"bidTitle":      bd.BidTitle,
						"budgetCapWan":  bd.BudgetCapWan,
						"winQuoteWan":   bd.WinQuoteWan,
						"saveAmountWan": bd.SaveAmountWan,
						"saveRatePct":   bd.SaveRatePct,
						"bidStatus":     bd.BidStatus,
					})
				}
			}

			var stocks []T50ChemVmiStock
			h.DB.Where("plant_id IN ?", plantIDs).Order("days_of_supply ASC, id ASC").Find(&stocks)
			vmiCount = len(stocks)
			for _, st := range stocks {
				if st.StockAlert == "critical_low" {
					vmiCriticalCount++
					vmiRopCount++
				} else if st.StockAlert == "rop_reorder" {
					vmiRopCount++
				}
				if st.SuggestedOrderT > 0 && st.UnitPriceYuanT > 0 {
					totalSuggestedWan += st.SuggestedOrderT * st.UnitPriceYuanT / 10000.0
				}
				if len(vmiChart) < 12 {
					vmiChart = append(vmiChart, gin.H{
						"id":              st.ID,
						"stockCode":       st.StockCode,
						"chemName":        st.ChemName,
						"specGrade":       st.SpecGrade,
						"currentStockT":   st.CurrentStockT,
						"ropPointT":       st.RopPointT,
						"maxCapT":         st.MaxCapT,
						"daysOfSupply":    st.DaysOfSupply,
						"stockAlert":      st.StockAlert,
						"suggestedOrderT": st.SuggestedOrderT,
					})
				}
			}
		}

		avgSaveRate := 0.0
		if awardedRateCnt > 0 {
			avgSaveRate = t50EamScmRound2(saveRateSum / float64(awardedRateCnt))
		}
		supGradeChart := make([]gin.H, 0, len(t50EamScmGradeOrder))
		for _, gr := range t50EamScmGradeOrder {
			supGradeChart = append(supGradeChart, gin.H{"grade": gr, "count": gradeCounts[gr]})
		}

		out["scm"] = gin.H{
			"supplierCount":     len(sups),
			"gradeCounts":       gradeCounts,
			"frozenCount":       frozenCount,
			"bidCount":          bidCount,
			"awardedCount":      awardedCount,
			"totalSaveWan":      t50EamScmRound2(totalSaveWan),
			"avgSaveRatePct":    avgSaveRate,
			"vmiCount":          vmiCount,
			"vmiRopCount":       vmiRopCount,
			"vmiCriticalCount":  vmiCriticalCount,
			"totalSuggestedWan": t50EamScmRound2(totalSuggestedWan),
		}
		charts["supplierGrades"] = supGradeChart
		charts["bidSavings"] = bidChart
		charts["vmiRopCompare"] = vmiChart
	}

	resp.OK(c, out)
}

// ---------------------------------------------------------------- 1. 固定资产折旧卡片与大修资本化

func (h *H) t50EamScmAssetList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50EamScmParsePage(c)
	q := h.DB.Model(&T50FixedAssetCard{})
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50FixedAssetCard{}, "total": 0})
		return
	}
	q = q.Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t50EamScmCheckPlantQuery(c, sc, q, "固定资产卡片")
	if !ok {
		return
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("asset_category = ?", cat)
	}
	if method := strings.TrimSpace(c.Query("depMethod")); method != "" {
		q = q.Where("dep_method = ?", method)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("asset_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("asset_code LIKE ? OR asset_name LIKE ? OR custodian_name LIKE ?", like, like, like)
	}
	var all []T50FixedAssetCard
	if err := q.Order("id ASC").Find(&all).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询固定资产卡片失败："+err.Error())
		return
	}
	pnames := t50EamScmPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pnames[all[i].PlantID]
	}
	resp.OK(c, gin.H{"list": t50EamScmPageSlice(all, page, size), "total": len(all)})
}

func (h *H) t50EamScmAssetDetail(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var row T50FixedAssetCard
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "固定资产卡片不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站固定资产卡片")
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	totalMonths := row.UsefulYears * 12
	salvageWan := t50EamScmSalvageWan(&row)
	depProgressPct := 0.0
	if totalMonths > 0 {
		depProgressPct = t50EamScmRound2(float64(row.DepreciatedMonths) / float64(totalMonths) * 100.0)
	}
	nextDep, switchStraight := t50EamScmComputeNextDep(row.OriginalValWan, row.SalvageRatePct, row.UsefulYears, row.DepreciatedMonths, row.AccumDepWan, row.DepMethod)
	fullyDep := row.DepreciatedMonths >= totalMonths || row.NetBookValWan <= salvageWan+0.0001
	var rcmList []T50RcmOilHealth
	h.DB.Where("asset_id = ?", row.ID).Order("oil_sample_date DESC, id DESC").Find(&rcmList)
	formulaText := ""
	if row.DepMethod == "double_declining" {
		if switchStraight {
			formulaText = fmt.Sprintf("双倍余额递减法（已进入最后2年改用直线法）：月折旧 = (净值 %.4f - 净残值 %.4f) ÷ 剩余 %d 月 = %.4f 万元", row.NetBookValWan, salvageWan, totalMonths-row.DepreciatedMonths, nextDep)
		} else {
			formulaText = fmt.Sprintf("双倍余额递减法：月折旧 = 账面净值 %.4f × (2 ÷ %d月) = %.4f 万元", row.NetBookValWan, totalMonths, nextDep)
		}
	} else {
		formulaText = fmt.Sprintf("年限平均法（直线法）：月折旧 = 原值 %.4f × (1 - %.1f%%) ÷ %d月 = %.4f 万元", row.OriginalValWan, row.SalvageRatePct, totalMonths, nextDep)
	}
	resp.OK(c, gin.H{
		"asset":              row,
		"salvageWan":         salvageWan,
		"totalMonths":        totalMonths,
		"remainingMonths":    int(math.Max(0, float64(totalMonths-row.DepreciatedMonths))),
		"depProgressPct":     depProgressPct,
		"nextMonthlyDepWan":  nextDep,
		"switchStraight":     switchStraight,
		"fullyDepreciated":   fullyDep,
		"formulaText":        formulaText,
		"capitalizeThreshWan": t50EamScmRound2(row.OriginalValWan * 0.20),
		"schedule":           t50EamScmProjectSchedule(&row, 12),
		"rcmHistory":         rcmList,
	})
}

func (h *H) t50EamScmAssetCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		AssetCode      string  `json:"assetCode"`
		PlantID        uint    `json:"plantId"`
		AssetName      string  `json:"assetName"`
		AssetCategory  string  `json:"assetCategory"`
		OriginalValWan float64 `json:"originalValWan"`
		SalvageRatePct float64 `json:"salvageRatePct"`
		UsefulYears    int     `json:"usefulYears"`
		DepMethod      string  `json:"depMethod"`
		CommissionDate string  `json:"commissionDate"`
		AssetStatus    string  `json:"assetStatus"`
		CustodianName  string  `json:"custodianName"`
		Note           string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建固定资产卡片")
		return
	}
	name := t50EamScmClip(req.AssetName, 128)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "资产名称不能为空")
		return
	}
	if _, ok := t50EamScmAssetCats[req.AssetCategory]; !ok {
		resp.Fail(c, http.StatusBadRequest, "资产类别不合法")
		return
	}
	if !t50EamScmFinite(req.OriginalValWan) || req.OriginalValWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "资产原值必须大于 0 万元")
		return
	}
	if req.SalvageRatePct == 0 {
		req.SalvageRatePct = 5
	}
	if !t50EamScmFinite(req.SalvageRatePct) || req.SalvageRatePct < 0 || req.SalvageRatePct > 30 {
		resp.Fail(c, http.StatusBadRequest, "预计净残值率须在 0%~30% 之间")
		return
	}
	if req.UsefulYears < 1 || req.UsefulYears > 50 {
		resp.Fail(c, http.StatusBadRequest, "折旧年限须在 1~50 年之间")
		return
	}
	if !t50EamScmDepMethods[req.DepMethod] {
		req.DepMethod = "straight_line"
	}
	if !t50EamScmAssetStatuses[req.AssetStatus] {
		req.AssetStatus = "in_use"
	}
	commDate := strings.TrimSpace(req.CommissionDate)
	if !t50EamScmValidDate(commDate) {
		commDate = bizNow().Format("2006-01-02")
	}
	code := t50EamScmClip(req.AssetCode, 48)
	if code == "" {
		code = t50EamScmNextCode("FA")
	}
	row := T50FixedAssetCard{
		AssetCode:      code,
		PlantID:        req.PlantID,
		AssetName:      name,
		AssetCategory:  req.AssetCategory,
		OriginalValWan: t50EamScmRound2(req.OriginalValWan),
		SalvageRatePct: t50EamScmRound2(req.SalvageRatePct),
		UsefulYears:    req.UsefulYears,
		DepMethod:      req.DepMethod,
		CommissionDate: commDate,
		AssetStatus:    req.AssetStatus,
		CustodianName:  t50EamScmClip(req.CustodianName, 64),
		Note:           t50EamScmClip(req.Note, 500),
	}
	t50EamScmSyncAssetMetrics(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "创建固定资产卡片失败（编码可能重复）："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t50EamScmLinkOptions(c *gin.Context) {
	sc := mw.Get(c)
	devices := []model.Device{}
	projects := []T41WaterProject{}
	if sc != nil && len(sc.PlantIDs) > 0 {
		if h.DB.Migrator().HasTable(&model.Device{}) {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id DESC").Limit(80).Find(&devices)
		}
		if h.DB.Migrator().HasTable(&T41WaterProject{}) {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id DESC").Find(&projects)
		}
	}
	resp.OK(c, gin.H{
		"devices":  devices,
		"projects": projects,
	})
}

func (h *H) t50EamScmSyncAssetsFromProjects(c *gin.Context) {
	sc := mw.Get(c)
	if sc == nil || len(sc.PlantIDs) == 0 || !h.DB.Migrator().HasTable(&T41WaterProject{}) {
		resp.OK(c, gin.H{"createdCount": 0, "skippedCount": 0})
		return
	}
	var projects []T41WaterProject
	h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "transferred").Order("id ASC").Find(&projects)

	hasDevTable := h.DB.Migrator().HasTable(&model.Device{})
	commDate := bizNow().Format("2006-01-02")
	actor := t50EamScmActor(c)
	createdCount := 0
	skippedCount := 0

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, p := range projects {
			var devs []model.Device
			if hasDevTable && strings.TrimSpace(p.AssetPrefix) != "" {
				tx.Where("plant_id = ? AND code LIKE ?", p.PlantID, strings.TrimSpace(p.AssetPrefix)+"-%").Order("id ASC").Find(&devs)
			}
			if len(devs) > 0 {
				unitVal := (p.ContractWan + p.ChangeAccumWan) / float64(len(devs))
				if unitVal <= 0 {
					unitVal = math.Max(10, p.BudgetWan/float64(len(devs)))
				}
				unitVal = t50EamScmRound2(unitVal)
				for i, dev := range devs {
					assetCode := t50EamScmClip(fmt.Sprintf("FA-PRJ-%s-%d", p.ProjCode, i+1), 48)
					var exist int64
					tx.Model(&T50FixedAssetCard{}).Where("asset_code = ?", assetCode).Count(&exist)
					if exist > 0 {
						skippedCount++
						continue
					}
					card := T50FixedAssetCard{
						AssetCode:      assetCode,
						PlantID:        p.PlantID,
						AssetName:      t50EamScmClip(dev.Name, 128),
						AssetCategory:  t41MapAssetCategory(dev.Category),
						OriginalValWan: unitVal,
						SalvageRatePct: 5,
						UsefulYears:    15,
						DepMethod:      "straight_line",
						CommissionDate: commDate,
						AssetStatus:    "in_use",
						CustodianName:  t50EamScmClip(actor, 64),
						Note:           t50EamScmClip(fmt.Sprintf("已转固工程补建折旧卡（工程 %s · %s）", p.ProjCode, p.ProjName), 512),
						EquipmentID:    dev.ID,
						EquipmentCode:  t50EamScmClip(dev.Code, 64),
						ProjectID:      p.ID,
						ProjectCode:    t50EamScmClip(p.ProjCode, 64),
					}
					t50EamScmSyncAssetMetrics(&card)
					if err := tx.Create(&card).Error; err != nil {
						return err
					}
					createdCount++
				}
				continue
			}

			// 若已转固工程暂无关联设备明细，则按工程整体幂等补建一张折旧卡片
			assetCode := t50EamScmClip(fmt.Sprintf("FA-PRJ-%s-1", p.ProjCode), 48)
			var exist int64
			tx.Model(&T50FixedAssetCard{}).Where("asset_code = ? OR project_id = ?", assetCode, p.ID).Count(&exist)
			if exist > 0 {
				skippedCount++
				continue
			}
			val := p.ContractWan + p.ChangeAccumWan
			if val <= 0 {
				val = math.Max(10, p.BudgetWan)
			}
			card := T50FixedAssetCard{
				AssetCode:      assetCode,
				PlantID:        p.PlantID,
				AssetName:      t50EamScmClip(p.ProjName, 128),
				AssetCategory:  t41MapAssetCategory(p.ProjType),
				OriginalValWan: t50EamScmRound2(val),
				SalvageRatePct: 5,
				UsefulYears:    15,
				DepMethod:      "straight_line",
				CommissionDate: commDate,
				AssetStatus:    "in_use",
				CustodianName:  t50EamScmClip(actor, 64),
				Note:           t50EamScmClip(fmt.Sprintf("已转固工程补建折旧卡（工程 %s · %s）", p.ProjCode, p.ProjName), 512),
				ProjectID:      p.ID,
				ProjectCode:    t50EamScmClip(p.ProjCode, 64),
			}
			t50EamScmSyncAssetMetrics(&card)
			if err := tx.Create(&card).Error; err != nil {
				return err
			}
			createdCount++
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "补建工程折旧卡片失败："+err.Error())
		return
	}
	resp.OK(c, gin.H{"createdCount": createdCount, "skippedCount": skippedCount})
}

func (h *H) t50EamScmAssetDepreciate(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		Period string `json:"period"`
		Note   string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)

	var row T50FixedAssetCard
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "固定资产卡片不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站固定资产卡片")
		return
	}
	if row.AssetStatus == "scrapped" {
		resp.Fail(c, http.StatusBadRequest, "已报废固定资产禁止计提折旧")
		return
	}
	salvageWan := t50EamScmSalvageWan(&row)
	totalMonths := row.UsefulYears * 12
	if row.DepreciatedMonths >= totalMonths || row.NetBookValWan <= salvageWan+0.0001 {
		resp.Fail(c, http.StatusBadRequest, "该资产已提足折旧并到达预计净残值下限，无需继续计提")
		return
	}
	periodDep, switchStraight := t50EamScmComputeNextDep(row.OriginalValWan, row.SalvageRatePct, row.UsefulYears, row.DepreciatedMonths, row.AccumDepWan, row.DepMethod)
	if periodDep <= 0 {
		resp.Fail(c, http.StatusBadRequest, "当前可计提折旧额为 0，已达到净残值保护下限")
		return
	}
	maxDep := t50EamScmRound4(row.OriginalValWan - salvageWan)
	if row.AccumDepWan+periodDep > maxDep {
		periodDep = t50EamScmRound4(maxDep - row.AccumDepWan)
	}
	row.DepreciatedMonths++
	row.AccumDepWan = t50EamScmRound4(row.AccumDepWan + periodDep)
	t50EamScmSyncAssetMetrics(&row)
	if note := t50EamScmClip(req.Note, 120); note != "" {
		row.Note = t50EamScmClip(fmt.Sprintf("%s｜%s计提%.4f万:%s", row.Note, bizNow().Format("2006-01"), periodDep, note), 500)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "计提折旧落库失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	fully := row.DepreciatedMonths >= row.UsefulYears*12 || row.NetBookValWan <= salvageWan+0.0001
	resp.OK(c, gin.H{
		"asset":            row,
		"periodDepWan":     periodDep,
		"salvageWan":       salvageWan,
		"switchStraight":   switchStraight,
		"remainingMonths":  int(math.Max(0, float64(row.UsefulYears*12-row.DepreciatedMonths))),
		"fullyDepreciated": fully,
	})
}

func (h *H) t50EamScmAssetCapitalize(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		RepairAmountWan float64 `json:"repairAmountWan"`
		ExtendYears     int     `json:"extendYears"`
		Note            string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	var row T50FixedAssetCard
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "固定资产卡片不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站固定资产卡片")
		return
	}
	if row.AssetStatus == "scrapped" {
		resp.Fail(c, http.StatusBadRequest, "已报废固定资产不允许大修资本化")
		return
	}
	if !t50EamScmFinite(req.RepairAmountWan) || req.RepairAmountWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "大修支出金额必须大于 0 万元")
		return
	}
	if req.ExtendYears < 0 || req.ExtendYears > 30 {
		resp.Fail(c, http.StatusBadRequest, "延长使用年限须在 0~30 年之间")
		return
	}
	ratioPct := req.RepairAmountWan / row.OriginalValWan * 100.0
	exceeds20 := req.RepairAmountWan > row.OriginalValWan*0.20
	extends2 := req.ExtendYears >= 2
	if !exceeds20 && !extends2 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("依据企业会计准则，大修支出未超过资产原值的 20%%（当前占 %.2f%%）且未延长使用寿命 ≥ 2 年（当前延长 %d 年），请费用化计入当期维保成本", ratioPct, req.ExtendYears))
		return
	}

	oldOrig := row.OriginalValWan
	oldMonthly := row.MonthlyDepWan
	row.OriginalValWan = t50EamScmRound2(row.OriginalValWan + req.RepairAmountWan)
	row.CapitalizedRepairWan = t50EamScmRound2(row.CapitalizedRepairWan + req.RepairAmountWan)
	row.UsefulYears += req.ExtendYears
	row.AssetStatus = "in_use"
	reasonTag := fmt.Sprintf("[%s 大修资本化 +%.2f万/延寿%d年]", bizNow().Format("2006-01-02"), req.RepairAmountWan, req.ExtendYears)
	if n := t50EamScmClip(req.Note, 180); n != "" {
		reasonTag += " " + n
	}
	row.Note = t50EamScmClip(strings.TrimSpace(row.Note+"；"+reasonTag), 500)
	t50EamScmSyncAssetMetrics(&row)
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "大修资本化入账失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{
		"asset":            row,
		"oldOriginalWan":   oldOrig,
		"newOriginalWan":   row.OriginalValWan,
		"oldMonthlyDepWan": oldMonthly,
		"newMonthlyDepWan": row.MonthlyDepWan,
		"ratioPct":         t50EamScmRound2(ratioPct),
		"triggerRule":      map[bool]string{true: "支出超原值20%", false: "延长寿命≥2年"}[exceeds20],
	})
}

// ---------------------------------------------------------------- 2. RCM 可靠性与润滑油液铁谱化验

func (h *H) t50EamScmRcmList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50EamScmParsePage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50RcmOilHealth{}, "total": 0})
		return
	}
	q := h.DB.Model(&T50RcmOilHealth{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t50EamScmCheckPlantQuery(c, sc, q, "RCM油液化验台账")
	if !ok {
		return
	}
	if gr := strings.TrimSpace(c.Query("grade")); gr != "" {
		q = q.Where("rcm_grade = ?", gr)
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("record_code LIKE ? OR asset_code LIKE ? OR asset_name LIKE ? OR fmea_mode LIKE ?", like, like, like, like)
	}
	var all []T50RcmOilHealth
	if err := q.Order("CASE WHEN rcm_grade='D_immediate_stop' THEN 0 WHEN rcm_grade='C_plan_overhaul' THEN 1 WHEN rcm_grade='B_watch' THEN 2 ELSE 3 END, iron_wear_ppm DESC, id DESC").Find(&all).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询RCM油液化验台账失败："+err.Error())
		return
	}
	pnames := t50EamScmPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pnames[all[i].PlantID]
	}
	resp.OK(c, gin.H{"list": t50EamScmPageSlice(all, page, size), "total": len(all)})
}

func (h *H) t50EamScmRcmDetail(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var row T50RcmOilHealth
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "RCM油液诊断记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站RCM油液诊断记录")
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	var asset *T50FixedAssetCard
	if row.AssetID > 0 {
		var a T50FixedAssetCard
		if h.DB.Limit(1).Find(&a, row.AssetID); a.ID > 0 {
			asset = &a
		}
	}
	viscDevPct := t50EamScmRound2((row.OilViscosityCst - t50EamScmNominalViscosityCst) / t50EamScmNominalViscosityCst * 100.0)
	indicators := []gin.H{
		{
			"key": "viscosity", "name": "40℃运动粘度", "value": row.OilViscosityCst, "unit": "cSt",
			"threshold": "46 ±15% (39.1~52.9)",
			"status": map[bool]string{true: "danger", false: map[bool]string{true: "warn", false: "ok"}[math.Abs(viscDevPct) > 8]}[math.Abs(viscDevPct) > 15],
		},
		{
			"key": "water", "name": "水分含量", "value": row.OilWaterPpm, "unit": "ppm",
			"threshold": "≤250正常 / >500乳化 / ≥800停机",
			"status": map[bool]string{true: "danger", false: map[bool]string{true: "warn", false: "ok"}[row.OilWaterPpm > 250]}[row.OilWaterPpm > 500],
		},
		{
			"key": "iron", "name": "铁谱磨粒浓度", "value": row.IronWearPpm, "unit": "ppm",
			"threshold": "≤60正常 / >100磨损 / ≥180危急",
			"status": map[bool]string{true: "danger", false: map[bool]string{true: "warn", false: "ok"}[row.IronWearPpm > 60]}[row.IronWearPpm > 100],
		},
		{
			"key": "temp", "name": "轴承运行温度", "value": row.BearingTempC, "unit": "℃",
			"threshold": "<75正常 / ≥85预警 / ≥95停机",
			"status": map[bool]string{true: "danger", false: map[bool]string{true: "warn", false: "ok"}[row.BearingTempC >= 75]}[row.BearingTempC >= 85],
		},
	}
	var history []T50RcmOilHealth
	if row.AssetID > 0 {
		h.DB.Where("asset_id = ?", row.AssetID).Order("period_month ASC, id ASC").Find(&history)
	}
	resp.OK(c, gin.H{
		"rcm":                 row,
		"gradeLabel":          t50EamScmRcmLabels[row.RcmGrade],
		"nominalViscosityCst": t50EamScmNominalViscosityCst,
		"viscosityDevPct":     viscDevPct,
		"indicators":          indicators,
		"asset":               asset,
		"history":             history,
		"canDispatchWo":       (row.RcmGrade == "C_plan_overhaul" || row.RcmGrade == "D_immediate_stop") && row.WorkOrderID == 0,
	})
}

func (h *H) t50EamScmRcmCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID         uint    `json:"plantId"`
		AssetID         uint    `json:"assetId"`
		PeriodMonth     string  `json:"periodMonth"`
		RunHours        float64 `json:"runHours"`
		FailureCount    int     `json:"failureCount"`
		DowntimeHours   float64 `json:"downtimeHours"`
		OilSampleDate   string  `json:"oilSampleDate"`
		OilViscosityCst float64 `json:"oilViscosityCst"`
		OilWaterPpm     float64 `json:"oilWaterPpm"`
		IronWearPpm     float64 `json:"ironWearPpm"`
		BearingTempC    float64 `json:"bearingTempC"`
		FmeaMode        string  `json:"fmeaMode"`
		ActionAdvice    string  `json:"actionAdvice"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	var asset T50FixedAssetCard
	if req.AssetID > 0 {
		if h.DB.Limit(1).Find(&asset, req.AssetID); asset.ID == 0 {
			resp.Fail(c, http.StatusBadRequest, "关联固定资产卡片不存在")
			return
		}
		req.PlantID = asset.PlantID
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站录入RCM油液检测记录")
		return
	}
	if asset.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择关联的关键旋转机械资产卡片")
		return
	}
	pm := strings.TrimSpace(req.PeriodMonth)
	if !t50EamScmValidPeriod(pm) {
		pm = bizNow().Format("2006-01")
	}
	sd := strings.TrimSpace(req.OilSampleDate)
	if !t50EamScmValidDate(sd) {
		sd = bizNow().Format("2006-01-02")
	}
	if !t50EamScmFinite(req.RunHours) || req.RunHours <= 0 {
		resp.Fail(c, http.StatusBadRequest, "月运行小时必须大于 0")
		return
	}
	if req.FailureCount < 0 || req.DowntimeHours < 0 {
		resp.Fail(c, http.StatusBadRequest, "故障次数与停机时长不得为负数")
		return
	}
	if req.OilViscosityCst <= 0 || req.OilWaterPpm < 0 || req.IronWearPpm < 0 || req.BearingTempC <= 0 {
		resp.Fail(c, http.StatusBadRequest, "油液粘度、水分、磨粒浓度及轴承温度数值不合法")
		return
	}
	row := T50RcmOilHealth{
		RecordCode:      t50EamScmNextCode("RCM"),
		PlantID:         req.PlantID,
		AssetID:         asset.ID,
		AssetCode:       asset.AssetCode,
		AssetName:       asset.AssetName,
		PeriodMonth:     pm,
		RunHours:        t50EamScmRound2(req.RunHours),
		FailureCount:    req.FailureCount,
		DowntimeHours:   t50EamScmRound2(req.DowntimeHours),
		OilSampleDate:   sd,
		OilViscosityCst: t50EamScmRound2(req.OilViscosityCst),
		OilWaterPpm:     t50EamScmRound2(req.OilWaterPpm),
		IronWearPpm:     t50EamScmRound2(req.IronWearPpm),
		BearingTempC:    t50EamScmRound2(req.BearingTempC),
		FmeaMode:        t50EamScmClip(req.FmeaMode, 250),
		ActionAdvice:    t50EamScmClip(req.ActionAdvice, 500),
	}
	t50EamScmCalcRcm(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建RCM油液检测记录失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t50EamScmRcmCreateWO(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var row T50RcmOilHealth
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "RCM油液诊断记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站RCM诊断记录")
		return
	}
	if row.RcmGrade != "C_plan_overhaul" && row.RcmGrade != "D_immediate_stop" {
		resp.Fail(c, http.StatusBadRequest, "仅 C级（计划检修）或 D级（立即停机）设备允许派生预测性检修工单")
		return
	}
	if row.WorkOrderID > 0 {
		resp.Fail(c, http.StatusBadRequest, "该诊断记录已关联工单 "+row.WorkOrderCode+"，请勿重复派单")
		return
	}
	if !h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		resp.Fail(c, http.StatusBadRequest, "当前环境未初始化工单表")
		return
	}
	actor := t50EamScmActor(c)
	now := bizNow()
	prio := 2
	due := now.Add(72 * time.Hour)
	if row.RcmGrade == "D_immediate_stop" {
		prio = 1
		due = now.Add(12 * time.Hour)
	}
	var createdWO model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		wo := model.WorkOrder{
			Code:     t50EamScmNextCode("WO-RCM"),
			PlantID:  row.PlantID,
			OrgPath:  t50EamScmOrgPath(tx, row.PlantID),
			Type:     "维修",
			Title:    t50EamScmClip(fmt.Sprintf("RCM预测性检修：%s（%s）", row.AssetName, t50EamScmRcmLabels[row.RcmGrade]), 255),
			Content:  fmt.Sprintf("关联RCM记录：%s\n资产编码：%s\n油液检测：粘度 %.1f cSt / 水分 %.0f ppm / 铁谱磨粒 %.0f ppm / 轴温 %.1f ℃\nMTBF：%.1f h / MTTR：%.1f h / OEE：%.1f%%\n潜在失效模式：%s\n处置建议：%s", row.RecordCode, row.AssetCode, row.OilViscosityCst, row.OilWaterPpm, row.IronWearPpm, row.BearingTempC, row.MtbfHours, row.MttrHours, row.OeePct, row.FmeaMode, row.ActionAdvice),
			Priority: prio,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		row.WorkOrderID = wo.ID
		row.WorkOrderCode = wo.Code
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		createdWO = wo
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "派生预测性检修工单失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"rcm": row, "workOrder": createdWO})
}

// ---------------------------------------------------------------- 3. 合格供应商 ABCD 绩效与冻结

func (h *H) t50EamScmSupplierList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50EamScmParsePage(c)
	q := h.DB.Model(&T50ScmSupplier{})
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "plantId 参数格式不正确")
			return
		}
		if v > 0 && !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站供应商台账")
			return
		}
		q = q.Where("plant_id = ?", v)
	} else if len(sc.PlantIDs) > 0 {
		q = q.Where("plant_id = 0 OR plant_id IN ?", sc.PlantIDs)
	} else {
		q = q.Where("plant_id = 0")
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if gr := strings.TrimSpace(c.Query("grade")); gr != "" {
		q = q.Where("rating_grade = ?", gr)
	}
	if c.Query("frozenOnly") == "1" {
		q = q.Where("frozen_flag = ?", true)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("supplier_code LIKE ? OR supplier_name LIKE ? OR credit_code LIKE ?", like, like, like)
	}
	var all []T50ScmSupplier
	if err := q.Order("CASE WHEN rating_grade='A' THEN 0 WHEN rating_grade='B' THEN 1 WHEN rating_grade='C' THEN 2 ELSE 3 END, total_score DESC, id ASC").Find(&all).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询供应商绩效台账失败："+err.Error())
		return
	}
	pnames := t50EamScmPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		if all[i].PlantID == 0 {
			all[i].PlantName = "集团共享"
		} else {
			all[i].PlantName = pnames[all[i].PlantID]
		}
	}
	resp.OK(c, gin.H{"list": t50EamScmPageSlice(all, page, size), "total": len(all)})
}

func (h *H) t50EamScmSupplierCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		SupplierCode      string  `json:"supplierCode"`
		PlantID           uint    `json:"plantId"`
		SupplierName      string  `json:"supplierName"`
		Category          string  `json:"category"`
		CreditCode        string  `json:"creditCode"`
		QualityScore      float64 `json:"qualityScore"`
		DeliveryScore     float64 `json:"deliveryScore"`
		PriceScore        float64 `json:"priceScore"`
		ServiceScore      float64 `json:"serviceScore"`
		FreezeReason      string  `json:"freezeReason"`
		AnnualContractWan float64 `json:"annualContractWan"`
		ContactName       string  `json:"contactName"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID > 0 && !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站维护供应商档案")
		return
	}
	name := t50EamScmClip(req.SupplierName, 128)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "供应商名称不能为空")
		return
	}
	if _, ok := t50EamScmSupCats[req.Category]; !ok {
		resp.Fail(c, http.StatusBadRequest, "供应商类别不合法")
		return
	}
	for _, s := range []float64{req.QualityScore, req.DeliveryScore, req.PriceScore, req.ServiceScore} {
		if !t50EamScmFinite(s) || s < 0 || s > 100 {
			resp.Fail(c, http.StatusBadRequest, "四维绩效分值均须在 0~100 之间")
			return
		}
	}
	code := t50EamScmClip(req.SupplierCode, 48)
	if code == "" {
		code = t50EamScmNextCode("SUP")
	}
	row := T50ScmSupplier{
		SupplierCode:      code,
		PlantID:           req.PlantID,
		SupplierName:      name,
		Category:          req.Category,
		CreditCode:        t50EamScmClip(req.CreditCode, 32),
		QualityScore:      t50EamScmRound2(req.QualityScore),
		DeliveryScore:     t50EamScmRound2(req.DeliveryScore),
		PriceScore:        t50EamScmRound2(req.PriceScore),
		ServiceScore:      t50EamScmRound2(req.ServiceScore),
		AnnualContractWan: t50EamScmRound2(math.Max(0, req.AnnualContractWan)),
		ContactName:       t50EamScmClip(req.ContactName, 64),
	}
	t50EamScmCalcSupplier(&row, req.FreezeReason)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "创建供应商失败（编码可能重复）："+err.Error())
		return
	}
	if row.PlantID == 0 {
		row.PlantName = "集团共享"
	} else {
		row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	}
	resp.OK(c, row)
}

func (h *H) t50EamScmSupplierRate(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		QualityScore  float64 `json:"qualityScore"`
		DeliveryScore float64 `json:"deliveryScore"`
		PriceScore    float64 `json:"priceScore"`
		ServiceScore  float64 `json:"serviceScore"`
		FreezeReason  string  `json:"freezeReason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	var row T50ScmSupplier
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "供应商档案不存在")
		return
	}
	if row.PlantID > 0 && !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权评审该厂站供应商")
		return
	}
	for _, s := range []float64{req.QualityScore, req.DeliveryScore, req.PriceScore, req.ServiceScore} {
		if !t50EamScmFinite(s) || s < 0 || s > 100 {
			resp.Fail(c, http.StatusBadRequest, "四维绩效分值均须在 0~100 之间")
			return
		}
	}
	row.QualityScore = t50EamScmRound2(req.QualityScore)
	row.DeliveryScore = t50EamScmRound2(req.DeliveryScore)
	row.PriceScore = t50EamScmRound2(req.PriceScore)
	row.ServiceScore = t50EamScmRound2(req.ServiceScore)
	row.FreezeReason = ""
	t50EamScmCalcSupplier(&row, req.FreezeReason)
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新供应商绩效评级失败："+err.Error())
		return
	}
	if row.PlantID == 0 {
		row.PlantName = "集团共享"
	} else {
		row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 招采比价多维评分决策矩阵

func (h *H) t50EamScmBiddingList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50EamScmParsePage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50ScmBidding{}, "total": 0})
		return
	}
	q := h.DB.Model(&T50ScmBidding{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t50EamScmCheckPlantQuery(c, sc, q, "招采比价项目")
	if !ok {
		return
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("bid_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("bid_code LIKE ? OR bid_title LIKE ? OR winner_name LIKE ?", like, like, like)
	}
	var all []T50ScmBidding
	if err := q.Order("id DESC").Find(&all).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询招采比价台账失败："+err.Error())
		return
	}
	pnames := t50EamScmPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pnames[all[i].PlantID]
	}
	resp.OK(c, gin.H{"list": t50EamScmPageSlice(all, page, size), "total": len(all)})
}

func (h *H) t50EamScmBiddingDetail(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var row T50ScmBidding
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "招采比价项目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站招采比价项目")
		return
	}
	quotes, err := t50EamScmParseQuotes(row.QuotesJson)
	if err != nil {
		quotes = []t50EamScmBidQuote{}
	}
	// 按实时供应商状态动态复核（不修改 DB 已定标记录，仅对未定标项目重算展示）
	liveQuotes := quotes
	validCount := 0
	if row.BidStatus != "awarded" && row.BidStatus != "cancelled" {
		if evaluated, vc, evalErr := t50EamScmEvalBidding(h.DB, &row, quotes); evalErr == nil {
			liveQuotes = evaluated
			validCount = vc
		}
	} else {
		for _, q := range quotes {
			if !q.Disqualified {
				validCount++
			}
		}
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	sort.SliceStable(liveQuotes, func(i, j int) bool {
		if liveQuotes[i].Disqualified != liveQuotes[j].Disqualified {
			return !liveQuotes[i].Disqualified
		}
		if math.Abs(liveQuotes[i].TotalScore-liveQuotes[j].TotalScore) > 0.001 {
			return liveQuotes[i].TotalScore > liveQuotes[j].TotalScore
		}
		return liveQuotes[i].QuoteWan < liveQuotes[j].QuoteWan
	})
	resp.OK(c, gin.H{
		"bidding":       row,
		"quotes":        liveQuotes,
		"validCount":    validCount,
		"disqualCount":  len(liveQuotes) - validCount,
		"canAward":      (row.BidStatus == "evaluating" || row.BidStatus == "recommended") && validCount >= 2,
		"actorName":     t50EamScmActor(c),
	})
}

func (h *H) t50EamScmBiddingCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		BidCode        string              `json:"bidCode"`
		PlantID        uint                `json:"plantId"`
		BidTitle       string              `json:"bidTitle"`
		Category       string              `json:"category"`
		BudgetCapWan   float64             `json:"budgetCapWan"`
		WeightTechPct  float64             `json:"weightTechPct"`
		WeightBizPct   float64             `json:"weightBizPct"`
		WeightPricePct float64             `json:"weightPricePct"`
		Quotes         []t50EamScmBidQuote `json:"quotes"`
		QuotesJson     string              `json:"quotesJson"`
		ApplicantName  string              `json:"applicantName"`
		AwardNote      string              `json:"awardNote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站发起招采比价项目")
		return
	}
	title := t50EamScmClip(req.BidTitle, 160)
	if title == "" {
		resp.Fail(c, http.StatusBadRequest, "招标项目名称不能为空")
		return
	}
	if _, ok := t50EamScmSupCats[req.Category]; !ok {
		req.Category = "chemical"
	}
	quotes := req.Quotes
	if len(quotes) == 0 && strings.TrimSpace(req.QuotesJson) != "" {
		parsed, err := t50EamScmParseQuotes(req.QuotesJson)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
		quotes = parsed
	}
	if len(quotes) == 0 {
		resp.Fail(c, http.StatusBadRequest, "请至少录入 1 家供应商报价明细")
		return
	}
	applicant := t50EamScmClip(req.ApplicantName, 64)
	if applicant == "" {
		applicant = t50EamScmActor(c)
	}
	code := t50EamScmClip(req.BidCode, 48)
	if code == "" {
		code = t50EamScmNextCode("BID")
	}
	row := T50ScmBidding{
		BidCode:        code,
		PlantID:        req.PlantID,
		BidTitle:       title,
		Category:       req.Category,
		BudgetCapWan:   t50EamScmRound2(req.BudgetCapWan),
		WeightTechPct:  t50EamScmRound2(req.WeightTechPct),
		WeightBizPct:   t50EamScmRound2(req.WeightBizPct),
		WeightPricePct: t50EamScmRound2(req.WeightPricePct),
		ApplicantName:  applicant,
		BidStatus:      "evaluating",
		AwardNote:      t50EamScmClip(req.AwardNote, 500),
	}
	evaluated, validCount, err := t50EamScmEvalBidding(h.DB, &row, quotes)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "创建招采比价项目失败（单号可能重复）："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"bidding": row, "quotes": evaluated, "validCount": validCount})
}

func (h *H) t50EamScmBiddingAward(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		WinnerCode string `json:"winnerCode"`
		AwardNote  string `json:"awardNote"`
	}
	_ = c.ShouldBindJSON(&req)

	var row T50ScmBidding
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "招采比价项目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批该厂站招采定标项目")
		return
	}
	if row.BidStatus == "awarded" {
		resp.Fail(c, http.StatusBadRequest, "该招采项目已完成定标，请勿重复操作")
		return
	}
	if row.BidStatus == "cancelled" {
		resp.Fail(c, http.StatusBadRequest, "已作废的招采项目禁止定标")
		return
	}
	actor := t50EamScmActor(c)
	if strings.TrimSpace(row.ApplicantName) != "" && strings.EqualFold(strings.TrimSpace(row.ApplicantName), strings.TrimSpace(actor)) {
		resp.Fail(c, http.StatusBadRequest, "定标审批人不得与招采发起人相同（须异人审批）")
		return
	}
	quotes, err := t50EamScmParseQuotes(row.QuotesJson)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	evaluated, validCount, err := t50EamScmEvalBidding(h.DB, &row, quotes)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if validCount < 2 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("有效未淘汰供应商不足 2 家（当前仅 %d 家有效），禁止直接定标", validCount))
		return
	}
	if pick := strings.TrimSpace(req.WinnerCode); pick != "" {
		found := false
		for i := range evaluated {
			if evaluated[i].SupplierCode == pick {
				if evaluated[i].Disqualified {
					resp.Fail(c, http.StatusBadRequest, "所选供应商已被淘汰（"+evaluated[i].Reason+"），禁止定标")
					return
				}
				row.WinnerCode = evaluated[i].SupplierCode
				row.WinnerName = evaluated[i].SupplierName
				row.WinQuoteWan = evaluated[i].QuoteWan
				row.SaveAmountWan = t50EamScmRound2(row.BudgetCapWan - row.WinQuoteWan)
				row.SaveRatePct = t50EamScmRound2(row.SaveAmountWan / row.BudgetCapWan * 100.0)
				for j := range evaluated {
					evaluated[j].IsWinner = (j == i)
				}
				found = true
				break
			}
		}
		if !found {
			resp.Fail(c, http.StatusBadRequest, "所选中标供应商不在本次报价清单内")
			return
		}
		rawJSON, _ := json.Marshal(evaluated)
		row.QuotesJson = string(rawJSON)
	}
	row.ApproverName = actor
	row.BidStatus = "awarded"
	if n := t50EamScmClip(req.AwardNote, 500); n != "" {
		row.AwardNote = n
	} else if strings.TrimSpace(row.AwardNote) == "" {
		row.AwardNote = fmt.Sprintf("经 %s 复核有效比价矩阵（%d 家有效报价）后核准定标 %s。", actor, validCount, row.WinnerName)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "招采定标落库失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"bidding": row, "quotes": evaluated, "validCount": validCount})
}

// ---------------------------------------------------------------- 5. 药剂 VMI 再订货点 ROP 智补引擎

func (h *H) t50EamScmVmiList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50EamScmParsePage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50ChemVmiStock{}, "total": 0})
		return
	}
	q := h.DB.Model(&T50ChemVmiStock{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t50EamScmCheckPlantQuery(c, sc, q, "药剂VMI库存台账")
	if !ok {
		return
	}
	if al := strings.TrimSpace(c.Query("alert")); al != "" {
		q = q.Where("stock_alert = ?", al)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("stock_code LIKE ? OR chem_name LIKE ? OR spec_grade LIKE ? OR supplier_name LIKE ?", like, like, like, like)
	}
	var all []T50ChemVmiStock
	if err := q.Order("CASE WHEN stock_alert='critical_low' THEN 0 WHEN stock_alert='rop_reorder' THEN 1 ELSE 2 END, days_of_supply ASC, id ASC").Find(&all).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询药剂VMI库存台账失败："+err.Error())
		return
	}
	pnames := t50EamScmPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pnames[all[i].PlantID]
	}
	resp.OK(c, gin.H{"list": t50EamScmPageSlice(all, page, size), "total": len(all)})
}

func (h *H) t50EamScmVmiCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		StockCode      string  `json:"stockCode"`
		PlantID        uint    `json:"plantId"`
		ChemName       string  `json:"chemName"`
		SpecGrade      string  `json:"specGrade"`
		SupplierCode   string  `json:"supplierCode"`
		SupplierName   string  `json:"supplierName"`
		CurrentStockT  float64 `json:"currentStockT"`
		AvgDailyUseT   float64 `json:"avgDailyUseT"`
		LeadTimeDays   float64 `json:"leadTimeDays"`
		SafetyDays     float64 `json:"safetyDays"`
		MaxCapT        float64 `json:"maxCapT"`
		UnitPriceYuanT float64 `json:"unitPriceYuanT"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建药剂VMI库存监控")
		return
	}
	if strings.TrimSpace(req.ChemName) == "" {
		resp.Fail(c, http.StatusBadRequest, "药剂名称不能为空")
		return
	}
	if !t50EamScmFinite(req.MaxCapT) || req.MaxCapT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "储罐最大库容必须大于 0 吨")
		return
	}
	if req.CurrentStockT < 0 || req.CurrentStockT > req.MaxCapT {
		resp.Fail(c, http.StatusBadRequest, "当前库存须在 0~储罐最大库容之间")
		return
	}
	if req.AvgDailyUseT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "近30日日均耗量必须大于 0 t/d")
		return
	}
	supCode := t50EamScmClip(req.SupplierCode, 48)
	supName := t50EamScmClip(req.SupplierName, 128)
	if supCode != "" {
		var sup T50ScmSupplier
		if h.DB.Where("supplier_code = ?", supCode).Limit(1).Find(&sup); sup.ID > 0 {
			supName = sup.SupplierName
		}
	}
	code := t50EamScmClip(req.StockCode, 48)
	if code == "" {
		code = t50EamScmNextCode("VMI")
	}
	row := T50ChemVmiStock{
		StockCode:      code,
		PlantID:        req.PlantID,
		ChemName:       t50EamScmClip(req.ChemName, 64),
		SpecGrade:      t50EamScmClip(req.SpecGrade, 64),
		SupplierCode:   supCode,
		SupplierName:   supName,
		CurrentStockT:  t50EamScmRound2(req.CurrentStockT),
		AvgDailyUseT:   t50EamScmRound2(req.AvgDailyUseT),
		LeadTimeDays:   t50EamScmRound2(req.LeadTimeDays),
		SafetyDays:     t50EamScmRound2(req.SafetyDays),
		MaxCapT:        t50EamScmRound2(req.MaxCapT),
		UnitPriceYuanT: t50EamScmRound2(math.Max(0, req.UnitPriceYuanT)),
	}
	t50EamScmCalcVmi(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "创建药剂VMI库存失败（编码可能重复）："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t50EamScmVmiReplenish(c *gin.Context) {
	id, ok := t50EamScmID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		OrderQtyT    float64 `json:"orderQtyT"`
		SupplierCode string  `json:"supplierCode"`
		ReceiveNow   bool    `json:"receiveNow"`
		Note         string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	var row T50ChemVmiStock
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "药剂VMI库存记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站药剂VMI补货")
		return
	}
	if !t50EamScmFinite(req.OrderQtyT) || req.OrderQtyT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "补货下单量必须大于 0 吨")
		return
	}
	supCode := strings.TrimSpace(req.SupplierCode)
	if supCode == "" {
		supCode = row.SupplierCode
	}
	if supCode != "" && h.DB.Migrator().HasTable(&T50ScmSupplier{}) {
		var sup T50ScmSupplier
		if h.DB.Where("supplier_code = ?", supCode).Limit(1).Find(&sup); sup.ID > 0 {
			if sup.FrozenFlag || sup.RatingGrade == "D" {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("供应商「%s」处于 D 级冻结状态，严禁下达药剂补货订单，请切换合格 A/B/C 级供应商", sup.SupplierName))
				return
			}
			row.SupplierCode = sup.SupplierCode
			row.SupplierName = sup.SupplierName
		}
	}
	projected := row.CurrentStockT + row.PendingOrderT + req.OrderQtyT
	if projected > row.MaxCapT+0.001 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("补货后预计总量 %.2f t（含在途 %.2f t）超过储罐最大库容 %.2f t，请调减补货量至 %.2f t 以内", projected, row.PendingOrderT, row.MaxCapT, math.Max(0, row.MaxCapT-row.CurrentStockT-row.PendingOrderT)))
		return
	}
	if req.ReceiveNow {
		row.CurrentStockT = t50EamScmRound2(row.CurrentStockT + req.OrderQtyT)
	} else {
		row.PendingOrderT = t50EamScmRound2(row.PendingOrderT + req.OrderQtyT)
	}
	row.LastReplenishDate = bizNow().Format("2006-01-02")
	t50EamScmCalcVmi(&row)

	var purchaseCode string
	actor := t50EamScmActor(c)
	var applicantID uint
	if b := bizGet(c); b != nil {
		applicantID = b.User.ID
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasTable(&BizPurchaseReq{}) && tx.Migrator().HasTable(&BizPurchaseItem{}) {
			baseCode := fmt.Sprintf("PR-VMI-%s-%d", bizNow().Format("20060102-150405"), row.ID)
			if len(baseCode) > 32 {
				baseCode = baseCode[:32]
			}
			purchaseCode = baseCode
			var dup int64
			if tx.Model(&BizPurchaseReq{}).Where("code = ?", purchaseCode).Count(&dup); dup > 0 {
				seq := atomic.AddUint32(&t50EamScmSeq, 1) % 1000
				purchaseCode = fmt.Sprintf("PR-VMI-%s-%d-%03d", bizNow().Format("060102150405"), row.ID, seq)
				if len(purchaseCode) > 32 {
					purchaseCode = purchaseCode[:32]
				}
			}
			qty := t50EamScmRound2(req.OrderQtyT)
			price := t50EamScmRound2(row.UnitPriceYuanT)
			amt := t50EamScmRound2(req.OrderQtyT * row.UnitPriceYuanT)
			pr := BizPurchaseReq{
				Code:        purchaseCode,
				Title:       t50EamScmClip(fmt.Sprintf("VMI智能补货：%s %.2f 吨", row.ChemName, qty), 255),
				PlantID:     row.PlantID,
				OrgPath:     t50EamScmOrgPath(tx, row.PlantID),
				Applicant:   t50EamScmClip(actor, 64),
				ApplicantID: applicantID,
				Amount:      amt,
				Reason:      t50EamScmClip(fmt.Sprintf("药剂 VMI 再订货点智补（台账 %s，供应商 %s，可用 %.1f 天）%s", row.StockCode, row.SupplierName, row.DaysOfSupply, strings.TrimSpace(req.Note)), 512),
				Status:      "pending_region",
			}
			if err := tx.Create(&pr).Error; err != nil {
				return err
			}
			item := BizPurchaseItem{
				ReqID:  pr.ID,
				Name:   t50EamScmClip(row.ChemName, 128),
				Spec:   t50EamScmClip(row.SpecGrade, 128),
				Unit:   "吨",
				Qty:    qty,
				Price:  price,
				Amount: amt,
			}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
			row.LastPurchaseCode = purchaseCode
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "药剂VMI补货下单失败："+err.Error())
		return
	}
	row.PlantName = t50EamScmPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{
		"stock":        row,
		"orderQtyT":    t50EamScmRound2(req.OrderQtyT),
		"estCostWan":   t50EamScmRound2(req.OrderQtyT * row.UnitPriceYuanT / 10000.0),
		"receiveMode":  map[bool]string{true: "到罐入库", false: "在途补货"}[req.ReceiveNow],
		"purchaseCode": purchaseCode,
	})
}

// ---------------------------------------------------------------- 幂等种子数据初始化（严格空库守卫）

func PolishT50EamScmDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}

	if err := db.AutoMigrate(
		&T50FixedAssetCard{},
		&T50RcmOilHealth{},
		&T50ScmSupplier{},
		&T50ScmBidding{},
		&T50ChemVmiStock{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}
	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, bizLoc).Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 固定资产折旧卡片 12 张（覆盖 4 大类别、直线/双倍余额递减、临近提足折旧与已资本化大修）
		assetSeeds := []T50FixedAssetCard{
			{AssetCode: "FA-2021-CN-001", PlantID: pAt(0).ID, AssetName: "1# 磁悬浮离心鼓风机组（220kW）", AssetCategory: "process_equip", OriginalValWan: 280.00, SalvageRatePct: 5, UsefulYears: 12, DepMethod: "double_declining", CommissionDate: "2021-06-15", DepreciatedMonths: 65, AccumDepWan: 162.40, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "王海涛", Note: "好氧池曝气核心主机，纳入季度油液铁谱监测"},
			{AssetCode: "FA-2022-CN-002", PlantID: pAt(0).ID, AssetName: "2# 高速单级离心鼓风机组", AssetCategory: "process_equip", OriginalValWan: 245.00, SalvageRatePct: 5, UsefulYears: 12, DepMethod: "double_declining", CommissionDate: "2022-03-10", DepreciatedMonths: 56, AccumDepWan: 128.60, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "王海涛", Note: "与 1# 机组互为热备切换运行"},
			{AssetCode: "FA-2020-CB-003", PlantID: pAt(1).ID, AssetName: "1# 高压双吸送水泵组（355kW）", AssetCategory: "process_equip", OriginalValWan: 196.00, SalvageRatePct: 5, UsefulYears: 15, DepMethod: "straight_line", CommissionDate: "2020-08-01", DepreciatedMonths: 76, AccumDepWan: 78.60, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "陆晨阳", Note: "城北主干管恒压变频供水机组"},
			{AssetCode: "FA-2019-CB-004", PlantID: pAt(1).ID, AssetName: "紫外线明渠消毒系统（4 模块）", AssetCategory: "process_equip", OriginalValWan: 160.00, SalvageRatePct: 5, UsefulYears: 10, DepMethod: "straight_line", CommissionDate: "2019-05-20", DepreciatedMonths: 91, AccumDepWan: 115.27, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "孙家豪", Note: "灯管驱动电源与石英套管按年度计划养护"},
			{AssetCode: "FA-2018-CN-005", PlantID: pAt(0).ID, AssetName: "高压板框压滤机 1#（800㎡）", AssetCategory: "process_equip", OriginalValWan: 320.00, SalvageRatePct: 5, UsefulYears: 10, DepMethod: "straight_line", CommissionDate: "2018-11-12", DepreciatedMonths: 97, AccumDepWan: 245.73, CapitalizedRepairWan: 72.00, AssetStatus: "capital_repair", CustodianName: "沈建国", Note: "2024 年已完成主油缸与滤板总成资本化大修"},
			{AssetCode: "FA-2021-PJ-006", PlantID: pAt(2).ID, AssetName: "35kV 主变压器及 SF6 组合电器", AssetCategory: "power_equip", OriginalValWan: 480.00, SalvageRatePct: 5, UsefulYears: 15, DepMethod: "straight_line", CommissionDate: "2021-01-18", DepreciatedMonths: 71, AccumDepWan: 179.87, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "周明辉", Note: "双回路供电总降压核心变电设备"},
			{AssetCode: "FA-2022-GX-007", PlantID: pAt(3).ID, AssetName: "10kV 高压无功补偿与备自投柜", AssetCategory: "power_equip", OriginalValWan: 138.00, SalvageRatePct: 5, UsefulYears: 12, DepMethod: "double_declining", CommissionDate: "2022-09-05", DepreciatedMonths: 51, AccumDepWan: 69.25, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "林晓峰", Note: "功率因数稳定维持 0.96 以上"},
			{AssetCode: "FA-2016-PJ-008", PlantID: pAt(2).ID, AssetName: "DN1200 球墨铸铁主干输水管网工程", AssetCategory: "pipe_civil", OriginalValWan: 1850.00, SalvageRatePct: 5, UsefulYears: 30, DepMethod: "straight_line", CommissionDate: "2016-06-30", DepreciatedMonths: 125, AccumDepWan: 610.24, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "赵建平", Note: "跨河倒虹管及阀门井综合土建资产"},
			{AssetCode: "FA-2015-CN-009", PlantID: pAt(0).ID, AssetName: "生物反应池及二沉池钢筋混凝土构筑物", AssetCategory: "pipe_civil", OriginalValWan: 2400.00, SalvageRatePct: 5, UsefulYears: 30, DepMethod: "straight_line", CommissionDate: "2015-12-01", DepreciatedMonths: 132, AccumDepWan: 836.00, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "赵建平", Note: "AAO 生化池与周边配套渠系"},
			{AssetCode: "FA-2022-CB-010", PlantID: pAt(1).ID, AssetName: "SCADA 中控冗余集群及工业防火墙", AssetCategory: "instrument_it", OriginalValWan: 92.00, SalvageRatePct: 5, UsefulYears: 5, DepMethod: "straight_line", CommissionDate: "2022-03-01", DepreciatedMonths: 58, AccumDepWan: 84.49, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "林晓峰", Note: "即将到达 60 月折旧年限，仅余 2 期折旧"},
			{AssetCode: "FA-2023-GX-011", PlantID: pAt(3).ID, AssetName: "进出水在线COD/氨氮/总磷监测仪群", AssetCategory: "instrument_it", OriginalValWan: 118.00, SalvageRatePct: 5, UsefulYears: 5, DepMethod: "double_declining", CommissionDate: "2023-07-01", DepreciatedMonths: 41, AccumDepWan: 88.20, CapitalizedRepairWan: 0, AssetStatus: "in_use", CustodianName: "黄芳", Note: "HJ 355 运维联网核心分析仪器"},
			{AssetCode: "FA-2020-GX-012", PlantID: pAt(3).ID, AssetName: "卧螺离心脱水机 2#（备机）", AssetCategory: "process_equip", OriginalValWan: 215.00, SalvageRatePct: 5, UsefulYears: 12, DepMethod: "straight_line", CommissionDate: "2020-04-12", DepreciatedMonths: 80, AccumDepWan: 113.47, CapitalizedRepairWan: 0, AssetStatus: "idle", CustodianName: "沈建国", Note: "技改期间封存备用，每周盘车养护"},
		}
		assetByCode := map[string]T50FixedAssetCard{}
		for _, a := range assetSeeds {
			t50EamScmSyncAssetMetrics(&a)
			var existing T50FixedAssetCard
			if err := tx.Where("asset_code = ?", a.AssetCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&a).Error; err != nil {
					return err
				}
				existing = a
			}
			assetByCode[existing.AssetCode] = existing
		}

		// 2. RCM 可靠性与油液铁谱化验记录 10 条（覆盖 A/B/C/D 全等级）
		rcmSeeds := []struct {
			code, aCode, pm, sDate, fmea, advice                        string
			runH, downH, visc, water, iron, temp                        float64
			fails                                                       int
		}{
			{"RCM-202612-001", "FA-2021-CN-001", curMonth, curMonth + "-12", "驱动端滚动轴承内圈剥落/润滑油乳化", "铁谱磨粒浓度达 215 ppm 且水分 860 ppm，建议立即停机泄油检修轴承并排查冷却器渗漏。", 612, 42, 33.4, 860, 215, 96.8, 3},
			{"RCM-202612-002", "FA-2022-CN-002", curMonth, curMonth + "-11", "齿轮箱润滑油氧化乳化导致粘度骤升", "水分超 500 ppm 且运动粘度偏高 18.7%，纳入本周计划性停机真空滤油换油。", 648, 22, 54.6, 560, 128, 86.2, 2},
			{"RCM-202612-003", "FA-2020-CB-003", curMonth, curMonth + "-10", "叶轮气蚀与机械密封微量渗水", "轴温及磨粒处于预警区间，已将红外测温频次加密至每周两次。", 680, 9, 49.8, 310, 74, 78.5, 1},
			{"RCM-202612-004", "FA-2018-CN-005", curMonth, curMonth + "-09", "液压站伺服阀卡滞及油品污染", "铁谱磨粒 136 ppm 超异常磨损线，计划检修同步更换高压回油精密滤芯。", 520, 28, 38.2, 410, 136, 82.4, 2},
			{"RCM-202612-005", "FA-2020-GX-012", curMonth, curMonth + "-08", "备机封存期间冷凝水聚积风险", "油质状态稳定，继续按周盘车防止转子轴颈静态压痕。", 460, 0, 45.2, 118, 24, 58.6, 0},
			{"RCM-202612-006", "FA-2021-PJ-006", curMonth, curMonth + "-07", "有载调压开关触头微磨损", "各项指标健康优良，维持常规季度取样与局放监测。", 720, 0, 46.1, 65, 18, 61.2, 0},
			{"RCM-202612-007", "FA-2021-CN-001", prevMonth, prevMonth + "-14", "轴承游隙增大初期磨粒抬升", "", 668, 16, 40.5, 420, 118, 84.1, 1},
			{"RCM-202612-008", "FA-2022-CN-002", prevMonth, prevMonth + "-13", "运行工况平稳轻微温升", "", 692, 6, 48.3, 210, 56, 73.4, 1},
			{"RCM-202612-009", "FA-2020-CB-003", prevMonth, prevMonth + "-11", "泵组轴承润滑油指标优良", "", 710, 0, 46.6, 94, 31, 66.8, 0},
			{"RCM-202612-010", "FA-2019-CB-004", curMonth, curMonth + "-12", "冷却循环泵轻微振动观察", "", 695, 5, 47.4, 180, 42, 69.5, 0},
		}
		for _, s := range rcmSeeds {
			asset, ok := assetByCode[s.aCode]
			if !ok {
				continue
			}
			var existing T50RcmOilHealth
			if err := tx.Where("record_code = ?", s.code).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				row := T50RcmOilHealth{
					RecordCode:      s.code,
					PlantID:         asset.PlantID,
					AssetID:         asset.ID,
					AssetCode:       asset.AssetCode,
					AssetName:       asset.AssetName,
					PeriodMonth:     s.pm,
					RunHours:        s.runH,
					FailureCount:    s.fails,
					DowntimeHours:   s.downH,
					OilSampleDate:   s.sDate,
					OilViscosityCst: s.visc,
					OilWaterPpm:     s.water,
					IronWearPpm:     s.iron,
					BearingTempC:    s.temp,
					FmeaMode:        s.fmea,
					ActionAdvice:    s.advice,
				}
				t50EamScmCalcRcm(&row)
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		// 3. 合格供应商台账 10 家（含 A/B/C/D，其中 2 家 D 级自动冻结）
		supSeeds := []T50ScmSupplier{
			{SupplierCode: "SUP-SZ-001", PlantID: 0, SupplierName: "江苏清源精细化工有限公司", Category: "chemical", CreditCode: "91320500MA1K8812X1", QualityScore: 94, DeliveryScore: 92, PriceScore: 86, ServiceScore: 95, AnnualContractWan: 680, ContactName: "周文博"},
			{SupplierCode: "SUP-SZ-002", PlantID: 0, SupplierName: "华东绿能水处理药剂集团", Category: "chemical", CreditCode: "91320500MA1K8823X2", QualityScore: 90, DeliveryScore: 88, PriceScore: 89, ServiceScore: 91, AnnualContractWan: 540, ContactName: "吴志明"},
			{SupplierCode: "SUP-SZ-003", PlantID: 0, SupplierName: "上海科瑞流体装备股份公司", Category: "equipment", CreditCode: "91310115MA1H9901Y3", QualityScore: 95, DeliveryScore: 86, PriceScore: 78, ServiceScore: 92, AnnualContractWan: 920, ContactName: "张建国"},
			{SupplierCode: "SUP-SZ-004", PlantID: 0, SupplierName: "苏州海威智能仪表科技有限公司", Category: "meter_iot", CreditCode: "91320594MA1M2204Z4", QualityScore: 86, DeliveryScore: 84, PriceScore: 82, ServiceScore: 88, AnnualContractWan: 310, ContactName: "陈雪梅"},
			{SupplierCode: "SUP-SZ-005", PlantID: 0, SupplierName: "无锡太湖环保机电设备厂", Category: "equipment", CreditCode: "91320200MA1N3305A5", QualityScore: 82, DeliveryScore: 79, PriceScore: 84, ServiceScore: 78, AnnualContractWan: 460, ContactName: "刘强"},
			{SupplierCode: "SUP-SZ-006", PlantID: 0, SupplierName: "常州蓝盾化工原料有限公司", Category: "chemical", CreditCode: "91320400MA1P4406B6", QualityScore: 74, DeliveryScore: 70, PriceScore: 81, ServiceScore: 72, AnnualContractWan: 240, ContactName: "徐涛"},
			{SupplierCode: "SUP-SZ-007", PlantID: 0, SupplierName: "苏州城东固废建材资源化公司", Category: "sludge_service", CreditCode: "91320506MA1Q5507C7", QualityScore: 89, DeliveryScore: 90, PriceScore: 80, ServiceScore: 87, AnnualContractWan: 490, ContactName: "郑敏"},
			{SupplierCode: "SUP-SZ-008", PlantID: 0, SupplierName: "南通江海精密阀门制造厂", Category: "equipment", CreditCode: "91320600MA1R6608D8", QualityScore: 68, DeliveryScore: 64, PriceScore: 75, ServiceScore: 66, AnnualContractWan: 180, ContactName: "马磊"},
			{SupplierCode: "SUP-SZ-009", PlantID: 0, SupplierName: "恒泰工业助剂贸易有限公司", Category: "chemical", CreditCode: "91320581MA1S7709E9", QualityScore: 52, DeliveryScore: 48, PriceScore: 68, ServiceScore: 50, AnnualContractWan: 95, ContactName: "冯军", FreezeReason: "连续两次抽检 PAC 氧化铝有效含量不达标且延迟交货 5 天，触发 D 级自动冻结"},
			{SupplierCode: "SUP-SZ-010", PlantID: 0, SupplierName: "凯达通用电气运维服务部", Category: "sludge_service", CreditCode: "91320583MA1T8810F0", QualityScore: 56, DeliveryScore: 55, PriceScore: 60, ServiceScore: 52, AnnualContractWan: 60, ContactName: "高翔", FreezeReason: "年度考核售后响应超时率 38% 综合低于 60 分，系统自动冻结禁发新单"},
		}
		for _, s := range supSeeds {
			t50EamScmCalcSupplier(&s, s.FreezeReason)
			var existing T50ScmSupplier
			if err := tx.Where("supplier_code = ?", s.SupplierCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&s).Error; err != nil {
					return err
				}
			}
		}

		// 4. 招采询比价多供应商评分矩阵项目 8 个（含自动淘汰超限价与 D 级冻结报价）
		bidSeeds := []struct {
			code, title, cat, applicant, approver, status, note string
			plant                                               model.Plant
			cap, wTech, wBiz, wPrice                            float64
			quotes                                              []t50EamScmBidQuote
		}{
			{
				code: "BID-202612-001", plant: pAt(0), title: "2027 年一季度液体 PAC 与 PAM 联合招采项目", cat: "chemical",
				cap: 185.0, wTech: 45, wBiz: 20, wPrice: 35, applicant: "顾文静", status: "recommended",
				note: "已自动淘汰报价超限价及 D 级冻结供应商，推荐综合第一名。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-001", QuoteWan: 162.5, TechScore: 93, BizScore: 90},
					{SupplierCode: "SUP-SZ-002", QuoteWan: 158.0, TechScore: 87, BizScore: 85},
					{SupplierCode: "SUP-SZ-006", QuoteWan: 189.0, TechScore: 76, BizScore: 72},
					{SupplierCode: "SUP-SZ-009", QuoteWan: 145.0, TechScore: 70, BizScore: 60},
				},
			},
			{
				code: "BID-202612-002", plant: pAt(1), title: "送水泵房 1# 高压变频改造及成套备件招标", cat: "equipment",
				cap: 320.0, wTech: 55, wBiz: 20, wPrice: 25, applicant: "林晓峰", approver: "顾文静", status: "awarded",
				note: "技术响应全面满足能效一级要求，节资成效显著。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-003", QuoteWan: 296.0, TechScore: 95, BizScore: 92},
					{SupplierCode: "SUP-SZ-005", QuoteWan: 288.0, TechScore: 84, BizScore: 82},
					{SupplierCode: "SUP-SZ-008", QuoteWan: 335.0, TechScore: 75, BizScore: 70},
				},
			},
			{
				code: "BID-202612-003", plant: pAt(2), title: "分区计量 DMA 智能远传电磁水表采购（1200 只）", cat: "meter_iot",
				cap: 148.0, wTech: 50, wBiz: 20, wPrice: 30, applicant: "孙家豪", status: "recommended",
				note: "待集团招采委员会异人复核定标。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-004", QuoteWan: 132.0, TechScore: 91, BizScore: 88},
					{SupplierCode: "SUP-SZ-005", QuoteWan: 139.5, TechScore: 82, BizScore: 80},
					{SupplierCode: "SUP-SZ-008", QuoteWan: 129.0, TechScore: 74, BizScore: 70},
				},
			},
			{
				code: "BID-202612-004", plant: pAt(0), title: "年度脱水污泥（含水率≤60%）外运资源化服务", cat: "sludge_service",
				cap: 420.0, wTech: 40, wBiz: 30, wPrice: 30, applicant: "沈建国", approver: "顾文静", status: "awarded",
				note: "城东固废建材处置资质完备且含水率承诺严格。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-007", QuoteWan: 386.0, TechScore: 92, BizScore: 94},
					{SupplierCode: "SUP-SZ-002", QuoteWan: 405.0, TechScore: 80, BizScore: 82},
					{SupplierCode: "SUP-SZ-010", QuoteWan: 360.0, TechScore: 65, BizScore: 55},
				},
			},
			{
				code: "BID-202612-005", plant: pAt(3), title: "冬季低温防冻次氯酸钠及乙酸钠应急补充招标", cat: "chemical",
				cap: 96.0, wTech: 40, wBiz: 20, wPrice: 40, applicant: "徐丽华", status: "recommended",
				note: "含有效氯稳定性与低温槽车保温响应评分。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-002", QuoteWan: 84.5, TechScore: 90, BizScore: 88},
					{SupplierCode: "SUP-SZ-001", QuoteWan: 86.2, TechScore: 92, BizScore: 90},
					{SupplierCode: "SUP-SZ-009", QuoteWan: 78.0, TechScore: 68, BizScore: 62},
				},
			},
			{
				code: "BID-202612-006", plant: pAt(1), title: "磁悬浮鼓风机精密轴承与机械密封年框采购", cat: "equipment",
				cap: 112.0, wTech: 60, wBiz: 15, wPrice: 25, applicant: "王海涛", status: "evaluating",
				note: "仅 1 家有效未淘汰报价，待补充邀请合格备选供应商。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-003", QuoteWan: 104.0, TechScore: 94, BizScore: 90},
					{SupplierCode: "SUP-SZ-008", QuoteWan: 118.5, TechScore: 76, BizScore: 72},
				},
			},
			{
				code: "BID-202612-007", plant: pAt(2), title: "厂站在线水质监测仪（COD/氨氮）运维耗材包", cat: "meter_iot",
				cap: 68.0, wTech: 50, wBiz: 20, wPrice: 30, applicant: "黄芳", approver: "陈志远", status: "awarded",
				note: "试剂标样溯源证书齐全，已签发成交通知书。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-004", QuoteWan: 59.8, TechScore: 90, BizScore: 86},
					{SupplierCode: "SUP-SZ-001", QuoteWan: 62.4, TechScore: 83, BizScore: 85},
				},
			},
			{
				code: "BID-202612-008", plant: pAt(3), title: "管网应急抢修特种闸阀与哈夫节框架招标", cat: "equipment",
				cap: 155.0, wTech: 45, wBiz: 25, wPrice: 30, applicant: "陆晨阳", status: "recommended",
				note: "三家均在限价内有效响应，待异人审批定标。",
				quotes: []t50EamScmBidQuote{
					{SupplierCode: "SUP-SZ-005", QuoteWan: 138.0, TechScore: 88, BizScore: 85},
					{SupplierCode: "SUP-SZ-003", QuoteWan: 146.5, TechScore: 93, BizScore: 91},
					{SupplierCode: "SUP-SZ-008", QuoteWan: 136.0, TechScore: 79, BizScore: 76},
				},
			},
		}
		for _, bs := range bidSeeds {
			var existing T50ScmBidding
			if err := tx.Where("bid_code = ?", bs.code).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				row := T50ScmBidding{
					BidCode:        bs.code,
					PlantID:        bs.plant.ID,
					BidTitle:       bs.title,
					Category:       bs.cat,
					BudgetCapWan:   bs.cap,
					WeightTechPct:  bs.wTech,
					WeightBizPct:   bs.wBiz,
					WeightPricePct: bs.wPrice,
					ApplicantName:  bs.applicant,
					ApproverName:   bs.approver,
					BidStatus:      bs.status,
					AwardNote:      bs.note,
				}
				if _, _, err := t50EamScmEvalBidding(tx, &row, bs.quotes); err != nil {
					return err
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		// 5. 药剂 VMI 再订货点 ROP 智补台账 10 项（覆盖 normal/rop_reorder/critical_low 及冻结供应商拦截案例）
		vmiSeeds := []T50ChemVmiStock{
			{StockCode: "VMI-CN-PAC01", PlantID: pAt(0).ID, ChemName: "聚合氯化铝 PAC", SpecGrade: "10%液体食品级", SupplierCode: "SUP-SZ-001", SupplierName: "江苏清源精细化工有限公司", CurrentStockT: 16.5, AvgDailyUseT: 3.2, LeadTimeDays: 3, SafetyDays: 7, MaxCapT: 60, UnitPriceYuanT: 880, LastReplenishDate: curMonth + "-08", PendingOrderT: 0},
			{StockCode: "VMI-CN-ACE02", PlantID: pAt(0).ID, ChemName: "乙酸钠碳源", SpecGrade: "25%液体工业级", SupplierCode: "SUP-SZ-002", SupplierName: "华东绿能水处理药剂集团", CurrentStockT: 28.0, AvgDailyUseT: 4.5, LeadTimeDays: 2, SafetyDays: 6, MaxCapT: 80, UnitPriceYuanT: 1260, LastReplenishDate: curMonth + "-10", PendingOrderT: 0},
			{StockCode: "VMI-CB-HYP03", PlantID: pAt(1).ID, ChemName: "次氯酸钠", SpecGrade: "10%有效氯溶液", SupplierCode: "SUP-SZ-001", SupplierName: "江苏清源精细化工有限公司", CurrentStockT: 9.2, AvgDailyUseT: 2.1, LeadTimeDays: 2, SafetyDays: 5, MaxCapT: 40, UnitPriceYuanT: 790, LastReplenishDate: curMonth + "-05", PendingOrderT: 0},
			{StockCode: "VMI-CN-PAM04", PlantID: pAt(0).ID, ChemName: "阳离子 PAM", SpecGrade: "分子量1200万干粉", SupplierCode: "SUP-SZ-002", SupplierName: "华东绿能水处理药剂集团", CurrentStockT: 12.8, AvgDailyUseT: 0.45, LeadTimeDays: 5, SafetyDays: 10, MaxCapT: 20, UnitPriceYuanT: 16800, LastReplenishDate: prevMonth + "-28", PendingOrderT: 0},
			{StockCode: "VMI-PJ-CIT05", PlantID: pAt(2).ID, ChemName: "柠檬酸膜清洗剂", SpecGrade: "食品级一水合物", SupplierCode: "SUP-SZ-006", SupplierName: "常州蓝盾化工原料有限公司", CurrentStockT: 4.6, AvgDailyUseT: 0.35, LeadTimeDays: 4, SafetyDays: 10, MaxCapT: 15, UnitPriceYuanT: 5400, LastReplenishDate: prevMonth + "-22", PendingOrderT: 0},
			{StockCode: "VMI-GX-PAC06", PlantID: pAt(3).ID, ChemName: "高纯聚合氯化铝", SpecGrade: "18%喷雾工业级", SupplierCode: "SUP-SZ-009", SupplierName: "恒泰工业助剂贸易有限公司", CurrentStockT: 8.5, AvgDailyUseT: 1.8, LeadTimeDays: 3, SafetyDays: 7, MaxCapT: 45, UnitPriceYuanT: 1450, LastReplenishDate: prevMonth + "-18", PendingOrderT: 0},
			{StockCode: "VMI-CB-GLU07", PlantID: pAt(1).ID, ChemName: "复合葡萄糖碳源", SpecGrade: "30%液体反硝化", SupplierCode: "SUP-SZ-002", SupplierName: "华东绿能水处理药剂集团", CurrentStockT: 44.0, AvgDailyUseT: 2.6, LeadTimeDays: 3, SafetyDays: 7, MaxCapT: 65, UnitPriceYuanT: 1380, LastReplenishDate: curMonth + "-12", PendingOrderT: 0},
			{StockCode: "VMI-PJ-NAO08", PlantID: pAt(2).ID, ChemName: "液碱（氢氧化钠）", SpecGrade: "32%离子膜级", SupplierCode: "SUP-SZ-001", SupplierName: "江苏清源精细化工有限公司", CurrentStockT: 22.0, AvgDailyUseT: 1.5, LeadTimeDays: 3, SafetyDays: 7, MaxCapT: 50, UnitPriceYuanT: 1120, LastReplenishDate: curMonth + "-09", PendingOrderT: 0},
			{StockCode: "VMI-GX-FES09", PlantID: pAt(3).ID, ChemName: "聚合硫酸铁 PFS", SpecGrade: "11%除磷液体", SupplierCode: "SUP-SZ-006", SupplierName: "常州蓝盾化工原料有限公司", CurrentStockT: 36.5, AvgDailyUseT: 2.2, LeadTimeDays: 3, SafetyDays: 6, MaxCapT: 55, UnitPriceYuanT: 680, LastReplenishDate: curMonth + "-11", PendingOrderT: 0},
			{StockCode: "VMI-CN-BIS10", PlantID: pAt(0).ID, ChemName: "亚硫酸氢钠脱氯剂", SpecGrade: "38%食品级溶液", SupplierCode: "SUP-SZ-001", SupplierName: "江苏清源精细化工有限公司", CurrentStockT: 7.4, AvgDailyUseT: 1.1, LeadTimeDays: 3, SafetyDays: 5, MaxCapT: 30, UnitPriceYuanT: 1520, LastReplenishDate: curMonth + "-06", PendingOrderT: 0},
		}
		for _, v := range vmiSeeds {
			t50EamScmCalcVmi(&v)
			var existing T50ChemVmiStock
			if err := tx.Where("stock_code = ?", v.StockCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&v).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
