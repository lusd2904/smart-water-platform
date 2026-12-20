package handler

// T43-02：数据血缘影响分析、指标版本锁定与质量扣分反向锁定月报闭环
// 1. 元数据血缘影响分析：基于 dp_assets 构建双向有向图，执行带 visited 防环保护的 BFS，关联 DpMetricJob 指标与月报风险判定；
// 2. 指标语义版本发布锁定：draft 编辑与 HTTP 400 锁定态硬门禁、事务内旧版 deprecated 切换及 dp_metric_jobs 同步、版本派生 fork；
// 3. 质量巡检调度与月报反向锁定：基于 dp_quality_scores 与 dp_quality_issues 实时核算扣分，自动建锁/解锁，提供 t43DataMonthlyUnlockBlock 联锁函数、集团特批硬门禁解锁与幂等整改工单派发。

import (
	"encoding/json"
	"errors"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT43DataGov(a) })
}

var (
	t43DataSeq               uint32
	t43DataErrIssueDispatched = errors.New("该质量问题已派发整改工单，禁止重复派单")
)

// ---------------------------------------------------------------- GORM 模型

// T43DataMetricVersion 指标语义版本发布锁定台账（关联 DpMetricJob.MetricCode）
type T43DataMetricVersion struct {
	model.Base
	MetricCode   string     `gorm:"size:64;index" json:"metricCode"`
	MetricName   string     `gorm:"size:128" json:"metricName"`
	VersionTag   string     `gorm:"size:24" json:"versionTag"`
	FormulaSql   string     `gorm:"type:text" json:"formulaSql"`
	CaliberDesc  string     `gorm:"size:512" json:"caliberDesc"`
	Status       string     `gorm:"size:16;index" json:"status"` // draft|locked|deprecated
	LockedBy     string     `gorm:"size:64" json:"lockedBy"`
	LockedAt     *time.Time `json:"lockedAt"`
	ChangeNote   string     `gorm:"size:255" json:"changeNote"`
	JobVersion   string     `gorm:"-" json:"jobVersion,omitempty"`
	JobPublished bool       `gorm:"-" json:"jobPublished"`
}

func (T43DataMetricVersion) TableName() string { return "t43_data_metric_versions" }

// T43DataQualityRun 质量定时/手动巡检调度记录
type T43DataQualityRun struct {
	model.Base
	RunCode         string    `gorm:"size:48;uniqueIndex" json:"runCode"`
	PlantID         uint      `gorm:"index" json:"plantId"`
	Month           string    `gorm:"size:7;index" json:"month"`
	TriggerMode     string    `gorm:"size:16" json:"triggerMode"` // manual|scheduled
	CompositeScore  float64   `json:"compositeScore"`
	OpenIssueCount  int       `json:"openIssueCount"`
	OpenSevereCount int       `json:"openSevereCount"`
	GateResult      string    `gorm:"size:16" json:"gateResult"` // pass|blocked
	Summary         string    `gorm:"size:512" json:"summary"`
	RunBy           string    `gorm:"size:64" json:"runBy"`
	ExecutedAt      time.Time `gorm:"index" json:"executedAt"`
	PlantName       string    `gorm:"-" json:"plantName,omitempty"`
}

func (T43DataQualityRun) TableName() string { return "t43_data_quality_runs" }

// T43DataQualityLock 质量扣分反向约束月报审核解锁台账
type T43DataQualityLock struct {
	model.Base
	PlantID         uint       `gorm:"index:idx_t43_data_ql_pm,priority:1" json:"plantId"`
	Month           string     `gorm:"size:7;index:idx_t43_data_ql_pm,priority:2" json:"month"`
	CompositeScore  float64    `json:"compositeScore"`
	ThresholdScore  float64    `json:"thresholdScore"`
	OpenSevereCount int        `json:"openSevereCount"`
	Status          string     `gorm:"size:16;index" json:"status"` // locked|unlocked
	LockReason      string     `gorm:"size:512" json:"lockReason"`
	UnlockedBy      string     `gorm:"size:64" json:"unlockedBy"`
	UnlockedAt      *time.Time `json:"unlockedAt"`
	ApprovalDocNo   string     `gorm:"size:64" json:"approvalDocNo"`
	OverrideReason  string     `gorm:"size:512" json:"overrideReason"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
	OpenIssueCount  int        `gorm:"-" json:"openIssueCount,omitempty"`
}

func (T43DataQualityLock) TableName() string { return "t43_data_quality_locks" }

// T43DataLineageImpact 元数据血缘影响分析评审单
type T43DataLineageImpact struct {
	model.Base
	AssessCode          string    `gorm:"size:48;uniqueIndex" json:"assessCode"`
	RootAssetCode       string    `gorm:"size:64;index" json:"rootAssetCode"`
	RootAssetName       string    `gorm:"size:128" json:"rootAssetName"`
	UpstreamJson        string    `gorm:"type:text" json:"upstreamJson"`
	DownstreamJson      string    `gorm:"type:text" json:"downstreamJson"`
	AffectedMetricsJson string    `gorm:"type:text" json:"affectedMetricsJson"`
	RiskLevel           string    `gorm:"size:16;index" json:"riskLevel"` // high|medium|low
	ChangeDesc          string    `gorm:"size:512" json:"changeDesc"`
	AssessedBy          string    `gorm:"size:64" json:"assessedBy"`
	AssessedAt          time.Time `gorm:"index" json:"assessedAt"`
}

func (T43DataLineageImpact) TableName() string { return "t43_data_lineage_impacts" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT43DataGov(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T43DataMetricVersion{},
			&T43DataQualityRun{},
			&T43DataQualityLock{},
			&T43DataLineageImpact{},
		); err != nil {
			fmt.Println("t43data automigrate:", err)
		}
	}

	g := a.Group("/biz/t43-data", h.bizAudit(), h.bizLoad(), bizMenuGuard("data"))
	needWrite := bizNeedAny("data.quality.fix", "data.share.approve")

	// 1. 元数据血缘影响分析
	bizR(g, "GET", "/lineage/assets", "血缘分析可选数据资产列表", h.t43DataLineageAssets)
	bizR(g, "GET", "/lineage/impact", "数据血缘上下游影响分析", h.t43DataLineageImpactGet)
	bizR(g, "POST", "/lineage/assess", "保存血缘影响分析评审单", needWrite, h.t43DataLineageAssess)
	bizR(g, "GET", "/lineage/impacts", "血缘影响评审单台账", h.t43DataLineageImpacts)

	// 2. 指标语义版本发布锁定
	bizR(g, "GET", "/metric-versions", "指标语义版本台账", h.t43DataMetricVersions)
	bizR(g, "POST", "/metric-versions", "新建指标语义版本草稿", needWrite, h.t43DataMetricVersionCreate)
	bizR(g, "PUT", "/metric-versions/:id", "编辑指标语义版本草稿", needWrite, h.t43DataMetricVersionUpdate)
	bizR(g, "POST", "/metric-versions/:id/lock", "锁定发布指标语义版本", needWrite, h.t43DataMetricVersionLock)
	bizR(g, "POST", "/metric-versions/:id/fork", "从已有指标版本派生新草稿", needWrite, h.t43DataMetricVersionFork)

	// 3. 质量巡检调度、问题派单与月报解锁门禁
	bizR(g, "GET", "/quality/runs", "质量巡检调度记录与得分趋势", h.t43DataQualityRuns)
	bizR(g, "POST", "/quality/run", "执行厂站数据质量巡检并刷新月报锁", needWrite, h.t43DataQualityRun)
	bizR(g, "GET", "/quality/locks", "月报质量反向锁定台账", h.t43DataQualityLocks)
	bizR(g, "POST", "/locks/:id/unlock", "月报质量锁硬门禁解锁", needWrite, h.t43DataLockUnlock)
	bizR(g, "GET", "/quality/issues", "质量问题与派单状态台账", h.t43DataQualityIssues)
	bizR(g, "POST", "/issues/:id/to-wo", "质量问题幂等派发整改工单", needWrite, h.t43DataIssueToWO)
	bizR(g, "POST", "/issues/:id/resolve", "质量问题整改状态流转", needWrite, h.t43DataIssueResolve)
}

// ---------------------------------------------------------------- 基础辅助

func t43DataID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "参数 ID 无效")
		return 0, false
	}
	return uint(v), true
}

func t43DataPage(c *gin.Context, def int) (int, int) {
	p, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	s, _ := strconv.Atoi(c.DefaultQuery("size", strconv.Itoa(def)))
	if p < 1 {
		p = 1
	}
	if s < 1 || s > 100 {
		s = def
	}
	return p, s
}

func t43DataTrunc(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t43DataRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow10(digits)
	return math.Round(v*p) / p
}

func t43DataNextCode(prefix string) string {
	n := atomic.AddUint32(&t43DataSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t43DataActorName(b *bizCtx) string {
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "系统管理员"
}

func t43DataMonthArg(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return bizNow().Format("2006-01"), true
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

func t43DataRequireAuth(c *gin.Context) (*mw.Scope, *bizCtx, bool) {
	sc := mw.Get(c)
	if sc == nil || sc.UserID == 0 {
		resp.Fail(c, http.StatusUnauthorized, "未登录或会话已失效")
		return nil, nil, false
	}
	b := bizGet(c)
	return sc, b, true
}

// ---------------------------------------------------------------- 1. DAG 血缘影响分析

type t43DataLineageNode struct {
	ID        uint   `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Table     string `json:"table"`
	Layer     string `json:"layer"`
	Topic     string `json:"topic"`
	Owner     string `json:"owner"`
	PlantID   uint   `json:"plantId"`
	PlantName string `json:"plantName"`
	Depth     int    `json:"depth"`
	Dir       string `json:"dir"` // up|self|down
}

type t43DataLineageEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type t43DataAffectedMetric struct {
	MetricCode  string `json:"metricCode"`
	MetricName  string `json:"metricName"`
	Category    string `json:"category"`
	Mode        string `json:"mode"`
	Published   bool   `json:"published"`
	Version     string `json:"version"`
	MatchSource string `json:"matchSource"`
}

type t43DataLineageReport struct {
	RootAsset         t43DataLineageNode      `json:"rootAsset"`
	Upstream          []t43DataLineageNode    `json:"upstream"`
	Downstream        []t43DataLineageNode    `json:"downstream"`
	Edges             []t43DataLineageEdge    `json:"edges"`
	AffectedMetrics   []t43DataAffectedMetric `json:"affectedMetrics"`
	RiskLevel         string                  `json:"riskLevel"`
	MonthlyImpactNote string                  `json:"monthlyImpactNote"`
	CycleDetected     bool                    `json:"cycleDetected"`
}

func (h *H) t43DataBuildLineageImpact(sc *mw.Scope, assetCode string) (*t43DataLineageReport, int, string) {
	code := strings.TrimSpace(assetCode)
	if code == "" {
		return nil, http.StatusBadRequest, "请提供数据资产编码 assetCode"
	}
	var root DpAsset
	if h.DB.Where("code = ?", code).Limit(1).Find(&root); root.ID == 0 {
		return nil, http.StatusNotFound, "数据资产节点不存在：" + code
	}
	if root.PlantID > 0 && !bizHasPlant(sc, root.PlantID) {
		return nil, http.StatusForbidden, "无权分析该厂站数据资产血缘"
	}

	var all []DpAsset
	q := h.DB.Model(&DpAsset{})
	if len(sc.PlantIDs) > 0 {
		q = q.Where("plant_id IN ? OR plant_id = 0", sc.PlantIDs)
	} else {
		q = q.Where("plant_id = ? OR plant_id = 0", root.PlantID)
	}
	q.Order("plant_id, id").Find(&all)

	plantNames := h.dataNames(sc.PlantIDs)
	byCode := make(map[string]DpAsset, len(all))
	upMap := make(map[string][]string, len(all))
	downMap := make(map[string][]string, len(all))

	for _, a := range all {
		byCode[a.Code] = a
		seenUp := map[string]bool{}
		for _, raw := range strings.Split(a.Upstream, ",") {
			u := strings.TrimSpace(raw)
			if u == "" || seenUp[u] {
				continue
			}
			seenUp[u] = true
			upMap[a.Code] = append(upMap[a.Code], u)
			downMap[u] = append(downMap[u], a.Code)
		}
	}
	for k := range downMap {
		sort.Strings(downMap[k])
	}

	toNode := func(a DpAsset, depth int, dir string) t43DataLineageNode {
		return t43DataLineageNode{
			ID:        a.ID,
			Code:      a.Code,
			Name:      a.Name,
			Table:     a.Tbl,
			Layer:     a.Layer,
			Topic:     a.Topic,
			Owner:     a.Owner,
			PlantID:   a.PlantID,
			PlantName: plantNames[a.PlantID],
			Depth:     depth,
			Dir:       dir,
		}
	}

	rootNode := toNode(root, 0, "self")
	edges := make([]t43DataLineageEdge, 0)
	edgeSeen := map[string]bool{}
	addEdge := func(from, to string) {
		key := from + "->" + to
		if !edgeSeen[key] {
			edgeSeen[key] = true
			edges = append(edges, t43DataLineageEdge{From: from, To: to})
		}
	}

	// 向上 BFS 追溯上游血缘链（visited 防环）
	type bfsItem struct {
		code  string
		depth int
	}
	upNodes := make([]t43DataLineageNode, 0)
	upVisited := map[string]bool{root.Code: true}
	upQueue := []bfsItem{{code: root.Code, depth: 0}}
	cycleDetected := false

	for len(upQueue) > 0 {
		cur := upQueue[0]
		upQueue = upQueue[1:]
		for _, u := range upMap[cur.code] {
			asset, exists := byCode[u]
			if !exists {
				continue
			}
			addEdge(u, cur.code)
			if upVisited[u] {
				cycleDetected = true
				continue
			}
			upVisited[u] = true
			upNodes = append(upNodes, toNode(asset, cur.depth+1, "up"))
			upQueue = append(upQueue, bfsItem{code: u, depth: cur.depth + 1})
		}
	}

	// 向下 BFS 展开下游受影响节点（visited 防环）
	downNodes := make([]t43DataLineageNode, 0)
	downVisited := map[string]bool{root.Code: true}
	downQueue := []bfsItem{{code: root.Code, depth: 0}}

	for len(downQueue) > 0 {
		cur := downQueue[0]
		downQueue = downQueue[1:]
		for _, d := range downMap[cur.code] {
			asset, exists := byCode[d]
			if !exists {
				continue
			}
			addEdge(cur.code, d)
			if downVisited[d] {
				cycleDetected = true
				continue
			}
			downVisited[d] = true
			downNodes = append(downNodes, toNode(asset, cur.depth+1, "down"))
			downQueue = append(downQueue, bfsItem{code: d, depth: cur.depth + 1})
		}
	}

	// 受变更波及的节点集合：自身 + 全部下游
	impactedNodes := append([]t43DataLineageNode{rootNode}, downNodes...)
	affectedMetrics := h.t43DataMatchAffectedMetrics(impactedNodes)
	riskLevel, monthlyNote := t43DataAssessLineageRisk(impactedNodes, affectedMetrics, len(downNodes))

	return &t43DataLineageReport{
		RootAsset:         rootNode,
		Upstream:          upNodes,
		Downstream:        downNodes,
		Edges:             edges,
		AffectedMetrics:   affectedMetrics,
		RiskLevel:         riskLevel,
		MonthlyImpactNote: monthlyNote,
		CycleDetected:     cycleDetected,
	}, http.StatusOK, ""
}

func (h *H) t43DataMatchAffectedMetrics(impacted []t43DataLineageNode) []t43DataAffectedMetric {
	var jobs []DpMetricJob
	if h.DB.Migrator().HasTable(&DpMetricJob{}) {
		h.DB.Order("metric_code").Find(&jobs)
	}
	var defs []model.MetricDef
	if h.DB.Migrator().HasTable(&model.MetricDef{}) {
		h.DB.Order("id").Find(&defs)
	}
	defByCode := make(map[string]model.MetricDef, len(defs))
	for _, d := range defs {
		defByCode[d.Code] = d
	}

	var versions []T43DataMetricVersion
	if h.DB.Migrator().HasTable(&T43DataMetricVersion{}) {
		h.DB.Where("status IN ?", []string{"locked", "draft"}).Order("id DESC").Find(&versions)
	}
	verByCode := map[string]T43DataMetricVersion{}
	for _, v := range versions {
		if cur, ok := verByCode[v.MetricCode]; !ok || (cur.Status != "locked" && v.Status == "locked") {
			verByCode[v.MetricCode] = v
		}
	}

	// 汇总受波及的表名、资产编码、层级和主题
	tblTokens := make([]string, 0, len(impacted)*2)
	topics := map[string]bool{}
	hasADS, hasDWS := false, false
	hasReportTbl := false
	for _, n := range impacted {
		if t := strings.ToLower(strings.TrimSpace(n.Table)); t != "" {
			tblTokens = append(tblTokens, t)
			if strings.Contains(t, "report") || strings.Contains(t, "ops") || strings.Contains(t, "cockpit") {
				hasReportTbl = true
			}
		}
		if c := strings.ToLower(strings.TrimSpace(n.Code)); c != "" {
			tblTokens = append(tblTokens, c)
		}
		if n.Topic != "" {
			topics[n.Topic] = true
		}
		if n.Layer == "ADS" {
			hasADS = true
		} else if n.Layer == "DWS" {
			hasDWS = true
		}
	}

	matched := make([]t43DataAffectedMetric, 0)
	seen := map[string]bool{}
	appendMetric := func(code, name, cat, mode string, pub bool, ver, src string) {
		if code == "" || seen[code] {
			return
		}
		seen[code] = true
		matched = append(matched, t43DataAffectedMetric{
			MetricCode:  code,
			MetricName:  name,
			Category:    cat,
			Mode:        mode,
			Published:   pub,
			Version:     ver,
			MatchSource: src,
		})
	}

	// 1. 优先通过已登记指标版本的 FormulaSql 匹配表名或资产编码
	jobByCode := make(map[string]DpMetricJob, len(jobs))
	for _, j := range jobs {
		jobByCode[j.MetricCode] = j
	}
	for code, v := range verByCode {
		sqlLow := strings.ToLower(v.FormulaSql)
		for _, tok := range tblTokens {
			if tok != "" && strings.Contains(sqlLow, tok) {
				j := jobByCode[code]
				d := defByCode[code]
				name := v.MetricName
				if name == "" {
					name = d.Name
				}
				if name == "" {
					name = code
				}
				verTag := v.VersionTag
				if j.Version != "" {
					verTag = j.Version
				}
				appendMetric(code, name, d.Category, j.Mode, j.Published, verTag, "SQL血缘匹配")
				break
			}
		}
	}

	// 2. 结合 DpMetricJob 与 MetricDef 的主题域及 ADS/DWS 月报发布状态匹配
	for _, j := range jobs {
		if seen[j.MetricCode] {
			continue
		}
		d := defByCode[j.MetricCode]
		name := d.Name
		if name == "" {
			name = j.MetricCode
		}
		hit, src := false, ""
		if d.Category != "" && topics[d.Category] {
			hit, src = true, "主题域关联("+d.Category+")"
		} else if topics["运营"] && (strings.Contains(d.Category, "运营") || strings.Contains(d.Category, "水量") || strings.Contains(d.Category, "成本")) {
			hit, src = true, "运营汇总域关联"
		} else if (hasADS || hasReportTbl) && j.Published && (j.Mode == "日" || j.Mode == "月") {
			hit, src = true, "ADS月报宽表强关联"
		} else if hasDWS && j.Published && j.Mode == "月" {
			hit, src = true, "DWS月度汇总关联"
		}
		if hit {
			appendMetric(j.MetricCode, name, d.Category, j.Mode, j.Published, j.Version, src)
		}
	}

	// 3. 若 DpMetricJob 为空但存在 MetricDef 或锁定版本（常见于精简测试库），回退匹配 MetricDef
	if len(matched) == 0 {
		for _, d := range defs {
			if (d.Category != "" && topics[d.Category]) || hasADS || hasDWS {
				appendMetric(d.Code, d.Name, d.Category, "日", false, "v1.0", "指标目录主题关联")
			}
		}
	}

	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Published != matched[j].Published {
			return matched[i].Published
		}
		return matched[i].MetricCode < matched[j].MetricCode
	})
	if len(matched) > 20 {
		matched = matched[:20]
	}
	return matched
}

func t43DataAssessLineageRisk(impacted []t43DataLineageNode, metrics []t43DataAffectedMetric, downstreamCount int) (string, string) {
	hasADS := false
	hasDWS := false
	hasReportAsset := false
	for _, n := range impacted {
		if n.Layer == "ADS" {
			hasADS = true
		} else if n.Layer == "DWS" {
			hasDWS = true
		}
		tl := strings.ToLower(n.Table)
		if strings.Contains(tl, "report") || strings.Contains(tl, "cockpit") {
			hasReportAsset = true
		}
	}
	pubMonthly := 0
	for _, m := range metrics {
		if m.Published && (m.Mode == "日" || m.Mode == "月") {
			pubMonthly++
		}
	}

	if hasADS || hasReportAsset || downstreamCount >= 4 || pubMonthly >= 2 {
		return "high", fmt.Sprintf("高风险：变更将波及 %d 个下游节点与 %d 个关联指标（含 ADS 应用/上报层），直接影响运行月报聚合口径，变更前须锁定指标版本并核查月报锁。", downstreamCount, len(metrics))
	}
	if hasDWS || downstreamCount >= 2 || len(metrics) > 0 {
		return "medium", fmt.Sprintf("中风险：变更将波及 %d 个下游节点与 %d 个关联指标，可能影响 DWS 日/月汇总层统计口径，建议评审后灰度发布。", downstreamCount, len(metrics))
	}
	return "low", fmt.Sprintf("低风险：影响范围局限在当前节点及 %d 个下游节点，暂未波及已发布月报指标。", downstreamCount)
}

func (h *H) t43DataLineageAssets(c *gin.Context) {
	sc, _, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	var list []DpAsset
	q := h.DB.Model(&DpAsset{})
	if len(sc.PlantIDs) > 0 {
		q = q.Where("plant_id IN ? OR plant_id = 0", sc.PlantIDs)
	}
	if layer := strings.TrimSpace(c.Query("layer")); layer != "" {
		q = q.Where("layer = ?", layer)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(code LIKE ? OR name LIKE ? OR tbl_name LIKE ?)", like, like, like)
	}
	q.Order("plant_id, layer, id").Limit(200).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	type assetRow struct {
		DpAsset
		Upstream string `json:"upstream"`
	}
	out := make([]assetRow, 0, len(list))
	for _, a := range list {
		a.PlantName = names[a.PlantID]
		out = append(out, assetRow{DpAsset: a, Upstream: a.Upstream})
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *H) t43DataLineageImpactGet(c *gin.Context) {
	sc, _, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	report, status, msg := h.t43DataBuildLineageImpact(sc, c.Query("assetCode"))
	if status != http.StatusOK {
		resp.Fail(c, status, msg)
		return
	}
	resp.OK(c, report)
}

func (h *H) t43DataLineageAssess(c *gin.Context) {
	sc, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	var in struct {
		AssetCode  string `json:"assetCode"`
		ChangeDesc string `json:"changeDesc"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	report, status, msg := h.t43DataBuildLineageImpact(sc, in.AssetCode)
	if status != http.StatusOK {
		resp.Fail(c, status, msg)
		return
	}

	changeDesc := strings.TrimSpace(in.ChangeDesc)
	if changeDesc == "" {
		changeDesc = fmt.Sprintf("对 %s (%s) 执行上游字段/口径变更前血缘影响评估", report.RootAsset.Name, report.RootAsset.Table)
	}
	upJSON, _ := json.Marshal(report.Upstream)
	downJSON, _ := json.Marshal(report.Downstream)
	metJSON, _ := json.Marshal(report.AffectedMetrics)

	rec := T43DataLineageImpact{
		AssessCode:          t43DataNextCode("LIA"),
		RootAssetCode:       t43DataTrunc(report.RootAsset.Code, 64),
		RootAssetName:       t43DataTrunc(report.RootAsset.Name, 128),
		UpstreamJson:        string(upJSON),
		DownstreamJson:      string(downJSON),
		AffectedMetricsJson: string(metJSON),
		RiskLevel:           report.RiskLevel,
		ChangeDesc:          t43DataTrunc(changeDesc, 512),
		AssessedBy:          t43DataActorName(b),
		AssessedAt:          bizNow(),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存血缘影响评审单失败："+err.Error())
		return
	}
	resp.OK(c, gin.H{"impact": rec, "report": report})
}

func (h *H) t43DataLineageImpacts(c *gin.Context) {
	if _, _, ok := t43DataRequireAuth(c); !ok {
		return
	}
	page, size := t43DataPage(c, 10)
	q := h.DB.Model(&T43DataLineageImpact{})
	if risk := strings.TrimSpace(c.Query("riskLevel")); risk != "" {
		q = q.Where("risk_level = ?", risk)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(assess_code LIKE ? OR root_asset_code LIKE ? OR root_asset_name LIKE ? OR change_desc LIKE ?)", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []T43DataLineageImpact
	q.Order("assessed_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, resp.Page{List: list, Total: total})
}

// ---------------------------------------------------------------- 2. 指标语义版本发布锁定

func t43DataNextVersionTag(current string, existing map[string]bool) string {
	cur := strings.TrimSpace(current)
	major, minor := 1, 0
	if strings.HasPrefix(strings.ToLower(cur), "v") {
		cur = cur[1:]
	}
	parts := strings.Split(cur, ".")
	if len(parts) >= 1 {
		if m, err := strconv.Atoi(parts[0]); err == nil && m > 0 {
			major = m
		}
	}
	if len(parts) >= 2 {
		if n, err := strconv.Atoi(parts[1]); err == nil && n >= 0 {
			minor = n
		}
	}
	for i := 0; i < 100; i++ {
		minor++
		cand := fmt.Sprintf("v%d.%d", major, minor)
		if !existing[cand] {
			return cand
		}
	}
	return fmt.Sprintf("v%d.%d", major, int(bizNow().Unix()%1000))
}

func (h *H) t43DataMetricVersions(c *gin.Context) {
	if _, _, ok := t43DataRequireAuth(c); !ok {
		return
	}
	page, size := t43DataPage(c, 15)
	q := h.DB.Model(&T43DataMetricVersion{})
	if mc := strings.TrimSpace(c.Query("metricCode")); mc != "" {
		q = q.Where("metric_code = ?", mc)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(metric_code LIKE ? OR metric_name LIKE ? OR version_tag LIKE ? OR caliber_desc LIKE ?)", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []T43DataMetricVersion
	q.Order("metric_code ASC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)

	jobMap := map[string]DpMetricJob{}
	if h.DB.Migrator().HasTable(&DpMetricJob{}) {
		var jobs []DpMetricJob
		h.DB.Find(&jobs)
		for _, j := range jobs {
			jobMap[j.MetricCode] = j
		}
	}
	for i := range list {
		if j, ok := jobMap[list[i].MetricCode]; ok {
			list[i].JobVersion = j.Version
			list[i].JobPublished = j.Published
		}
	}

	// 汇总统计与可选指标目录
	var all []T43DataMetricVersion
	h.DB.Select("id, metric_code, status").Find(&all)
	var draftCnt, lockedCnt, depCnt int
	for _, r := range all {
		switch r.Status {
		case "draft":
			draftCnt++
		case "locked":
			lockedCnt++
		case "deprecated":
			depCnt++
		}
	}

	type catalogItem struct {
		MetricCode string `json:"metricCode"`
		MetricName string `json:"metricName"`
		Category   string `json:"category"`
		Unit       string `json:"unit"`
		Version    string `json:"version"`
		Published  bool   `json:"published"`
	}
	catalog := make([]catalogItem, 0)
	if h.DB.Migrator().HasTable(&model.MetricDef{}) {
		var defs []model.MetricDef
		h.DB.Order("category, id").Find(&defs)
		for _, d := range defs {
			j := jobMap[d.Code]
			catalog = append(catalog, catalogItem{
				MetricCode: d.Code,
				MetricName: d.Name,
				Category:   d.Category,
				Unit:       d.Unit,
				Version:    j.Version,
				Published:  j.Published,
			})
		}
	}

	resp.OK(c, gin.H{
		"list":    list,
		"total":   total,
		"catalog": catalog,
		"summary": gin.H{
			"total":      len(all),
			"draft":      draftCnt,
			"locked":     lockedCnt,
			"deprecated": depCnt,
		},
	})
}

func (h *H) t43DataMetricVersionCreate(c *gin.Context) {
	_, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	var in struct {
		MetricCode  string `json:"metricCode"`
		MetricName  string `json:"metricName"`
		VersionTag  string `json:"versionTag"`
		FormulaSql  string `json:"formulaSql"`
		CaliberDesc string `json:"caliberDesc"`
		ChangeNote  string `json:"changeNote"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	code := strings.TrimSpace(in.MetricCode)
	name := strings.TrimSpace(in.MetricName)
	if code == "" || name == "" {
		resp.Fail(c, http.StatusBadRequest, "指标编码与指标名称不能为空")
		return
	}

	var existing []T43DataMetricVersion
	h.DB.Where("metric_code = ?", code).Find(&existing)
	tagSet := map[string]bool{}
	latestTag := "v0.0"
	for _, e := range existing {
		tagSet[e.VersionTag] = true
		latestTag = e.VersionTag
	}
	tag := strings.TrimSpace(in.VersionTag)
	if tag == "" {
		tag = t43DataNextVersionTag(latestTag, tagSet)
	} else if tagSet[tag] {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("指标 %s 已存在版本号 %s，请更换版本号", code, tag))
		return
	}

	note := strings.TrimSpace(in.ChangeNote)
	if note == "" {
		note = "由 " + t43DataActorName(b) + " 新建草稿版本"
	}
	rec := T43DataMetricVersion{
		MetricCode:  t43DataTrunc(code, 64),
		MetricName:  t43DataTrunc(name, 128),
		VersionTag:  t43DataTrunc(tag, 24),
		FormulaSql:  strings.TrimSpace(in.FormulaSql),
		CaliberDesc: t43DataTrunc(in.CaliberDesc, 512),
		Status:      "draft",
		ChangeNote:  t43DataTrunc(note, 255),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建指标版本草稿失败："+err.Error())
		return
	}
	resp.OK(c, rec)
}

func (h *H) t43DataMetricVersionUpdate(c *gin.Context) {
	if _, _, ok := t43DataRequireAuth(c); !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var rec T43DataMetricVersion
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "指标版本记录不存在")
		return
	}
	// 硬门禁：已锁定或已废止的指标版本禁止修改
	if rec.Status == "locked" || rec.Status == "deprecated" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("指标版本 %s (%s) 当前处于「%s」状态，禁止直接修改；请通过派生草稿(fork)创建新版本", rec.MetricCode, rec.VersionTag, rec.Status))
		return
	}

	var in struct {
		MetricName  *string `json:"metricName"`
		VersionTag  *string `json:"versionTag"`
		FormulaSql  *string `json:"formulaSql"`
		CaliberDesc *string `json:"caliberDesc"`
		ChangeNote  *string `json:"changeNote"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.MetricName != nil {
		if v := strings.TrimSpace(*in.MetricName); v != "" {
			rec.MetricName = t43DataTrunc(v, 128)
		} else {
			resp.Fail(c, http.StatusBadRequest, "指标名称不能为空")
			return
		}
	}
	if in.VersionTag != nil {
		tag := strings.TrimSpace(*in.VersionTag)
		if tag == "" {
			resp.Fail(c, http.StatusBadRequest, "版本号不能为空")
			return
		}
		if tag != rec.VersionTag {
			var dup int64
			h.DB.Model(&T43DataMetricVersion{}).Where("metric_code = ? AND version_tag = ? AND id <> ?", rec.MetricCode, tag, rec.ID).Count(&dup)
			if dup > 0 {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("指标 %s 已存在版本号 %s", rec.MetricCode, tag))
				return
			}
			rec.VersionTag = t43DataTrunc(tag, 24)
		}
	}
	if in.FormulaSql != nil {
		rec.FormulaSql = strings.TrimSpace(*in.FormulaSql)
	}
	if in.CaliberDesc != nil {
		rec.CaliberDesc = t43DataTrunc(*in.CaliberDesc, 512)
	}
	if in.ChangeNote != nil {
		rec.ChangeNote = t43DataTrunc(*in.ChangeNote, 255)
	}

	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新指标版本草稿失败："+err.Error())
		return
	}
	resp.OK(c, rec)
}

func (h *H) t43DataMetricVersionLock(c *gin.Context) {
	_, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var rec T43DataMetricVersion
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "指标版本记录不存在")
		return
	}
	if rec.Status == "locked" {
		resp.Fail(c, http.StatusBadRequest, "该指标版本已锁定发布，无需重复锁定")
		return
	}
	if rec.Status == "deprecated" {
		resp.Fail(c, http.StatusBadRequest, "已废止的历史版本不允许直接锁定，请先派生新草稿")
		return
	}
	if strings.TrimSpace(rec.FormulaSql) == "" || strings.TrimSpace(rec.CaliberDesc) == "" {
		resp.Fail(c, http.StatusBadRequest, "锁定发布前请完善指标计算 SQL 与口径说明")
		return
	}

	actor := t43DataActorName(b)
	now := bizNow()
	var deprecatedCount int64

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		// 1. 同一 MetricCode 原 locked 版本置为 deprecated
		res := tx.Model(&T43DataMetricVersion{}).
			Where("metric_code = ? AND status = ? AND id <> ?", rec.MetricCode, "locked", rec.ID).
			Update("status", "deprecated")
		if res.Error != nil {
			return res.Error
		}
		deprecatedCount = res.RowsAffected

		// 2. 当前版本置为 locked
		up := tx.Model(&T43DataMetricVersion{}).
			Where("id = ? AND status = ?", rec.ID, "draft").
			Updates(map[string]any{
				"status":    "locked",
				"locked_by": actor,
				"locked_at": now,
			})
		if up.Error != nil {
			return up.Error
		}
		if up.RowsAffected == 0 {
			return errors.New("版本状态已变更，请刷新后重试")
		}

		// 3. 若 dp_metric_jobs 存在该指标，同步更新 Version 与 Published=true
		if tx.Migrator().HasTable(&DpMetricJob{}) {
			if err := tx.Model(&DpMetricJob{}).
				Where("metric_code = ?", rec.MetricCode).
				Updates(map[string]any{
					"version":   t43DataTrunc(rec.VersionTag, 16),
					"published": true,
				}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "锁定指标版本失败："+err.Error())
		return
	}

	h.DB.First(&rec, rec.ID)
	if h.DB.Migrator().HasTable(&DpMetricJob{}) {
		var job DpMetricJob
		if h.DB.Where("metric_code = ?", rec.MetricCode).Limit(1).Find(&job); job.ID > 0 {
			rec.JobVersion = job.Version
			rec.JobPublished = job.Published
		}
	}
	resp.OK(c, gin.H{"version": rec, "deprecatedCount": deprecatedCount})
}

func (h *H) t43DataMetricVersionFork(c *gin.Context) {
	_, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var src T43DataMetricVersion
	if h.DB.Limit(1).Find(&src, id); src.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "源指标版本不存在")
		return
	}

	var in struct {
		VersionTag string `json:"versionTag"`
		ChangeNote string `json:"changeNote"`
	}
	_ = c.ShouldBindJSON(&in)

	var siblings []T43DataMetricVersion
	h.DB.Where("metric_code = ?", src.MetricCode).Find(&siblings)
	tagSet := map[string]bool{}
	for _, s := range siblings {
		tagSet[s.VersionTag] = true
	}

	newTag := strings.TrimSpace(in.VersionTag)
	if newTag == "" {
		newTag = t43DataNextVersionTag(src.VersionTag, tagSet)
	} else if tagSet[newTag] {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("版本号 %s 已存在，请更换其他版本号", newTag))
		return
	}

	note := strings.TrimSpace(in.ChangeNote)
	if note == "" {
		note = fmt.Sprintf("基于 %s 派生新草稿（派生人：%s）", src.VersionTag, t43DataActorName(b))
	}

	forked := T43DataMetricVersion{
		MetricCode:  src.MetricCode,
		MetricName:  src.MetricName,
		VersionTag:  t43DataTrunc(newTag, 24),
		FormulaSql:  src.FormulaSql,
		CaliberDesc: src.CaliberDesc,
		Status:      "draft",
		ChangeNote:  t43DataTrunc(note, 255),
	}
	if err := h.DB.Create(&forked).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "派生指标版本草稿失败："+err.Error())
		return
	}
	resp.OK(c, forked)
}

// ---------------------------------------------------------------- 3. 质量巡检调度与月报反向锁

type t43DataQualityEval struct {
	BaseScore       float64
	CompositeScore  float64
	OpenIssueCount  int
	OpenSevereCount int
	OtherOpenCount  int
	ScoreRowCount   int
	EvalStatus      string // evaluated|pending
	ScoreDay        string
	Summary         string
}

func (h *H) t43DataEvalPlantQuality(db *gorm.DB, plantID uint, month string) t43DataQualityEval {
	eval := t43DataQualityEval{EvalStatus: "evaluated"}

	var scores []DpScore
	if db.Migrator().HasTable(&DpScore{}) {
		if month != "" {
			db.Where("plant_id = ? AND day LIKE ?", plantID, month+"-%").Find(&scores)
		}
		if len(scores) == 0 {
			var latest DpScore
			if db.Where("plant_id = ?", plantID).Order("day DESC").Limit(1).Find(&latest); latest.ID > 0 {
				eval.ScoreDay = latest.Day
				db.Where("plant_id = ? AND day = ?", plantID, latest.Day).Find(&scores)
			}
		} else {
			eval.ScoreDay = scores[0].Day
			for _, s := range scores {
				if s.Day > eval.ScoreDay {
					eval.ScoreDay = s.Day
				}
			}
		}
	}

	var allIssues []DpIssue
	if db.Migrator().HasTable(&DpIssue{}) {
		db.Select("id, status, level").Where("plant_id = ?", plantID).Find(&allIssues)
	}
	for _, iss := range allIssues {
		if iss.Status != "closed" {
			eval.OpenIssueCount++
			if iss.Level == 1 {
				eval.OpenSevereCount++
			} else {
				eval.OtherOpenCount++
			}
		}
	}

	eval.ScoreRowCount = len(scores)
	if len(scores) == 0 && len(allIssues) == 0 {
		eval.EvalStatus = "pending"
		eval.BaseScore = 0
		eval.CompositeScore = 0
		eval.Summary = "待评估：该厂站暂无质量评分（dp_quality_scores）与质量问题记录（dp_quality_issues），默认按阻塞状态拦截月报"
		return eval
	}

	if len(scores) > 0 {
		sum := 0.0
		for _, s := range scores {
			sum += s.Score
		}
		eval.BaseScore = t43DataRound(sum/float64(len(scores)), 1)
	} else {
		// 无评分行但存在质量问题时按默认缺失基础分 70.0 起扣
		eval.BaseScore = 70.0
	}

	deduct := float64(eval.OpenSevereCount)*8.0 + float64(eval.OtherOpenCount)*2.0
	eval.CompositeScore = t43DataRound(math.Max(0, math.Min(100, eval.BaseScore-deduct)), 1)

	if len(scores) == 0 {
		eval.Summary = fmt.Sprintf("缺失质量评分行，按默认基准分 70.0 扣减未闭环问题（严重 %d 条×8 + 一般/提示 %d 条×2），综合得分 %.1f 分",
			eval.OpenSevereCount, eval.OtherOpenCount, eval.CompositeScore)
	} else {
		eval.Summary = fmt.Sprintf("基准均分 %.1f 分（%s），扣减未闭环严重问题 %d 条（-%.0f分）与一般/提示 %d 条（-%.0f分），综合得分 %.1f 分",
			eval.BaseScore, eval.ScoreDay, eval.OpenSevereCount, float64(eval.OpenSevereCount)*8.0,
			eval.OtherOpenCount, float64(eval.OtherOpenCount)*2.0, eval.CompositeScore)
	}
	return eval
}

// t43DataMonthlyUnlockBlock 包内跨模块联锁函数：供 run/ops 月报审核前检查是否被数据质量反向锁定。
func (h *H) t43DataMonthlyUnlockBlock(plantID uint, month string) string {
	m := strings.TrimSpace(month)
	if h == nil || h.DB == nil || plantID == 0 || m == "" {
		return ""
	}
	if !h.DB.Migrator().HasTable(&T43DataQualityLock{}) {
		return ""
	}
	var lk T43DataQualityLock
	if h.DB.Where("plant_id = ? AND month = ? AND status = ?", plantID, m, "locked").Order("id DESC").Limit(1).Find(&lk); lk.ID == 0 {
		return ""
	}
	return fmt.Sprintf("月报审核已被数据质量反向锁定（综合得分 %.1f 分，未闭环严重问题 %d 个）：%s", lk.CompositeScore, lk.OpenSevereCount, lk.LockReason)
}

func (h *H) t43DataQualityRuns(c *gin.Context) {
	sc, _, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	page, size := t43DataPage(c, 12)
	q := h.DB.Model(&T43DataQualityRun{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if gate := strings.TrimSpace(c.Query("gateResult")); gate != "" {
		q = q.Where("gate_result = ?", gate)
	}
	var total int64
	q.Count(&total)
	var list []T43DataQualityRun
	q.Order("executed_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}

	// 最近质量得分趋势（来自 dp_quality_scores 最近 14 日均分，供前端 BizChart 渲染）
	type scoreTrendPoint struct {
		Day   string  `json:"day"`
		Score float64 `json:"score"`
	}
	trend := make([]scoreTrendPoint, 0)
	if h.DB.Migrator().HasTable(&DpScore{}) {
		sq := h.DB.Model(&DpScore{}).Where("plant_id IN ?", sc.PlantIDs)
		if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
			sq = sq.Where("plant_id = ?", pid)
		}
		var scores []DpScore
		sq.Find(&scores)
		daySum := map[string]float64{}
		dayCnt := map[string]int{}
		for _, s := range scores {
			daySum[s.Day] += s.Score
			dayCnt[s.Day]++
		}
		days := make([]string, 0, len(daySum))
		for d := range daySum {
			days = append(days, d)
		}
		sort.Strings(days)
		if len(days) > 14 {
			days = days[len(days)-14:]
		}
		for _, d := range days {
			trend = append(trend, scoreTrendPoint{
				Day:   d,
				Score: t43DataRound(daySum[d]/float64(dayCnt[d]), 1),
			})
		}
	}

	resp.OK(c, gin.H{"list": list, "total": total, "trend": trend})
}

func (h *H) t43DataQualityRun(c *gin.Context) {
	sc, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	var in struct {
		PlantID        uint    `json:"plantId"`
		Month          string  `json:"month"`
		ThresholdScore float64 `json:"thresholdScore"`
		TriggerMode    string  `json:"triggerMode"`
	}
	if c.ShouldBindJSON(&in) != nil || in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择需要巡检的厂站 plantId")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权执行该厂站的数据质量巡检")
		return
	}
	month, monthOK := t43DataMonthArg(in.Month)
	if !monthOK {
		resp.Fail(c, http.StatusBadRequest, "月份格式错误，须为 YYYY-MM")
		return
	}
	threshold := in.ThresholdScore
	if threshold == 0 {
		threshold = 85.0
	}
	if threshold < 0 || threshold > 100 || math.IsNaN(threshold) {
		resp.Fail(c, http.StatusBadRequest, "合格阈值 thresholdScore 须在 0~100 之间")
		return
	}
	mode := strings.TrimSpace(in.TriggerMode)
	if mode != "scheduled" {
		mode = "manual"
	}

	eval := h.t43DataEvalPlantQuality(h.DB, in.PlantID, month)
	blocked := eval.EvalStatus == "pending" || eval.CompositeScore < threshold || eval.OpenSevereCount > 0
	gateResult := "pass"
	lockStatus := "unlocked"
	lockReason := "质量巡检达标，允许月报正常审核"
	if blocked {
		gateResult = "blocked"
		lockStatus = "locked"
		if eval.EvalStatus == "pending" {
			lockReason = "待评估：暂无质量评分及问题数据，默认反向锁定月报审核"
		} else {
			lockReason = fmt.Sprintf("质量综合得分 %.1f 分（阈值 %.1f 分），未闭环严重问题 %d 个，已反向锁定月报审核",
				eval.CompositeScore, threshold, eval.OpenSevereCount)
		}
	}

	now := bizNow()
	actor := t43DataActorName(b)
	runRec := T43DataQualityRun{
		RunCode:         t43DataNextCode("QRUN"),
		PlantID:         in.PlantID,
		Month:           month,
		TriggerMode:     mode,
		CompositeScore:  eval.CompositeScore,
		OpenIssueCount:  eval.OpenIssueCount,
		OpenSevereCount: eval.OpenSevereCount,
		GateResult:      gateResult,
		Summary:         t43DataTrunc(eval.Summary, 512),
		RunBy:           actor,
		ExecutedAt:      now,
	}

	var lockRec T43DataQualityLock
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&runRec).Error; err != nil {
			return err
		}
		tx.Where("plant_id = ? AND month = ?", in.PlantID, month).Order("id DESC").Limit(1).Find(&lockRec)
		lockRec.PlantID = in.PlantID
		lockRec.Month = month
		lockRec.CompositeScore = eval.CompositeScore
		lockRec.ThresholdScore = threshold
		lockRec.OpenSevereCount = eval.OpenSevereCount
		lockRec.Status = lockStatus
		lockRec.LockReason = t43DataTrunc(lockReason, 512)
		if lockStatus == "unlocked" {
			lockRec.UnlockedBy = actor
			lockRec.UnlockedAt = &now
			lockRec.ApprovalDocNo = ""
			lockRec.OverrideReason = "质量巡检达标自动放行"
		} else {
			lockRec.UnlockedBy = ""
			lockRec.UnlockedAt = nil
			lockRec.ApprovalDocNo = ""
			lockRec.OverrideReason = ""
		}
		return tx.Save(&lockRec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行质量巡检失败："+err.Error())
		return
	}

	pname := h.dataNames(sc.PlantIDs)[in.PlantID]
	runRec.PlantName = pname
	lockRec.PlantName = pname
	lockRec.OpenIssueCount = eval.OpenIssueCount

	resp.OK(c, gin.H{
		"run":        runRec,
		"lock":       lockRec,
		"evalStatus": eval.EvalStatus,
		"baseScore":  eval.BaseScore,
	})
}

func (h *H) t43DataQualityLocks(c *gin.Context) {
	sc, _, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	page, size := t43DataPage(c, 12)
	q := h.DB.Model(&T43DataQualityLock{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	var list []T43DataQualityLock
	q.Order("month DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&list)

	openByPlant := map[uint]int{}
	if h.DB.Migrator().HasTable(&DpIssue{}) {
		var openIssues []DpIssue
		h.DB.Select("plant_id").Where("plant_id IN ? AND status <> ?", sc.PlantIDs, "closed").Find(&openIssues)
		for _, is := range openIssues {
			openByPlant[is.PlantID]++
		}
	}
	names := h.dataNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].OpenIssueCount = openByPlant[list[i].PlantID]
	}

	var allLocks []T43DataQualityLock
	h.DB.Select("status").Where("plant_id IN ?", sc.PlantIDs).Find(&allLocks)
	lockedCnt, unlockedCnt := 0, 0
	for _, lk := range allLocks {
		if lk.Status == "locked" {
			lockedCnt++
		} else if lk.Status == "unlocked" {
			unlockedCnt++
		}
	}

	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"summary": gin.H{
			"total":    len(allLocks),
			"locked":   lockedCnt,
			"unlocked": unlockedCnt,
		},
	})
}

func (h *H) t43DataLockUnlock(c *gin.Context) {
	sc, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var lk T43DataQualityLock
	if h.DB.Limit(1).Find(&lk, id); lk.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "月报质量锁记录不存在")
		return
	}
	if !bizHasPlant(sc, lk.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站的月报质量锁")
		return
	}
	if lk.Status == "unlocked" {
		resp.Fail(c, http.StatusBadRequest, "该月报质量锁已处于解锁状态，无需重复操作")
		return
	}

	var in struct {
		ApprovalDocNo  string `json:"approvalDocNo"`
		OverrideReason string `json:"overrideReason"`
	}
	_ = c.ShouldBindJSON(&in)
	docNo := strings.TrimSpace(in.ApprovalDocNo)
	reason := strings.TrimSpace(in.OverrideReason)

	// 实时重算当前厂站质量分与未闭环 Level-1 严重问题数
	eval := h.t43DataEvalPlantQuality(h.DB, lk.PlantID, lk.Month)
	threshold := lk.ThresholdScore
	if threshold <= 0 {
		threshold = 85.0
	}
	unqualified := eval.EvalStatus == "pending" || eval.CompositeScore < threshold || eval.OpenSevereCount > 0

	// 硬门禁：仍不达标且未同时提供集团特批文号与特批说明，直接返回 HTTP 400
	if unqualified && (docNo == "" || reason == "") {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf(
			"当前厂站质量仍未达标（综合得分 %.1f 分 / 阈值 %.1f 分，未闭环严重问题 %d 个），禁止解锁！请先完成质量问题闭环整改，或同时填写集团特批文号与特批说明后再执行特批放行",
			eval.CompositeScore, threshold, eval.OpenSevereCount,
		))
		return
	}

	now := bizNow()
	actor := t43DataActorName(b)
	lk.CompositeScore = eval.CompositeScore
	lk.OpenSevereCount = eval.OpenSevereCount
	lk.Status = "unlocked"
	lk.UnlockedBy = actor
	lk.UnlockedAt = &now
	lk.ApprovalDocNo = t43DataTrunc(docNo, 64)
	if unqualified {
		lk.OverrideReason = t43DataTrunc(reason, 512)
		lk.LockReason = t43DataTrunc(fmt.Sprintf("特批放行（文号 %s）：%s", lk.ApprovalDocNo, lk.OverrideReason), 512)
	} else {
		if reason == "" {
			reason = "质量整改复核达标，正常解锁月报审核"
		}
		lk.OverrideReason = t43DataTrunc(reason, 512)
		lk.LockReason = "质量整改复核达标，已正常解锁"
	}

	if err := h.DB.Save(&lk).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "解锁月报质量锁失败："+err.Error())
		return
	}
	lk.PlantName = h.dataNames(sc.PlantIDs)[lk.PlantID]
	lk.OpenIssueCount = eval.OpenIssueCount
	resp.OK(c, lk)
}

func t43DataIssueWoTag(issue DpIssue) string {
	return fmt.Sprintf("[质量整改:%s]", issue.Code)
}

func t43DataIssueLogToken(issue DpIssue) string {
	return fmt.Sprintf("[T43-ISSUE:%d:%s]", issue.ID, issue.Code)
}

func (h *H) t43DataQualityIssues(c *gin.Context) {
	sc, _, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	page, size := t43DataPage(c, 12)
	if !h.DB.Migrator().HasTable(&DpIssue{}) {
		resp.OK(c, resp.Page{List: []any{}, Total: 0})
		return
	}
	q := h.DB.Model(&DpIssue{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if st == "todo" {
			q = q.Where("status <> ?", "closed")
		} else {
			q = q.Where("status = ?", st)
		}
	}
	var total int64
	q.Count(&total)
	var list []DpIssue
	q.Order("level ASC, found_at DESC").Offset((page - 1) * size).Limit(size).Find(&list)

	// 查询是否已有对应的整改工单
	woCodeByTag := map[string]string{}
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) && len(list) > 0 {
		var wos []model.WorkOrder
		h.DB.Select("id, plant_id, code, title").Where("plant_id IN ? AND title LIKE ?", sc.PlantIDs, "[质量整改:%").Find(&wos)
		for _, w := range wos {
			if idx := strings.Index(w.Title, "]"); idx > 0 {
				prefix := w.Title[:idx+1]
				woCodeByTag[fmt.Sprintf("%d|%s", w.PlantID, prefix)] = w.Code
			}
		}
	}
	names := h.dataNames(sc.PlantIDs)
	type issueRow struct {
		DpIssue
		Dispatched    bool   `json:"dispatched"`
		WorkOrderCode string `json:"workOrderCode,omitempty"`
	}
	out := make([]issueRow, 0, len(list))
	for _, iss := range list {
		iss.PlantName = names[iss.PlantID]
		key := fmt.Sprintf("%d|%s", iss.PlantID, t43DataIssueWoTag(iss))
		woCode := woCodeByTag[key]
		out = append(out, issueRow{
			DpIssue:       iss,
			Dispatched:    woCode != "",
			WorkOrderCode: woCode,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

func (h *H) t43DataIssueToWO(c *gin.Context) {
	sc, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var issue DpIssue
	if h.DB.Limit(1).Find(&issue, id); issue.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "质量问题记录不存在")
		return
	}
	if !bizHasPlant(sc, issue.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对该厂站质量问题派发工单")
		return
	}
	if issue.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该质量问题已闭环，禁止派发整改工单")
		return
	}

	woTag := t43DataIssueWoTag(issue)
	logToken := t43DataIssueLogToken(issue)
	actor := t43DataActorName(b)
	now := bizNow()
	due := now.Add(48 * time.Hour)
	prio := issue.Level
	if prio < 1 || prio > 3 {
		prio = 2
	}

	orgPath := h.bizPlantOrgPath(issue.PlantID)

	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var dupWo int64
		if err := tx.Model(&model.WorkOrder{}).
			Where("plant_id = ? AND title LIKE ?", issue.PlantID, woTag+"%").
			Count(&dupWo).Error; err != nil {
			return err
		}
		if dupWo > 0 {
			return t43DataErrIssueDispatched
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			var dupLog int64
			if err := tx.Model(&BizWoLog{}).
				Where("plant_id = ? AND opinion LIKE ?", issue.PlantID, "%"+logToken+"%").
				Count(&dupLog).Error; err != nil {
				return err
			}
			if dupLog > 0 {
				return t43DataErrIssueDispatched
			}
		}

		wo = model.WorkOrder{
			Code:     t43DataNextCode("WO-DQ"),
			PlantID:  issue.PlantID,
			OrgPath:  orgPath,
			Type:     "维修",
			Title:    t43DataTrunc(fmt.Sprintf("%s %s", woTag, issue.Title), 255),
			Content:  fmt.Sprintf("质量问题编码：%s；质量维度：%s；关联资产：%s；命中记录数：%d；等级：%d。请按数据治理规范核查采样点位/清洗任务并完成闭环整改。", issue.Code, issue.Dimension, issue.Asset, issue.Count, issue.Level),
			Priority: prio,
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
				PlantID:     issue.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       actor,
				Opinion:     fmt.Sprintf("%s 数据质量问题一键派发整改工单", logToken),
			}).Error; err != nil {
				return err
			}
		}

		upd := map[string]any{"status": "fixing"}
		if strings.TrimSpace(issue.Assignee) == "" {
			upd["assignee"] = actor
		}
		return tx.Model(&DpIssue{}).Where("id = ?", issue.ID).Updates(upd).Error
	})
	if err != nil {
		if errors.Is(err, t43DataErrIssueDispatched) {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "派发质量整改工单失败："+err.Error())
		return
	}

	h.DB.First(&issue, issue.ID)
	issue.PlantName = h.dataNames(sc.PlantIDs)[issue.PlantID]
	resp.OK(c, gin.H{"issue": issue, "workOrder": wo})
}

func (h *H) t43DataIssueResolve(c *gin.Context) {
	sc, b, ok := t43DataRequireAuth(c)
	if !ok {
		return
	}
	id, ok := t43DataID(c)
	if !ok {
		return
	}
	var issue DpIssue
	if h.DB.Limit(1).Find(&issue, id); issue.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "质量问题记录不存在")
		return
	}
	if !bizHasPlant(sc, issue.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站质量问题")
		return
	}
	if issue.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该质量问题已闭环")
		return
	}
	var in struct {
		Status   string `json:"status"`
		Assignee string `json:"assignee"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "fixing" && in.Status != "closed") {
		resp.Fail(c, http.StatusBadRequest, "状态只能为 fixing 或 closed")
		return
	}
	upd := map[string]any{"status": in.Status}
	if a := strings.TrimSpace(in.Assignee); a != "" {
		upd["assignee"] = t43DataTrunc(a, 32)
	} else if strings.TrimSpace(issue.Assignee) == "" {
		upd["assignee"] = t43DataTrunc(t43DataActorName(b), 32)
	}
	if in.Status == "closed" {
		now := bizNow()
		upd["closed_at"] = &now
	}
	if err := h.DB.Model(&issue).Updates(upd).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新质量问题状态失败："+err.Error())
		return
	}
	h.DB.First(&issue, issue.ID)
	issue.PlantName = h.dataNames(sc.PlantIDs)[issue.PlantID]
	resp.OK(c, issue)
}

// ---------------------------------------------------------------- 4. 演示数据幂等校准

// PolishT43DataGovDemoData 幂等写入 T43-02 数据治理闭环演示数据（前置空库守卫：无 plants 表或厂站 count=0 直接跳过不建表）。
func PolishT43DataGovDemoData(db *gorm.DB) error {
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
		&T43DataMetricVersion{},
		&T43DataQualityRun{},
		&T43DataQualityLock{},
		&T43DataLineageImpact{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(2).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	p1 := plants[0]
	p2 := plants[0]
	if len(plants) > 1 {
		p2 = plants[1]
	}

	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 幂等写入 4 条指标版本（含 locked 与 draft）
		lockedTime := now.Add(-72 * time.Hour)
		verSeeds := []T43DataMetricVersion{
			{
				MetricCode:  "effluent_cod",
				MetricName:  "出水COD日均值",
				VersionTag:  "v1.0",
				FormulaSql:  "SELECT plant_id, day, AVG(cod_out) AS val FROM dws_wq_day GROUP BY plant_id, day",
				CaliberDesc: "取二级生化及深度处理总排口在线监测小时均值，按日算术平均（剔除仪表校验时段）",
				Status:      "locked",
				LockedBy:    "数据架构师",
				LockedAt:    &lockedTime,
				ChangeNote:  "首版国标口径锁定发布",
			},
			{
				MetricCode:  "effluent_cod",
				MetricName:  "出水COD日均值",
				VersionTag:  "v1.1",
				FormulaSql:  "SELECT plant_id, day, SUM(cod_out * flow_out) / NULLIF(SUM(flow_out), 0) AS val FROM dwd_wq_hour GROUP BY plant_id, day",
				CaliberDesc: "草稿：拟调整为水量加权日均值口径，消除夜间低流量时段浓度波动偏差",
				Status:      "draft",
				ChangeNote:  "待验证水量加权新口径对月报的影响",
			},
			{
				MetricCode:  "inflow_flow",
				MetricName:  "进水总流量",
				VersionTag:  "v2.0",
				FormulaSql:  "SELECT plant_id, day, SUM(inflow_m3) AS val FROM dws_ops_day GROUP BY plant_id, day",
				CaliberDesc: "汇总总进水电磁流量计日累计量，并与泵房提升水量交叉核验",
				Status:      "locked",
				LockedBy:    "集团运营部",
				LockedAt:    &lockedTime,
				ChangeNote:  "月报与驾驶舱统一锁定口径",
			},
			{
				MetricCode:  "unit_power_kwh",
				MetricName:  "吨水电耗",
				VersionTag:  "v1.2",
				FormulaSql:  "SELECT plant_id, day, SUM(power_kwh) / NULLIF(SUM(inflow_m3), 0) AS val FROM dws_energy_day GROUP BY plant_id, day",
				CaliberDesc: "草稿：拟将厂区办公非生产用电从总电表中剥离后计算吨水生产电耗",
				Status:      "draft",
				ChangeNote:  "等待能耗明细表分项字段上线",
			},
		}
		for _, v := range verSeeds {
			var cnt int64
			if err := tx.Model(&T43DataMetricVersion{}).
				Where("metric_code = ? AND version_tag = ?", v.MetricCode, v.VersionTag).
				Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&v).Error; err != nil {
					return err
				}
			}
		}

		// 2. 幂等写入 2 条质量巡检调度记录
		runSeeds := []T43DataQualityRun{
			{
				RunCode:         "QRUN-T43-DEMO-01",
				PlantID:         p1.ID,
				Month:           curMonth,
				TriggerMode:     "scheduled",
				CompositeScore:  76.5,
				OpenIssueCount:  3,
				OpenSevereCount: 1,
				GateResult:      "blocked",
				Summary:         "定时巡检发现 1 条严重完整性缺数问题及 2 条一般波动问题，综合得分 76.5 分低于 85.0 分阈值，已自动锁定月报审核",
				RunBy:           "定时质检调度器",
				ExecutedAt:      now.Add(-6 * time.Hour),
			},
			{
				RunCode:         "QRUN-T43-DEMO-02",
				PlantID:         p2.ID,
				Month:           prevMonth,
				TriggerMode:     "manual",
				CompositeScore:  92.0,
				OpenIssueCount:  1,
				OpenSevereCount: 0,
				GateResult:      "pass",
				Summary:         "人工复核巡检：基准均分 94.0 分，扣减 1 条一般提示问题（-2 分）后综合得分 92.0 分，无严重未闭环问题，通过门禁",
				RunBy:           "质量管理员",
				ExecutedAt:      now.Add(-24 * time.Hour),
			},
		}
		for _, r := range runSeeds {
			var cnt int64
			if err := tx.Model(&T43DataQualityRun{}).Where("run_code = ?", r.RunCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 3. 幂等写入 2 条月报质量锁（1 条 locked、1 条 unlocked）
		unlockTime := now.Add(-20 * time.Hour)
		lockSeeds := []T43DataQualityLock{
			{
				PlantID:         p1.ID,
				Month:           curMonth,
				CompositeScore:  76.5,
				ThresholdScore:  85.0,
				OpenSevereCount: 1,
				Status:          "locked",
				LockReason:      "质量综合得分 76.5 分（低于阈值 85.0 分），存在 1 个未闭环严重质量问题，已反向锁定月报审核",
			},
			{
				PlantID:         p2.ID,
				Month:           prevMonth,
				CompositeScore:  92.0,
				ThresholdScore:  85.0,
				OpenSevereCount: 0,
				Status:          "unlocked",
				LockReason:      "质量巡检达标，允许月报正常审核",
				UnlockedBy:      "质量管理员",
				UnlockedAt:      &unlockTime,
				OverrideReason:  "质量得分 92.0 分达标且无严重未闭环问题，自动放行",
			},
		}
		for _, lk := range lockSeeds {
			var cnt int64
			if err := tx.Model(&T43DataQualityLock{}).
				Where("plant_id = ? AND month = ?", lk.PlantID, lk.Month).
				Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&lk).Error; err != nil {
					return err
				}
			}
		}

		// 4. 幂等写入 2 条血缘影响评估记录
		asset1Code, asset1Name := fmt.Sprintf("P%d.dwd_quality", p1.ID), "进出水水质小时明细"
		asset2Code, asset2Name := fmt.Sprintf("P%d.dws_energy", p1.ID), "能耗药耗日汇总"
		if tx.Migrator().HasTable(&DpAsset{}) {
			var a1, a2 DpAsset
			if tx.Where("tbl_name = ?", "dwd_wq_hour").Order("id ASC").Limit(1).Find(&a1); a1.ID > 0 {
				asset1Code, asset1Name = a1.Code, a1.Name
			}
			if tx.Where("tbl_name = ?", "dws_energy_day").Order("id ASC").Limit(1).Find(&a2); a2.ID > 0 {
				asset2Code, asset2Name = a2.Code, a2.Name
			}
		}
		up1, _ := json.Marshal([]map[string]any{
			{"code": fmt.Sprintf("P%d.ods_scada", p1.ID), "name": "SCADA 实时点位原始数据", "layer": "ODS", "depth": 1},
			{"code": fmt.Sprintf("P%d.ods_lims", p1.ID), "name": "化验 LIMS 原始记录", "layer": "ODS", "depth": 1},
		})
		down1, _ := json.Marshal([]map[string]any{
			{"code": fmt.Sprintf("P%d.dws_quality", p1.ID), "name": "水质日汇总", "layer": "DWS", "depth": 1},
			{"code": fmt.Sprintf("P%d.dws_ops", p1.ID), "name": "运营综合日汇总", "layer": "DWS", "depth": 2},
			{"code": fmt.Sprintf("P%d.ads_report", p1.ID), "name": "主管部门上报数据集", "layer": "ADS", "depth": 3},
		})
		met1, _ := json.Marshal([]map[string]any{
			{"metricCode": "effluent_cod", "metricName": "出水COD日均值", "mode": "日", "published": true, "version": "v1.0"},
		})

		up2, _ := json.Marshal([]map[string]any{
			{"code": fmt.Sprintf("P%d.dwd_energy", p1.ID), "name": "电耗药耗小时明细", "layer": "DWD", "depth": 1},
		})
		down2, _ := json.Marshal([]map[string]any{
			{"code": fmt.Sprintf("P%d.dws_ops", p1.ID), "name": "运营综合日汇总", "layer": "DWS", "depth": 1},
		})
		met2, _ := json.Marshal([]map[string]any{
			{"metricCode": "unit_power_kwh", "metricName": "吨水电耗", "mode": "日", "published": false, "version": "v1.2"},
		})

		impactSeeds := []T43DataLineageImpact{
			{
				AssessCode:          "LIA-T43-DEMO-01",
				RootAssetCode:       asset1Code,
				RootAssetName:       asset1Name,
				UpstreamJson:        string(up1),
				DownstreamJson:      string(down1),
				AffectedMetricsJson: string(met1),
				RiskLevel:           "high",
				ChangeDesc:          "进出水水质小时明细新增量程异常剔除标志位，波及 ADS 主管部门上报数据集",
				AssessedBy:          "数据架构师",
				AssessedAt:          now.Add(-12 * time.Hour),
			},
			{
				AssessCode:          "LIA-T43-DEMO-02",
				RootAssetCode:       asset2Code,
				RootAssetName:       asset2Name,
				UpstreamJson:        string(up2),
				DownstreamJson:      string(down2),
				AffectedMetricsJson: string(met2),
				RiskLevel:           "medium",
				ChangeDesc:          "能耗药耗日汇总调整分项电表聚合规则，影响 DWS 运营综合日汇总",
				AssessedBy:          "数据治理工程师",
				AssessedAt:          now.Add(-36 * time.Hour),
			},
		}
		for _, imp := range impactSeeds {
			var cnt int64
			if err := tx.Model(&T43DataLineageImpact{}).Where("assess_code = ?", imp.AssessCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&imp).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
