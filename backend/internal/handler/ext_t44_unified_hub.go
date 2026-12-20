package handler

// T44-01：集团全域统一待办指挥中枢与红线阻塞融合
//
// 本文件采用零冲突自注册模式：
//   - 通过 init() + AddRoutes 自注册 /api/biz/t44-hub/*，挂载 h.bizAudit() 与 h.bizLoad()，受 work 菜单守卫保护。
//   - 提供包内可复用聚合函数 t44HubCollectTodos，按 menus[group] 与 sc.PlantIDs / org_path 严格过滤，
//     对全部 10 类 T41-T43 专业业务表前置 HasTable 守卫，缺表静默跳过。
//   - 仅使用 GET 请求，所有非导出标识符均以 t44Hub 为前缀，避免与同包文件冲突。

import (
	"fmt"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT44UnifiedHub(a) })
}

// registerT44UnifiedHub 自注册统一待办指挥中枢接口（仅使用 GET/POST/PUT）。
func (h *H) registerT44UnifiedHub(a *gin.RouterGroup) {
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/t44-hub", bizMenuGuard("work"))
	bizR(g, http.MethodGet, "/summary", "集团全域统一待办指挥中枢汇总", h.t44HubSummary)
	bizR(g, http.MethodGet, "/redlines", "集团全域高危红线硬阻塞清单", h.t44HubRedlines)
}

// ---------------------------------------------------------------- 常量与业务域映射

const (
	t44HubDomainSafetyRedline = "safety_redline" // 安全与防汛红线
	t44HubDomainWaterQuality  = "water_quality"  // 水质与环保合规
	t44HubDomainSupplyDrain   = "supply_drain"   // 供排调度与客服
	t44HubDomainAssetFinance  = "asset_finance"  // 设备大修与经营
	t44HubDomainDataAI        = "data_ai"        // 数据治理与 AI 协同

	t44HubSludgeDiffThreshold = 3.0  // 污泥三段平衡超差红线阈值（%）
	t44HubOverBudgetTolerance = 1.10 // 大中小修决算超预算容忍度（+10%）
	t44HubLimitPerTable       = 80   // 单表聚合上限，避免极端大库拖慢首页
)

var t44HubDomainOrder = []string{
	t44HubDomainSafetyRedline,
	t44HubDomainWaterQuality,
	t44HubDomainSupplyDrain,
	t44HubDomainAssetFinance,
	t44HubDomainDataAI,
}

var t44HubDomainNames = map[string]string{
	t44HubDomainSafetyRedline: "安全与防汛红线",
	t44HubDomainWaterQuality:  "水质与环保合规",
	t44HubDomainSupplyDrain:   "供排调度与客服",
	t44HubDomainAssetFinance:  "设备大修与经营",
	t44HubDomainDataAI:        "数据治理与 AI 协同",
}

var t44HubLimsStatusNames = map[string]string{
	"planned":        "待采样",
	"sampled":        "已采样待检",
	"retained":       "留样待核验",
	"draft":          "待提交初审",
	"reviewed":       "待复核",
	"approved":       "待审签发布",
	"pending_review": "待复核",
	"rejected":       "已退回待重检",
}

var t44HubSampleTypeNames = map[string]string{
	"raw":      "原水样",
	"finished": "出厂水",
	"terminal": "管网末梢",
	"wwtp_out": "污水出水",
}

var t44HubHseTypeNames = map[string]string{
	"confined_space": "受限空间",
	"hot_work":       "动火作业",
	"height":         "高处作业",
	"hoist":          "吊装作业",
	"temp_elec":      "临时用电",
	"blind_plate":    "盲板抽堵",
	"excavation":     "动土作业",
	"road_break":     "断路作业",
}

var t44HubHseStatusNames = map[string]string{
	"draft":       "待气体检测",
	"gas_checked": "待审批签发",
	"approved":    "已签发待开工",
	"working":     "高危作业中",
	"suspended":   "暂停待复工",
}

var t44HubSludgeStatusNames = map[string]string{
	"created":    "已建单待出厂",
	"dispatched": "在途待签收",
	"received":   "已签收待核验",
	"verified":   "已核验待归档",
}

var t44HubDispatchStatusNames = map[string]string{
	"issued":    "待签收",
	"acked":     "已签收待执行",
	"executing": "调度执行中",
}

var t44HubMountainStatusNames = map[string]string{
	"issued":    "待叫应",
	"acked":     "已叫应待转移",
	"evacuated": "已转移待销号",
}

var t44HubBurstStatusNames = map[string]string{
	"reported":       "已接报待关阀",
	"valves_closed":  "已关阀待抢修",
	"repairing":      "抢修中待冲洗",
	"flushed_tested": "已冲洗待复水",
}

var t44HubHotlineStatusNames = map[string]string{
	"open":        "待受理",
	"dispatched":  "已派单处置中",
	"handled":     "已处置待回访",
	"supervising": "低分督办中",
}

var t44HubOverhaulStatusNames = map[string]string{
	"draft":     "草稿",
	"budgeted":  "待预算审批",
	"approved":  "已批待开工",
	"executing": "施工中",
	"accepted":  "已验收待决算",
}

// ---------------------------------------------------------------- 数据视图结构

type t44HubItem struct {
	bizWorkItem
	Domain        string `json:"domain"`
	DomainName    string `json:"domainName"`
	Module        string `json:"module"`
	PlantID       uint   `json:"plantId"`
	PlantName     string `json:"plantName"`
	IsRedline     bool   `json:"isRedline"`
	RedlineReason string `json:"redlineReason,omitempty"`
	Urgent        bool   `json:"urgent"`
}

type t44HubDomainStat struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Count        int64  `json:"count"`
	RedlineCount int64  `json:"redlineCount"`
}

type t44HubPlantRank struct {
	PlantID   uint   `json:"plantId"`
	PlantName string `json:"plantName"`
	Total     int64  `json:"total"`
	Redlines  int64  `json:"redlines"`
	Urgent    int64  `json:"urgent"`
}

type t44HubRedlineItem struct {
	Kind       string    `json:"kind"`
	ID         uint      `json:"id"`
	Domain     string    `json:"domain"`
	DomainName string    `json:"domainName"`
	Module     string    `json:"module"`
	PlantID    uint      `json:"plantId"`
	PlantName  string    `json:"plantName"`
	Title      string    `json:"title"`
	Reason     string    `json:"reason"`
	Status     string    `json:"status"`
	Severity   string    `json:"severity"` // critical|high
	Link       string    `json:"link"`
	Time       time.Time `json:"time"`
}

// ---------------------------------------------------------------- 通用辅助（全 t44Hub 前缀）

func t44HubEmptyDomainCounts() map[string]int64 {
	m := make(map[string]int64, len(t44HubDomainOrder))
	for _, k := range t44HubDomainOrder {
		m[k] = 0
	}
	return m
}

func t44HubOr(val, fallback string) string {
	if s := strings.TrimSpace(val); s != "" {
		return s
	}
	return fallback
}

func t44HubPickTime(candidates ...interface{}) time.Time {
	for _, c := range candidates {
		switch v := c.(type) {
		case *time.Time:
			if v != nil && !v.IsZero() {
				return *v
			}
		case time.Time:
			if !v.IsZero() {
				return v
			}
		}
	}
	return time.Now()
}

func t44HubPlantLabel(names map[uint]string, pid uint) string {
	if pid == 0 {
		return "全网/集团"
	}
	if n := strings.TrimSpace(names[pid]); n != "" {
		return n
	}
	return fmt.Sprintf("厂站#%d", pid)
}

func t44HubAllowZeroPlant(sc *mw.Scope, singlePlant bool) bool {
	if singlePlant || sc == nil {
		return false
	}
	return sc.Role == "admin" || sc.Org.Type == "group" || sc.RootPath == "/1/"
}

func t44HubApplyPlantScope(q *gorm.DB, sc *mw.Scope, singlePlant bool) (*gorm.DB, bool) {
	if sc == nil {
		return q, false
	}
	allowZero := t44HubAllowZeroPlant(sc, singlePlant)
	if len(sc.PlantIDs) == 0 {
		if allowZero {
			return q.Where("plant_id = 0"), true
		}
		return q, false
	}
	if allowZero {
		return q.Where("plant_id IN ? OR plant_id = 0", sc.PlantIDs), true
	}
	return q.Where("plant_id IN ?", sc.PlantIDs), true
}

func t44HubApplyOrgScope(q *gorm.DB, sc *mw.Scope, singlePlant bool) *gorm.DB {
	if sc == nil {
		return q.Where("1 = 0")
	}
	if !singlePlant && sc.Role == "admin" {
		return q
	}
	root := strings.TrimSpace(sc.RootPath)
	if root == "" {
		root = strings.TrimSpace(sc.Org.Path)
	}
	if root == "" {
		return q.Where("org_path = ''")
	}
	if singlePlant {
		// 指定单厂筛选时，只匹配归属该厂组织路径或其下级的水利任务，避免混入全集团记录
		return q.Where("org_path LIKE ?", root+"%")
	}
	return q.Where("org_path = '' OR org_path LIKE ? OR org_path IN ?", root+"%", bizAncestors(root))
}

func t44HubMapLookup(m map[string]string, key, fallback string) string {
	if v, ok := m[key]; ok && v != "" {
		return v
	}
	if key != "" {
		return key
	}
	return fallback
}

func t44HubSortItems(items []t44HubItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].IsRedline != items[j].IsRedline {
			return items[i].IsRedline
		}
		if items[i].Overdue != items[j].Overdue {
			return items[i].Overdue
		}
		li, lj := items[i].Level, items[j].Level
		if li <= 0 {
			li = 3
		}
		if lj <= 0 {
			lj = 3
		}
		if li != lj {
			return li < lj
		}
		return items[i].Time.After(items[j].Time)
	})
}

// ---------------------------------------------------------------- 包内可复用聚合函数

// t44HubCollectTodos 汇聚 T41–T45 全部专业业务待办，返回标准化待办条目及 5 大业务域计数。
// 供 ext_biz.go 的 bizWorkHome 复用；对每张表均前置 HasTable 守卫，缺表静默跳过。
func (h *H) t44HubCollectTodos(sc *mw.Scope, menus map[string]bool, names map[uint]string, now time.Time) ([]bizWorkItem, map[string]int64) {
	rich, domainCounts := h.t44HubCollectRich(sc, menus, names, now, false)
	out := make([]bizWorkItem, 0, len(rich))
	for _, it := range rich {
		out = append(out, it.bizWorkItem)
	}
	return out, domainCounts
}

// t44HubAggregateDomainCounts 统一聚合基础待办与 T41-T45 专业待办的 5 大业务域计数。
func t44HubAggregateDomainCounts(t44Items, baseItems []t44HubItem) map[string]int64 {
	dc := t44HubEmptyDomainCounts()
	for _, it := range t44Items {
		if _, ok := dc[it.Domain]; ok {
			dc[it.Domain]++
		}
	}
	for _, it := range baseItems {
		if _, ok := dc[it.Domain]; ok {
			dc[it.Domain]++
		}
	}
	return dc
}

// t44HubCountAllDomains 为 bizWorkHome 与 t44HubSummary 提供完全同源的 5 大域计数。
func (h *H) t44HubCountAllDomains(b *bizCtx, sc *mw.Scope, names map[uint]string, now time.Time, singlePlant bool) map[string]int64 {
	t44Items, _ := h.t44HubCollectRich(sc, b.menus, names, now, singlePlant)
	baseItems := h.t44HubCollectBaseTodos(b, sc, names, now)
	return t44HubAggregateDomainCounts(t44Items, baseItems)
}

func (h *H) t44HubCollectRich(sc *mw.Scope, menus map[string]bool, names map[uint]string, now time.Time, singlePlant bool) ([]t44HubItem, map[string]int64) {
	domainCounts := t44HubEmptyDomainCounts()
	if h == nil || h.DB == nil || sc == nil {
		return []t44HubItem{}, domainCounts
	}
	if names == nil {
		names = map[uint]string{}
	}
	if now.IsZero() {
		now = time.Now()
	}

	items := make([]t44HubItem, 0, 64)
	addItem := func(it t44HubItem) {
		it.DomainName = t44HubDomainNames[it.Domain]
		it.PlantName = t44HubPlantLabel(names, it.PlantID)
		if it.IsRedline || it.Overdue || it.Level == 1 {
			it.Urgent = true
		}
		items = append(items, it)
		if _, ok := domainCounts[it.Domain]; ok {
			domainCounts[it.Domain]++
		}
	}

	// 1. t41_lims_samples（menus["report"]，待复核/待一二三级签发等非终态样本 → /biz/report/lims）
	if menus["report"] && h.DB.Migrator().HasTable("t41_lims_samples") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T41LimsSample{}), sc, singlePlant); ok {
			var rows []T41LimsSample
			q.Where("status NOT IN ?", []string{"disposed", "published", "closed", "completed"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				overdue := r.RetainUntil != nil && r.RetainUntil.Before(now)
				lv := 2
				if overdue || r.Status == "rejected" {
					lv = 1
				}
				pname := t44HubPlantLabel(names, r.PlantID)
				stText := t44HubMapLookup(t44HubLimsStatusNames, r.Status, "待复核签发")
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "lims_sample",
						ID:      r.ID,
						Title:   fmt.Sprintf("LIMS样本 %s · %s", t44HubOr(r.Barcode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.PointName, "水质采样点")),
						Sub:     fmt.Sprintf("%s · %s · 采样人 %s", pname, t44HubMapLookup(t44HubSampleTypeNames, r.SampleType, "水质样本"), t44HubOr(r.Collector, "待指定")),
						Status:  stText,
						Action:  "样本复核签发",
						Level:   lv,
						Time:    t44HubPickTime(r.SampledAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/report/lims?id=%d", r.ID),
						Overdue: overdue,
					},
					Domain:  t44HubDomainWaterQuality,
					Module:  "专业 LIMS 实验室",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// 2. t41_hse_permits（menus["safety"]，draft/gas_checked/approved/working/suspended 等未关闭高危作业票 → /biz/safety/hse-permits）
	if menus["safety"] && h.DB.Migrator().HasTable("t41_hse_permits") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T41HsePermit{}), sc, singlePlant); ok {
			var rows []T41HsePermit
			q.Where("status IN ?", []string{"draft", "gas_checked", "approved", "working", "suspended"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				typeName := t44HubMapLookup(t44HubHseTypeNames, r.PermitType, "高危作业")
				stText := t44HubMapLookup(t44HubHseStatusNames, r.Status, "未关闭")
				gasTimeout := r.Status == "working" && t41NeedsContinuousGas(r.PermitType) && (r.LastGasAt == nil || now.Sub(*r.LastGasAt) > t41GasRetestWindow)
				overdue := gasTimeout || r.Status == "suspended"
				reason := fmt.Sprintf("%s作业票 [%s] 当前处于「%s」状态，尚未关票闭环", typeName, t44HubOr(r.Code, fmt.Sprintf("#%d", r.ID)), stText)
				if gasTimeout {
					reason = fmt.Sprintf("%s作业中气体检测超时未复测，触发安全红线阻断", typeName)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "hse_permit",
						ID:      r.ID,
						Title:   fmt.Sprintf("[%s] %s (%s)", typeName, t44HubOr(r.Title, "高危作业票"), t44HubOr(r.Code, fmt.Sprintf("#%d", r.ID))),
						Sub:     fmt.Sprintf("%s · %s · 申请人 %s", pname, t44HubOr(r.WorkArea, "厂区作业面"), t44HubOr(r.Applicant, "--")),
						Status:  stText,
						Action:  "门禁审批/关票",
						Level:   1,
						Time:    t44HubPickTime(r.ApprovedAt, r.LastGasAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/safety/hse-permits?id=%d", r.ID),
						Overdue: overdue,
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "八大高危作业票",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// 3. t41_ops_handovers（menus["report"]，待接班确认的电子交接班记录 → /biz/report/handover）
	if menus["report"] && h.DB.Migrator().HasTable("t41_ops_handovers") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T41OpsHandover{}), sc, singlePlant); ok {
			var rows []T41OpsHandover
			q.Where("status <> ?", "confirmed").
				Order("shift_date desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "ops_handover",
						ID:     r.ID,
						Title:  fmt.Sprintf("%s %s 电子交接班待确认", t44HubOr(r.ShiftDate, "当班"), t44HubOr(r.ShiftName, "班次")),
						Sub:    fmt.Sprintf("%s · 交班 %s → 接班 %s", pname, t44HubOr(r.HandoverFrom, "--"), t44HubOr(r.HandoverTo, "--")),
						Status: "待接班确认",
						Action: "接班确认",
						Level:  2,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/report/handover?id=%d", r.ID),
					},
					Domain:  t44HubDomainWaterQuality,
					Module:  "生产电子交接班",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// 4. t41_sludge_manifests（menus["material"]，过磅/三段平衡超差告警或在途待确认联单 → /biz/material/sludge）
	if menus["material"] && h.DB.Migrator().HasTable("t41_sludge_manifests") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T41SludgeManifest{}), sc, singlePlant); ok {
			var rows []T41SludgeManifest
			q.Where("status <> ? OR (diff_pct IS NOT NULL AND diff_pct > ? AND (diff_approved_by = '' OR diff_approved_at IS NULL))",
				"archived", t44HubSludgeDiffThreshold).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				unapprovedDiff := r.DiffPct != nil && *r.DiffPct > t44HubSludgeDiffThreshold && (strings.TrimSpace(r.DiffApprovedBy) == "" || r.DiffApprovedAt == nil)
				stText := t44HubMapLookup(t44HubSludgeStatusNames, r.Status, "在途待核验")
				sub := fmt.Sprintf("%s · 出厂净重 %.1f kg → %s", pname, r.OutNetWeightKg, t44HubOr(r.DestUnit, "处置单位"))
				action := "联单核验确认"
				lv := 2
				redlineReason := ""
				if unapprovedDiff {
					stText = "超差红线待审"
					sub = fmt.Sprintf("%s · 三段平衡偏差 %.2f%%（超 %.1f%% 红线）", pname, *r.DiffPct, t44HubSludgeDiffThreshold)
					action = "超差复核审批"
					lv = 1
					redlineReason = fmt.Sprintf("污泥联单 %s 三段平衡偏差 %.2f%% 超过 %.1f%% 红线，未审批禁止归档", r.ManifestNo, *r.DiffPct, t44HubSludgeDiffThreshold)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "sludge_manifest",
						ID:      r.ID,
						Title:   fmt.Sprintf("污泥联单 %s · %s", t44HubOr(r.ManifestNo, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.CarrierPlate, "待派车")),
						Sub:     sub,
						Status:  stText,
						Action:  action,
						Level:   lv,
						Time:    t44HubPickTime(r.InAt, r.OutAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/material/sludge?id=%d", r.ID),
						Overdue: unapprovedDiff,
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "污泥五联单",
					PlantID:       r.PlantID,
					IsRedline:     unapprovedDiff,
					RedlineReason: redlineReason,
				})
			}
		}
	}

	// 5. t41_hydro_dispatch_orders 与 t41_hydro_mountain_alerts（menus["hydro"]，→ /biz/hydro/flood）
	if menus["hydro"] && h.DB.Migrator().HasTable("t41_hydro_dispatch_orders") {
		var rows []T41HydroDispatchOrder
		t44HubApplyOrgScope(h.DB.Model(&T41HydroDispatchOrder{}), sc, singlePlant).
			Where("status IN ?", []string{"issued", "acked", "executing"}).
			Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
		for _, r := range rows {
			stText := t44HubMapLookup(t44HubDispatchStatusNames, r.Status, "调度中")
			lv := 2
			if r.Status == "issued" {
				lv = 1
			}
			addItem(t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:   "hydro_dispatch",
					ID:     r.ID,
					Title:  fmt.Sprintf("防洪调度令 %s · %s", t44HubOr(r.OrderCode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.ReservoirName, "水库")),
					Sub:    fmt.Sprintf("目标流量 %.1f m³/s · 目标水位 %.2f m · 下达人 %s", r.TargetFlowM3s, r.TargetLevelM, t44HubOr(r.Issuer, "--")),
					Status: stText,
					Action: "签收执行调度",
					Level:  lv,
					Time:   t44HubPickTime(r.IssuedAt, r.UpdatedAt, r.CreatedAt),
					Link:   fmt.Sprintf("/biz/hydro/flood?id=%d", r.ID),
				},
				Domain:  t44HubDomainSafetyRedline,
				Module:  "防洪调度令",
				PlantID: 0,
			})
		}
	}
	if menus["hydro"] && h.DB.Migrator().HasTable("t41_hydro_mountain_alerts") {
		var rows []T41HydroMountainAlert
		t44HubApplyOrgScope(h.DB.Model(&T41HydroMountainAlert{}), sc, singlePlant).
			Where("status <> ?", "closed").
			Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
		for _, r := range rows {
			stText := t44HubMapLookup(t44HubMountainStatusNames, r.Status, "预警待闭环")
			deadlineOver := r.Status == "issued" && r.IssuedAt != nil && r.ResponseDeadlineMin > 0 &&
				r.IssuedAt.Add(time.Duration(r.ResponseDeadlineMin)*time.Minute).Before(now)
			unacked := r.Status == "issued" || r.AckedAt == nil || r.IsTimeout || deadlineOver
			reason := ""
			if unacked {
				reason = fmt.Sprintf("山洪预警 %s（%s%s）尚未完成叫应闭环，降雨量 %.1f mm", t44HubOr(r.AlertCode, fmt.Sprintf("#%d", r.ID)), r.TownName, r.VillageName, r.RainfallMm)
			}
			addItem(t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:    "hydro_mountain",
					ID:      r.ID,
					Title:   fmt.Sprintf("山洪叫应 %s · %s%s", t44HubOr(r.AlertCode, fmt.Sprintf("#%d", r.ID)), r.TownName, r.VillageName),
					Sub:     fmt.Sprintf("降雨 %.1f mm · 组织人 %s · 时限 %d 分钟", r.RainfallMm, t44HubOr(r.WhoOrganize, "待指派"), r.ResponseDeadlineMin),
					Status:  stText,
					Action:  "立即叫应闭环",
					Level:   1,
					Time:    t44HubPickTime(r.IssuedAt, r.UpdatedAt, r.CreatedAt),
					Link:    fmt.Sprintf("/biz/hydro/flood?id=%d", r.ID),
					Overdue: r.IsTimeout || deadlineOver,
				},
				Domain:        t44HubDomainSafetyRedline,
				Module:        "山洪灾害叫应",
				PlantID:       0,
				IsRedline:     unacked,
				RedlineReason: reason,
			})
		}
	}

	// 6. t41_supply_burst_valves（menus["order"]，爆管关阀未复水关闭台账 → /biz/order/supply-dma）
	if menus["order"] && h.DB.Migrator().HasTable("t41_supply_burst_valves") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T41SupplyBurstValve{}), sc, singlePlant); ok {
			var rows []T41SupplyBurstValve
			q.Where("status <> ?", "reopened").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				stText := t44HubMapLookup(t44HubBurstStatusNames, r.Status, "未复水")
				overdue := r.OutageHours >= 12 || (r.CreatedAt.Add(12 * time.Hour).Before(now))
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "burst_valve",
						ID:      r.ID,
						Title:   fmt.Sprintf("爆管关阀 %s · %s (DN%d)", t44HubOr(r.EventCode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.Location, "管网位置"), r.PipeDnMm),
						Sub:     fmt.Sprintf("%s · 影响 %d 户 · 停水 %.1f h", pname, r.AffectedHouseholds, r.OutageHours),
						Status:  stText,
						Action:  "复水核验关阀",
						Level:   1,
						Time:    t44HubPickTime(r.TestedAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/order/supply-dma?id=%d", r.ID),
						Overdue: overdue,
					},
					Domain:        t44HubDomainSupplyDrain,
					Module:        "爆管关阀闭环",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: fmt.Sprintf("供水管网 %s 爆管关阀尚未复水闭环（影响 %d 户，当前：%s）", t44HubOr(r.Location, r.EventCode), r.AffectedHouseholds, stText),
				})
			}
		}
	}

	// 7. t42_cis_meter_readings 与 t42_hotline_tickets（menus["public"]，→ /biz/public/supply-cis）
	if menus["public"] && h.DB.Migrator().HasTable("t42_cis_meter_readings") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T42CisMeterReading{}), sc, singlePlant); ok {
			var rows []T42CisMeterReading
			q.Where("status = ?", "pending_verify").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "cis_reading",
						ID:     r.ID,
						Title:  fmt.Sprintf("异常抄表复核 %s · %s", t44HubOr(r.ReadCode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.CustomerName, r.AccountCode)),
						Sub:    fmt.Sprintf("%s · %s · 本期 %.1f m³（突增 %.1f%%）", pname, t44HubOr(r.PeriodMonth, "当期"), r.UsageM3, r.SpikePct),
						Status: "待人工复核",
						Action: "抄表异常复核",
						Level:  2,
						Time:   t44HubPickTime(r.RecordedAt, r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/public/supply-cis?id=%d", r.ID),
					},
					Domain:  t44HubDomainSupplyDrain,
					Module:  "供水营业 CIS",
					PlantID: r.PlantID,
				})
			}
		}
	}
	if menus["public"] && h.DB.Migrator().HasTable("t42_hotline_tickets") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T42HotlineTicket{}), sc, singlePlant); ok {
			var rows []T42HotlineTicket
			q.Where("status <> ?", "closed").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isLowScore := r.Status == "supervising" || (r.SatisfyScore > 0 && r.SatisfyScore <= 2)
				lv := 2
				if isLowScore || r.Urgency == "紧急" {
					lv = 1
				}
				scoreNote := ""
				if r.SatisfyScore > 0 {
					scoreNote = fmt.Sprintf(" · 满意度 %d 分", r.SatisfyScore)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "hotline_ticket",
						ID:      r.ID,
						Title:   fmt.Sprintf("96热线 %s · %s", t44HubOr(r.TicketCode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.Category, "客服工单")),
						Sub:     fmt.Sprintf("%s · %s · %s%s", pname, t44HubOr(r.CallerName, "市民"), t44HubOr(r.Address, "服务区域"), scoreNote),
						Status:  t44HubMapLookup(t44HubHotlineStatusNames, r.Status, "未结案"),
						Action:  "热线督办结案",
						Level:   lv,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/public/supply-cis?id=%d", r.ID),
						Overdue: isLowScore,
					},
					Domain:  t44HubDomainSupplyDrain,
					Module:  "96xxx 客服热线",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// 8. t42_eam_overhauls 与 t42_eam_special_locks（menus["equip"]，→ /biz/equip/overhaul）
	if menus["equip"] && h.DB.Migrator().HasTable("t42_eam_overhauls") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T42EamOverhaul{}), sc, singlePlant); ok {
			var rows []T42EamOverhaul
			q.Where("status IN ? OR (status <> ? AND budget_yuan > 0 AND final_account_yuan > budget_yuan * ? AND over_budget_approved = ?)",
				[]string{"budgeted", "accepted"}, "settled", t44HubOverBudgetTolerance, false).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				overBudget := r.BudgetYuan > 0 && r.FinalAccountYuan > r.BudgetYuan*t44HubOverBudgetTolerance+1e-6 && !r.OverBudgetApproved
				stText := t44HubMapLookup(t44HubOverhaulStatusNames, r.Status, "待审批决算")
				action := "大修审批决算"
				lv := 2
				if overBudget {
					stText = "超概待批决算"
					action = "超概审批放行"
					lv = 1
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "eam_overhaul",
						ID:      r.ID,
						Title:   fmt.Sprintf("[%s] %s (%s)", t44HubOr(r.RepairLevel, "设备修"), t44HubOr(r.Title, "维保工程"), t44HubOr(r.OrderCode, fmt.Sprintf("#%d", r.ID))),
						Sub:     fmt.Sprintf("%s · 预算 ¥%.0f / 决算 ¥%.0f", pname, r.BudgetYuan, r.FinalAccountYuan),
						Status:  stText,
						Action:  action,
						Level:   lv,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/equip/overhaul?id=%d", r.ID),
						Overdue: overBudget,
					},
					Domain:  t44HubDomainAssetFinance,
					Module:  "大中小修预算决算",
					PlantID: r.PlantID,
				})
			}
		}
	}
	if menus["equip"] && h.DB.Migrator().HasTable("t42_eam_special_locks") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T42EamSpecialLock{}), sc, singlePlant); ok {
			var rows []T42EamSpecialLock
			q.Where("status = ?", "locked").
				Order("triggered_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				reason := t44HubOr(r.LockReason, fmt.Sprintf("特种设备 %s（%s）定检超期，已联锁冻结区域作业", r.EquipName, r.EquipCode))
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "eam_special_lock",
						ID:      r.ID,
						Title:   fmt.Sprintf("特检超期锁票 %s · %s", t44HubOr(r.LockCode, fmt.Sprintf("#%d", r.ID)), t44HubOr(r.EquipName, r.EquipCode)),
						Sub:     fmt.Sprintf("%s · 区域 %s · 定检到期 %s", pname, t44HubOr(r.WorkArea, "--"), r.NextInspectAt.Format("2006-01-02")),
						Status:  "超期锁票中",
						Action:  "特检复检解锁",
						Level:   1,
						Time:    t44HubPickTime(r.TriggeredAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/equip/overhaul?id=%d", r.ID),
						Overdue: true,
					},
					Domain:        t44HubDomainAssetFinance,
					Module:        "特种设备超期锁票",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// 9. t43_data_quality_locks（menus["data"]，月报质量反向锁 status='locked' → /biz/data/lineage-lock）
	if menus["data"] && h.DB.Migrator().HasTable("t43_data_quality_locks") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T43DataQualityLock{}), sc, singlePlant); ok {
			var rows []T43DataQualityLock
			q.Where("status = ?", "locked").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				reason := t44HubOr(r.LockReason, fmt.Sprintf("%s %s 数据质量综合分 %.1f 低于阈值 %.1f（严重问题 %d 项），月报审核已反向锁定", pname, r.Month, r.CompositeScore, r.ThresholdScore, r.OpenSevereCount))
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "data_quality_lock",
						ID:      r.ID,
						Title:   fmt.Sprintf("月报质量反向锁 · %s %s", pname, r.Month),
						Sub:     fmt.Sprintf("综合分 %.1f / 阈值 %.1f · 严重问题 %d 项", r.CompositeScore, r.ThresholdScore, r.OpenSevereCount),
						Status:  "反向锁定中",
						Action:  "质量整改解锁",
						Level:   1,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/data/lineage-lock?id=%d", r.ID),
						Overdue: true,
					},
					Domain:        t44HubDomainDataAI,
					Module:        "数据质量月报锁",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// 10. t43_ai_proposals（menus["config"]，pending_review 待人工审签 AI 建议单 → /biz/config/ai-collab）
	if menus["config"] && h.DB.Migrator().HasTable("t43_ai_proposals") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T43AiProposal{}), sc, singlePlant); ok {
			var rows []T43AiProposal
			q.Where("status = ?", "pending_review").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "ai_proposal",
						ID:     r.ID,
						Title:  fmt.Sprintf("AI研判待审签 · %s (%s)", t44HubOr(r.Title, "智能建议单"), t44HubOr(r.ProposalCode, fmt.Sprintf("#%d", r.ID))),
						Sub:    fmt.Sprintf("%s · %s · 置信度 %.0f%%", pname, t44HubOr(r.Domain, "AI 协同"), r.ConfidencePct),
						Status: "待人工审签",
						Action: "AI审签处置",
						Level:  2,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/config/ai-collab?id=%d", r.ID),
					},
					Domain:  t44HubDomainDataAI,
					Module:  "AI 人机审签协同",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// 11. t45_fence_sos_events（menus["safety"]，电子围栏/人员SOS未闭环告警 → /biz/safety/protect?tab=sos）
	if menus["safety"] && h.DB.Migrator().HasTable("t45_fence_sos_events") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T45FenceSosEvent{}), sc, singlePlant); ok {
			var rows []T45FenceSosEvent
			q.Where("status IN ?", []string{"open", "acked"}).
				Order("triggered_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			sosNames := map[string]string{
				"fence_intrusion": "电子围栏越界",
				"sos_help":        "人员一键SOS",
				"stay_timeout":    "危险区超时滞留",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				evLabel := t44HubMapLookup(sosNames, r.EventType, "围栏/SOS")
				stLabel := "未响应"
				actLabel := "响应确认"
				if r.Status == "acked" {
					stLabel = "处置中待闭环"
					actLabel = "处置销号"
				}
				reason := fmt.Sprintf("%s %s 发生%s（区域：%s，人员：%s）", pname, t44HubOr(r.EventCode, ""), evLabel, t44HubOr(r.ZoneName, "--"), t44HubOr(r.PersonName, "--"))
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t45_fence_sos",
						ID:      r.ID,
						Title:   fmt.Sprintf("%s · %s", evLabel, t44HubOr(r.ZoneName, r.EventCode)),
						Sub:     fmt.Sprintf("%s · 人员 %s（%s）", pname, t44HubOr(r.PersonName, "--"), t44HubOr(r.BadgeNo, "--")),
						Status:  stLabel,
						Action:  actLabel,
						Level:   1,
						Time:    t44HubPickTime(r.TriggeredAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/safety/protect?tab=sos&id=%d", r.ID),
						Overdue: r.Status == "open",
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "电子围栏与人员SOS",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// 12. t45_fire_facilities（menus["safety"]，消防设施超期/故障 → /biz/safety/protect?tab=fire）
	if menus["safety"] && h.DB.Migrator().HasTable("t45_fire_facilities") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T45FireFacility{}), sc, singlePlant); ok {
			var rows []T45FireFacility
			q.Where("status IN ?", []string{"overdue", "fault"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				stLabel := "故障待修"
				if r.Status == "overdue" {
					stLabel = "定检超期"
				}
				reason := fmt.Sprintf("%s 消防设施 %s（%s，位置：%s）状态为%s，须立即点检换装", pname, r.Name, r.FacCode, t44HubOr(r.Location, "--"), stLabel)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t45_fire_facility",
						ID:      r.ID,
						Title:   fmt.Sprintf("消防%s · %s", stLabel, t44HubOr(r.Name, r.FacCode)),
						Sub:     fmt.Sprintf("%s · %s · 到期 %s", pname, t44HubOr(r.Location, "--"), t44HubOr(r.ExpireDate, "--")),
						Status:  stLabel,
						Action:  "点检/报修",
						Level:   1,
						Time:    t44HubPickTime(r.LastInspectAt, r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/safety/protect?tab=fire&id=%d", r.ID),
						Overdue: r.Status == "overdue",
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "消防设施超期故障",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// 13. t45_env_online_marks（menus["report"]，待审 CEMS/在线监测异常法定标记 → /biz/report/env-permit?tab=marks）
	if menus["report"] && h.DB.Migrator().HasTable("t45_env_online_marks") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T45EnvOnlineMark{}), sc, singlePlant); ok {
			var rows []T45EnvOnlineMark
			q.Where("status = ?", "pending").
				Order("created_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			markTypeNames := map[string]string{
				"maintenance": "停运检修",
				"fault":       "故障排查",
				"calibration": "校准比对",
				"shutdown":    "工况停机",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				mtName := t44HubMapLookup(markTypeNames, r.MarkType, "异常标记")
				lvl := 2
				stLabel := "待审核凭证"
				if r.NeedsDualReview {
					lvl = 1
					stLabel = "待双人复核"
				}
				reason := ""
				if r.NeedsDualReview {
					reason = fmt.Sprintf("%s 在线标记 %s（%s）延迟补标或累计超时，触发双人复核门禁", pname, r.MarkCode, r.PointName)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t45_env_online_mark",
						ID:     r.ID,
						Title:  fmt.Sprintf("在线异常标记 · %s（%s）", t44HubOr(r.PointName, r.MetricCode), mtName),
						Sub:    fmt.Sprintf("%s · 凭证 %s · 时长 %.1fh", pname, t44HubOr(r.VoucherNo, "--"), r.DurationHours),
						Status: stLabel,
						Action: "凭证审签",
						Level:  lvl,
						Time:   t44HubPickTime(r.EndAt, r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/report/env-permit?tab=marks&id=%d", r.ID),
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "在线异常法定标记",
					PlantID:       r.PlantID,
					IsRedline:     r.NeedsDualReview,
					RedlineReason: reason,
				})
			}
		}
	}

	// 14. t45_env_inspections（menus["report"]，未销号环保督察问题 → /biz/report/env-permit?tab=inspections）
	if menus["report"] && h.DB.Migrator().HasTable("t45_env_inspections") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T45EnvInspection{}), sc, singlePlant); ok {
			var rows []T45EnvInspection
			q.Where("status <> ?", "closed").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			inspStNames := map[string]string{
				"open":       "待派单整改",
				"rectifying": "整改中",
				"verified":   "已复核待销号",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isMajor := r.Severity == "major"
				lvl := 2
				if isMajor {
					lvl = 1
				}
				reason := ""
				if isMajor {
					reason = fmt.Sprintf("%s 重大环保督察问题 %s（%s）未销号，阻塞排污许可执行报告归档", pname, r.InspectCode, r.SourceOrg)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t45_env_inspection",
						ID:      r.ID,
						Title:   fmt.Sprintf("环保督察整改 · %s（%s）", t44HubOr(r.InspectCode, ""), t44HubOr(r.SourceOrg, "督察组")),
						Sub:     fmt.Sprintf("%s · %s · 期限 %s", pname, t44HubOr(r.IssueDesc, "--"), t44HubOr(r.Deadline, "--")),
						Status:  t44HubMapLookup(inspStNames, r.Status, "整改中"),
						Action:  "督察销号",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/report/env-permit?tab=inspections&id=%d", r.ID),
						Overdue: isMajor,
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "环保督察整改销号",
					PlantID:       r.PlantID,
					IsRedline:     isMajor,
					RedlineReason: reason,
				})
			}
		}
	}

	// ------------------------------------------------------------ T48 全产业链主业核心待办与红线
	// T48-02: 欠费停复水审批单（menus["cis"]，→ /biz/cis/billing?tab=shutoffs&id=<id>）
	if menus["cis"] && h.DB.Migrator().HasTable("t48_cis_shutoff_orders") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48CisShutoffOrder{}), sc, singlePlant); ok {
			var rows []T48CisShutoffOrder
			q.Where("status IN ?", []string{"reminded", "approved"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"reminded": "已催告待批", "approved": "已批待停水"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isCrit := r.UserCategory == "resident" && r.OverdueDays >= 60
				lvl := 2
				if isCrit {
					lvl = 1
				}
				reason := ""
				if isCrit {
					reason = fmt.Sprintf("%s 居民停水单 %s 逾期 %d 天（≥60天民生红线），需审慎复核审批", pname, r.OrderCode, r.OverdueDays)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t48_cis_shutoff",
						ID:      r.ID,
						Title:   fmt.Sprintf("停复水单 · %s（%s）", t44HubOr(r.OrderCode, ""), t44HubOr(r.CustomerName, "用水户")),
						Sub:     fmt.Sprintf("%s · 欠费 ¥%.2f · 逾期 %d 天", pname, r.ArrearsAmount, r.OverdueDays),
						Status:  t44HubMapLookup(stNames, r.Status, "待办"),
						Action:  "停复水审批",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/cis/billing?tab=shutoffs&id=%d", r.ID),
						Overdue: r.OverdueDays >= 60,
					},
					Domain:        t44HubDomainSupplyDrain,
					Module:        "欠费停复水闭环",
					PlantID:       r.PlantID,
					IsRedline:     isCrit,
					RedlineReason: reason,
				})
			}
		}
	}

	// T48-02: JJG 162 到期轮换贸易水表（menus["cis"]，→ /biz/cis/audit-meter?tab=meters&id=<id>）
	if menus["cis"] && h.DB.Migrator().HasTable("t48_cis_water_meters") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48CisWaterMeter{}), sc, singlePlant); ok {
			var rows []T48CisWaterMeter
			q.Where("status = ?", "due_rotate").
				Order("next_due_date asc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t48_cis_meter_due",
						ID:      r.ID,
						Title:   fmt.Sprintf("水表到期轮换 · %s（DN%d）", t44HubOr(r.MeterCode, ""), r.CaliberDn),
						Sub:     fmt.Sprintf("%s · %s · 强检到期 %s", pname, t44HubOr(r.CustomerName, "贸易结算户"), t44HubOr(r.NextDueDate, "--")),
						Status:  "待强检轮换",
						Action:  "安排轮换",
						Level:   2,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/cis/audit-meter?tab=meters&id=%d", r.ID),
						Overdue: r.NextDueDate != "" && r.NextDueDate < now.Format("2006-01-02"),
					},
					Domain:  t44HubDomainSupplyDrain,
					Module:  "JJG 162 表务强检",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// T48-04: 污水核心工艺参数变更审批（menus["wwtp"]，注意列名 change_status）
	if menus["wwtp"] && h.DB.Migrator().HasTable("t48_wwtp_process_changes") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48WwtpProcessChange{}), sc, singlePlant); ok {
			var rows []T48WwtpProcessChange
			q.Where("change_status IN ?", []string{"submitted", "approved"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"submitted": "待审批", "approved": "已批待执行"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isHigh := r.RiskLevel == "high"
				lvl := 2
				if isHigh {
					lvl = 1
				}
				reason := ""
				if isHigh {
					reason = fmt.Sprintf("%s 高风险工艺变更 %s（%s %s→%s），须双人审批并落实回退预案", pname, r.ChangeCode, r.ParamName, r.BeforeVal, r.AfterVal)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t48_wwtp_change",
						ID:     r.ID,
						Title:  fmt.Sprintf("工艺参数变更 · %s（%s）", t44HubOr(r.ChangeCode, ""), t44HubOr(r.ParamName, "核心参数")),
						Sub:    fmt.Sprintf("%s · %s → %s", pname, t44HubOr(r.BeforeVal, "--"), t44HubOr(r.AfterVal, "--")),
						Status: t44HubMapLookup(stNames, r.Status, "待审批"),
						Action: "审批执行",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/wwtp/process-plan?tab=changes&id=%d", r.ID),
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "工艺变更审批",
					PlantID:       r.PlantID,
					IsRedline:     isHigh,
					RedlineReason: reason,
				})
			}
		}
	}

	// T48-05: 排水第三方施工保护受控审批（menus["drainage"]，注意列名 prot_stage）
	if menus["drainage"] && h.DB.Migrator().HasTable("t48_drain_third_party_prots") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48DrainThirdPartyProt{}), sc, singlePlant); ok {
			var rows []T48DrainThirdPartyProt
			q.Where("prot_stage IN ?", []string{"reported", "scheme_approved", "suspended"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"reported": "待审方案", "scheme_approved": "待进场监护", "suspended": "责令停工"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.Stage == "suspended" || r.RiskLevel == "high"
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s 第三方涉管施工 %s（%s）当前状态「%s」/高风险，严防挖断主干管", pname, r.ProtCode, r.ProjectName, t44HubMapLookup(stNames, r.Stage, r.Stage))
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t48_drain_third_party",
						ID:      r.ID,
						Title:   fmt.Sprintf("第三方施工保护 · %s（%s）", t44HubOr(r.ProtCode, ""), t44HubOr(r.ProjectName, "涉管施工")),
						Sub:     fmt.Sprintf("%s · %s", pname, t44HubOr(r.ConstructorOrg, "施工单位")),
						Status:  t44HubMapLookup(stNames, r.Stage, "待处置"),
						Action:  "监护审批",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/drainage/maint-env?tab=third-party&id=%d", r.ID),
						Overdue: r.Stage == "suspended",
					},
					Domain:        t44HubDomainSupplyDrain,
					Module:        "第三方施工保护",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// T48-06: 全面预算超支红灯预警（menus["finance"]，alert_level='red'）
	if menus["finance"] && h.DB.Migrator().HasTable("t48_annual_budgets") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48AnnualBudget{}), sc, singlePlant); ok {
			var rows []T48AnnualBudget
			q.Where("alert_level = ?", "red").
				Order("exec_rate_pct desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				reason := fmt.Sprintf("%s 预算科目 %s（%s）执行率 %.1f%% 已超 100%% 红灯线", pname, r.CostCenter, r.Category, r.ExecRatePct)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t48_budget_red",
						ID:      r.ID,
						Title:   fmt.Sprintf("超预算红灯 · %s（%s/%s）", t44HubOr(r.BudgetCode, ""), r.CostCenter, r.Category),
						Sub:     fmt.Sprintf("%s · 执行率 %.1f%% · 预算 %.2f 万元", pname, r.ExecRatePct, r.AnnualBudgetWan),
						Status:  "红灯超支",
						Action:  "核查控费",
						Level:   1,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/finance/budget-cost?tab=budgets&id=%d", r.ID),
						Overdue: true,
					},
					Domain:        t44HubDomainAssetFinance,
					Module:        "全面预算控费",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// T48-06: 变配电电气两票在办/待许可（menus["safety"]，→ /biz/safety/two-tickets?tab=two-tickets&id=<id>）
	if menus["safety"] && h.DB.Migrator().HasTable("t48_electric_two_tickets") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T48ElectricTwoTicket{}), sc, singlePlant); ok {
			var rows []T48ElectricTwoTicket
			q.Where("status IN ?", []string{"draft", "issued", "permitted", "executing"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"draft": "草稿待签发", "issued": "已签发待许可", "permitted": "已许可待开工", "executing": "执行中"}
			tpNames := map[string]string{"work_first": "第一种工作票", "work_second": "第二种工作票", "switch_op": "倒闸操作票"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.TicketType == "work_first" || r.TicketType == "switch_op"
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s %s（%s %s）尚未终结闭环，涉高压电气红线", pname, t44HubMapLookup(tpNames, r.TicketType, "电气票"), r.SubstationName, r.VoltageLevel)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t48_electric_ticket",
						ID:     r.ID,
						Title:  fmt.Sprintf("%s · %s（%s）", t44HubMapLookup(tpNames, r.TicketType, "电气两票"), t44HubOr(r.TicketCode, ""), r.VoltageLevel),
						Sub:    fmt.Sprintf("%s · %s", pname, t44HubOr(r.SubstationName, "变配电室")),
						Status: t44HubMapLookup(stNames, r.Status, "在办"),
						Action: "许可闭环",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/safety/two-tickets?tab=two-tickets&id=%d", r.ID),
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "变配电电气两票",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// ------------------------------------------------------------ T49 深度主从子表待办与工艺预警
	// T49-02: 待审批水费账单冲红/退补调账（menus["cis"]，→ /biz/cis/billing?tab=adjustments&id=<id>）
	if menus["cis"] && h.DB.Migrator().HasTable("t49_cis_bill_adjustments") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T49CisBillAdjustment{}), sc, singlePlant); ok {
			var rows []T49CisBillAdjustment
			q.Where("status = ?", "submitted").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			adjTypeNames := map[string]string{
				"credit_reduce":    "错抄核减",
				"debit_supplement": "漏抄补收",
				"leak_waiver":      "暗漏减免",
				"red_reverse":      "整单冲红",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.AdjType == "red_reverse" || r.AdjustAmount >= 500
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s 账单调账 %s（%s ¥%.2f）金额较大或涉及整单冲红，须异人复核审批", pname, r.AdjCode, t44HubMapLookup(adjTypeNames, r.AdjType, "退补调账"), r.AdjustAmount)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t49_cis_bill_adj",
						ID:     r.ID,
						Title:  fmt.Sprintf("水费调账 · %s（%s）", t44HubOr(r.AdjCode, ""), t44HubOr(r.CustomerName, "用水户")),
						Sub:    fmt.Sprintf("%s · %s ¥%.2f · 账单 %s", pname, t44HubMapLookup(adjTypeNames, r.AdjType, "调账"), r.AdjustAmount, t44HubOr(r.BillCode, "--")),
						Status: "待审批",
						Action: "复核调账",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/cis/billing?tab=adjustments&id=%d", r.ID),
					},
					Domain:        t44HubDomainSupplyDrain,
					Module:        "账单冲红与退补",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// T49-03: 污水生化工艺诊断异常预警（menus["wwtp"]，非 optimal，sludge_bulking 标红线）
	if menus["wwtp"] && h.DB.Migrator().HasTable("t49_wwtp_bio_diagnostics") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T49WwtpBioDiagnostic{}), sc, singlePlant); ok {
			var rows []T49WwtpBioDiagnostic
			q.Where("diag_status <> ?", "optimal").
				Order("diag_date desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{
				"sludge_bulking": "污泥膨胀预警",
				"low_cn":         "低碳源预警",
				"over_aeration":  "过曝气耗能",
				"over_dosing":    "加药过量",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.DiagStatus == "sludge_bulking"
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s 生化诊断 %s 检出 SVI=%.1f mL/g（污泥膨胀风险），须及时调整排泥与曝气策略", pname, r.DiagCode, r.SviMlG)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t49_wwtp_bio_diag",
						ID:     r.ID,
						Title:  fmt.Sprintf("生化诊断异常 · %s（%s）", t44HubOr(r.DiagCode, ""), t44HubMapLookup(stNames, r.DiagStatus, "工艺异常")),
						Sub:    fmt.Sprintf("%s · SVI %.1f / C:N %.2f / 气水比 %.2f", pname, r.SviMlG, r.CnRatio, r.AirWaterRatio),
						Status: t44HubMapLookup(stNames, r.DiagStatus, "待调控"),
						Action: "工艺调控",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/wwtp/process-plan?tab=bio-diag&id=%d", r.ID),
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "生化机理诊断",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// T49-05: 待审批预算执行/追加调剂单（menus["finance"]，→ 定位主表 BudgetID）
	if menus["finance"] && h.DB.Migrator().HasTable("t49_budget_txns") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T49BudgetTxn{}), sc, singlePlant); ok {
			var rows []T49BudgetTxn
			q.Where("txn_status = ?", "submitted").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			tpNames := map[string]string{
				"expense":    "实付支出",
				"commit":     "合同承诺",
				"adjust_add": "预算追加",
				"adjust_cut": "预算核减",
			}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.TxnType == "adjust_add"
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s 预算科目 %s 申请追加 %.2f 万元（%s），须异人审批核准", pname, r.BudgetCode, r.AmountWan, r.TxnCode)
				}
				targetID := r.BudgetID
				if targetID == 0 {
					targetID = r.ID
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t49_budget_txn",
						ID:     r.ID,
						Title:  fmt.Sprintf("预算明细审批 · %s（%s）", t44HubOr(r.TxnCode, ""), t44HubMapLookup(tpNames, r.TxnType, "预算调整")),
						Sub:    fmt.Sprintf("%s · %s · %.2f 万元", pname, t44HubOr(r.BudgetCode, "--"), r.AmountWan),
						Status: "待审批",
						Action: "预算审核",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/finance/budget-cost?tab=budgets&id=%d", targetID),
					},
					Domain:        t44HubDomainAssetFinance,
					Module:        "全面预算调剂",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// T49-05: 应急演练未闭环暴露问题（menus["safety"]，→ 定位主表 DrillID，high 标红线）
	if menus["safety"] && h.DB.Migrator().HasTable("t49_drill_issues") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T49DrillIssue{}), sc, singlePlant); ok {
			var rows []T49DrillIssue
			q.Where("issue_status <> ?", "verified").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"open": "待整改", "rectified": "已整改待复核"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.Severity == "high"
				lvl := 2
				if isRed {
					lvl = 1
				}
				reason := ""
				if isRed {
					reason = fmt.Sprintf("%s 应急演练 %s 存在高风险暴露问题 %s 尚未复核闭环", pname, r.DrillCode, r.IssueCode)
				}
				targetID := r.DrillID
				if targetID == 0 {
					targetID = r.ID
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t49_drill_issue",
						ID:      r.ID,
						Title:   fmt.Sprintf("演练问题整改 · %s（%s）", t44HubOr(r.IssueCode, ""), t44HubOr(r.DrillCode, "演练")),
						Sub:     fmt.Sprintf("%s · %s · 责任人 %s", pname, t44HubOr(r.IssueDesc, "--"), t44HubOr(r.OwnerName, "--")),
						Status:  t44HubMapLookup(stNames, r.IssueStatus, "待整改"),
						Action:  "复核销号",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/safety/two-tickets?tab=drills&id=%d", targetID),
						Overdue: r.DueDate != "" && r.DueDate < now.Format("2006-01-02"),
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "演练问题闭环",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	// ------------------------------------------------------------ T50 旗舰级复杂业务待办与高危红线
	// T50-01: 极速报装超期/临期预警（menus["supply"]，→ /biz/supply/install-sec?tab=installs&id=<id>）
	if menus["supply"] && h.DB.Migrator().HasTable("t50_install_projects") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50InstallProject{}), sc, singlePlant); ok {
			var rows []T50InstallProject
			q.Where("stage NOT IN ? AND sla_status IN ?", []string{"connected", "rejected"}, []string{"warn", "overdue"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isOver := r.SlaStatus == "overdue"
				lvl := 2
				stText := "临期预警"
				reason := ""
				if isOver {
					lvl = 1
					stText = "SLA超期"
					reason = fmt.Sprintf("%s 报装工程 %s（%s）已耗时 %.1f 工作日，超过 %d 工作日承诺时限", pname, r.ProjCode, r.ProjectName, r.ElapsedDays, r.SlaWorkdays)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_install_project",
						ID:      r.ID,
						Title:   fmt.Sprintf("极速报装 · %s（%s）", t44HubOr(r.ProjCode, ""), t44HubOr(r.ProjectName, "接水工程")),
						Sub:     fmt.Sprintf("%s · %s · 耗时 %.1f/%d 工作日", pname, t44HubOr(r.ApplicantOrg, "报装单位"), r.ElapsedDays, r.SlaWorkdays),
						Status:  stText,
						Action:  "督办推进",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/supply/install-sec?tab=installs&id=%d", r.ID),
						Overdue: isOver,
					},
					Domain:        t44HubDomainSupplyDrain,
					Module:        "供水极速报装",
					PlantID:       r.PlantID,
					IsRedline:     isOver,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-02: 工业废水超标触发截流/待审加价账单（menus["wwtp"]，→ /biz/wwtp/ind-membrane?tab=bills&id=<id>）
	if menus["wwtp"] && h.DB.Migrator().HasTable("t50_ind_surcharge_bills") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50IndSurchargeBill{}), sc, singlePlant); ok {
			var rows []T50IndSurchargeBill
			q.Where("(trigger_cutoff = ? AND cutoff_executed = ?) OR bill_status = ?", true, false, "draft").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isCut := r.TriggerCutoff && !r.CutoffExecuted
				lvl := 2
				stText := "待审账单"
				action := "审核确认"
				reason := ""
				if isCut {
					lvl = 1
					stText = "触发应急截流"
					action = "关阀截流"
					reason = fmt.Sprintf("%s 工业纳管户「%s」（%s）严重超标或特征因子命中，尚未执行应急关阀截流", pname, r.EnterpriseName, r.BillCode)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_ind_surcharge_bill",
						ID:      r.ID,
						Title:   fmt.Sprintf("工业纳管 · %s（%s）", t44HubOr(r.BillCode, ""), t44HubOr(r.EnterpriseName, "纳管企业")),
						Sub:     fmt.Sprintf("%s · %s · 应收 ¥%.2f", pname, t44HubOr(r.PeriodMonth, "当期"), r.TotalFeeYuan),
						Status:  stText,
						Action:  action,
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/wwtp/ind-membrane?tab=bills&id=%d", r.ID),
						Overdue: isCut,
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "工业纳管阶梯加价",
					PlantID:       r.PlantID,
					IsRedline:     isCut,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-02: 膜组 CIP 预警/濒临换膜（menus["wwtp"]，→ /biz/wwtp/ind-membrane?tab=membranes&id=<id>）
	if menus["wwtp"] && h.DB.Migrator().HasTable("t50_membrane_trains") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50MembraneTrain{}), sc, singlePlant); ok {
			var rows []T50MembraneTrain
			q.Where("health_status IN ?", []string{"need_cip", "replace_warn"}).
				Order("decay_rate_pct desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRep := r.HealthStatus == "replace_warn"
				lvl := 2
				stText := "待离线CIP"
				action := "安排清洗"
				reason := ""
				if isRep {
					lvl = 1
					stText = "濒临换膜预警"
					action = "换膜评估"
					reason = fmt.Sprintf("%s 膜组 %s 衰减率达 %.1f%%，剩余寿命约 %.1f 月，须启动换膜预算审批", pname, r.TrainCode, r.DecayRatePct, r.RemainingLifeMonths)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t50_membrane_train",
						ID:     r.ID,
						Title:  fmt.Sprintf("膜系统健康 · %s（%s）", t44HubOr(r.TrainCode, ""), t44HubOr(r.MembraneBrand, "膜组件")),
						Sub:    fmt.Sprintf("%s · 衰减 %.1f%% · 剩余寿命 %.1f 月", pname, r.DecayRatePct, r.RemainingLifeMonths),
						Status: stText,
						Action: action,
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/wwtp/ind-membrane?tab=membranes&id=%d", r.ID),
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "膜系统CIP预测",
					PlantID:       r.PlantID,
					IsRedline:     isRep,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-03: RCM 油液 C/D 级预警未派单（menus["equip"]，→ /biz/equip/asset-rcm?tab=rcm&id=<id>）
	if menus["equip"] && h.DB.Migrator().HasTable("t50_rcm_oil_healths") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50RcmOilHealth{}), sc, singlePlant); ok {
			var rows []T50RcmOilHealth
			q.Where("rcm_grade IN ? AND work_order_id = 0", []string{"C_plan_overhaul", "D_immediate_stop"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isD := r.RcmGrade == "D_immediate_stop"
				lvl := 2
				stText := "C级计划大修"
				action := "派发大修单"
				reason := ""
				if isD {
					lvl = 1
					stText = "D级紧急停机"
					action = "紧急停机派单"
					reason = fmt.Sprintf("%s 设备 %s（%s）RCM 评估为 D 级立即停机，铁谱 %.0f ppm / 水分 %.0f ppm / 轴承 %.1f℃", pname, r.AssetName, r.AssetCode, r.IronWearPpm, r.OilWaterPpm, r.BearingTempC)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_rcm_oil_health",
						ID:      r.ID,
						Title:   fmt.Sprintf("RCM油液预警 · %s（%s）", t44HubOr(r.AssetName, "核心设备"), t44HubOr(r.RecordCode, "")),
						Sub:     fmt.Sprintf("%s · 铁谱 %.0f ppm · 水分 %.0f ppm · 轴承 %.1f℃", pname, r.IronWearPpm, r.OilWaterPpm, r.BearingTempC),
						Status:  stText,
						Action:  action,
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/equip/asset-rcm?tab=rcm&id=%d", r.ID),
						Overdue: isD,
					},
					Domain:        t44HubDomainAssetFinance,
					Module:        "RCM油液健康预测",
					PlantID:       r.PlantID,
					IsRedline:     isD,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-03: 药剂 VMI 低于再订货点/紧急缺料（menus["material"]，→ /biz/material/scm-bidding?tab=vmi&id=<id>）
	if menus["material"] && h.DB.Migrator().HasTable("t50_chem_vmi_stocks") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50ChemVmiStock{}), sc, singlePlant); ok {
			var rows []T50ChemVmiStock
			q.Where("stock_alert IN ?", []string{"rop_reorder", "critical_low"}).
				Order("days_of_supply asc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isCrit := r.StockAlert == "critical_low"
				lvl := 2
				stText := "低于ROP补货"
				reason := ""
				if isCrit {
					lvl = 1
					stText = "紧急缺料红线"
					reason = fmt.Sprintf("%s 药剂「%s」仅剩 %.1f t（可用 %.1f 天），触发保供停产红线", pname, r.ChemName, r.CurrentStockT, r.DaysOfSupply)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_chem_vmi_stock",
						ID:      r.ID,
						Title:   fmt.Sprintf("药剂VMI预警 · %s（%s）", t44HubOr(r.ChemName, "药剂"), t44HubOr(r.StockCode, "")),
						Sub:     fmt.Sprintf("%s · 结存 %.1f t / ROP %.1f t · 建议补货 %.1f t", pname, r.CurrentStockT, r.RopPointT, r.SuggestedOrderT),
						Status:  stText,
						Action:  "触发VMI补货",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/material/scm-bidding?tab=vmi&id=%d", r.ID),
						Overdue: isCrit,
					},
					Domain:        t44HubDomainAssetFinance,
					Module:        "药剂VMI智补",
					PlantID:       r.PlantID,
					IsRedline:     isCrit,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-03: 供应链招采待定标（menus["material"]，→ /biz/material/scm-bidding?tab=biddings&id=<id>）
	if menus["material"] && h.DB.Migrator().HasTable("t50_scm_biddings") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50ScmBidding{}), sc, singlePlant); ok {
			var rows []T50ScmBidding
			q.Where("bid_status IN ?", []string{"evaluating", "recommended"}).
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"evaluating": "评审中", "recommended": "推荐待定标"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t50_scm_bidding",
						ID:     r.ID,
						Title:  fmt.Sprintf("招采待定标 · %s（%s）", t44HubOr(r.BidTitle, "采购招标"), t44HubOr(r.BidCode, "")),
						Sub:    fmt.Sprintf("%s · 限价 %.2f 万 · 推荐报价 %.2f 万", pname, r.BudgetCapWan, r.WinQuoteWan),
						Status: t44HubMapLookup(stNames, r.BidStatus, "待定标"),
						Action: "评标定标",
						Level:  2,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/material/scm-bidding?tab=biddings&id=%d", r.ID),
					},
					Domain:  t44HubDomainAssetFinance,
					Module:  "招采评分矩阵",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// T50-04: 合同里程碑待审核付款（menus["project"]，→ /biz/project/contract-legal?tab=milestones&id=<id>）
	if menus["project"] && h.DB.Migrator().HasTable("t50_contract_milestones") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50ContractMilestone{}), sc, singlePlant); ok {
			var rows []T50ContractMilestone
			q.Where("node_status = ?", "submitted").
				Order("due_date asc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t50_contract_milestone",
						ID:     r.ID,
						Title:  fmt.Sprintf("合同付款审核 · %s（%s）", t44HubOr(r.ContractNo, ""), t44HubOr(r.NodeName, "里程碑节点")),
						Sub:    fmt.Sprintf("%s · 计划 %.2f 万 · 应付日 %s", pname, r.PlanAmtWan, t44HubOr(r.DueDate, "--")),
						Status: "待审核付款",
						Action: "防超付核准",
						Level:  2,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/project/contract-legal?tab=milestones&id=%d", r.ID),
					},
					Domain:  t44HubDomainAssetFinance,
					Module:  "合同法务与防超付",
					PlantID: r.PlantID,
				})
			}
		}
	}

	// T50-05: 大坝/堤防监测险情未闭环（menus["hydro"]，→ /biz/hydro/dam-monitor?tab=incidents&id=<id>）
	if menus["hydro"] && h.DB.Migrator().HasTable("t50_dam_incidents") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50DamIncident{}), sc, singlePlant); ok {
			var rows []T50DamIncident
			q.Where("incident_status <> ?", "closed").
				Order("updated_at desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			stNames := map[string]string{"reported": "已上报", "limiting": "限运处置中", "rescued": "已抢险待复核"}
			tpNames := map[string]string{"uplift_high": "扬压力超限", "seepage_muddy": "渗流浑浊", "crest_settle": "坝顶沉降", "flood_limit_exceed": "超汛限运行"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isCrit := r.Severity == "major" || r.Severity == "critical"
				lvl := 2
				reason := ""
				if isCrit {
					lvl = 1
					reason = fmt.Sprintf("%s %s 发生重大/特大工程险情（%s · 测点 %s），须限运抢险闭环", pname, r.DamName, t44HubMapLookup(tpNames, r.IncidentType, "监测险情"), r.PointCode)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_dam_incident",
						ID:      r.ID,
						Title:   fmt.Sprintf("大坝险情 · %s（%s）", t44HubOr(r.DamName, "骨干堤坝"), t44HubMapLookup(tpNames, r.IncidentType, "监测异常")),
						Sub:     fmt.Sprintf("%s · %s · 测点 %s", pname, t44HubOr(r.IncidentCode, ""), t44HubOr(r.PointCode, "--")),
						Status:  t44HubMapLookup(stNames, r.IncidentStatus, "处置中"),
						Action:  "险情联控",
						Level:   lvl,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/hydro/dam-monitor?tab=incidents&id=%d", r.ID),
						Overdue: isCrit,
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "大坝安全监测联控",
					PlantID:       r.PlantID,
					IsRedline:     isCrit,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-06: 三部委上报红牌阻塞项（menus["report"]，→ /biz/report/gov-esg?tab=packages&id=<id>）
	if menus["report"] && h.DB.Migrator().HasTable("t50_gov_report_packages") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50GovReportPackage{}), sc, singlePlant); ok {
			var rows []T50GovReportPackage
			q.Where("pkg_status IN ? AND blocker_count > 0", []string{"draft", "checked", "submitted"}).
				Order("blocker_count desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			authNames := map[string]string{"mohurd": "住建部", "mee": "生态环境部", "mwr": "水利部"}
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				authLabel := t44HubMapLookup(authNames, r.Authority, "监管部门")
				reason := fmt.Sprintf("%s %s %s 上报包存在 %d 项红牌阻塞勾稽错误（共 %d 项未通过），禁止签发上报", pname, authLabel, r.PeriodLabel, r.BlockerCount, r.FailedChecks)
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "t50_gov_report_package",
						ID:      r.ID,
						Title:   fmt.Sprintf("监管上报红牌 · %s %s（%s）", authLabel, t44HubOr(r.PeriodLabel, ""), t44HubOr(r.PkgCode, "")),
						Sub:     fmt.Sprintf("%s · 阻塞 %d 项 / 未过 %d 项", pname, r.BlockerCount, r.FailedChecks),
						Status:  "红牌阻塞",
						Action:  "核验消缺",
						Level:   1,
						Time:    t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:    fmt.Sprintf("/biz/report/gov-esg?tab=packages&id=%d", r.ID),
						Overdue: true,
					},
					Domain:        t44HubDomainWaterQuality,
					Module:        "三部委勾稽上报",
					PlantID:       r.PlantID,
					IsRedline:     true,
					RedlineReason: reason,
				})
			}
		}
	}

	// T50-06: LEC 重大/较大红橙安全风险点（menus["safety"]，→ /biz/safety/dual-prevent?tab=risks&id=<id>）
	if menus["safety"] && h.DB.Migrator().HasTable("t50_hse_risk_points") {
		if q, ok := t44HubApplyPlantScope(h.DB.Model(&T50HseRiskPoint{}), sc, singlePlant); ok {
			var rows []T50HseRiskPoint
			q.Where("risk_status = ? AND risk_color IN ?", "active", []string{"red", "orange"}).
				Order("score_d desc, id desc").Limit(t44HubLimitPerTable).Find(&rows)
			for _, r := range rows {
				pname := t44HubPlantLabel(names, r.PlantID)
				isRed := r.RiskColor == "red"
				lvl := 2
				stText := "橙色较大风险"
				reason := ""
				if isRed {
					lvl = 1
					stText = "红色重大风险"
					reason = fmt.Sprintf("%s 作业单元「%s」LEC 分值 D=%.1f 判定为红色重大风险（%s），须落实四维管控", pname, r.AreaOrUnit, r.ScoreD, r.RiskCode)
				}
				addItem(t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:   "t50_hse_risk_point",
						ID:     r.ID,
						Title:  fmt.Sprintf("LEC风险管控 · %s（%s）", t44HubOr(r.AreaOrUnit, "风险单元"), t44HubOr(r.RiskCode, "")),
						Sub:    fmt.Sprintf("%s · D=%.1f · %s", pname, r.ScoreD, t44HubOr(r.ControlLevel, "管控层级")),
						Status: stText,
						Action: "风险告知与治理",
						Level:  lvl,
						Time:   t44HubPickTime(r.UpdatedAt, r.CreatedAt),
						Link:   fmt.Sprintf("/biz/safety/dual-prevent?tab=risks&id=%d", r.ID),
					},
					Domain:        t44HubDomainSafetyRedline,
					Module:        "LEC双重预防",
					PlantID:       r.PlantID,
					IsRedline:     isRed,
					RedlineReason: reason,
				})
			}
		}
	}

	return items, domainCounts
}

// ---------------------------------------------------------------- 既有基础待办采集（兼容未建表场景）

func (h *H) t44HubCollectBaseTodos(b *bizCtx, sc *mw.Scope, names map[uint]string, now time.Time) []t44HubItem {
	items := make([]t44HubItem, 0, 32)
	if h == nil || h.DB == nil || b == nil || sc == nil || len(sc.PlantIDs) == 0 {
		return items
	}

	// 1. 未关闭预警 alarms
	if b.menus["work"] && (b.admin() || b.can("order.handle") || b.can("order.supervise")) && h.DB.Migrator().HasTable(&model.Alarm{}) {
		q := h.DB.Where("plant_id IN ? AND status <> ?", sc.PlantIDs, "closed")
		if !b.admin() && !b.can("order.handle") {
			q = q.Where("level <= ?", 2)
		}
		var als []model.Alarm
		q.Order("level, created_at desc").Limit(40).Find(&als)
		for _, a := range als {
			pname := t44HubPlantLabel(names, a.PlantID)
			stText := "未确认"
			if a.Status == "ack" {
				stText = "已确认处理中"
			}
			items = append(items, t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:   "alarm",
					ID:     a.ID,
					Title:  a.Title,
					Sub:    fmt.Sprintf("%s · %s", pname, t44HubOr(a.Category, "运行预警")),
					Status: stText,
					Action: "研判处置",
					Level:  a.Level,
					Time:   a.CreatedAt,
					Link:   fmt.Sprintf("/biz/work/alarms?status=all&id=%d", a.ID),
				},
				Domain:     t44HubDomainSafetyRedline,
				DomainName: t44HubDomainNames[t44HubDomainSafetyRedline],
				Module:     "预警处置中心",
				PlantID:    a.PlantID,
				PlantName:  pname,
				Urgent:     a.Level <= 1,
			})
		}
	}

	// 2. 待办工单 work_orders
	if b.menus["order"] && h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var sts []string
		if b.admin() || b.can("order.handle") {
			sts = append(sts, "draft", "pending", "processing")
		}
		if b.admin() || b.can("order.review") {
			sts = append(sts, "review")
		}
		if len(sts) == 0 && b.can("order.supervise") {
			sts = append(sts, "draft", "pending", "processing", "review")
		}
		if len(sts) > 0 {
			q := h.DB.Where("plant_id IN ? AND status IN ?", sc.PlantIDs, sts)
			if b.self() {
				q = q.Where("(creator = ? OR assignee = ? OR assignee = '')", b.User.Name, b.User.Name)
			}
			var wos []model.WorkOrder
			q.Order("created_at desc").Limit(40).Find(&wos)
			act := map[string]string{"draft": "确认派发", "pending": "接单", "processing": "处理提交", "review": "审核结案"}
			for _, w := range wos {
				pname := t44HubPlantLabel(names, w.PlantID)
				overdue := w.DueAt != nil && w.DueAt.Before(now)
				items = append(items, t44HubItem{
					bizWorkItem: bizWorkItem{
						Kind:    "workorder",
						ID:      w.ID,
						Title:   w.Title,
						Sub:     fmt.Sprintf("%s · %s", pname, w.Code),
						Status:  t44HubOr(bizWoStatusName[w.Status], w.Status),
						Action:  t44HubOr(act[w.Status], "办理工单"),
						Level:   w.Priority,
						Time:    w.CreatedAt,
						Link:    fmt.Sprintf("/biz/order/workorders?id=%d", w.ID),
						Overdue: overdue,
					},
					Domain:     t44HubDomainSupplyDrain,
					DomainName: t44HubDomainNames[t44HubDomainSupplyDrain],
					Module:     "工单流转中心",
					PlantID:    w.PlantID,
					PlantName:  pname,
					Urgent:     overdue || w.Priority == 1,
				})
			}
		}
	}

	// 3. 待审采购申请 biz_purchase_reqs
	if b.menus["material"] && (b.admin() || b.can("material.purchase.approve")) && h.DB.Migrator().HasTable(&BizPurchaseReq{}) {
		stages := []string{"pending_region"}
		if b.admin() || b.Root.Type == "group" {
			stages = append(stages, "pending_group")
		}
		var prs []BizPurchaseReq
		h.DB.Where("plant_id IN ? AND status IN ?", sc.PlantIDs, stages).Order("created_at desc").Limit(30).Find(&prs)
		for _, p := range prs {
			pname := t44HubPlantLabel(names, p.PlantID)
			items = append(items, t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:   "purchase",
					ID:     p.ID,
					Title:  p.Title,
					Sub:    fmt.Sprintf("%s · %s · ¥%.0f", pname, p.Applicant, p.Amount),
					Status: t44HubOr(bizPurchaseStatusName[p.Status], "待审批"),
					Action: "采购审批",
					Level:  2,
					Time:   p.CreatedAt,
					Link:   fmt.Sprintf("/biz/material/purchase?id=%d", p.ID),
				},
				Domain:     t44HubDomainAssetFinance,
				DomainName: t44HubDomainNames[t44HubDomainAssetFinance],
				Module:     "物资采购审批",
				PlantID:    p.PlantID,
				PlantName:  pname,
			})
		}
	}

	// 4. 待审运行日报 biz_daily_reports
	if b.menus["report"] && (b.admin() || b.can("report.daily.approve")) && h.DB.Migrator().HasTable(&BizDailyReport{}) {
		var ds []BizDailyReport
		h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "submitted").Order("day desc").Limit(30).Find(&ds)
		for _, d := range ds {
			pname := t44HubPlantLabel(names, d.PlantID)
			items = append(items, t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:   "daily",
					ID:     d.ID,
					Title:  fmt.Sprintf("%s %s 运行日报", pname, d.Day),
					Sub:    "填报人 " + t44HubOr(d.Submitter, "--"),
					Status: "待审核",
					Action: "日报审核",
					Level:  2,
					Time:   d.UpdatedAt,
					Link:   fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, d.Day),
				},
				Domain:     t44HubDomainWaterQuality,
				DomainName: t44HubDomainNames[t44HubDomainWaterQuality],
				Module:     "运行日报审核",
				PlantID:    d.PlantID,
				PlantName:  pname,
			})
		}
	}

	// 5. 待完成周期任务 biz_tasks（只读查询，按传入 sc.PlantIDs 严格过滤）
	if b.menus["order"] && (b.admin() || b.can("task.done")) && h.DB.Migrator().HasTable(&BizTask{}) {
		q := h.DB.Model(&BizTask{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "todo")
		if b.self() {
			q = q.Where("(assignee = ? OR assignee = '')", b.User.Name)
		}
		var ts []BizTask
		q.Order("due_at").Limit(40).Find(&ts)
		for _, t := range ts {
			pname := t44HubPlantLabel(names, t.PlantID)
			overdue := t.DueAt.Before(now)
			items = append(items, t44HubItem{
				bizWorkItem: bizWorkItem{
					Kind:    "task",
					ID:      t.ID,
					Title:   t.Title,
					Sub:     fmt.Sprintf("%s · %s", pname, t.Kind),
					Status:  "待完成",
					Action:  "完成任务",
					Level:   2,
					Time:    t.DueAt,
					Link:    fmt.Sprintf("/biz/order/tasks?id=%d", t.ID),
					Overdue: overdue,
				},
				Domain:     t44HubDomainSupplyDrain,
				DomainName: t44HubDomainNames[t44HubDomainSupplyDrain],
				Module:     "周期任务中心",
				PlantID:    t.PlantID,
				PlantName:  pname,
				Urgent:     overdue,
			})
		}
	}

	return items
}

// ---------------------------------------------------------------- 请求范围解析

func (h *H) t44HubResolveScope(c *gin.Context) (*bizCtx, *mw.Scope, map[uint]string, bool, bool) {
	b := bizGet(c)
	scCopy := *b.sc
	singlePlant := false

	if p := strings.TrimSpace(c.Query("plantId")); p != "" {
		pid, err := strconv.Atoi(p)
		if err != nil || pid <= 0 || !bizHasPlant(b.sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return nil, nil, nil, false, false
		}
		scCopy.PlantIDs = []uint{uint(pid)}
		if orgPath := h.bizPlantOrgPath(uint(pid)); orgPath != "" {
			scCopy.RootPath = orgPath
			scCopy.Org.Path = orgPath
		}
		singlePlant = true
	}

	names := map[uint]string{}
	if len(scCopy.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.Plant{}) {
		names = h.plantNames(scCopy.PlantIDs)
	}
	return b, &scCopy, names, singlePlant, true
}

// ---------------------------------------------------------------- HTTP 接口处理器

// t44HubSummary GET /api/biz/t44-hub/summary
// 聚合既有基础待办 + 10 类 T41-T43 专业待办 + 5 大业务域统计 + 厂站待办热力排行 + 统一排序待办列表。
func (h *H) t44HubSummary(c *gin.Context) {
	b, sc, names, singlePlant, ok := h.t44HubResolveScope(c)
	if !ok {
		return
	}
	now := time.Now()
	domainFilter := strings.TrimSpace(c.Query("domain"))
	urgentOnly := c.Query("urgentOnly") == "1" || strings.EqualFold(c.Query("urgentOnly"), "true")
	kw := strings.ToLower(strings.TrimSpace(c.Query("kw")))

	// 1. 采集专业待办与基础待办
	t44Items, _ := h.t44HubCollectRich(sc, b.menus, names, now, singlePlant)
	baseItems := h.t44HubCollectBaseTodos(b, sc, names, now)

	allItems := make([]t44HubItem, 0, len(t44Items)+len(baseItems))
	allItems = append(allItems, t44Items...)
	allItems = append(allItems, baseItems...)

	// 2. 基于当前可见全集统计 5 大业务域分布、红线列表、厂站热力排行（与 bizWorkHome 同源）
	domainCounts := t44HubAggregateDomainCounts(t44Items, baseItems)
	domainRedlines := t44HubEmptyDomainCounts()
	plantRankMap := map[uint]*t44HubPlantRank{}
	redlineItems := make([]t44HubRedlineItem, 0, 16)
	involvedPlants := map[uint]bool{}

	for _, it := range allItems {
		if _, exists := domainRedlines[it.Domain]; exists && it.IsRedline {
			domainRedlines[it.Domain]++
		}
		if it.PlantID > 0 {
			involvedPlants[it.PlantID] = true
			pr, exists := plantRankMap[it.PlantID]
			if !exists {
				pr = &t44HubPlantRank{PlantID: it.PlantID, PlantName: it.PlantName}
				plantRankMap[it.PlantID] = pr
			}
			pr.Total++
			if it.IsRedline {
				pr.Redlines++
			}
			if it.Urgent {
				pr.Urgent++
			}
		}
		if it.IsRedline {
			sev := "high"
			if it.Overdue || it.Kind == "eam_special_lock" || it.Kind == "data_quality_lock" || it.Kind == "hydro_mountain" {
				sev = "critical"
			}
			redlineItems = append(redlineItems, t44HubRedlineItem{
				Kind:       it.Kind,
				ID:         it.ID,
				Domain:     it.Domain,
				DomainName: it.DomainName,
				Module:     it.Module,
				PlantID:    it.PlantID,
				PlantName:  it.PlantName,
				Title:      it.Title,
				Reason:     t44HubOr(it.RedlineReason, it.Sub),
				Status:     it.Status,
				Severity:   sev,
				Link:       it.Link,
				Time:       it.Time,
			})
		}
	}

	// 3. 排序厂站热力排行与域列表
	domains := make([]t44HubDomainStat, 0, len(t44HubDomainOrder))
	for _, k := range t44HubDomainOrder {
		domains = append(domains, t44HubDomainStat{
			Key:          k,
			Name:         t44HubDomainNames[k],
			Count:        domainCounts[k],
			RedlineCount: domainRedlines[k],
		})
	}
	plantRanking := make([]t44HubPlantRank, 0, len(plantRankMap))
	for _, v := range plantRankMap {
		plantRanking = append(plantRanking, *v)
	}
	sort.Slice(plantRanking, func(i, j int) bool {
		if plantRanking[i].Total != plantRanking[j].Total {
			return plantRanking[i].Total > plantRanking[j].Total
		}
		if plantRanking[i].Redlines != plantRanking[j].Redlines {
			return plantRanking[i].Redlines > plantRanking[j].Redlines
		}
		return plantRanking[i].PlantID < plantRanking[j].PlantID
	})

	// 4. 应用筛选条件（domain / urgentOnly / kw）
	filtered := make([]t44HubItem, 0, len(allItems))
	var urgentCnt, overdueCnt, redlineCnt int64
	for _, it := range allItems {
		if domainFilter != "" && it.Domain != domainFilter {
			continue
		}
		if urgentOnly && !it.Urgent {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(it.Title + " " + it.Sub + " " + it.Status + " " + it.Module + " " + it.PlantName + " " + it.DomainName)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		if it.Urgent {
			urgentCnt++
		}
		if it.Overdue {
			overdueCnt++
		}
		if it.IsRedline {
			redlineCnt++
		}
		filtered = append(filtered, it)
	}
	t44HubSortItems(filtered)

	sort.SliceStable(redlineItems, func(i, j int) bool {
		if redlineItems[i].Severity != redlineItems[j].Severity {
			return redlineItems[i].Severity == "critical"
		}
		return redlineItems[i].Time.After(redlineItems[j].Time)
	})

	resp.OK(c, gin.H{
		"items":        filtered,
		"todo":         filtered,
		"domainCounts": domainCounts,
		"domains":      domains,
		"plantRanking": plantRanking,
		"redlines":     redlineItems,
		"counts": gin.H{
			"total":            len(filtered),
			"allTotal":         len(allItems),
			"redlines":         len(redlineItems),
			"filteredRedlines": redlineCnt,
			"plants":           len(involvedPlants),
			"dataAi":           domainCounts[t44HubDomainDataAI],
			"urgent":           urgentCnt,
			"overdue":          overdueCnt,
		},
	})
}

// t44HubRedlines GET /api/biz/t44-hub/redlines
// 专汇总 6 类红线硬阻塞事项：特检超期锁票、月报质量反向锁、爆管待复水、污泥超差、HSE 未关票/待签发、山洪未叫应。
func (h *H) t44HubRedlines(c *gin.Context) {
	b, sc, names, singlePlant, ok := h.t44HubResolveScope(c)
	if !ok {
		return
	}
	now := time.Now()
	kw := strings.ToLower(strings.TrimSpace(c.Query("kw")))

	rich, _ := h.t44HubCollectRich(sc, b.menus, names, now, singlePlant)
	list := make([]t44HubRedlineItem, 0, 16)
	byKind := map[string]int64{}

	for _, it := range rich {
		if !it.IsRedline {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(it.Title + " " + it.RedlineReason + " " + it.Sub + " " + it.PlantName + " " + it.Module)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		sev := "high"
		if it.Overdue || it.Kind == "eam_special_lock" || it.Kind == "data_quality_lock" || it.Kind == "hydro_mountain" {
			sev = "critical"
		}
		list = append(list, t44HubRedlineItem{
			Kind:       it.Kind,
			ID:         it.ID,
			Domain:     it.Domain,
			DomainName: it.DomainName,
			Module:     it.Module,
			PlantID:    it.PlantID,
			PlantName:  it.PlantName,
			Title:      it.Title,
			Reason:     t44HubOr(it.RedlineReason, it.Sub),
			Status:     it.Status,
			Severity:   sev,
			Link:       it.Link,
			Time:       it.Time,
		})
		byKind[it.Kind]++
	}

	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Severity != list[j].Severity {
			return list[i].Severity == "critical"
		}
		return list[i].Time.After(list[j].Time)
	})

	resp.OK(c, gin.H{
		"list":   list,
		"total":  len(list),
		"byKind": byKind,
	})
}
