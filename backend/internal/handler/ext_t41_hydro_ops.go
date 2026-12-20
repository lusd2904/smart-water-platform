package handler

// ============================================================================
// T41-06-r2 水利局四预与水库矩阵专属后台系统（/api/biz/t41-hydro/*）
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t41-hydro/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全部接口严格遵循前端 kit.jsx 契约，仅使用 GET / POST / PUT，严禁 PATCH / DELETE；
//   - 数据权限校验遵循 bizGet(c) 与管理员/水利/集团/区域权限检查；
//   - 导出 PolishT41HydroOpsDemoData(db *gorm.DB) error 供幂等初始化与测试校准。
// ============================================================================

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.registerT41HydroOps(a)
	})
}

// ---------------------------------------------------------------- 数据模型（兼容 MySQL 8.0 与 SQLite）

// T41HydroReservoir 一库一档现代化水库运行管理矩阵档案
type T41HydroReservoir struct {
	model.Base
	OrgPath             string  `gorm:"size:255;index" json:"orgPath"`
	ResCode             string  `gorm:"size:32;uniqueIndex" json:"resCode"`
	ResName             string  `gorm:"size:128;index" json:"resName"`
	DamType             string  `gorm:"size:32" json:"damType"`            // 均质土坝|心墙坝|面板堆石坝|重力坝|拱坝
	ScaleLevel          string  `gorm:"size:16;index" json:"scaleLevel"`   // 大(1)|大(2)|中型|小(1)|小(2)
	SafetyClass         string  `gorm:"size:16;index" json:"safetyClass"`  // 一类坝|二类坝|三类坝
	RestrictedOperation bool    `json:"restrictedOperation"`               // 是否限制运用
	RestrictNote        string  `gorm:"size:255" json:"restrictNote"`      // 限制运用原因及管控要求
	DowngradeVerified   bool    `json:"downgradeVerified"`                 // 是否已完成除险加固降等验收
	FloodLimitM         float64 `json:"floodLimitM"`                       // 汛限水位 (m)
	AdminOwner          string  `gorm:"size:64" json:"adminOwner"`         // 行政责任人
	TechOwner           string  `gorm:"size:64" json:"techOwner"`          // 技术责任人
	PatrolOwner         string  `gorm:"size:64" json:"patrolOwner"`        // 巡查责任人
	Matrix4FullScore    float64 `json:"matrix4FullScore"`                  // 四全评分（全覆盖/全要素/全天候/全周期）
	Matrix4SysScore     float64 `json:"matrix4SysScore"`                   // 四制评分（体制/机制/法制/责任制）
	Matrix4PredScore    float64 `json:"matrix4PredScore"`                  // 四预评分（预报/预警/预演/预案）
	Matrix4CtrlScore    float64 `json:"matrix4CtrlScore"`                  // 四管评分（除险/体检/维护/安全）
	Defense3Score       float64 `json:"defense3Score"`                     // 三道防线达标分
}

func (T41HydroReservoir) TableName() string { return "t41_hydro_reservoirs" }

// T41HydroDispatchOrder 防洪调度令与“三个一”偏差台账
type T41HydroDispatchOrder struct {
	model.Base
	OrgPath            string     `gorm:"size:255;index" json:"orgPath"`
	OrderCode          string     `gorm:"size:32;uniqueIndex" json:"orderCode"`
	ReservoirID        uint       `gorm:"index" json:"reservoirId"`
	ReservoirName      string     `gorm:"size:128" json:"reservoirName"`
	DispatchType       string     `gorm:"size:24;index" json:"dispatchType"` // pre_release|flood_control|eco_flow
	TargetFlowM3s      float64    `json:"targetFlowM3s"`
	TargetStorageWanM3 float64    `json:"targetStorageWanM3"`
	TargetLevelM       float64    `json:"targetLevelM"`
	ActualFlowM3s      *float64   `json:"actualFlowM3s"`
	ActualStorageWanM3 *float64   `json:"actualStorageWanM3"`
	ActualLevelM       *float64   `json:"actualLevelM"`
	DevFlowM3s         *float64   `json:"devFlowM3s"`   // 流量偏差 (m³/s)
	DevStorageM3       *float64   `json:"devStorageM3"` // 方级库容偏差 (m³) = (ActualStorageWanM3 - TargetStorageWanM3) * 10000
	DevLevelCm         *float64   `json:"devLevelCm"`   // 厘米水位偏差 (cm) = (ActualLevelM - TargetLevelM) * 100
	Issuer             string     `gorm:"size:64" json:"issuer"`
	IssuedAt           *time.Time `json:"issuedAt"`
	AckedBy            string     `gorm:"size:64" json:"ackedBy"`
	AckedAt            *time.Time `json:"ackedAt"`
	ExecutedAt         *time.Time `json:"executedAt"`
	CompletedAt        *time.Time `json:"completedAt"`
	Status             string     `gorm:"size:24;index" json:"status"` // draft|issued|acked|executing|completed
	Remark             string     `gorm:"size:500" json:"remark"`
}

func (T41HydroDispatchOrder) TableName() string { return "t41_hydro_dispatch_orders" }

// T41HydroMountainAlert 山洪灾害防御“叫应”闭环台账
type T41HydroMountainAlert struct {
	model.Base
	OrgPath             string     `gorm:"size:255;index" json:"orgPath"`
	AlertCode           string     `gorm:"size:32;uniqueIndex" json:"alertCode"`
	TownName            string     `gorm:"size:64;index" json:"townName"`
	VillageName         string     `gorm:"size:64;index" json:"villageName"`
	RainfallMm          float64    `json:"rainfallMm"`
	WhoOrganize         string     `gorm:"size:128" json:"whoOrganize"`    // 谁组织
	WhoEvacuate         string     `gorm:"size:255" json:"whoEvacuate"`    // 转移谁
	WhenEvacuate        string     `gorm:"size:128" json:"whenEvacuate"`   // 何时转
	WhereToGo           string     `gorm:"size:255" json:"whereToGo"`      // 转何处
	NoReturnRule        string     `gorm:"size:255" json:"noReturnRule"`   // 不擅返承诺
	ResponseDeadlineMin int        `json:"responseDeadlineMin"`            // 应答时限（分钟）
	IssuedAt            *time.Time `json:"issuedAt"`
	AckedBy             string     `gorm:"size:64" json:"ackedBy"`
	AckedAt             *time.Time `json:"ackedAt"`
	IsTimeout           bool       `json:"isTimeout"`
	Status              string     `gorm:"size:24;index" json:"status"` // issued|acked|evacuated|closed
}

func (T41HydroMountainAlert) TableName() string { return "t41_hydro_mountain_alerts" }

// T41HydroSiluan 河湖“四乱”清理销号台账
type T41HydroSiluan struct {
	model.Base
	OrgPath       string     `gorm:"size:255;index" json:"orgPath"`
	ProblemCode   string     `gorm:"size:32;uniqueIndex" json:"problemCode"`
	RiverLakeName string     `gorm:"size:128;index" json:"riverLakeName"`
	Category      string     `gorm:"size:16;index" json:"category"` // 乱占|乱采|乱堆|乱建
	LocationDesc  string     `gorm:"size:255" json:"locationDesc"`
	AreaM2        float64    `json:"areaM2"`
	RectifyUnit   string     `gorm:"size:128" json:"rectifyUnit"`
	DeadlineAt    *time.Time `json:"deadlineAt"`
	BeforeNote    string     `gorm:"size:500" json:"beforeNote"`
	AfterNote     string     `gorm:"size:500" json:"afterNote"`
	Status        string     `gorm:"size:24;index" json:"status"` // registered|rectifying|verified|closed
}

func (T41HydroSiluan) TableName() string { return "t41_hydro_siluans" }

// T41HydroIrrigation 灌区配水计划与计量调度台账
type T41HydroIrrigation struct {
	model.Base
	OrgPath        string  `gorm:"size:255;index" json:"orgPath"`
	PlanCode       string  `gorm:"size:32;uniqueIndex" json:"planCode"`
	CanalName      string  `gorm:"size:128;index" json:"canalName"`
	ReservoirID    uint    `gorm:"index" json:"reservoirId"`
	ReservoirName  string  `gorm:"size:128" json:"reservoirName"`
	QuotaWanM3     float64 `json:"quotaWanM3"`
	AllocatedWanM3 float64 `json:"allocatedWanM3"`
	MeteredWanM3   float64 `json:"meteredWanM3"`
	EfficiencyPct  float64 `json:"efficiencyPct"`
	PeriodLabel    string  `gorm:"size:64" json:"periodLabel"`
	Status         string  `gorm:"size:24;index" json:"status"` // planned|supplying|settled
}

func (T41HydroIrrigation) TableName() string { return "t41_hydro_irrigations" }

// ---------------------------------------------------------------- 常量与校验规则

var (
	t41ScaleLevels    = map[string]bool{"大(1)": true, "大(2)": true, "中型": true, "小(1)": true, "小(2)": true}
	t41SafetyClasses  = map[string]bool{"一类坝": true, "二类坝": true, "三类坝": true}
	t41DispatchTypes  = map[string]bool{"pre_release": true, "flood_control": true, "eco_flow": true}
	t41SiluanCats     = map[string]bool{"乱占": true, "乱采": true, "乱堆": true, "乱建": true}
	t41IrrigStatuses  = map[string]bool{"planned": true, "supplying": true, "settled": true}
	t41DispatchNext   = map[string]string{"draft": "issued", "issued": "acked", "acked": "executing", "executing": "completed"}
	t41MountainNext   = map[string]string{"issued": "acked", "acked": "evacuated", "evacuated": "closed"}
	t41SiluanNext     = map[string]string{"registered": "rectifying", "rectifying": "verified", "verified": "closed"}
)

func t41HydroRound(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

func t41PtrFloat(v float64) *float64 {
	x := v
	return &x
}

func t41PtrTime(t time.Time) *time.Time {
	x := t
	return &x
}

// ---------------------------------------------------------------- 路由注册与权限辅助

func (h *H) registerT41HydroOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T41HydroReservoir{},
			&T41HydroDispatchOrder{},
			&T41HydroMountainAlert{},
			&T41HydroSiluan{},
			&T41HydroIrrigation{},
		); err != nil {
			fmt.Println("t41-hydro automigrate:", err)
		}
		// 仅在启用演示造数时自动幂等补齐演示台账
		if h.DemoSeedEnabled() {
			_ = PolishT41HydroOpsDemoData(h.DB)
		}
	}
	if a == nil {
		return
	}
	g := a.Group("/biz/t41-hydro", h.bizAudit(), h.bizLoad(), bizMenuGuard("hydro"))
	needApprove := bizNeedAny("order.dispatch.edit", "safety.levee.close")
	needExec := bizNeedAny("order.dispatch.exec", "order.dispatch.edit")

	bizR(g, http.MethodGet, "/overview", "水利四预与水库矩阵总览", h.t41HydroOverview)

	bizR(g, http.MethodGet, "/reservoirs", "水库矩阵台账列表", h.t41HydroReservoirList)
	bizR(g, http.MethodPost, "/reservoirs", "新增水库矩阵档案", needApprove, h.t41HydroReservoirCreate)
	bizR(g, http.MethodPut, "/reservoirs/:id", "更新水库矩阵与安全鉴定", needApprove, h.t41HydroReservoirUpdate)

	bizR(g, http.MethodGet, "/dispatches", "防洪调度令列表", h.t41HydroDispatchList)
	bizR(g, http.MethodPost, "/dispatches", "新建防洪调度令", needApprove, h.t41HydroDispatchCreate)
	bizR(g, http.MethodPut, "/dispatches/:id/transition", "推进防洪调度令状态", needExec, h.t41HydroDispatchTransition)
	bizR(g, http.MethodPut, "/dispatches/:id/measure", "填报防洪调度实测与三个一偏差", needExec, h.t41HydroDispatchMeasure)

	bizR(g, http.MethodGet, "/mountain-alerts", "山洪叫应闭环台账", h.t41HydroMountainAlertList)
	bizR(g, http.MethodPost, "/mountain-alerts", "发布山洪叫应单", needApprove, h.t41HydroMountainAlertCreate)
	bizR(g, http.MethodPut, "/mountain-alerts/:id/transition", "推进山洪叫应闭环状态", needExec, h.t41HydroMountainAlertTransition)

	bizR(g, http.MethodGet, "/siluans", "河湖四乱销号台账", h.t41HydroSiluanList)
	bizR(g, http.MethodPost, "/siluans", "登记河湖四乱问题", needApprove, h.t41HydroSiluanCreate)
	bizR(g, http.MethodPut, "/siluans/:id/transition", "推进河湖四乱整改销号", needApprove, h.t41HydroSiluanTransition)

	bizR(g, http.MethodGet, "/irrigations", "灌区配水计量台账", h.t41HydroIrrigationList)
	bizR(g, http.MethodPost, "/irrigations", "新增灌区配水计划", needApprove, h.t41HydroIrrigationCreate)
	bizR(g, http.MethodPut, "/irrigations/:id", "更新灌区配水与计量", needApprove, h.t41HydroIrrigationUpdate)
}

func t41HydroScopePath(b *bizCtx) string {
	if b == nil || b.sc == nil {
		return "/"
	}
	if p := strings.TrimSpace(b.sc.Org.Path); p != "" {
		return p
	}
	if p := strings.TrimSpace(b.sc.RootPath); p != "" {
		return p
	}
	if p := strings.TrimSpace(b.Root.Path); p != "" {
		return p
	}
	return "/"
}

// t41HydroCheckRead 校验当前用户是否具备读取水利专区的业务端权限
func t41HydroCheckRead(c *gin.Context) (*bizCtx, bool) {
	b := bizGet(c)
	if b == nil || b.sc == nil {
		resp.Fail(c, http.StatusUnauthorized, "未获取到业务上下文")
		return nil, false
	}
	if b.admin() || b.levelOK("region") || b.menus["safety"] || b.menus["order"] || b.menus["work"] || b.menus["archive"] || b.menus["hydro"] {
		return b, true
	}
	if b.sc.Role == "group_mgr" || b.sc.Role == "plant_mgr" || b.sc.Role == "operator" {
		return b, true
	}
	resp.Fail(c, http.StatusForbidden, "无水利业务端查看权限")
	return nil, false
}

// t41HydroCheckWrite 校验写操作权限：
// - admin / 集团 / 区域具备全量水利管控写权限；
// - 厂站级允许基层执行签收/整改回填，不允许越权解除三类坝限制运用或审批销号；
// - 运行班组（operator）只读，写操作一律返回 403。
func t41HydroCheckWrite(c *gin.Context, requireRegion bool) (*bizCtx, bool) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return nil, false
	}
	if b.admin() {
		return b, true
	}
	if b.sc.Role == "operator" || b.Label == "banzu" {
		resp.Fail(c, http.StatusForbidden, "运行班组仅可查看水利调度与水库台账，无变更权限")
		return nil, false
	}
	if requireRegion {
		if b.levelOK("region") || b.Label == "jituan" || b.Label == "quyu" || b.can("safety.flood.edit") || b.can("order.dispatch.edit") || b.can("safety.levee.close") {
			return b, true
		}
		resp.Fail(c, http.StatusForbidden, "该水利管控操作需区域/集团级或水利调度授权")
		return nil, false
	}
	return b, true
}

func t41HydroScopeQuery(q *gorm.DB, b *bizCtx) *gorm.DB {
	if b.admin() {
		return q
	}
	root := t41HydroScopePath(b)
	return q.Where("org_path = '' OR org_path LIKE ? OR org_path IN ?", root+"%", bizAncestors(root))
}

func t41HydroRecordWritable(b *bizCtx, orgPath string) bool {
	if b.admin() {
		return true
	}
	if strings.TrimSpace(orgPath) == "" {
		return true
	}
	root := t41HydroScopePath(b)
	if strings.HasPrefix(orgPath, root) {
		return true
	}
	// 区域/集团管理员在同根子树或上级共管记录中，仅允许修改本级及下级；集团级演示底表（如 /1/）允许有 region+ 权限的水利专管操作
	if b.levelOK("region") && strings.HasPrefix(root, orgPath) {
		return true
	}
	return false
}

func t41HydroActorName(b *bizCtx) string {
	if b == nil {
		return "系统操作员"
	}
	if s := strings.TrimSpace(b.User.Name); s != "" {
		return s
	}
	if s := strings.TrimSpace(b.User.Username); s != "" {
		return s
	}
	return "业务专员"
}

func t41ParseID(c *gin.Context) (uint, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的记录 ID")
		return 0, false
	}
	return uint(id), true
}

// ---------------------------------------------------------------- 总览接口

func (h *H) t41HydroOverview(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	var reservoirs []T41HydroReservoir
	t41HydroScopeQuery(h.DB.Model(&T41HydroReservoir{}), b).Find(&reservoirs)

	var dispatches []T41HydroDispatchOrder
	t41HydroScopeQuery(h.DB.Model(&T41HydroDispatchOrder{}), b).Find(&dispatches)

	var alerts []T41HydroMountainAlert
	t41HydroScopeQuery(h.DB.Model(&T41HydroMountainAlert{}), b).Find(&alerts)
	h.t41RefreshAlertTimeouts(alerts)

	var siluans []T41HydroSiluan
	t41HydroScopeQuery(h.DB.Model(&T41HydroSiluan{}), b).Find(&siluans)

	var irrigations []T41HydroIrrigation
	t41HydroScopeQuery(h.DB.Model(&T41HydroIrrigation{}), b).Find(&irrigations)

	var class3Count, restrictedCount int
	var sum4Full, sum4Sys, sum4Pred, sum4Ctrl, sumDef3 float64
	for _, r := range reservoirs {
		if r.SafetyClass == "三类坝" {
			class3Count++
		}
		if r.RestrictedOperation {
			restrictedCount++
		}
		sum4Full += r.Matrix4FullScore
		sum4Sys += r.Matrix4SysScore
		sum4Pred += r.Matrix4PredScore
		sum4Ctrl += r.Matrix4CtrlScore
		sumDef3 += r.Defense3Score
	}

	var activeDispatch, completedDispatch int
	for _, d := range dispatches {
		if d.Status == "completed" {
			completedDispatch++
		} else {
			activeDispatch++
		}
	}

	var timeoutAlerts, unclosedAlerts int
	for _, a := range alerts {
		if a.Status != "closed" {
			unclosedAlerts++
			if a.IsTimeout {
				timeoutAlerts++
			}
		}
	}

	var openSiluan int
	for _, s := range siluans {
		if s.Status != "closed" {
			openSiluan++
		}
	}

	var totalQuota, totalMetered float64
	for _, ig := range irrigations {
		totalQuota += ig.QuotaWanM3
		totalMetered += ig.MeteredWanM3
	}

	nRes := float64(len(reservoirs))
	var avgMatrix4, avgDef3 *float64
	if nRes > 0 {
		avgMatrix4 = t41PtrFloat(t41HydroRound((sum4Full+sum4Sys+sum4Pred+sum4Ctrl)/(4*nRes), 1))
		avgDef3 = t41PtrFloat(t41HydroRound(sumDef3/nRes, 1))
	}

	resp.OK(c, gin.H{
		"reservoirTotal":     len(reservoirs),
		"class3DamCount":     class3Count,
		"restrictedCount":    restrictedCount,
		"avgMatrix4Score":    avgMatrix4,
		"avgDefense3Score":   avgDef3,
		"dispatchTotal":      len(dispatches),
		"dispatchActive":     activeDispatch,
		"dispatchCompleted":  completedDispatch,
		"mountainAlertTotal": len(alerts),
		"mountainUnclosed":   unclosedAlerts,
		"mountainTimeout":    timeoutAlerts,
		"siluanTotal":        len(siluans),
		"siluanOpen":         openSiluan,
		"irrigationTotal":    len(irrigations),
		"irrigationQuota":    t41HydroRound(totalQuota, 2),
		"irrigationMetered":  t41HydroRound(totalMetered, 2),
		"canManage":          b.admin() || (b.sc.Role != "operator" && b.Label != "banzu"),
		"canRegionManage":    b.admin() || b.levelOK("region") || b.Label == "jituan" || b.Label == "quyu",
		"roleLabel":          b.Label,
	})
}

// ---------------------------------------------------------------- 水库矩阵台账

func (h *H) t41HydroReservoirList(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	q := t41HydroScopeQuery(h.DB.Model(&T41HydroReservoir{}), b)
	if sc := strings.TrimSpace(c.Query("safetyClass")); sc != "" {
		q = q.Where("safety_class = ?", sc)
	}
	if sl := strings.TrimSpace(c.Query("scaleLevel")); sl != "" {
		q = q.Where("scale_level = ?", sl)
	}
	if restricted := strings.TrimSpace(c.Query("restricted")); restricted == "1" || restricted == "true" {
		q = q.Where("restricted_operation = ?", true)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("res_code LIKE ? OR res_name LIKE ? OR admin_owner LIKE ? OR tech_owner LIKE ?", like, like, like, like)
	}
	var list []T41HydroReservoir
	if err := q.Order("id ASC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

type t41ReservoirReq struct {
	ResCode             string   `json:"resCode"`
	ResName             string   `json:"resName"`
	DamType             string   `json:"damType"`
	ScaleLevel          string   `json:"scaleLevel"`
	SafetyClass         string   `json:"safetyClass"`
	RestrictedOperation *bool    `json:"restrictedOperation"`
	RestrictNote        string   `json:"restrictNote"`
	DowngradeVerified   *bool    `json:"downgradeVerified"`
	FloodLimitM         *float64 `json:"floodLimitM"`
	AdminOwner          string   `json:"adminOwner"`
	TechOwner           string   `json:"techOwner"`
	PatrolOwner         string   `json:"patrolOwner"`
	Matrix4FullScore    *float64 `json:"matrix4FullScore"`
	Matrix4SysScore     *float64 `json:"matrix4SysScore"`
	Matrix4PredScore    *float64 `json:"matrix4PredScore"`
	Matrix4CtrlScore    *float64 `json:"matrix4CtrlScore"`
	Defense3Score       *float64 `json:"defense3Score"`
}

func t41ValidateScores(req t41ReservoirReq) error {
	for name, ptr := range map[string]*float64{
		"四全评分":   req.Matrix4FullScore,
		"四制评分":   req.Matrix4SysScore,
		"四预评分":   req.Matrix4PredScore,
		"四管评分":   req.Matrix4CtrlScore,
		"三道防线得分": req.Defense3Score,
	} {
		if ptr != nil && (*ptr < 0 || *ptr > 100) {
			return fmt.Errorf("%s必须在 0~100 之间", name)
		}
	}
	return nil
}

func (h *H) t41HydroReservoirCreate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, true)
	if !ok {
		return
	}
	var req t41ReservoirReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.ResCode = strings.TrimSpace(req.ResCode)
	req.ResName = strings.TrimSpace(req.ResName)
	req.DamType = strings.TrimSpace(req.DamType)
	req.ScaleLevel = strings.TrimSpace(req.ScaleLevel)
	req.SafetyClass = strings.TrimSpace(req.SafetyClass)
	if req.ResCode == "" || req.ResName == "" {
		resp.Fail(c, http.StatusBadRequest, "水库编码与水库名称不能为空")
		return
	}
	if req.ScaleLevel == "" {
		req.ScaleLevel = "中型"
	}
	if !t41ScaleLevels[req.ScaleLevel] {
		resp.Fail(c, http.StatusBadRequest, "工程规模须为 大(1)|大(2)|中型|小(1)|小(2)")
		return
	}
	if req.SafetyClass == "" {
		req.SafetyClass = "一类坝"
	}
	if !t41SafetyClasses[req.SafetyClass] {
		resp.Fail(c, http.StatusBadRequest, "大坝安全鉴定分类须为 一类坝|二类坝|三类坝")
		return
	}
	if err := t41ValidateScores(req); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.DamType == "" {
		req.DamType = "均质土坝"
	}

	downgradeVerified := req.DowngradeVerified != nil && *req.DowngradeVerified
	restricted := req.RestrictedOperation != nil && *req.RestrictedOperation
	restrictNote := strings.TrimSpace(req.RestrictNote)

	// 硬门禁：创建水库安全鉴定为三类坝时，服务端自动强制置 RestrictedOperation = true；
	// 若显式要求解除限制运用且未完成降等除险加固验收，拦截返回 400。
	if req.SafetyClass == "三类坝" && !downgradeVerified {
		if req.RestrictedOperation != nil && !*req.RestrictedOperation {
			resp.Fail(c, http.StatusBadRequest, "三类坝病险水库尚未完成降等除险加固验收，禁止解除限制运用")
			return
		}
		restricted = true
		if restrictNote == "" {
			restrictNote = "三类坝安全鉴定病险库，强制执行限制运用与降水位度汛"
		}
	}

	row := T41HydroReservoir{
		OrgPath:             t41HydroScopePath(b),
		ResCode:             req.ResCode,
		ResName:             req.ResName,
		DamType:             req.DamType,
		ScaleLevel:          req.ScaleLevel,
		SafetyClass:         req.SafetyClass,
		RestrictedOperation: restricted,
		RestrictNote:        restrictNote,
		DowngradeVerified:   downgradeVerified,
		AdminOwner:          strings.TrimSpace(req.AdminOwner),
		TechOwner:           strings.TrimSpace(req.TechOwner),
		PatrolOwner:         strings.TrimSpace(req.PatrolOwner),
	}
	if req.FloodLimitM != nil {
		row.FloodLimitM = *req.FloodLimitM
	}
	if req.Matrix4FullScore != nil {
		row.Matrix4FullScore = *req.Matrix4FullScore
	}
	if req.Matrix4SysScore != nil {
		row.Matrix4SysScore = *req.Matrix4SysScore
	}
	if req.Matrix4PredScore != nil {
		row.Matrix4PredScore = *req.Matrix4PredScore
	}
	if req.Matrix4CtrlScore != nil {
		row.Matrix4CtrlScore = *req.Matrix4CtrlScore
	}
	if req.Defense3Score != nil {
		row.Defense3Score = *req.Defense3Score
	}

	var dup int64
	h.DB.Model(&T41HydroReservoir{}).Where("res_code = ?", row.ResCode).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "水库编码已存在："+row.ResCode)
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

func (h *H) t41HydroReservoirUpdate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, true)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var row T41HydroReservoir
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroReservoir{}), b).First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "水库档案不存在")
		return
	}
	if !t41HydroRecordWritable(b, row.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权修改该组织外水库档案")
		return
	}

	var req t41ReservoirReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if err := t41ValidateScores(req); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	nextSafety := row.SafetyClass
	if s := strings.TrimSpace(req.SafetyClass); s != "" {
		if !t41SafetyClasses[s] {
			resp.Fail(c, http.StatusBadRequest, "大坝安全鉴定分类须为 一类坝|二类坝|三类坝")
			return
		}
		nextSafety = s
	}
	nextScale := row.ScaleLevel
	if s := strings.TrimSpace(req.ScaleLevel); s != "" {
		if !t41ScaleLevels[s] {
			resp.Fail(c, http.StatusBadRequest, "工程规模须为 大(1)|大(2)|中型|小(1)|小(2)")
			return
		}
		nextScale = s
	}
	nextVerified := row.DowngradeVerified
	if req.DowngradeVerified != nil {
		nextVerified = *req.DowngradeVerified
	}

	// 水利部硬门禁：
	// 1) 若目标为三类坝且未完成降等除险加固验收：
	//    - 若请求试图解除限制运用（RestrictedOperation == false），直接返回 HTTP 400 拦截；
	//    - 否则自动强制置 RestrictedOperation = true。
	nextRestricted := row.RestrictedOperation
	if req.RestrictedOperation != nil {
		nextRestricted = *req.RestrictedOperation
	}
	if nextSafety == "三类坝" && !nextVerified {
		if req.RestrictedOperation != nil && !*req.RestrictedOperation {
			resp.Fail(c, http.StatusBadRequest, "三类坝病险水库尚未完成降等除险加固验收，禁止解除限制运用")
			return
		}
		nextRestricted = true
		if strings.TrimSpace(req.RestrictNote) == "" && strings.TrimSpace(row.RestrictNote) == "" {
			row.RestrictNote = "三类坝安全鉴定病险库，系统自动强制限制运用"
		}
	}

	if s := strings.TrimSpace(req.ResName); s != "" {
		row.ResName = s
	}
	if s := strings.TrimSpace(req.DamType); s != "" {
		row.DamType = s
	}
	row.ScaleLevel = nextScale
	row.SafetyClass = nextSafety
	row.DowngradeVerified = nextVerified
	row.RestrictedOperation = nextRestricted
	if req.RestrictNote != "" || !nextRestricted {
		row.RestrictNote = strings.TrimSpace(req.RestrictNote)
	}
	if req.FloodLimitM != nil {
		row.FloodLimitM = *req.FloodLimitM
	}
	if req.AdminOwner != "" {
		row.AdminOwner = strings.TrimSpace(req.AdminOwner)
	}
	if req.TechOwner != "" {
		row.TechOwner = strings.TrimSpace(req.TechOwner)
	}
	if req.PatrolOwner != "" {
		row.PatrolOwner = strings.TrimSpace(req.PatrolOwner)
	}
	if req.Matrix4FullScore != nil {
		row.Matrix4FullScore = *req.Matrix4FullScore
	}
	if req.Matrix4SysScore != nil {
		row.Matrix4SysScore = *req.Matrix4SysScore
	}
	if req.Matrix4PredScore != nil {
		row.Matrix4PredScore = *req.Matrix4PredScore
	}
	if req.Matrix4CtrlScore != nil {
		row.Matrix4CtrlScore = *req.Matrix4CtrlScore
	}
	if req.Defense3Score != nil {
		row.Defense3Score = *req.Defense3Score
	}

	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 防洪调度令与“三个一”偏差台账

func (h *H) t41HydroDispatchList(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	q := t41HydroScopeQuery(h.DB.Model(&T41HydroDispatchOrder{}), b)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if dt := strings.TrimSpace(c.Query("dispatchType")); dt != "" {
		q = q.Where("dispatch_type = ?", dt)
	}
	if rid := strings.TrimSpace(c.Query("reservoirId")); rid != "" {
		if id, err := strconv.Atoi(rid); err == nil && id > 0 {
			q = q.Where("reservoir_id = ?", id)
		}
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("order_code LIKE ? OR reservoir_name LIKE ? OR remark LIKE ?", like, like, like)
	}
	var list []T41HydroDispatchOrder
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

type t41DispatchCreateReq struct {
	OrderCode          string  `json:"orderCode"`
	ReservoirID        uint    `json:"reservoirId"`
	ReservoirName      string  `json:"reservoirName"`
	DispatchType       string  `json:"dispatchType"`
	TargetFlowM3s      float64 `json:"targetFlowM3s"`
	TargetStorageWanM3 float64 `json:"targetStorageWanM3"`
	TargetLevelM       float64 `json:"targetLevelM"`
	Remark             string  `json:"remark"`
}

func (h *H) t41HydroDispatchCreate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, true)
	if !ok {
		return
	}
	var req t41DispatchCreateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.DispatchType = strings.TrimSpace(req.DispatchType)
	if req.DispatchType == "" {
		req.DispatchType = "pre_release"
	}
	if !t41DispatchTypes[req.DispatchType] {
		resp.Fail(c, http.StatusBadRequest, "调度类型须为 pre_release|flood_control|eco_flow")
		return
	}
	resName := strings.TrimSpace(req.ReservoirName)
	if req.ReservoirID > 0 {
		var r T41HydroReservoir
		if err := t41HydroScopeQuery(h.DB.Model(&T41HydroReservoir{}), b).First(&r, req.ReservoirID).Error; err == nil {
			resName = r.ResName
		}
	}
	if resName == "" {
		resp.Fail(c, http.StatusBadRequest, "请选择调度水库或填写水库名称")
		return
	}
	code := strings.TrimSpace(req.OrderCode)
	if code == "" {
		code = fmt.Sprintf("HYD-ORD-%s", bizNow().Format("20060102-150405"))
	}
	var dup int64
	h.DB.Model(&T41HydroDispatchOrder{}).Where("order_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "调度令编号已存在："+code)
		return
	}

	row := T41HydroDispatchOrder{
		OrgPath:            t41HydroScopePath(b),
		OrderCode:          code,
		ReservoirID:        req.ReservoirID,
		ReservoirName:      resName,
		DispatchType:       req.DispatchType,
		TargetFlowM3s:      req.TargetFlowM3s,
		TargetStorageWanM3: req.TargetStorageWanM3,
		TargetLevelM:       req.TargetLevelM,
		Issuer:             t41HydroActorName(b),
		Status:             "draft",
		Remark:             strings.TrimSpace(req.Remark),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

type t41DispatchMeasureReq struct {
	ActualFlowM3s      *float64 `json:"actualFlowM3s"`
	ActualStorageWanM3 *float64 `json:"actualStorageWanM3"`
	ActualLevelM       *float64 `json:"actualLevelM"`
	Remark             string   `json:"remark"`
}

func t41ApplyDispatchDeviation(order *T41HydroDispatchOrder, actualFlow, actualStorage, actualLevel *float64) {
	if actualFlow != nil {
		v := *actualFlow
		order.ActualFlowM3s = t41PtrFloat(v)
		order.DevFlowM3s = t41PtrFloat(t41HydroRound(v-order.TargetFlowM3s, 3))
	}
	if actualStorage != nil {
		v := *actualStorage
		order.ActualStorageWanM3 = t41PtrFloat(v)
		order.DevStorageM3 = t41PtrFloat(t41HydroRound((v-order.TargetStorageWanM3)*10000.0, 2))
	}
	if actualLevel != nil {
		v := *actualLevel
		order.ActualLevelM = t41PtrFloat(v)
		order.DevLevelCm = t41PtrFloat(t41HydroRound((v-order.TargetLevelM)*100.0, 2))
	}
}

func (h *H) t41HydroDispatchTransition(c *gin.Context) {
	var req struct {
		ToStatus           string   `json:"toStatus"`
		ActualFlowM3s      *float64 `json:"actualFlowM3s"`
		ActualStorageWanM3 *float64 `json:"actualStorageWanM3"`
		ActualLevelM       *float64 `json:"actualLevelM"`
		Remark             string   `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.ToStatus = strings.TrimSpace(req.ToStatus)
	// 下达(issued)需区域/集团级，签收/执行/完成允许厂站级及以上操作员
	requireRegion := req.ToStatus == "issued"
	b, ok := t41HydroCheckWrite(c, requireRegion)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var order T41HydroDispatchOrder
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroDispatchOrder{}), b).First(&order, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "防洪调度令不存在")
		return
	}
	if !t41HydroRecordWritable(b, order.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权操作该组织外调度令")
		return
	}

	expected := t41DispatchNext[order.Status]
	if req.ToStatus == "" || expected != req.ToStatus {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("调度令状态机不允许从 %s 跳转至 %s（仅允许顺序推进 draft→issued→acked→executing→completed）", order.Status, req.ToStatus))
		return
	}

	now := time.Now()
	actor := t41HydroActorName(b)
	switch req.ToStatus {
	case "issued":
		order.Issuer = actor
		order.IssuedAt = &now
	case "acked":
		order.AckedBy = actor
		order.AckedAt = &now
	case "executing":
		order.ExecutedAt = &now
		t41ApplyDispatchDeviation(&order, req.ActualFlowM3s, req.ActualStorageWanM3, req.ActualLevelM)
	case "completed":
		order.CompletedAt = &now
		t41ApplyDispatchDeviation(&order, req.ActualFlowM3s, req.ActualStorageWanM3, req.ActualLevelM)
	}
	order.Status = req.ToStatus
	if s := strings.TrimSpace(req.Remark); s != "" {
		order.Remark = s
	}

	if err := h.DB.Save(&order).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, order)
}

func (h *H) t41HydroDispatchMeasure(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, false)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var order T41HydroDispatchOrder
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroDispatchOrder{}), b).First(&order, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "防洪调度令不存在")
		return
	}
	if !t41HydroRecordWritable(b, order.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权操作该组织外调度令")
		return
	}
	if order.Status != "executing" && order.Status != "completed" {
		resp.Fail(c, http.StatusBadRequest, "仅执行中或已完成状态的调度令可填报实测与三个一偏差")
		return
	}
	var req t41DispatchMeasureReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if req.ActualFlowM3s == nil && req.ActualStorageWanM3 == nil && req.ActualLevelM == nil {
		resp.Fail(c, http.StatusBadRequest, "请至少填写一项实测执行数据（流量/库容/水位）")
		return
	}
	t41ApplyDispatchDeviation(&order, req.ActualFlowM3s, req.ActualStorageWanM3, req.ActualLevelM)
	if s := strings.TrimSpace(req.Remark); s != "" {
		order.Remark = s
	}
	if err := h.DB.Save(&order).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, order)
}

// ---------------------------------------------------------------- 山洪灾害防御“叫应”闭环

func (h *H) t41RefreshAlertTimeouts(alerts []T41HydroMountainAlert) {
	now := time.Now()
	for i := range alerts {
		a := &alerts[i]
		if a.IssuedAt == nil || a.ResponseDeadlineMin <= 0 {
			continue
		}
		deadline := a.IssuedAt.Add(time.Duration(a.ResponseDeadlineMin) * time.Minute)
		timeout := false
		if a.AckedAt != nil {
			timeout = a.AckedAt.After(deadline)
		} else if a.Status == "issued" {
			timeout = now.After(deadline)
		}
		if timeout != a.IsTimeout {
			a.IsTimeout = timeout
			if h != nil && h.DB != nil && a.ID > 0 {
				_ = h.DB.Model(&T41HydroMountainAlert{}).Where("id = ?", a.ID).Update("is_timeout", timeout).Error
			}
		}
	}
}

func (h *H) t41HydroMountainAlertList(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	q := t41HydroScopeQuery(h.DB.Model(&T41HydroMountainAlert{}), b)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("alert_code LIKE ? OR town_name LIKE ? OR village_name LIKE ? OR who_organize LIKE ?", like, like, like, like)
	}
	var list []T41HydroMountainAlert
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	h.t41RefreshAlertTimeouts(list)
	if strings.TrimSpace(c.Query("timeoutOnly")) == "1" {
		filtered := make([]T41HydroMountainAlert, 0, len(list))
		for _, item := range list {
			if item.IsTimeout {
				filtered = append(filtered, item)
			}
		}
		list = filtered
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

type t41MountainAlertReq struct {
	AlertCode           string  `json:"alertCode"`
	TownName            string  `json:"townName"`
	VillageName         string  `json:"villageName"`
	RainfallMm          float64 `json:"rainfallMm"`
	WhoOrganize         string  `json:"whoOrganize"`
	WhoEvacuate         string  `json:"whoEvacuate"`
	WhenEvacuate        string  `json:"whenEvacuate"`
	WhereToGo           string  `json:"whereToGo"`
	NoReturnRule        string  `json:"noReturnRule"`
	ResponseDeadlineMin int     `json:"responseDeadlineMin"`
}

func (h *H) t41HydroMountainAlertCreate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, true)
	if !ok {
		return
	}
	var req t41MountainAlertReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.TownName = strings.TrimSpace(req.TownName)
	req.VillageName = strings.TrimSpace(req.VillageName)
	req.WhoOrganize = strings.TrimSpace(req.WhoOrganize)
	req.WhoEvacuate = strings.TrimSpace(req.WhoEvacuate)
	req.WhenEvacuate = strings.TrimSpace(req.WhenEvacuate)
	req.WhereToGo = strings.TrimSpace(req.WhereToGo)
	req.NoReturnRule = strings.TrimSpace(req.NoReturnRule)

	if req.TownName == "" || req.VillageName == "" {
		resp.Fail(c, http.StatusBadRequest, "乡镇与行政村/社区名称不能为空")
		return
	}
	// 硬门禁：山洪“叫应”五要素全部必填
	var missing []string
	if req.WhoOrganize == "" {
		missing = append(missing, "谁组织")
	}
	if req.WhoEvacuate == "" {
		missing = append(missing, "转移谁")
	}
	if req.WhenEvacuate == "" {
		missing = append(missing, "何时转")
	}
	if req.WhereToGo == "" {
		missing = append(missing, "转何处")
	}
	if req.NoReturnRule == "" {
		missing = append(missing, "不擅返要求")
	}
	if len(missing) > 0 {
		resp.Fail(c, http.StatusBadRequest, "山洪叫应五要素未填写完整，缺少："+strings.Join(missing, "、"))
		return
	}

	if req.ResponseDeadlineMin <= 0 {
		req.ResponseDeadlineMin = 15
	}
	code := strings.TrimSpace(req.AlertCode)
	if code == "" {
		code = fmt.Sprintf("HYD-MTN-%s", bizNow().Format("20060102-150405"))
	}
	var dup int64
	h.DB.Model(&T41HydroMountainAlert{}).Where("alert_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "叫应单号已存在："+code)
		return
	}

	now := time.Now()
	row := T41HydroMountainAlert{
		OrgPath:             t41HydroScopePath(b),
		AlertCode:           code,
		TownName:            req.TownName,
		VillageName:         req.VillageName,
		RainfallMm:          req.RainfallMm,
		WhoOrganize:         req.WhoOrganize,
		WhoEvacuate:         req.WhoEvacuate,
		WhenEvacuate:        req.WhenEvacuate,
		WhereToGo:           req.WhereToGo,
		NoReturnRule:        req.NoReturnRule,
		ResponseDeadlineMin: req.ResponseDeadlineMin,
		IssuedAt:            &now,
		IsTimeout:           false,
		Status:              "issued",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

func (h *H) t41HydroMountainAlertTransition(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, false)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var alert T41HydroMountainAlert
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroMountainAlert{}), b).First(&alert, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "山洪叫应单不存在")
		return
	}
	if !t41HydroRecordWritable(b, alert.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权操作该组织外叫应单")
		return
	}
	var req struct {
		ToStatus string `json:"toStatus"`
		AckedBy  string `json:"ackedBy"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.ToStatus = strings.TrimSpace(req.ToStatus)
	expected := t41MountainNext[alert.Status]
	if req.ToStatus == "" || expected != req.ToStatus {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("山洪叫应单不允许从 %s 跳转至 %s（仅允许 issued→acked→evacuated→closed）", alert.Status, req.ToStatus))
		return
	}

	now := time.Now()
	if req.ToStatus == "acked" {
		ackedBy := strings.TrimSpace(req.AckedBy)
		if ackedBy == "" {
			ackedBy = t41HydroActorName(b)
		}
		alert.AckedBy = ackedBy
		alert.AckedAt = &now
		if alert.IssuedAt != nil && alert.ResponseDeadlineMin > 0 {
			alert.IsTimeout = now.After(alert.IssuedAt.Add(time.Duration(alert.ResponseDeadlineMin) * time.Minute))
		}
	}
	alert.Status = req.ToStatus
	if err := h.DB.Save(&alert).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, alert)
}

// ---------------------------------------------------------------- 河湖“四乱”清理销号台账

func (h *H) t41HydroSiluanList(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	q := t41HydroScopeQuery(h.DB.Model(&T41HydroSiluan{}), b)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("problem_code LIKE ? OR river_lake_name LIKE ? OR location_desc LIKE ? OR rectify_unit LIKE ?", like, like, like, like)
	}
	var list []T41HydroSiluan
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t41HydroSiluanCreate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, false)
	if !ok {
		return
	}
	var req struct {
		ProblemCode   string  `json:"problemCode"`
		RiverLakeName string  `json:"riverLakeName"`
		Category      string  `json:"category"`
		LocationDesc  string  `json:"locationDesc"`
		AreaM2        float64 `json:"areaM2"`
		RectifyUnit   string  `json:"rectifyUnit"`
		DeadlineDays  int     `json:"deadlineDays"`
		BeforeNote    string  `json:"beforeNote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.RiverLakeName = strings.TrimSpace(req.RiverLakeName)
	req.Category = strings.TrimSpace(req.Category)
	req.LocationDesc = strings.TrimSpace(req.LocationDesc)
	req.RectifyUnit = strings.TrimSpace(req.RectifyUnit)
	if req.RiverLakeName == "" || req.LocationDesc == "" {
		resp.Fail(c, http.StatusBadRequest, "河湖名称与具体位置描述不能为空")
		return
	}
	if !t41SiluanCats[req.Category] {
		resp.Fail(c, http.StatusBadRequest, "四乱类别须为 乱占|乱采|乱堆|乱建")
		return
	}
	code := strings.TrimSpace(req.ProblemCode)
	if code == "" {
		code = fmt.Sprintf("HYD-SL-%s", bizNow().Format("20060102-150405"))
	}
	var dup int64
	h.DB.Model(&T41HydroSiluan{}).Where("problem_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "问题编号已存在："+code)
		return
	}
	days := req.DeadlineDays
	if days <= 0 {
		days = 15
	}
	deadline := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	row := T41HydroSiluan{
		OrgPath:       t41HydroScopePath(b),
		ProblemCode:   code,
		RiverLakeName: req.RiverLakeName,
		Category:      req.Category,
		LocationDesc:  req.LocationDesc,
		AreaM2:        req.AreaM2,
		RectifyUnit:   req.RectifyUnit,
		DeadlineAt:    &deadline,
		BeforeNote:    strings.TrimSpace(req.BeforeNote),
		Status:        "registered",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

func (h *H) t41HydroSiluanTransition(c *gin.Context) {
	var req struct {
		ToStatus  string `json:"toStatus"`
		AfterNote string `json:"afterNote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.ToStatus = strings.TrimSpace(req.ToStatus)
	requireRegion := req.ToStatus == "verified" || req.ToStatus == "closed"
	b, ok := t41HydroCheckWrite(c, requireRegion)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var row T41HydroSiluan
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroSiluan{}), b).First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "河湖四乱问题记录不存在")
		return
	}
	if !t41HydroRecordWritable(b, row.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权操作该组织外四乱记录")
		return
	}
	expected := t41SiluanNext[row.Status]
	if req.ToStatus == "" || expected != req.ToStatus {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("四乱销号流程不允许从 %s 跳转至 %s（仅允许 registered→rectifying→verified→closed）", row.Status, req.ToStatus))
		return
	}
	if s := strings.TrimSpace(req.AfterNote); s != "" {
		row.AfterNote = s
	}
	if (req.ToStatus == "verified" || req.ToStatus == "closed") && strings.TrimSpace(row.AfterNote) == "" {
		resp.Fail(c, http.StatusBadRequest, "核验与销号前须填写清理后核查说明")
		return
	}
	row.Status = req.ToStatus
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 灌区配水计划与计量调度台账

func (h *H) t41HydroIrrigationList(c *gin.Context) {
	b, ok := t41HydroCheckRead(c)
	if !ok {
		return
	}
	q := t41HydroScopeQuery(h.DB.Model(&T41HydroIrrigation{}), b)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("plan_code LIKE ? OR canal_name LIKE ? OR reservoir_name LIKE ? OR period_label LIKE ?", like, like, like, like)
	}
	var list []T41HydroIrrigation
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t41HydroIrrigationCreate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, true)
	if !ok {
		return
	}
	var req struct {
		PlanCode       string  `json:"planCode"`
		CanalName      string  `json:"canalName"`
		ReservoirID    uint    `json:"reservoirId"`
		ReservoirName  string  `json:"reservoirName"`
		QuotaWanM3     float64 `json:"quotaWanM3"`
		AllocatedWanM3 float64 `json:"allocatedWanM3"`
		MeteredWanM3   float64 `json:"meteredWanM3"`
		EfficiencyPct  float64 `json:"efficiencyPct"`
		PeriodLabel    string  `json:"periodLabel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	req.CanalName = strings.TrimSpace(req.CanalName)
	req.PeriodLabel = strings.TrimSpace(req.PeriodLabel)
	if req.CanalName == "" || req.PeriodLabel == "" {
		resp.Fail(c, http.StatusBadRequest, "干渠名称与配水周期不能为空")
		return
	}
	resName := strings.TrimSpace(req.ReservoirName)
	if req.ReservoirID > 0 {
		var r T41HydroReservoir
		if err := t41HydroScopeQuery(h.DB.Model(&T41HydroReservoir{}), b).First(&r, req.ReservoirID).Error; err == nil {
			resName = r.ResName
		}
	}
	code := strings.TrimSpace(req.PlanCode)
	if code == "" {
		code = fmt.Sprintf("HYD-IRR-%s", bizNow().Format("20060102-150405"))
	}
	var dup int64
	h.DB.Model(&T41HydroIrrigation{}).Where("plan_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "配水计划编号已存在："+code)
		return
	}
	eff := req.EfficiencyPct
	if eff <= 0 && req.AllocatedWanM3 > 0 && req.MeteredWanM3 > 0 {
		eff = t41HydroRound(math.Min(100, (req.MeteredWanM3/req.AllocatedWanM3)*100), 1)
	}
	row := T41HydroIrrigation{
		OrgPath:        t41HydroScopePath(b),
		PlanCode:       code,
		CanalName:      req.CanalName,
		ReservoirID:    req.ReservoirID,
		ReservoirName:  resName,
		QuotaWanM3:     req.QuotaWanM3,
		AllocatedWanM3: req.AllocatedWanM3,
		MeteredWanM3:   req.MeteredWanM3,
		EfficiencyPct:  eff,
		PeriodLabel:    req.PeriodLabel,
		Status:         "planned",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

func (h *H) t41HydroIrrigationUpdate(c *gin.Context) {
	b, ok := t41HydroCheckWrite(c, false)
	if !ok {
		return
	}
	id, ok := t41ParseID(c)
	if !ok {
		return
	}
	var row T41HydroIrrigation
	if err := t41HydroScopeQuery(h.DB.Model(&T41HydroIrrigation{}), b).First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "灌区配水计划不存在")
		return
	}
	if !t41HydroRecordWritable(b, row.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权操作该组织外配水计划")
		return
	}
	var req struct {
		AllocatedWanM3 *float64 `json:"allocatedWanM3"`
		MeteredWanM3   *float64 `json:"meteredWanM3"`
		EfficiencyPct  *float64 `json:"efficiencyPct"`
		Status         string   `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if req.AllocatedWanM3 != nil {
		row.AllocatedWanM3 = *req.AllocatedWanM3
	}
	if req.MeteredWanM3 != nil {
		row.MeteredWanM3 = *req.MeteredWanM3
	}
	if req.EfficiencyPct != nil {
		row.EfficiencyPct = *req.EfficiencyPct
	} else if row.AllocatedWanM3 > 0 && row.MeteredWanM3 >= 0 {
		row.EfficiencyPct = t41HydroRound(math.Min(100, (row.MeteredWanM3/row.AllocatedWanM3)*100), 1)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		if !t41IrrigStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "灌区配水状态须为 planned|supplying|settled")
			return
		}
		row.Status = st
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等演示校准函数

// PolishT41HydroOpsDemoData 为水利局四预与水库矩阵后台写入幂等演示台账：
// - 空库守卫：若尚无基础组织/用户记录则直接返回 nil，避免在未初始化库上写入脏数据；
// - 100% 幂等：按唯一业务编码判定存在性，重复调用不产生重复行。
func PolishT41HydroOpsDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Org{}) || !db.Migrator().HasTable(&model.User{}) {
		return nil
	}
	var orgCount, userCount int64
	if err := db.Model(&model.Org{}).Count(&orgCount).Error; err != nil || orgCount == 0 {
		return err
	}
	if err := db.Model(&model.User{}).Count(&userCount).Error; err != nil || userCount == 0 {
		return err
	}
	if err := db.AutoMigrate(
		&T41HydroReservoir{},
		&T41HydroDispatchOrder{},
		&T41HydroMountainAlert{},
		&T41HydroSiluan{},
		&T41HydroIrrigation{},
	); err != nil {
		return err
	}

	var rootOrg model.Org
	if err := db.Where("type = ?", "group").Order("id ASC").Limit(1).Find(&rootOrg).Error; err != nil {
		return err
	}
	if rootOrg.Path == "" {
		_ = db.Order("id ASC").Limit(1).Find(&rootOrg).Error
	}
	orgPath := rootOrg.Path
	if orgPath == "" {
		orgPath = "/1/"
	}

	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		reservoirs := []T41HydroReservoir{
			{
				OrgPath: orgPath, ResCode: "RES-SZ-001", ResName: "穹窿山中型水库", DamType: "粘土心墙坝",
				ScaleLevel: "中型", SafetyClass: "一类坝", RestrictedOperation: false, DowngradeVerified: false,
				FloodLimitM: 28.50, AdminOwner: "陈建国", TechOwner: "周志明（高工）", PatrolOwner: "顾志强",
				Matrix4FullScore: 95.5, Matrix4SysScore: 94.0, Matrix4PredScore: 92.8, Matrix4CtrlScore: 96.0, Defense3Score: 94.6,
			},
			{
				OrgPath: orgPath, ResCode: "RES-SZ-002", ResName: "上山重点小(1)型水库", DamType: "均质土坝",
				ScaleLevel: "小(1)", SafetyClass: "三类坝", RestrictedOperation: true,
				RestrictNote:      "坝体右岸心墙渗流偏大，安全鉴定为三类坝，严格执行汛限水位降 1.5m 限制运用，除险加固验收前禁止解除",
				DowngradeVerified: false, FloodLimitM: 21.20, AdminOwner: "沈伟明", TechOwner: "王晓峰（工程师）", PatrolOwner: "陆建军",
				Matrix4FullScore: 81.0, Matrix4SysScore: 84.5, Matrix4PredScore: 79.0, Matrix4CtrlScore: 75.5, Defense3Score: 78.0,
			},
			{
				OrgPath: orgPath, ResCode: "RES-SZ-003", ResName: "横山防洪水库", DamType: "面板堆石坝",
				ScaleLevel: "大(2)", SafetyClass: "一类坝", RestrictedOperation: false, DowngradeVerified: false,
				FloodLimitM: 34.80, AdminOwner: "张宏伟", TechOwner: "林海涛（教高）", PatrolOwner: "吴国平",
				Matrix4FullScore: 97.2, Matrix4SysScore: 96.0, Matrix4PredScore: 95.4, Matrix4CtrlScore: 96.5, Defense3Score: 96.8,
			},
			{
				OrgPath: orgPath, ResCode: "RES-SZ-004", ResName: "尧峰小(2)型水库", DamType: "浆砌石重力坝",
				ScaleLevel: "小(2)", SafetyClass: "二类坝", RestrictedOperation: false, DowngradeVerified: true,
				RestrictNote: "已完成溢洪道消力池局部加固并复核达标",
				FloodLimitM:  18.40, AdminOwner: "徐文俊", TechOwner: "赵明宇", PatrolOwner: "朱阿根",
				Matrix4FullScore: 88.5, Matrix4SysScore: 89.0, Matrix4PredScore: 86.0, Matrix4CtrlScore: 87.5, Defense3Score: 88.2,
			},
		}
		resByCode := map[string]T41HydroReservoir{}
		for _, item := range reservoirs {
			var existing T41HydroReservoir
			if err := tx.Where("res_code = ?", item.ResCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				existing = item
			}
			resByCode[item.ResCode] = existing
		}

		res1 := resByCode["RES-SZ-001"]
		res2 := resByCode["RES-SZ-002"]
		res3 := resByCode["RES-SZ-003"]

		dispatches := []T41HydroDispatchOrder{
			{
				OrgPath: orgPath, OrderCode: "HYD-ORD-2026-01", ReservoirID: res3.ID, ReservoirName: res3.ResName,
				DispatchType: "pre_release", TargetFlowM3s: 45.0, TargetStorageWanM3: 1280.0, TargetLevelM: 34.20,
				ActualFlowM3s: t41PtrFloat(45.6), ActualStorageWanM3: t41PtrFloat(1280.35), ActualLevelM: t41PtrFloat(34.22),
				DevFlowM3s: t41PtrFloat(0.6), DevStorageM3: t41PtrFloat(3500.0), DevLevelCm: t41PtrFloat(2.0),
				Issuer: "防汛总指挥", IssuedAt: t41PtrTime(now.Add(-6 * time.Hour)),
				AckedBy: "横山管理所", AckedAt: t41PtrTime(now.Add(-5*time.Hour - 45*time.Minute)),
				ExecutedAt: t41PtrTime(now.Add(-5 * time.Hour)), CompletedAt: t41PtrTime(now.Add(-2 * time.Hour)),
				Status: "completed", Remark: "台风外围降雨前预泄腾库 120 万m³，三个一偏差均在精控阈值内",
			},
			{
				OrgPath: orgPath, OrderCode: "HYD-ORD-2026-02", ReservoirID: res2.ID, ReservoirName: res2.ResName,
				DispatchType: "flood_control", TargetFlowM3s: 18.5, TargetStorageWanM3: 310.0, TargetLevelM: 20.60,
				ActualFlowM3s: t41PtrFloat(19.2), ActualStorageWanM3: t41PtrFloat(310.42), ActualLevelM: t41PtrFloat(20.63),
				DevFlowM3s: t41PtrFloat(0.7), DevStorageM3: t41PtrFloat(4200.0), DevLevelCm: t41PtrFloat(3.0),
				Issuer: "防汛值班长", IssuedAt: t41PtrTime(now.Add(-90 * time.Minute)),
				AckedBy: "上山值守班", AckedAt: t41PtrTime(now.Add(-82 * time.Minute)),
				ExecutedAt: t41PtrTime(now.Add(-70 * time.Minute)),
				Status:     "executing", Remark: "三类坝限制运用降水位泄洪，正按 1 厘米水位精度盯控闸门开度",
			},
			{
				OrgPath: orgPath, OrderCode: "HYD-ORD-2026-03", ReservoirID: res1.ID, ReservoirName: res1.ResName,
				DispatchType: "flood_control", TargetFlowM3s: 28.0, TargetStorageWanM3: 760.0, TargetLevelM: 28.10,
				Issuer: "市水利局调度科", IssuedAt: t41PtrTime(now.Add(-35 * time.Minute)),
				AckedBy: "穹窿山站长", AckedAt: t41PtrTime(now.Add(-25 * time.Minute)),
				Status: "acked", Remark: "已签收调度指令，正在核验下游河道行洪安全并准备提闸",
			},
			{
				OrgPath: orgPath, OrderCode: "HYD-ORD-2026-04", ReservoirID: res1.ID, ReservoirName: res1.ResName,
				DispatchType: "eco_flow", TargetFlowM3s: 3.2, TargetStorageWanM3: 745.0, TargetLevelM: 27.95,
				Issuer: "水资源科", IssuedAt: t41PtrTime(now.Add(-15 * time.Minute)),
				Status: "issued", Remark: "汛后生态基流精细化下泄调度令，待管理所签收",
			},
			{
				OrgPath: orgPath, OrderCode: "HYD-ORD-2026-05", ReservoirID: res3.ID, ReservoirName: res3.ResName,
				DispatchType: "pre_release", TargetFlowM3s: 32.0, TargetStorageWanM3: 1240.0, TargetLevelM: 33.90,
				Issuer: "调度编制专员",
				Status: "draft", Remark: "下一轮强降雨预报预演预案草稿，待会商确认后正式下达",
			},
		}
		for _, item := range dispatches {
			var existing T41HydroDispatchOrder
			if err := tx.Where("order_code = ?", item.OrderCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		alerts := []T41HydroMountainAlert{
			{
				OrgPath: orgPath, AlertCode: "HYD-MTN-2026-01", TownName: "光福镇", VillageName: "冲山自然村",
				RainfallMm: 64.5, WhoOrganize: "镇包片领导张副镇长及村支书李强", WhoEvacuate: "沿沟低洼区及独居老人 38 户 112 人",
				WhenEvacuate: "收到叫应后 20 分钟内完成全员转移", WhereToGo: "光福中心小学防汛应急安置点",
				NoReturnRule: "暴雨橙色预警未解除及镇防指未发布解除令前，严禁任何人员擅自返回危险区",
				ResponseDeadlineMin: 15, IssuedAt: t41PtrTime(now.Add(-45 * time.Minute)), IsTimeout: true, Status: "issued",
			},
			{
				OrgPath: orgPath, AlertCode: "HYD-MTN-2026-02", TownName: "东山镇", VillageName: "莫厘峰东沟组",
				RainfallMm: 52.0, WhoOrganize: "东山镇防汛专干王敏与网格员", WhoEvacuate: "山洪灾害高风险点 16 户 47 人",
				WhenEvacuate: "1 小时累计雨量超 45mm 立即敲锣吹哨组织转移", WhereToGo: "东山文化站二楼避险点",
				NoReturnRule: "必须经村级责任人逐户清点确认地质稳固后方可分批返回",
				ResponseDeadlineMin: 15, IssuedAt: t41PtrTime(now.Add(-2 * time.Hour)),
				AckedBy: "东山镇网格员王敏", AckedAt: t41PtrTime(now.Add(-112 * time.Minute)), IsTimeout: false, Status: "evacuated",
			},
			{
				OrgPath: orgPath, AlertCode: "HYD-MTN-2026-03", TownName: "西山镇", VillageName: "缥缈峰南麓村",
				RainfallMm: 38.6, WhoOrganize: "西山镇应急办主任赵刚", WhoEvacuate: "临崖农家乐游客及住户 24 人",
				WhenEvacuate: "预警发布后 15 分钟内有序撤离", WhereToGo: "金庭镇综合文体中心安置点",
				NoReturnRule: "严禁私自折返抢搬财物，安置点设专人值守",
				ResponseDeadlineMin: 20, IssuedAt: t41PtrTime(now.Add(-4 * time.Hour)),
				AckedBy: "西山镇值班室", AckedAt: t41PtrTime(now.Add(-230 * time.Minute)), IsTimeout: false, Status: "closed",
			},
		}
		for _, item := range alerts {
			var existing T41HydroMountainAlert
			if err := tx.Where("alert_code = ?", item.AlertCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		siluans := []T41HydroSiluan{
			{
				OrgPath: orgPath, ProblemCode: "HYD-SL-2026-01", RiverLakeName: "胥江干流K12+300", Category: "乱占",
				LocationDesc: "木渎镇南岸河道管理范围内违章搭建彩钢棚", AreaM2: 145.0, RectifyUnit: "木渎镇河长办",
				DeadlineAt: t41PtrTime(now.Add(10 * 24 * time.Hour)), BeforeNote: "违法占用堤防背水坡护堤地 145 m²",
				Status: "rectifying",
			},
			{
				OrgPath: orgPath, ProblemCode: "HYD-SL-2026-02", RiverLakeName: "京杭大运河高新区段", Category: "乱堆",
				LocationDesc: "浒墅关大桥北侧蓝线内建筑渣土临时堆放", AreaM2: 320.0, RectifyUnit: "浒墅关经开区综合执法局",
				DeadlineAt: t41PtrTime(now.Add(5 * 24 * time.Hour)), BeforeNote: "堆放土方约 480 m³，影响行洪断面",
				AfterNote: "已全部清运并完成岸坡复绿，无人机航测复核无残留", Status: "closed",
			},
			{
				OrgPath: orgPath, ProblemCode: "HYD-SL-2026-03", RiverLakeName: "元和塘相城段", Category: "乱采",
				LocationDesc: "河道滩地夜间违规取土作业点", AreaM2: 88.0, RectifyUnit: "相城区水政监察大队",
				DeadlineAt: t41PtrTime(now.Add(7 * 24 * time.Hour)), BeforeNote: "现场发现小型挖机取土坑 1 处",
				AfterNote: "已责令停工并完成岸滩回填压实，等待区级水政现场核验", Status: "verified",
			},
			{
				OrgPath: orgPath, ProblemCode: "HYD-SL-2026-04", RiverLakeName: "吴淞江吴中段", Category: "乱建",
				LocationDesc: "河道水域岸线未批先建简易码头栈桥", AreaM2: 62.5, RectifyUnit: "甪直镇河长办",
				DeadlineAt: t41PtrTime(now.Add(14 * 24 * time.Hour)), BeforeNote: "影响防汛巡查通道贯通",
				Status: "registered",
			},
		}
		for _, item := range siluans {
			var existing T41HydroSiluan
			if err := tx.Where("problem_code = ?", item.ProblemCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		irrigations := []T41HydroIrrigation{
			{
				OrgPath: orgPath, PlanCode: "HYD-IRR-2026-Q4A", CanalName: "太湖东干渠灌片",
				ReservoirID: res1.ID, ReservoirName: res1.ResName,
				QuotaWanM3: 420.0, AllocatedWanM3: 395.0, MeteredWanM3: 358.2, EfficiencyPct: 90.7,
				PeriodLabel: "2026年秋冬季农业保灌", Status: "supplying",
			},
			{
				OrgPath: orgPath, PlanCode: "HYD-IRR-2026-Q3B", CanalName: "横山南支渠灌片",
				ReservoirID: res3.ID, ReservoirName: res3.ResName,
				QuotaWanM3: 560.0, AllocatedWanM3: 540.0, MeteredWanM3: 496.8, EfficiencyPct: 92.0,
				PeriodLabel: "2026年夏秋水稻灌溉", Status: "settled",
			},
			{
				OrgPath: orgPath, PlanCode: "HYD-IRR-2027-Q1A", CanalName: "上山生态补水支渠",
				ReservoirID: res2.ID, ReservoirName: res2.ResName,
				QuotaWanM3: 110.0, AllocatedWanM3: 90.0, MeteredWanM3: 0, EfficiencyPct: 0,
				PeriodLabel: "2027年春灌预编计划", Status: "planned",
			},
		}
		for _, item := range irrigations {
			var existing T41HydroIrrigation
			if err := tx.Where("plan_code = ?", item.PlanCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
