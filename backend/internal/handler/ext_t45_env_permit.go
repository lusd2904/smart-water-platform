package handler

// ============================================================================
// T45-01：排污许可全生命周期合规、在线异常凭证标记与执行报告自动生成闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t45-env/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，遵循 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限控制；
//   - 文件内所有非导出常量/类型/函数/变量均以 t45Env 为前缀；
//   - 导出 PolishT45EnvPermitDemoData(db *gorm.DB) error 供幂等演示初始化与空库守卫校验。
// ============================================================================

import (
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT45EnvPermit(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T45EnvPermit 排污许可证与总量限值台账
type T45EnvPermit struct {
	model.Base
	PermitNo        string  `gorm:"size:64;uniqueIndex" json:"permitNo"`
	PlantID         uint    `gorm:"index" json:"plantId"`
	IssuerOrg       string  `gorm:"size:128" json:"issuerOrg"`
	StandardName    string  `gorm:"size:128" json:"standardName"`
	ValidFrom       string  `gorm:"size:10" json:"validFrom"`
	ValidTo         string  `gorm:"size:10" json:"validTo"`
	AnnualCodLimitT float64 `json:"annualCodLimitT"`
	AnnualNh3LimitT float64 `json:"annualNh3LimitT"`
	AnnualTnLimitT  float64 `json:"annualTnLimitT"`
	AnnualTpLimitT  float64 `json:"annualTpLimitT"`
	CodDailyLimit   float64 `json:"codDailyLimit"`
	CodInstantLimit float64 `json:"codInstantLimit"`
	Nh3DailyLimit   float64 `json:"nh3DailyLimit"`
	Nh3InstantLimit float64 `json:"nh3InstantLimit"`
	TnDailyLimit    float64 `json:"tnDailyLimit"`
	TpDailyLimit    float64 `json:"tpDailyLimit"`
	SelfMonitorPlan string  `gorm:"size:512" json:"selfMonitorPlan"`
	Status          string  `gorm:"size:16;index" json:"status"` // active|expiring|expired
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	StatusName      string  `gorm:"-" json:"statusName,omitempty"`
}

func (T45EnvPermit) TableName() string { return "t45_env_permits" }

// T45EnvOnlineMark CEMS/在线监测异常法定标记与凭证审签台账
type T45EnvOnlineMark struct {
	model.Base
	MarkCode        string     `gorm:"size:48;uniqueIndex" json:"markCode"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	PointName       string     `gorm:"size:128" json:"pointName"`
	MetricCode      string     `gorm:"size:32" json:"metricCode"`
	MarkType        string     `gorm:"size:24;index" json:"markType"` // maintenance|fault|calibration|shutdown
	StartAt         time.Time  `json:"startAt"`
	EndAt           time.Time  `json:"endAt"`
	DurationHours   float64    `json:"durationHours"`
	VoucherNo       string     `gorm:"size:64" json:"voucherNo"`
	Reason          string     `gorm:"size:512" json:"reason"`
	DelayHours      float64    `json:"delayHours"`
	NeedsDualReview bool       `json:"needsDualReview"`
	Status          string     `gorm:"size:16;index" json:"status"` // pending|approved|rejected
	SubmittedBy     string     `gorm:"size:64" json:"submittedBy"`
	ReviewedBy      string     `gorm:"size:64" json:"reviewedBy"`
	ReviewedAt      *time.Time `json:"reviewedAt"`
	ReviewNote      string     `gorm:"size:255" json:"reviewNote"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
	StatusName      string     `gorm:"-" json:"statusName,omitempty"`
	MarkTypeName    string     `gorm:"-" json:"markTypeName,omitempty"`
}

func (T45EnvOnlineMark) TableName() string { return "t45_env_online_marks" }

// T45EnvExecReport 排污许可月/季/年执行报告
type T45EnvExecReport struct {
	model.Base
	ReportCode        string     `gorm:"size:48;uniqueIndex" json:"reportCode"`
	PlantID           uint       `gorm:"index" json:"plantId"`
	PermitID          uint       `gorm:"index" json:"permitId"`
	PeriodType        string     `gorm:"size:16;index" json:"periodType"`  // monthly|quarterly|annual
	PeriodLabel       string     `gorm:"size:16;index" json:"periodLabel"` // 2026-12 | 2026-Q4 | 2026
	InflowWanM3       float64    `json:"inflowWanM3"`
	ActualCodT        float64    `json:"actualCodT"`
	ActualNh3T        float64    `json:"actualNh3T"`
	ActualTnT         float64    `json:"actualTnT"`
	ActualTpT         float64    `json:"actualTpT"`
	QuotaUsePct       float64    `json:"quotaUsePct"`
	MarkCount         int        `json:"markCount"`
	MarkHours         float64    `json:"markHours"`
	ComplianceSummary string     `gorm:"size:1000" json:"complianceSummary"`
	Status            string     `gorm:"size:16;index" json:"status"` // draft|submitted|archived|rejected
	Submitter         string     `gorm:"size:64" json:"submitter"`
	Reviewer          string     `gorm:"size:64" json:"reviewer"`
	ArchivedAt        *time.Time `json:"archivedAt"`
	PlantName         string     `gorm:"-" json:"plantName,omitempty"`
	PermitNo          string     `gorm:"-" json:"permitNo,omitempty"`
	StatusName        string     `gorm:"-" json:"statusName,omitempty"`
	PeriodTypeName    string     `gorm:"-" json:"periodTypeName,omitempty"`
}

func (T45EnvExecReport) TableName() string { return "t45_env_exec_reports" }

// T45EnvInspection 环保督察检查与整改销号台账
type T45EnvInspection struct {
	model.Base
	InspectCode   string     `gorm:"size:48;uniqueIndex" json:"inspectCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	SourceOrg     string     `gorm:"size:128" json:"sourceOrg"`
	Severity      string     `gorm:"size:16;index" json:"severity"` // major|normal
	IssueDesc     string     `gorm:"size:512" json:"issueDesc"`
	Deadline      string     `gorm:"size:10" json:"deadline"`
	RectifyPlan   string     `gorm:"size:512" json:"rectifyPlan"`
	EvidenceNote  string     `gorm:"size:512" json:"evidenceNote"`
	WorkOrderID   uint       `json:"workOrderId"`
	WorkOrderCode string     `gorm:"size:32" json:"workOrderCode"`
	Status        string     `gorm:"size:16;index" json:"status"` // open|rectifying|verified|closed
	ClosedBy      string     `gorm:"size:64" json:"closedBy"`
	ClosedAt      *time.Time `json:"closedAt"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
	StatusName    string     `gorm:"-" json:"statusName,omitempty"`
	SeverityName  string     `gorm:"-" json:"severityName,omitempty"`
}

func (T45EnvInspection) TableName() string { return "t45_env_inspections" }

// ---------------------------------------------------------------- 常量与辅助函数（全部 t45Env 前缀）

var (
	t45EnvSeq uint32

	t45EnvPermitStatusName = map[string]string{
		"active":   "有效运行",
		"expiring": "临期预警",
		"expired":  "已过期",
	}

	t45EnvMarkTypeName = map[string]string{
		"maintenance": "停运检修",
		"fault":       "故障排查",
		"calibration": "校准比对",
		"shutdown":    "工况停机",
	}

	t45EnvMarkStatusName = map[string]string{
		"pending":  "待审核",
		"approved": "已核准",
		"rejected": "已驳回",
	}

	t45EnvReportStatusName = map[string]string{
		"draft":     "草稿",
		"submitted": "待归档审核",
		"archived":  "已归档锁账",
		"rejected":  "已退回",
	}

	t45EnvPeriodTypeName = map[string]string{
		"monthly":   "月度报告",
		"quarterly": "季度报告",
		"annual":    "年度报告",
	}

	t45EnvInspectStatusName = map[string]string{
		"open":       "待派单整改",
		"rectifying": "整改中",
		"verified":   "已复核待销号",
		"closed":     "已销号闭环",
	}

	t45EnvSeverityName = map[string]string{
		"major":  "重大问题",
		"normal": "一般问题",
	}
)

type t45EnvQuotaBar struct {
	Label       string  `json:"label"`
	PlantID     uint    `json:"plantId"`
	PlantName   string  `json:"plantName"`
	PeriodLabel string  `json:"periodLabel"`
	PeriodType  string  `json:"periodType"`
	CodPct      float64 `json:"codPct"`
	Nh3Pct      float64 `json:"nh3Pct"`
	TnPct       float64 `json:"tnPct"`
	TpPct       float64 `json:"tpPct"`
	QuotaUsePct float64 `json:"quotaUsePct"`
}

func t45EnvRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t45EnvRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t45EnvClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t45EnvNextCode(prefix string) string {
	n := atomic.AddUint32(&t45EnvSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t45EnvWoCode() string {
	n := atomic.AddUint32(&t45EnvSeq, 1) % 10000
	return fmt.Sprintf("ENVWO-%s-%04d", bizNow().Format("060102150405"), n)
}

func t45EnvID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t45EnvActor(c *gin.Context) string {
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

func t45EnvParseDate(raw string) (time.Time, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, "", false
	}
	t, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, t.Format("2006-01-02"), true
}

func t45EnvParseDateTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(bizLoc), true
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.In(bizLoc), true
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func t45EnvPermitStatusByDate(validTo string, now time.Time) string {
	end, _, ok := t45EnvParseDate(validTo)
	if !ok {
		return "active"
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	if end.Before(today) {
		return "expired"
	}
	if !end.After(today.AddDate(0, 0, 90)) {
		return "expiring"
	}
	return "active"
}

func t45EnvParsePeriod(periodType, periodLabel string) (start, end time.Time, months []string, dayFrom, dayTo string, factor float64, ok bool) {
	pt := strings.TrimSpace(periodType)
	pl := strings.TrimSpace(periodLabel)
	switch pt {
	case "monthly":
		t, err := time.ParseInLocation("2006-01", pl, bizLoc)
		if err != nil {
			return
		}
		start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, bizLoc)
		end = start.AddDate(0, 1, 0)
		months = []string{start.Format("2006-01")}
		dayFrom = start.Format("2006-01-02")
		dayTo = end.AddDate(0, 0, -1).Format("2006-01-02")
		factor = 1.0 / 12.0
		ok = true
	case "quarterly":
		if len(pl) != 7 || pl[4] != '-' || (pl[5] != 'Q' && pl[5] != 'q') {
			return
		}
		y, e1 := strconv.Atoi(pl[:4])
		q, e2 := strconv.Atoi(pl[6:])
		if e1 != nil || e2 != nil || y < 2000 || y > 2100 || q < 1 || q > 4 {
			return
		}
		sm := time.Month((q-1)*3 + 1)
		start = time.Date(y, sm, 1, 0, 0, 0, 0, bizLoc)
		end = start.AddDate(0, 3, 0)
		for i := 0; i < 3; i++ {
			months = append(months, start.AddDate(0, i, 0).Format("2006-01"))
		}
		dayFrom = start.Format("2006-01-02")
		dayTo = end.AddDate(0, 0, -1).Format("2006-01-02")
		factor = 0.25
		ok = true
	case "annual":
		if len(pl) != 4 {
			return
		}
		y, err := strconv.Atoi(pl)
		if err != nil || y < 2000 || y > 2100 {
			return
		}
		start = time.Date(y, time.January, 1, 0, 0, 0, 0, bizLoc)
		end = start.AddDate(1, 0, 0)
		for i := 0; i < 12; i++ {
			months = append(months, start.AddDate(0, i, 0).Format("2006-01"))
		}
		dayFrom = start.Format("2006-01-02")
		dayTo = end.AddDate(0, 0, -1).Format("2006-01-02")
		factor = 1.0
		ok = true
	}
	return
}

func t45EnvPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t45EnvPermitNoMap(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&T45EnvPermit{}) {
		return out
	}
	var ps []T45EnvPermit
	db.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		out[p.ID] = p.PermitNo
	}
	return out
}

func t45EnvFillPermit(p *T45EnvPermit, pnames map[uint]string) {
	if p == nil {
		return
	}
	p.PlantName = pnames[p.PlantID]
	if n, ok := t45EnvPermitStatusName[p.Status]; ok {
		p.StatusName = n
	} else {
		p.StatusName = p.Status
	}
}

func t45EnvFillMark(m *T45EnvOnlineMark, pnames map[uint]string) {
	if m == nil {
		return
	}
	m.PlantName = pnames[m.PlantID]
	if n, ok := t45EnvMarkStatusName[m.Status]; ok {
		m.StatusName = n
	} else {
		m.StatusName = m.Status
	}
	if n, ok := t45EnvMarkTypeName[m.MarkType]; ok {
		m.MarkTypeName = n
	} else {
		m.MarkTypeName = m.MarkType
	}
}

func t45EnvFillReport(r *T45EnvExecReport, pnames map[uint]string, permitNos map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	r.PermitNo = permitNos[r.PermitID]
	if n, ok := t45EnvReportStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
	if n, ok := t45EnvPeriodTypeName[r.PeriodType]; ok {
		r.PeriodTypeName = n
	} else {
		r.PeriodTypeName = r.PeriodType
	}
}

func t45EnvFillInspection(x *T45EnvInspection, pnames map[uint]string) {
	if x == nil {
		return
	}
	x.PlantName = pnames[x.PlantID]
	if n, ok := t45EnvInspectStatusName[x.Status]; ok {
		x.StatusName = n
	} else {
		x.StatusName = x.Status
	}
	if n, ok := t45EnvSeverityName[x.Severity]; ok {
		x.SeverityName = n
	} else {
		x.SeverityName = x.Severity
	}
}

func t45EnvScopePlantFilter(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站环保合规数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t45EnvQuotaPct(actual, annualLimit, factor float64) float64 {
	if annualLimit <= 0 || factor <= 0 {
		return 0
	}
	return t45EnvRound2(actual / (annualLimit * factor) * 100)
}

func t45EnvPeriodFactor(pt string) float64 {
	switch pt {
	case "monthly":
		return 1.0 / 12.0
	case "quarterly":
		return 0.25
	default:
		return 1.0
	}
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT45EnvPermit(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T45EnvPermit{},
			&T45EnvOnlineMark{},
			&T45EnvExecReport{},
			&T45EnvInspection{},
		); err != nil {
			fmt.Println("t45env automigrate:", err)
		}
		_ = PolishT45EnvPermitDemoData(h.DB)
	}

	g := a.Group("/biz/t45-env", h.bizAudit(), h.bizLoad(), bizMenuGuard("report"))

	bizR(g, "GET", "/overview", "查询排污许可合规总览", h.t45EnvOverview)

	bizR(g, "GET", "/permits", "查询排污许可证台账", h.t45EnvPermitList)
	bizR(g, "POST", "/permits", "新增排污许可证台账", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvPermitCreate)
	bizR(g, "PUT", "/permits/:id", "更新排污许可证台账", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvPermitUpdate)

	bizR(g, "GET", "/online-marks", "查询在线监测异常标记台账", h.t45EnvMarkList)
	bizR(g, "POST", "/online-marks", "新增在线监测异常标记", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvMarkCreate)
	bizR(g, "POST", "/online-marks/:id/review", "审核在线监测异常标记", bizNeedAny("report.daily.approve", "report.env.approve"), h.t45EnvMarkReview)

	bizR(g, "GET", "/exec-reports", "查询排污许可执行报告列表", h.t45EnvReportList)
	bizR(g, "POST", "/exec-reports/generate", "聚合生成排污许可执行报告", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvReportGenerate)
	bizR(g, "POST", "/exec-reports/:id/submit", "提交排污许可执行报告", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvReportSubmit)
	bizR(g, "POST", "/exec-reports/:id/archive", "审核归档排污许可执行报告", bizNeedAny("report.daily.approve", "report.env.approve"), h.t45EnvReportArchive)

	bizR(g, "GET", "/inspections", "查询环保督察整改台账", h.t45EnvInspectList)
	bizR(g, "POST", "/inspections", "登记环保督察检查问题", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvInspectCreate)
	bizR(g, "POST", "/inspections/:id/dispatch", "环保督察问题一键派工单", bizNeedAny("report.daily.edit", "report.env.approve"), h.t45EnvInspectDispatch)
	bizR(g, "POST", "/inspections/:id/close", "环保督察问题佐证销号", bizNeedAny("report.daily.approve", "report.env.approve"), h.t45EnvInspectClose)
}

// ---------------------------------------------------------------- 总览

func (h *H) t45EnvOverview(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{
			"permitCount":           0,
			"activePermitCount":     0,
			"expiringCount":         0,
			"expiredCount":          0,
			"pendingMarkCount":      0,
			"dualReviewMarkCount":   0,
			"openInspectCount":      0,
			"majorOpenInspectCount": 0,
			"draftReportCount":      0,
			"submittedReportCount":  0,
			"archivedReportCount":   0,
			"quotaSeries":           []t45EnvQuotaBar{},
			"markTypeSeries":        []gin.H{},
			"inspectStatusSeries":   []gin.H{},
		})
		return
	}

	pq := h.DB.Model(&T45EnvPermit{}).Where("plant_id IN ?", sc.PlantIDs)
	mq := h.DB.Model(&T45EnvOnlineMark{}).Where("plant_id IN ?", sc.PlantIDs)
	rq := h.DB.Model(&T45EnvExecReport{}).Where("plant_id IN ?", sc.PlantIDs)
	iq := h.DB.Model(&T45EnvInspection{}).Where("plant_id IN ?", sc.PlantIDs)

	var ok bool
	if pq, ok = t45EnvScopePlantFilter(c, sc, pq); !ok {
		return
	}
	mq, _ = t45EnvScopePlantFilter(c, sc, mq)
	rq, _ = t45EnvScopePlantFilter(c, sc, rq)
	iq, _ = t45EnvScopePlantFilter(c, sc, iq)

	var permits []T45EnvPermit
	pq.Order("id ASC").Find(&permits)
	permitByID := map[uint]T45EnvPermit{}
	activeCnt, expiringCnt, expiredCnt := 0, 0, 0
	for _, p := range permits {
		permitByID[p.ID] = p
		switch p.Status {
		case "active":
			activeCnt++
		case "expiring":
			expiringCnt++
		case "expired":
			expiredCnt++
		}
	}

	var marks []T45EnvOnlineMark
	mq.Find(&marks)
	pendingMarkCnt, dualReviewCnt := 0, 0
	markTypeCount := map[string]int{}
	markTypeHours := map[string]float64{}
	for _, m := range marks {
		if m.Status == "pending" {
			pendingMarkCnt++
		}
		if m.NeedsDualReview && m.Status == "pending" {
			dualReviewCnt++
		}
		if m.Status != "rejected" {
			markTypeCount[m.MarkType]++
			markTypeHours[m.MarkType] += m.DurationHours
		}
	}

	var reports []T45EnvExecReport
	rq.Order("period_label DESC, id DESC").Find(&reports)
	draftCnt, submittedCnt, archivedCnt := 0, 0, 0
	for _, r := range reports {
		switch r.Status {
		case "draft":
			draftCnt++
		case "submitted":
			submittedCnt++
		case "archived":
			archivedCnt++
		}
	}

	var inspects []T45EnvInspection
	iq.Find(&inspects)
	openInspectCnt, majorOpenCnt := 0, 0
	inspectStatusCnt := map[string]int{}
	for _, ins := range inspects {
		inspectStatusCnt[ins.Status]++
		if ins.Status != "closed" {
			openInspectCnt++
			if ins.Severity == "major" {
				majorOpenCnt++
			}
		}
	}

	pnames := t45EnvPlantMap(h.DB, sc.PlantIDs)
	// 取每座厂最新一条报告构建配额占比图
	latestByPlant := map[uint]T45EnvExecReport{}
	for _, r := range reports {
		if _, exists := latestByPlant[r.PlantID]; !exists {
			latestByPlant[r.PlantID] = r
		}
	}
	plantKeys := make([]uint, 0, len(latestByPlant))
	for pid := range latestByPlant {
		plantKeys = append(plantKeys, pid)
	}
	sort.Slice(plantKeys, func(i, j int) bool { return plantKeys[i] < plantKeys[j] })
	quotaSeries := make([]t45EnvQuotaBar, 0, len(plantKeys))
	for _, pid := range plantKeys {
		r := latestByPlant[pid]
		p := permitByID[r.PermitID]
		fac := t45EnvPeriodFactor(r.PeriodType)
		pname := pnames[pid]
		if pname == "" {
			pname = fmt.Sprintf("厂站#%d", pid)
		}
		quotaSeries = append(quotaSeries, t45EnvQuotaBar{
			Label:       fmt.Sprintf("%s\n(%s)", pname, r.PeriodLabel),
			PlantID:     pid,
			PlantName:   pname,
			PeriodLabel: r.PeriodLabel,
			PeriodType:  r.PeriodType,
			CodPct:      t45EnvQuotaPct(r.ActualCodT, p.AnnualCodLimitT, fac),
			Nh3Pct:      t45EnvQuotaPct(r.ActualNh3T, p.AnnualNh3LimitT, fac),
			TnPct:       t45EnvQuotaPct(r.ActualTnT, p.AnnualTnLimitT, fac),
			TpPct:       t45EnvQuotaPct(r.ActualTpT, p.AnnualTpLimitT, fac),
			QuotaUsePct: r.QuotaUsePct,
		})
	}

	markTypeSeries := make([]gin.H, 0, 4)
	for _, mt := range []string{"maintenance", "fault", "calibration", "shutdown"} {
		markTypeSeries = append(markTypeSeries, gin.H{
			"type":  mt,
			"name":  t45EnvMarkTypeName[mt],
			"count": markTypeCount[mt],
			"hours": t45EnvRound2(markTypeHours[mt]),
		})
	}

	inspectStatusSeries := make([]gin.H, 0, 4)
	for _, st := range []string{"open", "rectifying", "verified", "closed"} {
		inspectStatusSeries = append(inspectStatusSeries, gin.H{
			"status": st,
			"name":   t45EnvInspectStatusName[st],
			"count":  inspectStatusCnt[st],
		})
	}

	resp.OK(c, gin.H{
		"permitCount":           len(permits),
		"activePermitCount":     activeCnt,
		"expiringCount":         expiringCnt,
		"expiredCount":          expiredCnt,
		"pendingMarkCount":      pendingMarkCnt,
		"dualReviewMarkCount":   dualReviewCnt,
		"openInspectCount":      openInspectCnt,
		"majorOpenInspectCount": majorOpenCnt,
		"draftReportCount":      draftCnt,
		"submittedReportCount":  submittedCnt,
		"archivedReportCount":   archivedCnt,
		"quotaSeries":           quotaSeries,
		"markTypeSeries":        markTypeSeries,
		"inspectStatusSeries":   inspectStatusSeries,
	})
}

// ---------------------------------------------------------------- 1. 排污许可证台账

type t45EnvPermitInput struct {
	PermitNo        string  `json:"permitNo"`
	PlantID         uint    `json:"plantId"`
	IssuerOrg       string  `json:"issuerOrg"`
	StandardName    string  `json:"standardName"`
	ValidFrom       string  `json:"validFrom"`
	ValidTo         string  `json:"validTo"`
	AnnualCodLimitT float64 `json:"annualCodLimitT"`
	AnnualNh3LimitT float64 `json:"annualNh3LimitT"`
	AnnualTnLimitT  float64 `json:"annualTnLimitT"`
	AnnualTpLimitT  float64 `json:"annualTpLimitT"`
	CodDailyLimit   float64 `json:"codDailyLimit"`
	CodInstantLimit float64 `json:"codInstantLimit"`
	Nh3DailyLimit   float64 `json:"nh3DailyLimit"`
	Nh3InstantLimit float64 `json:"nh3InstantLimit"`
	TnDailyLimit    float64 `json:"tnDailyLimit"`
	TpDailyLimit    float64 `json:"tpDailyLimit"`
	SelfMonitorPlan string  `json:"selfMonitorPlan"`
	Status          string  `json:"status"`
}

func (h *H) t45EnvPermitList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45EnvPermit{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45EnvPermit{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t45EnvScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(permit_no LIKE ? OR issuer_org LIKE ? OR standard_name LIKE ?)", lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T45EnvPermit
	q.Order("status ASC, valid_to ASC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t45EnvPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t45EnvFillPermit(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func t45EnvValidatePermitInput(in *t45EnvPermitInput) (string, bool) {
	in.PermitNo = t45EnvClip(in.PermitNo, 64)
	in.IssuerOrg = t45EnvClip(in.IssuerOrg, 128)
	in.StandardName = t45EnvClip(in.StandardName, 128)
	in.SelfMonitorPlan = t45EnvClip(in.SelfMonitorPlan, 512)
	if in.PermitNo == "" {
		return "排污许可证编号不能为空", false
	}
	if in.StandardName == "" {
		return "执行排放标准不能为空", false
	}
	sd, sStr, ok1 := t45EnvParseDate(in.ValidFrom)
	ed, eStr, ok2 := t45EnvParseDate(in.ValidTo)
	if !ok1 || !ok2 {
		return "有效期起止日期格式须为 YYYY-MM-DD", false
	}
	if ed.Before(sd) {
		return "有效期止不能早于有效期起", false
	}
	in.ValidFrom = sStr
	in.ValidTo = eStr

	nums := []float64{
		in.AnnualCodLimitT, in.AnnualNh3LimitT, in.AnnualTnLimitT, in.AnnualTpLimitT,
		in.CodDailyLimit, in.CodInstantLimit, in.Nh3DailyLimit, in.Nh3InstantLimit,
		in.TnDailyLimit, in.TpDailyLimit,
	}
	for _, v := range nums {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return "总量限值与浓度限值必须为非负数值", false
		}
	}
	st := strings.TrimSpace(in.Status)
	if st == "" {
		in.Status = t45EnvPermitStatusByDate(in.ValidTo, bizNow())
	} else if _, ok := t45EnvPermitStatusName[st]; !ok {
		return "许可证状态非法，须为 active/expiring/expired", false
	} else {
		in.Status = st
	}
	return "", true
}

func (h *H) t45EnvPermitCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t45EnvPermitInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站新增排污许可证")
		return
	}
	if msg, ok := t45EnvValidatePermitInput(&in); !ok {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	var dup int64
	h.DB.Model(&T45EnvPermit{}).Where("permit_no = ?", in.PermitNo).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "排污许可证编号已存在："+in.PermitNo)
		return
	}
	rec := T45EnvPermit{
		PermitNo:        in.PermitNo,
		PlantID:         in.PlantID,
		IssuerOrg:       in.IssuerOrg,
		StandardName:    in.StandardName,
		ValidFrom:       in.ValidFrom,
		ValidTo:         in.ValidTo,
		AnnualCodLimitT: t45EnvRound2(in.AnnualCodLimitT),
		AnnualNh3LimitT: t45EnvRound2(in.AnnualNh3LimitT),
		AnnualTnLimitT:  t45EnvRound2(in.AnnualTnLimitT),
		AnnualTpLimitT:  t45EnvRound2(in.AnnualTpLimitT),
		CodDailyLimit:   t45EnvRound2(in.CodDailyLimit),
		CodInstantLimit: t45EnvRound2(in.CodInstantLimit),
		Nh3DailyLimit:   t45EnvRound2(in.Nh3DailyLimit),
		Nh3InstantLimit: t45EnvRound2(in.Nh3InstantLimit),
		TnDailyLimit:    t45EnvRound2(in.TnDailyLimit),
		TpDailyLimit:    t45EnvRound2(in.TpDailyLimit),
		SelfMonitorPlan: in.SelfMonitorPlan,
		Status:          in.Status,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建排污许可证失败："+err.Error())
		return
	}
	t45EnvFillPermit(&rec, t45EnvPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t45EnvPermitUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var existing T45EnvPermit
	if h.DB.Limit(1).Find(&existing, id); existing.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "排污许可证不存在")
		return
	}
	if !bizHasPlant(sc, existing.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权修改该厂站排污许可证")
		return
	}
	var in t45EnvPermitInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = existing.PlantID
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权将排污许可证变更至目标厂站")
		return
	}
	if in.PermitNo == "" {
		in.PermitNo = existing.PermitNo
	}
	if msg, ok := t45EnvValidatePermitInput(&in); !ok {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	var dup int64
	h.DB.Model(&T45EnvPermit{}).Where("permit_no = ? AND id <> ?", in.PermitNo, existing.ID).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "排污许可证编号已被其他记录占用："+in.PermitNo)
		return
	}
	existing.PermitNo = in.PermitNo
	existing.PlantID = in.PlantID
	existing.IssuerOrg = in.IssuerOrg
	existing.StandardName = in.StandardName
	existing.ValidFrom = in.ValidFrom
	existing.ValidTo = in.ValidTo
	existing.AnnualCodLimitT = t45EnvRound2(in.AnnualCodLimitT)
	existing.AnnualNh3LimitT = t45EnvRound2(in.AnnualNh3LimitT)
	existing.AnnualTnLimitT = t45EnvRound2(in.AnnualTnLimitT)
	existing.AnnualTpLimitT = t45EnvRound2(in.AnnualTpLimitT)
	existing.CodDailyLimit = t45EnvRound2(in.CodDailyLimit)
	existing.CodInstantLimit = t45EnvRound2(in.CodInstantLimit)
	existing.Nh3DailyLimit = t45EnvRound2(in.Nh3DailyLimit)
	existing.Nh3InstantLimit = t45EnvRound2(in.Nh3InstantLimit)
	existing.TnDailyLimit = t45EnvRound2(in.TnDailyLimit)
	existing.TpDailyLimit = t45EnvRound2(in.TpDailyLimit)
	existing.SelfMonitorPlan = in.SelfMonitorPlan
	existing.Status = in.Status
	if err := h.DB.Save(&existing).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新排污许可证失败："+err.Error())
		return
	}
	t45EnvFillPermit(&existing, t45EnvPlantMap(h.DB, []uint{existing.PlantID}))
	resp.OK(c, existing)
}

// ---------------------------------------------------------------- 2. 在线监测异常法定标记与凭证审签

func (h *H) t45EnvMarkList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45EnvOnlineMark{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T45EnvOnlineMark{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t45EnvScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if mt := strings.TrimSpace(c.Query("markType")); mt != "" {
		q = q.Where("mark_type = ?", mt)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(mark_code LIKE ? OR point_name LIKE ? OR voucher_no LIKE ? OR reason LIKE ?)", lk, lk, lk, lk)
	}
	monthFilter := strings.TrimSpace(c.Query("month"))
	var allRows []T45EnvOnlineMark
	q.Order("start_at DESC, id DESC").Find(&allRows)
	filtered := make([]T45EnvOnlineMark, 0, len(allRows))
	var pendingCnt, approvedCnt, rejectedCnt, dualCnt int
	var totalHours float64
	for _, r := range allRows {
		if monthFilter != "" && r.StartAt.In(bizLoc).Format("2006-01") != monthFilter {
			continue
		}
		filtered = append(filtered, r)
		switch r.Status {
		case "pending":
			pendingCnt++
		case "approved":
			approvedCnt++
		case "rejected":
			rejectedCnt++
		}
		if r.NeedsDualReview {
			dualCnt++
		}
		if r.Status != "rejected" {
			totalHours += r.DurationHours
		}
	}
	total := int64(len(filtered))
	page, size := bizPageArgs(c)
	startIdx := (page - 1) * size
	var pageRows []T45EnvOnlineMark
	if startIdx < len(filtered) {
		endIdx := startIdx + size
		if endIdx > len(filtered) {
			endIdx = len(filtered)
		}
		pageRows = append(pageRows, filtered[startIdx:endIdx]...)
	}
	pnames := t45EnvPlantMap(h.DB, sc.PlantIDs)
	for i := range pageRows {
		t45EnvFillMark(&pageRows[i], pnames)
	}
	resp.OK(c, gin.H{
		"list":  pageRows,
		"total": total,
		"summary": gin.H{
			"total":           total,
			"pendingCount":    pendingCnt,
			"approvedCount":   approvedCnt,
			"rejectedCount":   rejectedCnt,
			"dualReviewCount": dualCnt,
			"totalHours":      t45EnvRound2(totalHours),
		},
	})
}

func (h *H) t45EnvMarkCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID    uint   `json:"plantId"`
		PointName  string `json:"pointName"`
		MetricCode string `json:"metricCode"`
		MarkType   string `json:"markType"`
		StartAt    string `json:"startAt"`
		EndAt      string `json:"endAt"`
		VoucherNo  string `json:"voucherNo"`
		Reason     string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站填报在线监测异常标记")
		return
	}
	in.PointName = t45EnvClip(in.PointName, 128)
	in.MetricCode = t45EnvClip(in.MetricCode, 32)
	in.MarkType = strings.TrimSpace(in.MarkType)
	in.VoucherNo = t45EnvClip(in.VoucherNo, 64)
	in.Reason = t45EnvClip(in.Reason, 512)

	// 硬门禁 1：必须填写非空 VoucherNo 与 Reason，且 EndAt > StartAt
	if in.VoucherNo == "" {
		resp.Fail(c, http.StatusBadRequest, "法定标记硬门禁：必须填写佐证凭证号（voucherNo）")
		return
	}
	if in.Reason == "" {
		resp.Fail(c, http.StatusBadRequest, "法定标记硬门禁：必须填写异常标记原因说明（reason）")
		return
	}
	if in.PointName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写监测点位名称")
		return
	}
	if in.MetricCode == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写监测因子编码")
		return
	}
	if _, ok := t45EnvMarkTypeName[in.MarkType]; !ok {
		resp.Fail(c, http.StatusBadRequest, "标记类型非法，须为 maintenance/fault/calibration/shutdown")
		return
	}
	startAt, ok1 := t45EnvParseDateTime(in.StartAt)
	endAt, ok2 := t45EnvParseDateTime(in.EndAt)
	if !ok1 || !ok2 {
		resp.Fail(c, http.StatusBadRequest, "异常起止时间格式不正确")
		return
	}
	if !endAt.After(startAt) {
		resp.Fail(c, http.StatusBadRequest, "法定标记硬门禁：结束时间必须晚于开始时间")
		return
	}

	now := bizNow()
	durationH := t45EnvRound2(endAt.Sub(startAt).Hours())
	delayH := 0.0
	if now.After(endAt) {
		delayH = t45EnvRound2(now.Sub(endAt).Hours())
	}

	// 计算该厂当月累计标记时长（不含已驳回单）
	monthStart := time.Date(startAt.Year(), startAt.Month(), 1, 0, 0, 0, 0, bizLoc)
	monthEnd := monthStart.AddDate(0, 1, 0)
	var sameMonth []T45EnvOnlineMark
	h.DB.Where("plant_id = ? AND status <> ? AND start_at >= ? AND start_at < ?", in.PlantID, "rejected", monthStart, monthEnd).Find(&sameMonth)
	monthlyHours := durationH
	for _, sm := range sameMonth {
		monthlyHours += sm.DurationHours
	}
	needsDual := delayH > 24.0 || monthlyHours > 72.0

	rec := T45EnvOnlineMark{
		MarkCode:        t45EnvNextCode("MRK"),
		PlantID:         in.PlantID,
		PointName:       in.PointName,
		MetricCode:      in.MetricCode,
		MarkType:        in.MarkType,
		StartAt:         startAt,
		EndAt:           endAt,
		DurationHours:   durationH,
		VoucherNo:       in.VoucherNo,
		Reason:          in.Reason,
		DelayHours:      delayH,
		NeedsDualReview: needsDual,
		Status:          "pending",
		SubmittedBy:     t45EnvActor(c),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交异常标记失败："+err.Error())
		return
	}
	t45EnvFillMark(&rec, t45EnvPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t45EnvMarkReview(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var mark T45EnvOnlineMark
	if h.DB.Limit(1).Find(&mark, id); mark.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "在线监测异常标记单不存在")
		return
	}
	if !bizHasPlant(sc, mark.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审核该厂站在线监测异常标记")
		return
	}
	var in struct {
		Pass       *bool  `json:"pass"`
		ReviewNote string `json:"reviewNote"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Pass == nil {
		resp.Fail(c, http.StatusBadRequest, "请明确审核结论（pass: true/false）")
		return
	}
	// 硬门禁 2：非 pending 单禁止重复审核；严禁同人自申自批
	if mark.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "该异常标记单已审结（状态："+mark.Status+"），不可重复审核")
		return
	}
	actor := t45EnvActor(c)
	if strings.EqualFold(strings.TrimSpace(mark.SubmittedBy), strings.TrimSpace(actor)) {
		resp.Fail(c, http.StatusBadRequest, "审核硬门禁：严禁同人自申自批，须由其他审核人复核")
		return
	}
	note := strings.TrimSpace(in.ReviewNote)
	if note == "" {
		note = strings.TrimSpace(in.Note)
	}
	if !*in.Pass && note == "" {
		resp.Fail(c, http.StatusBadRequest, "驳回异常标记时必须填写驳回意见")
		return
	}
	now := bizNow()
	if *in.Pass {
		mark.Status = "approved"
	} else {
		mark.Status = "rejected"
	}
	mark.ReviewedBy = actor
	mark.ReviewedAt = &now
	mark.ReviewNote = t45EnvClip(note, 255)
	if err := h.DB.Save(&mark).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "审核异常标记失败："+err.Error())
		return
	}
	t45EnvFillMark(&mark, t45EnvPlantMap(h.DB, []uint{mark.PlantID}))
	resp.OK(c, mark)
}

// ---------------------------------------------------------------- 3. 排污许可执行报告（自动聚合/提交/归档）

func (h *H) t45EnvReportList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45EnvExecReport{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45EnvExecReport{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t45EnvScopePlantFilter(c, sc, q); !ok {
		return
	}
	if pt := strings.TrimSpace(c.Query("periodType")); pt != "" {
		q = q.Where("period_type = ?", pt)
	}
	if pl := strings.TrimSpace(c.Query("periodLabel")); pl != "" {
		q = q.Where("period_label = ?", pl)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(report_code LIKE ? OR period_label LIKE ? OR compliance_summary LIKE ?)", lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T45EnvExecReport
	q.Order("period_label DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t45EnvPlantMap(h.DB, sc.PlantIDs)
	pids := make([]uint, 0, len(rows))
	for _, r := range rows {
		if r.PermitID > 0 {
			pids = append(pids, r.PermitID)
		}
	}
	pnos := t45EnvPermitNoMap(h.DB, pids)
	for i := range rows {
		t45EnvFillReport(&rows[i], pnames, pnos)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) t45EnvAggregatePeriod(plantID uint, permit T45EnvPermit, periodType, periodLabel string, pStart, pEnd time.Time, months []string, dayFrom, dayTo string, factor float64) (inflowWanM3, codT, nh3T, tnT, tpT, quotaUsePct float64, markCount int, markHours float64, summary string) {
	// 1. 聚合处理水量（万 m³）：优先 T29b4MonthlyReport，缺口月份回退 BizDailyReport
	coveredMonths := map[string]bool{}
	inflowSourceParts := []string{}
	var m3FromMonthly float64
	if h.DB.Migrator().HasTable(&T29b4MonthlyReport{}) && len(months) > 0 {
		var mrs []T29b4MonthlyReport
		h.DB.Where("plant_id = ? AND month IN ?", plantID, months).Find(&mrs)
		for _, mr := range mrs {
			if mr.InflowTotal != nil && *mr.InflowTotal > 0 {
				m3FromMonthly += *mr.InflowTotal
				coveredMonths[mr.Month] = true
			}
		}
		if m3FromMonthly > 0 {
			inflowSourceParts = append(inflowSourceParts, fmt.Sprintf("月报%d个月", len(coveredMonths)))
		}
	}

	var m3FromDaily float64
	dailyCnt := 0
	if h.DB.Migrator().HasTable(&BizDailyReport{}) {
		var drs []BizDailyReport
		h.DB.Where("plant_id = ? AND day >= ? AND day <= ?", plantID, dayFrom, dayTo).Find(&drs)
		for _, dr := range drs {
			if len(dr.Day) >= 7 && coveredMonths[dr.Day[:7]] {
				continue
			}
			if dr.Inflow > 0 {
				m3FromDaily += dr.Inflow
				dailyCnt++
			}
		}
		if dailyCnt > 0 {
			inflowSourceParts = append(inflowSourceParts, fmt.Sprintf("日报%d天", dailyCnt))
		}
	}

	totalM3 := m3FromMonthly + m3FromDaily
	inflowWanM3 = t45EnvRound4(totalM3 / 10000.0)

	// 2. 聚合出水浓度（mg/L）：优先 BizLabRecord，缺失指标回退 T41LimsSample + T41LimsWorksheet
	concSum := map[string]float64{}
	concCnt := map[string]int{}
	concSources := []string{}
	normalizeMetric := func(code string) string {
		lc := strings.ToLower(strings.TrimSpace(code))
		switch lc {
		case "cod_out", "cod", "eff_cod":
			return "cod_out"
		case "nh3_out", "nh3", "nh3-n", "eff_nh3":
			return "nh3_out"
		case "tn_out", "tn", "eff_tn":
			return "tn_out"
		case "tp_out", "tp", "eff_tp":
			return "tp_out"
		default:
			return ""
		}
	}
	if h.DB.Migrator().HasTable(&BizLabRecord{}) {
		var labs []BizLabRecord
		h.DB.Where("plant_id = ? AND day >= ? AND day <= ? AND code IN ?", plantID, dayFrom, dayTo, []string{"cod_out", "nh3_out", "tn_out", "tp_out"}).Find(&labs)
		for _, lb := range labs {
			if lb.Value >= 0 {
				concSum[lb.Code] += lb.Value
				concCnt[lb.Code]++
			}
		}
		if len(labs) > 0 {
			concSources = append(concSources, fmt.Sprintf("化验记录%d条", len(labs)))
		}
	}
	if h.DB.Migrator().HasTable(&T41LimsSample{}) && h.DB.Migrator().HasTable(&T41LimsWorksheet{}) {
		var samples []T41LimsSample
		h.DB.Where("plant_id = ?", plantID).Find(&samples)
		sampleIDs := make([]uint, 0, len(samples))
		for _, s := range samples {
			ts := s.CreatedAt
			if s.SampledAt != nil {
				ts = *s.SampledAt
			}
			if !ts.Before(pStart) && ts.Before(pEnd) {
				sampleIDs = append(sampleIDs, s.ID)
			}
		}
		if len(sampleIDs) > 0 {
			hasLabMetric := map[string]bool{}
			for k, cnt := range concCnt {
				if cnt > 0 {
					hasLabMetric[k] = true
				}
			}
			var ws []T41LimsWorksheet
			h.DB.Where("plant_id = ? AND sample_id IN ? AND status <> ?", plantID, sampleIDs, "rejected").Find(&ws)
			limsUsed := 0
			for _, w := range ws {
				k := normalizeMetric(w.ItemCode)
				if k == "" || hasLabMetric[k] {
					continue
				}
				if w.CalcResult > 0 {
					concSum[k] += w.CalcResult
					concCnt[k]++
					limsUsed++
				}
			}
			if limsUsed > 0 {
				concSources = append(concSources, fmt.Sprintf("LIMS单%d项", limsUsed))
			}
		}
	}

	avgConc := func(k string) (float64, bool) {
		if concCnt[k] == 0 {
			return 0, false
		}
		return concSum[k] / float64(concCnt[k]), true
	}

	// 排放量(吨) = 浓度(mg/L) × 水量(m³) / 1,000,000
	codAvg, hasCod := avgConc("cod_out")
	nh3Avg, hasNh3 := avgConc("nh3_out")
	tnAvg, hasTn := avgConc("tn_out")
	tpAvg, hasTp := avgConc("tp_out")

	if totalM3 > 0 {
		if hasCod {
			codT = t45EnvRound4(codAvg * totalM3 / 1e6)
		}
		if hasNh3 {
			nh3T = t45EnvRound4(nh3Avg * totalM3 / 1e6)
		}
		if hasTn {
			tnT = t45EnvRound4(tnAvg * totalM3 / 1e6)
		}
		if hasTp {
			tpT = t45EnvRound4(tpAvg * totalM3 / 1e6)
		}
	}

	// 3. 按周期折算许可证配额占用百分比（取四项污染物最高占比作为约束风险值）
	codPct := t45EnvQuotaPct(codT, permit.AnnualCodLimitT, factor)
	nh3Pct := t45EnvQuotaPct(nh3T, permit.AnnualNh3LimitT, factor)
	tnPct := t45EnvQuotaPct(tnT, permit.AnnualTnLimitT, factor)
	tpPct := t45EnvQuotaPct(tpT, permit.AnnualTpLimitT, factor)
	quotaUsePct = math.Max(math.Max(codPct, nh3Pct), math.Max(tnPct, tpPct))

	// 4. 聚合在线监测异常标记（不含已驳回）
	if h.DB.Migrator().HasTable(&T45EnvOnlineMark{}) {
		var marks []T45EnvOnlineMark
		h.DB.Where("plant_id = ? AND status <> ? AND start_at >= ? AND start_at < ?", plantID, "rejected", pStart, pEnd).Find(&marks)
		markCount = len(marks)
		for _, m := range marks {
			markHours += m.DurationHours
		}
		markHours = t45EnvRound2(markHours)
	}

	// 5. 生成合规说明摘要（缺测如实标注）
	parts := []string{
		fmt.Sprintf("统计周期 %s（%s），执行标准：%s", periodLabel, t45EnvPeriodTypeName[periodType], permit.StandardName),
	}
	if len(inflowSourceParts) > 0 {
		parts = append(parts, fmt.Sprintf("水量 %.4f 万m³（来源：%s）", inflowWanM3, strings.Join(inflowSourceParts, "+")))
	} else {
		parts = append(parts, "水量缺测（未检索到月报/日报水量数据）")
	}
	if len(concSources) > 0 {
		parts = append(parts, fmt.Sprintf("出水浓度来源：%s；核算排放总量 COD %.4ft(%.1f%%)、NH3-N %.4ft(%.1f%%)、TN %.4ft(%.1f%%)、TP %.4ft(%.1f%%)",
			strings.Join(concSources, "+"), codT, codPct, nh3T, nh3Pct, tnT, tnPct, tpT, tpPct))
	} else {
		parts = append(parts, "出水化验浓度缺测，污染物排放量暂未折算")
	}
	parts = append(parts, fmt.Sprintf("法定异常标记 %d 次共 %.2f h", markCount, markHours))
	summary = t45EnvClip(strings.Join(parts, "；"), 1000)
	return
}

func (h *H) t45EnvReportGenerate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID           uint   `json:"plantId"`
		PermitID          uint   `json:"permitId"`
		PeriodType        string `json:"periodType"`
		PeriodLabel       string `json:"periodLabel"`
		ComplianceSummary string `json:"complianceSummary"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站生成排污许可执行报告")
		return
	}
	pStart, pEnd, months, dayFrom, dayTo, factor, ok := t45EnvParsePeriod(in.PeriodType, in.PeriodLabel)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "报告周期参数非法（monthly:YYYY-MM, quarterly:YYYY-QN, annual:YYYY）")
		return
	}

	var permit T45EnvPermit
	if in.PermitID > 0 {
		if h.DB.Limit(1).Find(&permit, in.PermitID); permit.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "指定的排污许可证不存在")
			return
		}
		if !bizHasPlant(sc, permit.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权引用该厂站排污许可证")
			return
		}
		if permit.PlantID != in.PlantID {
			resp.Fail(c, http.StatusBadRequest, "所选排污许可证与厂站不匹配")
			return
		}
	} else {
		h.DB.Where("plant_id = ?", in.PlantID).Order("CASE status WHEN 'active' THEN 1 WHEN 'expiring' THEN 2 ELSE 3 END, valid_to DESC, id DESC").Limit(1).Find(&permit)
		if permit.ID == 0 {
			resp.Fail(c, http.StatusBadRequest, "该厂站尚未维护排污许可证台账，请先新增许可证")
			return
		}
	}

	var existing T45EnvExecReport
	h.DB.Where("plant_id = ? AND period_type = ? AND period_label = ?", in.PlantID, in.PeriodType, in.PeriodLabel).Limit(1).Find(&existing)
	if existing.ID > 0 && existing.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("执行报告 %s（%s）已归档锁账，禁止修改或重新生成", existing.ReportCode, existing.PeriodLabel))
		return
	}

	inflowWan, codT, nh3T, tnT, tpT, quotaPct, markCnt, markHrs, autoSummary := h.t45EnvAggregatePeriod(
		in.PlantID, permit, in.PeriodType, in.PeriodLabel, pStart, pEnd, months, dayFrom, dayTo, factor,
	)
	finalSummary := strings.TrimSpace(in.ComplianceSummary)
	if finalSummary == "" {
		finalSummary = autoSummary
	} else {
		finalSummary = t45EnvClip(finalSummary, 1000)
	}

	if existing.ID > 0 {
		existing.PermitID = permit.ID
		existing.InflowWanM3 = inflowWan
		existing.ActualCodT = codT
		existing.ActualNh3T = nh3T
		existing.ActualTnT = tnT
		existing.ActualTpT = tpT
		existing.QuotaUsePct = quotaPct
		existing.MarkCount = markCnt
		existing.MarkHours = markHrs
		existing.ComplianceSummary = finalSummary
		existing.Status = "draft"
		existing.Submitter = ""
		existing.Reviewer = ""
		existing.ArchivedAt = nil
		if err := h.DB.Save(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新执行报告失败："+err.Error())
			return
		}
	} else {
		existing = T45EnvExecReport{
			ReportCode:        t45EnvNextCode("RPT"),
			PlantID:           in.PlantID,
			PermitID:          permit.ID,
			PeriodType:        in.PeriodType,
			PeriodLabel:       in.PeriodLabel,
			InflowWanM3:       inflowWan,
			ActualCodT:        codT,
			ActualNh3T:        nh3T,
			ActualTnT:         tnT,
			ActualTpT:         tpT,
			QuotaUsePct:       quotaPct,
			MarkCount:         markCnt,
			MarkHours:         markHrs,
			ComplianceSummary: finalSummary,
			Status:            "draft",
		}
		if err := h.DB.Create(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "创建执行报告失败："+err.Error())
			return
		}
	}
	t45EnvFillReport(&existing, t45EnvPlantMap(h.DB, []uint{existing.PlantID}), map[uint]string{permit.ID: permit.PermitNo})
	resp.OK(c, existing)
}

func (h *H) t45EnvReportSubmit(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var rep T45EnvExecReport
	if h.DB.Limit(1).Find(&rep, id); rep.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "排污许可执行报告不存在")
		return
	}
	if !bizHasPlant(sc, rep.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权提交该厂站排污许可执行报告")
		return
	}
	if rep.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "归档硬门禁：该执行报告已归档锁账，禁止再次提交或修改")
		return
	}
	if rep.Status == "submitted" {
		resp.Fail(c, http.StatusBadRequest, "该执行报告已处于待归档审核状态，请勿重复提交")
		return
	}
	rep.Status = "submitted"
	rep.Submitter = t45EnvActor(c)
	if err := h.DB.Save(&rep).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交执行报告失败："+err.Error())
		return
	}
	t45EnvFillReport(&rep, t45EnvPlantMap(h.DB, []uint{rep.PlantID}), t45EnvPermitNoMap(h.DB, []uint{rep.PermitID}))
	resp.OK(c, rep)
}

func (h *H) t45EnvReportArchive(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var rep T45EnvExecReport
	if h.DB.Limit(1).Find(&rep, id); rep.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "排污许可执行报告不存在")
		return
	}
	if !bizHasPlant(sc, rep.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权归档该厂站排污许可执行报告")
		return
	}
	if rep.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "归档硬门禁：该执行报告已归档锁账，禁止重复归档")
		return
	}
	if rep.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "归档硬门禁：仅已提交待审核的执行报告可执行归档")
		return
	}
	actor := t45EnvActor(c)
	if strings.EqualFold(strings.TrimSpace(rep.Submitter), strings.TrimSpace(actor)) {
		resp.Fail(c, http.StatusBadRequest, "归档硬门禁：严禁同人自提自归，须由其他审核人复核归档")
		return
	}

	// 检查阻塞项：① pending 在线异常标记；② 未闭环 major 环保督察问题
	var blockers []string
	var pendingMarks []T45EnvOnlineMark
	h.DB.Where("plant_id = ? AND status = ?", rep.PlantID, "pending").Order("id ASC").Find(&pendingMarks)
	if len(pendingMarks) > 0 {
		codes := make([]string, 0, len(pendingMarks))
		for _, m := range pendingMarks {
			codes = append(codes, m.MarkCode)
		}
		blockers = append(blockers, fmt.Sprintf("存在 %d 条待审在线异常标记未审结（%s）", len(pendingMarks), strings.Join(codes, "、")))
	}
	var majorInspects []T45EnvInspection
	h.DB.Where("plant_id = ? AND severity = ? AND status <> ?", rep.PlantID, "major", "closed").Order("id ASC").Find(&majorInspects)
	if len(majorInspects) > 0 {
		codes := make([]string, 0, len(majorInspects))
		for _, ins := range majorInspects {
			codes = append(codes, ins.InspectCode)
		}
		blockers = append(blockers, fmt.Sprintf("存在 %d 项重大环保督察问题未销号（%s）", len(majorInspects), strings.Join(codes, "、")))
	}
	if len(blockers) > 0 {
		resp.Fail(c, http.StatusBadRequest, "归档硬门禁拦截："+strings.Join(blockers, "；"))
		return
	}

	now := bizNow()
	rep.Status = "archived"
	rep.Reviewer = actor
	rep.ArchivedAt = &now
	if err := h.DB.Save(&rep).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "归档执行报告失败："+err.Error())
		return
	}
	t45EnvFillReport(&rep, t45EnvPlantMap(h.DB, []uint{rep.PlantID}), t45EnvPermitNoMap(h.DB, []uint{rep.PermitID}))
	resp.OK(c, rep)
}

// ---------------------------------------------------------------- 4. 环保督察检查与整改销号

func (h *H) t45EnvInspectList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45EnvInspection{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T45EnvInspection{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t45EnvScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if sv := strings.TrimSpace(c.Query("severity")); sv != "" {
		q = q.Where("severity = ?", sv)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(inspect_code LIKE ? OR source_org LIKE ? OR issue_desc LIKE ? OR work_order_code LIKE ?)", lk, lk, lk, lk)
	}
	var allRows []T45EnvInspection
	q.Order("CASE severity WHEN 'major' THEN 1 ELSE 2 END, CASE status WHEN 'open' THEN 1 WHEN 'rectifying' THEN 2 WHEN 'verified' THEN 3 ELSE 4 END, deadline ASC, id DESC").Find(&allRows)
	openCnt, rectifyingCnt, closedCnt, majorOpenCnt := 0, 0, 0, 0
	for _, r := range allRows {
		switch r.Status {
		case "open":
			openCnt++
		case "rectifying", "verified":
			rectifyingCnt++
		case "closed":
			closedCnt++
		}
		if r.Severity == "major" && r.Status != "closed" {
			majorOpenCnt++
		}
	}
	total := int64(len(allRows))
	page, size := bizPageArgs(c)
	startIdx := (page - 1) * size
	var pageRows []T45EnvInspection
	if startIdx < len(allRows) {
		endIdx := startIdx + size
		if endIdx > len(allRows) {
			endIdx = len(allRows)
		}
		pageRows = append(pageRows, allRows[startIdx:endIdx]...)
	}
	pnames := t45EnvPlantMap(h.DB, sc.PlantIDs)
	for i := range pageRows {
		t45EnvFillInspection(&pageRows[i], pnames)
	}
	resp.OK(c, gin.H{
		"list":  pageRows,
		"total": total,
		"summary": gin.H{
			"total":           total,
			"openCount":       openCnt,
			"rectifyingCount": rectifyingCnt,
			"closedCount":     closedCnt,
			"majorOpenCount":  majorOpenCnt,
		},
	})
}

func (h *H) t45EnvInspectCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID     uint   `json:"plantId"`
		SourceOrg   string `json:"sourceOrg"`
		Severity    string `json:"severity"`
		IssueDesc   string `json:"issueDesc"`
		Deadline    string `json:"deadline"`
		RectifyPlan string `json:"rectifyPlan"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站环保督察问题")
		return
	}
	in.SourceOrg = t45EnvClip(in.SourceOrg, 128)
	in.Severity = strings.TrimSpace(in.Severity)
	in.IssueDesc = t45EnvClip(in.IssueDesc, 512)
	in.RectifyPlan = t45EnvClip(in.RectifyPlan, 512)
	if in.SourceOrg == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写督察检查来源单位")
		return
	}
	if _, ok := t45EnvSeverityName[in.Severity]; !ok {
		resp.Fail(c, http.StatusBadRequest, "问题级别非法，须为 major/normal")
		return
	}
	if in.IssueDesc == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写环保督察问题描述")
		return
	}
	_, dl, ok := t45EnvParseDate(in.Deadline)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "整改期限格式须为 YYYY-MM-DD")
		return
	}
	rec := T45EnvInspection{
		InspectCode: t45EnvNextCode("INS"),
		PlantID:     in.PlantID,
		SourceOrg:   in.SourceOrg,
		Severity:    in.Severity,
		IssueDesc:   in.IssueDesc,
		Deadline:    dl,
		RectifyPlan: in.RectifyPlan,
		Status:      "open",
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记环保督察问题失败："+err.Error())
		return
	}
	t45EnvFillInspection(&rec, t45EnvPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t45EnvInspectDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var ins T45EnvInspection
	if h.DB.Limit(1).Find(&ins, id); ins.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "环保督察问题记录不存在")
		return
	}
	if !bizHasPlant(sc, ins.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对该厂站环保督察问题派工单")
		return
	}
	if ins.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该环保督察问题已销号闭环，无需派工单")
		return
	}
	if ins.WorkOrderID > 0 {
		resp.Fail(c, http.StatusBadRequest, "该环保督察问题已派发工单（"+ins.WorkOrderCode+"），请勿重复派单")
		return
	}
	var in struct {
		Assignee    string `json:"assignee"`
		RectifyPlan string `json:"rectifyPlan"`
	}
	_ = c.ShouldBindJSON(&in)
	assignee := t45EnvClip(in.Assignee, 64)
	if assignee == "" {
		assignee = "环保专工"
	}
	plan := t45EnvClip(in.RectifyPlan, 512)
	if plan == "" {
		plan = ins.RectifyPlan
	}
	if plan == "" {
		plan = "按督察要求限期落实整改并留存佐证材料"
	}
	actor := t45EnvActor(c)

	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if !tx.Migrator().HasTable(&model.WorkOrder{}) {
			return fmt.Errorf("运维工单表 work_orders 不存在")
		}
		var orgPath string
		if tx.Migrator().HasTable(&model.Org{}) && tx.Migrator().HasTable(&model.Plant{}) {
			var o model.Org
			tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", ins.PlantID).Limit(1).Find(&o)
			orgPath = o.Path
		}
		dueAt := bizNow().AddDate(0, 0, 7)
		if dt, _, ok := t45EnvParseDate(ins.Deadline); ok {
			dueAt = time.Date(dt.Year(), dt.Month(), dt.Day(), 17, 0, 0, 0, bizLoc)
		}
		priority := 2
		if ins.Severity == "major" {
			priority = 1
		}
		wo = model.WorkOrder{
			Code:     t45EnvWoCode(),
			PlantID:  ins.PlantID,
			OrgPath:  orgPath,
			Type:     "工艺调整",
			Title:    t45EnvClip(fmt.Sprintf("环保督察整改：%s", ins.InspectCode), 255),
			Content:  fmt.Sprintf("来源：%s\n级别：%s\n问题：%s\n整改方案：%s", ins.SourceOrg, t45EnvSeverityName[ins.Severity], ins.IssueDesc, plan),
			Priority: priority,
			Status:   "pending",
			Assignee: assignee,
			Creator:  actor,
			DueAt:    &dueAt,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		return tx.Model(&ins).Updates(map[string]any{
			"work_order_id":   wo.ID,
			"work_order_code": wo.Code,
			"rectify_plan":    plan,
			"status":          "rectifying",
		}).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "事务派发整改工单失败："+err.Error())
		return
	}
	ins.WorkOrderID = wo.ID
	ins.WorkOrderCode = wo.Code
	ins.RectifyPlan = plan
	ins.Status = "rectifying"
	t45EnvFillInspection(&ins, t45EnvPlantMap(h.DB, []uint{ins.PlantID}))
	resp.OK(c, gin.H{"inspection": ins, "workOrder": wo})
}

func (h *H) t45EnvInspectClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45EnvID(c)
	if !ok {
		return
	}
	var ins T45EnvInspection
	if h.DB.Limit(1).Find(&ins, id); ins.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "环保督察问题记录不存在")
		return
	}
	if !bizHasPlant(sc, ins.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权销号该厂站环保督察问题")
		return
	}
	var in struct {
		EvidenceNote string `json:"evidenceNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	// 硬门禁 4：须填写非空佐证材料，且状态为 rectifying/verified（严禁从 open 跳过整改直接关闭）
	ev := t45EnvClip(in.EvidenceNote, 512)
	if ev == "" {
		resp.Fail(c, http.StatusBadRequest, "销号硬门禁：必须填写整改佐证材料说明（evidenceNote）")
		return
	}
	if ins.Status != "rectifying" && ins.Status != "verified" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("销号硬门禁：当前状态为「%s」，须先派单进入整改/复核环节后方可销号", t45EnvInspectStatusName[ins.Status]))
		return
	}
	now := bizNow()
	ins.EvidenceNote = ev
	ins.Status = "closed"
	ins.ClosedBy = t45EnvActor(c)
	ins.ClosedAt = &now
	if err := h.DB.Save(&ins).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "督察销号失败："+err.Error())
		return
	}
	t45EnvFillInspection(&ins, t45EnvPlantMap(h.DB, []uint{ins.PlantID}))
	resp.OK(c, ins)
}

// ---------------------------------------------------------------- 幂等演示数据初始化

// PolishT45EnvPermitDemoData 幂等写入苏州水务排污许可与合规演示数据（空库守卫）。
func PolishT45EnvPermitDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id ASC").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := db.AutoMigrate(
		&T45EnvPermit{},
		&T45EnvOnlineMark{},
		&T45EnvExecReport{},
		&T45EnvInspection{},
	); err != nil {
		return err
	}

	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}
	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	archivedAt := now.Add(-48 * time.Hour)
	reviewedAt := now.Add(-20 * time.Hour)
	closedAt := now.Add(-36 * time.Hour)

	t45EnvRoundDec := func(v float64, decimals int) float64 {
		p := math.Pow(10, float64(decimals))
		return math.Round(v*p) / p
	}
	t45EnvAnnualQuota := func(capWanM3d, dailyLimitMgL float64, decimals int) float64 {
		return t45EnvRoundDec(capWanM3d*10000.0*365.0*dailyLimitMgL/1e6, decimals)
	}
	t45EnvPlantCap := func(pl model.Plant) float64 {
		if pl.Capacity > 0 {
			return pl.Capacity
		}
		return 10.0
	}
	t45EnvElapsedDays := func(monthStr string) int {
		t, err := time.ParseInLocation("2006-01", monthStr, bizLoc)
		if err != nil {
			return 30
		}
		daysInMonth := t.AddDate(0, 1, -1).Day()
		if monthStr == curMonth {
			d := now.Day() - 1
			if d < 1 {
				d = 1
			}
			if d > daysInMonth {
				d = daysInMonth
			}
			return d
		}
		return daysInMonth
	}
	t45EnvResolveMonthlyInflow := func(tx *gorm.DB, pl model.Plant, monthStr string, loadFactor float64) float64 {
		if tx.Migrator().HasTable(&T29b4MonthlyReport{}) {
			var mr T29b4MonthlyReport
			if err := tx.Where("plant_id = ? AND month = ?", pl.ID, monthStr).Limit(1).Find(&mr).Error; err == nil && mr.ID != 0 && mr.InflowTotal != nil && *mr.InflowTotal > 0 {
				return t45EnvRound2(*mr.InflowTotal / 10000.0)
			}
		}
		return t45EnvRound2(t45EnvPlantCap(pl) * float64(t45EnvElapsedDays(monthStr)) * loadFactor)
	}
	t45EnvResolvePeriodInflow := func(tx *gorm.DB, pl model.Plant, periodType, periodLabel string, loadFactor float64) float64 {
		if periodType == "monthly" {
			return t45EnvResolveMonthlyInflow(tx, pl, periodLabel, loadFactor)
		}
		_, _, months, _, _, _, ok := t45EnvParsePeriod(periodType, periodLabel)
		if !ok || len(months) == 0 {
			return t45EnvRound2(t45EnvPlantCap(pl) * 30 * loadFactor)
		}
		sum := 0.0
		for _, m := range months {
			if m > curMonth {
				continue
			}
			sum += t45EnvResolveMonthlyInflow(tx, pl, m, loadFactor)
		}
		if sum <= 0 {
			sum = t45EnvPlantCap(pl) * float64(t45EnvElapsedDays(curMonth)) * loadFactor
		}
		return t45EnvRound2(sum)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 排污许可证台账（覆盖全部厂站，年配额严格按 产能 × 365 × 日均限值 动态计算，杜绝倒挂）
		const (
			stdCodDaily   = 30.0
			stdCodInstant = 40.0
			stdNh3Daily   = 1.5
			stdNh3Instant = 3.0
			stdTnDaily    = 10.0
			stdTpDaily    = 0.3
		)
		permitSeeds := make([]T45EnvPermit, 0, len(plants))
		for i, pl := range plants {
			cap := t45EnvPlantCap(pl)
			permitNo := fmt.Sprintf("91320500MA1T45D%03d", i+1)
			issuer := "苏州市生态环境局"
			stdName := "GB 18918-2002 一级A + 2025第24号修改单"
			validFrom := "2023-07-01"
			validTo := "2028-06-30"
			plan := "总排口 COD/NH3-N/TN/TP/pH/流量 24h 自动在线监测；手工比对每月 1 次，污泥重金属每季 1 次"
			status := "active"
			switch i {
			case 1:
				stdName = "DB32/1072-2018 太湖流域一级标准"
				validFrom = "2022-02-01"
				validTo = now.AddDate(0, 0, 58).Format("2006-01-02")
				plan = "出水总排口在线监测并联网省平台；厂界硫化氢/氨/臭气每季度委托第三方 CMA 检测"
				status = "expiring"
			case 2:
				issuer = "江苏省生态环境厅"
				stdName = "GB 18918-2002 一级A + 苏州特别排放限值"
				validFrom = "2024-01-01"
				validTo = "2028-12-31"
				plan = "在线监测按 HJ 355-2019 执行质控，每 7 日开展一次零点/量程自动校准与留痕"
				status = "active"
			case 3:
				stdName = "GB 18918-2002 一级A"
				validFrom = "2021-10-01"
				validTo = now.AddDate(0, 0, -10).Format("2006-01-02")
				plan = "许可证已过有效期，须尽快完成延续换证及应急预案备案更新"
				status = "expired"
			}
			permitSeeds = append(permitSeeds, T45EnvPermit{
				PermitNo:        permitNo,
				PlantID:         pl.ID,
				IssuerOrg:       issuer,
				StandardName:    stdName,
				ValidFrom:       validFrom,
				ValidTo:         validTo,
				AnnualCodLimitT: t45EnvAnnualQuota(cap, stdCodDaily, 1),
				AnnualNh3LimitT: t45EnvAnnualQuota(cap, stdNh3Daily, 1),
				AnnualTnLimitT:  t45EnvAnnualQuota(cap, stdTnDaily, 1),
				AnnualTpLimitT:  t45EnvAnnualQuota(cap, stdTpDaily, 2),
				CodDailyLimit:   stdCodDaily,
				CodInstantLimit: stdCodInstant,
				Nh3DailyLimit:   stdNh3Daily,
				Nh3InstantLimit: stdNh3Instant,
				TnDailyLimit:    stdTnDaily,
				TpDailyLimit:    stdTpDaily,
				SelfMonitorPlan: plan,
				Status:          status,
			})
		}
		permitByNo := map[string]T45EnvPermit{}
		for _, p := range permitSeeds {
			var existing T45EnvPermit
			tx.Where("permit_no = ?", p.PermitNo).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
				permitByNo[p.PermitNo] = p
			} else {
				// 幂等覆盖校准历史倒挂配额与限值
				upd := map[string]any{
					"plant_id":           p.PlantID,
					"annual_cod_limit_t": p.AnnualCodLimitT,
					"annual_nh3_limit_t": p.AnnualNh3LimitT,
					"annual_tn_limit_t":  p.AnnualTnLimitT,
					"annual_tp_limit_t":  p.AnnualTpLimitT,
					"cod_daily_limit":    p.CodDailyLimit,
					"cod_instant_limit":  p.CodInstantLimit,
					"nh3_daily_limit":    p.Nh3DailyLimit,
					"nh3_instant_limit":  p.Nh3InstantLimit,
					"tn_daily_limit":     p.TnDailyLimit,
					"tp_daily_limit":     p.TpDailyLimit,
				}
				if err := tx.Model(&existing).Updates(upd).Error; err != nil {
					return err
				}
				existing.PlantID = p.PlantID
				existing.AnnualCodLimitT = p.AnnualCodLimitT
				existing.AnnualNh3LimitT = p.AnnualNh3LimitT
				existing.AnnualTnLimitT = p.AnnualTnLimitT
				existing.AnnualTpLimitT = p.AnnualTpLimitT
				existing.CodDailyLimit = p.CodDailyLimit
				existing.CodInstantLimit = p.CodInstantLimit
				existing.Nh3DailyLimit = p.Nh3DailyLimit
				existing.Nh3InstantLimit = p.Nh3InstantLimit
				existing.TnDailyLimit = p.TnDailyLimit
				existing.TpDailyLimit = p.TpDailyLimit
				permitByNo[p.PermitNo] = existing
			}
		}

		// 2. 在线监测异常法定标记（4 条）
		markSeeds := []T45EnvOnlineMark{
			{
				MarkCode:        "MRK-T45-DEMO-01",
				PlantID:         pAt(0).ID,
				PointName:       "总排口 DW001",
				MetricCode:      "cod_out",
				MarkType:        "calibration",
				StartAt:         now.Add(-52 * time.Hour),
				EndAt:           now.Add(-50 * time.Hour),
				DurationHours:   2.0,
				VoucherNo:       "PZ-SZ-202612-001",
				Reason:          "按 HJ 355-2019 开展季度标液核查与零点漂移校准",
				DelayHours:      1.5,
				NeedsDualReview: false,
				Status:          "approved",
				SubmittedBy:     "陈志远",
				ReviewedBy:      "林晓梅",
				ReviewedAt:      &reviewedAt,
				ReviewNote:      "标液证书与校准曲线齐全，准予法定标记",
			},
			{
				MarkCode:        "MRK-T45-DEMO-02",
				PlantID:         pAt(1).ID,
				PointName:       "总排口 DW002",
				MetricCode:      "nh3_out",
				MarkType:        "fault",
				StartAt:         now.Add(-42 * time.Hour),
				EndAt:           now.Add(-36 * time.Hour),
				DurationHours:   6.0,
				VoucherNo:       "PZ-SZ-202612-002",
				Reason:          "氨氮分析仪蠕动泵管老化渗漏引发测量基线漂移，已停机更换并做标液验证",
				DelayHours:      30.0,
				NeedsDualReview: true,
				Status:          "pending",
				SubmittedBy:     "周文杰",
			},
			{
				MarkCode:        "MRK-T45-DEMO-03",
				PlantID:         pAt(2).ID,
				PointName:       "总排口 DW003",
				MetricCode:      "tn_out",
				MarkType:        "maintenance",
				StartAt:         now.Add(-14 * time.Hour),
				EndAt:           now.Add(-10 * time.Hour),
				DurationHours:   4.0,
				VoucherNo:       "PZ-SZ-202612-003",
				Reason:          "紫外消解模块例行季度清洗保养及灯源更换",
				DelayHours:      2.0,
				NeedsDualReview: false,
				Status:          "approved",
				SubmittedBy:     "顾海波",
				ReviewedBy:      "王丽芳",
				ReviewedAt:      &reviewedAt,
				ReviewNote:      "维护工单及前后对比数据一致，核准通过",
			},
			{
				MarkCode:        "MRK-T45-DEMO-04",
				PlantID:         pAt(3).ID,
				PointName:       "总排口 DW004",
				MetricCode:      "tp_out",
				MarkType:        "shutdown",
				StartAt:         now.Add(-80 * time.Hour),
				EndAt:           now.Add(-76 * time.Hour),
				DurationHours:   4.0,
				VoucherNo:       "PZ-SZ-202612-004",
				Reason:          "配电室低压母线计划检修短时停电",
				DelayHours:      4.5,
				NeedsDualReview: false,
				Status:          "rejected",
				SubmittedBy:     "沈国强",
				ReviewedBy:      "林晓梅",
				ReviewedAt:      &reviewedAt,
				ReviewNote:      "缺少供电停电通知书编号附件，退回补充后重新申报",
			},
		}
		for _, m := range markSeeds {
			var cnt int64
			if err := tx.Model(&T45EnvOnlineMark{}).Where("mark_code = ?", m.MarkCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&m).Error; err != nil {
					return err
				}
			}
		}

		// 3. 排污许可执行报告（3 份：archived / submitted / draft），水量优先对齐 t29b4_monthly_reports
		p1 := permitByNo["91320500MA1T45D001"]
		p2 := permitByNo["91320500MA1T45D002"]
		p3 := permitByNo["91320500MA1T45D003"]
		if p2.ID == 0 {
			p2 = p1
		}
		if p3.ID == 0 {
			p3 = p1
		}
		buildRpt := func(code string, permit T45EnvPermit, pl model.Plant, ptype, plabel string, loadFactor, codMg, nh3Mg, tnMg, tpMg float64, markCnt int, markHrs float64, status, sub, rev string, arch *time.Time, summaryFmt string) T45EnvExecReport {
			inflow := t45EnvResolvePeriodInflow(tx, pl, ptype, plabel, loadFactor)
			// 万 m³ × mg/L / 100 = t
			actCod := t45EnvRound2(inflow * codMg / 100.0)
			actNh3 := t45EnvRound2(inflow * nh3Mg / 100.0)
			actTn := t45EnvRound2(inflow * tnMg / 100.0)
			actTp := t45EnvRound2(inflow * tpMg / 100.0)
			pct := t45EnvQuotaPct(actCod, permit.AnnualCodLimitT, t45EnvPeriodFactor(ptype))
			return T45EnvExecReport{
				ReportCode:        code,
				PlantID:           permit.PlantID,
				PermitID:          permit.ID,
				PeriodType:        ptype,
				PeriodLabel:       plabel,
				InflowWanM3:       inflow,
				ActualCodT:        actCod,
				ActualNh3T:        actNh3,
				ActualTnT:         actTn,
				ActualTpT:         actTp,
				QuotaUsePct:       pct,
				MarkCount:         markCnt,
				MarkHours:         markHrs,
				ComplianceSummary: fmt.Sprintf(summaryFmt, pct),
				Status:            status,
				Submitter:         sub,
				Reviewer:          rev,
				ArchivedAt:        arch,
			}
		}
		qLabel := fmt.Sprintf("%d-Q%d", now.Year(), (int(now.Month())-1)/3+1)
		reportSeeds := []T45EnvExecReport{
			buildRpt("RPT-T45-DEMO-01", p1, pAt(0), "monthly", prevMonth, 0.82, 16.5, 0.58, 7.6, 0.17, 1, 2.0, "archived", "陈志远", "林晓梅", &archivedAt,
				"上月出水各项污染物日均值与瞬时值均稳定达标，总量配额占用 %.1f%% 处于受控区间，在线监测运转率 99.7%%。"),
			buildRpt("RPT-T45-DEMO-02", p2, pAt(1), "monthly", curMonth, 0.81, 17.8, 0.65, 8.1, 0.19, 1, 6.0, "submitted", "周文杰", "", nil,
				"本月截至昨日排污总量配额占用 %.1f%%，许可证将于 60 日内到期，已启动延续换证预审工作。"),
			buildRpt("RPT-T45-DEMO-03", p3, pAt(2), "quarterly", qLabel, 0.80, 16.8, 0.61, 7.8, 0.18, 1, 4.0, "draft", "", "", nil,
				"本季度执行情况草稿汇总，总量配额占用 %.1f%% 处于受控区间，待补充季度噪声与厂界臭气监测附件后提交审核。"),
		}
		for _, r := range reportSeeds {
			var existing T45EnvExecReport
			tx.Where("report_code = ?", r.ReportCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			} else {
				upd := map[string]any{
					"plant_id":           r.PlantID,
					"permit_id":          r.PermitID,
					"period_label":       r.PeriodLabel,
					"inflow_wan_m3":      r.InflowWanM3,
					"actual_cod_t":       r.ActualCodT,
					"actual_nh3_t":       r.ActualNh3T,
					"actual_tn_t":        r.ActualTnT,
					"actual_tp_t":        r.ActualTpT,
					"quota_use_pct":      r.QuotaUsePct,
					"compliance_summary": r.ComplianceSummary,
				}
				if err := tx.Model(&existing).Updates(upd).Error; err != nil {
					return err
				}
			}
		}

		// 4. 环保督察检查与整改销号台账（4 项）
		inspectSeeds := []T45EnvInspection{
			{
				InspectCode:   "INS-T45-DEMO-01",
				PlantID:       pAt(1).ID,
				SourceOrg:     "生态环境部太湖流域督察组",
				Severity:      "major",
				IssueDesc:     "氨氮在线分析仪备件更换台账记录不完整，且补标超 24h 未附双人签核单",
				Deadline:      now.AddDate(0, 0, 10).Format("2006-01-02"),
				RectifyPlan:   "立即补齐备件更换及标液核查记录，启用双人签核复核流程",
				Status:        "open",
			},
			{
				InspectCode:   "INS-T45-DEMO-02",
				PlantID:       pAt(0).ID,
				SourceOrg:     "江苏省生态环境厅",
				Severity:      "normal",
				IssueDesc:     "总排口规范化排放口标识牌局部褪色，二维码链接需同步更新",
				Deadline:      now.AddDate(0, 0, 15).Format("2006-01-02"),
				RectifyPlan:   "定制不锈钢反光新标识牌并同步排污许可平台二维码",
				Status:        "rectifying",
			},
			{
				InspectCode:   "INS-T45-DEMO-03",
				PlantID:       pAt(2).ID,
				SourceOrg:     "苏州市生态环境局",
				Severity:      "normal",
				IssueDesc:     "危废暂存间废试剂空瓶转移联单编号与现场台账未完全对应",
				Deadline:      now.AddDate(0, 0, 7).Format("2006-01-02"),
				RectifyPlan:   "逐瓶清点重编码，补登固废动态信息平台并复核联单",
				EvidenceNote:  "已完成 38 只废试剂瓶编码清点与联单比对，复核表及现场照片已归档",
				Status:        "verified",
			},
			{
				InspectCode:   "INS-T45-DEMO-04",
				PlantID:       pAt(0).ID,
				SourceOrg:     "苏州市生态环境局",
				Severity:      "major",
				IssueDesc:     "二沉池排泥高峰期出水悬浮物短时波动，需优化碳源及回流比联动策略",
				Deadline:      now.AddDate(0, 0, -3).Format("2006-01-02"),
				RectifyPlan:   "调整内回流比并增设高效沉淀池 PAC 前馈自动控制",
				EvidenceNote:  "已完成控制逻辑优化与连续 14 日比对监测，SS 日均 ≤ 6mg/L，附 CMA 检测报告编号 CMA-2026-0881",
				Status:        "closed",
				ClosedBy:      "林晓梅",
				ClosedAt:      &closedAt,
			},
		}
		for _, ins := range inspectSeeds {
			var cnt int64
			if err := tx.Model(&T45EnvInspection{}).Where("inspect_code = ?", ins.InspectCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&ins).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
