package handler

// ============================================================================
// T50-06：大型政企水务集团合规与治理三大压舱石系统
//   1. 住建/生态/水利三部委法定监管上报 12 项跨表勾稽校验打包中心
//   2. 集团碳资产 CEA/CCER/GEC 交易与 ESG 可持续发展年报引擎
//   3. 安全生产 LEC（D=L×E×C）四色风险分级管控双重预防与一级标准化自评打分系统
//
// 架构约束：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-gov-hse-esg，
//     挂载 h.bizAudit(), h.bizLoad(), bizMenuGuardAny("report", "safety", "finance")；
//   - 文件内所有非导出符号均以 t50GovEsg 为前缀，杜绝包内命名冲突；
//   - 全量 SQL 列名采用安全命名，避开 MySQL 8.0 保留字，兼容 MySQL 8.0 & SQLite；
//   - 导出 PolishT50GovHseEsgDemoData(db *gorm.DB) error（严格空库守卫）。
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/dataplatform"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50GovHseEsg(a) })
}

// ---------------------------------------------------------------- 5 张主从数据模型

// T50GovReportPackage 三部委法定监管上报数据包与 12 项跨表勾稽校验主表
type T50GovReportPackage struct {
	model.Base
	PkgCode               string     `gorm:"column:pkg_code;size:64;uniqueIndex" json:"pkgCode"`
	PlantID               uint       `gorm:"column:plant_id;index" json:"plantId"`
	Authority             string     `gorm:"column:authority;size:24;index" json:"authority"` // mohurd|mee|mwr
	PeriodLabel           string     `gorm:"column:period_label;size:24;index" json:"periodLabel"`
	WaterVolWanM3         float64    `gorm:"column:water_vol_wan_m3" json:"waterVolWanM3"`
	CodReducedT           float64    `gorm:"column:cod_reduced_t" json:"codReducedT"`
	DrySludgeT            float64    `gorm:"column:dry_sludge_t" json:"drySludgeT"`
	SludgeRatioKgPerKgCod float64    `gorm:"column:sludge_ratio_kg_per_kg_cod" json:"sludgeRatioKgPerKgCod"`
	PowerKwhM3            float64    `gorm:"column:power_kwh_m3" json:"powerKwhM3"`
	OnlineValidRatePct    float64    `gorm:"column:online_valid_rate_pct" json:"onlineValidRatePct"`
	LabPassRatePct        float64    `gorm:"column:lab_pass_rate_pct" json:"labPassRatePct"`
	PendingMarkCount      int        `gorm:"column:pending_mark_count" json:"pendingMarkCount"`
	ChecksJson            string     `gorm:"column:checks_json;type:text" json:"checksJson"`
	PassedChecks          int        `gorm:"column:passed_checks" json:"passedChecks"`
	FailedChecks          int        `gorm:"column:failed_checks" json:"failedChecks"`
	BlockerCount          int        `gorm:"column:blocker_count" json:"blockerCount"`
	SubmitterName         string     `gorm:"column:submitter_name;size:64" json:"submitterName"`
	ApproverName          string     `gorm:"column:approver_name;size:64" json:"approverName"`
	ReceiptNo             string     `gorm:"column:receipt_no;size:80" json:"receiptNo"`
	PkgStatus             string     `gorm:"column:pkg_status;size:24;index" json:"pkgStatus"` // draft|checked|submitted|accepted|rejected
	SubmittedAt           *time.Time `gorm:"column:submitted_at" json:"submittedAt"`
	Note                  string     `gorm:"column:note;size:512" json:"note"`
	PlantName             string     `gorm:"-" json:"plantName,omitempty"`
	AuthorityName         string     `gorm:"-" json:"authorityName,omitempty"`
	PkgStatusName         string     `gorm:"-" json:"pkgStatusName,omitempty"`
}

func (T50GovReportPackage) TableName() string { return "t50_gov_report_packages" }

// T50CarbonAsset 集团碳排放配额（CEA）、CCER 与绿电证书（GEC）资产台账
type T50CarbonAsset struct {
	model.Base
	AssetCode        string  `gorm:"column:asset_code;size:64;uniqueIndex" json:"assetCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	AssetType        string  `gorm:"column:asset_type;size:24;index" json:"assetType"` // cea_quota|ccer_credit|gec_cert
	ProjectSource    string  `gorm:"column:project_source;size:160" json:"projectSource"`
	VintageYear      int     `gorm:"column:vintage_year;index" json:"vintageYear"`
	RegistryNo       string  `gorm:"column:registry_no;size:80" json:"registryNo"`
	VolumeTco2e      float64 `gorm:"column:volume_tco2e" json:"volumeTco2e"`
	UnitCostYuan     float64 `gorm:"column:unit_cost_yuan" json:"unitCostYuan"`
	MarketPriceYuan  float64 `gorm:"column:market_price_yuan" json:"marketPriceYuan"`
	BookValWan       float64 `gorm:"column:book_val_wan" json:"bookValWan"`
	MarketValWan     float64 `gorm:"column:market_val_wan" json:"marketValWan"`
	UnrealizedPnlWan float64 `gorm:"column:unrealized_pnl_wan" json:"unrealizedPnlWan"`
	TradeStatus      string  `gorm:"column:trade_status;size:24;index" json:"tradeStatus"` // holding|listed|traded|retired
	TradedPriceYuan  float64 `gorm:"column:traded_price_yuan" json:"tradedPriceYuan"`
	RealizedRevWan   float64 `gorm:"column:realized_rev_wan" json:"realizedRevWan"`
	Note             string  `gorm:"column:note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	AssetTypeName    string  `gorm:"-" json:"assetTypeName,omitempty"`
	TradeStatusName  string  `gorm:"-" json:"tradeStatusName,omitempty"`
}

func (T50CarbonAsset) TableName() string { return "t50_carbon_assets" }

// T50EsgSnapshot 水务集团年度/半年度 ESG 可持续发展综合评分与披露快照表
type T50EsgSnapshot struct {
	model.Base
	SnapCode         string  `gorm:"column:snap_code;size:64;uniqueIndex" json:"snapCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	ReportYear       int     `gorm:"column:report_year;index" json:"reportYear"`
	EnvScore         float64 `gorm:"column:env_score" json:"envScore"`
	SocScore         float64 `gorm:"column:soc_score" json:"socScore"`
	GovScore         float64 `gorm:"column:gov_score" json:"govScore"`
	TotalEsgScore    float64 `gorm:"column:total_esg_score" json:"totalEsgScore"`
	EsgRating        string  `gorm:"column:esg_rating;size:12;index" json:"esgRating"` // AAA|AA|A|BBB
	MetricsJson      string  `gorm:"column:metrics_json;type:text" json:"metricsJson"`
	ExecutiveSummary string  `gorm:"column:executive_summary;size:1000" json:"executiveSummary"`
	PublisherName    string  `gorm:"column:publisher_name;size:64" json:"publisherName"`
	SnapStatus       string  `gorm:"column:snap_status;size:24;index" json:"snapStatus"` // draft|published
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	SnapStatusName   string  `gorm:"-" json:"snapStatusName,omitempty"`
}

func (T50EsgSnapshot) TableName() string { return "t50_esg_snapshots" }

// T50HseRiskPoint 安全生产双重预防机制 LEC（D=L×E×C）四色风险分级管控台账
type T50HseRiskPoint struct {
	model.Base
	RiskCode        string  `gorm:"column:risk_code;size:64;uniqueIndex" json:"riskCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	AreaOrUnit      string  `gorm:"column:area_or_unit;size:128" json:"areaOrUnit"`
	HazardSource    string  `gorm:"column:hazard_source;size:512" json:"hazardSource"`
	ScoreL          float64 `gorm:"column:score_l" json:"scoreL"`
	ScoreE          float64 `gorm:"column:score_e" json:"scoreE"`
	ScoreC          float64 `gorm:"column:score_c" json:"scoreC"`
	ScoreD          float64 `gorm:"column:score_d" json:"scoreD"`
	RiskColor       string  `gorm:"column:risk_color;size:16;index" json:"riskColor"` // red|orange|yellow|blue
	ControlLevel    string  `gorm:"column:control_level;size:48" json:"controlLevel"`
	MeasureEng      string  `gorm:"column:measure_eng;size:512" json:"measureEng"`
	MeasureMgmt     string  `gorm:"column:measure_mgmt;size:512" json:"measureMgmt"`
	MeasurePpe      string  `gorm:"column:measure_ppe;size:512" json:"measurePpe"`
	MeasureEmerg    string  `gorm:"column:measure_emerg;size:512" json:"measureEmerg"`
	OwnerName       string  `gorm:"column:owner_name;size:64" json:"ownerName"`
	InspectFreqDays int     `gorm:"column:inspect_freq_days" json:"inspectFreqDays"`
	LastInspectDate string  `gorm:"column:last_inspect_date;size:16" json:"lastInspectDate"`
	RiskStatus      string  `gorm:"column:risk_status;size:24;index" json:"riskStatus"` // active|mitigated|archived
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	RiskColorName   string  `gorm:"-" json:"riskColorName,omitempty"`
	RiskStatusName  string  `gorm:"-" json:"riskStatusName,omitempty"`
}

func (T50HseRiskPoint) TableName() string { return "t50_hse_risk_points" }

// T50SafetyStdEval 水利/水务安全生产标准化一级达标自评打分卡
type T50SafetyStdEval struct {
	model.Base
	EvalCode        string  `gorm:"column:eval_code;size:64;uniqueIndex" json:"evalCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	EvalYear        int     `gorm:"column:eval_year;index" json:"evalYear"`
	EvalOrg         string  `gorm:"column:eval_org;size:128" json:"evalOrg"`
	ElementsJson    string  `gorm:"column:elements_json;type:text" json:"elementsJson"`
	RawScore        float64 `gorm:"column:raw_score" json:"rawScore"`
	DeductCount     int     `gorm:"column:deduct_count" json:"deductCount"`
	VetoTriggered   bool    `gorm:"column:veto_triggered" json:"vetoTriggered"`
	TargetGrade     string  `gorm:"column:target_grade;size:24;index" json:"targetGrade"` // level1|level2|level3|unqualified
	EvaluatorName   string  `gorm:"column:evaluator_name;size:64" json:"evaluatorName"`
	ReviewerName    string  `gorm:"column:reviewer_name;size:64" json:"reviewerName"`
	EvalStatus      string  `gorm:"column:eval_status;size:24;index" json:"evalStatus"` // draft|submitted|certified
	SummaryNote     string  `gorm:"column:summary_note;size:1000" json:"summaryNote"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	TargetGradeName string  `gorm:"-" json:"targetGradeName,omitempty"`
	EvalStatusName  string  `gorm:"-" json:"evalStatusName,omitempty"`
}

func (T50SafetyStdEval) TableName() string { return "t50_safety_std_evals" }

// ---------------------------------------------------------------- 结构化子对象与字典

type t50GovEsgCheckItem struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Passed   bool   `json:"passed"`
	Severity string `json:"severity"` // blocker|warning
	Msg      string `json:"msg"`
	Source   string `json:"source"`
}

type t50GovEsgMetricItem struct {
	Code   string `json:"code"`
	Dim    string `json:"dim"` // E|S|G
	Name   string `json:"name"`
	Unit   string `json:"unit"`
	Value  string `json:"value"`
	Target string `json:"target"`
	Status string `json:"status"` // good|warn|risk
	Desc   string `json:"desc"`
}

type t50GovEsgStdElement struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	MaxScore    float64 `json:"maxScore"`
	Score       float64 `json:"score"`
	DeductCount int     `json:"deductCount"`
	DeductNote  string  `json:"deductNote"`
	OwnerName   string  `json:"ownerName"`
}

var (
	t50GovEsgSeq uint32

	t50GovEsgPeriodRe = regexp.MustCompile(`^(\d{4})(-(0[1-9]|1[0-2])|-Q[1-4]|年度|-H[12])?$`)

	t50GovEsgAuthorityName = map[string]string{
		"mohurd": "住建部·全国城镇污水处理系统",
		"mee":    "生态环境部·排污许可执行平台",
		"mwr":    "水利部·国家取水许可系统",
	}

	t50GovEsgPkgStatusName = map[string]string{
		"draft":     "草稿待体检",
		"checked":   "勾稽已校验",
		"submitted": "已上报待回执",
		"accepted":  "部委已受理归档",
		"rejected":  "已退回补正",
	}

	t50GovEsgAssetTypeName = map[string]string{
		"cea_quota":   "碳排放配额 (CEA)",
		"ccer_credit": "国家核证减排量 (CCER)",
		"gec_cert":    "绿色电力证书 (GEC)",
	}

	t50GovEsgTradeStatusName = map[string]string{
		"holding": "持有待处",
		"listed":  "挂牌竞价",
		"traded":  "已售出变现",
		"retired": "已履约注销",
	}

	t50GovEsgSnapStatusName = map[string]string{
		"draft":     "草稿编制中",
		"published": "已正式披露",
	}

	t50GovEsgRiskColorName = map[string]string{
		"red":    "重大风险 (红)",
		"orange": "较大风险 (橙)",
		"yellow": "一般风险 (黄)",
		"blue":   "低风险 (蓝)",
	}

	t50GovEsgRiskStatusName = map[string]string{
		"active":    "受控运行",
		"mitigated": "已降级管控",
		"archived":  "已归档关闭",
	}

	t50GovEsgGradeName = map[string]string{
		"level1":      "一级达标",
		"level2":      "二级达标",
		"level3":      "三级达标",
		"unqualified": "不达标",
	}

	t50GovEsgEvalStatusName = map[string]string{
		"draft":     "自评编制中",
		"submitted": "已提交复核",
		"certified": "已认证签发",
	}

	t50GovEsgStdBaseElements = []t50GovEsgStdElement{
		{Code: "goal_duty", Name: "目标职责", MaxScore: 10},
		{Code: "policy_mgmt", Name: "制度化管理", MaxScore: 12},
		{Code: "edu_train", Name: "教育培训", MaxScore: 12},
		{Code: "site_mgmt", Name: "现场管理", MaxScore: 20},
		{Code: "risk_ctrl", Name: "安全风险管控及隐患排查治理", MaxScore: 20},
		{Code: "emergency", Name: "应急管理", MaxScore: 10},
		{Code: "accident", Name: "事故管理", MaxScore: 8},
		{Code: "improve", Name: "持续改进", MaxScore: 8},
	}
)

// ---------------------------------------------------------------- 基础辅助函数

func t50GovEsgRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t50GovEsgRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t50GovEsgClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t50GovEsgNextCode(prefix string) string {
	n := atomic.AddUint32(&t50GovEsgSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("060102150405"), n)
}

func t50GovEsgParseID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录编号格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50GovEsgActor(c *gin.Context) string {
	if b := bizGet(c); b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "系统经办人"
}

func t50GovEsgPage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("size"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 15
	}
	return page, size
}

func t50GovEsgScopePlant(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return q, true
	}
	pid, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站编号格式不正确")
		return nil, false
	}
	if !bizHasPlant(sc, uint(pid)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(pid)), true
}

func t50GovEsgPlantNames(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	var ps []model.Plant
	db.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		nm := strings.TrimSpace(p.ShortName)
		if nm == "" {
			nm = strings.TrimSpace(p.Name)
		}
		out[p.ID] = nm
	}
	return out
}

func t50GovEsgFillPkg(p *T50GovReportPackage, names map[uint]string) {
	if p == nil {
		return
	}
	p.PlantName = names[p.PlantID]
	if n, ok := t50GovEsgAuthorityName[p.Authority]; ok {
		p.AuthorityName = n
	} else {
		p.AuthorityName = p.Authority
	}
	if n, ok := t50GovEsgPkgStatusName[p.PkgStatus]; ok {
		p.PkgStatusName = n
	} else {
		p.PkgStatusName = p.PkgStatus
	}
}

func t50GovEsgFillAsset(a *T50CarbonAsset, names map[uint]string) {
	if a == nil {
		return
	}
	a.PlantName = names[a.PlantID]
	if n, ok := t50GovEsgAssetTypeName[a.AssetType]; ok {
		a.AssetTypeName = n
	} else {
		a.AssetTypeName = a.AssetType
	}
	if n, ok := t50GovEsgTradeStatusName[a.TradeStatus]; ok {
		a.TradeStatusName = n
	} else {
		a.TradeStatusName = a.TradeStatus
	}
}

func t50GovEsgFillEsg(e *T50EsgSnapshot, names map[uint]string) {
	if e == nil {
		return
	}
	e.PlantName = names[e.PlantID]
	if n, ok := t50GovEsgSnapStatusName[e.SnapStatus]; ok {
		e.SnapStatusName = n
	} else {
		e.SnapStatusName = e.SnapStatus
	}
}

func t50GovEsgFillRisk(r *T50HseRiskPoint, names map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = names[r.PlantID]
	if n, ok := t50GovEsgRiskColorName[r.RiskColor]; ok {
		r.RiskColorName = n
	} else {
		r.RiskColorName = r.RiskColor
	}
	if n, ok := t50GovEsgRiskStatusName[r.RiskStatus]; ok {
		r.RiskStatusName = n
	} else {
		r.RiskStatusName = r.RiskStatus
	}
}

func t50GovEsgFillStdEval(e *T50SafetyStdEval, names map[uint]string) {
	if e == nil {
		return
	}
	e.PlantName = names[e.PlantID]
	if n, ok := t50GovEsgGradeName[e.TargetGrade]; ok {
		e.TargetGradeName = n
	} else {
		e.TargetGradeName = e.TargetGrade
	}
	if n, ok := t50GovEsgEvalStatusName[e.EvalStatus]; ok {
		e.EvalStatusName = n
	} else {
		e.EvalStatusName = e.EvalStatus
	}
}

// ---------------------------------------------------------------- 核心业务精算与校验引擎

// t50GovEsgCalcCarbon 精算碳资产账面价值、市值与浮动盈亏（万元）
func t50GovEsgCalcCarbon(a *T50CarbonAsset) {
	a.BookValWan = t50GovEsgRound4(a.VolumeTco2e * a.UnitCostYuan / 10000.0)
	a.MarketValWan = t50GovEsgRound4(a.VolumeTco2e * a.MarketPriceYuan / 10000.0)
	a.UnrealizedPnlWan = t50GovEsgRound4(a.MarketValWan - a.BookValWan)
}

// t50GovEsgCalcEsg 精算 ESG 加权总分与评级
func t50GovEsgCalcEsg(e *T50EsgSnapshot) {
	e.TotalEsgScore = t50GovEsgRound2(0.45*e.EnvScore + 0.30*e.SocScore + 0.25*e.GovScore)
	switch {
	case e.TotalEsgScore >= 90:
		e.EsgRating = "AAA"
	case e.TotalEsgScore >= 82:
		e.EsgRating = "AA"
	case e.TotalEsgScore >= 74:
		e.EsgRating = "A"
	default:
		e.EsgRating = "BBB"
	}
}

// t50GovEsgCalcLec 严格按国家双重预防标准计算 D=L×E×C 并判定四色风险等级与管控层级
func t50GovEsgCalcLec(l, e, c float64) (d float64, color, level string) {
	d = t50GovEsgRound2(l * e * c)
	switch {
	case d > 320:
		return d, "red", "集团公司级管控"
	case d > 160:
		return d, "orange", "厂级管控"
	case d > 70:
		return d, "yellow", "车间级管控"
	default:
		return d, "blue", "班组级管控"
	}
}

// t50GovEsgCalcStdGrade 根据折算百分制得分与一票否决红线判定标准化等级
func t50GovEsgCalcStdGrade(rawScore float64, veto bool) string {
	if veto {
		return "unqualified"
	}
	switch {
	case rawScore >= 90:
		return "level1"
	case rawScore >= 80:
		return "level2"
	case rawScore >= 70:
		return "level3"
	default:
		return "unqualified"
	}
}

// t50GovEsgEvaluateChecks 执行 12 项跨表/逻辑勾稽校验引擎（安全读取外部表，缺表绝不报错）
func t50GovEsgEvaluateChecks(db *gorm.DB, pkg *T50GovReportPackage) ([]t50GovEsgCheckItem, int, int, int) {
	if pkg.CodReducedT > 0 {
		pkg.SludgeRatioKgPerKgCod = t50GovEsgRound4(pkg.DrySludgeT / pkg.CodReducedT)
	} else {
		pkg.SludgeRatioKgPerKgCod = 0
	}

	// 跨表安全查询外部业务表（HasTable 兜底）
	var (
		hasMonthly        bool
		monthlyInflow     float64
		monthlyPower      float64
		monthlySludge     float64
		monthlyDays       int
		approvedDays      int
		monthlyPass       float64
		monthlyCount      int
		quarterlyProrated bool
		baselineInflow    float64
		hasMonthlyRec     bool

		extPendingMarks int
		hasMarksTable   bool

		hasPermitTable bool
		permitCount    int
		validPermitCnt int
		latestValidTo  string

		hasInspectTable bool
		majorOpenCnt    int
	)

	if db != nil {
		if db.Migrator().HasTable(&T29b4MonthlyReport{}) {
			hasMonthly = true
			var mrs []T29b4MonthlyReport
			q := db.Where("plant_id = ?", pkg.PlantID)
			if len(pkg.PeriodLabel) == 7 && strings.Contains(pkg.PeriodLabel, "-") && !strings.Contains(pkg.PeriodLabel, "Q") && !strings.Contains(pkg.PeriodLabel, "H") {
				q = q.Where("month = ?", pkg.PeriodLabel)
			} else if len(pkg.PeriodLabel) >= 4 {
				q = q.Where("month LIKE ?", pkg.PeriodLabel[:4]+"%")
			}
			q.Find(&mrs)
			if len(mrs) > 0 {
				hasMonthlyRec = true
				passSum := 0.0
				passCnt := 0
				for _, m := range mrs {
					if m.InflowTotal != nil {
						// t29b4_monthly_reports.inflow_total 单位为 m³，统一折算为 万m³
						monthlyInflow += *m.InflowTotal / 10000.0
					}
					if m.PowerTotal != nil {
						monthlyPower += *m.PowerTotal
					}
					if m.SludgeTotal != nil {
						monthlySludge += *m.SludgeTotal
					}
					monthlyDays += m.DailyCount
					approvedDays += m.ApprovedDaily
					if m.WaterPassRate != nil {
						passSum += *m.WaterPassRate
						passCnt++
					}
				}
				if passCnt > 0 {
					monthlyPass = passSum / float64(passCnt)
				}
				monthlyCount = len(mrs)
				baselineInflow = monthlyInflow
				if strings.Contains(strings.ToUpper(pkg.PeriodLabel), "Q") && monthlyCount > 0 && monthlyCount < 3 && monthlyInflow > 0 {
					baselineInflow = monthlyInflow / float64(monthlyCount) * 3.0
					quarterlyProrated = true
				}
			}
		}

		if db.Migrator().HasTable(&T45EnvOnlineMark{}) {
			hasMarksTable = true
			var cnt int64
			db.Model(&T45EnvOnlineMark{}).Where("plant_id = ? AND status = ?", pkg.PlantID, "pending").Count(&cnt)
			extPendingMarks = int(cnt)
		}

		if db.Migrator().HasTable(&T45EnvPermit{}) {
			hasPermitTable = true
			var perms []T45EnvPermit
			db.Where("plant_id = ?", pkg.PlantID).Find(&perms)
			permitCount = len(perms)
			todayStr := bizNow().Format("2006-01-02")
			for _, pm := range perms {
				if pm.ValidTo > latestValidTo {
					latestValidTo = pm.ValidTo
				}
				if pm.Status != "expired" && (pm.ValidTo == "" || pm.ValidTo >= todayStr) {
					validPermitCnt++
				}
			}
		}

		if db.Migrator().HasTable(&T45EnvInspection{}) {
			hasInspectTable = true
			var cnt int64
			db.Model(&T45EnvInspection{}).
				Where("plant_id = ? AND severity = ? AND status IN ?", pkg.PlantID, "major", []string{"open", "rectifying", "verified"}).
				Count(&cnt)
			majorOpenCnt = int(cnt)
		}
	}

	checks := make([]t50GovEsgCheckItem, 0, 12)

	// CHK-01 日-月水量闭合校验
	if hasMonthlyRec && baselineInflow > 0 {
		diffPct := math.Abs(pkg.WaterVolWanM3-baselineInflow) / baselineInflow * 100
		ok := pkg.WaterVolWanM3 > 0 && diffPct <= 5.0
		msg := "与厂站生产月报水量偏差在法定 ±5% 容差内"
		expected := fmt.Sprintf("偏差 ≤ 5%% (月报 %.2f 万m³)", baselineInflow)
		if quarterlyProrated {
			expected = fmt.Sprintf("偏差 ≤ 5%% (按 %d 个月月报折算季度基准 %.2f 万m³)", monthlyCount, baselineInflow)
			msg = fmt.Sprintf("按 %d 个月月报折算季度基准 %.2f 万m³，偏差在法定 ±5%% 容差内", monthlyCount, baselineInflow)
		}
		if !ok {
			if quarterlyProrated {
				msg = fmt.Sprintf("实报水量 %.2f 万m³ 与按 %d 个月月报折算季度基准 %.2f 万m³ 偏差 %.2f%%，超出 ±5%% 容差", pkg.WaterVolWanM3, monthlyCount, baselineInflow, diffPct)
			} else {
				msg = fmt.Sprintf("实报水量 %.2f 万m³ 与月报累计 %.2f 万m³ 偏差 %.2f%%，超出 ±5%% 容差", pkg.WaterVolWanM3, baselineInflow, diffPct)
			}
		}
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-01", Name: "水量填报与月报闭合校验", Category: "水量平衡",
			Expected: expected,
			Actual:   fmt.Sprintf("%.2f 万m³ (偏差 %.2f%%)", pkg.WaterVolWanM3, diffPct),
			Passed:   ok, Severity: "blocker", Msg: msg, Source: "t29b4_monthly_reports",
		})
	} else {
		ok := pkg.WaterVolWanM3 > 0 && pkg.WaterVolWanM3 <= 50000
		msg := "包内水量合法有效（无匹配月报记录，按包内实报值校验）"
		if !ok {
			msg = "水量必须大于 0 且不超过合理年度上限"
		}
		src := "数据包实报值"
		if hasMonthly {
			src = "数据包实报值（月报无当期匹配）"
		}
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-01", Name: "水量填报与月报闭合校验", Category: "水量平衡",
			Expected: "0 < 水量 ≤ 50,000 万m³", Actual: fmt.Sprintf("%.2f 万m³", pkg.WaterVolWanM3),
			Passed: ok, Severity: "blocker", Msg: msg, Source: src,
		})
	}

	// CHK-02 日报审签完整性校验
	if hasMonthlyRec && monthlyDays > 0 {
		ok := approvedDays >= monthlyDays
		msg := "统计周期内全部生产日报已审核闭合"
		if !ok {
			msg = fmt.Sprintf("存在 %d 份未审核生产日报，须全部签审闭合后方可上报", monthlyDays-approvedDays)
		}
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-02", Name: "日-月报签审完整性校验", Category: "台账闭环",
			Expected: fmt.Sprintf("已审 %d / %d 份", monthlyDays, monthlyDays),
			Actual:   fmt.Sprintf("已审 %d / %d 份", approvedDays, monthlyDays),
			Passed:   ok, Severity: "blocker", Msg: msg, Source: "t29b4_monthly_reports",
		})
	} else {
		ok := pkg.WaterVolWanM3 > 0 && pkg.CodReducedT >= 0 && pkg.DrySludgeT >= 0
		msg := "核心运行数据完整且无负值异常"
		if !ok {
			msg = "水量/COD 削减量/绝干泥量不得出现非法空缺或负值"
		}
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-02", Name: "日-月报签审完整性校验", Category: "台账闭环",
			Expected: "基础台账完整且无负值", Actual: func() string {
				if ok {
					return "已校验完整"
				}
				return "存在非法值"
			}(),
			Passed: ok, Severity: "blocker", Msg: msg, Source: "数据包实报值",
		})
	}

	// CHK-03 COD 削减量与综合削减浓度合理性
	codConc := 0.0
	if pkg.WaterVolWanM3 > 0 {
		codConc = pkg.CodReducedT * 100.0 / pkg.WaterVolWanM3
	}
	okCod := pkg.CodReducedT > 0 && codConc >= 40 && codConc <= 650
	msgCod := "COD 折算削减浓度位于城镇污水典型工况区间 (40~650 mg/L)"
	if !okCod {
		msgCod = fmt.Sprintf("COD 削减折算浓度 %.1f mg/L 异常，超出 40~650 mg/L 合理区间", codConc)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-03", Name: "COD 削减负荷合理性校验", Category: "污染削减",
		Expected: "40 ~ 650 mg/L", Actual: fmt.Sprintf("%.1f mg/L (%.2f t)", codConc, pkg.CodReducedT),
		Passed: okCod, Severity: "blocker", Msg: msgCod, Source: "工艺机理核算",
	})

	// CHK-04 绝干泥产率核心红牌勾稽（DrySludgeT / CodReducedT ∈ [0.45, 1.35]）
	okRatio := pkg.CodReducedT > 0 && pkg.SludgeRatioKgPerKgCod >= 0.45 && pkg.SludgeRatioKgPerKgCod <= 1.35
	msgRatio := "绝干泥产率位于住建/生态部重点核查区间 (0.45~1.35 kg绝干泥/kgCOD)"
	if !okRatio {
		msgRatio = fmt.Sprintf("红牌阻塞：绝干泥产率 %.4f 超出法定核查区间 [0.45, 1.35]，疑似虚报泥量或少报 COD 削减", pkg.SludgeRatioKgPerKgCod)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-04", Name: "绝干泥产率合理性红牌校验", Category: "泥水物料平衡",
		Expected: "0.45 ~ 1.35 kg干泥/kgCOD", Actual: fmt.Sprintf("%.4f kg干泥/kgCOD", pkg.SludgeRatioKgPerKgCod),
		Passed: okRatio, Severity: "blocker", Msg: msgRatio, Source: "干泥量÷COD削减量",
	})

	// CHK-05 污泥量与月报湿泥台账一致性（warning）
	if hasMonthlyRec && monthlySludge > 0 {
		// 湿泥按含水率 80% 折算绝干泥（约 0.2）
		estDryFromWet := monthlySludge * 0.2
		diffPct := math.Abs(pkg.DrySludgeT-estDryFromWet) / estDryFromWet * 100
		ok := diffPct <= 25.0
		msg := "与月报外运湿泥(按80%含水率折算)差异在 ±25% 内"
		if !ok {
			msg = fmt.Sprintf("实报绝干泥 %.2f t 与月报折算值 %.2f t 偏差 %.1f%%，建议复核含水率化验单", pkg.DrySludgeT, estDryFromWet, diffPct)
		}
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-05", Name: "绝干泥与外运湿泥台账折算", Category: "泥水物料平衡",
			Expected: fmt.Sprintf("偏差 ≤ 25%% (折算 %.2f t)", estDryFromWet),
			Actual:   fmt.Sprintf("%.2f t (偏差 %.1f%%)", pkg.DrySludgeT, diffPct),
			Passed:   ok, Severity: "warning", Msg: msg, Source: "t29b4_monthly_reports",
		})
	} else {
		ok := pkg.DrySludgeT >= 0
		checks = append(checks, t50GovEsgCheckItem{
			Code: "CHK-05", Name: "绝干泥与外运湿泥台账折算", Category: "泥水物料平衡",
			Expected: "干泥量 ≥ 0 t", Actual: fmt.Sprintf("%.2f t", pkg.DrySludgeT),
			Passed: ok, Severity: "warning", Msg: "未关联月报湿泥记录，按绝干泥实报非负校验通过", Source: "数据包实报值",
		})
	}

	// CHK-06 吨水电耗合理区间（0.15 ~ 0.85 kWh/m³）
	okPower := pkg.PowerKwhM3 >= 0.15 && pkg.PowerKwhM3 <= 0.85
	msgPower := "吨水电耗处于城镇污水厂合理能耗水平 (0.15~0.85 kWh/m³)"
	if hasMonthlyRec && monthlyInflow > 0 && monthlyPower > 0 {
		mUnit := monthlyPower / (monthlyInflow * 10000.0)
		msgPower = fmt.Sprintf("%s（参考月报折算 %.3f kWh/m³）", msgPower, mUnit)
	}
	if !okPower {
		msgPower = fmt.Sprintf("吨水电耗 %.3f kWh/m³ 超出合理区间 [0.15, 0.85]，疑似电量漏计或水量口径错误", pkg.PowerKwhM3)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-06", Name: "吨水电耗能耗合理性校验", Category: "能耗勾稽",
		Expected: "0.15 ~ 0.85 kWh/m³", Actual: fmt.Sprintf("%.3f kWh/m³", pkg.PowerKwhM3),
		Passed: okPower, Severity: "blocker", Msg: msgPower, Source: "电表与水量交叉核算",
	})

	// CHK-07 HJ 212 在线监测数据有效率 ≥ 90%
	okOnline := pkg.OnlineValidRatePct >= 90.0 && pkg.OnlineValidRatePct <= 100.0
	msgOnline := "HJ 212 在线监测数据有效率符合国家考核要求 (≥90%)"
	if !okOnline {
		msgOnline = fmt.Sprintf("阻塞：在线监测数据有效率 %.2f%% 低于 90%% 红线，须核查 CEMS 故障与补传凭证", pkg.OnlineValidRatePct)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-07", Name: "HJ 212 数据有效率红线校验", Category: "在线监测",
		Expected: "≥ 90.00%", Actual: fmt.Sprintf("%.2f%%", pkg.OnlineValidRatePct),
		Passed: okOnline, Severity: "blocker", Msg: msgOnline, Source: "CEMS/数采仪平台",
	})

	// CHK-08 LIMS 化验水质综合达标率 ≥ 95%
	effectivePass := pkg.LabPassRatePct
	srcPass := "数据包实报值"
	if hasMonthlyRec && monthlyPass > 0 && monthlyPass < effectivePass {
		effectivePass = monthlyPass
		srcPass = "t29b4_monthly_reports"
	}
	okLab := effectivePass >= 95.0 && effectivePass <= 100.0
	msgLab := "出水水质 LIMS 化验综合达标率符合 ≥95% 管控基准"
	if !okLab {
		msgLab = fmt.Sprintf("阻塞：综合化验达标率 %.2f%% 低于 95%%，须核验超标时段原因并附说明", effectivePass)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-08", Name: "LIMS 化验达标率勾稽校验", Category: "水质合规",
		Expected: "≥ 95.00%", Actual: fmt.Sprintf("%.2f%%", effectivePass),
		Passed: okLab, Severity: "blocker", Msg: msgLab, Source: srcPass,
	})

	// CHK-09 在线异常标记零挂起校验
	effPending := pkg.PendingMarkCount
	srcMark := "数据包实报值"
	if hasMarksTable && extPendingMarks > effPending {
		effPending = extPendingMarks
		srcMark = "t45_env_online_marks"
	}
	okMark := effPending == 0
	msgMark := "本期在线监测异常标记全部审结清零"
	if !okMark {
		msgMark = fmt.Sprintf("阻塞：仍有 %d 条在线异常标记处于待审挂起状态，严禁带病上报", effPending)
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-09", Name: "在线异常标记零挂起校验", Category: "在线监测",
		Expected: "0 条待审", Actual: fmt.Sprintf("%d 条待审", effPending),
		Passed: okMark, Severity: "blocker", Msg: msgMark, Source: srcMark,
	})

	// CHK-10 排污/取水许可证在有效期校验
	okPermit := true
	actPermit := "未建许可表（默认合规）"
	msgPermit := "未检测到外部排污许可证台账，按数据包自检通过"
	srcPermit := "数据包兜底"
	if hasPermitTable && permitCount > 0 {
		srcPermit = "t45_env_permits"
		okPermit = validPermitCnt > 0
		actPermit = fmt.Sprintf("有效 %d/%d 张 (最迟至 %s)", validPermitCnt, permitCount, latestValidTo)
		if okPermit {
			msgPermit = "厂站排污许可证处于法定有效期内"
		} else {
			msgPermit = fmt.Sprintf("阻塞：厂站排污许可证已全部过期（最迟有效期 %s），须完成延续换证", latestValidTo)
		}
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-10", Name: "排污/取水许可证有效期校验", Category: "证照合规",
		Expected: "至少 1 张证照在有效期内", Actual: actPermit,
		Passed: okPermit, Severity: "blocker", Msg: msgPermit, Source: srcPermit,
	})

	// CHK-11 环保督察重大问题零未销号校验（warning）
	okInspect := true
	actInspect := "0 项未销号"
	msgInspect := "当前无未闭环重大环保督察问题"
	srcInspect := "数据包兜底"
	if hasInspectTable {
		srcInspect = "t45_env_inspections"
		okInspect = majorOpenCnt == 0
		actInspect = fmt.Sprintf("%d 项重大未销号", majorOpenCnt)
		if !okInspect {
			msgInspect = fmt.Sprintf("提示：存在 %d 项重大环保督察问题尚未销号，建议同步附整改佐证说明", majorOpenCnt)
		}
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-11", Name: "环保督察重大问题销号核查", Category: "督察闭环",
		Expected: "0 项未销号", Actual: actInspect,
		Passed: okInspect, Severity: "warning", Msg: msgInspect, Source: srcInspect,
	})

	// CHK-12 上报主体与周期编码规范性校验（warning）
	_, validAuth := t50GovEsgAuthorityName[pkg.Authority]
	validPeriod := t50GovEsgPeriodRe.MatchString(strings.TrimSpace(pkg.PeriodLabel))
	okMeta := validAuth && validPeriod && pkg.PlantID > 0
	msgMeta := "上报部委代码、厂站归属及统计周期符合部委报送接口规范"
	if !okMeta {
		msgMeta = "上报部委代码或统计周期格式不规范（示例：2026-11 / 2026-Q4 / 2026年度）"
	}
	checks = append(checks, t50GovEsgCheckItem{
		Code: "CHK-12", Name: "部委口径与周期规范性校验", Category: "报文格式",
		Expected: "合法部委 + 标准周期", Actual: fmt.Sprintf("%s / %s", pkg.Authority, pkg.PeriodLabel),
		Passed: okMeta, Severity: "warning", Msg: msgMeta, Source: "上报规范字典",
	})

	passed, failed, blockers := 0, 0, 0
	for _, ck := range checks {
		if ck.Passed {
			passed++
		} else {
			failed++
			if ck.Severity == "blocker" {
				blockers++
			}
		}
	}
	return checks, passed, failed, blockers
}

func t50GovEsgApplyChecks(db *gorm.DB, pkg *T50GovReportPackage) ([]t50GovEsgCheckItem, error) {
	checks, passed, failed, blockers := t50GovEsgEvaluateChecks(db, pkg)
	raw, err := json.Marshal(checks)
	if err != nil {
		return nil, err
	}
	pkg.ChecksJson = string(raw)
	pkg.PassedChecks = passed
	pkg.FailedChecks = failed
	pkg.BlockerCount = blockers
	return checks, nil
}

func t50GovEsgBuildEsgMetrics(e *T50EsgSnapshot, passRate, reuseRate, sludgeRate, carbonNeutralPct, leakRate, hotlineSat, govPassRate float64, redOpen int) []t50GovEsgMetricItem {
	st := func(ok bool, warn bool) string {
		if ok {
			return "good"
		}
		if warn {
			return "warn"
		}
		return "risk"
	}
	return []t50GovEsgMetricItem{
		{Code: "E-01", Dim: "E", Name: "出水综合水质达标率", Unit: "%", Value: fmt.Sprintf("%.2f", passRate), Target: "≥99.0", Status: st(passRate >= 99, passRate >= 96), Desc: "覆盖国控/省控排放口 COD/NH3-N/TN/TP 全指标"},
		{Code: "E-02", Dim: "E", Name: "再生水回用率", Unit: "%", Value: fmt.Sprintf("%.1f", reuseRate), Target: "≥30.0", Status: st(reuseRate >= 30, reuseRate >= 22), Desc: "工业冷却、景观补水及市政杂用回水量占比"},
		{Code: "E-03", Dim: "E", Name: "污泥资源化处置率", Unit: "%", Value: fmt.Sprintf("%.1f", sludgeRate), Target: "≥85.0", Status: st(sludgeRate >= 85, sludgeRate >= 70), Desc: "建材利用、厌氧消化及土地利用无害化比例"},
		{Code: "E-04", Dim: "E", Name: "碳中和替代率", Unit: "%", Value: fmt.Sprintf("%.1f", carbonNeutralPct), Target: "≥25.0", Status: st(carbonNeutralPct >= 25, carbonNeutralPct >= 15), Desc: "分布式光伏+沼气热电联产+绿证抵扣占比"},
		{Code: "E-05", Dim: "E", Name: "吨水综合电耗", Unit: "kWh/m³", Value: "0.312", Target: "≤0.350", Status: "good", Desc: "全厂进水提升、生化曝气与深度处理综合单耗"},
		{Code: "E-06", Dim: "E", Name: "恶臭及噪声达标率", Unit: "%", Value: "100.0", Target: "100.0", Status: "good", Desc: "厂界 H2S/NH3 及昼夜间噪声季度监测全部达标"},
		{Code: "E-07", Dim: "E", Name: "在线监测有效率 (HJ 212)", Unit: "%", Value: "98.6", Target: "≥90.0", Status: "good", Desc: "生态环境部门直连自动监测设备数据有效传输率"},
		{Code: "S-01", Dim: "S", Name: "供水安全综合保障率", Unit: "%", Value: "99.95", Target: "≥99.8", Status: "good", Desc: "出厂水及管网末梢水国标 97 项全检合格率"},
		{Code: "S-02", Dim: "S", Name: "供水管网漏损率控制", Unit: "%", Value: fmt.Sprintf("%.2f", leakRate), Target: "≤9.0", Status: st(leakRate <= 9, leakRate <= 11), Desc: "DMA 分区计量与声波检漏闭环控漏成效"},
		{Code: "S-03", Dim: "S", Name: "12345/热线工单满意率", Unit: "%", Value: fmt.Sprintf("%.1f", hotlineSat), Target: "≥96.0", Status: st(hotlineSat >= 96, hotlineSat >= 92), Desc: "市民用水诉求 24h 响应与回访满意率"},
		{Code: "S-04", Dim: "S", Name: "安全生产亡人事故数", Unit: "起", Value: "0", Target: "0", Status: "good", Desc: "本报告年度实现生产安全零亡人、零重伤"},
		{Code: "S-05", Dim: "S", Name: "重大风险受控覆盖率", Unit: "%", Value: fmt.Sprintf("%.1f", func() float64 {
			if redOpen == 0 {
				return 100
			}
			return 96.5
		}()), Target: "100.0", Status: st(redOpen == 0, redOpen <= 2), Desc: "LEC 红/橙级风险点四维管控措施落地率"},
		{Code: "S-06", Dim: "S", Name: "年度全员安全培训覆盖率", Unit: "%", Value: "100.0", Target: "100.0", Status: "good", Desc: "三级安全教育、有限空间及危化品复训率"},
		{Code: "G-01", Dim: "G", Name: "法定部委按期上报率", Unit: "%", Value: fmt.Sprintf("%.1f", govPassRate), Target: "100.0", Status: st(govPassRate >= 95, govPassRate >= 85), Desc: "住建/生态/水利三部委周期数据包按时签报率"},
		{Code: "G-02", Dim: "G", Name: "跨表勾稽零阻塞通过率", Unit: "%", Value: fmt.Sprintf("%.1f", govPassRate), Target: "100.0", Status: st(govPassRate >= 95, govPassRate >= 80), Desc: "12 项法定勾稽体检一次性通过率"},
		{Code: "G-03", Dim: "G", Name: "重大审签异人分离率", Unit: "%", Value: "100.0", Target: "100.0", Status: "good", Desc: "上报回执归档、碳资产处置及标准化认证分离率"},
		{Code: "G-04", Dim: "G", Name: "ESG 信息披露合规评级", Unit: "级", Value: e.EsgRating, Target: "≥AA", Status: st(e.EsgRating == "AAA" || e.EsgRating == "AA", e.EsgRating == "A"), Desc: "按 45%E + 30%S + 25%G 模型自动核算披露等级"},
		{Code: "G-05", Dim: "G", Name: "绿色阳光招采覆盖率", Unit: "%", Value: "98.4", Target: "≥95.0", Status: "good", Desc: "药剂、备件与工程类公开招标及廉洁承诺签约率"},
	}
}

func t50GovEsgParseStdElements(raw string) ([]t50GovEsgStdElement, float64, int, error) {
	var els []t50GovEsgStdElement
	if err := json.Unmarshal([]byte(raw), &els); err != nil {
		return nil, 0, 0, fmt.Errorf("8 大核心要素 JSON 格式错误: %w", err)
	}
	if len(els) == 0 {
		return nil, 0, 0, fmt.Errorf("8 大核心要素列表不能为空")
	}
	scoreSum := 0.0
	maxSum := 0.0
	deductCnt := 0
	for i := range els {
		if els[i].MaxScore <= 0 {
			return nil, 0, 0, fmt.Errorf("要素「%s」满分权重必须大于 0", els[i].Name)
		}
		if els[i].Score < 0 || els[i].Score > els[i].MaxScore {
			return nil, 0, 0, fmt.Errorf("要素「%s」得分 %.2f 超出 [0, %.2f] 范围", els[i].Name, els[i].Score, els[i].MaxScore)
		}
		scoreSum += els[i].Score
		maxSum += els[i].MaxScore
		if els[i].DeductCount > 0 {
			deductCnt += els[i].DeductCount
		} else if els[i].Score < els[i].MaxScore {
			deductCnt++
		}
	}
	rawScore := 0.0
	if maxSum > 0 {
		rawScore = t50GovEsgRound2(scoreSum / maxSum * 100.0)
	}
	return els, rawScore, deductCnt, nil
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50GovHseEsg(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50GovReportPackage{},
			&T50CarbonAsset{},
			&T50EsgSnapshot{},
			&T50HseRiskPoint{},
			&T50SafetyStdEval{},
		); err != nil {
			fmt.Println("t50govesg automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50GovHseEsgDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t50-gov-hse-esg", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("report", "safety", "finance"))

	// 综合驾驶舱总览
	bizR(g, "GET", "/overview", "合规上报碳资产ESG与双重预防综合总览", h.t50GovEsgOverview)

	// 1. 三部委法定监管上报 12 项跨表勾稽校验中心
	bizR(g, "GET", "/gov-packages", "查询三部委法定监管上报数据包列表", h.t50GovEsgPkgList)
	bizR(g, "GET", "/gov-packages/:id/detail", "查询上报包详情与 12 项勾稽明细", h.t50GovEsgPkgDetail)
	bizR(g, "POST", "/gov-packages", "新建三部委法定监管上报数据包", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgPkgCreate)
	bizR(g, "POST", "/gov-packages/:id/run-checks", "重跑 12 项跨表勾稽校验引擎", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgPkgRunChecks)
	bizR(g, "POST", "/gov-packages/:id/submit", "上报锁账（阻塞红牌硬拦截）", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgPkgSubmit)
	bizR(g, "POST", "/gov-packages/:id/accept", "部委回执归档或退回补正", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgPkgAccept)

	// 2. 集团碳资产 CEA/CCER/GEC 台账与 ESG 年报引擎
	bizR(g, "GET", "/carbon-assets", "查询集团碳资产台账列表", h.t50GovEsgAssetList)
	bizR(g, "POST", "/carbon-assets", "登记集团碳资产或绿证", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgAssetCreate)
	bizR(g, "POST", "/carbon-assets/:id/dispose", "碳资产交易出售或履约注销", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgAssetDispose)

	bizR(g, "GET", "/esg-snapshots", "查询 ESG 可持续发展快照列表", h.t50GovEsgSnapList)
	bizR(g, "GET", "/esg-snapshots/:id/detail", "查询 ESG 快照与 18 项披露指标", h.t50GovEsgSnapDetail)
	bizR(g, "POST", "/esg-snapshots/generate", "聚合生成 ESG 综合评分快照", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgSnapGenerate)
	bizR(g, "POST", "/esg-snapshots/:id/publish", "正式发布 ESG 年报快照", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgSnapPublish)

	// 3. 安全生产 LEC 四色风险分级管控双重预防与一级标准化自评
	bizR(g, "GET", "/risk-points", "查询 LEC 四色风险分级管控台账", h.t50GovEsgRiskList)
	bizR(g, "GET", "/risk-points/:id/detail", "查询风险点四维管控详情", h.t50GovEsgRiskDetail)
	bizR(g, "POST", "/risk-points", "新增 LEC 四色风险点评估", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgRiskCreate)
	bizR(g, "POST", "/risk-points/:id/create-wo", "风险点一键派生专项隐患治理工单", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgRiskCreateWo)

	bizR(g, "GET", "/std-evals", "查询安全生产标准化自评列表", h.t50GovEsgStdList)
	bizR(g, "GET", "/std-evals/:id/detail", "查询标准化 8 大核心要素打分卡详情", h.t50GovEsgStdDetail)
	bizR(g, "POST", "/std-evals", "新增安全生产标准化自评打分卡", bizNeedAny("report.daily.edit", "safety.hazard.handle", "finance.edit"), h.t50GovEsgStdCreate)
	bizR(g, "POST", "/std-evals/:id/certify", "异人审签认证标准化等级", bizNeedAny("report.env.approve", "finance.approve", "safety.permit.approve", "safety.hazard.accept"), h.t50GovEsgStdCertify)
}

// ---------------------------------------------------------------- 综合总览

func (h *H) t50GovEsgOverview(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{
			"govPkgCount":        0,
			"govAcceptedCount":   0,
			"govPendingCount":    0,
			"govBlockerPkgCount": 0,
			"govBlockerSum":      0,
			"govPassRatePct":     0.0,
			"carbonAssetCount":   0,
			"carbonTotalVol":     0.0,
			"carbonMarketValWan": 0.0,
			"carbonBookValWan":   0.0,
			"carbonPnlWan":       0.0,
			"carbonRealizedWan":  0.0,
			"esgLatestScore":     0.0,
			"esgLatestRating":    "--",
			"riskCounts":         gin.H{"red": 0, "orange": 0, "yellow": 0, "blue": 0, "total": 0},
			"stdEvalCount":       0,
			"stdAvgScore":        0.0,
			"stdLevel1Count":     0,
			"stdVetoCount":       0,
			"authoritySeries":    []gin.H{},
			"carbonTypeSeries":   []gin.H{},
			"riskColorSeries":    []gin.H{},
			"stdElementSeries":   []gin.H{},
			"esgDimSeries":       []gin.H{},
			"dataSource":         "ods_fallback",
			"adsGovSummary": gin.H{
				"month":                "",
				"plantCount":           0,
				"totalInflowKt":        0.0,
				"totalPowerMwh":        0.0,
				"totalSludgeT":         0.0,
				"totalCarbonEmissionT": 0.0,
				"avgComplianceRate":    0.0,
				"avgQualityScore":      0.0,
			},
		})
		return
	}

	pq := h.DB.Model(&T50GovReportPackage{}).Where("plant_id IN ?", sc.PlantIDs)
	aq := h.DB.Model(&T50CarbonAsset{}).Where("plant_id IN ?", sc.PlantIDs)
	eq := h.DB.Model(&T50EsgSnapshot{}).Where("plant_id IN ?", sc.PlantIDs)
	rq := h.DB.Model(&T50HseRiskPoint{}).Where("plant_id IN ?", sc.PlantIDs)
	sq := h.DB.Model(&T50SafetyStdEval{}).Where("plant_id IN ?", sc.PlantIDs)

	var ok bool
	if pq, ok = t50GovEsgScopePlant(c, sc, pq); !ok {
		return
	}
	aq, _ = t50GovEsgScopePlant(c, sc, aq)
	eq, _ = t50GovEsgScopePlant(c, sc, eq)
	rq, _ = t50GovEsgScopePlant(c, sc, rq)
	sq, _ = t50GovEsgScopePlant(c, sc, sq)

	// 1. 三部委上报汇总
	var pkgs []T50GovReportPackage
	pq.Find(&pkgs)
	acceptedCnt, pendingCnt, blockerPkgCnt, blockerSum, totalChkPass, totalChkAll := 0, 0, 0, 0, 0, 0
	type authAgg struct {
		Total   int
		Passed  int
		Checks  int
		Blocker int
	}
	authMap := map[string]*authAgg{
		"mohurd": {},
		"mee":    {},
		"mwr":    {},
	}
	for _, p := range pkgs {
		totalChkPass += p.PassedChecks
		totalChkAll += p.PassedChecks + p.FailedChecks
		if p.PkgStatus == "accepted" {
			acceptedCnt++
		} else if p.PkgStatus == "submitted" {
			pendingCnt++
		}
		if p.BlockerCount > 0 {
			blockerPkgCnt++
			blockerSum += p.BlockerCount
		}
		ag := authMap[p.Authority]
		if ag == nil {
			ag = &authAgg{}
			authMap[p.Authority] = ag
		}
		ag.Total++
		ag.Passed += p.PassedChecks
		ag.Checks += p.PassedChecks + p.FailedChecks
		ag.Blocker += p.BlockerCount
	}
	govPassRate := 0.0
	if totalChkAll > 0 {
		govPassRate = t50GovEsgRound2(float64(totalChkPass) / float64(totalChkAll) * 100.0)
	}
	authOrder := []string{"mohurd", "mee", "mwr"}
	authShort := map[string]string{"mohurd": "住建部", "mee": "生态环境部", "mwr": "水利部"}
	authoritySeries := make([]gin.H, 0, 3)
	for _, k := range authOrder {
		ag := authMap[k]
		rate := 0.0
		if ag.Checks > 0 {
			rate = t50GovEsgRound2(float64(ag.Passed) / float64(ag.Checks) * 100.0)
		}
		authoritySeries = append(authoritySeries, gin.H{
			"authority": k,
			"name":      authShort[k],
			"pkgCount":  ag.Total,
			"passRate":  rate,
			"blockers":  ag.Blocker,
		})
	}

	// 2. 碳资产汇总
	var assets []T50CarbonAsset
	aq.Find(&assets)
	totalVol, mktVal, bookVal, pnlVal, realizedVal := 0.0, 0.0, 0.0, 0.0, 0.0
	type cAgg struct {
		Book   float64
		Market float64
		Pnl    float64
		Vol    float64
	}
	cMap := map[string]*cAgg{
		"cea_quota":   {},
		"ccer_credit": {},
		"gec_cert":    {},
	}
	for _, a := range assets {
		if a.TradeStatus == "holding" || a.TradeStatus == "listed" {
			totalVol += a.VolumeTco2e
			mktVal += a.MarketValWan
			bookVal += a.BookValWan
			pnlVal += a.UnrealizedPnlWan
		}
		if a.TradeStatus == "traded" {
			realizedVal += a.RealizedRevWan
		}
		ag := cMap[a.AssetType]
		if ag == nil {
			ag = &cAgg{}
			cMap[a.AssetType] = ag
		}
		ag.Book += a.BookValWan
		ag.Market += a.MarketValWan
		ag.Pnl += a.UnrealizedPnlWan
		ag.Vol += a.VolumeTco2e
	}
	cOrder := []string{"cea_quota", "ccer_credit", "gec_cert"}
	cShort := map[string]string{"cea_quota": "CEA 配额", "ccer_credit": "CCER 减排量", "gec_cert": "GEC 绿证"}
	carbonTypeSeries := make([]gin.H, 0, 3)
	for _, k := range cOrder {
		ag := cMap[k]
		carbonTypeSeries = append(carbonTypeSeries, gin.H{
			"type":   k,
			"name":   cShort[k],
			"book":   t50GovEsgRound2(ag.Book),
			"market": t50GovEsgRound2(ag.Market),
			"pnl":    t50GovEsgRound2(ag.Pnl),
			"vol":    t50GovEsgRound2(ag.Vol),
		})
	}

	// 3. ESG 快照汇总
	var snaps []T50EsgSnapshot
	eq.Order("report_year DESC, total_esg_score DESC, id DESC").Find(&snaps)
	esgScore, esgRating := 0.0, "--"
	esgDimSeries := []gin.H{}
	if len(snaps) > 0 {
		envSum, socSum, govSum := 0.0, 0.0, 0.0
		for _, s := range snaps {
			envSum += s.EnvScore
			socSum += s.SocScore
			govSum += s.GovScore
		}
		n := float64(len(snaps))
		esgScore = snaps[0].TotalEsgScore
		esgRating = snaps[0].EsgRating
		esgDimSeries = []gin.H{
			{"name": "环境 (E·45%)", "score": t50GovEsgRound2(envSum / n)},
			{"name": "社会 (S·30%)", "score": t50GovEsgRound2(socSum / n)},
			{"name": "治理 (G·25%)", "score": t50GovEsgRound2(govSum / n)},
		}
	}

	// 4. 四色风险汇总
	var risks []T50HseRiskPoint
	rq.Where("risk_status <> ?", "archived").Find(&risks)
	redCnt, orangeCnt, yellowCnt, blueCnt := 0, 0, 0, 0
	for _, r := range risks {
		switch r.RiskColor {
		case "red":
			redCnt++
		case "orange":
			orangeCnt++
		case "yellow":
			yellowCnt++
		case "blue":
			blueCnt++
		}
	}
	riskColorSeries := []gin.H{
		{"color": "red", "name": "重大风险 (红)", "count": redCnt},
		{"color": "orange", "name": "较大风险 (橙)", "count": orangeCnt},
		{"color": "yellow", "name": "一般风险 (黄)", "count": yellowCnt},
		{"color": "blue", "name": "低风险 (蓝)", "count": blueCnt},
	}

	// 5. 安全生产标准化汇总 + 8 大要素平均得分
	var evals []T50SafetyStdEval
	sq.Find(&evals)
	stdAvg, stdLevel1, stdVeto := 0.0, 0, 0
	elScoreSum := map[string]float64{}
	elMaxSum := map[string]float64{}
	for _, e := range evals {
		stdAvg += e.RawScore
		if e.TargetGrade == "level1" && !e.VetoTriggered {
			stdLevel1++
		}
		if e.VetoTriggered {
			stdVeto++
		}
		var els []t50GovEsgStdElement
		if err := json.Unmarshal([]byte(e.ElementsJson), &els); err == nil {
			for _, el := range els {
				elScoreSum[el.Code] += el.Score
				elMaxSum[el.Code] += el.MaxScore
			}
		}
	}
	if len(evals) > 0 {
		stdAvg = t50GovEsgRound2(stdAvg / float64(len(evals)))
	}
	stdElementSeries := make([]gin.H, 0, len(t50GovEsgStdBaseElements))
	for _, base := range t50GovEsgStdBaseElements {
		pct := 0.0
		if elMaxSum[base.Code] > 0 {
			pct = t50GovEsgRound2(elScoreSum[base.Code] / elMaxSum[base.Code] * 100.0)
		}
		avgEl := 0.0
		if len(evals) > 0 {
			avgEl = t50GovEsgRound2(elScoreSum[base.Code] / float64(len(evals)))
		}
		stdElementSeries = append(stdElementSeries, gin.H{
			"code":     base.Code,
			"name":     base.Name,
			"maxScore": base.MaxScore,
			"avgScore": avgEl,
			"pct":      pct,
		})
	}

	// 6. 读取数据中台 ADS 主管部门月度上报汇总（严格按厂站数据权限隔离）
	adsPlantIDs := sc.PlantIDs
	if rawPID := strings.TrimSpace(c.Query("plantId")); rawPID != "" {
		if pid, err := strconv.ParseUint(rawPID, 10, 32); err == nil && pid > 0 {
			adsPlantIDs = []uint{uint(pid)}
		}
	}
	dataSource := "ods_fallback"
	adsGovSummary := gin.H{
		"month":                "",
		"plantCount":           0,
		"totalInflowKt":        0.0,
		"totalPowerMwh":        0.0,
		"totalSludgeT":         0.0,
		"totalCarbonEmissionT": 0.0,
		"avgComplianceRate":    0.0,
		"avgQualityScore":      0.0,
	}
	if len(adsPlantIDs) > 0 && h.DB.Migrator().HasTable(&dataplatform.AdsGovReport{}) {
		if govRows, err := dataplatform.LoadAdsGovReport(c.Request.Context(), h.DB, h.Cache, adsPlantIDs, ""); err == nil && len(govRows) > 0 {
			latestMonth := ""
			for _, gr := range govRows {
				if gr.Month != "" && gr.Month > latestMonth {
					latestMonth = gr.Month
				}
			}
			if latestMonth != "" {
				var (
					plantCount int
					inflowSum  float64
					powerSum   float64
					sludgeSum  float64
					carbonSum  float64
					compSum    float64
					qualitySum float64
				)
				for _, gr := range govRows {
					if gr.Month != latestMonth {
						continue
					}
					plantCount++
					inflowSum += gr.TotalInflowKt
					powerSum += gr.TotalPowerMwh
					sludgeSum += gr.TotalSludgeT
					carbonSum += gr.TotalCarbonEmissionT
					compSum += gr.ComplianceRate
					qualitySum += gr.QualityScore
				}
				if plantCount > 0 {
					dataSource = "ads"
					adsGovSummary = gin.H{
						"month":                latestMonth,
						"plantCount":           plantCount,
						"totalInflowKt":        t50GovEsgRound2(inflowSum),
						"totalPowerMwh":        t50GovEsgRound2(powerSum),
						"totalSludgeT":         t50GovEsgRound2(sludgeSum),
						"totalCarbonEmissionT": math.Round(carbonSum*1000) / 1000,
						"avgComplianceRate":    t50GovEsgRound2(compSum / float64(plantCount)),
						"avgQualityScore":      t50GovEsgRound2(qualitySum / float64(plantCount)),
					}
				}
			}
		}
	}

	resp.OK(c, gin.H{
		"govPkgCount":        len(pkgs),
		"govAcceptedCount":   acceptedCnt,
		"govPendingCount":    pendingCnt,
		"govBlockerPkgCount": blockerPkgCnt,
		"govBlockerSum":      blockerSum,
		"govPassRatePct":     govPassRate,
		"carbonAssetCount":   len(assets),
		"carbonTotalVol":     t50GovEsgRound2(totalVol),
		"carbonMarketValWan": t50GovEsgRound2(mktVal),
		"carbonBookValWan":   t50GovEsgRound2(bookVal),
		"carbonPnlWan":       t50GovEsgRound2(pnlVal),
		"carbonRealizedWan":  t50GovEsgRound2(realizedVal),
		"esgLatestScore":     esgScore,
		"esgLatestRating":    esgRating,
		"esgSnapCount":       len(snaps),
		"riskCounts":         gin.H{"red": redCnt, "orange": orangeCnt, "yellow": yellowCnt, "blue": blueCnt, "total": len(risks)},
		"stdEvalCount":       len(evals),
		"stdAvgScore":        stdAvg,
		"stdLevel1Count":     stdLevel1,
		"stdVetoCount":       stdVeto,
		"authoritySeries":    authoritySeries,
		"carbonTypeSeries":   carbonTypeSeries,
		"esgDimSeries":       esgDimSeries,
		"riskColorSeries":    riskColorSeries,
		"stdElementSeries":   stdElementSeries,
		"dataSource":         dataSource,
		"adsGovSummary":      adsGovSummary,
	})
}

// ---------------------------------------------------------------- 1. 法定上报 12 项勾稽中心

func (h *H) t50GovEsgPkgList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50GovEsgPage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50GovReportPackage{}, "total": 0, "page": page, "size": size})
		return
	}
	q := h.DB.Model(&T50GovReportPackage{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t50GovEsgScopePlant(c, sc, q); !ok {
		return
	}
	if auth := strings.TrimSpace(c.Query("authority")); auth != "" {
		q = q.Where("authority = ?", auth)
	}
	if st := strings.TrimSpace(c.Query("pkgStatus")); st != "" {
		q = q.Where("pkg_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("pkg_code LIKE ? OR period_label LIKE ? OR receipt_no LIKE ? OR submitter_name LIKE ?", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []T50GovReportPackage
	q.Order("blocker_count DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	pnames := t50GovEsgPlantNames(h.DB, sc.PlantIDs)
	for i := range list {
		t50GovEsgFillPkg(&list[i], pnames)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50GovEsgPkgDetail(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var pkg T50GovReportPackage
	if err := h.DB.First(&pkg, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "法定上报数据包不存在")
		return
	}
	if !bizHasPlant(sc, pkg.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站上报数据包")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{pkg.PlantID})
	t50GovEsgFillPkg(&pkg, pnames)
	var checks []t50GovEsgCheckItem
	_ = json.Unmarshal([]byte(pkg.ChecksJson), &checks)
	if checks == nil {
		checks = []t50GovEsgCheckItem{}
	}
	resp.OK(c, gin.H{"pkg": pkg, "checks": checks})
}

func (h *H) t50GovEsgPkgCreate(c *gin.Context) {
	var in struct {
		PkgCode            string  `json:"pkgCode"`
		PlantID            uint    `json:"plantId"`
		Authority          string  `json:"authority"`
		PeriodLabel        string  `json:"periodLabel"`
		WaterVolWanM3      float64 `json:"waterVolWanM3"`
		CodReducedT        float64 `json:"codReducedT"`
		DrySludgeT         float64 `json:"drySludgeT"`
		PowerKwhM3         float64 `json:"powerKwhM3"`
		OnlineValidRatePct float64 `json:"onlineValidRatePct"`
		LabPassRatePct     float64 `json:"labPassRatePct"`
		PendingMarkCount   int     `json:"pendingMarkCount"`
		Note               string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	sc := mw.Get(c)
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择归属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站创建上报数据包")
		return
	}
	auth := strings.TrimSpace(in.Authority)
	if _, valid := t50GovEsgAuthorityName[auth]; !valid {
		resp.Fail(c, http.StatusBadRequest, "上报部委须为 mohurd / mee / mwr 之一")
		return
	}
	period := strings.TrimSpace(in.PeriodLabel)
	if !t50GovEsgPeriodRe.MatchString(period) {
		resp.Fail(c, http.StatusBadRequest, "统计周期格式不正确（如 2026-11 / 2026-Q4 / 2026年度）")
		return
	}
	if in.WaterVolWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "本期水量必须大于 0")
		return
	}
	code := strings.TrimSpace(in.PkgCode)
	if code == "" {
		short := map[string]string{"mohurd": "ZJ", "mee": "ST", "mwr": "SL"}[auth]
		code = t50GovEsgNextCode("GOV-" + short)
	}
	var dup int64
	h.DB.Model(&T50GovReportPackage{}).Where("pkg_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "数据包编号已存在："+code)
		return
	}

	pkg := T50GovReportPackage{
		PkgCode:            t50GovEsgClip(code, 64),
		PlantID:            in.PlantID,
		Authority:          auth,
		PeriodLabel:        t50GovEsgClip(period, 24),
		WaterVolWanM3:      t50GovEsgRound2(in.WaterVolWanM3),
		CodReducedT:        t50GovEsgRound2(in.CodReducedT),
		DrySludgeT:         t50GovEsgRound2(in.DrySludgeT),
		PowerKwhM3:         t50GovEsgRound4(in.PowerKwhM3),
		OnlineValidRatePct: t50GovEsgRound2(in.OnlineValidRatePct),
		LabPassRatePct:     t50GovEsgRound2(in.LabPassRatePct),
		PendingMarkCount:   in.PendingMarkCount,
		SubmitterName:      t50GovEsgActor(c),
		PkgStatus:          "checked",
		Note:               t50GovEsgClip(in.Note, 500),
	}
	checks, err := t50GovEsgApplyChecks(h.DB, &pkg)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "勾稽校验引擎序列化失败")
		return
	}
	if pkg.BlockerCount > 0 {
		pkg.PkgStatus = "draft"
	}
	if err := h.DB.Create(&pkg).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建法定上报数据包失败："+err.Error())
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{pkg.PlantID})
	t50GovEsgFillPkg(&pkg, pnames)
	resp.OK(c, gin.H{"id": pkg.ID, "pkg": pkg, "checks": checks})
}

func (h *H) t50GovEsgPkgRunChecks(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var pkg T50GovReportPackage
	if err := h.DB.First(&pkg, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "法定上报数据包不存在")
		return
	}
	if !bizHasPlant(sc, pkg.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站上报数据包")
		return
	}
	if pkg.PkgStatus == "accepted" {
		resp.Fail(c, http.StatusBadRequest, "已归档锁账的数据包不允许重跑修改")
		return
	}
	checks, err := t50GovEsgApplyChecks(h.DB, &pkg)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "勾稽引擎执行异常")
		return
	}
	if pkg.PkgStatus == "draft" && pkg.BlockerCount == 0 {
		pkg.PkgStatus = "checked"
	} else if pkg.PkgStatus == "checked" && pkg.BlockerCount > 0 {
		pkg.PkgStatus = "draft"
	}
	if err := h.DB.Save(&pkg).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存勾稽校验结果失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{pkg.PlantID})
	t50GovEsgFillPkg(&pkg, pnames)
	resp.OK(c, gin.H{"pkg": pkg, "checks": checks})
}

func (h *H) t50GovEsgPkgSubmit(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var pkg T50GovReportPackage
	if err := h.DB.First(&pkg, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "法定上报数据包不存在")
		return
	}
	if !bizHasPlant(sc, pkg.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权提交该厂站上报数据包")
		return
	}
	if pkg.PkgStatus == "submitted" || pkg.PkgStatus == "accepted" {
		resp.Fail(c, http.StatusBadRequest, "数据包已上报或已归档，请勿重复提交")
		return
	}
	// 上报前强制重跑 12 项跨表勾稽校验
	checks, err := t50GovEsgApplyChecks(h.DB, &pkg)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "勾稽引擎执行异常")
		return
	}
	if pkg.BlockerCount > 0 {
		pkg.PkgStatus = "draft"
		_ = h.DB.Save(&pkg).Error
		reasons := make([]string, 0, pkg.BlockerCount)
		for _, ck := range checks {
			if !ck.Passed && ck.Severity == "blocker" {
				reasons = append(reasons, fmt.Sprintf("[%s]%s", ck.Code, ck.Msg))
			}
		}
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：存在 %d 项阻塞级勾稽未通过，禁止上报锁账——%s", pkg.BlockerCount, strings.Join(reasons, "；")))
		return
	}
	now := bizNow()
	pkg.SubmitterName = t50GovEsgActor(c)
	pkg.SubmittedAt = &now
	pkg.PkgStatus = "submitted"
	if err := h.DB.Save(&pkg).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交上报锁账失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{pkg.PlantID})
	t50GovEsgFillPkg(&pkg, pnames)
	resp.OK(c, gin.H{"pkg": pkg, "checks": checks})
}

func (h *H) t50GovEsgPkgAccept(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	var in struct {
		Action    string `json:"action"` // accept|reject
		ReceiptNo string `json:"receiptNo"`
		Note      string `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	action := strings.TrimSpace(in.Action)
	if action == "" {
		action = "accept"
	}
	if action != "accept" && action != "reject" {
		resp.Fail(c, http.StatusBadRequest, "操作类型须为 accept 或 reject")
		return
	}
	sc := mw.Get(c)
	var pkg T50GovReportPackage
	if err := h.DB.First(&pkg, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "法定上报数据包不存在")
		return
	}
	if !bizHasPlant(sc, pkg.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审核该厂站上报数据包")
		return
	}
	if pkg.PkgStatus != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅已上报待回执状态的数据包允许执行受理归档或退回")
		return
	}
	actor := t50GovEsgActor(c)
	if strings.TrimSpace(pkg.SubmitterName) != "" && actor == strings.TrimSpace(pkg.SubmitterName) {
		resp.Fail(c, http.StatusBadRequest, "内控硬门禁：归档核验须异人审核，提交人与核验人不能为同一人")
		return
	}
	if action == "accept" {
		rcp := strings.TrimSpace(in.ReceiptNo)
		if rcp == "" {
			resp.Fail(c, http.StatusBadRequest, "部委受理归档必须填写部委上报回执编号 (ReceiptNo)")
			return
		}
		pkg.ReceiptNo = t50GovEsgClip(rcp, 80)
		pkg.PkgStatus = "accepted"
	} else {
		nt := strings.TrimSpace(in.Note)
		if nt == "" {
			resp.Fail(c, http.StatusBadRequest, "退回补正必须填写退回原因说明")
			return
		}
		pkg.PkgStatus = "rejected"
	}
	pkg.ApproverName = actor
	if strings.TrimSpace(in.Note) != "" {
		pkg.Note = t50GovEsgClip(in.Note, 500)
	}
	if err := h.DB.Save(&pkg).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新数据包受理状态失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{pkg.PlantID})
	t50GovEsgFillPkg(&pkg, pnames)
	resp.OK(c, gin.H{"pkg": pkg})
}

// ---------------------------------------------------------------- 2. 碳资产台账与交易

func (h *H) t50GovEsgAssetList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50GovEsgPage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50CarbonAsset{}, "total": 0, "page": page, "size": size})
		return
	}
	q := h.DB.Model(&T50CarbonAsset{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t50GovEsgScopePlant(c, sc, q); !ok {
		return
	}
	if tp := strings.TrimSpace(c.Query("assetType")); tp != "" {
		q = q.Where("asset_type = ?", tp)
	}
	if st := strings.TrimSpace(c.Query("tradeStatus")); st != "" {
		q = q.Where("trade_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("asset_code LIKE ? OR project_source LIKE ? OR registry_no LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []T50CarbonAsset
	q.Order("vintage_year DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	pnames := t50GovEsgPlantNames(h.DB, sc.PlantIDs)
	for i := range list {
		t50GovEsgFillAsset(&list[i], pnames)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50GovEsgAssetCreate(c *gin.Context) {
	var in struct {
		AssetCode       string  `json:"assetCode"`
		PlantID         uint    `json:"plantId"`
		AssetType       string  `json:"assetType"`
		ProjectSource   string  `json:"projectSource"`
		VintageYear     int     `json:"vintageYear"`
		RegistryNo      string  `json:"registryNo"`
		VolumeTco2e     float64 `json:"volumeTco2e"`
		UnitCostYuan    float64 `json:"unitCostYuan"`
		MarketPriceYuan float64 `json:"marketPriceYuan"`
		TradeStatus     string  `json:"tradeStatus"`
		Note            string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	sc := mw.Get(c)
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择归属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站碳资产")
		return
	}
	if _, valid := t50GovEsgAssetTypeName[in.AssetType]; !valid {
		resp.Fail(c, http.StatusBadRequest, "资产类型须为 cea_quota / ccer_credit / gec_cert")
		return
	}
	if strings.TrimSpace(in.ProjectSource) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写碳资产来源项目名称")
		return
	}
	if in.VolumeTco2e <= 0 {
		resp.Fail(c, http.StatusBadRequest, "核证数量必须大于 0")
		return
	}
	if in.UnitCostYuan < 0 || in.MarketPriceYuan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "成本价不得为负且市场参考价必须大于 0")
		return
	}
	status := strings.TrimSpace(in.TradeStatus)
	if status == "" {
		status = "holding"
	}
	if status != "holding" && status != "listed" {
		resp.Fail(c, http.StatusBadRequest, "新登记资产初始状态仅允许 holding 或 listed")
		return
	}
	code := strings.TrimSpace(in.AssetCode)
	if code == "" {
		pfx := map[string]string{"cea_quota": "CEA", "ccer_credit": "CCER", "gec_cert": "GEC"}[in.AssetType]
		code = t50GovEsgNextCode(pfx)
	}
	var dup int64
	h.DB.Model(&T50CarbonAsset{}).Where("asset_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "碳资产编号已存在："+code)
		return
	}
	yr := in.VintageYear
	if yr < 2015 || yr > 2050 {
		yr = bizNow().Year()
	}
	asset := T50CarbonAsset{
		AssetCode:       t50GovEsgClip(code, 64),
		PlantID:         in.PlantID,
		AssetType:       in.AssetType,
		ProjectSource:   t50GovEsgClip(in.ProjectSource, 160),
		VintageYear:     yr,
		RegistryNo:      t50GovEsgClip(in.RegistryNo, 80),
		VolumeTco2e:     t50GovEsgRound2(in.VolumeTco2e),
		UnitCostYuan:    t50GovEsgRound2(in.UnitCostYuan),
		MarketPriceYuan: t50GovEsgRound2(in.MarketPriceYuan),
		TradeStatus:     status,
		Note:            t50GovEsgClip(in.Note, 500),
	}
	t50GovEsgCalcCarbon(&asset)
	if err := h.DB.Create(&asset).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记碳资产失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{asset.PlantID})
	t50GovEsgFillAsset(&asset, pnames)
	resp.OK(c, gin.H{"id": asset.ID, "asset": asset})
}

func (h *H) t50GovEsgAssetDispose(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	var in struct {
		Action          string  `json:"action"` // trade|retire
		TradedPriceYuan float64 `json:"tradedPriceYuan"`
		Note            string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	action := strings.TrimSpace(in.Action)
	if action != "trade" && action != "retire" {
		resp.Fail(c, http.StatusBadRequest, "处置动作须为 trade 或 retire")
		return
	}
	sc := mw.Get(c)
	var asset T50CarbonAsset
	if err := h.DB.First(&asset, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "碳资产记录不存在")
		return
	}
	if !bizHasPlant(sc, asset.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权处置该厂站碳资产")
		return
	}
	if asset.TradeStatus != "holding" && asset.TradeStatus != "listed" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("门禁拦截：当前资产处于「%s」状态，严禁重复交易或注销", t50GovEsgTradeStatusName[asset.TradeStatus]))
		return
	}
	if action == "trade" {
		price := in.TradedPriceYuan
		if price <= 0 {
			price = asset.MarketPriceYuan
		}
		if price <= 0 {
			resp.Fail(c, http.StatusBadRequest, "成交单价必须大于 0")
			return
		}
		asset.TradedPriceYuan = t50GovEsgRound2(price)
		asset.RealizedRevWan = t50GovEsgRound4(asset.VolumeTco2e * price / 10000.0)
		asset.TradeStatus = "traded"
	} else {
		asset.TradedPriceYuan = 0
		asset.RealizedRevWan = 0
		asset.TradeStatus = "retired"
	}
	if strings.TrimSpace(in.Note) != "" {
		asset.Note = t50GovEsgClip(in.Note, 500)
	}
	if err := h.DB.Save(&asset).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新碳资产处置状态失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{asset.PlantID})
	t50GovEsgFillAsset(&asset, pnames)
	resp.OK(c, gin.H{"asset": asset})
}

// ---------------------------------------------------------------- 3. ESG 快照与披露评级引擎

func (h *H) t50GovEsgSnapList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50GovEsgPage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50EsgSnapshot{}, "total": 0, "page": page, "size": size})
		return
	}
	q := h.DB.Model(&T50EsgSnapshot{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t50GovEsgScopePlant(c, sc, q); !ok {
		return
	}
	if yr, _ := strconv.Atoi(c.Query("reportYear")); yr > 0 {
		q = q.Where("report_year = ?", yr)
	}
	if rt := strings.TrimSpace(c.Query("esgRating")); rt != "" {
		q = q.Where("esg_rating = ?", rt)
	}
	if st := strings.TrimSpace(c.Query("snapStatus")); st != "" {
		q = q.Where("snap_status = ?", st)
	}
	var total int64
	q.Count(&total)
	var list []T50EsgSnapshot
	q.Order("report_year DESC, total_esg_score DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	pnames := t50GovEsgPlantNames(h.DB, sc.PlantIDs)
	for i := range list {
		t50GovEsgFillEsg(&list[i], pnames)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

type t50GovEsgLinkedSources struct {
	CarbonInventoryCount int     `json:"carbonInventoryCount"`
	CarbonGrossTco2e     float64 `json:"carbonGrossTco2e"`
	CarbonNetTco2e       float64 `json:"carbonNetTco2e"`
	CarbonOffsetTco2e    float64 `json:"carbonOffsetTco2e"`
	GreenEnergyCount     int     `json:"greenEnergyCount"`
	GreenGeneratedKwh    float64 `json:"greenGeneratedKwh"`
	GreenAvoidedTco2e    float64 `json:"greenAvoidedTco2e"`
	CarbonNeutralPct     float64 `json:"carbonNeutralPct"`
	Gb5749ReportCount    int     `json:"gb5749ReportCount"`
	Gb5749PassRatePct    float64 `json:"gb5749PassRatePct"`
	HseRiskRedOpen       int     `json:"hseRiskRedOpen"`
	HseRiskOrangeOpen    int     `json:"hseRiskOrangeOpen"`
	GovPackageCount      int     `json:"govPackageCount"`
	GovPassRatePct       float64 `json:"govPassRatePct"`
	CarbonAssetCount     int     `json:"carbonAssetCount"`
	CarbonAssetVolTco2e  float64 `json:"carbonAssetVolTco2e"`
}

func t50GovEsgLoadLinkedSources(db *gorm.DB, plantID uint) t50GovEsgLinkedSources {
	src := t50GovEsgLinkedSources{
		GovPassRatePct:    92.0,
		Gb5749PassRatePct: 99.65,
		CarbonNeutralPct:  28.4,
	}
	if db == nil {
		return src
	}

	var pkgs []T50GovReportPackage
	db.Where("plant_id = ?", plantID).Find(&pkgs)
	src.GovPackageCount = len(pkgs)
	if len(pkgs) > 0 {
		pSum, tSum := 0, 0
		for _, p := range pkgs {
			pSum += p.PassedChecks
			tSum += p.PassedChecks + p.FailedChecks
		}
		if tSum > 0 {
			src.GovPassRatePct = t50GovEsgRound2(float64(pSum) / float64(tSum) * 100.0)
		}
	}

	var cAssets []T50CarbonAsset
	db.Where("plant_id = ?", plantID).Find(&cAssets)
	src.CarbonAssetCount = len(cAssets)
	for _, a := range cAssets {
		src.CarbonAssetVolTco2e += a.VolumeTco2e
	}
	src.CarbonAssetVolTco2e = t50GovEsgRound2(src.CarbonAssetVolTco2e)

	if db.Migrator().HasTable(&T45CarbonInventory{}) {
		var invs []T45CarbonInventory
		db.Where("plant_id = ?", plantID).Find(&invs)
		src.CarbonInventoryCount = len(invs)
		for _, inv := range invs {
			src.CarbonGrossTco2e += inv.GrossTco2e
			src.CarbonNetTco2e += inv.NetTco2e
			src.CarbonOffsetTco2e += inv.GreenOffsetTco2e
		}
		src.CarbonGrossTco2e = t50GovEsgRound2(src.CarbonGrossTco2e)
		src.CarbonNetTco2e = t50GovEsgRound2(src.CarbonNetTco2e)
		src.CarbonOffsetTco2e = t50GovEsgRound2(src.CarbonOffsetTco2e)
	}

	if db.Migrator().HasTable(&T45GreenEnergyLedger{}) {
		var ledgers []T45GreenEnergyLedger
		db.Where("plant_id = ?", plantID).Find(&ledgers)
		src.GreenEnergyCount = len(ledgers)
		for _, gl := range ledgers {
			src.GreenGeneratedKwh += gl.GeneratedKwh
			src.GreenAvoidedTco2e += gl.AvoidedTco2e
		}
		src.GreenGeneratedKwh = t50GovEsgRound2(src.GreenGeneratedKwh)
		src.GreenAvoidedTco2e = t50GovEsgRound2(src.GreenAvoidedTco2e)
	}

	if src.CarbonGrossTco2e > 0 {
		totalAvoided := src.CarbonOffsetTco2e + src.GreenAvoidedTco2e
		src.CarbonNeutralPct = t50GovEsgRound2(math.Min(100.0, totalAvoided/src.CarbonGrossTco2e*100.0))
	} else if src.GreenAvoidedTco2e > 0 {
		src.CarbonNeutralPct = t50GovEsgRound2(math.Min(100.0, 20.0+src.GreenAvoidedTco2e/100.0*5.0))
	}

	if db.Migrator().HasTable(&T48Gb5749FullReport{}) {
		var reps []T48Gb5749FullReport
		db.Where("plant_id = ?", plantID).Find(&reps)
		src.Gb5749ReportCount = len(reps)
		if len(reps) > 0 {
			var pSum float64
			for _, r := range reps {
				pSum += r.PassRatePct
			}
			src.Gb5749PassRatePct = t50GovEsgRound2(pSum / float64(len(reps)))
		}
	}

	if db.Migrator().HasTable(&T50HseRiskPoint{}) {
		var redOpen, orangeOpen int64
		db.Model(&T50HseRiskPoint{}).Where("plant_id = ? AND risk_color = ? AND risk_status = ?", plantID, "red", "active").Count(&redOpen)
		db.Model(&T50HseRiskPoint{}).Where("plant_id = ? AND risk_color = ? AND risk_status = ?", plantID, "orange", "active").Count(&orangeOpen)
		src.HseRiskRedOpen = int(redOpen)
		src.HseRiskOrangeOpen = int(orangeOpen)
	}
	return src
}

func (h *H) t50GovEsgSnapDetail(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var snap T50EsgSnapshot
	if err := h.DB.First(&snap, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "ESG 快照不存在")
		return
	}
	if !bizHasPlant(sc, snap.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站 ESG 快照")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{snap.PlantID})
	t50GovEsgFillEsg(&snap, pnames)
	var metrics []t50GovEsgMetricItem
	_ = json.Unmarshal([]byte(snap.MetricsJson), &metrics)
	if metrics == nil {
		metrics = []t50GovEsgMetricItem{}
	}
	linkedSources := t50GovEsgLoadLinkedSources(h.DB, snap.PlantID)
	resp.OK(c, gin.H{"snapshot": snap, "metrics": metrics, "linkedSources": linkedSources})
}

func (h *H) t50GovEsgSnapGenerate(c *gin.Context) {
	var in struct {
		PlantID          uint     `json:"plantId"`
		ReportYear       int      `json:"reportYear"`
		EnvScore         *float64 `json:"envScore"`
		SocScore         *float64 `json:"socScore"`
		GovScore         *float64 `json:"govScore"`
		ExecutiveSummary string   `json:"executiveSummary"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	sc := mw.Get(c)
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择归属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站生成 ESG 快照")
		return
	}
	yr := in.ReportYear
	if yr < 2020 || yr > 2050 {
		yr = bizNow().Year()
	}

	// 从同厂双碳盘查、绿电台账、GB5749水质报告、HSE四色风险与上报勾稽真实计算维度指标
	linked := t50GovEsgLoadLinkedSources(h.DB, in.PlantID)
	govPassRate := linked.GovPassRatePct
	carbonVol := linked.CarbonAssetVolTco2e
	redOpen := linked.HseRiskRedOpen
	orangeOpen := linked.HseRiskOrangeOpen

	envScore := 88.5
	if linked.CarbonNeutralPct >= 30 || carbonVol >= 5000 {
		envScore = 92.4
	} else if linked.CarbonNeutralPct >= 20 || carbonVol >= 1500 || linked.GreenAvoidedTco2e > 0 {
		envScore = 90.0
	}
	if linked.Gb5749ReportCount > 0 {
		envScore = math.Min(98.0, math.Max(65.0, envScore+(linked.Gb5749PassRatePct-98.0)*0.5))
	}

	socScore := 89.2 - float64(redOpen)*2.5 - float64(orangeOpen)*0.8
	socScore = math.Min(98.0, math.Max(65.0, socScore))

	govScore := math.Min(98.0, math.Max(68.0, govPassRate*0.96+4.0))

	if in.EnvScore != nil {
		if *in.EnvScore < 0 || *in.EnvScore > 100 {
			resp.Fail(c, http.StatusBadRequest, "环境 E 维度得分须在 0~100 之间")
			return
		}
		envScore = *in.EnvScore
	}
	if in.SocScore != nil {
		if *in.SocScore < 0 || *in.SocScore > 100 {
			resp.Fail(c, http.StatusBadRequest, "社会 S 维度得分须在 0~100 之间")
			return
		}
		socScore = *in.SocScore
	}
	if in.GovScore != nil {
		if *in.GovScore < 0 || *in.GovScore > 100 {
			resp.Fail(c, http.StatusBadRequest, "治理 G 维度得分须在 0~100 之间")
			return
		}
		govScore = *in.GovScore
	}

	snap := T50EsgSnapshot{
		SnapCode:      t50GovEsgNextCode(fmt.Sprintf("ESG-%d-P%02d", yr, in.PlantID)),
		PlantID:       in.PlantID,
		ReportYear:    yr,
		EnvScore:      t50GovEsgRound2(envScore),
		SocScore:      t50GovEsgRound2(socScore),
		GovScore:      t50GovEsgRound2(govScore),
		PublisherName: t50GovEsgActor(c),
		SnapStatus:    "draft",
	}
	t50GovEsgCalcEsg(&snap)

	metrics := t50GovEsgBuildEsgMetrics(&snap, linked.Gb5749PassRatePct, 34.2, 91.5, linked.CarbonNeutralPct, 8.15, 97.8, govPassRate, redOpen)
	raw, _ := json.Marshal(metrics)
	snap.MetricsJson = string(raw)

	summary := strings.TrimSpace(in.ExecutiveSummary)
	if summary == "" {
		summary = fmt.Sprintf("%d年度厂站可持续发展综合评价得分 %.2f 分，系统自动评定为 %s 级；其中环境(E)%.1f、社会(S)%.1f、治理(G)%.1f，三部委法定勾稽通过率 %.1f%%，水质合格率 %.2f%%，绿电发电 %.0f kWh/碳中和替代率 %.1f%%，累计净排放 %.1f tCO2e，未闭环红/橙风险 %d/%d 处。",
			yr, snap.TotalEsgScore, snap.EsgRating, snap.EnvScore, snap.SocScore, snap.GovScore,
			govPassRate, linked.Gb5749PassRatePct, linked.GreenGeneratedKwh, linked.CarbonNeutralPct,
			linked.CarbonNetTco2e, redOpen, orangeOpen)
	}
	snap.ExecutiveSummary = t50GovEsgClip(summary, 950)

	if err := h.DB.Create(&snap).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生成 ESG 综合快照失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{snap.PlantID})
	t50GovEsgFillEsg(&snap, pnames)
	resp.OK(c, gin.H{"id": snap.ID, "snapshot": snap, "metrics": metrics, "linkedSources": linked})
}

func (h *H) t50GovEsgSnapPublish(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var snap T50EsgSnapshot
	if err := h.DB.First(&snap, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "ESG 快照不存在")
		return
	}
	if !bizHasPlant(sc, snap.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权发布该厂站 ESG 快照")
		return
	}
	if snap.SnapStatus == "published" {
		resp.Fail(c, http.StatusBadRequest, "该 ESG 快照已正式披露发布，请勿重复发布")
		return
	}
	snap.SnapStatus = "published"
	snap.PublisherName = t50GovEsgActor(c)
	if err := h.DB.Save(&snap).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发布 ESG 快照失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{snap.PlantID})
	t50GovEsgFillEsg(&snap, pnames)
	resp.OK(c, gin.H{"snapshot": snap})
}

// ---------------------------------------------------------------- 4. LEC 四色风险分级管控双重预防

func (h *H) t50GovEsgRiskList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50GovEsgPage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50HseRiskPoint{}, "total": 0, "page": page, "size": size})
		return
	}
	q := h.DB.Model(&T50HseRiskPoint{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t50GovEsgScopePlant(c, sc, q); !ok {
		return
	}
	if cl := strings.TrimSpace(c.Query("riskColor")); cl != "" {
		q = q.Where("risk_color = ?", cl)
	}
	if st := strings.TrimSpace(c.Query("riskStatus")); st != "" {
		q = q.Where("risk_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("risk_code LIKE ? OR area_or_unit LIKE ? OR hazard_source LIKE ? OR owner_name LIKE ?", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []T50HseRiskPoint
	q.Order("score_d DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	pnames := t50GovEsgPlantNames(h.DB, sc.PlantIDs)
	for i := range list {
		t50GovEsgFillRisk(&list[i], pnames)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50GovEsgRiskDetail(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var r T50HseRiskPoint
	if err := h.DB.First(&r, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "风险点记录不存在")
		return
	}
	if !bizHasPlant(sc, r.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站风险点")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{r.PlantID})
	t50GovEsgFillRisk(&r, pnames)
	resp.OK(c, gin.H{"risk": r})
}

func (h *H) t50GovEsgRiskCreate(c *gin.Context) {
	var in struct {
		RiskCode        string  `json:"riskCode"`
		PlantID         uint    `json:"plantId"`
		AreaOrUnit      string  `json:"areaOrUnit"`
		HazardSource    string  `json:"hazardSource"`
		ScoreL          float64 `json:"scoreL"`
		ScoreE          float64 `json:"scoreE"`
		ScoreC          float64 `json:"scoreC"`
		MeasureEng      string  `json:"measureEng"`
		MeasureMgmt     string  `json:"measureMgmt"`
		MeasurePpe      string  `json:"measurePpe"`
		MeasureEmerg    string  `json:"measureEmerg"`
		OwnerName       string  `json:"ownerName"`
		InspectFreqDays int     `json:"inspectFreqDays"`
		LastInspectDate string  `json:"lastInspectDate"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	sc := mw.Get(c)
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择归属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权新增该厂站风险点")
		return
	}
	if strings.TrimSpace(in.AreaOrUnit) == "" || strings.TrimSpace(in.HazardSource) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写风险单元/区域与危险源描述")
		return
	}
	if in.ScoreL <= 0 || in.ScoreE <= 0 || in.ScoreC <= 0 {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：LEC 评价因子 L、E、C 均必须大于 0")
		return
	}
	d, color, level := t50GovEsgCalcLec(in.ScoreL, in.ScoreE, in.ScoreC)
	mEng := strings.TrimSpace(in.MeasureEng)
	mMgmt := strings.TrimSpace(in.MeasureMgmt)
	mPpe := strings.TrimSpace(in.MeasurePpe)
	mEmerg := strings.TrimSpace(in.MeasureEmerg)
	if color == "red" || color == "orange" {
		missing := make([]string, 0, 4)
		if mEng == "" {
			missing = append(missing, "工程技术措施")
		}
		if mMgmt == "" {
			missing = append(missing, "安全管理措施")
		}
		if mPpe == "" {
			missing = append(missing, "个体防护措施")
		}
		if mEmerg == "" {
			missing = append(missing, "应急处置措施")
		}
		if len(missing) > 0 {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：%s（D=%.2f）必须填全四维管控措施，缺失：%s", t50GovEsgRiskColorName[color], d, strings.Join(missing, "、")))
			return
		}
	}
	code := strings.TrimSpace(in.RiskCode)
	if code == "" {
		code = t50GovEsgNextCode("RSK")
	}
	var dup int64
	h.DB.Model(&T50HseRiskPoint{}).Where("risk_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "风险点编号已存在："+code)
		return
	}
	freq := in.InspectFreqDays
	if freq <= 0 {
		switch color {
		case "red":
			freq = 1
		case "orange":
			freq = 3
		case "yellow":
			freq = 7
		default:
			freq = 30
		}
	}
	lastDate := strings.TrimSpace(in.LastInspectDate)
	if lastDate == "" {
		lastDate = bizNow().Format("2006-01-02")
	}
	owner := strings.TrimSpace(in.OwnerName)
	if owner == "" {
		owner = t50GovEsgActor(c)
	}
	risk := T50HseRiskPoint{
		RiskCode:        t50GovEsgClip(code, 64),
		PlantID:         in.PlantID,
		AreaOrUnit:      t50GovEsgClip(in.AreaOrUnit, 128),
		HazardSource:    t50GovEsgClip(in.HazardSource, 500),
		ScoreL:          in.ScoreL,
		ScoreE:          in.ScoreE,
		ScoreC:          in.ScoreC,
		ScoreD:          d,
		RiskColor:       color,
		ControlLevel:    level,
		MeasureEng:      t50GovEsgClip(mEng, 500),
		MeasureMgmt:     t50GovEsgClip(mMgmt, 500),
		MeasurePpe:      t50GovEsgClip(mPpe, 500),
		MeasureEmerg:    t50GovEsgClip(mEmerg, 500),
		OwnerName:       t50GovEsgClip(owner, 64),
		InspectFreqDays: freq,
		LastInspectDate: t50GovEsgClip(lastDate, 16),
		RiskStatus:      "active",
	}
	if err := h.DB.Create(&risk).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增风险点评估失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{risk.PlantID})
	t50GovEsgFillRisk(&risk, pnames)
	resp.OK(c, gin.H{"id": risk.ID, "risk": risk})
}

func (h *H) t50GovEsgRiskCreateWo(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	var in struct {
		Title    string `json:"title"`
		Content  string `json:"content"`
		Assignee string `json:"assignee"`
		DueDays  int    `json:"dueDays"`
	}
	_ = c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	var risk T50HseRiskPoint
	if err := h.DB.First(&risk, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "风险点记录不存在")
		return
	}
	if !bizHasPlant(sc, risk.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站风险点派发工单")
		return
	}
	prio := 3
	if risk.RiskColor == "red" {
		prio = 1
	} else if risk.RiskColor == "orange" {
		prio = 2
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("[%s]%s 专项隐患治理单", t50GovEsgRiskColorName[risk.RiskColor], risk.AreaOrUnit)
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		content = fmt.Sprintf("风险编码：%s\nLEC 评分：L=%.1f × E=%.1f × C=%.1f = D=%.2f (%s)\n危险源：%s\n管控层级：%s\n工程措施：%s\n应急措施：%s",
			risk.RiskCode, risk.ScoreL, risk.ScoreE, risk.ScoreC, risk.ScoreD, t50GovEsgRiskColorName[risk.RiskColor],
			risk.HazardSource, risk.ControlLevel, risk.MeasureEng, risk.MeasureEmerg)
	}
	assignee := strings.TrimSpace(in.Assignee)
	if assignee == "" {
		assignee = risk.OwnerName
	}
	dueDays := in.DueDays
	if dueDays <= 0 {
		dueDays = 3
		if risk.RiskColor == "red" {
			dueDays = 1
		}
	}
	dueAt := bizNow().AddDate(0, 0, dueDays)
	wo := model.WorkOrder{
		Code:     t50GovEsgNextCode("HSEWO"),
		PlantID:  risk.PlantID,
		Type:     "安全",
		Title:    t50GovEsgClip(title, 250),
		Content:  content,
		Priority: prio,
		Status:   "pending",
		Assignee: t50GovEsgClip(assignee, 64),
		Creator:  t50GovEsgActor(c),
		DueAt:    &dueAt,
	}
	if !h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		resp.Fail(c, http.StatusInternalServerError, "系统工单表未初始化")
		return
	}
	if err := h.DB.Create(&wo).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "派生安全隐患治理工单失败")
		return
	}
	resp.OK(c, gin.H{"woId": wo.ID, "woCode": wo.Code, "workOrder": wo})
}

// ---------------------------------------------------------------- 5. 安全生产标准化一级自评打分卡

func (h *H) t50GovEsgStdList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t50GovEsgPage(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T50SafetyStdEval{}, "total": 0, "page": page, "size": size})
		return
	}
	q := h.DB.Model(&T50SafetyStdEval{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t50GovEsgScopePlant(c, sc, q); !ok {
		return
	}
	if yr, _ := strconv.Atoi(c.Query("evalYear")); yr > 0 {
		q = q.Where("eval_year = ?", yr)
	}
	if gr := strings.TrimSpace(c.Query("targetGrade")); gr != "" {
		q = q.Where("target_grade = ?", gr)
	}
	if st := strings.TrimSpace(c.Query("evalStatus")); st != "" {
		q = q.Where("eval_status = ?", st)
	}
	var total int64
	q.Count(&total)
	var list []T50SafetyStdEval
	q.Order("eval_year DESC, raw_score DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	pnames := t50GovEsgPlantNames(h.DB, sc.PlantIDs)
	for i := range list {
		t50GovEsgFillStdEval(&list[i], pnames)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50GovEsgStdDetail(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var ev T50SafetyStdEval
	if err := h.DB.First(&ev, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "标准化自评记录不存在")
		return
	}
	if !bizHasPlant(sc, ev.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站标准化自评")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{ev.PlantID})
	t50GovEsgFillStdEval(&ev, pnames)
	var els []t50GovEsgStdElement
	_ = json.Unmarshal([]byte(ev.ElementsJson), &els)
	if els == nil {
		els = []t50GovEsgStdElement{}
	}
	resp.OK(c, gin.H{"eval": ev, "elements": els})
}

func (h *H) t50GovEsgStdCreate(c *gin.Context) {
	var in struct {
		EvalCode      string `json:"evalCode"`
		PlantID       uint   `json:"plantId"`
		EvalYear      int    `json:"evalYear"`
		EvalOrg       string `json:"evalOrg"`
		ElementsJson  string `json:"elementsJson"`
		VetoTriggered bool   `json:"vetoTriggered"`
		SummaryNote   string `json:"summaryNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	sc := mw.Get(c)
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择归属厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权新增该厂站标准化自评")
		return
	}
	yr := in.EvalYear
	if yr < 2020 || yr > 2050 {
		yr = bizNow().Year()
	}
	rawEls := strings.TrimSpace(in.ElementsJson)
	if rawEls == "" {
		defaults := make([]t50GovEsgStdElement, len(t50GovEsgStdBaseElements))
		copy(defaults, t50GovEsgStdBaseElements)
		for i := range defaults {
			defaults[i].Score = defaults[i].MaxScore * 0.92
			defaults[i].OwnerName = t50GovEsgActor(c)
		}
		b, _ := json.Marshal(defaults)
		rawEls = string(b)
	}
	els, rawScore, deductCnt, err := t50GovEsgParseStdElements(rawEls)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	normJSON, _ := json.Marshal(els)
	code := strings.TrimSpace(in.EvalCode)
	if code == "" {
		code = t50GovEsgNextCode(fmt.Sprintf("STD-%d-P%02d", yr, in.PlantID))
	}
	var dup int64
	h.DB.Model(&T50SafetyStdEval{}).Where("eval_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "标准化自评编号已存在："+code)
		return
	}
	grade := t50GovEsgCalcStdGrade(rawScore, in.VetoTriggered)
	org := strings.TrimSpace(in.EvalOrg)
	if org == "" {
		org = "水务集团安全生产标准化评审委员会"
	}
	ev := T50SafetyStdEval{
		EvalCode:      t50GovEsgClip(code, 64),
		PlantID:       in.PlantID,
		EvalYear:      yr,
		EvalOrg:       t50GovEsgClip(org, 128),
		ElementsJson:  string(normJSON),
		RawScore:      rawScore,
		DeductCount:   deductCnt,
		VetoTriggered: in.VetoTriggered,
		TargetGrade:   grade,
		EvaluatorName: t50GovEsgActor(c),
		EvalStatus:    "submitted",
		SummaryNote:   t50GovEsgClip(in.SummaryNote, 950),
	}
	if err := h.DB.Create(&ev).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建标准化自评打分卡失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{ev.PlantID})
	t50GovEsgFillStdEval(&ev, pnames)
	resp.OK(c, gin.H{"id": ev.ID, "eval": ev, "elements": els})
}

func (h *H) t50GovEsgStdCertify(c *gin.Context) {
	id, ok := t50GovEsgParseID(c)
	if !ok {
		return
	}
	var in struct {
		SummaryNote string `json:"summaryNote"`
	}
	_ = c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	var ev T50SafetyStdEval
	if err := h.DB.First(&ev, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "标准化自评记录不存在")
		return
	}
	if !bizHasPlant(sc, ev.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权认证该厂站标准化自评")
		return
	}
	if ev.EvalStatus == "certified" {
		resp.Fail(c, http.StatusBadRequest, "该标准化自评已完成认证签发，请勿重复操作")
		return
	}
	if ev.VetoTriggered {
		ev.TargetGrade = "unqualified"
		_ = h.DB.Save(&ev).Error
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：触发一票否决红线（亡人生产安全责任事故），已强制判为不达标，严禁认证签发")
		return
	}
	ev.TargetGrade = t50GovEsgCalcStdGrade(ev.RawScore, ev.VetoTriggered)
	if ev.TargetGrade == "unqualified" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：折算得分 %.2f 低于三级达标线 (70分)，不予认证签发", ev.RawScore))
		return
	}
	actor := t50GovEsgActor(c)
	if strings.TrimSpace(ev.EvaluatorName) != "" && actor == strings.TrimSpace(ev.EvaluatorName) {
		resp.Fail(c, http.StatusBadRequest, "内控硬门禁：标准化达标认证须异人审签，自评人与审签人不能为同一人")
		return
	}
	ev.ReviewerName = actor
	ev.EvalStatus = "certified"
	if strings.TrimSpace(in.SummaryNote) != "" {
		ev.SummaryNote = t50GovEsgClip(in.SummaryNote, 950)
	}
	if err := h.DB.Save(&ev).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "认证签发标准化自评失败")
		return
	}
	pnames := t50GovEsgPlantNames(h.DB, []uint{ev.PlantID})
	t50GovEsgFillStdEval(&ev, pnames)
	resp.OK(c, gin.H{"eval": ev})
}

// ---------------------------------------------------------------- 幂等丰满种子初始化（严格空库守卫）

// PolishT50GovHseEsgDemoData 为 T50-06 五张表幂等写入真实政企水务初始数据。
// 严格空库守卫：若不存在 plants 表或 plants 数为 0，直接 return nil（不建表、不写数）。
func PolishT50GovHseEsgDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantList []model.Plant
	if err := db.Order("id ASC").Limit(8).Find(&plantList).Error; err != nil || len(plantList) == 0 {
		return nil
	}
	if err := db.AutoMigrate(
		&T50GovReportPackage{},
		&T50CarbonAsset{},
		&T50EsgSnapshot{},
		&T50HseRiskPoint{},
		&T50SafetyStdEval{},
	); err != nil {
		return err
	}

	pick := func(idx int) uint {
		return plantList[idx%len(plantList)].ID
	}
	now := bizNow()
	tSub := now.Add(-48 * time.Hour)

	// 1. 三部委法定监管上报包（8 个，含阻塞红牌样本 2 个用于校验拦截展示）
	var pkgCnt int64
	db.Model(&T50GovReportPackage{}).Count(&pkgCnt)
	if pkgCnt == 0 {
		pkgs := []T50GovReportPackage{
			{PkgCode: "GOV-ZJ-202611-P01", PlantID: pick(0), Authority: "mohurd", PeriodLabel: "2026-11", WaterVolWanM3: 562.4, CodReducedT: 1412.0, DrySludgeT: 1086.0, PowerKwhM3: 0.312, OnlineValidRatePct: 98.8, LabPassRatePct: 99.6, PendingMarkCount: 0, SubmitterName: "周明远", ApproverName: "林致远", ReceiptNo: "MOHURD-2026-11-08421", PkgStatus: "accepted", SubmittedAt: &tSub, Note: "11月城镇污水处理厂运行数据按期完成住建部直报受理"},
			{PkgCode: "GOV-ST-202611-P01", PlantID: pick(0), Authority: "mee", PeriodLabel: "2026-11", WaterVolWanM3: 562.4, CodReducedT: 1412.0, DrySludgeT: 1094.0, PowerKwhM3: 0.312, OnlineValidRatePct: 99.1, LabPassRatePct: 99.4, PendingMarkCount: 0, SubmitterName: "周明远", PkgStatus: "submitted", SubmittedAt: &tSub, Note: "生态环境部排污许可月度执行报告已上传待受理回执"},
			{PkgCode: "GOV-SL-2026Q4-P01", PlantID: pick(0), Authority: "mwr", PeriodLabel: "2026-Q4", WaterVolWanM3: 1680.5, CodReducedT: 4180.0, DrySludgeT: 3260.0, PowerKwhM3: 0.305, OnlineValidRatePct: 97.9, LabPassRatePct: 99.1, PendingMarkCount: 0, SubmitterName: "陈思齐", ApproverName: "王建国", ReceiptNo: "MWR-QS-2026Q4-0192", PkgStatus: "accepted", SubmittedAt: &tSub, Note: "四季度再生水与取水许可总量核算归档完毕"},
			{PkgCode: "GOV-ZJ-202611-P02", PlantID: pick(1), Authority: "mohurd", PeriodLabel: "2026-11", WaterVolWanM3: 418.2, CodReducedT: 980.0, DrySludgeT: 792.0, PowerKwhM3: 0.338, OnlineValidRatePct: 96.4, LabPassRatePct: 98.7, PendingMarkCount: 0, SubmitterName: "苏晓雯", PkgStatus: "checked", Note: "12 项跨表勾稽全部通过，等待厂长审签上报"},
			{PkgCode: "GOV-ST-202611-P02", PlantID: pick(1), Authority: "mee", PeriodLabel: "2026-11", WaterVolWanM3: 418.2, CodReducedT: 820.0, DrySludgeT: 1295.0, PowerKwhM3: 0.342, OnlineValidRatePct: 86.2, LabPassRatePct: 97.5, PendingMarkCount: 2, SubmitterName: "苏晓雯", PkgStatus: "draft", Note: "触发绝干泥产率超限、HJ212 有效率不足 90% 及异常标记挂起红牌，待核查"},
			{PkgCode: "GOV-SL-202610-P01", PlantID: pick(0), Authority: "mwr", PeriodLabel: "2026-10", WaterVolWanM3: 548.6, CodReducedT: 1365.0, DrySludgeT: 1038.0, PowerKwhM3: 0.318, OnlineValidRatePct: 98.4, LabPassRatePct: 99.5, PendingMarkCount: 0, SubmitterName: "陈思齐", ApproverName: "赵海峰", ReceiptNo: "MWR-QS-202610-0884", PkgStatus: "accepted", SubmittedAt: &tSub, Note: "10月水利取水台账勾稽一致并完成归档"},
			{PkgCode: "GOV-ZJ-202610-P02", PlantID: pick(1), Authority: "mohurd", PeriodLabel: "2026-10", WaterVolWanM3: 412.0, CodReducedT: 960.0, DrySludgeT: 756.0, PowerKwhM3: 0.329, OnlineValidRatePct: 97.2, LabPassRatePct: 98.9, PendingMarkCount: 0, SubmitterName: "苏晓雯", PkgStatus: "submitted", SubmittedAt: &tSub, Note: "已向住建部平台提交，等待电子回执号回填"},
			{PkgCode: "GOV-ST-2026Q4-P02", PlantID: pick(1), Authority: "mee", PeriodLabel: "2026-Q4", WaterVolWanM3: 1245.0, CodReducedT: 2880.0, DrySludgeT: 1060.0, PowerKwhM3: 0.910, OnlineValidRatePct: 94.5, LabPassRatePct: 94.1, PendingMarkCount: 1, SubmitterName: "孙立诚", PkgStatus: "draft", Note: "绝干泥产率偏低及吨水电耗异常偏高，勾稽引擎已自动拦截"},
		}
		for i := range pkgs {
			_, _ = t50GovEsgApplyChecks(db, &pkgs[i])
			if pkgs[i].PkgStatus == "draft" && pkgs[i].BlockerCount == 0 {
				pkgs[i].PkgStatus = "checked"
			}
			_ = db.Where("pkg_code = ?", pkgs[i].PkgCode).FirstOrCreate(&pkgs[i]).Error
		}
	} else {
		// 存量校准：按统一 万m³ 口径幂等刷新历史包的勾稽明细（仅重算未归档/异常口径记录）
		var existing []T50GovReportPackage
		if err := db.Find(&existing).Error; err == nil {
			for i := range existing {
				if strings.Contains(existing[i].ChecksJson, "t29b4_monthly_reports") {
					_, _ = t50GovEsgApplyChecks(db, &existing[i])
					_ = db.Model(&T50GovReportPackage{}).Where("id = ?", existing[i].ID).Updates(map[string]any{
						"checks_json":   existing[i].ChecksJson,
						"passed_checks": existing[i].PassedChecks,
						"failed_checks": existing[i].FailedChecks,
						"blocker_count": existing[i].BlockerCount,
					}).Error
				}
			}
		}
	}

	// 2. 集团碳资产台账（10 笔：CEA / CCER / GEC 全覆盖）
	var assetCnt int64
	db.Model(&T50CarbonAsset{}).Count(&assetCnt)
	if assetCnt == 0 {
		assets := []T50CarbonAsset{
			{AssetCode: "CEA-2026-001", PlantID: pick(0), AssetType: "cea_quota", ProjectSource: "集团热电联产配额初始分配", VintageYear: 2026, RegistryNo: "SH-CEA-2026-88012", VolumeTco2e: 6800, UnitCostYuan: 74.5, MarketPriceYuan: 92.8, TradeStatus: "holding", Note: "年度履约储备配额"},
			{AssetCode: "CEA-2025-002", PlantID: pick(0), AssetType: "cea_quota", ProjectSource: "2025年度结转富余碳配额", VintageYear: 2025, RegistryNo: "SH-CEA-2025-44109", VolumeTco2e: 4200, UnitCostYuan: 68.0, MarketPriceYuan: 91.5, TradeStatus: "listed", Note: "已在上海环交所挂牌竞价"},
			{AssetCode: "CCER-2026-001", PlantID: pick(0), AssetType: "ccer_credit", ProjectSource: "城南厂沼气热电联产减排项目", VintageYear: 2026, RegistryNo: "BJ-CCER-2026-01928", VolumeTco2e: 5400, UnitCostYuan: 52.0, MarketPriceYuan: 78.6, TradeStatus: "holding", Note: "已完成第三方审定核证签发"},
			{AssetCode: "CCER-2026-002", PlantID: pick(1), AssetType: "ccer_credit", ProjectSource: "城北厂分布式屋顶光伏并网减排", VintageYear: 2026, RegistryNo: "BJ-CCER-2026-02104", VolumeTco2e: 3600, UnitCostYuan: 48.5, MarketPriceYuan: 79.2, TradeStatus: "listed", Note: "计划用于碳市场跨区域变现"},
			{AssetCode: "CCER-2025-003", PlantID: pick(1), AssetType: "ccer_credit", ProjectSource: "污水源热泵余热替代燃煤项目", VintageYear: 2025, RegistryNo: "BJ-CCER-2025-09831", VolumeTco2e: 2800, UnitCostYuan: 51.0, MarketPriceYuan: 76.0, TradeStatus: "traded", TradedPriceYuan: 81.4, RealizedRevWan: 22.792, Note: "已完成场内交割收款"},
			{AssetCode: "GEC-2026-001", PlantID: pick(0), AssetType: "gec_cert", ProjectSource: "加盖池体 3.2MW 光伏绿电证书", VintageYear: 2026, RegistryNo: "GEC-CN-2026-77210", VolumeTco2e: 2150, UnitCostYuan: 24.0, MarketPriceYuan: 38.5, TradeStatus: "holding", Note: "可抵扣外购电网 Scope 2 排放"},
			{AssetCode: "GEC-2026-002", PlantID: pick(1), AssetType: "gec_cert", ProjectSource: "二期厂区光伏电站绿证核发", VintageYear: 2026, RegistryNo: "GEC-CN-2026-79541", VolumeTco2e: 1850, UnitCostYuan: 22.5, MarketPriceYuan: 38.5, TradeStatus: "holding", Note: "持续持有支撑 ESG 零碳认证"},
			{AssetCode: "GEC-2025-003", PlantID: pick(0), AssetType: "gec_cert", ProjectSource: "2025年绿电自用履约注销批次", VintageYear: 2025, RegistryNo: "GEC-CN-2025-33018", VolumeTco2e: 1400, UnitCostYuan: 21.0, MarketPriceYuan: 35.0, TradeStatus: "retired", Note: "已用于 2025 年度碳中和披露注销"},
			{AssetCode: "CEA-2025-004", PlantID: pick(1), AssetType: "cea_quota", ProjectSource: "2025年度排放配额清缴核销", VintageYear: 2025, RegistryNo: "SH-CEA-2025-50112", VolumeTco2e: 2500, UnitCostYuan: 66.0, MarketPriceYuan: 90.0, TradeStatus: "retired", Note: "履约期满自动注销归档"},
			{AssetCode: "CCER-2026-004", PlantID: pick(0), AssetType: "ccer_credit", ProjectSource: "污泥干化协同焚烧替代化石能源", VintageYear: 2026, RegistryNo: "BJ-CCER-2026-04115", VolumeTco2e: 3100, UnitCostYuan: 55.0, MarketPriceYuan: 79.8, TradeStatus: "traded", TradedPriceYuan: 80.5, RealizedRevWan: 24.955, Note: "向工业园区控排企业大宗协议转让"},
		}
		for i := range assets {
			t50GovEsgCalcCarbon(&assets[i])
			_ = db.Where("asset_code = ?", assets[i].AssetCode).FirstOrCreate(&assets[i]).Error
		}
	}

	// 3. ESG 可持续发展年报快照（4 份）
	var esgCnt int64
	db.Model(&T50EsgSnapshot{}).Count(&esgCnt)
	if esgCnt == 0 {
		snaps := []T50EsgSnapshot{
			{SnapCode: "ESG-2026-P01", PlantID: pick(0), ReportYear: 2026, EnvScore: 93.4, SocScore: 91.2, GovScore: 90.5, PublisherName: "顾清扬", SnapStatus: "published", ExecutiveSummary: "2026年度城南厂区持续保持出水 99.6% 达标率，分布式光伏与沼气热电联产碳中和率达 28.4%，安全生产零亡人，ESG 综合获评 AAA 级。"},
			{SnapCode: "ESG-2026-P02", PlantID: pick(1), ReportYear: 2026, EnvScore: 86.2, SocScore: 87.5, GovScore: 84.8, PublisherName: "吴天成", SnapStatus: "draft", ExecutiveSummary: "2026年度城北厂区稳步推进管网控漏与污泥资源化改造，目前待 11 月环保部数据核验闭环后正式发布。"},
			{SnapCode: "ESG-2025-P01", PlantID: pick(0), ReportYear: 2025, EnvScore: 89.8, SocScore: 88.6, GovScore: 87.2, PublisherName: "顾清扬", SnapStatus: "published", ExecutiveSummary: "2025年度实现三部委法定监管 100% 准时上报，综合评级 AA 级，为绿色金融低碳贷款提供权威披露支撑。"},
			{SnapCode: "ESG-2025-P02", PlantID: pick(1), ReportYear: 2025, EnvScore: 81.4, SocScore: 83.2, GovScore: 79.6, PublisherName: "吴天成", SnapStatus: "published", ExecutiveSummary: "2025年度城北厂区完成双回路供电改造与老旧泵房噪音治理，综合评级 A 级。"},
		}
		for i := range snaps {
			t50GovEsgCalcEsg(&snaps[i])
			ms := t50GovEsgBuildEsgMetrics(&snaps[i], 99.6, 33.8, 90.2, 28.4, 8.2, 97.6, 94.5, 1)
			raw, _ := json.Marshal(ms)
			snaps[i].MetricsJson = string(raw)
			_ = db.Where("snap_code = ?", snaps[i].SnapCode).FirstOrCreate(&snaps[i]).Error
		}
	}

	// 4. 安全生产 LEC 四色风险分级管控台账（12 个：红3/橙3/黄3/蓝3）
	var riskCnt int64
	db.Model(&T50HseRiskPoint{}).Count(&riskCnt)
	if riskCnt == 0 {
		todayStr := now.Format("2006-01-02")
		risks := []T50HseRiskPoint{
			{RiskCode: "RSK-PJ-001", PlantID: pick(0), AreaOrUnit: "粗格栅有限空间提升井", HazardSource: "硫化氢、甲烷积聚导致中毒窒息与淹溺", ScoreL: 3, ScoreE: 6, ScoreC: 40, MeasureEng: "固定式四合一气体在线报警与强制防爆轴流风机联动", MeasureMgmt: "严格执行先通风再检测后作业七步审批与双人监护", MeasurePpe: "正压式空气呼吸器、全身式安全带及防坠器", MeasureEmerg: "配备三脚架救生绞盘与 3 分钟应急救援响应预案", OwnerName: "王建国", InspectFreqDays: 1, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-002", PlantID: pick(0), AreaOrUnit: "沼气脱硫储气柜区域", HazardSource: "沼气泄漏遇静电或动火引发火灾爆炸", ScoreL: 1, ScoreE: 10, ScoreC: 40, MeasureEng: "全防爆电气、静电跨接、水封阻火器与自动火焰探测喷淋", MeasureMgmt: "严禁明火并执行一级动火票与每日红外泄漏巡检", MeasurePpe: "防静电工作服、防爆手电与便携可燃气体检测仪", MeasureEmerg: "一键切断进出气阀联动氮气吹扫并疏散 100m 警戒圈", OwnerName: "赵海峰", InspectFreqDays: 1, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-003", PlantID: pick(1), AreaOrUnit: "液氯/次氯酸钠高浓加药间", HazardSource: "强氧化性药剂泄漏腐蚀灼伤及氯气中毒", ScoreL: 3, ScoreE: 3, ScoreC: 40, MeasureEng: "双层防腐围堰、密闭泄氯中和吸收塔及自动喷淋幕", MeasureMgmt: "危险化学品双人双锁台账管理与卸料专人全程监护", MeasurePpe: "全封闭防化服、耐酸碱手套与专用滤毒面具", MeasureEmerg: "现场配备冲眼洗淋器与酸碱泄漏吸附沙袋应急箱", OwnerName: "沈佳宜", InspectFreqDays: 1, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-004", PlantID: pick(0), AreaOrUnit: "10kV 高压配电室", HazardSource: "误入带电间隔或误操作引发电弧触电", ScoreL: 1, ScoreE: 6, ScoreC: 40, MeasureEng: "微机五防闭锁、绝缘防护挡板与局放在线测温告警", MeasureMgmt: "严格执行 GB 26860 电气两票与倒闸唱票复诵制度", MeasurePpe: "合格绝缘靴、高压绝缘手套及电弧防护面罩", MeasureEmerg: "配备绝缘拉杆、二氧化碳灭火器及触电急救 CPR 指南", OwnerName: "马志强", InspectFreqDays: 3, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-005", PlantID: pick(1), AreaOrUnit: "污泥低温干化车间", HazardSource: "高温蒸汽烫伤及可燃粉尘积聚燃爆", ScoreL: 3, ScoreE: 6, ScoreC: 15, MeasureEng: "粉尘负压除尘、管道高温隔热包覆与泄爆片保护", MeasureMgmt: "每班清理积尘并定时校验温度联锁报警", MeasurePpe: "防烫手套、防尘 N95 口罩与护目镜", MeasureEmerg: "一键急停喷雾降温系统及灼烫伤急救药品箱", OwnerName: "许文博", InspectFreqDays: 3, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-006", PlantID: pick(0), AreaOrUnit: "二沉池中心传动刮泥桥", HazardSource: "临水临边高处作业滑倒落水淹溺", ScoreL: 3, ScoreE: 6, ScoreC: 15, MeasureEng: "1.2m 不锈钢双层防护栏杆与防滑格栅踏板", MeasureMgmt: "雨雪大风天气禁止独自上桥巡检检修", MeasurePpe: "充气式救生衣与防滑安全鞋", MeasureEmerg: "池边定点悬挂救生圈与 20m 抛投救生绳", OwnerName: "林致远", InspectFreqDays: 3, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-007", PlantID: pick(0), AreaOrUnit: "PAC/PAM 自动加药制备间", HazardSource: "药粉飞扬刺激呼吸道及地面湿滑跌倒", ScoreL: 3, ScoreE: 6, ScoreC: 7, MeasureEng: "密闭负压投加料斗与防滑地坪排水沟", MeasureMgmt: "张贴职业卫生告知卡与定置化防泄漏巡检", MeasurePpe: "防尘口罩与耐滑安全劳保鞋", MeasureEmerg: "配备清水冲洗点与警示围挡", OwnerName: "陈思齐", InspectFreqDays: 7, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-008", PlantID: pick(1), AreaOrUnit: "鼓风机房及降噪间", HazardSource: "高分贝机械噪声损伤与高速旋转卷入", ScoreL: 1, ScoreE: 10, ScoreC: 15, MeasureEng: "全封闭隔声罩、皮带轮安全防护罩与振动监测", MeasureMgmt: "执行职业健康定期听力体检与巡检限时停留", MeasurePpe: "隔音耳塞或专业防噪耳罩", MeasureEmerg: "急停按钮张贴醒目标识并设值班对讲联锁", OwnerName: "孙立诚", InspectFreqDays: 7, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-009", PlantID: pick(1), AreaOrUnit: "化验分析室试剂暂存柜", HazardSource: "强酸碱试剂泼溅及玻璃器皿划伤", ScoreL: 3, ScoreE: 6, ScoreC: 7, MeasureEng: "智能通风橱与防爆防腐蚀双锁试剂柜", MeasureMgmt: "危险试剂领取双人复核与废液分类危废转运", MeasurePpe: "实验护目镜、丁腈手套及白大褂", MeasureEmerg: "配备洗眼器与酸碱中和应急包", OwnerName: "苏晓雯", InspectFreqDays: 7, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-010", PlantID: pick(0), AreaOrUnit: "综合中控调度大厅", HazardSource: "长时间视屏作业疲劳与线缆绊倒", ScoreL: 1, ScoreE: 6, ScoreC: 3, MeasureEng: "线缆全地槽暗敷与人体工学可调座椅", MeasureMgmt: "实行四班三倒规范交接班", MeasurePpe: "防蓝光护目镜（按需配备）", MeasureEmerg: "应急疏散指示灯与小型干粉灭火器", OwnerName: "周明远", InspectFreqDays: 30, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-011", PlantID: pick(1), AreaOrUnit: "厂区绿化喷灌与雨水边沟", HazardSource: "蚊虫叮咬与轻微擦伤摔伤", ScoreL: 1, ScoreE: 3, ScoreC: 7, MeasureEng: "雨水沟盖板定期紧固与照明补盲", MeasureMgmt: "外委绿化队伍进厂安全交底", MeasurePpe: "防护手套与反光马甲", MeasureEmerg: "厂医室常用创伤应急包", OwnerName: "吴天成", InspectFreqDays: 30, LastInspectDate: todayStr, RiskStatus: "active"},
			{RiskCode: "RSK-PJ-012", PlantID: pick(0), AreaOrUnit: "机修备品备件仓库", HazardSource: "人工搬运扭伤与货架轻物跌落", ScoreL: 1, ScoreE: 6, ScoreC: 7, MeasureEng: "重型货架防倾倒锚固与限重标识牌", MeasureMgmt: "大件备件强制使用液压叉车或手拉葫芦", MeasurePpe: "防砸钢头安全鞋与耐磨手套", MeasureEmerg: "通道畅通并配备基础跌打急救药箱", OwnerName: "马志强", InspectFreqDays: 30, LastInspectDate: todayStr, RiskStatus: "active"},
		}
		for i := range risks {
			d, color, level := t50GovEsgCalcLec(risks[i].ScoreL, risks[i].ScoreE, risks[i].ScoreC)
			risks[i].ScoreD = d
			risks[i].RiskColor = color
			risks[i].ControlLevel = level
			_ = db.Where("risk_code = ?", risks[i].RiskCode).FirstOrCreate(&risks[i]).Error
		}
	}

	// 5. 安全生产标准化一级自评打分卡（6 份，含 1 份一票否决警示样本）
	var stdCnt int64
	db.Model(&T50SafetyStdEval{}).Count(&stdCnt)
	if stdCnt == 0 {
		mkEls := func(scores []float64, notes []string, owner string) string {
			els := make([]t50GovEsgStdElement, len(t50GovEsgStdBaseElements))
			for i, b := range t50GovEsgStdBaseElements {
				sc := b.MaxScore
				if i < len(scores) {
					sc = scores[i]
				}
				nt := ""
				if i < len(notes) {
					nt = notes[i]
				}
				dc := 0
				if sc < b.MaxScore {
					dc = 1
				}
				els[i] = t50GovEsgStdElement{
					Code: b.Code, Name: b.Name, MaxScore: b.MaxScore,
					Score: sc, DeductCount: dc, DeductNote: nt, OwnerName: owner,
				}
			}
			b, _ := json.Marshal(els)
			return string(b)
		}
		evals := []T50SafetyStdEval{
			{EvalCode: "STD-2026-P01", PlantID: pick(0), EvalYear: 2026, EvalOrg: "省水利安全生产标准化评审专家组", ElementsJson: mkEls([]float64{9.5, 11.5, 11.2, 18.8, 19.0, 9.4, 8.0, 7.6}, []string{"目标分解个别班组签字滞后", "制度汇编待增补 AI 巡检条款", "新员工 VR 演练档案需归口", "部分管道流向标识褪色", "隐患月度闭环率 98.5%", "夜间演练记录待完善", "", "季度持续改进评审未附佐证"}, "王建国"), VetoTriggered: false, EvaluatorName: "王建国", ReviewerName: "顾清扬", EvalStatus: "certified", SummaryNote: "经专家组复核 8 大核心要素得分 95.00 分且无一票否决事项，正式认证水利安全生产标准化一级达标单位。"},
			{EvalCode: "STD-2026-P02", PlantID: pick(1), EvalYear: 2026, EvalOrg: "市水务集团安全生产委员会", ElementsJson: mkEls([]float64{8.5, 10.6, 10.2, 17.0, 17.4, 8.5, 7.2, 6.8}, []string{"", "应急预案修订尚未备案", "", "泵房临边警示标线磨损", "较大部分风险点复核逾期2天", "应急物资台账未实时更新", "", "PDCA 改进台账闭环慢"}, "赵海峰"), VetoTriggered: false, EvaluatorName: "赵海峰", ReviewerName: "林致远", EvalStatus: "certified", SummaryNote: "自评与复核得分 86.20 分，达到二级达标标准，持续整改冲刺一级。"},
			{EvalCode: "STD-2026-P03", PlantID: pick(0), EvalYear: 2026, EvalOrg: "集团安环部季度抽查组", ElementsJson: mkEls([]float64{9.2, 11.2, 10.8, 18.4, 18.2, 9.2, 8.0, 7.4}, []string{"", "", "承包商三级培训待补签", "", "", "", "", ""}, "马志强"), VetoTriggered: false, EvaluatorName: "马志强", EvalStatus: "submitted", SummaryNote: "已提交复核，预计达一级达标水平。"},
			{EvalCode: "STD-2025-P01", PlantID: pick(0), EvalYear: 2025, EvalOrg: "省水利安全生产标准化评审专家组", ElementsJson: mkEls([]float64{9.4, 11.4, 11.0, 18.2, 18.6, 9.1, 8.0, 7.5}, []string{"", "", "", "老旧配电柜防尘网需更换", "", "", "", ""}, "王建国"), VetoTriggered: false, EvaluatorName: "王建国", ReviewerName: "顾清扬", EvalStatus: "certified", SummaryNote: "2025年度保持一级安全生产标准化达标称号。"},
			{EvalCode: "STD-2025-P02", PlantID: pick(1), EvalYear: 2025, EvalOrg: "市水务集团安全生产委员会", ElementsJson: mkEls([]float64{7.8, 9.5, 9.2, 15.2, 15.0, 7.6, 6.8, 6.2}, []string{"", "部分 SOP 未上墙", "实操考核未留存影像", "电缆沟盖板缺失2块", "隐患排查台账缺整改后照片", "演练未邀请外部联动", "", ""}, "许文博"), VetoTriggered: false, EvaluatorName: "许文博", ReviewerName: "林致远", EvalStatus: "certified", SummaryNote: "2025年度评定为三级达标单位，需重点加强现场管理与隐患闭环。"},
			{EvalCode: "STD-2026-VETO", PlantID: pick(1), EvalYear: 2026, EvalOrg: "专项红线警示复盘卡", ElementsJson: mkEls([]float64{9.4, 11.2, 11.0, 18.6, 18.5, 9.2, 8.0, 7.1}, []string{"", "", "", "", "", "", "模拟演练假设存在一般亡人责任事故触发否决", ""}, "沈佳宜"), VetoTriggered: true, EvaluatorName: "沈佳宜", EvalStatus: "draft", SummaryNote: "警示演练样本：尽管 8 要素得分高达 93.00 分，但因触发一票否决红线，系统自动判为不达标并拦截认证。"},
		}
		for i := range evals {
			_, rs, dc, err := t50GovEsgParseStdElements(evals[i].ElementsJson)
			if err == nil {
				evals[i].RawScore = rs
				evals[i].DeductCount = dc
			}
			evals[i].TargetGrade = t50GovEsgCalcStdGrade(evals[i].RawScore, evals[i].VetoTriggered)
			_ = db.Where("eval_code = ?", evals[i].EvalCode).FirstOrCreate(&evals[i]).Error
		}
	}

	return nil
}

// 避免未使用导入警告
var _ = sort.Ints
