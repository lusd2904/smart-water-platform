package handler

// T41-04：污泥五联单三段平衡与药剂四维核销 / 工单领料扣库闭环
//
// 路由全部自注册至 /api/biz/t41-sludge-chem/*，挂载 h.bizAudit() 与 h.bizLoad()，
// 且严格仅使用 GET / POST / PUT 三种 HTTP 方法（与前端 kit.jsx 契约一致）。
//
// 核心硬门禁与事务闭环：
//   1. 污泥五联单三段平衡：服务端统一核算净重（毛重-皮重）、绝干泥量（净重*(1-含水率%)）与偏差率；
//      偏差 > 3% 且未完成异常复核审批时，核销/归档接口返回 HTTP 400 强制拦截。
//   2. 药剂四维对账与折纯：服务端按「期初 + 入库 - 期末」核算账面消耗，按有效成分含量折纯，并与 SCADA 计量比对偏差。
//   3. 危化品双人双锁：复核放行人不得与申领人为同一人，否则返回 HTTP 400 拒绝出库。
//   4. 工单领料事务扣库：单 DB 事务内锁定物资与工单、校验库存、真实扣减 BizMaterial.Stock、写入 BizMaterialTxn 出库流水；
//      若扣减后低于安全库存且不存在该物资的待审 BizPurchaseReq，事务内自动幂等创建待审采购申请草稿并回写单号。

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41SludgeChem(a) })
}

// ---------------------------------------------------------------- 常量与字典

const t41SludgeDiffThresholdPct = 3.0
const t41ChemVarianceWarnPct = 5.0

var t41SludgeTypes = map[string]string{
	"dewatered":  "脱水污泥外运",
	"compost":    "堆肥资源化",
	"incinerate": "焚烧处置",
}

var t41SludgeStatusNames = map[string]string{
	"created":    "已过磅建单",
	"dispatched": "已发运在途",
	"received":   "已签收待核销",
	"verified":   "已核销待归档",
	"archived":   "已归档闭环",
}

type t41ChemSpec struct {
	Code             string  `json:"code"`
	Name             string  `json:"name"`
	DefaultPurityPct float64 `json:"defaultPurityPct"`
	Unit             string  `json:"unit"`
}

var t41ChemCatalog = []t41ChemSpec{
	{Code: "PAC", Name: "聚合氯化铝 PAC", DefaultPurityPct: 28, Unit: "kg"},
	{Code: "PAM", Name: "阳离子聚丙烯酰胺 PAM", DefaultPurityPct: 90, Unit: "kg"},
	{Code: "SODIUM_ACETATE", Name: "乙酸钠（碳源）", DefaultPurityPct: 25, Unit: "kg"},
	{Code: "NAOCL", Name: "次氯酸钠", DefaultPurityPct: 10, Unit: "kg"},
}

var t41ReconcileStatusNames = map[string]string{
	"draft":      "草稿待核销",
	"reconciled": "已核销确认",
}

var t41DualLockStatusNames = map[string]string{
	"pending_lock": "待双锁复核",
	"issued":       "已双锁放行",
	"rejected":     "已驳回",
}

var t41SludgeSeq uint32

// ---------------------------------------------------------------- 数据模型（显式 TableName，兼容 MySQL 8.0 与 SQLite）

// T41SludgeManifest 污泥外运与处置五联单
type T41SludgeManifest struct {
	model.Base
	ManifestNo      string     `gorm:"size:48;uniqueIndex" json:"manifestNo"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	SludgeType      string     `gorm:"size:24;index" json:"sludgeType"` // dewatered|compost|incinerate
	GrossWeightKg   float64    `json:"grossWeightKg"`
	TareWeightKg    float64    `json:"tareWeightKg"`
	OutNetWeightKg  float64    `json:"outNetWeightKg"` // 服务端计算 Gross - Tare
	MoisturePct     float64    `json:"moisturePct"`    // 含水率 %
	DrySolidsKg     float64    `json:"drySolidsKg"`    // 服务端计算 OutNet * (1 - MoisturePct/100)
	CarrierPlate    string     `gorm:"size:32" json:"carrierPlate"`
	GpsTrackNo      string     `gorm:"size:64" json:"gpsTrackNo"`
	DestUnit        string     `gorm:"size:128" json:"destUnit"`
	DestMethod      string     `gorm:"size:64" json:"destMethod"`
	ReceiptWeightKg *float64   `json:"receiptWeightKg"` // 处置场签收净重（nil 表示未回执）
	DiffPct         *float64   `json:"diffPct"`         // 服务端计算三段平衡偏差 %
	DiffReason      string     `gorm:"size:500" json:"diffReason"`
	DiffApprovedBy  string     `gorm:"size:64" json:"diffApprovedBy"`
	DiffApprovedAt  *time.Time `json:"diffApprovedAt"`
	Status          string     `gorm:"size:24;index" json:"status"` // created|dispatched|received|verified|archived
	Creator         string     `gorm:"size:64" json:"creator"`
	Dispatcher      string     `gorm:"size:64" json:"dispatcher"`
	Verifier        string     `gorm:"size:64" json:"verifier"`
	OutAt           *time.Time `json:"outAt"`
	InAt            *time.Time `json:"inAt"`
	Remark          string     `gorm:"size:500" json:"remark"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
	SludgeTypeName  string     `gorm:"-" json:"sludgeTypeName,omitempty"`
	StatusName      string     `gorm:"-" json:"statusName,omitempty"`
	DiffAlert       bool       `gorm:"-" json:"diffAlert"`
	DiffApproved    bool       `gorm:"-" json:"diffApproved"`
}

func (T41SludgeManifest) TableName() string { return "t41_sludge_manifests" }

// T41ChemReconcile 药剂有效含量折纯与四维对账
type T41ChemReconcile struct {
	model.Base
	PlantID      uint     `gorm:"index:idx_t41_chem_rec,priority:1" json:"plantId"`
	PeriodMonth  string   `gorm:"size:16;index:idx_t41_chem_rec,priority:2" json:"periodMonth"` // YYYY-MM
	ChemCode     string   `gorm:"size:32;index:idx_t41_chem_rec,priority:3" json:"chemCode"`    // PAC|PAM|SODIUM_ACETATE|NAOCL
	ChemName     string   `gorm:"size:64" json:"chemName"`
	PurityPct    float64  `json:"purityPct"` // 有效成分含量 %
	BeginStockKg float64  `json:"beginStockKg"`
	InStockKg    float64  `json:"inStockKg"`
	EndStockKg   float64  `json:"endStockKg"`
	BookUsedKg   float64  `json:"bookUsedKg"`   // 服务端计算 Begin + In - End
	PureUsedKg   float64  `json:"pureUsedKg"`   // 服务端计算 BookUsed * PurityPct / 100
	ScadaMeterKg *float64 `json:"scadaMeterKg"` // SCADA 计量消耗 kg（nil 表示未接入/缺测）
	VariancePct  *float64 `json:"variancePct"`  // 服务端计算 (BookUsed - Scada) / Scada * 100
	Conclusion   string   `gorm:"size:500" json:"conclusion"`
	Status       string   `gorm:"size:24;index" json:"status"` // draft|reconciled
	Creator      string   `gorm:"size:64" json:"creator"`
	Reconciler   string   `gorm:"size:64" json:"reconciler"`
	PlantName    string   `gorm:"-" json:"plantName,omitempty"`
	StatusName   string   `gorm:"-" json:"statusName,omitempty"`
	VarianceWarn bool     `gorm:"-" json:"varianceWarn"`
}

func (T41ChemReconcile) TableName() string { return "t41_chem_reconciles" }

// T41ChemDualLock 危化品双人双锁领用记录
type T41ChemDualLock struct {
	model.Base
	LockNo       string     `gorm:"size:48;uniqueIndex" json:"lockNo"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	MaterialID   uint       `gorm:"index" json:"materialId"`
	MaterialName string     `gorm:"size:128" json:"materialName"`
	ChemName     string     `gorm:"size:64" json:"chemName"`
	QuantityKg   float64    `json:"quantityKg"`
	Purpose      string     `gorm:"size:255" json:"purpose"`
	ApplicantID  uint       `gorm:"index" json:"applicantId"`
	Applicant    string     `gorm:"size:64" json:"applicant"`
	CoLockerID   uint       `gorm:"index" json:"coLockerId"`
	CoLocker     string     `gorm:"size:64" json:"coLocker"`
	RejectReason string     `gorm:"size:255" json:"rejectReason"`
	Status       string     `gorm:"size:24;index" json:"status"` // pending_lock|issued|rejected
	IssuedAt     *time.Time `json:"issuedAt"`
	PlantName    string     `gorm:"-" json:"plantName,omitempty"`
	StatusName   string     `gorm:"-" json:"statusName,omitempty"`
}

func (T41ChemDualLock) TableName() string { return "t41_chem_dual_locks" }

// T41WoMaterialPick 工单领料扣库明细
type T41WoMaterialPick struct {
	model.Base
	PickNo          string    `gorm:"size:48;uniqueIndex" json:"pickNo"`
	PlantID         uint      `gorm:"index" json:"plantId"`
	WorkOrderID     uint      `gorm:"index" json:"workOrderId"`
	WorkOrderCode   string    `gorm:"size:48;index" json:"workOrderCode"`
	WorkOrderTitle  string    `gorm:"size:255" json:"workOrderTitle"`
	MaterialID      uint      `gorm:"index" json:"materialId"`
	MaterialName    string    `gorm:"size:128" json:"materialName"`
	Qty             float64   `json:"qty"`
	Unit            string    `gorm:"size:16" json:"unit"`
	StockAfter      float64   `json:"stockAfter"`
	SafeStock       float64   `json:"safeStock"`
	Picker          string    `gorm:"size:64" json:"picker"`
	TxnID           uint      `gorm:"index" json:"txnId"`
	PurchaseReqID   uint      `gorm:"index" json:"purchaseReqId"`
	PurchaseReqCode string    `gorm:"size:48" json:"purchaseReqCode"`
	PickedAt        time.Time `gorm:"index" json:"pickedAt"`
	PlantName       string    `gorm:"-" json:"plantName,omitempty"`
}

func (T41WoMaterialPick) TableName() string { return "t41_wo_material_picks" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT41SludgeChem(a *gin.RouterGroup) {
	if h.DB != nil {
		_ = h.DB.AutoMigrate(
			&T41SludgeManifest{},
			&T41ChemReconcile{},
			&T41ChemDualLock{},
			&T41WoMaterialPick{},
			&BizMaterial{},
			&BizMaterialTxn{},
			&BizPurchaseReq{},
			&BizPurchaseItem{},
		)
		if h.DemoSeedEnabled() {
			_ = PolishT41SludgeChemDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t41-sludge-chem", h.bizAudit(), h.bizLoad(), bizMenuGuard("material"))
	needWrite := bizNeedAny("material.txn", "material.purchase.approve")
	needApprove := bizNeedAny("material.purchase.approve", "material.item.edit")

	// 污泥五联单
	bizR(g, "GET", "/sludge-manifests", "污泥五联单列表", h.t41SludgeList)
	bizR(g, "POST", "/sludge-manifests", "新建污泥五联单", needWrite, h.t41SludgeCreate)
	bizR(g, "PUT", "/sludge-manifests/:id", "更新污泥五联单", needWrite, h.t41SludgeUpdate)
	bizR(g, "POST", "/sludge-manifests/:id/dispatch", "污泥五联单发运放行", needWrite, h.t41SludgeDispatch)
	bizR(g, "POST", "/sludge-manifests/:id/receive", "污泥五联单签收回执", needWrite, h.t41SludgeReceive)
	bizR(g, "POST", "/sludge-manifests/:id/diff-approve", "污泥五联单偏差复核审批", needApprove, h.t41SludgeDiffApprove)
	bizR(g, "POST", "/sludge-manifests/:id/verify", "污泥五联单核销确认", needApprove, h.t41SludgeVerify)
	bizR(g, "POST", "/sludge-manifests/:id/archive", "污泥五联单归档闭环", needApprove, h.t41SludgeArchive)

	// 药剂有效含量折纯与四维对账
	bizR(g, "GET", "/chem-reconciles", "药剂四维对账列表", h.t41ChemReconcileList)
	bizR(g, "POST", "/chem-reconciles", "新建药剂四维对账", needWrite, h.t41ChemReconcileCreate)
	bizR(g, "PUT", "/chem-reconciles/:id", "更新药剂四维对账", needWrite, h.t41ChemReconcileUpdate)
	bizR(g, "POST", "/chem-reconciles/:id/confirm", "确认核销药剂对账", needApprove, h.t41ChemReconcileConfirm)

	// 危化品双人双锁领用
	bizR(g, "GET", "/dual-locks", "危化品双人双锁列表", h.t41DualLockList)
	bizR(g, "POST", "/dual-locks", "发起危化品双人双锁领用", needWrite, h.t41DualLockCreate)
	bizR(g, "POST", "/dual-locks/:id/co-lock", "危化品双人双锁复核放行", needApprove, h.t41DualLockCoLock)

	// 工单领料扣库与自动补货联动
	bizR(g, "GET", "/wo-picks", "工单领料扣库明细", h.t41WoPickList)
	bizR(g, "GET", "/wo-picks/options", "工单领料可选工单与物资", h.t41WoPickOptions)
	bizR(g, "POST", "/wo-picks", "工单领料扣库并自动补货", needWrite, h.t41WoPickCreate)
}

// ---------------------------------------------------------------- 工具函数

func t41SludgeRound2(v float64) float64 { return math.Round(v*100) / 100 }

func t41SludgeActorName(b *bizCtx) string {
	if s := strings.TrimSpace(b.User.Name); s != "" {
		return s
	}
	if s := strings.TrimSpace(b.User.Username); s != "" {
		return s
	}
	return fmt.Sprintf("用户#%d", b.sc.UserID)
}

func t41GenNo(prefix string) string {
	seq := atomic.AddUint32(&t41SludgeSeq, 1) % 1000
	return fmt.Sprintf("%s-%s-%03d", prefix, bizNow().Format("20060102150405"), seq)
}

func t41ChemSpecOf(code string) (t41ChemSpec, bool) {
	c := strings.ToUpper(strings.TrimSpace(code))
	for _, s := range t41ChemCatalog {
		if s.Code == c {
			return s, true
		}
	}
	return t41ChemSpec{}, false
}

func t41CalcSludgeWeights(gross, tare, moisturePct float64) (netKg, dryKg float64, err error) {
	if gross <= 0 || tare < 0 || gross <= tare {
		return 0, 0, errors.New("毛重必须大于皮重且为正数")
	}
	if moisturePct < 0 || moisturePct > 100 {
		return 0, 0, errors.New("含水率必须在 0% 至 100% 之间")
	}
	netKg = t41SludgeRound2(gross - tare)
	dryKg = t41SludgeRound2(netKg * (1.0 - moisturePct/100.0))
	return netKg, dryKg, nil
}

func t41CalcSludgeDiffPct(outNet, receipt float64) (float64, error) {
	if outNet <= 0 {
		return 0, errors.New("出厂净重必须大于 0")
	}
	if receipt <= 0 {
		return 0, errors.New("签收回执净重必须大于 0")
	}
	return t41SludgeRound2(math.Abs(receipt-outNet) / outNet * 100.0), nil
}

func t41DecorateSludge(m *T41SludgeManifest, names map[uint]string) {
	m.PlantName = names[m.PlantID]
	m.SludgeTypeName = t41SludgeTypes[m.SludgeType]
	if m.SludgeTypeName == "" {
		m.SludgeTypeName = m.SludgeType
	}
	m.StatusName = t41SludgeStatusNames[m.Status]
	if m.StatusName == "" {
		m.StatusName = m.Status
	}
	m.DiffAlert = m.DiffPct != nil && *m.DiffPct > t41SludgeDiffThresholdPct
	m.DiffApproved = strings.TrimSpace(m.DiffApprovedBy) != "" && strings.TrimSpace(m.DiffReason) != ""
}

func t41DecorateReconcile(r *T41ChemReconcile, names map[uint]string) {
	r.PlantName = names[r.PlantID]
	r.StatusName = t41ReconcileStatusNames[r.Status]
	if r.StatusName == "" {
		r.StatusName = r.Status
	}
	r.VarianceWarn = r.VariancePct != nil && math.Abs(*r.VariancePct) > t41ChemVarianceWarnPct
}

func t41DecorateDualLock(d *T41ChemDualLock, names map[uint]string) {
	d.PlantName = names[d.PlantID]
	d.StatusName = t41DualLockStatusNames[d.Status]
	if d.StatusName == "" {
		d.StatusName = d.Status
	}
}

func t41PlantNamesMap(h *H, ids []uint) map[uint]string {
	if len(ids) == 0 {
		return map[uint]string{}
	}
	var ps []model.Plant
	h.DB.Where("id IN ?", ids).Find(&ps)
	out := make(map[uint]string, len(ps))
	for _, p := range ps {
		if strings.TrimSpace(p.ShortName) != "" {
			out[p.ID] = p.ShortName
		} else {
			out[p.ID] = p.Name
		}
	}
	return out
}

func t41ParsePlantID(v string) (uint, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || id <= 0 {
		return 0, false
	}
	return uint(id), true
}

type t41BizError struct {
	Code int
	Msg  string
}

func (e t41BizError) Error() string { return e.Msg }

// ---------------------------------------------------------------- 模块一：污泥五联单

func (h *H) t41SludgeList(c *gin.Context) {
	b := bizGet(c)
	if len(b.sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T41SludgeManifest{}, "total": 0, "stats": gin.H{}})
		return
	}
	q := h.DB.Model(&T41SludgeManifest{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, ok := t41ParsePlantID(pidStr)
		if !ok || !bizHasPlant(b.sc, pid) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if tp := strings.TrimSpace(c.Query("sludgeType")); tp != "" {
		q = q.Where("sludge_type = ?", tp)
	}
	if c.Query("alertOnly") == "1" {
		q = q.Where("diff_pct IS NOT NULL AND diff_pct > ?", t41SludgeDiffThresholdPct)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(manifest_no LIKE ? OR carrier_plate LIKE ? OR gps_track_no LIKE ? OR dest_unit LIKE ?)", lk, lk, lk, lk)
	}

	// 统计口径基于当前厂站筛选范围（不受分页限制）
	baseStat := h.DB.Model(&T41SludgeManifest{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		if pid, ok := t41ParsePlantID(pidStr); ok {
			baseStat = baseStat.Where("plant_id = ?", pid)
		}
	}
	var allCount, inTransitCount, pendingVerifyCount, diffAlertCount, archivedCount int64
	baseStat.Session(&gorm.Session{}).Count(&allCount)
	baseStat.Session(&gorm.Session{}).Where("status IN ?", []string{"created", "dispatched"}).Count(&inTransitCount)
	baseStat.Session(&gorm.Session{}).Where("status IN ?", []string{"received", "verified"}).Count(&pendingVerifyCount)
	baseStat.Session(&gorm.Session{}).Where("diff_pct IS NOT NULL AND diff_pct > ?", t41SludgeDiffThresholdPct).Count(&diffAlertCount)
	baseStat.Session(&gorm.Session{}).Where("status = ?", "archived").Count(&archivedCount)
	var sumAgg struct {
		TotalNetKg float64
		TotalDryKg float64
	}
	baseStat.Session(&gorm.Session{}).Select("COALESCE(SUM(out_net_weight_kg),0) AS total_net_kg, COALESCE(SUM(dry_solids_kg),0) AS total_dry_kg").Scan(&sumAgg)

	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	p, s := bizPageArgs(c)
	var list []T41SludgeManifest
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := t41PlantNamesMap(h, b.sc.PlantIDs)
	for i := range list {
		t41DecorateSludge(&list[i], names)
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"stats": gin.H{
			"total":         allCount,
			"inTransit":     inTransitCount,
			"pendingVerify": pendingVerifyCount,
			"diffAlert":     diffAlertCount,
			"archived":      archivedCount,
			"totalNetKg":    t41SludgeRound2(sumAgg.TotalNetKg),
			"totalDryKg":    t41SludgeRound2(sumAgg.TotalDryKg),
			"diffThreshold": t41SludgeDiffThresholdPct,
		},
	})
}

func (h *H) t41SludgeCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID       uint    `json:"plantId"`
		SludgeType    string  `json:"sludgeType"`
		GrossWeightKg float64 `json:"grossWeightKg"`
		TareWeightKg  float64 `json:"tareWeightKg"`
		MoisturePct   float64 `json:"moisturePct"`
		CarrierPlate  string  `json:"carrierPlate"`
		GpsTrackNo    string  `json:"gpsTrackNo"`
		DestUnit      string  `json:"destUnit"`
		DestMethod    string  `json:"destMethod"`
		Remark        string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无可用厂站权限")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建五联单")
		return
	}
	if _, ok := t41SludgeTypes[in.SludgeType]; !ok {
		in.SludgeType = "dewatered"
	}
	netKg, dryKg, err := t41CalcSludgeWeights(in.GrossWeightKg, in.TareWeightKg, in.MoisturePct)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.CarrierPlate) == "" || strings.TrimSpace(in.DestUnit) == "" {
		resp.Fail(c, http.StatusBadRequest, "承运车牌号和接收处置单位必填")
		return
	}
	destMethod := strings.TrimSpace(in.DestMethod)
	if destMethod == "" {
		destMethod = t41SludgeTypes[in.SludgeType]
	}
	m := T41SludgeManifest{
		ManifestNo:     t41GenNo("SL"),
		PlantID:        in.PlantID,
		SludgeType:     in.SludgeType,
		GrossWeightKg:  t41SludgeRound2(in.GrossWeightKg),
		TareWeightKg:   t41SludgeRound2(in.TareWeightKg),
		OutNetWeightKg: netKg,
		MoisturePct:    t41SludgeRound2(in.MoisturePct),
		DrySolidsKg:    dryKg,
		CarrierPlate:   strings.TrimSpace(in.CarrierPlate),
		GpsTrackNo:     strings.TrimSpace(in.GpsTrackNo),
		DestUnit:       strings.TrimSpace(in.DestUnit),
		DestMethod:     destMethod,
		Status:         "created",
		Creator:        t41SludgeActorName(b),
		Remark:         strings.TrimSpace(in.Remark),
	}
	if err := h.DB.Create(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41SludgeFind(c *gin.Context, b *bizCtx) (T41SludgeManifest, bool) {
	var m T41SludgeManifest
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的五联单 ID")
		return m, false
	}
	if err := h.DB.First(&m, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "污泥五联单不存在")
		return m, false
	}
	if !bizHasPlant(b.sc, m.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站五联单")
		return m, false
	}
	return m, true
}

func (h *H) t41SludgeUpdate(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "已归档五联单不允许修改")
		return
	}
	var in struct {
		SludgeType    string  `json:"sludgeType"`
		GrossWeightKg float64 `json:"grossWeightKg"`
		TareWeightKg  float64 `json:"tareWeightKg"`
		MoisturePct   float64 `json:"moisturePct"`
		CarrierPlate  string  `json:"carrierPlate"`
		GpsTrackNo    string  `json:"gpsTrackNo"`
		DestUnit      string  `json:"destUnit"`
		DestMethod    string  `json:"destMethod"`
		Remark        string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	netKg, dryKg, err := t41CalcSludgeWeights(in.GrossWeightKg, in.TareWeightKg, in.MoisturePct)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if _, valid := t41SludgeTypes[in.SludgeType]; valid {
		m.SludgeType = in.SludgeType
	}
	if strings.TrimSpace(in.CarrierPlate) != "" {
		m.CarrierPlate = strings.TrimSpace(in.CarrierPlate)
	}
	if strings.TrimSpace(in.DestUnit) != "" {
		m.DestUnit = strings.TrimSpace(in.DestUnit)
	}
	if strings.TrimSpace(in.DestMethod) != "" {
		m.DestMethod = strings.TrimSpace(in.DestMethod)
	}
	m.GpsTrackNo = strings.TrimSpace(in.GpsTrackNo)
	m.Remark = strings.TrimSpace(in.Remark)
	m.GrossWeightKg = t41SludgeRound2(in.GrossWeightKg)
	m.TareWeightKg = t41SludgeRound2(in.TareWeightKg)
	m.OutNetWeightKg = netKg
	m.MoisturePct = t41SludgeRound2(in.MoisturePct)
	m.DrySolidsKg = dryKg

	// 若已录入回执，同步重算偏差率并在超出红线时重置旧复核
	if m.ReceiptWeightKg != nil {
		dp, e := t41CalcSludgeDiffPct(m.OutNetWeightKg, *m.ReceiptWeightKg)
		if e == nil {
			m.DiffPct = &dp
			if dp > t41SludgeDiffThresholdPct {
				m.DiffApprovedBy = ""
				m.DiffApprovedAt = nil
			}
		}
	}
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41SludgeDispatch(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.Status != "created" {
		resp.Fail(c, http.StatusBadRequest, "仅已过磅建单状态的五联单可执行发运放行")
		return
	}
	var in struct {
		CarrierPlate string `json:"carrierPlate"`
		GpsTrackNo   string `json:"gpsTrackNo"`
	}
	_ = c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.CarrierPlate) != "" {
		m.CarrierPlate = strings.TrimSpace(in.CarrierPlate)
	}
	if strings.TrimSpace(in.GpsTrackNo) != "" {
		m.GpsTrackNo = strings.TrimSpace(in.GpsTrackNo)
	}
	if strings.TrimSpace(m.GpsTrackNo) == "" {
		m.GpsTrackNo = t41GenNo("GPS")
	}
	now := bizNow()
	m.Status = "dispatched"
	m.Dispatcher = t41SludgeActorName(b)
	m.OutAt = &now
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41SludgeReceive(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.Status != "dispatched" && m.Status != "created" && m.Status != "received" {
		resp.Fail(c, http.StatusBadRequest, "当前状态不允许录入处置场签收回执")
		return
	}
	var in struct {
		ReceiptWeightKg float64 `json:"receiptWeightKg"`
		Remark          string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请填写有效的签收回执净重")
		return
	}
	diffPct, err := t41CalcSludgeDiffPct(m.OutNetWeightKg, in.ReceiptWeightKg)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	now := bizNow()
	rcpt := t41SludgeRound2(in.ReceiptWeightKg)
	m.ReceiptWeightKg = &rcpt
	m.DiffPct = &diffPct
	m.InAt = &now
	if m.OutAt == nil {
		m.OutAt = &now
	}
	if m.Dispatcher == "" {
		m.Dispatcher = t41SludgeActorName(b)
	}
	if strings.TrimSpace(in.Remark) != "" {
		m.Remark = strings.TrimSpace(in.Remark)
	}
	m.Status = "received"
	// 回执更新后，若偏差超标则清空先前复核审批，强制重新复核
	if diffPct > t41SludgeDiffThresholdPct {
		m.DiffApprovedBy = ""
		m.DiffApprovedAt = nil
	}
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41SludgeDiffApprove(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.ReceiptWeightKg == nil || m.DiffPct == nil {
		resp.Fail(c, http.StatusBadRequest, "尚未录入处置场签收回执，无需或不可进行偏差复核")
		return
	}
	if m.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "该五联单已归档，无需重复复核")
		return
	}
	var in struct {
		DiffReason string `json:"diffReason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.DiffReason) == "" {
		resp.Fail(c, http.StatusBadRequest, "异常偏差复核必须填写合规的差异说明原因")
		return
	}
	now := bizNow()
	m.DiffReason = strings.TrimSpace(in.DiffReason)
	m.DiffApprovedBy = t41SludgeActorName(b)
	m.DiffApprovedAt = &now
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41CheckSludgeDiffGate(m *T41SludgeManifest, diffReason string, diffConfirmed bool, actor string) error {
	if m.ReceiptWeightKg == nil {
		return errors.New("未录入处置场签收回执净重，禁止核销或归档")
	}
	diffPct, err := t41CalcSludgeDiffPct(m.OutNetWeightKg, *m.ReceiptWeightKg)
	if err != nil {
		return err
	}
	m.DiffPct = &diffPct
	if diffPct <= t41SludgeDiffThresholdPct {
		return nil
	}
	// 偏差超过 3% 硬门禁：必须已完成异常复核审批，或在本次请求中同时提供合规复核说明与复核确认
	if strings.TrimSpace(m.DiffApprovedBy) != "" && strings.TrimSpace(m.DiffReason) != "" {
		return nil
	}
	if diffConfirmed && strings.TrimSpace(diffReason) != "" {
		now := bizNow()
		m.DiffReason = strings.TrimSpace(diffReason)
		m.DiffApprovedBy = actor
		m.DiffApprovedAt = &now
		return nil
	}
	return fmt.Errorf("三段平衡偏差 %.2f%% 超过 %.1f%% 红线，禁止直接核销归档，请先完成异常复核审批", diffPct, t41SludgeDiffThresholdPct)
}

func (h *H) t41SludgeVerify(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.Status != "received" {
		resp.Fail(c, http.StatusBadRequest, "仅已签收待核销状态的五联单可执行核销确认")
		return
	}
	var in struct {
		DiffReason    string `json:"diffReason"`
		DiffConfirmed bool   `json:"diffConfirmed"`
	}
	_ = c.ShouldBindJSON(&in)
	actor := t41SludgeActorName(b)
	if err := h.t41CheckSludgeDiffGate(&m, in.DiffReason, in.DiffConfirmed, actor); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	m.Status = "verified"
	m.Verifier = actor
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

func (h *H) t41SludgeArchive(c *gin.Context) {
	b := bizGet(c)
	m, ok := h.t41SludgeFind(c, b)
	if !ok {
		return
	}
	if m.Status != "verified" && m.Status != "received" {
		resp.Fail(c, http.StatusBadRequest, "仅已签收或已核销状态的五联单可执行归档")
		return
	}
	var in struct {
		DiffReason    string `json:"diffReason"`
		DiffConfirmed bool   `json:"diffConfirmed"`
	}
	_ = c.ShouldBindJSON(&in)
	actor := t41SludgeActorName(b)
	if err := h.t41CheckSludgeDiffGate(&m, in.DiffReason, in.DiffConfirmed, actor); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if m.Verifier == "" {
		m.Verifier = actor
	}
	m.Status = "archived"
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateSludge(&m, t41PlantNamesMap(h, []uint{m.PlantID}))
	resp.OK(c, m)
}

// ---------------------------------------------------------------- 模块二：药剂有效含量折纯与四维对账

func t41ComputeReconcile(beginKg, inKg, endKg, purityPct float64, scadaKg *float64) (bookUsed, pureUsed float64, varPct *float64, err error) {
	if beginKg < 0 || inKg < 0 || endKg < 0 {
		return 0, 0, nil, errors.New("期初、入库、期末库存不能为负数")
	}
	if purityPct <= 0 || purityPct > 100 {
		return 0, 0, nil, errors.New("药剂有效成分含量必须在 0% 至 100% 之间")
	}
	bookUsed = t41SludgeRound2(beginKg + inKg - endKg)
	if bookUsed < 0 {
		return 0, 0, nil, errors.New("账面实耗（期初+入库-期末）不能为负数，请核对盘点数据")
	}
	pureUsed = t41SludgeRound2(bookUsed * purityPct / 100.0)
	if scadaKg != nil {
		if *scadaKg < 0 {
			return 0, 0, nil, errors.New("SCADA 计量消耗不能为负数")
		}
		if *scadaKg > 0 {
			vp := t41SludgeRound2((bookUsed - *scadaKg) / *scadaKg * 100.0)
			varPct = &vp
		}
	}
	return bookUsed, pureUsed, varPct, nil
}

func (h *H) t41ChemReconcileList(c *gin.Context) {
	b := bizGet(c)
	if len(b.sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T41ChemReconcile{}, "total": 0, "stats": gin.H{}, "chemCatalog": t41ChemCatalog})
		return
	}
	q := h.DB.Model(&T41ChemReconcile{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, ok := t41ParsePlantID(pidStr)
		if !ok || !bizHasPlant(b.sc, pid) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站药剂对账")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	if cc := strings.ToUpper(strings.TrimSpace(c.Query("chemCode"))); cc != "" {
		q = q.Where("chem_code = ?", cc)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}

	var total, reconciledCount, draftCount, varianceWarnCount int64
	q.Session(&gorm.Session{}).Count(&total)
	q.Session(&gorm.Session{}).Where("status = ?", "reconciled").Count(&reconciledCount)
	q.Session(&gorm.Session{}).Where("status = ?", "draft").Count(&draftCount)
	q.Session(&gorm.Session{}).Where("variance_pct IS NOT NULL AND ABS(variance_pct) > ?", t41ChemVarianceWarnPct).Count(&varianceWarnCount)
	var agg struct {
		TotalBookKg float64
		TotalPureKg float64
	}
	q.Session(&gorm.Session{}).Select("COALESCE(SUM(book_used_kg),0) AS total_book_kg, COALESCE(SUM(pure_used_kg),0) AS total_pure_kg").Scan(&agg)

	p, s := bizPageArgs(c)
	var list []T41ChemReconcile
	q.Order("period_month desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := t41PlantNamesMap(h, b.sc.PlantIDs)
	for i := range list {
		t41DecorateReconcile(&list[i], names)
	}
	resp.OK(c, gin.H{
		"list":        list,
		"total":       total,
		"chemCatalog": t41ChemCatalog,
		"stats": gin.H{
			"total":        total,
			"reconciled":   reconciledCount,
			"draft":        draftCount,
			"varianceWarn": varianceWarnCount,
			"totalBookKg":  t41SludgeRound2(agg.TotalBookKg),
			"totalPureKg":  t41SludgeRound2(agg.TotalPureKg),
		},
	})
}

func (h *H) t41ChemReconcileCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID      uint     `json:"plantId"`
		PeriodMonth  string   `json:"periodMonth"`
		ChemCode     string   `json:"chemCode"`
		ChemName     string   `json:"chemName"`
		PurityPct    float64  `json:"purityPct"`
		BeginStockKg float64  `json:"beginStockKg"`
		InStockKg    float64  `json:"inStockKg"`
		EndStockKg   float64  `json:"endStockKg"`
		ScadaMeterKg *float64 `json:"scadaMeterKg"`
		Conclusion   string   `json:"conclusion"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无可用厂站权限")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建药剂对账")
		return
	}
	spec, ok := t41ChemSpecOf(in.ChemCode)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "药剂编码仅支持 PAC / PAM / SODIUM_ACETATE / NAOCL")
		return
	}
	pm := strings.TrimSpace(in.PeriodMonth)
	if pm == "" {
		pm = bizNow().Format("2006-01")
	}
	purity := in.PurityPct
	if purity <= 0 {
		purity = spec.DefaultPurityPct
	}
	chemName := strings.TrimSpace(in.ChemName)
	if chemName == "" {
		chemName = spec.Name
	}
	bookUsed, pureUsed, varPct, err := t41ComputeReconcile(in.BeginStockKg, in.InStockKg, in.EndStockKg, purity, in.ScadaMeterKg)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	var scadaVal *float64
	if in.ScadaMeterKg != nil {
		v := t41SludgeRound2(*in.ScadaMeterKg)
		scadaVal = &v
	}
	rec := T41ChemReconcile{
		PlantID:      in.PlantID,
		PeriodMonth:  pm,
		ChemCode:     spec.Code,
		ChemName:     chemName,
		PurityPct:    t41SludgeRound2(purity),
		BeginStockKg: t41SludgeRound2(in.BeginStockKg),
		InStockKg:    t41SludgeRound2(in.InStockKg),
		EndStockKg:   t41SludgeRound2(in.EndStockKg),
		BookUsedKg:   bookUsed,
		PureUsedKg:   pureUsed,
		ScadaMeterKg: scadaVal,
		VariancePct:  varPct,
		Conclusion:   strings.TrimSpace(in.Conclusion),
		Status:       "draft",
		Creator:      t41SludgeActorName(b),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateReconcile(&rec, t41PlantNamesMap(h, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t41ChemReconcileUpdate(c *gin.Context) {
	b := bizGet(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的对账单 ID")
		return
	}
	var rec T41ChemReconcile
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "药剂对账记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权修改该厂站药剂对账")
		return
	}
	if rec.Status == "reconciled" {
		resp.Fail(c, http.StatusBadRequest, "已核销确认的药剂对账单不允许修改")
		return
	}
	var in struct {
		PurityPct    float64  `json:"purityPct"`
		BeginStockKg float64  `json:"beginStockKg"`
		InStockKg    float64  `json:"inStockKg"`
		EndStockKg   float64  `json:"endStockKg"`
		ScadaMeterKg *float64 `json:"scadaMeterKg"`
		Conclusion   string   `json:"conclusion"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	purity := in.PurityPct
	if purity <= 0 {
		purity = rec.PurityPct
	}
	bookUsed, pureUsed, varPct, err := t41ComputeReconcile(in.BeginStockKg, in.InStockKg, in.EndStockKg, purity, in.ScadaMeterKg)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rec.PurityPct = t41SludgeRound2(purity)
	rec.BeginStockKg = t41SludgeRound2(in.BeginStockKg)
	rec.InStockKg = t41SludgeRound2(in.InStockKg)
	rec.EndStockKg = t41SludgeRound2(in.EndStockKg)
	rec.BookUsedKg = bookUsed
	rec.PureUsedKg = pureUsed
	if in.ScadaMeterKg != nil {
		v := t41SludgeRound2(*in.ScadaMeterKg)
		rec.ScadaMeterKg = &v
	} else {
		rec.ScadaMeterKg = nil
	}
	rec.VariancePct = varPct
	rec.Conclusion = strings.TrimSpace(in.Conclusion)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateReconcile(&rec, t41PlantNamesMap(h, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t41ChemReconcileConfirm(c *gin.Context) {
	b := bizGet(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的对账单 ID")
		return
	}
	var rec T41ChemReconcile
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "药剂对账记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权核销该厂站药剂对账")
		return
	}
	if rec.Status == "reconciled" {
		resp.Fail(c, http.StatusBadRequest, "该记录已完成核销")
		return
	}
	var in struct {
		Conclusion string `json:"conclusion"`
	}
	_ = c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Conclusion) != "" {
		rec.Conclusion = strings.TrimSpace(in.Conclusion)
	}
	if rec.VariancePct != nil && math.Abs(*rec.VariancePct) > t41ChemVarianceWarnPct && strings.TrimSpace(rec.Conclusion) == "" {
		resp.Fail(c, http.StatusBadRequest, "账实偏差超过 5%，核销确认时必须填写差异核查结论")
		return
	}
	rec.Status = "reconciled"
	rec.Reconciler = t41SludgeActorName(b)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateReconcile(&rec, t41PlantNamesMap(h, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 模块三：危化品双人双锁领用

func (h *H) t41DualLockList(c *gin.Context) {
	b := bizGet(c)
	if len(b.sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T41ChemDualLock{}, "total": 0, "stats": gin.H{}})
		return
	}
	q := h.DB.Model(&T41ChemDualLock{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, ok := t41ParsePlantID(pidStr)
		if !ok || !bizHasPlant(b.sc, pid) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站危化品双锁台账")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(lock_no LIKE ? OR chem_name LIKE ? OR material_name LIKE ? OR applicant LIKE ? OR co_locker LIKE ?)", lk, lk, lk, lk, lk)
	}

	var total, pendingCount, issuedCount, rejectedCount int64
	q.Session(&gorm.Session{}).Count(&total)
	q.Session(&gorm.Session{}).Where("status = ?", "pending_lock").Count(&pendingCount)
	q.Session(&gorm.Session{}).Where("status = ?", "issued").Count(&issuedCount)
	q.Session(&gorm.Session{}).Where("status = ?", "rejected").Count(&rejectedCount)
	var issuedQty float64
	q.Session(&gorm.Session{}).Where("status = ?", "issued").Select("COALESCE(SUM(quantity_kg),0)").Scan(&issuedQty)

	p, s := bizPageArgs(c)
	var list []T41ChemDualLock
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := t41PlantNamesMap(h, b.sc.PlantIDs)
	for i := range list {
		t41DecorateDualLock(&list[i], names)
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"stats": gin.H{
			"total":       total,
			"pending":     pendingCount,
			"issued":      issuedCount,
			"rejected":    rejectedCount,
			"issuedQtyKg": t41SludgeRound2(issuedQty),
		},
	})
}

func (h *H) t41DualLockCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		MaterialID   uint    `json:"materialId"`
		MaterialName string  `json:"materialName"`
		ChemName     string  `json:"chemName"`
		QuantityKg   float64 `json:"quantityKg"`
		Purpose      string  `json:"purpose"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.QuantityKg <= 0 {
		resp.Fail(c, http.StatusBadRequest, "领用数量必须大于 0")
		return
	}
	if strings.TrimSpace(in.Purpose) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写危化品领用用途")
		return
	}
	if in.MaterialID > 0 {
		var mat BizMaterial
		if err := h.DB.First(&mat, in.MaterialID).Error; err != nil {
			resp.Fail(c, http.StatusBadRequest, "所选关联物资不存在")
			return
		}
		if in.PlantID == 0 {
			in.PlantID = mat.PlantID
		} else if mat.PlantID != in.PlantID {
			resp.Fail(c, http.StatusBadRequest, "关联物资与所选厂站不匹配")
			return
		}
		if strings.TrimSpace(in.MaterialName) == "" {
			in.MaterialName = mat.Name
		}
		if strings.TrimSpace(in.ChemName) == "" {
			in.ChemName = mat.Name
		}
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无可用厂站权限")
			return
		}
		in.PlantID = pid
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站发起危化品领用")
		return
	}
	chemName := strings.TrimSpace(in.ChemName)
	if chemName == "" {
		resp.Fail(c, http.StatusBadRequest, "危化品名称必填")
		return
	}
	matName := strings.TrimSpace(in.MaterialName)
	if matName == "" {
		matName = chemName
	}
	rec := T41ChemDualLock{
		LockNo:       t41GenNo("DL"),
		PlantID:      in.PlantID,
		MaterialID:   in.MaterialID,
		MaterialName: matName,
		ChemName:     chemName,
		QuantityKg:   t41SludgeRound2(in.QuantityKg),
		Purpose:      strings.TrimSpace(in.Purpose),
		ApplicantID:  b.sc.UserID,
		Applicant:    t41SludgeActorName(b),
		Status:       "pending_lock",
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateDualLock(&rec, t41PlantNamesMap(h, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t41DualLockCoLock(c *gin.Context) {
	b := bizGet(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的双锁记录 ID")
		return
	}
	var rec T41ChemDualLock
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "危化品双人双锁记录不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权复核该厂站危化品记录")
		return
	}
	if rec.Status != "pending_lock" {
		resp.Fail(c, http.StatusBadRequest, "仅待双锁复核状态的申请可操作")
		return
	}
	var in struct {
		Action       string `json:"action"` // issue|reject
		RejectReason string `json:"rejectReason"`
	}
	_ = c.ShouldBindJSON(&in)
	act := strings.ToLower(strings.TrimSpace(in.Action))
	if act == "" {
		act = "issue"
	}
	if act != "issue" && act != "reject" {
		resp.Fail(c, http.StatusBadRequest, "操作类型仅支持 issue（放行）或 reject（驳回）")
		return
	}
	actor := t41SludgeActorName(b)

	// 危化品双人双锁硬门禁：复核放行人不得与申领人为同一人
	if act == "issue" {
		sameUID := rec.ApplicantID > 0 && b.sc.UserID > 0 && rec.ApplicantID == b.sc.UserID
		sameName := strings.TrimSpace(rec.Applicant) != "" && strings.EqualFold(strings.TrimSpace(rec.Applicant), strings.TrimSpace(actor))
		if sameUID || sameName {
			resp.Fail(c, http.StatusBadRequest, "危化品双人双锁硬门禁拦截：复核放行人不得与申领人为同一人")
			return
		}
		now := bizNow()
		rec.CoLockerID = b.sc.UserID
		rec.CoLocker = actor
		rec.Status = "issued"
		rec.IssuedAt = &now
	} else {
		reason := strings.TrimSpace(in.RejectReason)
		if reason == "" {
			resp.Fail(c, http.StatusBadRequest, "驳回时必须填写驳回原因")
			return
		}
		rec.CoLockerID = b.sc.UserID
		rec.CoLocker = actor
		rec.RejectReason = reason
		rec.Status = "rejected"
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	t41DecorateDualLock(&rec, t41PlantNamesMap(h, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 模块四：工单领料扣库与自动补货联动

func (h *H) t41WoPickList(c *gin.Context) {
	b := bizGet(c)
	if len(b.sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T41WoMaterialPick{}, "total": 0, "stats": gin.H{}})
		return
	}
	q := h.DB.Model(&T41WoMaterialPick{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, ok := t41ParsePlantID(pidStr)
		if !ok || !bizHasPlant(b.sc, pid) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站领料明细")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if wid := strings.TrimSpace(c.Query("workOrderId")); wid != "" {
		q = q.Where("work_order_id = ?", wid)
	}
	if mid := strings.TrimSpace(c.Query("materialId")); mid != "" {
		q = q.Where("material_id = ?", mid)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(pick_no LIKE ? OR work_order_code LIKE ? OR material_name LIKE ? OR purchase_req_code LIKE ? OR picker LIKE ?)", lk, lk, lk, lk, lk)
	}

	var total, autoPrCount int64
	q.Session(&gorm.Session{}).Count(&total)
	q.Session(&gorm.Session{}).Where("purchase_req_id > 0").Count(&autoPrCount)
	var lowStockMatCount int64
	matQ := h.DB.Model(&BizMaterial{}).Where("plant_id IN ? AND safe_stock > 0 AND stock < safe_stock", b.sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		if pid, ok := t41ParsePlantID(pidStr); ok {
			matQ = matQ.Where("plant_id = ?", pid)
		}
	}
	matQ.Count(&lowStockMatCount)

	p, s := bizPageArgs(c)
	var list []T41WoMaterialPick
	q.Order("picked_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := t41PlantNamesMap(h, b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"stats": gin.H{
			"total":       total,
			"autoPrCount": autoPrCount,
			"lowStockMat": lowStockMatCount,
		},
	})
}

func (h *H) t41WoPickOptions(c *gin.Context) {
	b := bizGet(c)
	if len(b.sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"workOrders": []model.WorkOrder{}, "materials": []BizMaterial{}})
		return
	}
	plantIDs := b.sc.PlantIDs
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, ok := t41ParsePlantID(pidStr)
		if !ok || !bizHasPlant(b.sc, pid) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站选项")
			return
		}
		plantIDs = []uint{pid}
	}
	names := t41PlantNamesMap(h, plantIDs)
	var wos []model.WorkOrder
	h.DB.Where("plant_id IN ?", plantIDs).Order("created_at desc, id desc").Limit(100).Find(&wos)
	for i := range wos {
		wos[i].PlantName = names[wos[i].PlantID]
	}
	var mats []BizMaterial
	h.DB.Where("plant_id IN ?", plantIDs).Order("CASE WHEN stock < safe_stock THEN 0 ELSE 1 END, plant_id, id").Limit(200).Find(&mats)
	for i := range mats {
		mats[i].PlantName = names[mats[i].PlantID]
		mats[i].Warn = mats[i].SafeStock > 0 && mats[i].Stock < mats[i].SafeStock
	}
	resp.OK(c, gin.H{"workOrders": wos, "materials": mats})
}

func (h *H) t41WoPickCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		WorkOrderID uint    `json:"workOrderId"`
		MaterialID  uint    `json:"materialId"`
		Qty         float64 `json:"qty"`
		Remark      string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.WorkOrderID == 0 || in.MaterialID == 0 || in.Qty <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择工单与物资，且领料数量必须大于 0")
		return
	}

	actor := t41SludgeActorName(b)
	qty := t41SludgeRound2(in.Qty)
	var (
		pick                T41WoMaterialPick
		txn                 BizMaterialTxn
		lowStock            bool
		purchaseAutoCreated bool
	)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var wo model.WorkOrder
		if err := tx.First(&wo, in.WorkOrderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return t41BizError{Code: http.StatusNotFound, Msg: "关联工单不存在"}
			}
			return err
		}
		if !bizHasPlant(b.sc, wo.PlantID) {
			return t41BizError{Code: http.StatusForbidden, Msg: "无权对该厂站工单领料"}
		}

		var mat BizMaterial
		matQuery := tx
		if tx.Dialector.Name() != "sqlite" {
			matQuery = matQuery.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := matQuery.First(&mat, in.MaterialID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return t41BizError{Code: http.StatusNotFound, Msg: "领用物资不存在"}
			}
			return err
		}
		if !bizHasPlant(b.sc, mat.PlantID) {
			return t41BizError{Code: http.StatusForbidden, Msg: "无权领用该厂站物资"}
		}
		if mat.PlantID != wo.PlantID {
			return t41BizError{Code: http.StatusBadRequest, Msg: "工单与领用物资必须属于同一厂站"}
		}
		if mat.Stock < qty {
			return t41BizError{
				Code: http.StatusBadRequest,
				Msg:  fmt.Sprintf("库存不足：「%s」当前库存 %g %s，小于本次领用数量 %g %s", mat.Name, mat.Stock, mat.Unit, qty, mat.Unit),
			}
		}

		// 原子条件扣减库存
		res := tx.Model(&BizMaterial{}).
			Where("id = ? AND stock >= ?", mat.ID, qty).
			Update("stock", gorm.Expr("stock - ?", qty))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t41BizError{
				Code: http.StatusBadRequest,
				Msg:  fmt.Sprintf("库存不足：「%s」并发扣减后余量不足", mat.Name),
			}
		}
		var updatedMat BizMaterial
		if err := tx.Select("id, stock").First(&updatedMat, mat.ID).Error; err != nil {
			return err
		}
		stockAfter := t41SludgeRound2(updatedMat.Stock)

		// 写入真实 BizMaterialTxn 出库流水
		purpose := fmt.Sprintf("工单领料 %s %s", wo.Code, wo.Title)
		if rm := strings.TrimSpace(in.Remark); rm != "" {
			purpose = purpose + "（" + rm + "）"
		}
		if r := []rune(purpose); len(r) > 250 {
			purpose = string(r[:250])
		}
		txn = BizMaterialTxn{
			MaterialID: mat.ID,
			PlantID:    mat.PlantID,
			Name:       mat.Name,
			Unit:       mat.Unit,
			Kind:       "out",
			Qty:        qty,
			Price:      mat.Price,
			Amount:     t41SludgeRound2(qty * mat.Price),
			After:      stockAfter,
			Purpose:    purpose,
			OperatorID: b.sc.UserID,
			Operator:   actor,
		}
		if err := tx.Create(&txn).Error; err != nil {
			return err
		}

		// 扣减后低于安全库存：事务内自动幂等创建待审 BizPurchaseReq 采购草稿
		var prID uint
		var prCode string
		if mat.SafeStock > 0 && stockAfter < mat.SafeStock {
			lowStock = true
			var existPR BizPurchaseReq
			tx.Table("biz_purchase_reqs").
				Select("biz_purchase_reqs.*").
				Joins("JOIN biz_purchase_items ON biz_purchase_items.req_id = biz_purchase_reqs.id").
				Where("biz_purchase_reqs.plant_id = ? AND biz_purchase_reqs.status IN ? AND biz_purchase_items.material_id = ?",
					mat.PlantID, []string{"pending_region", "pending_group"}, mat.ID).
				Order("biz_purchase_reqs.id desc").
				Limit(1).
				Find(&existPR)
			if existPR.ID > 0 {
				prID = existPR.ID
				prCode = existPR.Code
			} else {
				replenishQty := math.Ceil(math.Max(mat.SafeStock*1.5-stockAfter, mat.SafeStock-stockAfter))
				if replenishQty < 1 {
					replenishQty = 1
				}
				amount := t41SludgeRound2(replenishQty * mat.Price)
				orgPath := wo.OrgPath
				if orgPath == "" {
					var o model.Org
					tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", mat.PlantID).Limit(1).Find(&o)
					orgPath = o.Path
				}
				newPR := BizPurchaseReq{
					Code:        fmt.Sprintf("PR%s%02d", bizNow().Format("060102150405"), atomic.AddUint32(&t41SludgeSeq, 1)%100),
					Title:       fmt.Sprintf("低库存自动补货：%s（工单 %s 触发）", mat.Name, wo.Code),
					PlantID:     mat.PlantID,
					OrgPath:     orgPath,
					Applicant:   actor,
					ApplicantID: b.sc.UserID,
					Amount:      amount,
					Reason: fmt.Sprintf("工单 %s 领料 %g %s 后库存降至 %g %s，低于安全库存 %g %s，系统自动生成待审补货采购单。",
						wo.Code, qty, mat.Unit, stockAfter, mat.Unit, mat.SafeStock, mat.Unit),
					Status: "pending_region",
				}
				if err := tx.Create(&newPR).Error; err != nil {
					return err
				}
				prItem := BizPurchaseItem{
					ReqID:      newPR.ID,
					MaterialID: mat.ID,
					Name:       mat.Name,
					Spec:       mat.Spec,
					Unit:       mat.Unit,
					Qty:        replenishQty,
					Price:      mat.Price,
					Amount:     amount,
				}
				if err := tx.Create(&prItem).Error; err != nil {
					return err
				}
				prID = newPR.ID
				prCode = newPR.Code
				purchaseAutoCreated = true
			}
		}

		pick = T41WoMaterialPick{
			PickNo:          t41GenNo("PK"),
			PlantID:         mat.PlantID,
			WorkOrderID:     wo.ID,
			WorkOrderCode:   wo.Code,
			WorkOrderTitle:  wo.Title,
			MaterialID:      mat.ID,
			MaterialName:    mat.Name,
			Qty:             qty,
			Unit:            mat.Unit,
			StockAfter:      stockAfter,
			SafeStock:       mat.SafeStock,
			Picker:          actor,
			TxnID:           txn.ID,
			PurchaseReqID:   prID,
			PurchaseReqCode: prCode,
			PickedAt:        bizNow(),
		}
		return tx.Create(&pick).Error
	})

	if err != nil {
		var be t41BizError
		if errors.As(err, &be) {
			resp.Fail(c, be.Code, be.Msg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	pick.PlantName = t41PlantNamesMap(h, []uint{pick.PlantID})[pick.PlantID]
	resp.OK(c, gin.H{
		"pick":                pick,
		"txn":                 txn,
		"stockAfter":          pick.StockAfter,
		"safeStock":           pick.SafeStock,
		"lowStock":            lowStock,
		"purchaseAutoCreated": purchaseAutoCreated,
		"purchaseReqId":       pick.PurchaseReqID,
		"purchaseReqCode":     pick.PurchaseReqCode,
	})
}

// ---------------------------------------------------------------- 幂等演示数据校准

// PolishT41SludgeChemDemoData 幂等写入 T41-04 污泥五联单、药剂四维对账与折纯、危化品双人双锁及工单领料示范单。
// 空库守卫：当库中无 plants 表或 plants 为 0 行时直接返回 nil，不执行任何写入。
func PolishT41SludgeChemDemoData(db *gorm.DB) error {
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
		&T41SludgeManifest{},
		&T41ChemReconcile{},
		&T41ChemDualLock{},
		&T41WoMaterialPick{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil || len(plants) == 0 {
		return err
	}
	p1 := plants[0]
	p2 := p1
	if len(plants) > 1 {
		p2 = plants[1]
	}

	now := bizNow()
	month := now.Format("2006-01")
	tOut1 := now.Add(-48 * time.Hour)
	tIn1 := now.Add(-45 * time.Hour)
	tOut2 := now.Add(-20 * time.Hour)
	tIn2 := now.Add(-17 * time.Hour)
	tOut3 := now.Add(-3 * time.Hour)
	rcpt1 := 19820.0
	diff1 := 0.90
	rcpt2 := 18120.0
	diff2 := 4.63

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 污泥五联单示范数据（含已归档、偏差超3%待复核、在途待签收、刚建单）
		manifests := []T41SludgeManifest{
			{
				ManifestNo:      "SL-DEMO-202612-001",
				PlantID:         p1.ID,
				SludgeType:      "dewatered",
				GrossWeightKg:   31500,
				TareWeightKg:    11500,
				OutNetWeightKg:  20000,
				MoisturePct:     78.5,
				DrySolidsKg:     4300,
				CarrierPlate:    "苏E·8821D",
				GpsTrackNo:      "GPS-202612-8801",
				DestUnit:        "苏州城东环保能源热电厂",
				DestMethod:      "协同焚烧发电",
				ReceiptWeightKg: &rcpt1,
				DiffPct:         &diff1,
				Status:          "archived",
				Creator:         "脱水班长陈涛",
				Dispatcher:      "门卫司磅员周亮",
				Verifier:        "运行主管李强",
				OutAt:           &tOut1,
				InAt:            &tIn1,
				Remark:          "三段平衡偏差 0.90%，合规归档。",
			},
			{
				ManifestNo:      "SL-DEMO-202612-002",
				PlantID:         p1.ID,
				SludgeType:      "incinerate",
				GrossWeightKg:   30200,
				TareWeightKg:    11200,
				OutNetWeightKg:  19000,
				MoisturePct:     60.0,
				DrySolidsKg:     7600,
				CarrierPlate:    "苏E·6639W",
				GpsTrackNo:      "GPS-202612-8802",
				DestUnit:        "吴江固废综合处置中心",
				DestMethod:      "干化焚烧处置",
				ReceiptWeightKg: &rcpt2,
				DiffPct:         &diff2,
				Status:          "received",
				Creator:         "脱水班长陈涛",
				Dispatcher:      "门卫司磅员周亮",
				OutAt:           &tOut2,
				InAt:            &tIn2,
				Remark:          "回执称重偏低 880 kg，偏差 4.63% 超 3% 红线，待异常复核审批。",
			},
			{
				ManifestNo:     "SL-DEMO-202612-003",
				PlantID:        p2.ID,
				SludgeType:     "compost",
				GrossWeightKg:  28600,
				TareWeightKg:   10600,
				OutNetWeightKg: 18000,
				MoisturePct:    79.0,
				DrySolidsKg:    3780,
				CarrierPlate:   "苏E·5190H",
				GpsTrackNo:     "GPS-202612-8803",
				DestUnit:       "太湖生态有机肥资源化基地",
				DestMethod:     "好氧发酵堆肥",
				Status:         "dispatched",
				Creator:        "运行班长赵敏",
				Dispatcher:     "门卫司磅员孙凯",
				OutAt:          &tOut3,
				Remark:         "车辆已离厂，GPS 联单轨迹监控中，待处置场签收。",
			},
			{
				ManifestNo:     "SL-DEMO-202612-004",
				PlantID:        p1.ID,
				SludgeType:     "dewatered",
				GrossWeightKg:  29400,
				TareWeightKg:   11400,
				OutNetWeightKg: 18000,
				MoisturePct:    80.0,
				DrySolidsKg:    3600,
				CarrierPlate:   "苏E·7312K",
				GpsTrackNo:     "GPS-202612-8804",
				DestUnit:       "苏州城东环保能源热电厂",
				DestMethod:     "脱水污泥外运",
				Status:         "created",
				Creator:        "脱水班长陈涛",
				Remark:         "已完成出厂地磅计量，待门岗核验放行。",
			},
		}
		for _, m := range manifests {
			var cnt int64
			if err := tx.Model(&T41SludgeManifest{}).Where("manifest_no = ?", m.ManifestNo).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&m).Error; err != nil {
					return err
				}
			}
		}

		// 2. 药剂有效含量折纯与四维对账样本（PAC / PAM / 乙酸钠 / 次氯酸钠）
		s1, v1 := 27950.0, 1.25
		s2, v2 := 705.0, 2.13
		s3, v3 := 20150.0, 7.20
		s4, v4 := 13280.0, 1.66
		reconciles := []T41ChemReconcile{
			{
				PlantID: p1.ID, PeriodMonth: month, ChemCode: "PAC", ChemName: "聚合氯化铝 PAC",
				PurityPct: 28, BeginStockKg: 18500, InStockKg: 24000, EndStockKg: 14200,
				BookUsedKg: 28300, PureUsedKg: 7924, ScadaMeterKg: &s1, VariancePct: &v1,
				Conclusion: "账实与 SCADA 计量偏差 +1.25%，在 ±5% 正常范围内。",
				Status:     "reconciled", Creator: "化验员林静", Reconciler: "工艺主管周峰",
			},
			{
				PlantID: p1.ID, PeriodMonth: month, ChemCode: "PAM", ChemName: "阳离子聚丙烯酰胺 PAM",
				PurityPct: 90, BeginStockKg: 680, InStockKg: 500, EndStockKg: 460,
				BookUsedKg: 720, PureUsedKg: 648, ScadaMeterKg: &s2, VariancePct: &v2,
				Conclusion: "脱水机投加稳定，有效折纯 648 kg，对账相符。",
				Status:     "reconciled", Creator: "化验员林静", Reconciler: "工艺主管周峰",
			},
			{
				PlantID: p1.ID, PeriodMonth: month, ChemCode: "SODIUM_ACETATE", ChemName: "乙酸钠（碳源）",
				PurityPct: 25, BeginStockKg: 15200, InStockKg: 18000, EndStockKg: 11600,
				BookUsedKg: 21600, PureUsedKg: 5400, ScadaMeterKg: &s3, VariancePct: &v3,
				Conclusion: "",
				Status:     "draft", Creator: "化验员林静",
			},
			{
				PlantID: p1.ID, PeriodMonth: month, ChemCode: "NAOCL", ChemName: "次氯酸钠",
				PurityPct: 10, BeginStockKg: 9600, InStockKg: 12000, EndStockKg: 8100,
				BookUsedKg: 13500, PureUsedKg: 1350, ScadaMeterKg: &s4, VariancePct: &v4,
				Conclusion: "消毒间余氯达标，有效氯折纯 1350 kg，核销无异常。",
				Status:     "reconciled", Creator: "化验员林静", Reconciler: "工艺主管周峰",
			},
		}
		for _, r := range reconciles {
			var cnt int64
			if err := tx.Model(&T41ChemReconcile{}).
				Where("plant_id = ? AND period_month = ? AND chem_code = ?", r.PlantID, r.PeriodMonth, r.ChemCode).
				Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 3. 危化品双人双锁示范记录
		issuedAt := now.Add(-12 * time.Hour)
		locks := []T41ChemDualLock{
			{
				LockNo:       "DL-DEMO-202612-001",
				PlantID:      p1.ID,
				MaterialName: "次氯酸钠（有效氯 10%）",
				ChemName:     "次氯酸钠",
				QuantityKg:   450,
				Purpose:      "消毒间 2# 加药储罐补液",
				Applicant:    "运行班长张伟",
				Status:       "pending_lock",
			},
			{
				LockNo:       "DL-DEMO-202612-002",
				PlantID:      p1.ID,
				MaterialName: "聚合氯化铝 PAC（液体）",
				ChemName:     "聚合氯化铝 PAC",
				QuantityKg:   1200,
				Purpose:      "深度处理除磷加药系统补药",
				Applicant:    "值班员李强",
				CoLocker:     "安全主管王明",
				Status:       "issued",
				IssuedAt:     &issuedAt,
			},
		}
		for _, dl := range locks {
			var cnt int64
			if err := tx.Model(&T41ChemDualLock{}).Where("lock_no = ?", dl.LockNo).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&dl).Error; err != nil {
					return err
				}
			}
		}

		// 4. 工单领料示范单
		var pickCnt int64
		if err := tx.Model(&T41WoMaterialPick{}).Where("pick_no = ?", "PK-DEMO-202612-001").Count(&pickCnt).Error; err != nil {
			return err
		}
		if pickCnt == 0 {
			demoPick := T41WoMaterialPick{
				PickNo:         "PK-DEMO-202612-001",
				PlantID:        p1.ID,
				WorkOrderCode:  "WO-DEMO-T41-001",
				WorkOrderTitle: "示范工单：粗格栅耙齿巡检更换",
				MaterialName:   "粗格栅耙齿（不锈钢 304）",
				Qty:            4,
				Unit:           "个",
				StockAfter:     26,
				SafeStock:      20,
				Picker:         "机修班长刘洋",
				PickedAt:       now.Add(-6 * time.Hour),
			}
			if tx.Migrator().HasTable(&model.WorkOrder{}) {
				var wo model.WorkOrder
				if tx.Where("plant_id = ?", p1.ID).Order("id").Limit(1).Find(&wo); wo.ID > 0 {
					demoPick.WorkOrderID = wo.ID
					demoPick.WorkOrderCode = wo.Code
					demoPick.WorkOrderTitle = wo.Title
				}
			}
			if tx.Migrator().HasTable(&BizMaterial{}) {
				var mat BizMaterial
				if tx.Where("plant_id = ?", p1.ID).Order("id").Limit(1).Find(&mat); mat.ID > 0 {
					demoPick.MaterialID = mat.ID
					demoPick.MaterialName = mat.Name
					demoPick.Unit = mat.Unit
					demoPick.StockAfter = mat.Stock
					demoPick.SafeStock = mat.SafeStock
				}
			}
			if err := tx.Create(&demoPick).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
