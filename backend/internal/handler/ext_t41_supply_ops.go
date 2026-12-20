package handler

// T41-07-r3 供水重型后台：
// 1. DMA IWA 水平衡与 CJJ 92-2016/2018 四项修正台账（独立保留 NRW 与 RBL，MNF 扣除合法夜间大户）
// 2. 爆管关阀闭环（DB 事务内生成抢修 WorkOrder 与停水公告 PubServiceNotice；复水前 GB 5749 冲洗+浊度/余氯硬门禁）
// 3. 大口径水表周期强检与在用监控
// 4. 二供水箱半年清洗消毒与 GB 5749 复检结案门禁

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41SupplyOps(a) })
}

var (
	t41Seq           uint32
	t41MonthRe       = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	t41MeterTypes    = map[string]bool{"电磁": true, "超声": true, "远传机械": true}
	t41BurstStatuses = map[string]bool{"reported": true, "valves_closed": true, "repairing": true, "flushed_tested": true, "reopened": true}
	t41MeterStatuses = map[string]bool{"active": true, "due_verify": true, "calibrating": true, "replaced": true}
	t41CleanStatuses = map[string]bool{"scheduled": true, "cleaning": true, "pending_lab": true, "closed": true}
)

const (
	t41Gb5749TurbMax = 1.0  // GB 5749-2022 末梢/水箱浊度限值 <= 1.0 NTU
	t41Gb5749ClMin   = 0.05 // GB 5749-2022 末梢游离余氯下限 >= 0.05 mg/L
	t41PolicyRblMax  = 9.0  // 建办城〔2022〕2 号：公共供水管网漏损率 <= 9.0%
	t41MeterDueDays  = 30   // 大口径水表强检到期提前预警天数
)

// ---------------------------------------------------------------- GORM 模型

// T41DmaBalance DMA IWA 水平衡与 CJJ 92-2016/2018 修正台账
type T41DmaBalance struct {
	model.Base
	PlantID           uint    `gorm:"index" json:"plantId"`
	DmaCode           string  `gorm:"size:64;index" json:"dmaCode"`
	DmaName           string  `gorm:"size:128" json:"dmaName"`
	PeriodMonth       string  `gorm:"size:16;index" json:"periodMonth"`
	InputM3           float64 `json:"inputM3"`
	AuthBilledM3      float64 `json:"authBilledM3"`
	AuthUnbilledM3    float64 `json:"authUnbilledM3"`
	ApparentLossM3    float64 `json:"apparentLossM3"`
	RealLossM3        float64 `json:"realLossM3"`
	RawLossPct        float64 `json:"rawLossPct"`
	BasicLeakPct      float64 `json:"basicLeakPct"`
	CorrMeterPct      float64 `json:"corrMeterPct"`
	CorrPipePct       float64 `json:"corrPipePct"`
	CorrPressurePct   float64 `json:"corrPressurePct"`
	CorrFrostPct      float64 `json:"corrFrostPct"`
	TotalCorrPct      float64 `json:"totalCorrPct"`
	CorrectedRblPct   float64 `json:"correctedRblPct"`
	CjjGrade          string  `gorm:"size:32" json:"cjjGrade"` // 一级(<=10%)|二级(<=12%)|未达标
	PolicyTargetMet   bool    `json:"policyTargetMet"`
	MnfGrossM3h       float64 `json:"mnfGrossM3h"`
	MnfLegalNightM3h  float64 `json:"mnfLegalNightM3h"`
	MnfSuspectLeakM3h float64 `json:"mnfSuspectLeakM3h"`
	LeakTaskTriggered bool    `json:"leakTaskTriggered"`
	Creator           string  `gorm:"size:64" json:"creator"`
	Note              string  `gorm:"size:255" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
}

func (T41DmaBalance) TableName() string { return "t41_dma_balances" }

// T41SupplyBurstValve 爆管关阀闭环记录
type T41SupplyBurstValve struct {
	model.Base
	EventCode          string     `gorm:"size:32;uniqueIndex" json:"eventCode"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	Location           string     `gorm:"size:200" json:"location"`
	PipeDnMm           int        `json:"pipeDnMm"`
	ValveList          string     `gorm:"size:500" json:"valveList"`
	AffectedHouseholds int        `json:"affectedHouseholds"`
	OutageHours        float64    `json:"outageHours"`
	Status             string     `gorm:"size:24;index" json:"status"` // reported|valves_closed|repairing|flushed_tested|reopened
	WorkOrderID        uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode      string     `gorm:"size:32" json:"workOrderCode"`
	NoticeID           uint       `gorm:"index" json:"noticeId"`
	NoticeCode         string     `gorm:"size:32" json:"noticeCode"`
	FlushedConfirmed   bool       `json:"flushedConfirmed"`
	ReopenTurbidityNtu *float64   `json:"reopenTurbidityNtu"`
	ReopenChlorineMgL  *float64   `json:"reopenChlorineMgL"`
	Tester             string     `gorm:"size:64" json:"tester"`
	TestedAt           *time.Time `json:"testedAt"`
	ReopenedAt         *time.Time `json:"reopenedAt"`
	Creator            string     `gorm:"size:64" json:"creator"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
}

func (T41SupplyBurstValve) TableName() string { return "t41_supply_burst_valves" }

// T41SupplyBigMeter 大口径水表周期强检与在用监控
type T41SupplyBigMeter struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	MeterCode        string     `gorm:"size:64;uniqueIndex" json:"meterCode"`
	UserName         string     `gorm:"size:128" json:"userName"`
	DnMm             int        `json:"dnMm"`
	MeterType        string     `gorm:"size:24" json:"meterType"` // 电磁|超声|远传机械
	LastVerifyAt     *time.Time `json:"lastVerifyAt"`
	NextVerifyAt     *time.Time `gorm:"index" json:"nextVerifyAt"`
	VerifyCycleYears int        `json:"verifyCycleYears"`
	DeviationPct     *float64   `json:"deviationPct"`
	IsDueSoon        bool       `json:"isDueSoon"`
	Status           string     `gorm:"size:24;index" json:"status"` // active|due_verify|calibrating|replaced
	VerifiedBy       string     `gorm:"size:64" json:"verifiedBy"`
	Remark           string     `gorm:"size:255" json:"remark"`
	PlantName        string     `gorm:"-" json:"plantName,omitempty"`
	DaysToVerify     *int       `gorm:"-" json:"daysToVerify,omitempty"`
}

func (T41SupplyBigMeter) TableName() string { return "t41_supply_big_meters" }

// T41SecTankClean 二供水箱半年清洗消毒与 GB 5749 复检记录
type T41SecTankClean struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	PumpRoomName    string     `gorm:"size:128" json:"pumpRoomName"`
	TankCode        string     `gorm:"size:64;index" json:"tankCode"`
	VolumeM3        float64    `json:"volumeM3"`
	LastCleanAt     *time.Time `json:"lastCleanAt"`
	NextCleanAt     *time.Time `gorm:"index" json:"nextCleanAt"`
	CleanCompany    string     `gorm:"size:128" json:"cleanCompany"`
	DisinfectMethod string     `gorm:"size:64" json:"disinfectMethod"`
	TurbidityNtu    *float64   `json:"turbidityNtu"`
	FreeChlorineMgL *float64   `json:"freeChlorineMgL"`
	MicrobialPass   bool       `json:"microbialPass"`
	LabPass         bool       `json:"labPass"`
	Status          string     `gorm:"size:24;index" json:"status"` // scheduled|cleaning|pending_lab|closed
	Cleaner         string     `gorm:"size:64" json:"cleaner"`
	LabReportNo     string     `gorm:"size:64" json:"labReportNo"`
	LabTestedAt     *time.Time `json:"labTestedAt"`
	ClosedAt        *time.Time `json:"closedAt"`
	Note            string     `gorm:"size:255" json:"note"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
}

func (T41SecTankClean) TableName() string { return "t41_sec_tank_cleans" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT41SupplyOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		_ = h.DB.AutoMigrate(
			&T41DmaBalance{},
			&T41SupplyBurstValve{},
			&T41SupplyBigMeter{},
			&T41SecTankClean{},
		)
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/t41-supply", bizMenuGuard("order"))
	needWrite := bizNeedAny("order.leak.handle", "order.dispatch.edit")

	// DMA 水平衡与 CJJ 92 修正
	bizR(g, "GET", "/dma-balances", "DMA水平衡与CJJ92台账", h.t41DmaBalanceList)
	bizR(g, "POST", "/dma-balances", "新增DMA水平衡核算", needWrite, h.t41DmaBalanceCreate)
	bizR(g, "PUT", "/dma-balances/:id", "更新DMA水平衡与修正", needWrite, h.t41DmaBalanceUpdate)
	bizR(g, "POST", "/dma-balances/:id/trigger-leak", "MNF疑似漏失下发检漏", needWrite, h.t41DmaBalanceTriggerLeak)

	// 爆管关阀与复水门禁
	bizR(g, "GET", "/bursts", "爆管关阀事件列表", h.t41BurstList)
	bizR(g, "POST", "/bursts", "登记爆管事件", needWrite, h.t41BurstCreate)
	bizR(g, "PUT", "/bursts/:id", "更新爆管关阀信息", needWrite, h.t41BurstUpdate)
	bizR(g, "POST", "/bursts/:id/close-valves", "确认关阀联动工单公告", needWrite, h.t41BurstCloseValves)
	bizR(g, "POST", "/bursts/:id/repair", "爆管抢修施工", needWrite, h.t41BurstRepair)
	bizR(g, "POST", "/bursts/:id/flush-test", "复水冲洗与水质复检", needWrite, h.t41BurstFlushTest)
	bizR(g, "POST", "/bursts/:id/reopen", "爆管复水通水准入", needWrite, h.t41BurstReopen)

	// 大口径水表强检
	bizR(g, "GET", "/big-meters", "大口径水表强检台账", h.t41BigMeterList)
	bizR(g, "POST", "/big-meters", "新增大口径水表", needWrite, h.t41BigMeterCreate)
	bizR(g, "PUT", "/big-meters/:id", "更新大口径水表", needWrite, h.t41BigMeterUpdate)
	bizR(g, "POST", "/big-meters/:id/verify", "登记强检结果", needWrite, h.t41BigMeterVerify)
	bizR(g, "POST", "/big-meters/:id/replace", "更换大口径水表", needWrite, h.t41BigMeterReplace)

	// 二供水箱半年清洗与 GB 5749 复检
	bizR(g, "GET", "/tank-cleans", "二供水箱清洗台账", h.t41TankCleanList)
	bizR(g, "POST", "/tank-cleans", "新增二供水箱清洗计划", needWrite, h.t41TankCleanCreate)
	bizR(g, "PUT", "/tank-cleans/:id", "更新二供水箱清洗计划", needWrite, h.t41TankCleanUpdate)
	bizR(g, "POST", "/tank-cleans/:id/start", "开始二供水箱清洗消毒", needWrite, h.t41TankCleanStart)
	bizR(g, "POST", "/tank-cleans/:id/finish-clean", "完成清洗待复检", needWrite, h.t41TankCleanFinishClean)
	bizR(g, "POST", "/tank-cleans/:id/lab", "录入GB5749复检", needWrite, h.t41TankCleanLab)
	bizR(g, "POST", "/tank-cleans/:id/close", "二供水箱清洗验收结案", needWrite, h.t41TankCleanClose)
}

// ---------------------------------------------------------------- 通用工具

func t41SupplyRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t41Finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t41FloatPtr(v float64) *float64 {
	x := v
	return &x
}

func t41SupplyCode(prefix string) string {
	n := atomic.AddUint32(&t41Seq, 1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, bizNow().Format("060102150405"), n)
}

func t41Trunc(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t41SupplyActorName(b *bizCtx) string {
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "系统"
}

func t41ParamID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "参数 ID 无效")
		return 0, false
	}
	return uint(v), true
}

func t41ParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006-01-02",
		"2006-01-02T15:04",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(bizLoc), true
	}
	return time.Time{}, false
}

// t41ScopedPlantFilter 解析 ?plantId=，无参数则返回当前用户所有可见厂站；越权返回 403
func t41ScopedPlantFilter(c *gin.Context, sc *mw.Scope) ([]uint, bool) {
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		pid, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || pid == 0 || !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
			return nil, false
		}
		return []uint{uint(pid)}, true
	}
	if len(sc.PlantIDs) == 0 {
		return nil, true
	}
	return sc.PlantIDs, true
}

// ---------------------------------------------------------------- CJJ 92-2016/2018 核算引擎

// t41ApplyCjj92 依据 IWA 水平衡及 CJJ 92-2016/2018 严格计算 NRW、Rwl、Rn、Rbl、评定等级、政策达标与 MNF 疑似漏失
func t41ApplyCjj92(rec *T41DmaBalance) error {
	if !t41Finite(rec.InputM3) || rec.InputM3 <= 0 {
		return errors.New("供水总量必须大于 0")
	}
	for _, item := range []struct {
		v    float64
		name string
	}{
		{rec.AuthBilledM3, "计费水量"},
		{rec.AuthUnbilledM3, "免费合法水量"},
		{rec.ApparentLossM3, "表观漏失水量"},
		{rec.CorrMeterPct, "抄表到户修正"},
		{rec.CorrPipePct, "单位管长修正"},
		{rec.CorrPressurePct, "年均压力修正"},
		{rec.CorrFrostPct, "最大冻土修正"},
		{rec.MnfGrossM3h, "夜间最小流量"},
		{rec.MnfLegalNightM3h, "合法夜间大户基线"},
	} {
		if !t41Finite(item.v) || item.v < 0 {
			return fmt.Errorf("%s不能为负数或非有限数值", item.name)
		}
	}
	if rec.AuthBilledM3+rec.AuthUnbilledM3 > rec.InputM3+1e-6 {
		return errors.New("计费水量与免费合法水量之和不能超过供水总量")
	}
	gap := math.Max(0, rec.InputM3-rec.AuthBilledM3-rec.AuthUnbilledM3)
	if rec.ApparentLossM3 > gap+1e-6 {
		return errors.New("表观漏失水量不能超过总漏损水量")
	}
	for _, c := range []float64{rec.CorrMeterPct, rec.CorrPipePct, rec.CorrPressurePct, rec.CorrFrostPct} {
		if c > 20 {
			return errors.New("单项 CJJ 92 修正值超出合理范围（0~20%）")
		}
	}

	rec.InputM3 = t41SupplyRound(rec.InputM3, 2)
	rec.AuthBilledM3 = t41SupplyRound(rec.AuthBilledM3, 2)
	rec.AuthUnbilledM3 = t41SupplyRound(rec.AuthUnbilledM3, 2)
	rec.ApparentLossM3 = t41SupplyRound(rec.ApparentLossM3, 2)
	rec.RealLossM3 = t41SupplyRound(math.Max(0, gap-rec.ApparentLossM3), 2)

	// 独立保留两笔账：NRW（产销差）仅扣计费售水；Rwl（基本漏损率）扣计费+免费合法用水
	rec.RawLossPct = t41SupplyRound((rec.InputM3-rec.AuthBilledM3)/rec.InputM3*100, 2)
	rec.BasicLeakPct = t41SupplyRound((rec.InputM3-rec.AuthBilledM3-rec.AuthUnbilledM3)/rec.InputM3*100, 2)

	rec.CorrMeterPct = t41SupplyRound(rec.CorrMeterPct, 2)
	rec.CorrPipePct = t41SupplyRound(rec.CorrPipePct, 2)
	rec.CorrPressurePct = t41SupplyRound(rec.CorrPressurePct, 2)
	rec.CorrFrostPct = t41SupplyRound(rec.CorrFrostPct, 2)
	rec.TotalCorrPct = t41SupplyRound(rec.CorrMeterPct+rec.CorrPipePct+rec.CorrPressurePct+rec.CorrFrostPct, 2)
	rec.CorrectedRblPct = t41SupplyRound(math.Max(0, rec.BasicLeakPct-rec.TotalCorrPct), 2)

	switch {
	case rec.CorrectedRblPct <= 10.0:
		rec.CjjGrade = "一级(<=10%)"
	case rec.CorrectedRblPct <= 12.0:
		rec.CjjGrade = "二级(<=12%)"
	default:
		rec.CjjGrade = "未达标"
	}
	rec.PolicyTargetMet = rec.CorrectedRblPct <= t41PolicyRblMax

	rec.MnfGrossM3h = t41SupplyRound(rec.MnfGrossM3h, 2)
	rec.MnfLegalNightM3h = t41SupplyRound(rec.MnfLegalNightM3h, 2)
	rec.MnfSuspectLeakM3h = t41SupplyRound(math.Max(0, rec.MnfGrossM3h-rec.MnfLegalNightM3h), 2)
	return nil
}

// ---------------------------------------------------------------- 1. DMA 水平衡接口

type t41DmaBalanceIn struct {
	PlantID          uint    `json:"plantId"`
	DmaCode          string  `json:"dmaCode"`
	DmaName          string  `json:"dmaName"`
	PeriodMonth      string  `json:"periodMonth"`
	InputM3          float64 `json:"inputM3"`
	AuthBilledM3     float64 `json:"authBilledM3"`
	AuthUnbilledM3   float64 `json:"authUnbilledM3"`
	ApparentLossM3   float64 `json:"apparentLossM3"`
	CorrMeterPct     float64 `json:"corrMeterPct"`
	CorrPipePct      float64 `json:"corrPipePct"`
	CorrPressurePct  float64 `json:"corrPressurePct"`
	CorrFrostPct     float64 `json:"corrFrostPct"`
	MnfGrossM3h      float64 `json:"mnfGrossM3h"`
	MnfLegalNightM3h float64 `json:"mnfLegalNightM3h"`
	Note             string  `json:"note"`
}

func (h *H) t41DmaBalanceList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t41ScopedPlantFilter(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T41DmaBalance{}, "total": 0, "summary": gin.H{"totalCount": 0}})
		return
	}
	q := h.DB.Model(&T41DmaBalance{}).Where("plant_id IN ?", pids)
	if m := strings.TrimSpace(c.Query("periodMonth")); m != "" {
		q = q.Where("period_month = ?", m)
	}
	if g := strings.TrimSpace(c.Query("grade")); g != "" {
		q = q.Where("cjj_grade = ?", g)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(dma_code LIKE ? OR dma_name LIKE ?)", lk, lk)
	}

	var all []T41DmaBalance
	q.Order("period_month desc, id desc").Find(&all)
	total := int64(len(all))

	var sumIn, sumBill, sumUnbill, sumApp, sumReal, sumMnfSuspect float64
	var sumRnM, sumRnP, sumRnPr, sumRnF float64
	policyMet, suspectCnt := 0, 0
	for _, r := range all {
		sumIn += r.InputM3
		sumBill += r.AuthBilledM3
		sumUnbill += r.AuthUnbilledM3
		sumApp += r.ApparentLossM3
		sumReal += r.RealLossM3
		sumMnfSuspect += r.MnfSuspectLeakM3h
		sumRnM += r.InputM3 * r.CorrMeterPct
		sumRnP += r.InputM3 * r.CorrPipePct
		sumRnPr += r.InputM3 * r.CorrPressurePct
		sumRnF += r.InputM3 * r.CorrFrostPct
		if r.PolicyTargetMet {
			policyMet++
		}
		if r.MnfSuspectLeakM3h > 0 {
			suspectCnt++
		}
	}

	summary := gin.H{
		"totalCount":           len(all),
		"policyMetCount":       policyMet,
		"suspectMnfCount":      suspectCnt,
		"totalInputM3":         nil,
		"totalAuthBilledM3":    nil,
		"totalAuthUnbilledM3":  nil,
		"totalApparentLossM3":  nil,
		"totalRealLossM3":      nil,
		"totalMnfSuspectM3h":   nil,
		"avgRawLossPct":        nil,
		"avgBasicLeakPct":      nil,
		"avgTotalCorrPct":      nil,
		"avgCorrectedRblPct":   nil,
		"weightedPolicyTarget": nil,
	}
	if len(all) > 0 && sumIn > 0 {
		nrw := t41SupplyRound((sumIn-sumBill)/sumIn*100, 2)
		rwl := t41SupplyRound((sumIn-sumBill-sumUnbill)/sumIn*100, 2)
		rn := t41SupplyRound((sumRnM+sumRnP+sumRnPr+sumRnF)/sumIn, 2)
		rbl := t41SupplyRound(math.Max(0, rwl-rn), 2)
		summary["totalInputM3"] = t41SupplyRound(sumIn, 2)
		summary["totalAuthBilledM3"] = t41SupplyRound(sumBill, 2)
		summary["totalAuthUnbilledM3"] = t41SupplyRound(sumUnbill, 2)
		summary["totalApparentLossM3"] = t41SupplyRound(sumApp, 2)
		summary["totalRealLossM3"] = t41SupplyRound(sumReal, 2)
		summary["totalMnfSuspectM3h"] = t41SupplyRound(sumMnfSuspect, 2)
		summary["avgRawLossPct"] = nrw
		summary["avgBasicLeakPct"] = rwl
		summary["avgTotalCorrPct"] = rn
		summary["avgCorrectedRblPct"] = rbl
		summary["weightedPolicyTarget"] = rbl <= t41PolicyRblMax
	}

	p, s := bizPageArgs(c)
	start := (p - 1) * s
	end := start + s
	if start > len(all) {
		start = len(all)
	}
	if end > len(all) {
		end = len(all)
	}
	names := h.plantNames(b.sc.PlantIDs)
	pageRows := make([]T41DmaBalance, 0, end-start)
	for _, item := range all[start:end] {
		item.PlantName = names[item.PlantID]
		pageRows = append(pageRows, item)
	}
	resp.OK(c, gin.H{"list": pageRows, "total": total, "summary": summary})
}

func (h *H) t41DmaBalanceCreate(c *gin.Context) {
	b := bizGet(c)
	var in t41DmaBalanceIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站录入水平衡")
		return
	}
	in.DmaCode = t41Trunc(in.DmaCode, 64)
	in.DmaName = t41Trunc(in.DmaName, 128)
	if in.DmaCode == "" || in.DmaName == "" {
		resp.Fail(c, http.StatusBadRequest, "DMA 编码与名称必填")
		return
	}
	period := strings.TrimSpace(in.PeriodMonth)
	if period == "" {
		period = bizNow().Format("2006-01")
	} else if !t41MonthRe.MatchString(period) {
		resp.Fail(c, http.StatusBadRequest, "核算月份格式应为 YYYY-MM")
		return
	}
	rec := T41DmaBalance{
		PlantID:          in.PlantID,
		DmaCode:          in.DmaCode,
		DmaName:          in.DmaName,
		PeriodMonth:      period,
		InputM3:          in.InputM3,
		AuthBilledM3:     in.AuthBilledM3,
		AuthUnbilledM3:   in.AuthUnbilledM3,
		ApparentLossM3:   in.ApparentLossM3,
		CorrMeterPct:     in.CorrMeterPct,
		CorrPipePct:      in.CorrPipePct,
		CorrPressurePct:  in.CorrPressurePct,
		CorrFrostPct:     in.CorrFrostPct,
		MnfGrossM3h:      in.MnfGrossM3h,
		MnfLegalNightM3h: in.MnfLegalNightM3h,
		Creator:          t41SupplyActorName(b),
		Note:             t41Trunc(in.Note, 255),
	}
	if err := t41ApplyCjj92(&rec); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存 DMA 水平衡记录失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41DmaBalanceUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41DmaBalance
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "水平衡记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权修改该厂站水平衡记录")
		return
	}
	var in t41DmaBalanceIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID != 0 && in.PlantID != rec.PlantID {
		if !bizHasPlant(b.sc, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权转移至目标厂站")
			return
		}
		rec.PlantID = in.PlantID
	}
	if strings.TrimSpace(in.DmaCode) != "" {
		rec.DmaCode = t41Trunc(in.DmaCode, 64)
	}
	if strings.TrimSpace(in.DmaName) != "" {
		rec.DmaName = t41Trunc(in.DmaName, 128)
	}
	if strings.TrimSpace(in.PeriodMonth) != "" {
		if !t41MonthRe.MatchString(strings.TrimSpace(in.PeriodMonth)) {
			resp.Fail(c, http.StatusBadRequest, "核算月份格式应为 YYYY-MM")
			return
		}
		rec.PeriodMonth = strings.TrimSpace(in.PeriodMonth)
	}
	rec.InputM3 = in.InputM3
	rec.AuthBilledM3 = in.AuthBilledM3
	rec.AuthUnbilledM3 = in.AuthUnbilledM3
	rec.ApparentLossM3 = in.ApparentLossM3
	rec.CorrMeterPct = in.CorrMeterPct
	rec.CorrPipePct = in.CorrPipePct
	rec.CorrPressurePct = in.CorrPressurePct
	rec.CorrFrostPct = in.CorrFrostPct
	rec.MnfGrossM3h = in.MnfGrossM3h
	rec.MnfLegalNightM3h = in.MnfLegalNightM3h
	if strings.TrimSpace(in.Note) != "" || in.Note == "" {
		rec.Note = t41Trunc(in.Note, 255)
	}
	if err := t41ApplyCjj92(&rec); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新 DMA 水平衡失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func t41PlantOrgPath(tx *gorm.DB, pid uint) string {
	var o model.Org
	tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).Limit(1).Find(&o)
	return o.Path
}

func (h *H) t41DmaBalanceTriggerLeak(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41DmaBalance
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "水平衡记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站记录")
		return
	}
	if rec.LeakTaskTriggered {
		resp.Fail(c, http.StatusBadRequest, "该 DMA 已下发检漏任务，请勿重复下发")
		return
	}
	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&rec, id).Error; err != nil {
			return err
		}
		if rec.LeakTaskTriggered {
			return errors.New("该 DMA 已下发检漏任务")
		}
		due := time.Now().Add(24 * time.Hour)
		wo = model.WorkOrder{
			Code:     t41SupplyCode("WO"),
			PlantID:  rec.PlantID,
			OrgPath:  t41PlantOrgPath(tx, rec.PlantID),
			Type:     "巡检",
			Title:    t41Trunc(fmt.Sprintf("DMA 夜间漏失排查：%s (%s)", rec.DmaName, rec.DmaCode), 255),
			Content:  fmt.Sprintf("核算月份 %s：RBL=%.2f%%（%s），MNF 扣除合法夜间大户后疑似漏失 %.2f m³/h，请开展夜间听漏与阀门分段排查。", rec.PeriodMonth, rec.CorrectedRblPct, rec.CjjGrade, rec.MnfSuspectLeakM3h),
			Priority: 2,
			Status:   "pending",
			Creator:  t41SupplyActorName(b),
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			_ = tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     rec.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       t41SupplyActorName(b),
				Opinion:     "MNF 疑似漏失自动触发检漏任务",
			}).Error
		}
		rec.LeakTaskTriggered = true
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"balance": rec, "workOrder": wo})
}

// ---------------------------------------------------------------- 2. 爆管关阀与复水门禁

func (h *H) t41BurstList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t41ScopedPlantFilter(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T41SupplyBurstValve{}, "total": 0, "counts": gin.H{}})
		return
	}
	base := h.DB.Model(&T41SupplyBurstValve{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(event_code LIKE ? OR location LIKE ? OR valve_list LIKE ? OR work_order_code LIKE ?)", lk, lk, lk, lk)
	}
	type kv struct {
		K string
		N int64
	}
	var kvs []kv
	base.Session(&gorm.Session{}).Select("status as k, count(*) as n").Group("status").Scan(&kvs)
	counts := map[string]int64{"reported": 0, "valves_closed": 0, "repairing": 0, "flushed_tested": 0, "reopened": 0}
	for _, x := range kvs {
		counts[x.K] = x.N
	}
	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t41BurstStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T41SupplyBurstValve
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": total, "counts": counts})
}

func (h *H) t41BurstCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID            uint    `json:"plantId"`
		EventCode          string  `json:"eventCode"`
		Location           string  `json:"location"`
		PipeDnMm           int     `json:"pipeDnMm"`
		ValveList          string  `json:"valveList"`
		AffectedHouseholds int     `json:"affectedHouseholds"`
		OutageHours        float64 `json:"outageHours"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站登记爆管事件")
		return
	}
	in.Location = t41Trunc(in.Location, 200)
	in.ValveList = t41Trunc(in.ValveList, 500)
	if in.Location == "" || in.PipeDnMm <= 0 || in.ValveList == "" {
		resp.Fail(c, http.StatusBadRequest, "爆管点位、管径 DN 及需关阀门清单必填")
		return
	}
	if in.AffectedHouseholds < 0 || !t41Finite(in.OutageHours) || in.OutageHours < 0 {
		resp.Fail(c, http.StatusBadRequest, "影响户数与预计停水时长不能为负")
		return
	}
	code := t41Trunc(in.EventCode, 32)
	if code == "" {
		code = t41SupplyCode("BG")
	}
	rec := T41SupplyBurstValve{
		EventCode:          code,
		PlantID:            in.PlantID,
		Location:           in.Location,
		PipeDnMm:           in.PipeDnMm,
		ValveList:          in.ValveList,
		AffectedHouseholds: in.AffectedHouseholds,
		OutageHours:        t41SupplyRound(in.OutageHours, 1),
		Status:             "reported",
		Creator:            t41SupplyActorName(b),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建爆管事件失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41BurstUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBurstValve
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "爆管事件不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站事件")
		return
	}
	if rec.Status == "reopened" {
		resp.Fail(c, http.StatusBadRequest, "事件已复水闭环，不可修改")
		return
	}
	var in struct {
		Location           string   `json:"location"`
		PipeDnMm           int      `json:"pipeDnMm"`
		ValveList          string   `json:"valveList"`
		AffectedHouseholds *int     `json:"affectedHouseholds"`
		OutageHours        *float64 `json:"outageHours"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.Location) != "" {
		rec.Location = t41Trunc(in.Location, 200)
	}
	if in.PipeDnMm > 0 {
		rec.PipeDnMm = in.PipeDnMm
	}
	if strings.TrimSpace(in.ValveList) != "" {
		rec.ValveList = t41Trunc(in.ValveList, 500)
	}
	if in.AffectedHouseholds != nil && *in.AffectedHouseholds >= 0 {
		rec.AffectedHouseholds = *in.AffectedHouseholds
	}
	if in.OutageHours != nil && t41Finite(*in.OutageHours) && *in.OutageHours >= 0 {
		rec.OutageHours = t41SupplyRound(*in.OutageHours, 1)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新爆管信息失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

// t41BurstCloseValves 在 DB 事务内推进为 valves_closed，联动生成抢修 WorkOrder 与停水公告 PubServiceNotice
func (h *H) t41BurstCloseValves(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var check T41SupplyBurstValve
	if h.DB.Limit(1).Find(&check, id); check.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "爆管事件不存在")
		return
	}
	if !bizHasPlant(b.sc, check.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站事件")
		return
	}
	var in struct {
		ValveList          string   `json:"valveList"`
		AffectedHouseholds *int     `json:"affectedHouseholds"`
		OutageHours        *float64 `json:"outageHours"`
		WaterGuarantee     string   `json:"waterGuarantee"`
	}
	_ = c.ShouldBindJSON(&in)

	var rec T41SupplyBurstValve
	var wo model.WorkOrder
	var notice PubServiceNotice
	var noticePublished bool

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&rec, id).Error; err != nil {
			return err
		}
		if rec.Status != "reported" {
			return errors.New("仅「已接报」状态可执行确认关阀")
		}
		if strings.TrimSpace(in.ValveList) != "" {
			rec.ValveList = t41Trunc(in.ValveList, 500)
		}
		if in.AffectedHouseholds != nil && *in.AffectedHouseholds >= 0 {
			rec.AffectedHouseholds = *in.AffectedHouseholds
		}
		if in.OutageHours != nil && t41Finite(*in.OutageHours) && *in.OutageHours >= 0 {
			rec.OutageHours = t41SupplyRound(*in.OutageHours, 1)
		}
		now := bizNow()
		hours := rec.OutageHours
		if hours <= 0 {
			hours = 4
		}
		due := now.Add(time.Duration(hours * float64(time.Hour)))
		orgPath := t41PlantOrgPath(tx, rec.PlantID)
		if orgPath == "" && b != nil && b.sc != nil {
			orgPath = b.sc.RootPath
		}
		if orgPath == "" {
			orgPath = "/"
		}
		actor := t41SupplyActorName(b)

		wo = model.WorkOrder{
			Code:     t41SupplyCode("WO"),
			PlantID:  rec.PlantID,
			OrgPath:  orgPath,
			Type:     "维修",
			Title:    t41Trunc(fmt.Sprintf("爆管关阀抢修：%s (DN%d)", rec.Location, rec.PipeDnMm), 255),
			Content:  fmt.Sprintf("事件编号 %s；关阀清单：%s；预计停水 %.1f 小时，影响约 %d 户。复水前必须完成管道冲洗与末梢浊度/余氯复检。", rec.EventCode, rec.ValveList, hours, rec.AffectedHouseholds),
			Priority: 1,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			if err := tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     rec.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       actor,
				Opinion:     fmt.Sprintf("爆管事件 %s 关阀联动自动派发抢修单", rec.EventCode),
			}).Error; err != nil {
				return err
			}
		}

		if tx.Migrator().HasTable(&PubServiceNotice{}) {
			guarantee := t41Trunc(in.WaterGuarantee, 255)
			if guarantee == "" {
				guarantee = "已启动区域管网转供并配置应急送水保障"
			}
			est := due
			notice = PubServiceNotice{
				Code:           t41SupplyCode("TZ"),
				Title:          t41Trunc(fmt.Sprintf("%s DN%d 供水管道突发爆管关阀停水抢修通知", rec.Location, rec.PipeDnMm), 120),
				Kind:           "emergency_repair",
				Status:         "ongoing",
				Areas:          t41Trunc(fmt.Sprintf("%s（预计影响约 %d 户）", rec.Location, rec.AffectedHouseholds), 255),
				OrgPath:        orgPath,
				StartAt:        now,
				EstimatedEndAt: &est,
				WaterGuarantee: guarantee,
				Hotline:        pubBoardsDefaultLine,
				Note:           t41Trunc(fmt.Sprintf("关联爆管事件 %s，关阀清单：%s", rec.EventCode, rec.ValveList), 255),
				Published:      true,
			}
			if err := tx.Create(&notice).Error; err != nil {
				return err
			}
			noticePublished = true
			rec.NoticeID = notice.ID
			rec.NoticeCode = notice.Code
		}

		rec.Status = "valves_closed"
		rec.WorkOrderID = wo.ID
		rec.WorkOrderCode = wo.Code
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	out := gin.H{"burst": rec, "workOrder": wo}
	if noticePublished {
		out["notice"] = notice
	}
	resp.OK(c, out)
}

func (h *H) t41BurstRepair(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBurstValve
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "爆管事件不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站事件")
		return
	}
	if rec.Status != "valves_closed" {
		resp.Fail(c, http.StatusBadRequest, "仅「已关阀」状态可进入抢修施工")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		rec.Status = "repairing"
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		if rec.WorkOrderID > 0 {
			_ = tx.Model(&model.WorkOrder{}).Where("id = ? AND status = ?", rec.WorkOrderID, "pending").
				Updates(map[string]any{"status": "processing", "assignee": t41SupplyActorName(b)}).Error
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "推进抢修状态失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

type t41BurstTestIn struct {
	FlushedConfirmed   *bool    `json:"flushedConfirmed"`
	ReopenTurbidityNtu *float64 `json:"reopenTurbidityNtu"`
	ReopenChlorineMgL  *float64 `json:"reopenChlorineMgL"`
	Tester             string   `json:"tester"`
}

func t41ValidateBurstGate(rec *T41SupplyBurstValve) (bool, string) {
	if !rec.FlushedConfirmed {
		return false, "复水准入拦截：未完成管道冲洗排放确认（FlushedConfirmed=false），禁止复水通水"
	}
	if rec.ReopenTurbidityNtu == nil || !t41Finite(*rec.ReopenTurbidityNtu) || *rec.ReopenTurbidityNtu < 0 {
		return false, "复水准入拦截：缺少有效末梢浑浊度实测值，禁止复水通水"
	}
	if *rec.ReopenTurbidityNtu > t41Gb5749TurbMax {
		return false, fmt.Sprintf("复水准入拦截：末梢浊度 %.2f NTU 超过 GB 5749 限值（≤ %.1f NTU），禁止复水通水", *rec.ReopenTurbidityNtu, t41Gb5749TurbMax)
	}
	if rec.ReopenChlorineMgL == nil || !t41Finite(*rec.ReopenChlorineMgL) || *rec.ReopenChlorineMgL < 0 {
		return false, "复水准入拦截：缺少有效末梢余氯实测值，禁止复水通水"
	}
	if *rec.ReopenChlorineMgL < t41Gb5749ClMin {
		return false, fmt.Sprintf("复水准入拦截：末梢余氯 %.2f mg/L 低于 GB 5749 限值（≥ %.2f mg/L），禁止复水通水", *rec.ReopenChlorineMgL, t41Gb5749ClMin)
	}
	if rec.TestedAt == nil {
		return false, "复水准入拦截：尚未登记末梢水质复检时间，禁止复水通水"
	}
	return true, ""
}

func (h *H) t41BurstFlushTest(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBurstValve
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "爆管事件不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站事件")
		return
	}
	if rec.Status == "reported" || rec.Status == "reopened" {
		resp.Fail(c, http.StatusBadRequest, "当前状态不可提交冲洗与水质复检")
		return
	}
	var in t41BurstTestIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.FlushedConfirmed != nil {
		rec.FlushedConfirmed = *in.FlushedConfirmed
	}
	if in.ReopenTurbidityNtu != nil {
		if !t41Finite(*in.ReopenTurbidityNtu) || *in.ReopenTurbidityNtu < 0 {
			resp.Fail(c, http.StatusBadRequest, "末梢浊度须为非负有效数值")
			return
		}
		v := t41SupplyRound(*in.ReopenTurbidityNtu, 3)
		rec.ReopenTurbidityNtu = &v
	}
	if in.ReopenChlorineMgL != nil {
		if !t41Finite(*in.ReopenChlorineMgL) || *in.ReopenChlorineMgL < 0 {
			resp.Fail(c, http.StatusBadRequest, "末梢余氯须为非负有效数值")
			return
		}
		v := t41SupplyRound(*in.ReopenChlorineMgL, 3)
		rec.ReopenChlorineMgL = &v
	}
	if strings.TrimSpace(in.Tester) != "" {
		rec.Tester = t41Trunc(in.Tester, 64)
	} else if rec.Tester == "" {
		rec.Tester = t41SupplyActorName(b)
	}
	now := bizNow()
	if rec.ReopenTurbidityNtu != nil || rec.ReopenChlorineMgL != nil {
		rec.TestedAt = &now
	}
	pass, reason := t41ValidateBurstGate(&rec)
	if pass {
		rec.Status = "flushed_tested"
	} else if rec.Status == "flushed_tested" {
		rec.Status = "repairing"
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存冲洗复检结果失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"burst": rec, "gb5749Pass": pass, "reason": reason})
}

func (h *H) t41BurstReopen(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBurstValve
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "爆管事件不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站事件")
		return
	}
	if rec.Status == "reported" {
		resp.Fail(c, http.StatusBadRequest, "尚未执行关阀，不可直接复水")
		return
	}
	if rec.Status == "reopened" {
		resp.Fail(c, http.StatusBadRequest, "该事件已复水通水")
		return
	}

	var in t41BurstTestIn
	_ = c.ShouldBindJSON(&in)
	now := bizNow()
	if in.FlushedConfirmed != nil {
		rec.FlushedConfirmed = *in.FlushedConfirmed
	}
	if in.ReopenTurbidityNtu != nil {
		if !t41Finite(*in.ReopenTurbidityNtu) || *in.ReopenTurbidityNtu < 0 {
			resp.Fail(c, http.StatusBadRequest, "末梢浊度须为非负有效数值")
			return
		}
		v := t41SupplyRound(*in.ReopenTurbidityNtu, 3)
		rec.ReopenTurbidityNtu = &v
		rec.TestedAt = &now
	}
	if in.ReopenChlorineMgL != nil {
		if !t41Finite(*in.ReopenChlorineMgL) || *in.ReopenChlorineMgL < 0 {
			resp.Fail(c, http.StatusBadRequest, "末梢余氯须为非负有效数值")
			return
		}
		v := t41SupplyRound(*in.ReopenChlorineMgL, 3)
		rec.ReopenChlorineMgL = &v
		rec.TestedAt = &now
	}
	if strings.TrimSpace(in.Tester) != "" {
		rec.Tester = t41Trunc(in.Tester, 64)
	} else if rec.Tester == "" && rec.TestedAt != nil {
		rec.Tester = t41SupplyActorName(b)
	}

	// GB 5749 硬门禁校验
	if pass, reason := t41ValidateBurstGate(&rec); !pass {
		resp.Fail(c, http.StatusBadRequest, reason)
		return
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		rec.Status = "reopened"
		rec.ReopenedAt = &now
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		if rec.NoticeID > 0 && tx.Migrator().HasTable(&PubServiceNotice{}) {
			_ = tx.Model(&PubServiceNotice{}).Where("id = ?", rec.NoticeID).
				Updates(map[string]any{"status": "restored", "actual_end_at": &now}).Error
		}
		if rec.WorkOrderID > 0 {
			_ = tx.Model(&model.WorkOrder{}).Where("id = ? AND status <> ?", rec.WorkOrderID, "done").
				Update("status", "done").Error
			if tx.Migrator().HasTable(&BizWoLog{}) {
				_ = tx.Create(&BizWoLog{
					WorkOrderID: rec.WorkOrderID,
					PlantID:     rec.PlantID,
					WoCode:      rec.WorkOrderCode,
					WoTitle:     fmt.Sprintf("爆管关阀抢修：%s", rec.Location),
					Action:      "approve",
					FromStatus:  "processing",
					ToStatus:    "done",
					ActorID:     b.User.ID,
					Actor:       t41SupplyActorName(b),
					Opinion:     fmt.Sprintf("已完成冲洗与GB5749复检（浊度 %.2f NTU，余氯 %.2f mg/L），复水通水闭环", *rec.ReopenTurbidityNtu, *rec.ReopenChlorineMgL),
				}).Error
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "复水通水更新失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 3. 大口径水表强检与在用监控

func t41RefreshBigMeterState(m *T41SupplyBigMeter, now time.Time) {
	if m.VerifyCycleYears <= 0 {
		m.VerifyCycleYears = 2
	}
	if m.LastVerifyAt != nil && m.NextVerifyAt == nil {
		nxt := m.LastVerifyAt.AddDate(m.VerifyCycleYears, 0, 0)
		m.NextVerifyAt = &nxt
	}
	if m.Status == "replaced" {
		m.IsDueSoon = false
		m.DaysToVerify = nil
		return
	}
	if m.NextVerifyAt != nil {
		days := int(math.Floor(m.NextVerifyAt.Sub(now).Hours() / 24))
		m.DaysToVerify = &days
		m.IsDueSoon = days <= t41MeterDueDays
		if m.Status != "calibrating" {
			if days < 0 {
				m.Status = "due_verify"
			} else if m.Status == "" {
				m.Status = "active"
			}
		}
	} else {
		m.IsDueSoon = true
		if m.Status == "" {
			m.Status = "due_verify"
		}
	}
}

func (h *H) t41BigMeterList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t41ScopedPlantFilter(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T41SupplyBigMeter{}, "total": 0, "summary": gin.H{"total": 0}})
		return
	}
	q := h.DB.Model(&T41SupplyBigMeter{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(meter_code LIKE ? OR user_name LIKE ?)", lk, lk)
	}
	if mt := strings.TrimSpace(c.Query("meterType")); mt != "" {
		q = q.Where("meter_type = ?", mt)
	}
	var all []T41SupplyBigMeter
	q.Order("id desc").Find(&all)

	now := bizNow()
	names := h.plantNames(b.sc.PlantIDs)
	statusFilter := strings.TrimSpace(c.Query("status"))
	dueOnly := c.Query("dueOnly") == "1" || c.Query("dueOnly") == "true"

	var filtered []T41SupplyBigMeter
	activeCnt, dueSoonCnt, overdueCnt, replacedCnt := 0, 0, 0, 0
	for i := range all {
		t41RefreshBigMeterState(&all[i], now)
		all[i].PlantName = names[all[i].PlantID]
		if all[i].Status == "replaced" {
			replacedCnt++
		} else {
			if all[i].IsDueSoon {
				dueSoonCnt++
			}
			if all[i].DaysToVerify != nil && *all[i].DaysToVerify < 0 {
				overdueCnt++
			}
			if all[i].Status == "active" {
				activeCnt++
			}
		}
		if statusFilter != "" && all[i].Status != statusFilter {
			continue
		}
		if dueOnly && !all[i].IsDueSoon {
			continue
		}
		filtered = append(filtered, all[i])
	}
	total := int64(len(filtered))
	p, s := bizPageArgs(c)
	start := (p - 1) * s
	end := start + s
	if start > len(filtered) {
		start = len(filtered)
	}
	if end > len(filtered) {
		end = len(filtered)
	}
	if filtered == nil {
		filtered = []T41SupplyBigMeter{}
	}
	resp.OK(c, gin.H{
		"list":  filtered[start:end],
		"total": total,
		"summary": gin.H{
			"total":        len(all),
			"activeCount":  activeCnt,
			"dueSoonCount": dueSoonCnt,
			"overdueCount": overdueCnt,
			"replacedCount": replacedCnt,
		},
	})
}

type t41BigMeterIn struct {
	PlantID          uint     `json:"plantId"`
	MeterCode        string   `json:"meterCode"`
	UserName         string   `json:"userName"`
	DnMm             int      `json:"dnMm"`
	MeterType        string   `json:"meterType"`
	LastVerifyAt     string   `json:"lastVerifyAt"`
	NextVerifyAt     string   `json:"nextVerifyAt"`
	VerifyCycleYears int      `json:"verifyCycleYears"`
	DeviationPct     *float64 `json:"deviationPct"`
	Status           string   `json:"status"`
	Remark           string   `json:"remark"`
}

func (h *H) t41BigMeterCreate(c *gin.Context) {
	b := bizGet(c)
	var in t41BigMeterIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站登记水表")
		return
	}
	in.MeterCode = t41Trunc(in.MeterCode, 64)
	in.UserName = t41Trunc(in.UserName, 128)
	in.MeterType = strings.TrimSpace(in.MeterType)
	if in.MeterCode == "" || in.UserName == "" || in.DnMm <= 0 {
		resp.Fail(c, http.StatusBadRequest, "水表编号、用水户名称及口径 DN 必填")
		return
	}
	if !t41MeterTypes[in.MeterType] {
		resp.Fail(c, http.StatusBadRequest, "水表类型仅支持：电磁、超声、远传机械")
		return
	}
	if in.VerifyCycleYears <= 0 {
		in.VerifyCycleYears = 2
	}
	if in.VerifyCycleYears > 10 {
		resp.Fail(c, http.StatusBadRequest, "强检周期须在 1~10 年之间")
		return
	}
	now := bizNow()
	var lastPtr, nextPtr *time.Time
	if strings.TrimSpace(in.LastVerifyAt) != "" {
		t, ok := t41ParseDate(in.LastVerifyAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "上次强检日期格式无效")
			return
		}
		lastPtr = &t
	} else {
		lastPtr = &now
	}
	if strings.TrimSpace(in.NextVerifyAt) != "" {
		t, ok := t41ParseDate(in.NextVerifyAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "下次强检日期格式无效")
			return
		}
		nextPtr = &t
	} else {
		nxt := lastPtr.AddDate(in.VerifyCycleYears, 0, 0)
		nextPtr = &nxt
	}
	var devPtr *float64
	if in.DeviationPct != nil {
		if !t41Finite(*in.DeviationPct) || math.Abs(*in.DeviationPct) > 50 {
			resp.Fail(c, http.StatusBadRequest, "示值偏差超出有效范围（-50%~+50%）")
			return
		}
		v := t41SupplyRound(*in.DeviationPct, 2)
		devPtr = &v
	}
	st := strings.TrimSpace(in.Status)
	if st == "" {
		st = "active"
	} else if !t41MeterStatuses[st] {
		resp.Fail(c, http.StatusBadRequest, "水表状态无效")
		return
	}
	rec := T41SupplyBigMeter{
		PlantID:          in.PlantID,
		MeterCode:        in.MeterCode,
		UserName:         in.UserName,
		DnMm:             in.DnMm,
		MeterType:        in.MeterType,
		LastVerifyAt:     lastPtr,
		NextVerifyAt:     nextPtr,
		VerifyCycleYears: in.VerifyCycleYears,
		DeviationPct:     devPtr,
		Status:           st,
		VerifiedBy:       t41SupplyActorName(b),
		Remark:           t41Trunc(in.Remark, 255),
	}
	t41RefreshBigMeterState(&rec, now)
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "保存大口径水表失败（请检查编号是否重复）")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41BigMeterUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBigMeter
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "大口径水表记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站水表")
		return
	}
	var in t41BigMeterIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.UserName) != "" {
		rec.UserName = t41Trunc(in.UserName, 128)
	}
	if in.DnMm > 0 {
		rec.DnMm = in.DnMm
	}
	if strings.TrimSpace(in.MeterType) != "" {
		if !t41MeterTypes[strings.TrimSpace(in.MeterType)] {
			resp.Fail(c, http.StatusBadRequest, "水表类型无效")
			return
		}
		rec.MeterType = strings.TrimSpace(in.MeterType)
	}
	if in.VerifyCycleYears > 0 && in.VerifyCycleYears <= 10 {
		rec.VerifyCycleYears = in.VerifyCycleYears
	}
	if strings.TrimSpace(in.LastVerifyAt) != "" {
		t, ok := t41ParseDate(in.LastVerifyAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "上次强检日期格式无效")
			return
		}
		rec.LastVerifyAt = &t
	}
	if strings.TrimSpace(in.NextVerifyAt) != "" {
		t, ok := t41ParseDate(in.NextVerifyAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "下次强检日期格式无效")
			return
		}
		rec.NextVerifyAt = &t
	}
	if in.DeviationPct != nil {
		if !t41Finite(*in.DeviationPct) || math.Abs(*in.DeviationPct) > 50 {
			resp.Fail(c, http.StatusBadRequest, "示值偏差超出有效范围")
			return
		}
		v := t41SupplyRound(*in.DeviationPct, 2)
		rec.DeviationPct = &v
	}
	if strings.TrimSpace(in.Status) != "" {
		if !t41MeterStatuses[strings.TrimSpace(in.Status)] {
			resp.Fail(c, http.StatusBadRequest, "水表状态无效")
			return
		}
		rec.Status = strings.TrimSpace(in.Status)
	}
	if in.Remark != "" {
		rec.Remark = t41Trunc(in.Remark, 255)
	}
	t41RefreshBigMeterState(&rec, bizNow())
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新水表信息失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41BigMeterVerify(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBigMeter
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "大口径水表记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站水表")
		return
	}
	if rec.Status == "replaced" {
		resp.Fail(c, http.StatusBadRequest, "该水表已更换停用，不可登记强检")
		return
	}
	var in struct {
		DeviationPct     *float64 `json:"deviationPct"`
		VerifyAt         string   `json:"verifyAt"`
		VerifyCycleYears int      `json:"verifyCycleYears"`
		VerifiedBy       string   `json:"verifiedBy"`
		Status           string   `json:"status"`
		Remark           string   `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || in.DeviationPct == nil {
		resp.Fail(c, http.StatusBadRequest, "检定示值偏差必填")
		return
	}
	if !t41Finite(*in.DeviationPct) || math.Abs(*in.DeviationPct) > 50 {
		resp.Fail(c, http.StatusBadRequest, "示值偏差须在 -50% ~ +50% 之间")
		return
	}
	verifyAt := bizNow()
	if strings.TrimSpace(in.VerifyAt) != "" {
		t, ok := t41ParseDate(in.VerifyAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "检定日期格式无效")
			return
		}
		verifyAt = t
	}
	if in.VerifyCycleYears > 0 && in.VerifyCycleYears <= 10 {
		rec.VerifyCycleYears = in.VerifyCycleYears
	} else if rec.VerifyCycleYears <= 0 {
		rec.VerifyCycleYears = 2
	}
	dev := t41SupplyRound(*in.DeviationPct, 2)
	rec.DeviationPct = &dev
	rec.LastVerifyAt = &verifyAt
	nxt := verifyAt.AddDate(rec.VerifyCycleYears, 0, 0)
	rec.NextVerifyAt = &nxt
	rec.VerifiedBy = t41Trunc(in.VerifiedBy, 64)
	if rec.VerifiedBy == "" {
		rec.VerifiedBy = t41SupplyActorName(b)
	}
	if strings.TrimSpace(in.Remark) != "" {
		rec.Remark = t41Trunc(in.Remark, 255)
	}
	if in.Status == "calibrating" {
		rec.Status = "calibrating"
	} else {
		rec.Status = "active"
	}
	t41RefreshBigMeterState(&rec, bizNow())
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记强检结果失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"meter": rec, "withinTolerance": math.Abs(dev) <= 2.0})
}

func (h *H) t41BigMeterReplace(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SupplyBigMeter
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "大口径水表记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站水表")
		return
	}
	if rec.Status == "replaced" {
		resp.Fail(c, http.StatusBadRequest, "该水表已完成更换")
		return
	}
	var in struct {
		Reason       string `json:"reason"`
		NewMeterCode string `json:"newMeterCode"`
		NewMeterType string `json:"newMeterType"`
	}
	_ = c.ShouldBindJSON(&in)
	now := bizNow()
	var created *T41SupplyBigMeter
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		rec.Status = "replaced"
		rec.IsDueSoon = false
		reason := t41Trunc(in.Reason, 180)
		if reason == "" {
			reason = "周期到期/偏差超限更换新表"
		}
		if code := strings.TrimSpace(in.NewMeterCode); code != "" {
			rec.Remark = t41Trunc(fmt.Sprintf("已更换为新表 %s：%s", code, reason), 255)
			mType := strings.TrimSpace(in.NewMeterType)
			if !t41MeterTypes[mType] {
				mType = rec.MeterType
			}
			nxt := now.AddDate(max(1, rec.VerifyCycleYears), 0, 0)
			zero := 0.0
			nm := T41SupplyBigMeter{
				PlantID:          rec.PlantID,
				MeterCode:        t41Trunc(code, 64),
				UserName:         rec.UserName,
				DnMm:             rec.DnMm,
				MeterType:        mType,
				LastVerifyAt:     &now,
				NextVerifyAt:     &nxt,
				VerifyCycleYears: max(1, rec.VerifyCycleYears),
				DeviationPct:     &zero,
				IsDueSoon:        false,
				Status:           "active",
				VerifiedBy:       t41SupplyActorName(b),
				Remark:           t41Trunc(fmt.Sprintf("替换旧表 %s", rec.MeterCode), 255),
			}
			if err := tx.Create(&nm).Error; err != nil {
				return err
			}
			created = &nm
		} else {
			rec.Remark = t41Trunc("已更换停用："+reason, 255)
		}
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "水表更换失败（请检查新表编号是否重复）")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	out := gin.H{"replaced": rec}
	if created != nil {
		created.PlantName = rec.PlantName
		out["newMeter"] = created
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 4. 二供水箱半年清洗消毒与 GB 5749 复检

func t41ValidateTankCleanGate(rec *T41SecTankClean) (bool, string) {
	if rec.TurbidityNtu == nil || !t41Finite(*rec.TurbidityNtu) || *rec.TurbidityNtu < 0 {
		return false, "清洗结案拦截：缺少有效水箱复检浊度实测值，禁止结案"
	}
	if *rec.TurbidityNtu > t41Gb5749TurbMax {
		return false, fmt.Sprintf("清洗结案拦截：水箱复检浊度 %.2f NTU 超过 GB 5749 限值（≤ %.1f NTU），禁止结案", *rec.TurbidityNtu, t41Gb5749TurbMax)
	}
	if rec.FreeChlorineMgL == nil || !t41Finite(*rec.FreeChlorineMgL) || *rec.FreeChlorineMgL < 0 {
		return false, "清洗结案拦截：缺少有效末梢/水箱游离余氯实测值，禁止结案"
	}
	if *rec.FreeChlorineMgL < t41Gb5749ClMin {
		return false, fmt.Sprintf("清洗结案拦截：水箱复检游离余氯 %.2f mg/L 低于 GB 5749 限值（≥ %.2f mg/L），禁止结案", *rec.FreeChlorineMgL, t41Gb5749ClMin)
	}
	if !rec.MicrobialPass {
		return false, "清洗结案拦截：微生物指标（菌落总数/总大肠菌群）未通过 GB 5749 复检，禁止结案"
	}
	if !rec.LabPass {
		return false, "清洗结案拦截：GB 5749 复检综合判定未通过，禁止结案"
	}
	return true, ""
}

func (h *H) t41TankCleanList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t41ScopedPlantFilter(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T41SecTankClean{}, "total": 0, "counts": gin.H{}})
		return
	}
	base := h.DB.Model(&T41SecTankClean{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(pump_room_name LIKE ? OR tank_code LIKE ? OR clean_company LIKE ?)", lk, lk, lk)
	}
	type kv struct {
		K string
		N int64
	}
	var kvs []kv
	base.Session(&gorm.Session{}).Select("status as k, count(*) as n").Group("status").Scan(&kvs)
	counts := map[string]int64{"scheduled": 0, "cleaning": 0, "pending_lab": 0, "closed": 0}
	for _, x := range kvs {
		counts[x.K] = x.N
	}
	var dueSoonCount int64
	dueLimit := bizNow().AddDate(0, 0, 15)
	base.Session(&gorm.Session{}).Where("status <> ? AND next_clean_at IS NOT NULL AND next_clean_at <= ?", "closed", dueLimit).Count(&dueSoonCount)

	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t41CleanStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T41SecTankClean
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": total, "counts": counts, "dueSoonCount": dueSoonCount})
}

type t41TankCleanIn struct {
	PlantID         uint    `json:"plantId"`
	PumpRoomName    string  `json:"pumpRoomName"`
	TankCode        string  `json:"tankCode"`
	VolumeM3        float64 `json:"volumeM3"`
	LastCleanAt     string  `json:"lastCleanAt"`
	NextCleanAt     string  `json:"nextCleanAt"`
	CleanCompany    string  `json:"cleanCompany"`
	DisinfectMethod string  `json:"disinfectMethod"`
	Cleaner         string  `json:"cleaner"`
	Note            string  `json:"note"`
}

func (h *H) t41TankCleanCreate(c *gin.Context) {
	b := bizGet(c)
	var in t41TankCleanIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站登记二供水箱清洗")
		return
	}
	in.PumpRoomName = t41Trunc(in.PumpRoomName, 128)
	in.TankCode = t41Trunc(in.TankCode, 64)
	if in.PumpRoomName == "" || in.TankCode == "" || !t41Finite(in.VolumeM3) || in.VolumeM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "泵房名称、水箱编号及有效容积（>0）必填")
		return
	}
	var lastPtr, nextPtr *time.Time
	if strings.TrimSpace(in.LastCleanAt) != "" {
		t, ok := t41ParseDate(in.LastCleanAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "上次清洗日期格式无效")
			return
		}
		lastPtr = &t
	}
	if strings.TrimSpace(in.NextCleanAt) != "" {
		t, ok := t41ParseDate(in.NextCleanAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "计划下次清洗日期格式无效")
			return
		}
		nextPtr = &t
	} else if lastPtr != nil {
		nxt := lastPtr.AddDate(0, 6, 0)
		nextPtr = &nxt
	} else {
		nxt := bizNow().AddDate(0, 6, 0)
		nextPtr = &nxt
	}
	method := t41Trunc(in.DisinfectMethod, 64)
	if method == "" {
		method = "高压冲洗+次氯酸钠浸泡消毒"
	}
	rec := T41SecTankClean{
		PlantID:         in.PlantID,
		PumpRoomName:    in.PumpRoomName,
		TankCode:        in.TankCode,
		VolumeM3:        t41SupplyRound(in.VolumeM3, 1),
		LastCleanAt:     lastPtr,
		NextCleanAt:     nextPtr,
		CleanCompany:    t41Trunc(in.CleanCompany, 128),
		DisinfectMethod: method,
		Status:          "scheduled",
		Cleaner:         t41Trunc(in.Cleaner, 64),
		Note:            t41Trunc(in.Note, 255),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建二供水箱清洗计划失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41TankCleanUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SecTankClean
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "清洗记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站清洗记录")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "已验收结案的记录不可修改")
		return
	}
	var in t41TankCleanIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.PumpRoomName) != "" {
		rec.PumpRoomName = t41Trunc(in.PumpRoomName, 128)
	}
	if strings.TrimSpace(in.TankCode) != "" {
		rec.TankCode = t41Trunc(in.TankCode, 64)
	}
	if t41Finite(in.VolumeM3) && in.VolumeM3 > 0 {
		rec.VolumeM3 = t41SupplyRound(in.VolumeM3, 1)
	}
	if strings.TrimSpace(in.CleanCompany) != "" {
		rec.CleanCompany = t41Trunc(in.CleanCompany, 128)
	}
	if strings.TrimSpace(in.DisinfectMethod) != "" {
		rec.DisinfectMethod = t41Trunc(in.DisinfectMethod, 64)
	}
	if strings.TrimSpace(in.Cleaner) != "" {
		rec.Cleaner = t41Trunc(in.Cleaner, 64)
	}
	if in.Note != "" {
		rec.Note = t41Trunc(in.Note, 255)
	}
	if strings.TrimSpace(in.NextCleanAt) != "" {
		t, ok := t41ParseDate(in.NextCleanAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "计划日期格式无效")
			return
		}
		rec.NextCleanAt = &t
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新清洗计划失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41TankCleanStart(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SecTankClean
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "清洗记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站清洗记录")
		return
	}
	if rec.Status != "scheduled" {
		resp.Fail(c, http.StatusBadRequest, "仅「计划中」状态可开始清洗")
		return
	}
	var in struct {
		CleanCompany    string `json:"cleanCompany"`
		DisinfectMethod string `json:"disinfectMethod"`
		Cleaner         string `json:"cleaner"`
	}
	_ = c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.CleanCompany) != "" {
		rec.CleanCompany = t41Trunc(in.CleanCompany, 128)
	}
	if strings.TrimSpace(in.DisinfectMethod) != "" {
		rec.DisinfectMethod = t41Trunc(in.DisinfectMethod, 64)
	}
	if strings.TrimSpace(in.Cleaner) != "" {
		rec.Cleaner = t41Trunc(in.Cleaner, 64)
	} else if rec.Cleaner == "" {
		rec.Cleaner = t41SupplyActorName(b)
	}
	rec.Status = "cleaning"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "开始清洗更新失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t41TankCleanFinishClean(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SecTankClean
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "清洗记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站清洗记录")
		return
	}
	if rec.Status != "cleaning" && rec.Status != "scheduled" {
		resp.Fail(c, http.StatusBadRequest, "当前状态不可转为待水质复检")
		return
	}
	now := bizNow()
	rec.Status = "pending_lab"
	rec.LastCleanAt = &now
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新清洗状态失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

type t41TankLabIn struct {
	TurbidityNtu    *float64 `json:"turbidityNtu"`
	FreeChlorineMgL *float64 `json:"freeChlorineMgL"`
	MicrobialPass   *bool    `json:"microbialPass"`
	LabReportNo     string   `json:"labReportNo"`
	Note            string   `json:"note"`
}

func t41ApplyTankLab(rec *T41SecTankClean, in t41TankLabIn, now time.Time) error {
	if in.TurbidityNtu != nil {
		if !t41Finite(*in.TurbidityNtu) || *in.TurbidityNtu < 0 {
			return errors.New("水箱复检浊度须为非负有效数值")
		}
		v := t41SupplyRound(*in.TurbidityNtu, 3)
		rec.TurbidityNtu = &v
		rec.LabTestedAt = &now
	}
	if in.FreeChlorineMgL != nil {
		if !t41Finite(*in.FreeChlorineMgL) || *in.FreeChlorineMgL < 0 {
			return errors.New("水箱复检游离余氯须为非负有效数值")
		}
		v := t41SupplyRound(*in.FreeChlorineMgL, 3)
		rec.FreeChlorineMgL = &v
		rec.LabTestedAt = &now
	}
	if in.MicrobialPass != nil {
		rec.MicrobialPass = *in.MicrobialPass
		rec.LabTestedAt = &now
	}
	if strings.TrimSpace(in.LabReportNo) != "" {
		rec.LabReportNo = t41Trunc(in.LabReportNo, 64)
	}
	if strings.TrimSpace(in.Note) != "" {
		rec.Note = t41Trunc(in.Note, 255)
	}
	rec.LabPass = rec.TurbidityNtu != nil && *rec.TurbidityNtu >= 0 && *rec.TurbidityNtu <= t41Gb5749TurbMax &&
		rec.FreeChlorineMgL != nil && *rec.FreeChlorineMgL >= t41Gb5749ClMin &&
		rec.MicrobialPass
	return nil
}

func (h *H) t41TankCleanLab(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SecTankClean
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "清洗记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站清洗记录")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "已结案记录不可修改复检结果")
		return
	}
	var in t41TankLabIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	now := bizNow()
	if err := t41ApplyTankLab(&rec, in, now); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if rec.Status == "scheduled" || rec.Status == "cleaning" {
		rec.Status = "pending_lab"
		if rec.LastCleanAt == nil {
			rec.LastCleanAt = &now
		}
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存 GB 5749 复检记录失败")
		return
	}
	_, reason := t41ValidateTankCleanGate(&rec)
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"tankClean": rec, "labPass": rec.LabPass, "reason": reason})
}

func (h *H) t41TankCleanClose(c *gin.Context) {
	b := bizGet(c)
	id, ok := t41ParamID(c)
	if !ok {
		return
	}
	var rec T41SecTankClean
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "清洗记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站清洗记录")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该清洗记录已验收结案")
		return
	}
	var in t41TankLabIn
	_ = c.ShouldBindJSON(&in)
	now := bizNow()
	if err := t41ApplyTankLab(&rec, in, now); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	// 二供水箱清洗闭环 GB 5749 硬门禁
	if pass, reason := t41ValidateTankCleanGate(&rec); !pass {
		resp.Fail(c, http.StatusBadRequest, reason)
		return
	}
	rec.Status = "closed"
	rec.ClosedAt = &now
	if rec.LastCleanAt == nil {
		rec.LastCleanAt = &now
	}
	nxt := rec.LastCleanAt.AddDate(0, 6, 0)
	rec.NextCleanAt = &nxt
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "二供水箱清洗结案失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 幂等演示校准函数

// PolishT41SupplyOpsDemoData 空库守卫 + 100% 幂等写入 T41 供水重型后台演示校准数据
func PolishT41SupplyOpsDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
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
		&T41DmaBalance{},
		&T41SupplyBurstValve{},
		&T41SupplyBigMeter{},
		&T41SecTankClean{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	p1 := plants[0].ID
	p2 := plants[len(plants)-1].ID

	now := bizNow()
	period := now.Format("2006-01")
	prevPeriod := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc).AddDate(0, -1, 0).Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. DMA IWA + CJJ 92 水平衡台账
		balances := []T41DmaBalance{
			{
				PlantID: p1, DmaCode: "T41-DMA-01", DmaName: "中心城区示范DMA分区", PeriodMonth: period,
				InputM3: 100000, AuthBilledM3: 87500, AuthUnbilledM3: 2000, ApparentLossM3: 2200,
				CorrMeterPct: 1.0, CorrPipePct: 0.6, CorrPressurePct: 0.4, CorrFrostPct: 0.0,
				MnfGrossM3h: 96.0, MnfLegalNightM3h: 78.0, LeakTaskTriggered: false,
				Creator: "系统校准", Note: "CJJ92 一级且符合建办城〔2022〕2号<=9%目标",
			},
			{
				PlantID: p1, DmaCode: "T41-DMA-02", DmaName: "老旧管网东片DMA分区", PeriodMonth: period,
				InputM3: 80000, AuthBilledM3: 66400, AuthUnbilledM3: 1200, ApparentLossM3: 2600,
				CorrMeterPct: 1.2, CorrPipePct: 0.8, CorrPressurePct: 0.5, CorrFrostPct: 0.0,
				MnfGrossM3h: 142.5, MnfLegalNightM3h: 88.0, LeakTaskTriggered: true,
				Creator: "系统校准", Note: "夜间MNF偏高，已触发检漏排查任务",
			},
			{
				PlantID: p2, DmaCode: "T41-DMA-03", DmaName: "高新产业园DMA分区", PeriodMonth: prevPeriod,
				InputM3: 120000, AuthBilledM3: 104400, AuthUnbilledM3: 2400, ApparentLossM3: 2400,
				CorrMeterPct: 0.9, CorrPipePct: 0.5, CorrPressurePct: 0.4, CorrFrostPct: 0.0,
				MnfGrossM3h: 112.0, MnfLegalNightM3h: 96.0, LeakTaskTriggered: false,
				Creator: "系统校准", Note: "上月归档水平衡核算",
			},
		}
		for i := range balances {
			if err := t41ApplyCjj92(&balances[i]); err != nil {
				return err
			}
			var cnt int64
			if err := tx.Model(&T41DmaBalance{}).
				Where("plant_id = ? AND dma_code = ? AND period_month = ?", balances[i].PlantID, balances[i].DmaCode, balances[i].PeriodMonth).
				Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&balances[i]).Error; err != nil {
					return err
				}
			}
		}

		// 2. 爆管关阀闭环事件（含在办关阀抢修单 + 待复检 + 已复水）
		testedAt := now.Add(-2 * time.Hour)
		reopenedAt := now.Add(-90 * time.Minute)
		bursts := []T41SupplyBurstValve{
			{
				EventCode: "T41-BG-001", PlantID: p1, Location: "人民路与干将路交叉口DN400配水干管",
				PipeDnMm: 400, ValveList: "V-RM-101, V-RM-102, V-GJ-08", AffectedHouseholds: 1680,
				OutageHours: 5.5, Status: "valves_closed", WorkOrderCode: "T41-WO-BG001",
				NoticeCode: "T41-TZ-BG001", FlushedConfirmed: false, Creator: "系统校准",
			},
			{
				EventCode: "T41-BG-002", PlantID: p1, Location: "星海街DN200支管接驳口",
				PipeDnMm: 200, ValveList: "V-XH-21, V-XH-22", AffectedHouseholds: 420,
				OutageHours: 3.0, Status: "reported", FlushedConfirmed: false, Creator: "系统校准",
			},
			{
				EventCode: "T41-BG-003", PlantID: p2, Location: "湖西大道DN300供水管",
				PipeDnMm: 300, ValveList: "V-HX-11, V-HX-12", AffectedHouseholds: 860,
				OutageHours: 4.0, Status: "reopened", FlushedConfirmed: true,
				ReopenTurbidityNtu: t41FloatPtr(0.32), ReopenChlorineMgL: t41FloatPtr(0.28),
				Tester: "周化验", TestedAt: &testedAt, ReopenedAt: &reopenedAt, Creator: "系统校准",
			},
		}
		sort.SliceStable(bursts, func(i, j int) bool { return bursts[i].EventCode < bursts[j].EventCode })
		for i := range bursts {
			var cnt int64
			if err := tx.Model(&T41SupplyBurstValve{}).Where("event_code = ?", bursts[i].EventCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&bursts[i]).Error; err != nil {
					return err
				}
			}
		}

		// 3. 大口径水表周期强检台账
		lvActive := now.AddDate(-1, -2, 0)
		nvActive := lvActive.AddDate(2, 0, 0)
		lvDueSoon := now.AddDate(-2, 0, 14)
		nvDueSoon := lvDueSoon.AddDate(2, 0, 0)
		lvOverdue := now.AddDate(-2, -1, -5)
		nvOverdue := lvOverdue.AddDate(2, 0, 0)
		meters := []T41SupplyBigMeter{
			{
				PlantID: p1, MeterCode: "T41-BM-001", UserName: "苏州市中心医院", DnMm: 200, MeterType: "电磁",
				LastVerifyAt: &lvActive, NextVerifyAt: &nvActive, VerifyCycleYears: 2,
				DeviationPct: t41FloatPtr(-0.45), Status: "active", VerifiedBy: "市计量院", Remark: "运行稳定",
			},
			{
				PlantID: p1, MeterCode: "T41-BM-002", UserName: "工业园半导体厂", DnMm: 300, MeterType: "超声",
				LastVerifyAt: &lvDueSoon, NextVerifyAt: &nvDueSoon, VerifyCycleYears: 2,
				DeviationPct: t41FloatPtr(0.82), Status: "active", VerifiedBy: "市计量院", Remark: "即将到期强检",
			},
			{
				PlantID: p2, MeterCode: "T41-BM-003", UserName: "东港物流枢纽", DnMm: 150, MeterType: "远传机械",
				LastVerifyAt: &lvOverdue, NextVerifyAt: &nvOverdue, VerifyCycleYears: 2,
				DeviationPct: t41FloatPtr(2.65), Status: "due_verify", VerifiedBy: "区检定站", Remark: "已超检定周期且正偏差偏高",
			},
		}
		for i := range meters {
			t41RefreshBigMeterState(&meters[i], now)
			var cnt int64
			if err := tx.Model(&T41SupplyBigMeter{}).Where("meter_code = ?", meters[i].MeterCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&meters[i]).Error; err != nil {
					return err
				}
			}
		}

		// 4. 二供水箱半年清洗消毒与 GB 5749 复检
		lcDone := now.AddDate(0, -1, 0)
		ncDone := lcDone.AddDate(0, 6, 0)
		ltDone := lcDone.Add(4 * time.Hour)
		lcPending := now.Add(-6 * time.Hour)
		ncPending := now.AddDate(0, 6, 0)
		ncSched := now.AddDate(0, 0, 7)
		lcSched := ncSched.AddDate(0, -6, 0)

		cleans := []T41SecTankClean{
			{
				PlantID: p1, PumpRoomName: "东方雅苑二供泵房", TankCode: "T41-TK-001", VolumeM3: 120,
				LastCleanAt: &lcDone, NextCleanAt: &ncDone, CleanCompany: "苏水洁净维保公司",
				DisinfectMethod: "高压冲洗+二氧化氯消毒", TurbidityNtu: t41FloatPtr(0.24),
				FreeChlorineMgL: t41FloatPtr(0.32), MicrobialPass: true, LabPass: true,
				Status: "closed", Cleaner: "王师傅", LabReportNo: "LAB-2026-0812",
				LabTestedAt: &ltDone, ClosedAt: &ltDone, Note: "半年清洗复检合格已闭环",
			},
			{
				PlantID: p1, PumpRoomName: "湖畔花园高区泵房", TankCode: "T41-TK-002", VolumeM3: 80,
				LastCleanAt: &lcPending, NextCleanAt: &ncPending, CleanCompany: "苏水洁净维保公司",
				DisinfectMethod: "高压冲洗+次氯酸钠浸泡", MicrobialPass: false, LabPass: false,
				Status: "pending_lab", Cleaner: "李师傅", Note: "已完成清洗消毒，等待第三方采样复检",
			},
			{
				PlantID: p2, PumpRoomName: "科技城人才公寓泵房", TankCode: "T41-TK-003", VolumeM3: 150,
				LastCleanAt: &lcSched, NextCleanAt: &ncSched, CleanCompany: "城投水务服务队",
				DisinfectMethod: "高压冲洗+次氯酸钠浸泡", MicrobialPass: false, LabPass: false,
				Status: "scheduled", Note: "7日后半年清洗周期到期",
			},
		}
		for i := range cleans {
			var cnt int64
			if err := tx.Model(&T41SecTankClean{}).Where("tank_code = ?", cleans[i].TankCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&cleans[i]).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
