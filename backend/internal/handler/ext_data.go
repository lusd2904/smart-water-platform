package handler

// ext_data.go 数据中台（T18）接口：数据集成 / 数据资产 / 数据质量 / 指标语义 / 数据共享 / 数据运维，统一挂在 /api/data 下。
//
// 数据权限：
//   - 厂站级记录（plant_id>0）一律按 mw.Get(c).PlantIDs 过滤，集团 / 区域 / 厂长看到的范围随当前视角变化；
//   - 集团级记录（plant_id=0：集团汇总上报、平台级任务）与数据备份，只有当前视角是集团节点时才可见；
//   - 质量规则、指标定义、API 目录是平台级“定义”，所有角色都可见，但相关统计（问题数、调用量）按权限范围计算；
//   - 写操作：质量问题整改需要 workorder.create，共享申请审批需要 workorder.approve，且记录必须在权限范围内。

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		dataMigrate(h)
		g := a.Group("/data")
		g.GET("/integration/overview", h.dataIntegration)
		g.GET("/integration/sources", h.dataSources)
		g.GET("/asset/overview", h.dataAssetOverview)
		g.GET("/asset/list", h.dataAssets)
		g.GET("/asset/:id/lineage", h.dataLineage)
		g.GET("/quality/overview", h.dataQualityOverview)
		g.GET("/quality/issues", h.dataIssues)
		g.PATCH("/quality/issues/:id", mw.RequirePerm(h.DB, "workorder.create"), h.dataIssueUpdate)
		g.GET("/metric/overview", h.dataMetricOverview)
		g.GET("/share/overview", h.dataShareOverview)
		g.GET("/share/applies", h.dataApplies)
		g.PATCH("/share/applies/:id", mw.RequirePerm(h.DB, "workorder.approve"), h.dataApplyUpdate)
		g.GET("/ops/overview", h.dataOpsOverview)
		g.GET("/ops/jobs", h.dataJobs)
	})
}

// ================= 表结构（dp_ 前缀） =================

// DpSource 数据接入源
type DpSource struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	Code      string    `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string    `gorm:"size:128" json:"name"`
	Kind      string    `gorm:"size:16;index" json:"kind"` // SCADA|IoT|视频|化验|外部
	Protocol  string    `gorm:"size:32" json:"protocol"`
	Points    int       `json:"points"`                // 接入点位/通道数
	Freq      int       `json:"freq"`                  // 采集周期（秒）
	Expected  int64     `json:"expected"`              // 今日应到条数
	Received  int64     `json:"received"`              // 今日实到条数
	Delay     float64   `json:"delay"`                 // 平均时延（秒）
	Status    string    `gorm:"size:16" json:"status"` // online|delay|offline
	LastAt    time.Time `json:"lastAt"`
	PlantName string    `gorm:"-" json:"plantName,omitempty"`
}

func (DpSource) TableName() string { return "dp_sources" }

// DpArrival 按日、按接入类型统计的到报情况
type DpArrival struct {
	ID       uint   `gorm:"primaryKey" json:"-"`
	PlantID  uint   `gorm:"index:idx_dp_arr,priority:1" json:"plantId"`
	Day      string `gorm:"size:10;index:idx_dp_arr,priority:2" json:"day"` // 2006-01-02
	Kind     string `gorm:"size:16" json:"kind"`
	Expected int64  `json:"expected"`
	Received int64  `json:"received"`
}

func (DpArrival) TableName() string { return "dp_arrivals" }

// DpAsset 数据资产（表/数据集），Upstream 为上游资产 code，逗号分隔，用于血缘
type DpAsset struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	Code      string    `gorm:"size:64;uniqueIndex" json:"code"`
	Name      string    `gorm:"size:128" json:"name"`
	Tbl       string    `gorm:"column:tbl_name;size:64" json:"table"` // 物理表名
	Layer     string    `gorm:"size:8;index" json:"layer"`            // ODS|DWD|DWS|ADS
	Topic     string    `gorm:"size:16" json:"topic"`                 // 水质|设备|能耗|安全|运营|气象
	Security  string    `gorm:"size:8" json:"security"`               // 公开|内部|敏感
	Fields    int       `json:"fields"`
	Rows      int64     `json:"rows"`
	SizeMB    float64   `json:"sizeMb"`
	Owner     string    `gorm:"size:32" json:"owner"`
	Upstream  string    `gorm:"size:512" json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
	PlantName string    `gorm:"-" json:"plantName,omitempty"`
}

func (DpAsset) TableName() string { return "dp_assets" }

// DpRule 质量规则（平台级定义）
type DpRule struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	Code      string `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string `gorm:"size:64" json:"name"`
	Dimension string `gorm:"size:8" json:"dimension"` // 完整性|准确性|及时性|一致性|唯一性
	Target    string `gorm:"size:64" json:"target"`
	Expr      string `gorm:"size:255" json:"expr"`
	Level     int    `json:"level"` // 1 严重 2 一般 3 提示
	Enabled   bool   `json:"enabled"`
}

func (DpRule) TableName() string { return "dp_quality_rules" }

// DpScore 质量得分（厂站 × 日 × 维度）
type DpScore struct {
	ID        uint    `gorm:"primaryKey" json:"-"`
	PlantID   uint    `gorm:"index:idx_dp_score,priority:1" json:"plantId"`
	Day       string  `gorm:"size:10;index:idx_dp_score,priority:2" json:"day"`
	Dimension string  `gorm:"size:8" json:"dimension"`
	Score     float64 `json:"score"`
}

func (DpScore) TableName() string { return "dp_quality_scores" }

// DpIssue 质量问题清单
type DpIssue struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	RuleID    uint       `gorm:"index" json:"ruleId"`
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	Title     string     `gorm:"size:255" json:"title"`
	Dimension string     `gorm:"size:8" json:"dimension"`
	Asset     string     `gorm:"size:128" json:"asset"`
	Level     int        `json:"level"`
	Count     int        `json:"count"`                       // 命中记录数
	Status    string     `gorm:"size:16;index" json:"status"` // open|fixing|closed
	Assignee  string     `gorm:"size:32" json:"assignee"`
	FoundAt   time.Time  `json:"foundAt"`
	ClosedAt  *time.Time `json:"closedAt"`
	PlantName string     `gorm:"-" json:"plantName,omitempty"`
	RuleName  string     `gorm:"-" json:"ruleName,omitempty"`
}

func (DpIssue) TableName() string { return "dp_quality_issues" }

// DpMetricJob 指标计算调度与语义发布状态（指标本身复用 metric_defs）
type DpMetricJob struct {
	ID         uint      `gorm:"primaryKey" json:"-"`
	MetricCode string    `gorm:"size:64;uniqueIndex" json:"metricCode"`
	Mode       string    `gorm:"size:8" json:"mode"` // 实时|小时|日|月
	Cron       string    `gorm:"size:32" json:"cron"`
	Published  bool      `json:"published"`
	Version    string    `gorm:"size:16" json:"version"`
	LastRun    time.Time `json:"lastRun"`
	CostMs     float64   `json:"costMs"`
	Status     string    `gorm:"size:16" json:"status"` // success|failed|running
}

func (DpMetricJob) TableName() string { return "dp_metric_jobs" }

// DpAPI 共享 API 目录（平台级定义）
type DpAPI struct {
	ID     uint    `gorm:"primaryKey" json:"id"`
	Code   string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name   string  `gorm:"size:64" json:"name"`
	Method string  `gorm:"size:8" json:"method"`
	Path   string  `gorm:"size:128" json:"path"`
	Topic  string  `gorm:"size:16" json:"topic"`
	Auth   string  `gorm:"size:16" json:"auth"`
	Status string  `gorm:"size:16" json:"status"` // online|offline
	AvgMs  float64 `json:"avgMs"`
}

func (DpAPI) TableName() string { return "dp_apis" }

// DpAPICall API 调用量（厂站 × API × 日）
type DpAPICall struct {
	ID      uint   `gorm:"primaryKey" json:"-"`
	PlantID uint   `gorm:"index:idx_dp_call,priority:1" json:"plantId"`
	APIID   uint   `gorm:"column:api_id;index:idx_dp_call,priority:2" json:"apiId"`
	Day     string `gorm:"size:10" json:"day"`
	Calls   int64  `json:"calls"`
	Errors  int64  `json:"errors"`
}

func (DpAPICall) TableName() string { return "dp_api_calls" }

// DpApply 数据共享申请
type DpApply struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	APIID     uint       `gorm:"column:api_id" json:"apiId"`
	Applicant string     `gorm:"size:64" json:"applicant"`
	Purpose   string     `gorm:"size:255" json:"purpose"`
	Days      int        `json:"days"`                        // 申请使用期限（天）
	Status    string     `gorm:"size:16;index" json:"status"` // pending|approved|rejected
	Approver  string     `gorm:"size:64" json:"approver"`
	Opinion   string     `gorm:"size:255" json:"opinion"`
	CreatedAt time.Time  `json:"createdAt"`
	DecidedAt *time.Time `json:"decidedAt"`
	APIName   string     `gorm:"-" json:"apiName,omitempty"`
	PlantName string     `gorm:"-" json:"plantName,omitempty"`
}

func (DpApply) TableName() string { return "dp_share_applies" }

// DpReport 主管部门上报任务（plant_id=0 为集团级汇总上报）
type DpReport struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	Name      string    `gorm:"size:128" json:"name"`
	Target    string    `gorm:"size:64" json:"target"`
	Cycle     string    `gorm:"size:8" json:"cycle"` // 日|月|季
	Records   int64     `json:"records"`
	LastAt    time.Time `json:"lastAt"`
	NextAt    time.Time `json:"nextAt"`
	Status    string    `gorm:"size:16" json:"status"` // success|failed|pending
	PlantName string    `gorm:"-" json:"plantName,omitempty"`
}

func (DpReport) TableName() string { return "dp_report_tasks" }

// DpJob 数据任务日志（plant_id=0 为平台级任务）
type DpJob struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	Name      string    `gorm:"size:128" json:"name"`
	Kind      string    `gorm:"size:8" json:"kind"` // 采集|清洗|计算|同步|上报|备份
	StartAt   time.Time `gorm:"index" json:"startAt"`
	Seconds   float64   `json:"seconds"`
	Rows      int64     `json:"rows"`
	Status    string    `gorm:"size:16;index" json:"status"` // success|failed|running
	Msg       string    `gorm:"size:255" json:"msg"`
	PlantName string    `gorm:"-" json:"plantName,omitempty"`
}

func (DpJob) TableName() string { return "dp_job_logs" }

// DpBackup 数据备份记录（平台级，仅集团视角可见）
type DpBackup struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	Name     string    `gorm:"size:128" json:"name"`
	Kind     string    `gorm:"size:8" json:"kind"` // 全量|增量
	Target   string    `gorm:"size:32" json:"target"`
	SizeGB   float64   `json:"sizeGb"`
	At       time.Time `gorm:"index" json:"at"`
	Seconds  float64   `json:"seconds"`
	KeepDays int       `json:"keepDays"`
	Status   string    `gorm:"size:16" json:"status"` // success|failed
}

func (DpBackup) TableName() string { return "dp_backups" }

// ================= 公共 =================

// dataIsGroup 当前视角是否为集团节点（决定集团级记录与备份是否可见）
func dataIsGroup(sc *mw.Scope) bool { return sc.Org.Type == "group" }

// dataScoped 厂站级记录按 PlantIDs 过滤；集团视角额外包含 plant_id=0 的集团级记录
func dataScoped(db *gorm.DB, sc *mw.Scope) *gorm.DB {
	if dataIsGroup(sc) {
		return db.Where("(plant_id IN ? OR plant_id = 0)", sc.PlantIDs)
	}
	return db.Where("plant_id IN ?", sc.PlantIDs)
}

func dataPage(c *gin.Context, def int) (int, int) {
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

// dataRate 百分比，保留两位小数
func dataRate(a, b int64) float64 {
	if b <= 0 {
		return 0
	}
	return math.Round(float64(a)/float64(b)*10000) / 100
}

func dataRound(v float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(v*p) / p
}

// dataNames 厂站名（含 0 → 集团）
func (h *H) dataNames(ids []uint) map[uint]string {
	m := h.plantNames(ids)
	m[0] = "集团"
	return m
}

// dataAgg 分组统计项
type dataAgg struct {
	K        string  `json:"k"`
	N        int64   `json:"n"`
	V        float64 `json:"v"`
	Expected int64   `json:"expected,omitempty"`
	Received int64   `json:"received,omitempty"`
	Rate     float64 `json:"rate"`
}

type dataAggs struct {
	m     map[string]*dataAgg
	order []string
}

func newAggs(keys ...string) *dataAggs {
	a := &dataAggs{m: map[string]*dataAgg{}}
	for _, k := range keys {
		a.get(k)
	}
	return a
}

func (a *dataAggs) get(k string) *dataAgg {
	if x := a.m[k]; x != nil {
		return x
	}
	x := &dataAgg{K: k}
	a.m[k] = x
	a.order = append(a.order, k)
	return x
}

// list 按插入顺序输出；byN=true 时按 N 降序
func (a *dataAggs) list(byN bool) []dataAgg {
	out := make([]dataAgg, 0, len(a.order))
	for _, k := range a.order {
		x := *a.m[k]
		if x.Expected > 0 {
			x.Rate = dataRate(x.Received, x.Expected)
		}
		out = append(out, x)
	}
	if byN {
		sort.SliceStable(out, func(i, j int) bool { return out[i].N > out[j].N })
	}
	return out
}

func dayLabel(d string) string {
	if len(d) == 10 {
		return d[5:]
	}
	return d
}

// ================= 数据集成 =================

func (h *H) dataIntegration(c *gin.Context) {
	sc := mw.Get(c)
	var srcs []DpSource
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&srcs)
	names := h.dataNames(sc.PlantIDs)
	byKind := newAggs("SCADA", "IoT", "视频", "化验", "外部")
	byProto := newAggs()
	byPlant := newAggs()
	st := map[string]int64{}
	var pts int64
	var exp, rec int64
	var delay float64
	abnormal := []DpSource{}
	for _, s := range srcs {
		st[s.Status]++
		pts += int64(s.Points)
		exp += s.Expected
		rec += s.Received
		delay += s.Delay
		for _, a := range []*dataAgg{byKind.get(s.Kind), byProto.get(s.Protocol), byPlant.get(names[s.PlantID])} {
			a.N++
			a.V += float64(s.Points)
			a.Expected += s.Expected
			a.Received += s.Received
		}
		if s.Status != "online" {
			s.PlantName = names[s.PlantID]
			abnormal = append(abnormal, s)
		}
	}
	sort.SliceStable(abnormal, func(i, j int) bool { return abnormal[i].Status > abnormal[j].Status }) // offline 在前
	if len(abnormal) > 10 {
		abnormal = abnormal[:10]
	}
	plants := byPlant.list(false)
	sort.SliceStable(plants, func(i, j int) bool { return plants[i].Rate < plants[j].Rate })

	// 近 14 天到报率（取库里最近的 14 个日期）
	var arr []DpArrival
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&arr)
	days := newAggs()
	for _, x := range arr {
		d := days.get(x.Day)
		d.Expected += x.Expected
		d.Received += x.Received
	}
	trend := days.list(false)
	sort.Slice(trend, func(i, j int) bool { return trend[i].K < trend[j].K })
	if len(trend) > 14 {
		trend = trend[len(trend)-14:]
	}
	for i := range trend {
		trend[i].K = dayLabel(trend[i].K)
		trend[i].V = float64(trend[i].Received)
	}
	avgDelay := 0.0
	if len(srcs) > 0 {
		avgDelay = dataRound(delay/float64(len(srcs)), 1)
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{"sources": len(srcs), "online": st["online"], "delay": st["delay"], "offline": st["offline"],
			"points": pts, "expected": exp, "received": rec, "rate": dataRate(rec, exp), "avgDelay": avgDelay},
		"byKind": byKind.list(false), "byProtocol": byProto.list(true), "plants": plants, "trend": trend, "abnormal": abnormal,
	})
}

func (h *H) dataSources(c *gin.Context) {
	sc := mw.Get(c)
	page, size := dataPage(c, 10)
	q := h.DB.Model(&DpSource{}).Where("plant_id IN ?", sc.PlantIDs)
	if v := c.Query("kind"); v != "" {
		q = q.Where("kind = ?", v)
	}
	if v := c.Query("status"); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		q = q.Where("name LIKE ?", "%"+v+"%")
	}
	var total int64
	q.Count(&total)
	var list []DpSource
	q.Order("plant_id, id").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// ================= 数据资产 =================

var dataLayers = []string{"ODS", "DWD", "DWS", "ADS"}

func (h *H) dataAssetOverview(c *gin.Context) {
	sc := mw.Get(c)
	var as []DpAsset
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&as)
	names := h.dataNames(sc.PlantIDs)
	byLayer := newAggs(dataLayers...)
	byTopic := newAggs()
	bySec := newAggs("公开", "内部", "敏感")
	var rows, fields int64
	var size float64
	for _, a := range as {
		rows += a.Rows
		fields += int64(a.Fields)
		size += a.SizeMB
		for _, g := range []*dataAgg{byLayer.get(a.Layer), byTopic.get(a.Topic), bySec.get(a.Security)} {
			g.N++
			g.V += a.SizeMB
		}
	}
	hot := append([]DpAsset(nil), as...)
	sort.Slice(hot, func(i, j int) bool { return hot[i].Rows > hot[j].Rows })
	if len(hot) > 8 {
		hot = hot[:8]
	}
	for i := range hot {
		hot[i].PlantName = names[hot[i].PlantID]
	}
	layers := byLayer.list(false)
	for i := range layers {
		layers[i].V = dataRound(layers[i].V/1024, 2) // GB
	}
	resp.OK(c, gin.H{
		"kpi":     gin.H{"assets": len(as), "rows": rows, "fields": fields, "sizeGb": dataRound(size/1024, 2), "topics": len(byTopic.order), "plants": len(sc.PlantIDs)},
		"byLayer": layers, "byTopic": byTopic.list(true), "bySecurity": bySec.list(false), "hot": hot,
	})
}

func (h *H) dataAssets(c *gin.Context) {
	sc := mw.Get(c)
	page, size := dataPage(c, 10)
	q := h.DB.Model(&DpAsset{}).Where("plant_id IN ?", sc.PlantIDs)
	if v := c.Query("layer"); v != "" {
		q = q.Where("layer = ?", v)
	}
	if v := c.Query("topic"); v != "" {
		q = q.Where("topic = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		q = q.Where("(name LIKE ? OR tbl_name LIKE ?)", "%"+v+"%", "%"+v+"%")
	}
	var total int64
	q.Count(&total)
	var list []DpAsset
	q.Order("plant_id, id").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// dataLineage 资产血缘：沿 Upstream 向上追溯、向下展开（同厂站内）
func (h *H) dataLineage(c *gin.Context) {
	sc := mw.Get(c)
	var me DpAsset
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).Limit(1).Find(&me); me.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "资产不存在或无权访问")
		return
	}
	var all []DpAsset
	h.DB.Where("plant_id = ?", me.PlantID).Find(&all)
	by := map[string]DpAsset{}
	down := map[string][]string{}
	for _, a := range all {
		by[a.Code] = a
		for _, u := range strings.Split(a.Upstream, ",") {
			if u != "" {
				down[u] = append(down[u], a.Code)
			}
		}
	}
	type node struct {
		ID    uint   `json:"id"`
		Code  string `json:"code"`
		Name  string `json:"name"`
		Layer string `json:"layer"`
		Dir   string `json:"dir"` // up|self|down
	}
	type edge struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	nodes := []node{{me.ID, me.Code, me.Name, me.Layer, "self"}}
	seen := map[string]bool{me.Code: true}
	edges := []edge{}
	eSeen := map[string]bool{}
	addEdge := func(f, t string) {
		if k := f + ">" + t; !eSeen[k] {
			eSeen[k] = true
			edges = append(edges, edge{f, t})
		}
	}
	// 向上
	queue := []string{me.Code}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, u := range strings.Split(by[cur].Upstream, ",") {
			x, ok := by[u]
			if !ok {
				continue
			}
			addEdge(u, cur)
			if !seen[u] {
				seen[u] = true
				nodes = append(nodes, node{x.ID, x.Code, x.Name, x.Layer, "up"})
				queue = append(queue, u)
			}
		}
	}
	// 向下
	queue = []string{me.Code}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range down[cur] {
			addEdge(cur, d)
			if !seen[d] {
				seen[d] = true
				x := by[d]
				nodes = append(nodes, node{x.ID, x.Code, x.Name, x.Layer, "down"})
				queue = append(queue, d)
			}
		}
	}
	me.PlantName = h.dataNames([]uint{me.PlantID})[me.PlantID]
	resp.OK(c, gin.H{"asset": me, "nodes": nodes, "edges": edges})
}

// ================= 数据质量 =================

var dataDims = []string{"完整性", "准确性", "及时性", "一致性", "唯一性"}

func (h *H) dataQualityOverview(c *gin.Context) {
	sc := mw.Get(c)
	names := h.dataNames(sc.PlantIDs)
	var ss []DpScore
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&ss)
	latest := ""
	for _, s := range ss {
		if s.Day > latest {
			latest = s.Day
		}
	}
	// 日 → 平均分；最新日按维度、按厂站
	dayAgg := newAggs()
	dimAgg := newAggs(dataDims...)
	plantAgg := newAggs()
	for _, s := range ss {
		d := dayAgg.get(s.Day)
		d.N++
		d.V += s.Score
		if s.Day == latest {
			x := dimAgg.get(s.Dimension)
			x.N++
			x.V += s.Score
			p := plantAgg.get(names[s.PlantID])
			p.N++
			p.V += s.Score
		}
	}
	avg := func(l []dataAgg) []dataAgg {
		for i := range l {
			if l[i].N > 0 {
				l[i].V = dataRound(l[i].V/float64(l[i].N), 1)
			}
		}
		return l
	}
	trend := avg(dayAgg.list(false))
	sort.Slice(trend, func(i, j int) bool { return trend[i].K < trend[j].K })
	if len(trend) > 30 {
		trend = trend[len(trend)-30:]
	}
	for i := range trend {
		trend[i].K = dayLabel(trend[i].K)
	}
	dims := avg(dimAgg.list(false))
	plants := avg(plantAgg.list(false))
	sort.SliceStable(plants, func(i, j int) bool { return plants[i].V > plants[j].V })
	score, prev := 0.0, 0.0
	if n := len(trend); n > 0 {
		score = trend[n-1].V
		if n > 1 {
			prev = trend[n-2].V
		}
	}

	// 问题统计（权限范围内）
	var is []DpIssue
	h.DB.Select("id, rule_id, status, level, dimension").Where("plant_id IN ?", sc.PlantIDs).Find(&is)
	byStatus := newAggs("open", "fixing", "closed")
	byDimIssue := newAggs(dataDims...)
	ruleOpen := map[uint]int64{}
	ruleAll := map[uint]int64{}
	for _, x := range is {
		byStatus.get(x.Status).N++
		if x.Status != "closed" {
			byDimIssue.get(x.Dimension).N++
			ruleOpen[x.RuleID]++
		}
		ruleAll[x.RuleID]++
	}
	var rules []DpRule
	h.DB.Order("id").Find(&rules)
	type ruleRow struct {
		DpRule
		Open  int64 `json:"open"`
		Total int64 `json:"total"`
	}
	rr := make([]ruleRow, 0, len(rules))
	for _, r := range rules {
		rr = append(rr, ruleRow{r, ruleOpen[r.ID], ruleAll[r.ID]})
	}
	st := byStatus.list(false)
	closed := st[2].N
	resp.OK(c, gin.H{
		"kpi": gin.H{"score": score, "delta": dataRound(score-prev, 1), "rules": len(rules), "issues": len(is),
			"open": st[0].N, "fixing": st[1].N, "closed": closed, "fixRate": dataRate(closed, int64(len(is))), "day": latest},
		"dims": dims, "trend": trend, "plants": plants, "rules": rr, "issueDims": byDimIssue.list(false),
	})
}

func (h *H) dataIssues(c *gin.Context) {
	sc := mw.Get(c)
	page, size := dataPage(c, 10)
	q := h.DB.Model(&DpIssue{}).Where("plant_id IN ?", sc.PlantIDs)
	if v := c.Query("id"); v != "" { // T22-4：业务系统 ?id= 深链打开详情
		q = q.Where("id = ?", v)
	}
	if v := c.Query("status"); v != "" {
		if v == "todo" {
			q = q.Where("status <> ?", "closed")
		} else {
			q = q.Where("status = ?", v)
		}
	}
	if v := c.Query("dimension"); v != "" {
		q = q.Where("dimension = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []DpIssue
	q.Order("level, found_at DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	var rules []DpRule
	h.DB.Find(&rules)
	rn := map[uint]string{}
	for _, r := range rules {
		rn[r.ID] = r.Name
	}
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].RuleName = rn[list[i].RuleID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// dataIssueUpdate 问题整改流转：open → fixing → closed
func (h *H) dataIssueUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Status   string `json:"status"`
		Assignee string `json:"assignee"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "fixing" && in.Status != "closed") {
		resp.Fail(c, http.StatusBadRequest, "状态只能为 fixing 或 closed")
		return
	}
	var is DpIssue
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).Limit(1).Find(&is); is.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "问题不存在或无权访问")
		return
	}
	if is.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "问题已关闭")
		return
	}
	upd := map[string]any{"status": in.Status}
	if in.Assignee != "" {
		upd["assignee"] = in.Assignee
	} else if is.Assignee == "" {
		upd["assignee"] = h.dataUserName(sc)
	}
	if in.Status == "closed" {
		upd["closed_at"] = time.Now()
	}
	h.DB.Model(&is).Updates(upd)
	h.DB.First(&is, is.ID)
	resp.OK(c, is)
}

func (h *H) dataUserName(sc *mw.Scope) string {
	var u model.User
	h.DB.Select("id, name").Limit(1).Find(&u, sc.UserID)
	if u.Name == "" {
		return "当前用户"
	}
	return u.Name
}

// ================= 指标语义（复用 metric_defs） =================

func (h *H) dataMetricOverview(c *gin.Context) {
	sc := mw.Get(c)
	var defs []model.MetricDef
	h.DB.Order("category, id").Find(&defs)
	var jobs []DpMetricJob
	h.DB.Find(&jobs)
	jm := map[string]DpMetricJob{}
	for _, j := range jobs {
		jm[j.MetricCode] = j
	}
	type item struct {
		model.MetricDef
		Job *DpMetricJob `json:"job"`
	}
	items := make([]item, 0, len(defs))
	byCat := newAggs()
	byMode := newAggs("实时", "小时", "日", "月")
	var published, ok, failed int64
	for _, d := range defs {
		it := item{MetricDef: d}
		cat := byCat.get(d.Category)
		cat.N++
		if j, has := jm[d.Code]; has {
			j := j
			it.Job = &j
			byMode.get(j.Mode).N++
			if j.Published {
				published++
				cat.V++
			}
			switch j.Status {
			case "success":
				ok++
			case "failed":
				failed++
			}
		}
		items = append(items, it)
	}
	// 维度：按当前视角统计可用的维度成员数
	var units, devs, orgs int64
	h.DB.Model(&model.ProcessUnit{}).Where("plant_id IN ?", sc.PlantIDs).Count(&units)
	h.DB.Model(&model.Device{}).Where("plant_id IN ?", sc.PlantIDs).Count(&devs)
	h.DB.Model(&model.Org{}).Where("path LIKE ?", sc.Org.Path+"%").Count(&orgs)
	dims := []gin.H{
		{"k": "组织", "n": orgs, "desc": "集团 → 区域 → 厂站"},
		{"k": "厂站", "n": len(sc.PlantIDs), "desc": "当前视角下的厂站"},
		{"k": "工艺单元", "n": units, "desc": "预处理 / 生化 / 深度 / 污泥等"},
		{"k": "设备", "n": devs, "desc": "厂内与泵站、农污站设备"},
		{"k": "时间", "n": 4, "desc": "时 / 日 / 月 / 年"},
	}
	resp.OK(c, gin.H{
		"kpi":   gin.H{"metrics": len(defs), "published": published, "categories": len(byCat.order), "jobsOk": ok, "jobsFailed": failed, "dims": len(dims)},
		"items": items, "byCategory": byCat.list(true), "byMode": byMode.list(false), "dims": dims,
	})
}

// ================= 数据共享 =================

func (h *H) dataShareOverview(c *gin.Context) {
	sc := mw.Get(c)
	names := h.dataNames(sc.PlantIDs)
	var apis []DpAPI
	h.DB.Order("id").Find(&apis)
	var calls []DpAPICall
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&calls)
	per := map[uint]*dataAgg{}
	days := newAggs()
	var total, errs int64
	for _, x := range calls {
		a := per[x.APIID]
		if a == nil {
			a = &dataAgg{}
			per[x.APIID] = a
		}
		a.N += x.Calls
		a.V += float64(x.Errors)
		d := days.get(x.Day)
		d.N += x.Calls
		d.V += float64(x.Errors)
		total += x.Calls
		errs += x.Errors
	}
	type apiRow struct {
		DpAPI
		Calls  int64   `json:"calls"`
		Errors int64   `json:"errors"`
		ErrPct float64 `json:"errPct"`
	}
	rows := make([]apiRow, 0, len(apis))
	var online int64
	for _, a := range apis {
		r := apiRow{DpAPI: a}
		if p := per[a.ID]; p != nil {
			r.Calls, r.Errors = p.N, int64(p.V)
			r.ErrPct = dataRate(r.Errors, r.Calls)
		}
		if a.Status == "online" {
			online++
		}
		rows = append(rows, r)
	}
	trend := days.list(false)
	sort.Slice(trend, func(i, j int) bool { return trend[i].K < trend[j].K })
	if len(trend) > 14 {
		trend = trend[len(trend)-14:]
	}
	for i := range trend {
		trend[i].K = dayLabel(trend[i].K)
	}

	var aps []DpApply
	h.DB.Select("id, status").Where("plant_id IN ?", sc.PlantIDs).Find(&aps)
	st := newAggs("pending", "approved", "rejected")
	for _, x := range aps {
		st.get(x.Status).N++
	}
	var reps []DpReport
	dataScoped(h.DB, sc).Order("plant_id, id").Find(&reps)
	repSt := newAggs("success", "failed", "pending")
	for i := range reps {
		reps[i].PlantName = names[reps[i].PlantID]
		repSt.get(reps[i].Status).N++
	}
	sort.SliceStable(reps, func(i, j int) bool { return dataRepRank(reps[i].Status) < dataRepRank(reps[j].Status) })
	stl := st.list(false)
	rsl := repSt.list(false)
	resp.OK(c, gin.H{
		"kpi": gin.H{"apis": len(apis), "online": online, "calls": total, "errPct": dataRate(errs, total),
			"applies": len(aps), "pending": stl[0].N, "approved": stl[1].N, "rejected": stl[2].N,
			"reports": len(reps), "reportOk": rsl[0].N, "reportFailed": rsl[1].N},
		"apis": rows, "trend": trend, "reports": reps, "applyStatus": stl,
	})
}

func dataRepRank(s string) int {
	switch s {
	case "failed":
		return 0
	case "pending":
		return 1
	}
	return 2
}

func (h *H) dataApplies(c *gin.Context) {
	sc := mw.Get(c)
	page, size := dataPage(c, 8)
	q := h.DB.Model(&DpApply{}).Where("plant_id IN ?", sc.PlantIDs)
	if v := c.Query("id"); v != "" { // T22-4：业务系统 ?id= 深链打开详情
		q = q.Where("id = ?", v)
	}
	if v := c.Query("status"); v != "" {
		q = q.Where("status = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []DpApply
	q.Order("created_at DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	var apis []DpAPI
	h.DB.Select("id, name").Find(&apis)
	an := map[uint]string{}
	for _, a := range apis {
		an[a.ID] = a.Name
	}
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].APIName = an[list[i].APIID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// dataApplyUpdate 共享申请审批：仅 pending 可审批
func (h *H) dataApplyUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Status  string `json:"status"`
		Opinion string `json:"opinion"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "approved" && in.Status != "rejected") {
		resp.Fail(c, http.StatusBadRequest, "状态只能为 approved 或 rejected")
		return
	}
	var ap DpApply
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).Limit(1).Find(&ap); ap.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "申请不存在或无权访问")
		return
	}
	if ap.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "该申请已审批")
		return
	}
	op := strings.TrimSpace(in.Opinion)
	if op == "" {
		op = map[string]string{"approved": "同意共享", "rejected": "不予共享"}[in.Status]
	}
	now := time.Now()
	h.DB.Model(&ap).Updates(map[string]any{"status": in.Status, "opinion": op, "approver": h.dataUserName(sc), "decided_at": now})
	h.DB.First(&ap, ap.ID)
	resp.OK(c, ap)
}

// ================= 数据运维 =================

var dataStationLabel = map[string]string{"plant": "厂内设备", "pump": "泵站设备", "rural": "农污设备"}

func (h *H) dataOpsOverview(c *gin.Context) {
	sc := mw.Get(c)
	names := h.dataNames(sc.PlantIDs)

	// 链路监控：接入源状态
	var srcs []DpSource
	h.DB.Select("id, plant_id, kind, status, delay").Where("plant_id IN ?", sc.PlantIDs).Find(&srcs)
	link := newAggs("SCADA", "IoT", "视频", "化验", "外部")
	linkSt := map[string]int64{}
	for _, s := range srcs {
		a := link.get(s.Kind)
		a.N++
		if s.Status == "online" {
			a.V++
		}
		linkSt[s.Status]++
	}
	links := link.list(false)
	for i := range links {
		links[i].Rate = dataRate(int64(links[i].V), links[i].N)
	}

	// 设备在线率：按 devices 表统计；在线 = status <> offline，运行 = running
	type devRow struct {
		PlantID     uint
		StationType string
		Status      string
		N           int64
	}
	var drs []devRow
	h.DB.Model(&model.Device{}).Select("plant_id, station_type, status, count(*) as n").
		Where("plant_id IN ?", sc.PlantIDs).Group("plant_id, station_type, status").Scan(&drs)
	type devAgg struct {
		K       string  `json:"k"`
		N       int64   `json:"n"`
		Online  int64   `json:"online"`
		Running int64   `json:"running"`
		Fault   int64   `json:"fault"`
		Rate    float64 `json:"rate"`
	}
	byType := map[string]*devAgg{}
	byPlant := map[uint]*devAgg{}
	var tot devAgg
	status := map[string]int64{}
	for _, r := range drs {
		st := r.StationType
		if st == "" {
			st = "plant"
		}
		if byType[st] == nil {
			byType[st] = &devAgg{K: dataStationLabel[st]}
			if byType[st].K == "" {
				byType[st].K = st
			}
		}
		if byPlant[r.PlantID] == nil {
			byPlant[r.PlantID] = &devAgg{K: names[r.PlantID]}
		}
		status[r.Status] += r.N
		for _, a := range []*devAgg{byType[st], byPlant[r.PlantID], &tot} {
			a.N += r.N
			if r.Status != "offline" {
				a.Online += r.N
			}
			if r.Status == "running" {
				a.Running += r.N
			}
			if r.Status == "fault" {
				a.Fault += r.N
			}
		}
	}
	fin := func(m map[string]*devAgg, keys []string) []devAgg {
		out := []devAgg{}
		for _, k := range keys {
			if a := m[k]; a != nil {
				a.Rate = dataRate(a.Online, a.N)
				out = append(out, *a)
			}
		}
		return out
	}
	types := fin(byType, []string{"plant", "pump", "rural"})
	plants := []devAgg{}
	for _, a := range byPlant {
		a.Rate = dataRate(a.Online, a.N)
		plants = append(plants, *a)
	}
	sort.Slice(plants, func(i, j int) bool {
		if plants[i].Rate != plants[j].Rate {
			return plants[i].Rate < plants[j].Rate
		}
		return plants[i].K < plants[j].K
	})
	statusList := []dataAgg{}
	for _, k := range []string{"running", "stopped", "standby", "maintain", "fault", "offline"} {
		if status[k] > 0 {
			statusList = append(statusList, dataAgg{K: k, N: status[k]})
		}
	}

	// 任务日志：最近一次任务前 24 小时
	var jobs []DpJob
	dataScoped(h.DB, sc).Order("start_at DESC").Limit(600).Find(&jobs)
	jobKind := newAggs("采集", "清洗", "计算", "同步", "上报", "备份")
	jobSt := map[string]int64{}
	var since time.Time
	if len(jobs) > 0 {
		since = jobs[0].StartAt.Add(-24 * time.Hour)
	}
	var jobN int64
	var rows int64
	for _, j := range jobs {
		if j.StartAt.Before(since) {
			break
		}
		jobN++
		rows += j.Rows
		jobSt[j.Status]++
		a := jobKind.get(j.Kind)
		a.N++
		if j.Status == "failed" {
			a.V++
		}
	}
	recent := []DpJob{}
	for _, j := range jobs {
		if len(recent) >= 12 {
			break
		}
		j.PlantName = names[j.PlantID]
		recent = append(recent, j)
	}

	// 备份：仅集团视角
	group := dataIsGroup(sc)
	backups := []DpBackup{}
	var bkOk, bkN int64
	var bkSize float64
	if group {
		h.DB.Order("at DESC").Limit(30).Find(&backups)
		for _, b := range backups {
			bkN++
			if b.Status == "success" {
				bkOk++
			}
			bkSize += b.SizeGB
		}
		if len(backups) > 8 {
			backups = backups[:8]
		}
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{
			"devices": tot.N, "online": tot.Online, "running": tot.Running, "fault": tot.Fault, "onlineRate": dataRate(tot.Online, tot.N), "runRate": dataRate(tot.Running, tot.N),
			"links": len(srcs), "linkOnline": linkSt["online"], "linkDelay": linkSt["delay"], "linkOffline": linkSt["offline"], "linkRate": dataRate(linkSt["online"], int64(len(srcs))),
			"jobs": jobN, "jobOk": jobSt["success"], "jobFailed": jobSt["failed"], "jobRunning": jobSt["running"], "jobRows": rows,
			"backupVisible": group, "backupRate": dataRate(bkOk, bkN), "backupGb": dataRound(bkSize, 1),
		},
		"links": links, "deviceTypes": types, "devicePlants": plants, "deviceStatus": statusList,
		"jobKinds": jobKind.list(false), "jobs": recent, "backups": backups,
	})
}

func (h *H) dataJobs(c *gin.Context) {
	sc := mw.Get(c)
	page, size := dataPage(c, 10)
	q := dataScoped(h.DB.Model(&DpJob{}), sc)
	if v := c.Query("status"); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := c.Query("kind"); v != "" {
		q = q.Where("kind = ?", v)
	}
	var total int64
	q.Count(&total)
	var list []DpJob
	q.Order("start_at DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.dataNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}
