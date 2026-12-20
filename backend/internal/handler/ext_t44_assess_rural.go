package handler

// ============================================================================
// T44-02：外委运维合同自动取证扣款与农村供排长效考核闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t44-assess/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，遵循 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限控制；
//   - 文件内所有非导出函数/变量/常量/辅助类型均以 t44Assess 为前缀；
//   - 导出 PolishT44AssessRuralDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT44AssessRural(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T44ContractDeduction 外委运维合同月度自动取证扣款结算单
type T44ContractDeduction struct {
	model.Base
	DeductCode         string     `gorm:"size:48;uniqueIndex" json:"deductCode"`
	ContractID         uint       `gorm:"index" json:"contractId"`
	ContractName       string     `gorm:"size:128" json:"contractName"`
	Vendor             string     `gorm:"size:128" json:"vendor"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	Month              string     `gorm:"size:7;index" json:"month"`
	MonthlyBaseFeeYuan float64    `json:"monthlyBaseFeeYuan"`
	AutoEvidenceJson   string     `gorm:"type:text" json:"autoEvidenceJson"`
	TotalDeductPoints  float64    `json:"totalDeductPoints"`
	DeductionYuan      float64    `json:"deductionYuan"`
	AppealNote         string     `gorm:"size:512" json:"appealNote"`
	AppealAdjustYuan   float64    `json:"appealAdjustYuan"`
	ApprovalDocNo      string     `gorm:"size:64" json:"approvalDocNo"`
	PayableYuan        float64    `json:"payableYuan"`
	Status             string     `gorm:"size:16;index" json:"status"` // draft|submitted|approved|paid
	SubmittedBy        string     `gorm:"size:64" json:"submittedBy"`
	ApprovedBy         string     `gorm:"size:64" json:"approvedBy"`
	ApprovedAt         *time.Time `json:"approvedAt"`
	PaidAt             *time.Time `json:"paidAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
}

func (T44ContractDeduction) TableName() string { return "t44_contract_deductions" }

// T44RuralFacility 农村供水/农村污水长效管护站台账
type T44RuralFacility struct {
	model.Base
	FacilityCode           string  `gorm:"size:48;uniqueIndex" json:"facilityCode"`
	PlantID                uint    `gorm:"index" json:"plantId"`
	TownName               string  `gorm:"size:64" json:"townName"`
	VillageName            string  `gorm:"size:64" json:"villageName"`
	Category               string  `gorm:"size:24;index" json:"category"` // 农村供水|农村污水
	ScaleType              string  `gorm:"size:32" json:"scaleType"`      // 千吨万人|千人以下|分散微动力
	KeeperName             string  `gorm:"size:64" json:"keeperName"`
	KeeperPhone            string  `gorm:"size:32" json:"keeperPhone"`
	RunRatePct             float64 `json:"runRatePct"`
	QualityPassPct         float64 `json:"qualityPassPct"`
	InspectCoverPct        float64 `json:"inspectCoverPct"`
	FeeCollectRatePct      float64 `json:"feeCollectRatePct"`
	MonthlySubsidyBaseYuan float64 `json:"monthlySubsidyBaseYuan"`
	Status                 string  `gorm:"size:16;index" json:"status"` // normal|warn|rectifying
	PlantName              string  `gorm:"-" json:"plantName,omitempty"`
	StatusName             string  `gorm:"-" json:"statusName,omitempty"`
}

func (T44RuralFacility) TableName() string { return "t44_rural_facilities" }

// T44RuralSubsidy 农村设施月度“三率”考核与补贴核销单
type T44RuralSubsidy struct {
	model.Base
	SubsidyCode        string     `gorm:"size:48;uniqueIndex" json:"subsidyCode"`
	FacilityID         uint       `gorm:"index" json:"facilityId"`
	FacilityName       string     `gorm:"size:128" json:"facilityName"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	Month              string     `gorm:"size:7;index" json:"month"`
	KeeperName         string     `gorm:"size:64" json:"keeperName"`
	RunRatePct         float64    `json:"runRatePct"`
	QualityPassPct     float64    `json:"qualityPassPct"`
	InspectCoverPct    float64    `json:"inspectCoverPct"`
	UnclosedFaultCount int        `json:"unclosedFaultCount"`
	BaseYuan           float64    `json:"baseYuan"`
	PenaltyRatioPct    float64    `json:"penaltyRatioPct"`
	FinalPayYuan       float64    `json:"finalPayYuan"`
	Verified           bool       `json:"verified"`
	VerifiedBy         string     `gorm:"size:64" json:"verifiedBy"`
	Status             string     `gorm:"size:16;index" json:"status"` // draft|verified|issued
	IssuedAt           *time.Time `json:"issuedAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
	Category           string     `gorm:"-" json:"category,omitempty"`
	ScaleType          string     `gorm:"-" json:"scaleType,omitempty"`
}

func (T44RuralSubsidy) TableName() string { return "t44_rural_subsidies" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t44AssessSeq uint32

	t44AssessDeductStatusName = map[string]string{
		"draft":     "待提交",
		"submitted": "待审批",
		"approved":  "待付款",
		"paid":      "已付款锁账",
	}

	t44AssessFacilityStatusName = map[string]string{
		"normal":     "达标正常",
		"warn":       "预警关注",
		"rectifying": "整改督办中",
	}

	t44AssessSubsidyStatusName = map[string]string{
		"draft":    "待现场核验",
		"verified": "已核验待发放",
		"issued":   "已核销发放",
	}

	t44AssessRuralCategories = map[string]bool{
		"农村供水": true,
		"农村污水": true,
	}

	t44AssessRuralScales = map[string]bool{
		"千吨万人":  true,
		"千人以下":  true,
		"分散微动力": true,
	}

	t44AssessFacilityStatuses = map[string]bool{
		"normal":     true,
		"warn":       true,
		"rectifying": true,
	}
)

type t44AssessEvidenceSample struct {
	Code    string `json:"code"`
	Summary string `json:"summary"`
	Time    string `json:"time"`
}

type t44AssessEvidenceItem struct {
	Key        string                    `json:"key"`
	Name       string                    `json:"name"`
	TableName  string                    `json:"tableName"`
	UnitPoints float64                   `json:"unitPoints"`
	Count      int                       `json:"count"`
	Points     float64                   `json:"points"`
	DeductYuan float64                   `json:"deductYuan"`
	Samples    []t44AssessEvidenceSample `json:"samples"`
}

type t44AssessEvidencePayload struct {
	Month              string                  `json:"month"`
	FormulaDesc        string                  `json:"formulaDesc"`
	MonthlyBaseFeeYuan float64                 `json:"monthlyBaseFeeYuan"`
	TotalDeductPoints  float64                 `json:"totalDeductPoints"`
	RawDeductionYuan   float64                 `json:"rawDeductionYuan"`
	CappedDeduction    float64                 `json:"cappedDeduction"`
	CalculatedAt       string                  `json:"calculatedAt"`
	Items              []t44AssessEvidenceItem `json:"items"`
}

type t44AssessContractOption struct {
	ID                 uint    `json:"id"`
	Code               string  `json:"code"`
	Name               string  `json:"name"`
	PlantID            uint    `json:"plantId"`
	PlantName          string  `json:"plantName"`
	Vendor             string  `json:"vendor"`
	Amount             float64 `json:"amount"`
	StartDay           string  `json:"startDay"`
	EndDay             string  `json:"endDay"`
	Status             string  `json:"status"`
	MonthlyBaseFeeYuan float64 `json:"monthlyBaseFeeYuan"`
}

func t44AssessRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t44AssessClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t44AssessNextCode(prefix string) string {
	n := atomic.AddUint32(&t44AssessSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t44AssessID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t44AssessActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "系统操作员"
}

func t44AssessParseMonth(raw string) (string, time.Time, time.Time, bool) {
	m := strings.TrimSpace(raw)
	if m == "" {
		m = bizNow().Format("2006-01")
	}
	t, err := time.ParseInLocation("2006-01", m, bizLoc)
	if err != nil {
		return "", time.Time{}, time.Time{}, false
	}
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, bizLoc)
	end := start.AddDate(0, 1, 0)
	return start.Format("2006-01"), start, end, true
}

func t44AssessPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t44AssessContractMonths(ct BizContract) int {
	sd, e1 := time.ParseInLocation("2006-01-02", strings.TrimSpace(ct.StartDay), bizLoc)
	ed, e2 := time.ParseInLocation("2006-01-02", strings.TrimSpace(ct.EndDay), bizLoc)
	if e1 != nil || e2 != nil || ed.Before(sd) {
		return 12
	}
	months := (ed.Year()-sd.Year())*12 + int(ed.Month()-sd.Month()) + 1
	if months < 1 {
		months = 1
	}
	return months
}

func t44AssessDefaultMonthlyBase(ct BizContract) float64 {
	if ct.Amount <= 0 {
		return 50000
	}
	months := t44AssessContractMonths(ct)
	return t44AssessRound2(ct.Amount * 10000.0 / float64(months))
}

// t44AssessTierDeduction 根据累计扣分与月度基数按三档阶梯计算扣款额（封顶不超过月度基数）
// 档位规则：0~10 分每分扣基数 0.5%；10~25 分部分每分扣 0.8%；超过 25 分部分每分扣 1.2%。
func t44AssessTierDeduction(points, baseYuan float64) (raw float64, capped float64) {
	if points <= 0 || baseYuan <= 0 {
		return 0, 0
	}
	var rate float64
	switch {
	case points <= 10:
		rate = points * 0.005
	case points <= 25:
		rate = 10*0.005 + (points-10)*0.008
	default:
		rate = 10*0.005 + 15*0.008 + (points-25)*0.012
	}
	raw = t44AssessRound2(baseYuan * rate)
	capped = raw
	if capped > baseYuan {
		capped = t44AssessRound2(baseYuan)
	}
	return raw, capped
}

func t44AssessFillDeduction(d *T44ContractDeduction, pnames map[uint]string) {
	if d == nil {
		return
	}
	d.PlantName = pnames[d.PlantID]
	if n, ok := t44AssessDeductStatusName[d.Status]; ok {
		d.StatusName = n
	} else {
		d.StatusName = d.Status
	}
}

func t44AssessFillFacility(f *T44RuralFacility, pnames map[uint]string) {
	if f == nil {
		return
	}
	f.PlantName = pnames[f.PlantID]
	if n, ok := t44AssessFacilityStatusName[f.Status]; ok {
		f.StatusName = n
	} else {
		f.StatusName = f.Status
	}
}

func t44AssessFillSubsidy(s *T44RuralSubsidy, pnames map[uint]string, fmap map[uint]T44RuralFacility) {
	if s == nil {
		return
	}
	s.PlantName = pnames[s.PlantID]
	if n, ok := t44AssessSubsidyStatusName[s.Status]; ok {
		s.StatusName = n
	} else {
		s.StatusName = s.Status
	}
	if f, ok := fmap[s.FacilityID]; ok {
		s.Category = f.Category
		s.ScaleType = f.ScaleType
	}
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT44AssessRural(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&T44ContractDeduction{}, &T44RuralFacility{}, &T44RuralSubsidy{}); err != nil {
			fmt.Println("t44assess automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT44AssessRuralDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t44-assess", h.bizAudit(), h.bizLoad(), bizMenuGuard("assess"))
	needWrite := bizNeedAny("assess.contract.edit", "assess.score", "finance.edit")
	needApprove := bizNeedAny("assess.score", "finance.approve")

	// 1. 外委运维合同自动取证扣款闭环
	bizR(g, "GET", "/contracts", "查询外委合同试算清单", h.t44AssessContracts)
	bizR(g, "GET", "/deductions", "查询外委合同扣款结算单列表", h.t44AssessDeductionList)
	bizR(g, "POST", "/deductions/calculate", "外委合同自动取证扣款测算", needWrite, h.t44AssessDeductionCalculate)
	bizR(g, "POST", "/deductions/:id/appeal", "外委合同扣款申诉调减", needWrite, h.t44AssessDeductionAppeal)
	bizR(g, "POST", "/deductions/:id/submit", "外委合同扣款提交审批", needWrite, h.t44AssessDeductionSubmit)
	bizR(g, "POST", "/deductions/:id/approve", "外委合同扣款异人审批", needApprove, h.t44AssessDeductionApprove)
	bizR(g, "POST", "/deductions/:id/pay", "外委合同扣款付款锁账", needApprove, h.t44AssessDeductionPay)

	// 2. 农村供排“三率”台账与补贴核销闭环
	bizR(g, "GET", "/rural/facilities", "查询农村供排管护站台账", h.t44AssessFacilityList)
	bizR(g, "POST", "/rural/facilities", "新增农村供排管护站台账", needWrite, h.t44AssessFacilitySave)
	bizR(g, "PUT", "/rural/facilities/:id", "更新农村供排管护站三率与台账", needWrite, h.t44AssessFacilitySave)
	bizR(g, "GET", "/rural/subsidies", "查询农村管护补贴核销单", h.t44AssessSubsidyList)
	bizR(g, "POST", "/rural/subsidies/calculate", "测算农村管护三率补贴核销单", needWrite, h.t44AssessSubsidyCalculate)
	bizR(g, "POST", "/rural/subsidies/:id/verify", "农村管护补贴现场核验验收", needApprove, h.t44AssessSubsidyVerify)
	bizR(g, "POST", "/rural/subsidies/:id/issue", "农村管护补贴发放核销", needApprove, h.t44AssessSubsidyIssue)
}

// ---------------------------------------------------------------- 外委运维合同取证扣款实现

func (h *H) t44AssessContracts(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 || !h.DB.Migrator().HasTable(&BizContract{}) {
		resp.OK(c, gin.H{"list": []t44AssessContractOption{}})
		return
	}
	q := h.DB.Model(&BizContract{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站外委合同")
			return
		}
		q = q.Where("plant_id = ?", v)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	var cts []BizContract
	q.Order("status ASC, id ASC").Find(&cts)
	names := t44AssessPlantMap(h.DB, sc.PlantIDs)
	out := make([]t44AssessContractOption, 0, len(cts))
	for _, ct := range cts {
		out = append(out, t44AssessContractOption{
			ID:                 ct.ID,
			Code:               ct.Code,
			Name:               ct.Name,
			PlantID:            ct.PlantID,
			PlantName:          names[ct.PlantID],
			Vendor:             ct.Vendor,
			Amount:             ct.Amount,
			StartDay:           ct.StartDay,
			EndDay:             ct.EndDay,
			Status:             ct.Status,
			MonthlyBaseFeeYuan: t44AssessDefaultMonthlyBase(ct),
		})
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *H) t44AssessDeductionList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T44ContractDeduction{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T44ContractDeduction{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站扣款结算单")
			return
		}
		q = q.Where("plant_id = ?", v)
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if cid := strings.TrimSpace(c.Query("contractId")); cid != "" {
		q = q.Where("contract_id = ?", cid)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(deduct_code LIKE ? OR contract_name LIKE ? OR vendor LIKE ?)", lk, lk, lk)
	}

	var allRows []T44ContractDeduction
	q.Session(&gorm.Session{}).Order("month DESC, id DESC").Find(&allRows)
	var sumDeduct, sumAdjust, sumPayable float64
	var pendingCnt, paidCnt int
	for _, r := range allRows {
		sumDeduct += r.DeductionYuan
		sumAdjust += r.AppealAdjustYuan
		sumPayable += r.PayableYuan
		if r.Status == "paid" {
			paidCnt++
		} else {
			pendingCnt++
		}
	}

	total := int64(len(allRows))
	page, size := bizPageArgs(c)
	startIdx := (page - 1) * size
	var pageRows []T44ContractDeduction
	if startIdx < len(allRows) {
		endIdx := startIdx + size
		if endIdx > len(allRows) {
			endIdx = len(allRows)
		}
		pageRows = append(pageRows, allRows[startIdx:endIdx]...)
	}

	names := t44AssessPlantMap(h.DB, sc.PlantIDs)
	for i := range pageRows {
		t44AssessFillDeduction(&pageRows[i], names)
	}
	resp.OK(c, gin.H{
		"list":  pageRows,
		"total": total,
		"summary": gin.H{
			"total":          total,
			"pendingCount":   pendingCnt,
			"paidCount":      paidCnt,
			"totalDeduct":    t44AssessRound2(sumDeduct),
			"totalAdjust":    t44AssessRound2(sumAdjust),
			"totalPayable":   t44AssessRound2(sumPayable),
		},
	})
}

// t44AssessCollectEvidence 跨模块客观事实自动取证（逐表检查 HasTable 防止缺表报错）
func (h *H) t44AssessCollectEvidence(plantID uint, month string, mStart, mEnd time.Time, baseYuan float64) t44AssessEvidencePayload {
	items := make([]t44AssessEvidenceItem, 0, 6)
	now := bizNow()
	refEnd := mEnd
	if now.Before(refEnd) {
		refEnd = now
	}

	// 1. t41_lims_samples 超标/异常样本（每例扣 3 分）
	limsItem := t44AssessEvidenceItem{
		Key: "lims_samples", Name: "LIMS 超标/异常样本", TableName: "t41_lims_samples", UnitPoints: 3, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("t41_lims_samples") {
		var rows []T41LimsSample
		h.DB.Where("plant_id = ?", plantID).Order("id DESC").Find(&rows)
		overIDs := map[uint]bool{}
		if h.DB.Migrator().HasTable("t41_lims_worksheets") {
			var ws []T41LimsWorksheet
			h.DB.Where("plant_id = ? AND (track_verdict = ? OR status = ?)", plantID, "超限", "rejected").Find(&ws)
			for _, w := range ws {
				if w.SampleID > 0 {
					overIDs[w.SampleID] = true
				}
			}
		}
		for _, s := range rows {
			ts := s.CreatedAt
			if s.SampledAt != nil {
				ts = *s.SampledAt
			}
			if ts.Before(mStart) || !ts.Before(mEnd) {
				continue
			}
			st := strings.ToLower(strings.TrimSpace(s.Status))
			isBad := st == "exceeded" || st == "abnormal" || st == "rejected" || st == "failed" || st == "over_limit" || s.Status == "超标" || s.Status == "异常" || overIDs[s.ID]
			if !isBad {
				continue
			}
			limsItem.Count++
			if len(limsItem.Samples) < 10 {
				limsItem.Samples = append(limsItem.Samples, t44AssessEvidenceSample{
					Code:    s.Barcode,
					Summary: fmt.Sprintf("%s（%s，状态:%s）", s.PointName, s.SampleType, s.Status),
					Time:    ts.Format("2006-01-02 15:04"),
				})
			}
		}
	}
	limsItem.Points = t44AssessRound2(float64(limsItem.Count) * limsItem.UnitPoints)
	items = append(items, limsItem)

	// 2. t42_eam_special_locks 活跃/发生过特检锁票（每例扣 5 分）
	specItem := t44AssessEvidenceItem{
		Key: "special_locks", Name: "特种设备超期锁票", TableName: "t42_eam_special_locks", UnitPoints: 5, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("t42_eam_special_locks") {
		var rows []T42EamSpecialLock
		h.DB.Where("plant_id = ?", plantID).Order("id DESC").Find(&rows)
		for _, l := range rows {
			ts := l.TriggeredAt
			if ts.IsZero() {
				ts = l.CreatedAt
			}
			inMonth := !ts.Before(mStart) && ts.Before(mEnd)
			activeNow := strings.TrimSpace(l.Status) == "locked" && ts.Before(mEnd)
			if !inMonth && !activeNow {
				continue
			}
			specItem.Count++
			if len(specItem.Samples) < 10 {
				specItem.Samples = append(specItem.Samples, t44AssessEvidenceSample{
					Code:    l.LockCode,
					Summary: fmt.Sprintf("%s·%s（%s）", l.EquipName, l.WorkArea, l.LockReason),
					Time:    ts.Format("2006-01-02 15:04"),
				})
			}
		}
	}
	specItem.Points = t44AssessRound2(float64(specItem.Count) * specItem.UnitPoints)
	items = append(items, specItem)

	// 3. t43_data_quality_locks 当月数据质量锁（每例扣 4 分）
	qlItem := t44AssessEvidenceItem{
		Key: "quality_locks", Name: "月度数据质量反向锁", TableName: "t43_data_quality_locks", UnitPoints: 4, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("t43_data_quality_locks") {
		var rows []T43DataQualityLock
		h.DB.Where("plant_id = ? AND month = ?", plantID, month).Order("id DESC").Find(&rows)
		for _, ql := range rows {
			qlItem.Count++
			if len(qlItem.Samples) < 10 {
				qlItem.Samples = append(qlItem.Samples, t44AssessEvidenceSample{
					Code:    fmt.Sprintf("DQL-%d-%s", ql.PlantID, ql.Month),
					Summary: fmt.Sprintf("质量分 %.1f（阈值 %.1f），状态:%s，%s", ql.CompositeScore, ql.ThresholdScore, ql.Status, ql.LockReason),
					Time:    ql.CreatedAt.Format("2006-01-02 15:04"),
				})
			}
		}
	}
	qlItem.Points = t44AssessRound2(float64(qlItem.Count) * qlItem.UnitPoints)
	items = append(items, qlItem)

	// 4. t42_hotline_tickets 低分二次督办投诉（每例扣 2 分）
	hotItem := t44AssessEvidenceItem{
		Key: "hotline_supervise", Name: "热线低分二次督办投诉", TableName: "t42_hotline_tickets", UnitPoints: 2, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("t42_hotline_tickets") {
		var rows []T42HotlineTicket
		h.DB.Where("plant_id = ?", plantID).Order("id DESC").Find(&rows)
		for _, tk := range rows {
			if tk.CreatedAt.Before(mStart) || !tk.CreatedAt.Before(mEnd) {
				continue
			}
			isSupervise := tk.Status == "supervising" || (tk.SatisfyScore > 0 && tk.SatisfyScore <= 2)
			if !isSupervise {
				continue
			}
			hotItem.Count++
			if len(hotItem.Samples) < 10 {
				hotItem.Samples = append(hotItem.Samples, t44AssessEvidenceSample{
					Code:    tk.TicketCode,
					Summary: fmt.Sprintf("%s（满意度 %d 分，状态:%s）", tk.Category, tk.SatisfyScore, tk.Status),
					Time:    tk.CreatedAt.Format("2006-01-02 15:04"),
				})
			}
		}
	}
	hotItem.Points = t44AssessRound2(float64(hotItem.Count) * hotItem.UnitPoints)
	items = append(items, hotItem)

	// 5. work_orders 超期未闭环工单（每单扣 2 分）
	woItem := t44AssessEvidenceItem{
		Key: "overdue_workorders", Name: "超期未闭环运维工单", TableName: "work_orders", UnitPoints: 2, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("work_orders") {
		var rows []model.WorkOrder
		h.DB.Where("plant_id = ? AND status <> ? AND due_at IS NOT NULL", plantID, "done").Order("id DESC").Find(&rows)
		for _, wo := range rows {
			if wo.DueAt == nil {
				continue
			}
			if !wo.DueAt.Before(refEnd) {
				continue
			}
			if wo.DueAt.Before(mStart) && wo.CreatedAt.Before(mStart) {
				continue
			}
			woItem.Count++
			if len(woItem.Samples) < 10 {
				woItem.Samples = append(woItem.Samples, t44AssessEvidenceSample{
					Code:    wo.Code,
					Summary: fmt.Sprintf("%s（%s，状态:%s）", wo.Title, wo.Type, wo.Status),
					Time:    wo.DueAt.Format("2006-01-02 15:04"),
				})
			}
		}
	}
	woItem.Points = t44AssessRound2(float64(woItem.Count) * woItem.UnitPoints)
	items = append(items, woItem)

	// 6. t41_ops_handovers 待接班超时未确认（每班扣 1 分）
	hoItem := t44AssessEvidenceItem{
		Key: "handover_timeout", Name: "交接班超时未确认", TableName: "t41_ops_handovers", UnitPoints: 1, Samples: []t44AssessEvidenceSample{},
	}
	if h.DB.Migrator().HasTable("t41_ops_handovers") {
		var rows []T41OpsHandover
		h.DB.Where("plant_id = ? AND status = ? AND confirmed_at IS NULL AND shift_date LIKE ?", plantID, "pending", month+"-%").Order("id DESC").Find(&rows)
		todayStr := now.Format("2006-01-02")
		for _, ho := range rows {
			isTimeout := ho.ShiftDate < todayStr || now.Sub(ho.CreatedAt) >= 2*time.Hour || ho.CreatedAt.Before(now)
			if !isTimeout {
				continue
			}
			hoItem.Count++
			if len(hoItem.Samples) < 10 {
				hoItem.Samples = append(hoItem.Samples, t44AssessEvidenceSample{
					Code:    fmt.Sprintf("%s-%s", ho.ShiftDate, ho.ShiftName),
					Summary: fmt.Sprintf("交班:%s -> 待接:%s（未确认超时）", ho.HandoverFrom, ho.HandoverTo),
					Time:    ho.ShiftDate,
				})
			}
		}
	}
	hoItem.Points = t44AssessRound2(float64(hoItem.Count) * hoItem.UnitPoints)
	items = append(items, hoItem)

	totalPts := 0.0
	for _, it := range items {
		totalPts += it.Points
	}
	totalPts = t44AssessRound2(totalPts)
	rawDeduct, cappedDeduct := t44AssessTierDeduction(totalPts, baseYuan)
	if totalPts > 0 {
		for i := range items {
			items[i].DeductYuan = t44AssessRound2(cappedDeduct * (items[i].Points / totalPts))
		}
	}

	return t44AssessEvidencePayload{
		Month:              month,
		FormulaDesc:        "阶梯扣款算式：0~10分按0.5%/分，10~25分部分按0.8%/分，超25分部分按1.2%/分，封顶不超过月度基数",
		MonthlyBaseFeeYuan: baseYuan,
		TotalDeductPoints:  totalPts,
		RawDeductionYuan:   rawDeduct,
		CappedDeduction:    cappedDeduct,
		CalculatedAt:       now.Format("2006-01-02 15:04:05"),
		Items:              items,
	}
}

func (h *H) t44AssessDeductionCalculate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		ContractID         uint    `json:"contractId"`
		Month              string  `json:"month"`
		MonthlyBaseFeeYuan float64 `json:"monthlyBaseFeeYuan"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.ContractID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择有效的外委运维合同")
		return
	}
	month, mStart, mEnd, ok := t44AssessParseMonth(in.Month)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "核算月份格式不正确，须为 YYYY-MM")
		return
	}
	if !h.DB.Migrator().HasTable(&BizContract{}) {
		resp.Fail(c, http.StatusNotFound, "外委合同台账表不存在")
		return
	}
	var ct BizContract
	if h.DB.Limit(1).Find(&ct, in.ContractID); ct.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "外委合同不存在")
		return
	}
	if !bizHasPlant(sc, ct.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对该厂站外委合同执行取证扣款测算")
		return
	}

	// 检查同合同同月是否已存在结算单（已 paid 硬门禁禁止重算）
	var existing T44ContractDeduction
	h.DB.Where("contract_id = ? AND month = ?", ct.ID, month).Limit(1).Find(&existing)
	if existing.ID > 0 && existing.Status == "paid" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("合同「%s」在 %s 的扣款结算单已付款锁账（%s），禁止重新取证重算", ct.Name, month, existing.DeductCode))
		return
	}

	baseYuan := in.MonthlyBaseFeeYuan
	if baseYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "月度合同基数费用不能为负")
		return
	}
	if baseYuan == 0 {
		baseYuan = t44AssessDefaultMonthlyBase(ct)
	}
	baseYuan = t44AssessRound2(baseYuan)

	ev := h.t44AssessCollectEvidence(ct.PlantID, month, mStart, mEnd, baseYuan)
	evBytes, _ := json.Marshal(ev)
	payable := t44AssessRound2(math.Max(0, baseYuan-ev.CappedDeduction))

	if existing.ID > 0 {
		existing.ContractName = ct.Name
		existing.Vendor = ct.Vendor
		existing.PlantID = ct.PlantID
		existing.MonthlyBaseFeeYuan = baseYuan
		existing.AutoEvidenceJson = string(evBytes)
		existing.TotalDeductPoints = ev.TotalDeductPoints
		existing.DeductionYuan = ev.CappedDeduction
		existing.AppealNote = ""
		existing.AppealAdjustYuan = 0
		existing.ApprovalDocNo = ""
		existing.PayableYuan = payable
		existing.Status = "draft"
		existing.SubmittedBy = ""
		existing.ApprovedBy = ""
		existing.ApprovedAt = nil
		existing.PaidAt = nil
		if err := h.DB.Save(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新外委扣款结算单失败："+err.Error())
			return
		}
	} else {
		existing = T44ContractDeduction{
			DeductCode:         t44AssessNextCode("DED"),
			ContractID:         ct.ID,
			ContractName:       ct.Name,
			Vendor:             ct.Vendor,
			PlantID:            ct.PlantID,
			Month:              month,
			MonthlyBaseFeeYuan: baseYuan,
			AutoEvidenceJson:   string(evBytes),
			TotalDeductPoints:  ev.TotalDeductPoints,
			DeductionYuan:      ev.CappedDeduction,
			PayableYuan:        payable,
			Status:             "draft",
		}
		if err := h.DB.Create(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "生成外委扣款结算单失败："+err.Error())
			return
		}
	}

	t44AssessFillDeduction(&existing, t44AssessPlantMap(h.DB, []uint{existing.PlantID}))
	resp.OK(c, gin.H{"deduction": existing, "evidence": ev})
}

func (h *H) t44AssessLoadDeduction(c *gin.Context) (T44ContractDeduction, bool) {
	id, ok := t44AssessID(c)
	if !ok {
		return T44ContractDeduction{}, false
	}
	var rec T44ContractDeduction
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "扣款结算单不存在")
		return T44ContractDeduction{}, false
	}
	if !bizHasPlant(mw.Get(c), rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站扣款结算单")
		return T44ContractDeduction{}, false
	}
	return rec, true
}

func (h *H) t44AssessDeductionAppeal(c *gin.Context) {
	rec, ok := h.t44AssessLoadDeduction(c)
	if !ok {
		return
	}
	// 硬门禁 3：paid 后禁止任何申诉与修改
	if rec.Status == "paid" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：该扣款结算单已付款锁账（paid），禁止修改或申诉")
		return
	}
	// 硬门禁 1：仅 draft/submitted 允许申诉
	if rec.Status != "draft" && rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：当前状态（%s）不允许发起申诉调减，仅待提交或待审批单据可申诉", rec.Status))
		return
	}
	var in struct {
		AppealNote       string  `json:"appealNote"`
		AppealAdjustYuan float64 `json:"appealAdjustYuan"`
		ApprovalDocNo    string  `json:"approvalDocNo"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "申诉请求参数格式不正确")
		return
	}
	note := t44AssessClip(in.AppealNote, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写申诉依据与调减说明（appealNote 必填）")
		return
	}
	if math.IsNaN(in.AppealAdjustYuan) || math.IsInf(in.AppealAdjustYuan, 0) || in.AppealAdjustYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "申诉调减金额不能为负数")
		return
	}
	adj := t44AssessRound2(in.AppealAdjustYuan)
	if adj > rec.DeductionYuan {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("申诉调减金额（%.2f 元）不能超过应扣款金额（%.2f 元）", adj, rec.DeductionYuan))
		return
	}
	docNo := t44AssessClip(in.ApprovalDocNo, 64)
	// 硬门禁 1：申诉调减超过应扣额 50% 必须填写集团审批批文号
	if rec.DeductionYuan > 0 && adj > rec.DeductionYuan*0.50 && docNo == "" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：申请减免额（%.2f 元）超过应扣款 50%%（%.2f 元），必须提供集团审批批文号", adj, rec.DeductionYuan*0.50))
		return
	}

	payable := t44AssessRound2(math.Max(0, rec.MonthlyBaseFeeYuan-rec.DeductionYuan+adj))
	if err := h.DB.Model(&T44ContractDeduction{}).Where("id = ? AND status IN ?", rec.ID, []string{"draft", "submitted"}).Updates(map[string]any{
		"appeal_note":        note,
		"appeal_adjust_yuan": adj,
		"approval_doc_no":    docNo,
		"payable_yuan":       payable,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存申诉调减失败："+err.Error())
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillDeduction(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t44AssessDeductionSubmit(c *gin.Context) {
	rec, ok := h.t44AssessLoadDeduction(c)
	if !ok {
		return
	}
	if rec.Status == "paid" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：该结算单已付款锁账，禁止重新提交")
		return
	}
	if rec.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅待提交（draft）状态的结算单允许提交审批")
		return
	}
	actor := t44AssessClip(t44AssessActor(c), 64)
	res := h.DB.Model(&T44ContractDeduction{}).Where("id = ? AND status = ?", rec.ID, "draft").Updates(map[string]any{
		"status":       "submitted",
		"submitted_by": actor,
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交审批失败："+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusBadRequest, "结算单状态已变更，请刷新后重试")
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillDeduction(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t44AssessDeductionApprove(c *gin.Context) {
	rec, ok := h.t44AssessLoadDeduction(c)
	if !ok {
		return
	}
	if rec.Status == "paid" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：该结算单已付款锁账，禁止重复审批")
		return
	}
	// 硬门禁 2：仅 submitted 允许审批
	if rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：仅已提交（submitted）状态的结算单允许审批")
		return
	}
	actor := t44AssessClip(t44AssessActor(c), 64)
	// 硬门禁 2：严禁同人自审自批
	if strings.TrimSpace(rec.SubmittedBy) != "" && strings.TrimSpace(actor) == strings.TrimSpace(rec.SubmittedBy) {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：审批人（%s）不得与提交人相同，禁止同人自审自批", actor))
		return
	}
	now := bizNow()
	res := h.DB.Model(&T44ContractDeduction{}).Where("id = ? AND status = ?", rec.ID, "submitted").Updates(map[string]any{
		"status":      "approved",
		"approved_by": actor,
		"approved_at": now,
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "审批确认失败："+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusBadRequest, "结算单状态已变更，请刷新后重试")
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillDeduction(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t44AssessDeductionPay(c *gin.Context) {
	rec, ok := h.t44AssessLoadDeduction(c)
	if !ok {
		return
	}
	// 硬门禁 3：仅 approved 允许付款确认，进入 paid 后锁账
	if rec.Status == "paid" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：该结算单已付款锁账，禁止重复付款")
		return
	}
	if rec.Status != "approved" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：仅已审批（approved）状态的结算单允许执行付款确认")
		return
	}
	now := bizNow()
	res := h.DB.Model(&T44ContractDeduction{}).Where("id = ? AND status = ?", rec.ID, "approved").Updates(map[string]any{
		"status":  "paid",
		"paid_at": now,
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "付款锁账失败："+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusBadRequest, "结算单状态已变更，请刷新后重试")
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillDeduction(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 农村供排“三率”台账与补贴核销实现

func t44AssessFacilityStatus(runRate, qualityPass, inspectCover float64, explicit string) string {
	if explicit != "" && t44AssessFacilityStatuses[explicit] {
		return explicit
	}
	if qualityPass < 85 || runRate < 90 {
		return "rectifying"
	}
	if inspectCover < 90 || qualityPass < 92 {
		return "warn"
	}
	return "normal"
}

func (h *H) t44AssessFacilityList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T44RuralFacility{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T44RuralFacility{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站农村管护站台账")
			return
		}
		q = q.Where("plant_id = ?", v)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("scaleType")); st != "" {
		q = q.Where("scale_type = ?", st)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(facility_code LIKE ? OR town_name LIKE ? OR village_name LIKE ? OR keeper_name LIKE ?)", lk, lk, lk, lk)
	}

	var allRows []T44RuralFacility
	q.Session(&gorm.Session{}).Order("id DESC").Find(&allRows)
	var supplyCnt, sewageCnt, warnCnt int
	var sumRun, sumQual, sumInsp float64
	for _, r := range allRows {
		if r.Category == "农村供水" {
			supplyCnt++
		} else {
			sewageCnt++
		}
		if r.Status != "normal" {
			warnCnt++
		}
		sumRun += r.RunRatePct
		sumQual += r.QualityPassPct
		sumInsp += r.InspectCoverPct
	}
	total := int64(len(allRows))
	var avgRun, avgQual, avgInsp float64
	if total > 0 {
		avgRun = t44AssessRound2(sumRun / float64(total))
		avgQual = t44AssessRound2(sumQual / float64(total))
		avgInsp = t44AssessRound2(sumInsp / float64(total))
	}

	page, size := bizPageArgs(c)
	startIdx := (page - 1) * size
	var pageRows []T44RuralFacility
	if startIdx < len(allRows) {
		endIdx := startIdx + size
		if endIdx > len(allRows) {
			endIdx = len(allRows)
		}
		pageRows = append(pageRows, allRows[startIdx:endIdx]...)
	}

	names := t44AssessPlantMap(h.DB, sc.PlantIDs)
	for i := range pageRows {
		t44AssessFillFacility(&pageRows[i], names)
	}
	resp.OK(c, gin.H{
		"list":  pageRows,
		"total": total,
		"summary": gin.H{
			"total":          total,
			"supplyCount":    supplyCnt,
			"sewageCount":    sewageCnt,
			"warnCount":      warnCnt,
			"avgRunRate":     avgRun,
			"avgQualityPass": avgQual,
			"avgInspectCov":  avgInsp,
		},
	})
}

func (h *H) t44AssessFacilitySave(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID                uint    `json:"plantId"`
		TownName               string  `json:"townName"`
		VillageName            string  `json:"villageName"`
		Category               string  `json:"category"`
		ScaleType              string  `json:"scaleType"`
		KeeperName             string  `json:"keeperName"`
		KeeperPhone            string  `json:"keeperPhone"`
		RunRatePct             float64 `json:"runRatePct"`
		QualityPassPct         float64 `json:"qualityPassPct"`
		InspectCoverPct        float64 `json:"inspectCoverPct"`
		FeeCollectRatePct      float64 `json:"feeCollectRatePct"`
		MonthlySubsidyBaseYuan float64 `json:"monthlySubsidyBaseYuan"`
		Status                 string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	town := t44AssessClip(in.TownName, 64)
	village := t44AssessClip(in.VillageName, 64)
	if town == "" || village == "" {
		resp.Fail(c, http.StatusBadRequest, "所属镇街与行政村/站点名称必填")
		return
	}
	if !t44AssessRuralCategories[in.Category] {
		resp.Fail(c, http.StatusBadRequest, "设施类别仅支持：农村供水、农村污水")
		return
	}
	if !t44AssessRuralScales[in.ScaleType] {
		resp.Fail(c, http.StatusBadRequest, "规模分类仅支持：千吨万人、千人以下、分散微动力")
		return
	}
	for _, p := range []struct {
		name string
		val  float64
	}{
		{"设备运行率", in.RunRatePct},
		{"水质达标率", in.QualityPassPct},
		{"巡检覆盖率", in.InspectCoverPct},
		{"水费收缴率", in.FeeCollectRatePct},
	} {
		if math.IsNaN(p.val) || math.IsInf(p.val, 0) || p.val < 0 || p.val > 100 {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("%s须在 0~100%% 之间", p.name))
			return
		}
	}
	if math.IsNaN(in.MonthlySubsidyBaseYuan) || math.IsInf(in.MonthlySubsidyBaseYuan, 0) || in.MonthlySubsidyBaseYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "月度管护补贴基数不能为负数")
		return
	}

	var rec T44RuralFacility
	if idStr := c.Param("id"); idStr != "" {
		id, ok := t44AssessID(c)
		if !ok {
			return
		}
		if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "农村管护站台账不存在")
			return
		}
		if !bizHasPlant(sc, rec.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权修改该厂站农村管护站台账")
			return
		}
	} else {
		if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "请选择有权限的归属厂站")
			return
		}
		rec.FacilityCode = t44AssessNextCode("RUR")
		rec.PlantID = in.PlantID
	}

	rec.TownName = town
	rec.VillageName = village
	rec.Category = in.Category
	rec.ScaleType = in.ScaleType
	rec.KeeperName = t44AssessClip(in.KeeperName, 64)
	rec.KeeperPhone = t44AssessClip(in.KeeperPhone, 32)
	rec.RunRatePct = t44AssessRound2(in.RunRatePct)
	rec.QualityPassPct = t44AssessRound2(in.QualityPassPct)
	rec.InspectCoverPct = t44AssessRound2(in.InspectCoverPct)
	rec.FeeCollectRatePct = t44AssessRound2(in.FeeCollectRatePct)
	rec.MonthlySubsidyBaseYuan = t44AssessRound2(in.MonthlySubsidyBaseYuan)
	rec.Status = t44AssessFacilityStatus(rec.RunRatePct, rec.QualityPassPct, rec.InspectCoverPct, strings.TrimSpace(in.Status))

	if rec.ID == 0 {
		if err := h.DB.Create(&rec).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "新增农村管护站台账失败："+err.Error())
			return
		}
	} else {
		if err := h.DB.Save(&rec).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新农村管护站台账失败："+err.Error())
			return
		}
	}

	t44AssessFillFacility(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t44AssessCountUnclosedRuralFaults(plantID uint) int {
	total := 0
	for _, tbl := range []string{"biz_rural_faults", "dr_rural_faults"} {
		if h.DB.Migrator().HasTable(tbl) {
			var cnt int64
			if err := h.DB.Table(tbl).Where("plant_id = ? AND fixed_at IS NULL", plantID).Count(&cnt).Error; err == nil {
				total += int(cnt)
			}
		}
	}
	return total
}

// t44AssessRuralPenaltyRatio 计算农村管护补贴阶梯核减比例（%）
// 当 QualityPassPct < 85 || UnclosedFaultCount > 0 || RunRatePct < 90 时触发 20%~30% 阶梯核减。
func t44AssessRuralPenaltyRatio(runRate, qualityPass, inspectCover float64, unclosedFaults int) float64 {
	triggers := 0
	if qualityPass < 85 {
		triggers++
	}
	if unclosedFaults > 0 {
		triggers++
	}
	if runRate < 90 {
		triggers++
	}
	if triggers == 0 {
		if inspectCover < 90 {
			return 5
		}
		return 0
	}
	if triggers >= 3 || qualityPass < 70 || unclosedFaults >= 3 {
		return 30
	}
	if triggers == 2 || qualityPass < 78 || runRate < 82 || unclosedFaults >= 2 {
		return 25
	}
	return 20
}

func (h *H) t44AssessSubsidyList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T44RuralSubsidy{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T44RuralSubsidy{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站农村补贴核销单")
			return
		}
		q = q.Where("plant_id = ?", v)
	}
	if fid := strings.TrimSpace(c.Query("facilityId")); fid != "" {
		q = q.Where("facility_id = ?", fid)
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}

	var allRows []T44RuralSubsidy
	q.Session(&gorm.Session{}).Order("month DESC, id DESC").Find(&allRows)
	var sumBase, sumPay float64
	var penaltyCnt, issuedCnt int
	for _, r := range allRows {
		sumBase += r.BaseYuan
		sumPay += r.FinalPayYuan
		if r.PenaltyRatioPct > 0 {
			penaltyCnt++
		}
		if r.Status == "issued" {
			issuedCnt++
		}
	}

	total := int64(len(allRows))
	page, size := bizPageArgs(c)
	startIdx := (page - 1) * size
	var pageRows []T44RuralSubsidy
	if startIdx < len(allRows) {
		endIdx := startIdx + size
		if endIdx > len(allRows) {
			endIdx = len(allRows)
		}
		pageRows = append(pageRows, allRows[startIdx:endIdx]...)
	}

	fmap := map[uint]T44RuralFacility{}
	if len(pageRows) > 0 {
		fids := make([]uint, 0, len(pageRows))
		for _, r := range pageRows {
			fids = append(fids, r.FacilityID)
		}
		var facs []T44RuralFacility
		h.DB.Where("id IN ?", fids).Find(&facs)
		for _, f := range facs {
			fmap[f.ID] = f
		}
	}
	names := t44AssessPlantMap(h.DB, sc.PlantIDs)
	for i := range pageRows {
		t44AssessFillSubsidy(&pageRows[i], names, fmap)
	}

	resp.OK(c, gin.H{
		"list":  pageRows,
		"total": total,
		"summary": gin.H{
			"total":        total,
			"penaltyCount": penaltyCnt,
			"issuedCount":  issuedCnt,
			"totalBase":    t44AssessRound2(sumBase),
			"totalPay":     t44AssessRound2(sumPay),
		},
	})
}

func (h *H) t44AssessSubsidyCalculate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		FacilityID uint   `json:"facilityId"`
		Month      string `json:"month"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.FacilityID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择有效的农村供排管护站")
		return
	}
	month, _, _, ok := t44AssessParseMonth(in.Month)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "考核月份格式不正确，须为 YYYY-MM")
		return
	}
	var fac T44RuralFacility
	if h.DB.Limit(1).Find(&fac, in.FacilityID); fac.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "农村管护站台账不存在")
		return
	}
	if !bizHasPlant(sc, fac.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对该厂站农村设施执行补贴测算")
		return
	}

	var existing T44RuralSubsidy
	h.DB.Where("facility_id = ? AND month = ?", fac.ID, month).Limit(1).Find(&existing)
	if existing.ID > 0 && existing.Status == "issued" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("设施「%s-%s」%s 补贴核销单已发放（%s），禁止重新测算", fac.TownName, fac.VillageName, month, existing.SubsidyCode))
		return
	}

	unclosed := h.t44AssessCountUnclosedRuralFaults(fac.PlantID)
	penaltyPct := t44AssessRuralPenaltyRatio(fac.RunRatePct, fac.QualityPassPct, fac.InspectCoverPct, unclosed)
	finalPay := t44AssessRound2(fac.MonthlySubsidyBaseYuan * (100.0 - penaltyPct) / 100.0)
	facName := fmt.Sprintf("%s · %s", fac.TownName, fac.VillageName)

	if existing.ID > 0 {
		existing.FacilityName = facName
		existing.PlantID = fac.PlantID
		existing.KeeperName = fac.KeeperName
		existing.RunRatePct = fac.RunRatePct
		existing.QualityPassPct = fac.QualityPassPct
		existing.InspectCoverPct = fac.InspectCoverPct
		existing.UnclosedFaultCount = unclosed
		existing.BaseYuan = fac.MonthlySubsidyBaseYuan
		existing.PenaltyRatioPct = penaltyPct
		existing.FinalPayYuan = finalPay
		existing.Verified = false
		existing.VerifiedBy = ""
		existing.Status = "draft"
		existing.IssuedAt = nil
		if err := h.DB.Save(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新农村补贴核销单失败："+err.Error())
			return
		}
	} else {
		existing = T44RuralSubsidy{
			SubsidyCode:        t44AssessNextCode("SUB"),
			FacilityID:         fac.ID,
			FacilityName:       facName,
			PlantID:            fac.PlantID,
			Month:              month,
			KeeperName:         fac.KeeperName,
			RunRatePct:         fac.RunRatePct,
			QualityPassPct:     fac.QualityPassPct,
			InspectCoverPct:    fac.InspectCoverPct,
			UnclosedFaultCount: unclosed,
			BaseYuan:           fac.MonthlySubsidyBaseYuan,
			PenaltyRatioPct:    penaltyPct,
			FinalPayYuan:       finalPay,
			Verified:           false,
			Status:             "draft",
		}
		if err := h.DB.Create(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "生成农村补贴核销单失败："+err.Error())
			return
		}
	}

	t44AssessFillSubsidy(&existing, t44AssessPlantMap(h.DB, []uint{existing.PlantID}), map[uint]T44RuralFacility{fac.ID: fac})
	resp.OK(c, existing)
}

func (h *H) t44AssessLoadSubsidy(c *gin.Context) (T44RuralSubsidy, bool) {
	id, ok := t44AssessID(c)
	if !ok {
		return T44RuralSubsidy{}, false
	}
	var rec T44RuralSubsidy
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "农村补贴核销单不存在")
		return T44RuralSubsidy{}, false
	}
	if !bizHasPlant(mw.Get(c), rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站农村补贴核销单")
		return T44RuralSubsidy{}, false
	}
	return rec, true
}

func (h *H) t44AssessSubsidyVerify(c *gin.Context) {
	rec, ok := h.t44AssessLoadSubsidy(c)
	if !ok {
		return
	}
	if rec.Status == "issued" {
		resp.Fail(c, http.StatusBadRequest, "该补贴核销单已发放，无需重复核验")
		return
	}
	if rec.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "该补贴核销单已完成核验验收")
		return
	}
	actor := t44AssessClip(t44AssessActor(c), 64)
	res := h.DB.Model(&T44RuralSubsidy{}).Where("id = ? AND status = ?", rec.ID, "draft").Updates(map[string]any{
		"verified":    true,
		"verified_by": actor,
		"status":      "verified",
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "现场核验验收失败："+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusBadRequest, "核销单状态已变更，请刷新后重试")
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillSubsidy(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}), nil)
	resp.OK(c, rec)
}

func (h *H) t44AssessSubsidyIssue(c *gin.Context) {
	rec, ok := h.t44AssessLoadSubsidy(c)
	if !ok {
		return
	}
	// 硬门禁 4：已发放不可重复发放
	if rec.Status == "issued" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：该管护补贴核销单已发放，禁止重复发放")
		return
	}
	// 硬门禁 4：未经过现场核验验收直接发放返回 HTTP 400
	if !rec.Verified || rec.Status == "draft" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：未经现场核验验收（Verified=false），禁止直接发放管护补贴")
		return
	}
	if rec.Status != "verified" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：当前状态不允许发放补贴")
		return
	}
	now := bizNow()
	res := h.DB.Model(&T44RuralSubsidy{}).Where("id = ? AND status = ? AND verified = ?", rec.ID, "verified", true).Updates(map[string]any{
		"status":    "issued",
		"issued_at": now,
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "补贴发放失败："+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusBadRequest, "补贴核销单状态已变更，请刷新后重试")
		return
	}
	h.DB.First(&rec, rec.ID)
	t44AssessFillSubsidy(&rec, t44AssessPlantMap(h.DB, []uint{rec.PlantID}), nil)
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 演示数据校准（空库守卫 + 幂等）

// PolishT44AssessRuralDemoData 幂等写入 T44-02 外委合同扣款结算单、农村供排长效管护站与补贴核销演示数据。
// 前置空库守卫：无 plants 表或厂站 count = 0 时直接返回 nil，不建表、不写数据。
func PolishT44AssessRuralDemoData(db *gorm.DB) error {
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

	if err := db.AutoMigrate(&T44ContractDeduction{}, &T44RuralFacility{}, &T44RuralSubsidy{}); err != nil {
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
	pName := func(p model.Plant) string {
		if strings.TrimSpace(p.ShortName) != "" {
			return p.ShortName
		}
		return p.Name
	}

	var cts []BizContract
	if db.Migrator().HasTable(&BizContract{}) {
		db.Order("id ASC").Limit(3).Find(&cts)
	}

	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	approvedAt := now.Add(-48 * time.Hour)
	paidAt := now.Add(-24 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 幂等写入 3 条外委扣款核算单（draft / submitted / paid）
		buildDemoEv := func(month string, base, pts float64, limsCnt, specCnt, qlCnt, hotCnt, woCnt, hoCnt int) (string, float64) {
			raw, capped := t44AssessTierDeduction(pts, base)
			ev := t44AssessEvidencePayload{
				Month:              month,
				FormulaDesc:        "阶梯扣款算式：0~10分按0.5%/分，10~25分部分按0.8%/分，超25分部分按1.2%/分，封顶不超过月度基数",
				MonthlyBaseFeeYuan: base,
				TotalDeductPoints:  pts,
				RawDeductionYuan:   raw,
				CappedDeduction:    capped,
				CalculatedAt:       now.Format("2006-01-02 15:04:05"),
				Items: []t44AssessEvidenceItem{
					{Key: "lims_samples", Name: "LIMS 超标/异常样本", TableName: "t41_lims_samples", UnitPoints: 3, Count: limsCnt, Points: float64(limsCnt * 3), DeductYuan: t44AssessRound2(capped * float64(limsCnt*3) / math.Max(1, pts))},
					{Key: "special_locks", Name: "特种设备超期锁票", TableName: "t42_eam_special_locks", UnitPoints: 5, Count: specCnt, Points: float64(specCnt * 5), DeductYuan: t44AssessRound2(capped * float64(specCnt*5) / math.Max(1, pts))},
					{Key: "quality_locks", Name: "月度数据质量反向锁", TableName: "t43_data_quality_locks", UnitPoints: 4, Count: qlCnt, Points: float64(qlCnt * 4), DeductYuan: t44AssessRound2(capped * float64(qlCnt*4) / math.Max(1, pts))},
					{Key: "hotline_supervise", Name: "热线低分二次督办投诉", TableName: "t42_hotline_tickets", UnitPoints: 2, Count: hotCnt, Points: float64(hotCnt * 2), DeductYuan: t44AssessRound2(capped * float64(hotCnt*2) / math.Max(1, pts))},
					{Key: "overdue_workorders", Name: "超期未闭环运维工单", TableName: "work_orders", UnitPoints: 2, Count: woCnt, Points: float64(woCnt * 2), DeductYuan: t44AssessRound2(capped * float64(woCnt*2) / math.Max(1, pts))},
					{Key: "handover_timeout", Name: "交接班超时未确认", TableName: "t41_ops_handovers", UnitPoints: 1, Count: hoCnt, Points: float64(hoCnt), DeductYuan: t44AssessRound2(capped * float64(hoCnt) / math.Max(1, pts))},
				},
			}
			b, _ := json.Marshal(ev)
			return string(b), capped
		}

		cMeta := func(idx int, defName, defVendor string) (uint, string, string, uint, float64) {
			if idx < len(cts) {
				ct := cts[idx]
				return ct.ID, ct.Name, ct.Vendor, ct.PlantID, t44AssessDefaultMonthlyBase(ct)
			}
			p := pAt(idx)
			return uint(900 + idx), pName(p) + defName, defVendor, p.ID, 60000
		}

		cid0, cname0, cv0, pid0, base0 := cMeta(0, "运营维护外委合同", "江苏清源环境运营有限公司")
		ev0, ded0 := buildDemoEv(curMonth, base0, 12, 1, 1, 0, 1, 1, 0)
		cid1, cname1, cv1, pid1, base1 := cMeta(1, "在线监测仪表运维合同", "上海科仪分析仪器有限公司")
		ev1, ded1 := buildDemoEv(curMonth, base1, 8, 1, 0, 1, 0, 0, 1)
		cid2, cname2, cv2, pid2, base2 := cMeta(2, "泵站及管网外委维保合同", "苏州碧水水务运营服务有限公司")
		ev2, ded2 := buildDemoEv(prevMonth, base2, 6, 0, 0, 1, 0, 1, 0)

		deductSeeds := []T44ContractDeduction{
			{
				DeductCode:         "DED-T44-DEMO-01",
				ContractID:         cid0,
				ContractName:       cname0,
				Vendor:             cv0,
				PlantID:            pid0,
				Month:              curMonth,
				MonthlyBaseFeeYuan: base0,
				AutoEvidenceJson:   ev0,
				TotalDeductPoints:  12,
				DeductionYuan:      ded0,
				PayableYuan:        t44AssessRound2(math.Max(0, base0-ded0)),
				Status:             "draft",
			},
			{
				DeductCode:         "DED-T44-DEMO-02",
				ContractID:         cid1,
				ContractName:       cname1,
				Vendor:             cv1,
				PlantID:            pid1,
				Month:              curMonth,
				MonthlyBaseFeeYuan: base1,
				AutoEvidenceJson:   ev1,
				TotalDeductPoints:  8,
				DeductionYuan:      ded1,
				AppealNote:         "仪表比对超差系原水浊度突增所致，申请调减 30%",
				AppealAdjustYuan:   t44AssessRound2(ded1 * 0.30),
				PayableYuan:        t44AssessRound2(math.Max(0, base1-ded1+t44AssessRound2(ded1*0.30))),
				Status:             "submitted",
				SubmittedBy:        "区域运维专员",
			},
			{
				DeductCode:         "DED-T44-DEMO-03",
				ContractID:         cid2,
				ContractName:       cname2,
				Vendor:             cv2,
				PlantID:            pid2,
				Month:              prevMonth,
				MonthlyBaseFeeYuan: base2,
				AutoEvidenceJson:   ev2,
				TotalDeductPoints:  6,
				DeductionYuan:      ded2,
				AppealNote:         "数据质量锁已于次日补齐校验并解锁，申请减免 60%",
				AppealAdjustYuan:   t44AssessRound2(ded2 * 0.60),
				ApprovalDocNo:      "JT-WW-2026-088",
				PayableYuan:        t44AssessRound2(math.Max(0, base2-ded2+t44AssessRound2(ded2*0.60))),
				Status:             "paid",
				SubmittedBy:        "区域运维专员",
				ApprovedBy:         "集团考核主任",
				ApprovedAt:         &approvedAt,
				PaidAt:             &paidAt,
			},
		}
		for _, d := range deductSeeds {
			var cnt int64
			if err := tx.Model(&T44ContractDeduction{}).Where("deduct_code = ?", d.DeductCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&d).Error; err != nil {
					return err
				}
			}
		}

		// 2. 幂等写入 4 座农村供水/农村污水长效管护站
		facSeeds := []T44RuralFacility{
			{
				FacilityCode:           "RUR-T44-DEMO-01",
				PlantID:                pAt(0).ID,
				TownName:               "东山镇",
				VillageName:            "太湖联村水厂",
				Category:               "农村供水",
				ScaleType:              "千吨万人",
				KeeperName:             "沈建国",
				KeeperPhone:            "13812601101",
				RunRatePct:             98.6,
				QualityPassPct:         99.2,
				InspectCoverPct:        96.5,
				FeeCollectRatePct:      94.8,
				MonthlySubsidyBaseYuan: 18000,
				Status:                 "normal",
			},
			{
				FacilityCode:           "RUR-T44-DEMO-02",
				PlantID:                pAt(1).ID,
				TownName:               "金庭镇",
				VillageName:            "堂里村集中供水站",
				Category:               "农村供水",
				ScaleType:              "千人以下",
				KeeperName:             "陆明华",
				KeeperPhone:            "13812601102",
				RunRatePct:             93.5,
				QualityPassPct:         91.0,
				InspectCoverPct:        87.2,
				FeeCollectRatePct:      88.0,
				MonthlySubsidyBaseYuan: 9500,
				Status:                 "warn",
			},
			{
				FacilityCode:           "RUR-T44-DEMO-03",
				PlantID:                pAt(2).ID,
				TownName:               "同里镇",
				VillageName:            "北联村分散农污站",
				Category:               "农村污水",
				ScaleType:              "分散微动力",
				KeeperName:             "顾志强",
				KeeperPhone:            "13812601103",
				RunRatePct:             96.8,
				QualityPassPct:         94.5,
				InspectCoverPct:        95.0,
				FeeCollectRatePct:      91.2,
				MonthlySubsidyBaseYuan: 8000,
				Status:                 "normal",
			},
			{
				FacilityCode:           "RUR-T44-DEMO-04",
				PlantID:                pAt(3).ID,
				TownName:               "黎里镇",
				VillageName:            "周庄村微动力农污站",
				Category:               "农村污水",
				ScaleType:              "分散微动力",
				KeeperName:             "周永林",
				KeeperPhone:            "13812601104",
				RunRatePct:             84.0,
				QualityPassPct:         79.5,
				InspectCoverPct:        81.0,
				FeeCollectRatePct:      76.5,
				MonthlySubsidyBaseYuan: 10000,
				Status:                 "rectifying",
			},
		}
		facByCode := map[string]T44RuralFacility{}
		for _, f := range facSeeds {
			var existing T44RuralFacility
			tx.Where("facility_code = ?", f.FacilityCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&f).Error; err != nil {
					return err
				}
				facByCode[f.FacilityCode] = f
			} else {
				facByCode[f.FacilityCode] = existing
			}
		}

		// 3. 幂等写入 3 条月度补贴核销单（draft 未验收 / verified 待发 / issued 已发）
		f1 := facByCode["RUR-T44-DEMO-01"]
		f2 := facByCode["RUR-T44-DEMO-02"]
		f4 := facByCode["RUR-T44-DEMO-04"]
		subSeeds := []T44RuralSubsidy{
			{
				SubsidyCode:        "SUB-T44-DEMO-01",
				FacilityID:         f4.ID,
				FacilityName:       f4.TownName + " · " + f4.VillageName,
				PlantID:            f4.PlantID,
				Month:              curMonth,
				KeeperName:         f4.KeeperName,
				RunRatePct:         f4.RunRatePct,
				QualityPassPct:     f4.QualityPassPct,
				InspectCoverPct:    f4.InspectCoverPct,
				UnclosedFaultCount: 1,
				BaseYuan:           f4.MonthlySubsidyBaseYuan,
				PenaltyRatioPct:    30,
				FinalPayYuan:       t44AssessRound2(f4.MonthlySubsidyBaseYuan * 0.70),
				Verified:           false,
				Status:             "draft",
			},
			{
				SubsidyCode:        "SUB-T44-DEMO-02",
				FacilityID:         f2.ID,
				FacilityName:       f2.TownName + " · " + f2.VillageName,
				PlantID:            f2.PlantID,
				Month:              curMonth,
				KeeperName:         f2.KeeperName,
				RunRatePct:         f2.RunRatePct,
				QualityPassPct:     f2.QualityPassPct,
				InspectCoverPct:    f2.InspectCoverPct,
				UnclosedFaultCount: 0,
				BaseYuan:           f2.MonthlySubsidyBaseYuan,
				PenaltyRatioPct:    5,
				FinalPayYuan:       t44AssessRound2(f2.MonthlySubsidyBaseYuan * 0.95),
				Verified:           true,
				VerifiedBy:         "区农水专管员",
				Status:             "verified",
			},
			{
				SubsidyCode:        "SUB-T44-DEMO-03",
				FacilityID:         f1.ID,
				FacilityName:       f1.TownName + " · " + f1.VillageName,
				PlantID:            f1.PlantID,
				Month:              prevMonth,
				KeeperName:         f1.KeeperName,
				RunRatePct:         f1.RunRatePct,
				QualityPassPct:     f1.QualityPassPct,
				InspectCoverPct:    f1.InspectCoverPct,
				UnclosedFaultCount: 0,
				BaseYuan:           f1.MonthlySubsidyBaseYuan,
				PenaltyRatioPct:    0,
				FinalPayYuan:       f1.MonthlySubsidyBaseYuan,
				Verified:           true,
				VerifiedBy:         "区农水专管员",
				Status:             "issued",
				IssuedAt:           &paidAt,
			},
		}
		for _, s := range subSeeds {
			var cnt int64
			if err := tx.Model(&T44RuralSubsidy{}).Where("subsidy_code = ?", s.SubsidyCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&s).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
