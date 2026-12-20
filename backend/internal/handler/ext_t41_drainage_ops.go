package handler

// T41-05 住建排水监管：一管一档拓扑质检、CJJ 181-2012 CCTV 修复决策、
// 排水许可与户档同步、隔油池清掏、信用执法、入河排口查测溯治销号。
// 路由只使用 GET / POST / PUT，由 init 自注册，不改动既有路由文件。

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

const t41CjjCaliber = "CJJ 181-2012：纵向 1 m 内缺陷分值叠加且不超过 10 分；纵向净距处于 (1.0,1.5] m 的缺陷点按 α=β=1.1 加权后取平均，再与最大分值比较，取较大者为结构性参数 F 或功能性参数 G。RI=0.7F+0.1K+0.05E+0.15T，MI=0.8G+0.15K+0.05E。参数小于 4 时地区重要性 K 与管道重要性 E 记 0，土质按一般土层 T=0；参数不小于 4 时 E 按管径取 0/3/6/10。管段综合评价取修复等级与养护等级中较差者。单点缺陷为 1～4 级（1 轻、4 重），管段为 Ⅰ～Ⅳ 级（Ⅰ 优、Ⅳ 差）。修复造价为按管径、长度与等级测算的工程概算。"

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41DrainageOps(a) })
}

// ---------------------------------------------------------------- 模型

// T41PipeQaIssue 一管一档拓扑质检台账。
type T41PipeQaIssue struct {
	model.Base
	IssueCode   string    `gorm:"size:64;uniqueIndex" json:"issueCode"`
	PlantID     uint      `gorm:"index" json:"plantId"`
	PipeID      uint      `gorm:"index" json:"pipeId"`
	PipeCode    string    `gorm:"size:64" json:"pipeCode"`
	IssueType   string    `gorm:"size:32;index" json:"issueType"` // reverse_slope|dia_mismatch|orphan_manhole|cross_connect
	Severity    string    `gorm:"size:16" json:"severity"`        // high|medium|low
	Detail      string    `gorm:"size:512" json:"detail"`
	Status      string    `gorm:"size:16;index;column:rec_state" json:"status"` // open|rectifying|resolved
	WorkOrderID uint      `gorm:"index" json:"workOrderId"`
	FoundAt     time.Time `json:"foundAt"`
}

func (T41PipeQaIssue) TableName() string { return "t41_pipe_qa_issues" }

// T41CctvInspection CCTV 管段检测评估主单。
type T41CctvInspection struct {
	model.Base
	InspectCode   string    `gorm:"size:64;uniqueIndex" json:"inspectCode"`
	PlantID       uint      `gorm:"index" json:"plantId"`
	PipeID        uint      `gorm:"index" json:"pipeId"`
	PipeCode      string    `gorm:"size:64" json:"pipeCode"`
	Material      string    `gorm:"size:32" json:"material"`
	DiameterMm    int       `json:"diameterMm"`
	LengthM       float64   `json:"lengthM"`
	Inspector     string    `gorm:"size:64" json:"inspector"`
	InspectDate   time.Time `json:"inspectDate"`
	StructRi      float64   `json:"structRi"`
	FuncMi        float64   `json:"funcMi"`
	PipeGrade     string    `gorm:"size:8" json:"pipeGrade"` // Ⅰ|Ⅱ|Ⅲ|Ⅳ
	RepairAdvice  string    `gorm:"size:512" json:"repairAdvice"`
	EstCostYuan   float64   `json:"estCostYuan"`
	Status        string    `gorm:"size:16;index;column:rec_state" json:"status"` // draft|evaluated|dispatched|repaired
	WorkOrderID   uint      `gorm:"index" json:"workOrderId"`
	WorkOrderCode string    `gorm:"size:32" json:"workOrderCode"`
}

func (T41CctvInspection) TableName() string { return "t41_cctv_inspections" }

// T41CctvDefect CCTV 单点缺陷。等级只允许 1～4。
type T41CctvDefect struct {
	model.Base
	InspectionID uint    `gorm:"index" json:"inspectionId"`
	Kind         string  `gorm:"size:16;index" json:"kind"` // structural|functional
	DefectCode   string  `gorm:"size:8;index" json:"defectCode"`
	DefectName   string  `gorm:"size:32" json:"defectName"`
	DefectLevel  int     `json:"defectLevel"`
	DistanceM    float64 `json:"distanceM"`
	ClockPos     string  `gorm:"size:16" json:"clockPos"`
	PhotoRef     string  `gorm:"size:255" json:"photoRef"`
	Remark       string  `gorm:"size:255" json:"remark"`
}

func (T41CctvDefect) TableName() string { return "t41_cctv_defects" }

// T41DrainPermit 排水户许可申请。
type T41DrainPermit struct {
	model.Base
	PermitNo      string     `gorm:"size:64;uniqueIndex" json:"permitNo"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	HouseholdID   uint       `gorm:"index" json:"householdId"`
	HouseholdName string     `gorm:"size:64" json:"householdName"`
	BizType       string     `gorm:"size:16" json:"bizType"` // new|renew|change|cancel
	DrainCategory string     `gorm:"size:32" json:"drainCategory"`
	MaxFlowTpd    float64    `json:"maxFlowTpd"`
	ExpireAt      *time.Time `json:"expireAt"`
	Status        string     `gorm:"size:16;index;column:rec_state" json:"status"` // submitted|reviewing|approved|rejected|cancelled
	Approver      string     `gorm:"size:64" json:"approver"`
	ApprovedAt    *time.Time `json:"approvedAt"`
}

func (T41DrainPermit) TableName() string { return "t41_drain_permits" }

// T41GreaseTrap 隔油池清掏台账。
type T41GreaseTrap struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	HouseholdID   uint       `gorm:"index" json:"householdId"`
	HouseholdName string     `gorm:"size:64" json:"householdName"`
	CapacityM3    float64    `json:"capacityM3"`
	LastCleanAt   *time.Time `json:"lastCleanAt"`
	NextCleanAt   *time.Time `json:"nextCleanAt"`
	CleanVendor   string     `gorm:"size:64" json:"cleanVendor"`
	SludgeKg      float64    `json:"sludgeKg"`
	Status        string     `gorm:"size:16;index;column:rec_state" json:"status"` // normal|due_soon|overdue
}

func (T41GreaseTrap) TableName() string { return "t41_grease_traps" }

// T41DrainEnforcement 排水违法查处与信用扣分。
type T41DrainEnforcement struct {
	model.Base
	CaseNo        string     `gorm:"size:64;uniqueIndex" json:"caseNo"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	HouseholdID   uint       `gorm:"index" json:"householdId"`
	HouseholdName string     `gorm:"size:64" json:"householdName"`
	ViolationType string     `gorm:"size:64" json:"violationType"`
	DeductPoints  int        `json:"deductPoints"`
	FineYuan      float64    `json:"fineYuan"`
	DeadlineAt    *time.Time `json:"deadlineAt"`
	Status        string     `gorm:"size:16;index;column:rec_state" json:"status"` // issued|rectifying|verified|closed
}

func (T41DrainEnforcement) TableName() string { return "t41_drain_enforcements" }

// T41OutfallRemediation 入河排口查、测、溯、治销号台账。
type T41OutfallRemediation struct {
	model.Base
	OutfallCode string     `gorm:"size:64;uniqueIndex" json:"outfallCode"`
	OutfallName string     `gorm:"size:64" json:"outfallName"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	RiverName   string     `gorm:"size:64" json:"riverName"`
	StepCheck   bool       `json:"stepCheck"`
	StepMeasure bool       `json:"stepMeasure"`
	StepTrace   bool       `json:"stepTrace"`
	StepGovern  bool       `json:"stepGovern"`
	CheckNote   string     `gorm:"size:255" json:"checkNote"`
	MeasureNote string     `gorm:"size:255" json:"measureNote"`
	TraceNote   string     `gorm:"size:255" json:"traceNote"`
	GovernNote  string     `gorm:"size:255" json:"governNote"`
	CheckAt     *time.Time `json:"checkAt"`
	MeasureAt   *time.Time `json:"measureAt"`
	TraceAt     *time.Time `json:"traceAt"`
	GovernAt    *time.Time `json:"governAt"`
	Status      string     `gorm:"size:16;index;column:rec_state" json:"status"` // checking|measuring|tracing|governing|closed
	ClosedAt    *time.Time `json:"closedAt"`
}

func (T41OutfallRemediation) TableName() string { return "t41_outfall_remediations" }

func (h *H) registerT41DrainageOps(a *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(
		&T41PipeQaIssue{}, &T41CctvInspection{}, &T41CctvDefect{},
		&T41DrainPermit{}, &T41GreaseTrap{}, &T41DrainEnforcement{}, &T41OutfallRemediation{},
	); err != nil {
		fmt.Println("t41 drainage automigrate:", err)
	}
	g := a.Group("/biz/t41-drainage", h.bizAudit(), h.bizLoad(), bizMenuGuard("archive"))
	needWrite := bizNeedAny("archive.household.edit", "safety.hazard.accept")
	bizR(g, "GET", "/refs", "排水监管档案引用", h.t41Refs)
	bizR(g, "GET", "/qa/issues", "一管一档质检台账", h.t41QaList)
	bizR(g, "POST", "/qa/scan", "一管一档全网扫描", needWrite, h.t41QaScan)
	bizR(g, "PUT", "/qa/:id", "更新质检问题", needWrite, h.t41QaUpdate)
	bizR(g, "POST", "/qa/:id/to-wo", "质检问题派发工单", needWrite, h.t41QaToWO)

	bizR(g, "GET", "/cctv/catalog", "CJJ181缺陷名录", h.t41CctvCatalog)
	bizR(g, "GET", "/cctv", "CCTV检测列表", h.t41CctvList)
	bizR(g, "POST", "/cctv", "新建CCTV检测", needWrite, h.t41CctvCreate)
	bizR(g, "GET", "/cctv/:id", "CCTV检测详情", h.t41CctvGet)
	bizR(g, "PUT", "/cctv/:id", "更新CCTV检测", needWrite, h.t41CctvUpdate)
	bizR(g, "POST", "/cctv/:id/defects", "录入单点缺陷", needWrite, h.t41CctvAddDefect)
	bizR(g, "POST", "/cctv/:id/defects/:defectId/remove", "删除单点缺陷", needWrite, h.t41CctvRemoveDefect)
	bizR(g, "POST", "/cctv/:id/evaluate", "CJJ181评估结算", needWrite, h.t41CctvEvaluate)
	bizR(g, "POST", "/cctv/:id/to-wo", "三四级管段派发修复工单", needWrite, h.t41CctvToWO)

	bizR(g, "GET", "/permits", "排水许可台账", h.t41DrainPermitList)
	bizR(g, "POST", "/permits", "提交排水许可", needWrite, h.t41DrainPermitCreate)
	bizR(g, "PUT", "/permits/:id", "更新排水许可", needWrite, h.t41DrainPermitUpdate)
	bizR(g, "POST", "/permits/:id/decide", "排水许可审批", needWrite, h.t41PermitDecide)

	bizR(g, "GET", "/grease", "隔油池清掏台账", h.t41GreaseList)
	bizR(g, "POST", "/grease", "登记隔油池", needWrite, h.t41GreaseCreate)
	bizR(g, "PUT", "/grease/:id", "更新隔油池", needWrite, h.t41GreaseUpdate)
	bizR(g, "POST", "/grease/:id/clean", "登记隔油池清掏", needWrite, h.t41GreaseClean)

	bizR(g, "GET", "/enforcements", "排水执法台账", h.t41EnfList)
	bizR(g, "POST", "/enforcements", "立案排水执法", needWrite, h.t41EnfCreate)
	bizR(g, "PUT", "/enforcements/:id", "更新排水执法", needWrite, h.t41EnfUpdate)

	bizR(g, "GET", "/outfalls", "入河排口整治台账", h.t41OutfallList)
	bizR(g, "POST", "/outfalls", "登记入河排口", needWrite, h.t41OutfallCreate)
	bizR(g, "PUT", "/outfalls/:id", "推进查测溯治", needWrite, h.t41OutfallStep)
	bizR(g, "POST", "/outfalls/:id/close", "入河排口销号", needWrite, h.t41OutfallClose)
}

// ---------------------------------------------------------------- 权限与小工具

type t41UserError struct{ msg string }

func (e t41UserError) Error() string { return e.msg }

func t41User(msg string) error { return t41UserError{msg: msg} }

func t41Fail(c *gin.Context, err error) {
	var ue t41UserError
	if errors.As(err, &ue) {
		resp.Fail(c, http.StatusBadRequest, ue.Error())
		return
	}
	resp.Fail(c, http.StatusInternalServerError, "保存失败")
}

func (h *H) t41CanPlant(c *gin.Context, pid uint) bool {
	if pid == 0 {
		return false
	}
	sc := mw.Get(c)
	if bizHasPlant(sc, pid) {
		return true
	}
	// 区域、集团账号按组织子树统筹，不要求厂站逐一出现在视角列表里。
	b := bizGet(c)
	if !b.admin() && b.Root.Type != "region" && b.Root.Type != "group" {
		return false
	}
	path := h.bizPlantOrgPath(pid)
	return path != "" && strings.HasPrefix(path, sc.RootPath)
}

func (h *H) t41Allow(c *gin.Context, pid uint) bool {
	if h.t41CanPlant(c, pid) {
		return true
	}
	resp.Fail(c, http.StatusForbidden, "无权操作该厂站数据")
	return false
}

func t41ScopePlants(c *gin.Context) []uint {
	return append([]uint{}, mw.Get(c).PlantIDs...)
}

// t41VisiblePlants 合并登录视角中的厂站，以及区域、集团按组织子树可统筹的厂站。
func (h *H) t41VisiblePlants(c *gin.Context) []uint {
	seen := map[uint]bool{}
	var out []uint
	add := func(id uint) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range t41ScopePlants(c) {
		add(id)
	}
	b := bizGet(c)
	if b.admin() || b.Root.Type == "region" || b.Root.Type == "group" {
		var extra []uint
		_ = h.DB.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").
			Where("orgs.path LIKE ?", mw.Get(c).RootPath+"%").Pluck("plants.id", &extra).Error
		for _, id := range extra {
			add(id)
		}
	}
	return out
}

func (h *H) t41FilterPlant(c *gin.Context) (pid uint, filtered bool, ok bool) {
	v := strings.TrimSpace(c.Query("plantId"))
	if v == "" {
		return 0, false, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站编号无效")
		return 0, false, false
	}
	if !h.t41Allow(c, uint(n)) {
		return 0, false, false
	}
	return uint(n), true, true
}

func t41DrainID(c *gin.Context, name string) (uint, bool) {
	n, err := strconv.Atoi(c.Param(name))
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "编号无效")
		return 0, false
	}
	return uint(n), true
}

func t41DrainBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是有效的 JSON")
		return false
	}
	return true
}

func t41DrainRound2(v float64) float64 { return math.Round(v*100) / 100 }

func t41DrainParseTime(s string, dateOnly bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty")
	}
	layouts := []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04"}
	if dateOnly {
		layouts = append(layouts, "2006-01-02")
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad time")
}

func t41DrainActor(c *gin.Context) string {
	b := bizGet(c)
	if strings.TrimSpace(b.User.Name) != "" {
		return b.User.Name
	}
	if strings.TrimSpace(b.User.Username) != "" {
		return b.User.Username
	}
	return "业务办理"
}

func t41RuneLen(s string) int { return len([]rune(s)) }

func (h *H) t41Refs(c *gin.Context) {
	pid, filtered, ok := h.t41FilterPlant(c)
	if !ok {
		return
	}
	if !filtered {
		ids := h.t41VisiblePlants(c)
		if len(ids) == 0 {
			resp.OK(c, gin.H{"pipes": []model.PipeSegment{}, "households": []model.Household{}})
			return
		}
		pid = ids[0]
	}
	var pipes []model.PipeSegment
	h.DB.Select("id, plant_id, code, kind, diameter, length, material, road, slope").
		Where("plant_id = ?", pid).Order("id desc").Limit(100).Find(&pipes)
	var houses []model.Household
	h.DB.Select("id, plant_id, code, name, industry, permit, permit_to, daily_flow").
		Where("plant_id = ?", pid).Order("id desc").Limit(100).Find(&houses)
	resp.OK(c, gin.H{"pipes": pipes, "households": houses})
}

// ---------------------------------------------------------------- CJJ 181-2012

// t41DefectSpec.Scores 下标为等级，-1 表示该代码没有这一级。分值来自表 8.2.3、表 8.2.4。
type t41DefectSpec struct {
	Code   string
	Name   string
	Kind   string
	Scores [5]float64
}

func t41Catalog() []t41DefectSpec {
	n := func(a, b, c, d float64) [5]float64 { return [5]float64{0, a, b, c, d} }
	return []t41DefectSpec{
		{"PL", "破裂", "structural", n(0.5, 2, 5, 10)},
		{"BX", "变形", "structural", n(1, 2, 5, 10)},
		{"FS", "腐蚀", "structural", n(0.5, 2, 5, -1)},
		{"CK", "错口", "structural", n(0.5, 2, 5, 10)},
		{"QF", "起伏", "structural", n(0.5, 2, 5, 10)},
		{"TJ", "脱节", "structural", n(0.5, 2, 5, 10)},
		{"TL", "接口材料脱落", "structural", n(0.5, 2, -1, -1)},
		{"AJ", "支管暗接", "structural", n(0.5, 2, 5, -1)},
		{"CR", "异物穿入", "structural", n(0.5, 2, 5, -1)},
		{"SL", "渗漏", "structural", n(0.5, 2, 5, 10)},
		{"CJ", "沉积", "functional", n(0.5, 2, 5, 10)},
		{"JG", "结垢", "functional", n(0.5, 2, 5, 10)},
		{"ZW", "障碍物", "functional", n(0.5, 2, 5, 10)},
		{"CQ", "残墙坝根", "functional", n(0.5, 2, 5, 10)},
		{"SG", "树根", "functional", n(0.5, 2, 5, 10)},
		{"FZ", "浮渣", "functional", n(0.5, 2, 5, -1)},
	}
}

func t41SpecOf(code string) (t41DefectSpec, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, s := range t41Catalog() {
		if s.Code == code {
			return s, true
		}
	}
	return t41DefectSpec{}, false
}

func (s t41DefectSpec) maxLevel() int {
	m := 0
	for lv := 1; lv <= 4; lv++ {
		if s.Scores[lv] >= 0 {
			m = lv
		}
	}
	return m
}

func t41DefectScore(code string, level int) (float64, t41DefectSpec, error) {
	if level < 1 || level > 4 {
		return 0, t41DefectSpec{}, t41User("单点缺陷等级必须为 1 到 4")
	}
	spec, ok := t41SpecOf(code)
	if !ok {
		return 0, t41DefectSpec{}, t41User("缺陷代码不在 CJJ 181 名录")
	}
	if spec.Scores[level] < 0 {
		return 0, spec, t41User(fmt.Sprintf("%s（%s）最高为 %d 级", spec.Name, spec.Code, spec.maxLevel()))
	}
	return spec.Scores[level], spec, nil
}

type t41CjjHit struct {
	Kind  string
	Score float64
	Dist  float64
}

type t41CjjResult struct {
	StructRi     float64
	FuncMi       float64
	StructGrade  string
	FuncGrade    string
	PipeGrade    string
	RepairAdvice string
	EstCostYuan  float64
}

// t41ClusterParam 先按 8.1.4 合并 1 m 内缺陷，再按 8.3.2 / 8.4.2 计算平均分与最大分。
func t41ClusterParam(hits []t41CjjHit, kind string) float64 {
	var pts []t41CjjHit
	for _, h := range hits {
		if h.Kind == kind {
			pts = append(pts, h)
		}
	}
	if len(pts) == 0 {
		return 0
	}
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].Dist == pts[j].Dist {
			return pts[i].Score > pts[j].Score
		}
		return pts[i].Dist < pts[j].Dist
	})
	type cluster struct{ score, start, end float64 }
	var cs []cluster
	for _, p := range pts {
		if len(cs) == 0 || p.Dist-cs[len(cs)-1].end > 1.0+0.001 {
			cs = append(cs, cluster{score: p.Score, start: p.Dist, end: p.Dist})
			continue
		}
		last := &cs[len(cs)-1]
		last.score += p.Score
		if last.score > 10 {
			last.score = 10
		}
		if p.Dist > last.end {
			last.end = p.Dist
		}
	}
	sum := 0.0
	maxS := 0.0
	for i, cl := range cs {
		gap := math.Inf(1)
		if i > 0 {
			gap = math.Min(gap, cl.start-cs[i-1].end)
		}
		if i+1 < len(cs) {
			gap = math.Min(gap, cs[i+1].start-cl.end)
		}
		weight := cl.score
		if gap > 1.0+0.001 && gap <= 1.5+0.001 {
			weight = 1.1 * cl.score
		}
		sum += weight
		if cl.score > maxS {
			maxS = cl.score
		}
	}
	avg := sum / float64(len(cs))
	if maxS >= avg {
		return maxS
	}
	return avg
}

// t41Importance 表 8.3.4：参数小于 4 时 K、E 均为 0；否则 E 只随管径变化，地区资料未接入时 K 按其他区域记 0。
func t41Importance(param float64, diameterMm int) (k, e float64) {
	if param < 4 {
		return 0, 0
	}
	switch {
	case diameterMm > 1500:
		e = 10
	case diameterMm > 1000:
		e = 6
	case diameterMm >= 600:
		e = 3
	default:
		e = 0
	}
	return 0, e
}

func t41IndexGrade(v float64) string {
	switch {
	case v > 7:
		return "Ⅳ"
	case v > 4:
		return "Ⅲ"
	case v > 1:
		return "Ⅱ"
	default:
		return "Ⅰ"
	}
}

func t41WorseGrade(a, b string) string {
	rank := map[string]int{"Ⅰ": 1, "Ⅱ": 2, "Ⅲ": 3, "Ⅳ": 4}
	if rank[a] >= rank[b] {
		return a
	}
	return b
}

func t41LiningUnit(d int) float64 {
	switch {
	case d < 400:
		return 850
	case d < 600:
		return 1200
	case d < 800:
		return 1800
	case d < 1000:
		return 2600
	case d < 1500:
		return 3800
	default:
		return 5600
	}
}

func t41StructFactor(grade string) float64 {
	switch grade {
	case "Ⅱ":
		return 0.25
	case "Ⅲ":
		return 1
	case "Ⅳ":
		return 1.65
	default:
		return 0
	}
}

func t41FuncFactor(grade string) float64 {
	switch grade {
	case "Ⅱ":
		return 0.35
	case "Ⅲ":
		return 0.7
	case "Ⅳ":
		return 1
	default:
		return 0
	}
}

func t41Estimate(diameterMm int, lengthM float64, structGrade, funcGrade string) float64 {
	if diameterMm <= 0 || lengthM <= 0 {
		return 0
	}
	lining := t41LiningUnit(diameterMm) * lengthM * t41StructFactor(structGrade)
	maint := (180 + 0.15*float64(diameterMm)) * lengthM * t41FuncFactor(funcGrade)
	if maint > lining {
		return t41DrainRound2(maint)
	}
	return t41DrainRound2(lining)
}

func t41Advice(ri, mi float64, structGrade, funcGrade, pipeGrade string) string {
	tail := map[string]string{
		"Ⅰ": "状况基本完好，以巡查为主，暂不修复。",
		"Ⅱ": "短期内不致发生破坏，应纳入修复或养护计划。",
		"Ⅲ": "短期内可能发生破坏或运行受阻，应尽快修复。",
		"Ⅳ": "结构已经或即将发生破坏，应立即修复。",
	}[pipeGrade]
	return fmt.Sprintf("结构性修复指数 RI %.2f（%s级），功能性养护指数 MI %.2f（%s级）。管段综合评价%s级。%s",
		ri, structGrade, mi, funcGrade, pipeGrade, tail)
}

func t41EvalCJJ(diameterMm int, lengthM float64, defs []T41CctvDefect) t41CjjResult {
	var hits []t41CjjHit
	for _, d := range defs {
		score, spec, err := t41DefectScore(d.DefectCode, d.DefectLevel)
		if err != nil {
			continue
		}
		hits = append(hits, t41CjjHit{Kind: spec.Kind, Score: score, Dist: d.DistanceM})
	}
	f := t41ClusterParam(hits, "structural")
	g := t41ClusterParam(hits, "functional")
	kS, eS := t41Importance(f, diameterMm)
	kF, eF := t41Importance(g, diameterMm)
	ri := t41DrainRound2(0.7*f + 0.1*kS + 0.05*eS)
	mi := t41DrainRound2(0.8*g + 0.15*kF + 0.05*eF)
	sg, fg := t41IndexGrade(ri), t41IndexGrade(mi)
	pg := t41WorseGrade(sg, fg)
	return t41CjjResult{
		StructRi: ri, FuncMi: mi, StructGrade: sg, FuncGrade: fg, PipeGrade: pg,
		RepairAdvice: t41Advice(ri, mi, sg, fg, pg),
		EstCostYuan:  t41Estimate(diameterMm, lengthM, sg, fg),
	}
}

func t41ApplyEval(tx *gorm.DB, ins *T41CctvInspection, nextStatus string) error {
	var defs []T41CctvDefect
	if err := tx.Where("inspection_id = ?", ins.ID).Find(&defs).Error; err != nil {
		return err
	}
	res := t41EvalCJJ(ins.DiameterMm, ins.LengthM, defs)
	ins.StructRi = res.StructRi
	ins.FuncMi = res.FuncMi
	ins.PipeGrade = res.PipeGrade
	ins.RepairAdvice = res.RepairAdvice
	ins.EstCostYuan = res.EstCostYuan
	fields := map[string]any{
		"struct_ri": ins.StructRi, "func_mi": ins.FuncMi, "pipe_grade": ins.PipeGrade,
		"repair_advice": ins.RepairAdvice, "est_cost_yuan": ins.EstCostYuan,
	}
	if nextStatus != "" {
		ins.Status = nextStatus
		fields["rec_state"] = nextStatus
	}
	return tx.Model(ins).Updates(fields).Error
}

func t41HasLevel4(defs []T41CctvDefect) bool {
	for _, d := range defs {
		if d.DefectLevel == 4 {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- 一管一档质检

func t41QaSeverity(issueType string) string {
	switch issueType {
	case "reverse_slope", "cross_connect":
		return "high"
	case "dia_mismatch":
		return "medium"
	default:
		return "low"
	}
}

func t41QaCode(tx *gorm.DB, plant uint, issueType, ref string) (string, error) {
	base := fmt.Sprintf("T41QA-%d-%s-%s", plant, issueType, ref)
	var n int64
	if err := tx.Model(&T41PipeQaIssue{}).Where("issue_code = ? OR issue_code LIKE ?", base, base+"-%").Count(&n).Error; err != nil {
		return "", err
	}
	if n == 0 {
		return base, nil
	}
	return fmt.Sprintf("%s-%d", base, n+1), nil
}

func t41QaOpenExists(tx *gorm.DB, plant uint, issueType string, pipeID uint, pipeCode string) (bool, error) {
	q := tx.Model(&T41PipeQaIssue{}).Where("plant_id = ? AND issue_type = ? AND rec_state IN ?", plant, issueType, []string{"open", "rectifying"})
	if pipeID > 0 {
		q = q.Where("pipe_id = ?", pipeID)
	} else {
		q = q.Where("pipe_id = 0 AND pipe_code = ?", pipeCode)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

type t41QaDraft struct {
	PlantID   uint
	PipeID    uint
	PipeCode  string
	IssueType string
	Detail    string
	Ref       string
}

func t41QaInsert(tx *gorm.DB, d t41QaDraft, found time.Time) (bool, error) {
	exists, err := t41QaOpenExists(tx, d.PlantID, d.IssueType, d.PipeID, d.PipeCode)
	if err != nil || exists {
		return false, err
	}
	code, err := t41QaCode(tx, d.PlantID, d.IssueType, d.Ref)
	if err != nil {
		return false, err
	}
	row := T41PipeQaIssue{
		IssueCode: code, PlantID: d.PlantID, PipeID: d.PipeID, PipeCode: d.PipeCode,
		IssueType: d.IssueType, Severity: t41QaSeverity(d.IssueType), Detail: d.Detail,
		Status: "open", FoundAt: found,
	}
	if err := tx.Create(&row).Error; err != nil {
		return false, err
	}
	return true, nil
}

func t41KindToken(k string) string {
	switch strings.ToUpper(strings.TrimSpace(k)) {
	case "WS", "污水":
		return "WS"
	case "YS", "雨水":
		return "YS"
	case "HL", "合流":
		return "HL"
	default:
		return ""
	}
}

func t41RainSewageMix(a, b string) bool {
	aa, bb := t41KindToken(a), t41KindToken(b)
	return (aa == "WS" && bb == "YS") || (aa == "YS" && bb == "WS")
}

func t41ScanPlant(tx *gorm.DB, pid uint, now time.Time) (created, skipped int, err error) {
	var segs []model.PipeSegment
	if err = tx.Where("plant_id = ?", pid).Find(&segs).Error; err != nil {
		return 0, 0, err
	}
	var mhs []model.Manhole
	if err = tx.Where("plant_id = ?", pid).Find(&mhs).Error; err != nil {
		return 0, 0, err
	}
	mh := map[uint]model.Manhole{}
	for _, m := range mhs {
		mh[m.ID] = m
	}
	inMax := map[uint]int{}
	used := map[uint]bool{}
	for _, s := range segs {
		if s.UpID != 0 {
			used[s.UpID] = true
		}
		if s.DownID != 0 {
			used[s.DownID] = true
			if s.UpID != s.DownID && s.Diameter > inMax[s.DownID] {
				inMax[s.DownID] = s.Diameter
			}
		}
	}
	try := func(d t41QaDraft) error {
		ok, e := t41QaInsert(tx, d, now)
		if e != nil {
			return e
		}
		if ok {
			created++
		} else {
			skipped++
		}
		return nil
	}
	for _, s := range segs {
		if !s.PressureMain {
			if s.Slope < 0 {
				if err = try(t41QaDraft{pid, s.ID, s.Code, "reverse_slope", fmt.Sprintf("非压力管 %s 设计坡度 %.2f‰，为逆坡", s.Code, s.Slope), fmt.Sprintf("P%d", s.ID)}); err != nil {
					return created, skipped, err
				}
			} else if up, okU := mh[s.UpID]; okU {
				if dn, okD := mh[s.DownID]; okD {
					lift := (dn.GroundEl - dn.Depth) - (up.GroundEl - up.Depth)
					if lift > 0.05 {
						if err = try(t41QaDraft{pid, s.ID, s.Code, "reverse_slope", fmt.Sprintf("管段 %s 下游井底高于上游 %.2f m", s.Code, lift), fmt.Sprintf("P%d", s.ID)}); err != nil {
							return created, skipped, err
						}
					}
				}
			}
		}
		if s.UpID != 0 && s.UpID != s.DownID && s.Diameter > 0 {
			upD := inMax[s.UpID]
			if upD > s.Diameter {
				drop := upD - s.Diameter
				ratio := float64(s.Diameter) / float64(upD)
				if drop >= 200 || ratio <= 0.75 {
					if err = try(t41QaDraft{pid, s.ID, s.Code, "dia_mismatch", fmt.Sprintf("管段 %s 上游接入 DN%d，本段 DN%d，管径突变", s.Code, upD, s.Diameter), fmt.Sprintf("P%d", s.ID)}); err != nil {
						return created, skipped, err
					}
				}
			}
		}
		if up, okU := mh[s.UpID]; okU {
			if dn, okD := mh[s.DownID]; okD && t41RainSewageMix(up.Kind, dn.Kind) {
				if err = try(t41QaDraft{pid, s.ID, s.Code, "cross_connect", fmt.Sprintf("管段 %s 连接 %s 井 %s 与 %s 井 %s，疑似雨污混接", s.Code, t41KindToken(up.Kind), up.Code, t41KindToken(dn.Kind), dn.Code), fmt.Sprintf("P%d", s.ID)}); err != nil {
					return created, skipped, err
				}
			}
		}
	}
	for _, m := range mhs {
		if used[m.ID] {
			continue
		}
		if err = try(t41QaDraft{pid, 0, m.Code, "orphan_manhole", fmt.Sprintf("检查井 %s 未被任何管段引用，属孤立井", m.Code), fmt.Sprintf("M%d", m.ID)}); err != nil {
			return created, skipped, err
		}
	}
	return created, skipped, nil
}

func (h *H) t41QaList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41PipeQaIssue{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41PipeQaIssue{}, "total": 0})
		return
	}
	if v := strings.TrimSpace(c.Query("issueType")); v != "" {
		q = q.Where("issue_type = ?", v)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("rec_state = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []T41PipeQaIssue
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total, "page": p, "size": s})
}

func (h *H) t41QaScan(c *gin.Context) {
	var in struct {
		PlantID uint `json:"plantId"`
	}
	if c.Request.ContentLength > 0 && !t41DrainBind(c, &in) {
		return
	}
	var pids []uint
	if in.PlantID > 0 {
		if !h.t41Allow(c, in.PlantID) {
			return
		}
		pids = []uint{in.PlantID}
	} else {
		pids = h.t41VisiblePlants(c)
	}
	if len(pids) == 0 {
		resp.Fail(c, http.StatusBadRequest, "当前账号没有可扫描的厂站")
		return
	}
	now := time.Now()
	created, skipped := 0, 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, pid := range pids {
			c1, s1, e := t41ScanPlant(tx, pid, now)
			if e != nil {
				return e
			}
			created += c1
			skipped += s1
		}
		return nil
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	resp.OK(c, gin.H{
		"created": created, "skipped": skipped,
		"rules": "逆坡：非压力管坡度为负，或上下游井底高程倒抬超过 0.05 m。管径突变：下游较上游接入最大管径缩小不少于 200 mm 或不足 75%。孤立井：检查井未被任何管段引用。雨污混接：雨水井与污水井直接连通，合流井不按混接计。同类未闭环问题不重复建账。",
	})
}

func (h *H) t41LoadQa(c *gin.Context) (*T41PipeQaIssue, bool) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return nil, false
	}
	var row T41PipeQaIssue
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "质检问题不存在")
		return nil, false
	}
	if !h.t41Allow(c, row.PlantID) {
		return nil, false
	}
	return &row, true
}

func (h *H) t41QaUpdate(c *gin.Context) {
	row, ok := h.t41LoadQa(c)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Detail string `json:"detail"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	next := strings.TrimSpace(in.Status)
	if next == "" {
		next = row.Status
	}
	allow := map[string]map[string]bool{
		"open":       {"open": true, "rectifying": true, "resolved": true},
		"rectifying": {"rectifying": true, "resolved": true, "open": true},
		"resolved":   {"resolved": true},
	}
	if !allow[row.Status][next] {
		resp.Fail(c, http.StatusBadRequest, "质检状态不能这样变更")
		return
	}
	fields := map[string]any{"rec_state": next}
	if note := strings.TrimSpace(in.Detail); note != "" {
		if t41RuneLen(note) > 512 {
			resp.Fail(c, http.StatusBadRequest, "问题说明不能超过 512 字")
			return
		}
		fields["detail"] = note
	}
	if err := h.DB.Model(row).Updates(fields).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

func (h *H) t41QaToWO(c *gin.Context) {
	row, ok := h.t41LoadQa(c)
	if !ok {
		return
	}
	if row.WorkOrderID != 0 || row.Status == "rectifying" {
		resp.Fail(c, http.StatusBadRequest, "该质检问题已派发工单，不能重复派单")
		return
	}
	if row.Status != "open" {
		resp.Fail(c, http.StatusBadRequest, "只有未闭环的质检问题可以派单")
		return
	}
	label := map[string]string{
		"reverse_slope": "逆坡", "dia_mismatch": "管径突变", "orphan_manhole": "孤立井", "cross_connect": "雨污混接",
	}[row.IssueType]
	if label == "" {
		label = row.IssueType
	}
	prio := 3
	if row.Severity == "high" {
		prio = 1
	} else if row.Severity == "medium" {
		prio = 2
	}
	wo := model.WorkOrder{
		Code: fmt.Sprintf("T41Q%06d", row.ID), PlantID: row.PlantID, OrgPath: h.bizPlantOrgPath(row.PlantID),
		Type: "维修", Title: fmt.Sprintf("一管一档%s整改 %s", label, row.PipeCode),
		Content: row.Detail, Priority: prio, Status: "pending", Creator: t41DrainActor(c),
	}
	due := time.Now().AddDate(0, 0, 14)
	wo.DueAt = &due
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		return tx.Model(row).Updates(map[string]any{"work_order_id": wo.ID, "rec_state": "rectifying"}).Error
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, gin.H{"issue": row, "workOrder": wo})
}

// ---------------------------------------------------------------- CCTV

func (h *H) t41CctvCatalog(c *gin.Context) {
	type item struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		MaxLevel int    `json:"maxLevel"`
	}
	var structural, functional []item
	for _, s := range t41Catalog() {
		it := item{Code: s.Code, Name: s.Name, Kind: s.Kind, MaxLevel: s.maxLevel()}
		if s.Kind == "functional" {
			functional = append(functional, it)
		} else {
			structural = append(structural, it)
		}
	}
	resp.OK(c, gin.H{"structural": structural, "functional": functional, "caliber": t41CjjCaliber})
}

func (h *H) t41CctvList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41CctvInspection{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41CctvInspection{}, "total": 0, "caliber": t41CjjCaliber})
		return
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("rec_state = ?", v)
	}
	if v := strings.TrimSpace(c.Query("pipeGrade")); v != "" {
		q = q.Where("pipe_grade = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []T41CctvInspection
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total, "page": p, "size": s, "caliber": t41CjjCaliber})
}

func (h *H) t41LoadCctv(c *gin.Context) (*T41CctvInspection, bool) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return nil, false
	}
	var row T41CctvInspection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "检测单不存在")
		return nil, false
	}
	if !h.t41Allow(c, row.PlantID) {
		return nil, false
	}
	return &row, true
}

func (h *H) t41CctvPack(row *T41CctvInspection) gin.H {
	var defs []T41CctvDefect
	h.DB.Where("inspection_id = ?", row.ID).Order("distance_m, id").Find(&defs)
	return gin.H{"inspection": row, "defects": defs, "caliber": t41CjjCaliber}
}

func (h *H) t41CctvGet(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	resp.OK(c, h.t41CctvPack(row))
}

func (h *H) t41CctvCreate(c *gin.Context) {
	var in struct {
		PlantID     uint   `json:"plantId"`
		PipeID      uint   `json:"pipeId"`
		Inspector   string `json:"inspector"`
		InspectDate string `json:"inspectDate"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	if in.PipeID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择管段")
		return
	}
	var seg model.PipeSegment
	if err := h.DB.First(&seg, in.PipeID).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "管段不存在")
		return
	}
	if in.PlantID != 0 && in.PlantID != seg.PlantID {
		resp.Fail(c, http.StatusBadRequest, "管段不属于所选厂站")
		return
	}
	if !h.t41Allow(c, seg.PlantID) {
		return
	}
	if seg.Diameter <= 0 || seg.Length <= 0 {
		resp.Fail(c, http.StatusBadRequest, "管段档案缺少管径或长度，不能建立检测单")
		return
	}
	inspector := strings.TrimSpace(in.Inspector)
	if inspector == "" {
		inspector = t41DrainActor(c)
	}
	if t41RuneLen(inspector) > 64 {
		resp.Fail(c, http.StatusBadRequest, "检测人不能超过 64 字")
		return
	}
	insDate := time.Now()
	if strings.TrimSpace(in.InspectDate) != "" {
		t, err := t41DrainParseTime(in.InspectDate, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "检测日期格式不正确")
			return
		}
		insDate = t
	}
	row := T41CctvInspection{
		InspectCode: fmt.Sprintf("T41C-%d-%d", seg.PlantID, time.Now().UnixNano()%1000000000000),
		PlantID:     seg.PlantID, PipeID: seg.ID, PipeCode: seg.Code, Material: seg.Material,
		DiameterMm: seg.Diameter, LengthM: seg.Length, Inspector: inspector, InspectDate: insDate,
		PipeGrade: "Ⅰ", RepairAdvice: t41Advice(0, 0, "Ⅰ", "Ⅰ", "Ⅰ"), Status: "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		t41Fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t41CctvUpdate(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	if row.Status == "repaired" {
		resp.Fail(c, http.StatusBadRequest, "已修复的检测单不能再改")
		return
	}
	var in struct {
		Inspector   string `json:"inspector"`
		InspectDate string `json:"inspectDate"`
		Status      string `json:"status"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	fields := map[string]any{}
	if v := strings.TrimSpace(in.Inspector); v != "" {
		if t41RuneLen(v) > 64 {
			resp.Fail(c, http.StatusBadRequest, "检测人不能超过 64 字")
			return
		}
		fields["inspector"] = v
	}
	if v := strings.TrimSpace(in.InspectDate); v != "" {
		t, err := t41DrainParseTime(v, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "检测日期格式不正确")
			return
		}
		fields["inspect_date"] = t
	}
	if v := strings.TrimSpace(in.Status); v != "" {
		if v != "repaired" || (row.Status != "dispatched" && row.Status != "evaluated") {
			resp.Fail(c, http.StatusBadRequest, "只能把已评估或已派单的检测单标记为已修复")
			return
		}
		fields["rec_state"] = "repaired"
	}
	if len(fields) == 0 {
		resp.OK(c, h.t41CctvPack(row))
		return
	}
	if err := h.DB.Model(row).Updates(fields).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, h.t41CctvPack(row))
}

func (h *H) t41CctvAddDefect(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	if row.Status == "repaired" {
		resp.Fail(c, http.StatusBadRequest, "已修复的检测单不能再录入缺陷")
		return
	}
	var in struct {
		Kind        string  `json:"kind"`
		DefectCode  string  `json:"defectCode"`
		DefectLevel int     `json:"defectLevel"`
		DistanceM   float64 `json:"distanceM"`
		ClockPos    string  `json:"clockPos"`
		PhotoRef    string  `json:"photoRef"`
		Remark      string  `json:"remark"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	_, spec, err := t41DefectScore(in.DefectCode, in.DefectLevel)
	if err != nil {
		t41Fail(c, err)
		return
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = spec.Kind
	}
	if kind != spec.Kind {
		resp.Fail(c, http.StatusBadRequest, "缺陷类别与代码不符")
		return
	}
	if in.DistanceM < 0 {
		resp.Fail(c, http.StatusBadRequest, "缺陷距离不能为负")
		return
	}
	if row.LengthM > 0 && in.DistanceM > row.LengthM+0.001 {
		resp.Fail(c, http.StatusBadRequest, "缺陷距离超出管段长度")
		return
	}
	if t41RuneLen(in.ClockPos) > 16 || t41RuneLen(in.PhotoRef) > 255 || t41RuneLen(in.Remark) > 255 {
		resp.Fail(c, http.StatusBadRequest, "时钟位置、照片或备注超长")
		return
	}
	def := T41CctvDefect{
		InspectionID: row.ID, Kind: kind, DefectCode: spec.Code, DefectName: spec.Name,
		DefectLevel: in.DefectLevel, DistanceM: in.DistanceM, ClockPos: strings.TrimSpace(in.ClockPos),
		PhotoRef: strings.TrimSpace(in.PhotoRef), Remark: strings.TrimSpace(in.Remark),
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&def).Error; err != nil {
			return err
		}
		return t41ApplyEval(tx, row, "")
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, h.t41CctvPack(row))
}

func (h *H) t41CctvRemoveDefect(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	if row.Status == "repaired" {
		resp.Fail(c, http.StatusBadRequest, "已修复的检测单不能删除缺陷")
		return
	}
	defID, ok := t41DrainID(c, "defectId")
	if !ok {
		return
	}
	var def T41CctvDefect
	if err := h.DB.First(&def, defID).Error; err != nil || def.InspectionID != row.ID {
		resp.Fail(c, http.StatusNotFound, "缺陷不存在")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&def).Error; err != nil {
			return err
		}
		return t41ApplyEval(tx, row, "")
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, h.t41CctvPack(row))
}

func (h *H) t41CctvEvaluate(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	if row.Status == "repaired" {
		resp.Fail(c, http.StatusBadRequest, "已修复的检测单不能重新结算")
		return
	}
	next := ""
	if row.Status == "draft" {
		next = "evaluated"
	}
	if err := h.DB.Transaction(func(tx *gorm.DB) error { return t41ApplyEval(tx, row, next) }); err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, h.t41CctvPack(row))
}

func (h *H) t41CctvToWO(c *gin.Context) {
	row, ok := h.t41LoadCctv(c)
	if !ok {
		return
	}
	var defs []T41CctvDefect
	h.DB.Where("inspection_id = ?", row.ID).Find(&defs)
	if row.WorkOrderID != 0 || row.Status == "dispatched" || row.Status == "repaired" {
		resp.Fail(c, http.StatusBadRequest, "该检测单已派发修复工单，不能重复派单")
		return
	}
	high := t41HasLevel4(defs)
	if row.PipeGrade != "Ⅲ" && row.PipeGrade != "Ⅳ" && !high {
		if row.PipeGrade == "Ⅰ" {
			resp.Fail(c, http.StatusBadRequest, "Ⅰ级正常管段不能派发修复工单")
			return
		}
		resp.Fail(c, http.StatusBadRequest, "仅Ⅲ级、Ⅳ级管段或含 4 级高危缺陷时允许派发修复工单")
		return
	}
	prio := 2
	days := 30
	if row.PipeGrade == "Ⅳ" || high {
		prio = 1
		days = 7
	}
	due := time.Now().AddDate(0, 0, days)
	wo := model.WorkOrder{
		Code: fmt.Sprintf("T41C%06d", row.ID), PlantID: row.PlantID, OrgPath: h.bizPlantOrgPath(row.PlantID),
		Type: "维修", Title: fmt.Sprintf("CCTV %s级管段修复 %s", row.PipeGrade, row.PipeCode),
		Content:  fmt.Sprintf("%s 概算 %.2f 元。%s", row.InspectCode, row.EstCostYuan, row.RepairAdvice),
		Priority: prio, Status: "pending", Creator: t41DrainActor(c), DueAt: &due,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		row.WorkOrderID = wo.ID
		row.WorkOrderCode = wo.Code
		row.Status = "dispatched"
		return tx.Model(row).Updates(map[string]any{
			"work_order_id": wo.ID, "work_order_code": wo.Code, "rec_state": "dispatched",
		}).Error
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, gin.H{"inspection": row, "workOrder": wo, "caliber": t41CjjCaliber})
}

// ---------------------------------------------------------------- 排水许可

func t41PermitBizOK(v string) bool {
	switch v {
	case "new", "renew", "change", "cancel":
		return true
	default:
		return false
	}
}

func (h *H) t41DrainPermitList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41DrainPermit{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41DrainPermit{}, "total": 0})
		return
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("rec_state = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []T41DrainPermit
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total, "page": p, "size": s})
}

func (h *H) t41DrainLoadPermit(c *gin.Context) (*T41DrainPermit, bool) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return nil, false
	}
	var row T41DrainPermit
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "许可申请不存在")
		return nil, false
	}
	if !h.t41Allow(c, row.PlantID) {
		return nil, false
	}
	return &row, true
}

func (h *H) t41DrainPermitCreate(c *gin.Context) {
	var in struct {
		PermitNo      string  `json:"permitNo"`
		PlantID       uint    `json:"plantId"`
		HouseholdID   uint    `json:"householdId"`
		BizType       string  `json:"bizType"`
		DrainCategory string  `json:"drainCategory"`
		MaxFlowTpd    float64 `json:"maxFlowTpd"`
		ExpireAt      string  `json:"expireAt"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	if !t41PermitBizOK(in.BizType) {
		resp.Fail(c, http.StatusBadRequest, "许可业务类型必须是新办、延续、变更或注销")
		return
	}
	var hh model.Household
	if err := h.DB.First(&hh, in.HouseholdID).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "排水户不存在")
		return
	}
	if in.PlantID != 0 && in.PlantID != hh.PlantID {
		resp.Fail(c, http.StatusBadRequest, "排水户不属于所选厂站")
		return
	}
	if !h.t41Allow(c, hh.PlantID) {
		return
	}
	if in.BizType != "cancel" && in.MaxFlowTpd <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写大于 0 的日排水量")
		return
	}
	if in.MaxFlowTpd < 0 {
		resp.Fail(c, http.StatusBadRequest, "日排水量不能为负")
		return
	}
	cat := strings.TrimSpace(in.DrainCategory)
	if cat == "" || t41RuneLen(cat) > 32 {
		resp.Fail(c, http.StatusBadRequest, "请填写排水类别")
		return
	}
	var exp *time.Time
	if in.BizType != "cancel" {
		t, err := t41DrainParseTime(in.ExpireAt, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "请填写许可有效期")
			return
		}
		exp = &t
	}
	no := strings.TrimSpace(in.PermitNo)
	if no == "" {
		no = fmt.Sprintf("T41XK-%d-%d", hh.PlantID, time.Now().UnixNano()%1000000000000)
	}
	if t41RuneLen(no) > 64 {
		resp.Fail(c, http.StatusBadRequest, "许可证编号过长")
		return
	}
	row := T41DrainPermit{
		PermitNo: no, PlantID: hh.PlantID, HouseholdID: hh.ID, HouseholdName: hh.Name,
		BizType: in.BizType, DrainCategory: cat, MaxFlowTpd: in.MaxFlowTpd, ExpireAt: exp, Status: "submitted",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "许可证编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41DrainPermitUpdate(c *gin.Context) {
	row, ok := h.t41DrainLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "只有待受理的申请可以修改")
		return
	}
	var in struct {
		DrainCategory string  `json:"drainCategory"`
		MaxFlowTpd    float64 `json:"maxFlowTpd"`
		ExpireAt      string  `json:"expireAt"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	fields := map[string]any{}
	if v := strings.TrimSpace(in.DrainCategory); v != "" {
		if t41RuneLen(v) > 32 {
			resp.Fail(c, http.StatusBadRequest, "排水类别过长")
			return
		}
		fields["drain_category"] = v
	}
	if in.MaxFlowTpd > 0 {
		fields["max_flow_tpd"] = in.MaxFlowTpd
	}
	if v := strings.TrimSpace(in.ExpireAt); v != "" {
		t, err := t41DrainParseTime(v, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "有效期格式不正确")
			return
		}
		fields["expire_at"] = t
	}
	if len(fields) > 0 {
		if err := h.DB.Model(row).Updates(fields).Error; err != nil {
			t41Fail(c, err)
			return
		}
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

func t41SyncHousehold(tx *gorm.DB, permit *T41DrainPermit) error {
	var hh model.Household
	if err := tx.First(&hh, permit.HouseholdID).Error; err != nil {
		return t41User("排水户不存在，不能签发许可")
	}
	if hh.PlantID != permit.PlantID {
		return t41User("排水户与许可厂站不一致")
	}
	if permit.BizType == "cancel" {
		// 用 SQL 写 NULL。map 里的表达式在时间字段上不会把原有效期清掉。
		res := tx.Exec("UPDATE households SET permit = ?, permit_to = NULL WHERE id = ?", "注销", hh.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t41User("排水户不存在，不能签发许可")
		}
		return nil
	}
	if permit.ExpireAt == nil {
		return t41User("缺少许可有效期，不能签发")
	}
	return tx.Model(&hh).Updates(map[string]any{"permit": "有效", "permit_to": permit.ExpireAt}).Error
}

func (h *H) t41PermitDecide(c *gin.Context) {
	row, ok := h.t41DrainLoadPermit(c)
	if !ok {
		return
	}
	var in struct {
		Status   string `json:"status"`
		Approver string `json:"approver"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	next := strings.TrimSpace(in.Status)
	allow := map[string]map[string]bool{
		"submitted": {"reviewing": true, "rejected": true},
		"reviewing": {"approved": true, "rejected": true},
	}
	if !allow[row.Status][next] {
		resp.Fail(c, http.StatusBadRequest, "许可状态不能这样变更")
		return
	}
	approver := strings.TrimSpace(in.Approver)
	if approver == "" {
		approver = t41DrainActor(c)
	}
	if next != "reviewing" && approver == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写审批人")
		return
	}
	now := time.Now()
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if next == "approved" {
			if err := t41SyncHousehold(tx, row); err != nil {
				return err
			}
		}
		fields := map[string]any{"rec_state": next, "approver": approver}
		if next == "approved" || next == "rejected" {
			fields["approved_at"] = now
		}
		return tx.Model(row).Updates(fields).Error
	})
	if err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	var hh model.Household
	h.DB.First(&hh, row.HouseholdID)
	resp.OK(c, gin.H{"permit": row, "household": hh})
}

// ---------------------------------------------------------------- 隔油池

func t41GreaseStatus(next *time.Time, now time.Time) string {
	if next == nil {
		return "normal"
	}
	if next.Before(now) {
		return "overdue"
	}
	if next.Before(now.AddDate(0, 0, 15)) {
		return "due_soon"
	}
	return "normal"
}

func (h *H) t41RefreshGrease(rows []T41GreaseTrap) []T41GreaseTrap {
	now := time.Now()
	for i := range rows {
		st := t41GreaseStatus(rows[i].NextCleanAt, now)
		if st != rows[i].Status {
			rows[i].Status = st
			h.DB.Model(&rows[i]).Update("rec_state", st)
		}
	}
	return rows
}

func (h *H) t41GreaseList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41GreaseTrap{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41GreaseTrap{}, "total": 0})
		return
	}
	var total int64
	q.Count(&total)
	var list []T41GreaseTrap
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": h.t41RefreshGrease(list), "total": total, "page": p, "size": s})
}

func (h *H) t41GreaseCreate(c *gin.Context) {
	var in struct {
		PlantID     uint    `json:"plantId"`
		HouseholdID uint    `json:"householdId"`
		CapacityM3  float64 `json:"capacityM3"`
		NextCleanAt string  `json:"nextCleanAt"`
		CleanVendor string  `json:"cleanVendor"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	var hh model.Household
	if err := h.DB.First(&hh, in.HouseholdID).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "排水户不存在")
		return
	}
	if in.PlantID != 0 && in.PlantID != hh.PlantID {
		resp.Fail(c, http.StatusBadRequest, "排水户不属于所选厂站")
		return
	}
	if !h.t41Allow(c, hh.PlantID) {
		return
	}
	if in.CapacityM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写大于 0 的隔油池容积")
		return
	}
	var next *time.Time
	if strings.TrimSpace(in.NextCleanAt) != "" {
		t, err := t41DrainParseTime(in.NextCleanAt, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "下次清掏日期格式不正确")
			return
		}
		next = &t
	}
	row := T41GreaseTrap{
		PlantID: hh.PlantID, HouseholdID: hh.ID, HouseholdName: hh.Name, CapacityM3: in.CapacityM3,
		NextCleanAt: next, CleanVendor: strings.TrimSpace(in.CleanVendor), Status: t41GreaseStatus(next, time.Now()),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		t41Fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t41LoadGrease(c *gin.Context) (*T41GreaseTrap, bool) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return nil, false
	}
	var row T41GreaseTrap
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "隔油池台账不存在")
		return nil, false
	}
	if !h.t41Allow(c, row.PlantID) {
		return nil, false
	}
	return &row, true
}

func (h *H) t41GreaseUpdate(c *gin.Context) {
	row, ok := h.t41LoadGrease(c)
	if !ok {
		return
	}
	var in struct {
		CapacityM3  float64 `json:"capacityM3"`
		CleanVendor string  `json:"cleanVendor"`
		NextCleanAt string  `json:"nextCleanAt"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	fields := map[string]any{}
	if in.CapacityM3 > 0 {
		fields["capacity_m3"] = in.CapacityM3
	}
	if v := strings.TrimSpace(in.CleanVendor); v != "" {
		fields["clean_vendor"] = v
	}
	if v := strings.TrimSpace(in.NextCleanAt); v != "" {
		t, err := t41DrainParseTime(v, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "下次清掏日期格式不正确")
			return
		}
		fields["next_clean_at"] = t
		fields["rec_state"] = t41GreaseStatus(&t, time.Now())
	}
	if len(fields) > 0 {
		if err := h.DB.Model(row).Updates(fields).Error; err != nil {
			t41Fail(c, err)
			return
		}
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

func (h *H) t41GreaseClean(c *gin.Context) {
	row, ok := h.t41LoadGrease(c)
	if !ok {
		return
	}
	var in struct {
		CleanAt     string  `json:"cleanAt"`
		NextCleanAt string  `json:"nextCleanAt"`
		CleanVendor string  `json:"cleanVendor"`
		SludgeKg    float64 `json:"sludgeKg"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	if in.SludgeKg < 0 {
		resp.Fail(c, http.StatusBadRequest, "清掏污泥量不能为负")
		return
	}
	cleanAt, err := t41DrainParseTime(in.CleanAt, true)
	if err != nil {
		cleanAt = time.Now()
	}
	nextAt, err := t41DrainParseTime(in.NextCleanAt, true)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "请填写下次清掏日期")
		return
	}
	vendor := strings.TrimSpace(in.CleanVendor)
	if vendor == "" {
		vendor = row.CleanVendor
	}
	fields := map[string]any{
		"last_clean_at": cleanAt, "next_clean_at": nextAt, "clean_vendor": vendor,
		"sludge_kg": in.SludgeKg, "rec_state": t41GreaseStatus(&nextAt, time.Now()),
	}
	if err := h.DB.Model(row).Updates(fields).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 执法

func (h *H) t41EnfList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41DrainEnforcement{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41DrainEnforcement{}, "total": 0})
		return
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("rec_state = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []T41DrainEnforcement
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total, "page": p, "size": s})
}

func (h *H) t41EnfCreate(c *gin.Context) {
	var in struct {
		CaseNo        string  `json:"caseNo"`
		PlantID       uint    `json:"plantId"`
		HouseholdID   uint    `json:"householdId"`
		ViolationType string  `json:"violationType"`
		DeductPoints  int     `json:"deductPoints"`
		FineYuan      float64 `json:"fineYuan"`
		DeadlineAt    string  `json:"deadlineAt"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	var hh model.Household
	if err := h.DB.First(&hh, in.HouseholdID).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "排水户不存在")
		return
	}
	if in.PlantID != 0 && in.PlantID != hh.PlantID {
		resp.Fail(c, http.StatusBadRequest, "排水户不属于所选厂站")
		return
	}
	if !h.t41Allow(c, hh.PlantID) {
		return
	}
	kind := strings.TrimSpace(in.ViolationType)
	if kind == "" || t41RuneLen(kind) > 64 {
		resp.Fail(c, http.StatusBadRequest, "请填写违法类型")
		return
	}
	if in.DeductPoints < 0 || in.FineYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "扣分和罚款不能为负")
		return
	}
	var deadline *time.Time
	if strings.TrimSpace(in.DeadlineAt) != "" {
		t, err := t41DrainParseTime(in.DeadlineAt, true)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, "整改期限格式不正确")
			return
		}
		deadline = &t
	}
	no := strings.TrimSpace(in.CaseNo)
	if no == "" {
		no = fmt.Sprintf("T41ZF-%d-%d", hh.PlantID, time.Now().UnixNano()%1000000000000)
	}
	row := T41DrainEnforcement{
		CaseNo: no, PlantID: hh.PlantID, HouseholdID: hh.ID, HouseholdName: hh.Name,
		ViolationType: kind, DeductPoints: in.DeductPoints, FineYuan: in.FineYuan,
		DeadlineAt: deadline, Status: "issued",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "案件编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41EnfUpdate(c *gin.Context) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return
	}
	var row T41DrainEnforcement
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "执法案件不存在")
		return
	}
	if !h.t41Allow(c, row.PlantID) {
		return
	}
	var in struct {
		Status       string   `json:"status"`
		DeductPoints *int     `json:"deductPoints"`
		FineYuan     *float64 `json:"fineYuan"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	next := strings.TrimSpace(in.Status)
	if next == "" {
		next = row.Status
	}
	flow := map[string]map[string]bool{
		"issued":     {"issued": true, "rectifying": true, "closed": true},
		"rectifying": {"rectifying": true, "verified": true},
		"verified":   {"verified": true, "closed": true},
		"closed":     {"closed": true},
	}
	if !flow[row.Status][next] {
		resp.Fail(c, http.StatusBadRequest, "执法状态不能这样变更")
		return
	}
	fields := map[string]any{"rec_state": next}
	if in.DeductPoints != nil {
		if *in.DeductPoints < 0 {
			resp.Fail(c, http.StatusBadRequest, "扣分不能为负")
			return
		}
		fields["deduct_points"] = *in.DeductPoints
	}
	if in.FineYuan != nil {
		if *in.FineYuan < 0 {
			resp.Fail(c, http.StatusBadRequest, "罚款不能为负")
			return
		}
		fields["fine_yuan"] = *in.FineYuan
	}
	if err := h.DB.Model(&row).Updates(fields).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(&row, row.ID)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 排口查测溯治

func t41OutfallProgress(row *T41OutfallRemediation) string {
	if row.Status == "closed" {
		return "closed"
	}
	switch {
	case row.StepCheck && row.StepMeasure && row.StepTrace && row.StepGovern:
		return "governing"
	case row.StepCheck && row.StepMeasure && row.StepTrace:
		return "governing"
	case row.StepCheck && row.StepMeasure:
		return "tracing"
	case row.StepCheck:
		return "measuring"
	default:
		return "checking"
	}
}

func (h *H) t41OutfallList(c *gin.Context) {
	p, s := bizPageArgs(c)
	q := h.DB.Model(&T41OutfallRemediation{})
	if pid, filtered, ok := h.t41FilterPlant(c); !ok {
		return
	} else if filtered {
		q = q.Where("plant_id = ?", pid)
	} else if ids := h.t41VisiblePlants(c); len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	} else {
		resp.OK(c, gin.H{"list": []T41OutfallRemediation{}, "total": 0})
		return
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("rec_state = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []T41OutfallRemediation
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total, "page": p, "size": s})
}

func (h *H) t41OutfallCreate(c *gin.Context) {
	var in struct {
		OutfallCode string `json:"outfallCode"`
		OutfallName string `json:"outfallName"`
		PlantID     uint   `json:"plantId"`
		RiverName   string `json:"riverName"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	if !h.t41Allow(c, in.PlantID) {
		return
	}
	code := strings.TrimSpace(in.OutfallCode)
	name := strings.TrimSpace(in.OutfallName)
	river := strings.TrimSpace(in.RiverName)
	if code == "" || name == "" || river == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写排口编号、名称和河道")
		return
	}
	row := T41OutfallRemediation{
		OutfallCode: code, OutfallName: name, PlantID: in.PlantID, RiverName: river, Status: "checking",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "排口编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41LoadOutfall(c *gin.Context) (*T41OutfallRemediation, bool) {
	id, ok := t41DrainID(c, "id")
	if !ok {
		return nil, false
	}
	var row T41OutfallRemediation
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "排口整治记录不存在")
		return nil, false
	}
	if !h.t41Allow(c, row.PlantID) {
		return nil, false
	}
	return &row, true
}

func (h *H) t41OutfallStep(c *gin.Context) {
	row, ok := h.t41LoadOutfall(c)
	if !ok {
		return
	}
	if row.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "已销号的排口不能再改步骤")
		return
	}
	var in struct {
		Step   string `json:"step"`
		Note   string `json:"note"`
		DoneAt string `json:"doneAt"`
	}
	if !t41DrainBind(c, &in) {
		return
	}
	note := strings.TrimSpace(in.Note)
	if note == "" || t41RuneLen(note) > 255 {
		resp.Fail(c, http.StatusBadRequest, "请填写不超过 255 字的本步结论")
		return
	}
	done, err := t41DrainParseTime(in.DoneAt, true)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "请填写本步完成时间")
		return
	}
	order := []string{"check", "measure", "trace", "govern"}
	idx := -1
	for i, s := range order {
		if s == in.Step {
			idx = i
		}
	}
	if idx < 0 {
		resp.Fail(c, http.StatusBadRequest, "步骤只能是查、测、溯、治")
		return
	}
	doneFlags := []bool{row.StepCheck, row.StepMeasure, row.StepTrace, row.StepGovern}
	for i := 0; i < idx; i++ {
		if !doneFlags[i] {
			resp.Fail(c, http.StatusBadRequest, "请按查、测、溯、治的顺序推进")
			return
		}
	}
	fields := map[string]any{}
	switch in.Step {
	case "check":
		row.StepCheck, row.CheckNote, row.CheckAt = true, note, &done
		fields["step_check"], fields["check_note"], fields["check_at"] = true, note, done
	case "measure":
		row.StepMeasure, row.MeasureNote, row.MeasureAt = true, note, &done
		fields["step_measure"], fields["measure_note"], fields["measure_at"] = true, note, done
	case "trace":
		row.StepTrace, row.TraceNote, row.TraceAt = true, note, &done
		fields["step_trace"], fields["trace_note"], fields["trace_at"] = true, note, done
	case "govern":
		row.StepGovern, row.GovernNote, row.GovernAt = true, note, &done
		fields["step_govern"], fields["govern_note"], fields["govern_at"] = true, note, done
	}
	row.Status = t41OutfallProgress(row)
	fields["rec_state"] = row.Status
	if err := h.DB.Model(row).Updates(fields).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

func t41OutfallReady(row *T41OutfallRemediation) error {
	if !row.StepCheck || !row.StepMeasure || !row.StepTrace || !row.StepGovern {
		return t41User("查、测、溯、治四步尚未全部完成，禁止销号")
	}
	if strings.TrimSpace(row.CheckNote) == "" || strings.TrimSpace(row.MeasureNote) == "" ||
		strings.TrimSpace(row.TraceNote) == "" || strings.TrimSpace(row.GovernNote) == "" ||
		row.CheckAt == nil || row.MeasureAt == nil || row.TraceAt == nil || row.GovernAt == nil {
		return t41User("查测溯治任一步结论或完成时间为空，禁止销号")
	}
	return nil
}

func (h *H) t41OutfallClose(c *gin.Context) {
	row, ok := h.t41LoadOutfall(c)
	if !ok {
		return
	}
	if row.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该排口已销号，不能重复销号")
		return
	}
	if err := t41OutfallReady(row); err != nil {
		t41Fail(c, err)
		return
	}
	now := time.Now()
	if err := h.DB.Model(row).Updates(map[string]any{"rec_state": "closed", "closed_at": now}).Error; err != nil {
		t41Fail(c, err)
		return
	}
	h.DB.First(row, row.ID)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 演示校准

// PolishT41DrainageOpsDemoData 在已有厂站和管段的库上幂等写入排水监管演示台账。空库直接返回。
func PolishT41DrainageOpsDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&model.PipeSegment{}) || !db.Migrator().HasTable(&model.Manhole{}) {
		return nil
	}
	var plants, pipes int64
	if err := db.Model(&model.Plant{}).Count(&plants).Error; err != nil {
		return err
	}
	if err := db.Model(&model.PipeSegment{}).Count(&pipes).Error; err != nil {
		return err
	}
	if plants == 0 || pipes == 0 {
		return nil
	}
	if err := db.AutoMigrate(&T41PipeQaIssue{}, &T41CctvInspection{}, &T41CctvDefect{}, &T41DrainPermit{}, &T41GreaseTrap{}, &T41DrainEnforcement{}, &T41OutfallRemediation{}); err != nil {
		return err
	}
	var pipe model.PipeSegment
	if err := db.Order("id").First(&pipe).Error; err != nil {
		return nil
	}
	var plant model.Plant
	if err := db.First(&plant, pipe.PlantID).Error; err != nil {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return t41WriteDemo(tx, plant, pipe)
	})
}

type t41DemoDefect struct {
	Code  string
	Level int
	Dist  float64
}

type t41DemoCctv struct {
	Suffix   string
	Diameter int
	Length   float64
	Material string
	Defects  []t41DemoDefect
}

func t41WriteDemo(tx *gorm.DB, plant model.Plant, pipe model.PipeSegment) error {
	now := time.Now()
	samples := []t41QaDraft{
		{plant.ID, pipe.ID, pipe.Code, "reverse_slope", "演示校准：非压力管坡度为负，判定逆坡。", "DEMO-REV"},
		{plant.ID, pipe.ID, pipe.Code, "dia_mismatch", "演示校准：下游管径较上游缩小超过阈值，判定管径突变。", "DEMO-DIA"},
		{plant.ID, 0, "DEMO-MH", "orphan_manhole", "演示校准：检查井未被管段引用，判定孤立井。", "DEMO-MH"},
		{plant.ID, pipe.ID, pipe.Code, "cross_connect", "演示校准：雨水井与污水井直接连通，判定雨污混接。", "DEMO-MIX"},
	}
	for _, s := range samples {
		if _, err := t41QaInsert(tx, s, now); err != nil {
			return err
		}
	}
	inspections := []t41DemoCctv{
		{"1", 300, 18, "HDPE", []t41DemoDefect{{"PL", 1, 2}, {"CJ", 1, 9}}},
		{"2", 400, 22, "HDPE", []t41DemoDefect{{"PL", 2, 4}, {"BX", 1, 15}, {"CJ", 2, 8}}},
		{"3", 500, 28, "混凝土", []t41DemoDefect{{"PL", 4, 3}, {"BX", 1, 10}, {"CJ", 2, 6}}},
		{"4", 800, 36, "混凝土", []t41DemoDefect{{"PL", 4, 5}, {"BX", 2, 12}, {"SG", 4, 8}, {"CJ", 3, 20}}},
		{"W", 600, 30, "HDPE", []t41DemoDefect{{"PL", 2, 1}, {"BX", 2, 2.2}}},
	}
	for _, spec := range inspections {
		if err := t41EnsureDemoCctv(tx, plant.ID, pipe, spec, now); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasTable(&model.Household{}) {
		return t41EnsureDemoOutfalls(tx, plant.ID, now)
	}
	var hh model.Household
	if err := tx.Where("plant_id = ?", plant.ID).Order("id").Limit(1).Find(&hh).Error; err != nil {
		return err
	}
	if hh.ID == 0 {
		return t41EnsureDemoOutfalls(tx, plant.ID, now)
	}
	if err := t41EnsureDemoPermit(tx, plant.ID, hh, now); err != nil {
		return err
	}
	if err := t41EnsureDemoGrease(tx, hh, now); err != nil {
		return err
	}
	if err := t41EnsureDemoEnf(tx, hh, now); err != nil {
		return err
	}
	return t41EnsureDemoOutfalls(tx, plant.ID, now)
}

func t41EnsureDemoCctv(tx *gorm.DB, plantID uint, pipe model.PipeSegment, spec t41DemoCctv, now time.Time) error {
	code := fmt.Sprintf("T41CCTV-DEMO-P%d-%s", plantID, spec.Suffix)
	var row T41CctvInspection
	if err := tx.Where("inspect_code = ?", code).Limit(1).Find(&row).Error; err != nil {
		return err
	}
	if row.ID != 0 {
		return nil
	}
	row = T41CctvInspection{
		InspectCode: code, PlantID: plantID, PipeID: pipe.ID, PipeCode: pipe.Code, Material: spec.Material,
		DiameterMm: spec.Diameter, LengthM: spec.Length, Inspector: "演示检测员", InspectDate: now,
		Status: "evaluated",
	}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	for _, d := range spec.Defects {
		scoreSpec, ok := t41SpecOf(d.Code)
		if !ok {
			return fmt.Errorf("演示缺陷代码无效")
		}
		def := T41CctvDefect{
			InspectionID: row.ID, Kind: scoreSpec.Kind, DefectCode: scoreSpec.Code, DefectName: scoreSpec.Name,
			DefectLevel: d.Level, DistanceM: d.Dist, ClockPos: "03", Remark: "演示校准缺陷",
		}
		if err := tx.Create(&def).Error; err != nil {
			return err
		}
	}
	return t41ApplyEval(tx, &row, "evaluated")
}

func t41EnsureDemoPermit(tx *gorm.DB, plantID uint, hh model.Household, now time.Time) error {
	code := fmt.Sprintf("T41XK-DEMO-P%d-NEW", plantID)
	var row T41DrainPermit
	if err := tx.Where("permit_no = ?", code).Limit(1).Find(&row).Error; err != nil {
		return err
	}
	if row.ID != 0 {
		return nil
	}
	exp := now.AddDate(1, 0, 0)
	row = T41DrainPermit{
		PermitNo: code, PlantID: plantID, HouseholdID: hh.ID, HouseholdName: hh.Name,
		BizType: "new", DrainCategory: "餐饮废水", MaxFlowTpd: 12.5, ExpireAt: &exp, Status: "submitted",
	}
	return tx.Create(&row).Error
}

func t41EnsureDemoGrease(tx *gorm.DB, hh model.Household, now time.Time) error {
	type spec struct {
		suffix string
		next   time.Time
		kg     float64
	}
	rows := []spec{
		{"N", now.AddDate(0, 0, 40), 18},
		{"S", now.AddDate(0, 0, 5), 26},
		{"O", now.AddDate(0, 0, -3), 41},
	}
	for _, s := range rows {
		var n int64
		key := fmt.Sprintf("%d-%d-%s", hh.PlantID, hh.ID, s.suffix)
		tx.Model(&T41GreaseTrap{}).Where("clean_vendor = ?", "演示清掏-"+key).Count(&n)
		if n > 0 {
			continue
		}
		next := s.next
		last := now.AddDate(0, 0, -20)
		row := T41GreaseTrap{
			PlantID: hh.PlantID, HouseholdID: hh.ID, HouseholdName: hh.Name, CapacityM3: 2.5,
			LastCleanAt: &last, NextCleanAt: &next, CleanVendor: "演示清掏-" + key, SludgeKg: s.kg,
			Status: t41GreaseStatus(&next, now),
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func t41EnsureDemoEnf(tx *gorm.DB, hh model.Household, now time.Time) error {
	type spec struct {
		suffix, status, kind string
		points               int
		fine                 float64
	}
	rows := []spec{
		{"1", "issued", "超许可排水", 6, 5000},
		{"2", "rectifying", "隔油设施停用", 8, 8000},
		{"3", "closed", "雨污混接", 4, 3000},
	}
	deadline := now.AddDate(0, 0, 15)
	for _, s := range rows {
		no := fmt.Sprintf("T41ZF-DEMO-P%d-%s", hh.PlantID, s.suffix)
		var n int64
		tx.Model(&T41DrainEnforcement{}).Where("case_no = ?", no).Count(&n)
		if n > 0 {
			continue
		}
		row := T41DrainEnforcement{
			CaseNo: no, PlantID: hh.PlantID, HouseholdID: hh.ID, HouseholdName: hh.Name,
			ViolationType: s.kind, DeductPoints: s.points, FineYuan: s.fine, DeadlineAt: &deadline, Status: s.status,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func t41EnsureDemoOutfalls(tx *gorm.DB, plantID uint, now time.Time) error {
	type spec struct {
		suffix, name, status string
		steps                int
		closed               bool
	}
	rows := []spec{
		{"1", "示范河待查排口", "checking", 0, false},
		{"2", "示范河检测排口", "measuring", 1, false},
		{"3", "示范河溯源排口", "tracing", 2, false},
		{"4", "示范河整治排口", "governing", 3, false},
		{"5", "示范河已销号排口", "closed", 4, true},
	}
	notes := []string{"现场核对排口位置与管径", "水质采样 COD 与氨氮已测", "上游排水户溯源完成", "封堵混接点并完成复测"}
	for _, s := range rows {
		code := fmt.Sprintf("T41PK-DEMO-P%d-%s", plantID, s.suffix)
		var n int64
		tx.Model(&T41OutfallRemediation{}).Where("outfall_code = ?", code).Count(&n)
		if n > 0 {
			continue
		}
		row := T41OutfallRemediation{
			OutfallCode: code, OutfallName: s.name, PlantID: plantID, RiverName: "示范河", Status: s.status,
		}
		at := now.AddDate(0, 0, -s.steps)
		if s.steps >= 1 {
			row.StepCheck, row.CheckNote, row.CheckAt = true, notes[0], &at
		}
		if s.steps >= 2 {
			t := at.Add(time.Hour)
			row.StepMeasure, row.MeasureNote, row.MeasureAt = true, notes[1], &t
		}
		if s.steps >= 3 {
			t := at.Add(2 * time.Hour)
			row.StepTrace, row.TraceNote, row.TraceAt = true, notes[2], &t
		}
		if s.steps >= 4 {
			t := at.Add(3 * time.Hour)
			row.StepGovern, row.GovernNote, row.GovernAt = true, notes[3], &t
		}
		if s.closed {
			t := at.Add(4 * time.Hour)
			row.ClosedAt = &t
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}
