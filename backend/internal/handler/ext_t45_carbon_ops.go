package handler

// ============================================================================
// T45-02：水务双碳排放核算（直接+间接-绿电抵扣）、碳中和资产台账与技改 MRV 闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t45-carbon/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，严格执行 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限（跨厂 403）；
//   - 文件内所有非导出函数/变量/常量/辅助类型均以 t45Carbon 为前缀，杜绝包内命名冲突；
//   - 导出 PolishT45CarbonDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验；
//   - 跨表读取 T29b4MonthlyReport 与 T41ChemReconcile 前均先校验 HasTable，表缺失时优雅兜底。
// ============================================================================

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT45CarbonOps(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T45CarbonFactor 碳排放因子版本库
type T45CarbonFactor struct {
	model.Base
	FactorCode   string     `gorm:"size:48;index" json:"factorCode"`
	VersionTag   string     `gorm:"size:24" json:"versionTag"`
	Category     string     `gorm:"size:24;index" json:"category"` // grid_power|ch4_cod|n2o_tn|chem_pac|chem_pam|chem_carbon|chem_naocl
	Name         string     `gorm:"size:128" json:"name"`
	Value        float64    `json:"value"`
	Unit         string     `gorm:"size:32" json:"unit"`
	SourceDoc    string     `gorm:"size:128" json:"sourceDoc"`
	Status       string     `gorm:"size:16;index" json:"status"` // draft|locked|deprecated
	LockedBy     string     `gorm:"size:64" json:"lockedBy"`
	LockedAt     *time.Time `json:"lockedAt"`
	CategoryName string     `gorm:"-" json:"categoryName,omitempty"`
	StatusName   string     `gorm:"-" json:"statusName,omitempty"`
}

func (T45CarbonFactor) TableName() string { return "t45_carbon_factors" }

// T45CarbonInventory 厂站月度碳盘查核算单
type T45CarbonInventory struct {
	model.Base
	InvCode            string     `gorm:"size:48;uniqueIndex" json:"invCode"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	Month              string     `gorm:"size:7;index" json:"month"` // YYYY-MM
	InflowWanM3        float64    `json:"inflowWanM3"`
	PowerKwh           float64    `json:"powerKwh"`
	CodRemovedT        float64    `json:"codRemovedT"`
	TnRemovedT         float64    `json:"tnRemovedT"`
	PacKg              float64    `json:"pacKg"`
	PamKg              float64    `json:"pamKg"`
	CarbonKg           float64    `json:"carbonKg"`
	NaoclKg            float64    `json:"naoclKg"`
	DirectCh4Tco2e     float64    `json:"directCh4Tco2e"`
	DirectN2oTco2e     float64    `json:"directN2oTco2e"`
	IndirectPowerTco2e float64    `json:"indirectPowerTco2e"`
	IndirectChemTco2e  float64    `json:"indirectChemTco2e"`
	GrossTco2e         float64    `json:"grossTco2e"`
	GreenOffsetTco2e   float64    `json:"greenOffsetTco2e"`
	NetTco2e           float64    `json:"netTco2e"`
	IntensityKgPerM3   float64    `json:"intensityKgPerM3"`
	NeutralityPct      float64    `json:"neutralityPct"`
	FactorSnapshotJson string     `gorm:"type:text" json:"factorSnapshotJson"`
	Status             string     `gorm:"size:16;index" json:"status"` // draft|submitted|certified
	SubmittedBy        string     `gorm:"size:64" json:"submittedBy"`
	CertifiedBy        string     `gorm:"size:64" json:"certifiedBy"`
	CertifiedAt        *time.Time `json:"certifiedAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
}

func (T45CarbonInventory) TableName() string { return "t45_carbon_inventories" }

// T45GreenEnergyLedger 分布式光伏/沼气 CHP/水源热泵绿电核证抵扣台账
type T45GreenEnergyLedger struct {
	model.Base
	LedgerCode     string     `gorm:"size:48;uniqueIndex" json:"ledgerCode"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	Month          string     `gorm:"size:7;index" json:"month"`       // YYYY-MM
	SourceType     string     `gorm:"size:24;index" json:"sourceType"` // pv|biogas_chp|heat_pump
	InstalledKw    float64    `json:"installedKw"`
	GeneratedKwh   float64    `json:"generatedKwh"`
	MaxPossibleKwh float64    `json:"maxPossibleKwh"` // InstalledKw * 24 * 31
	AvoidedTco2e   float64    `json:"avoidedTco2e"`
	CertNo         string     `gorm:"size:64" json:"certNo"`
	Verified       bool       `json:"verified"`
	VerifiedBy     string     `gorm:"size:64" json:"verifiedBy"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
	Status         string     `gorm:"size:16;index" json:"status"` // draft|verified
	PlantName      string     `gorm:"-" json:"plantName,omitempty"`
	SourceTypeName string     `gorm:"-" json:"sourceTypeName,omitempty"`
	StatusName     string     `gorm:"-" json:"statusName,omitempty"`
}

func (T45GreenEnergyLedger) TableName() string { return "t45_green_energy_ledger" }

// T45EnergySavingProject 节能降碳技改项目与 MRV 核验台账
type T45EnergySavingProject struct {
	model.Base
	ProjCode              string     `gorm:"size:48;uniqueIndex" json:"projCode"`
	PlantID               uint       `gorm:"index" json:"plantId"`
	ProjName              string     `gorm:"size:128" json:"projName"`
	Category              string     `gorm:"size:32;index" json:"category"` // 精准曝气|高效磁悬浮风机|光伏扩建|泵组变频|热泵余热
	InvestWan             float64    `json:"investWan"`
	ExpectedSaveKwhYr     float64    `json:"expectedSaveKwhYr"`
	ExpectedReduceTco2eYr float64    `json:"expectedReduceTco2eYr"`
	ActualSaveKwhYr       float64    `json:"actualSaveKwhYr"`
	ActualReduceTco2eYr   float64    `json:"actualReduceTco2eYr"`
	MrvBasis              string     `gorm:"size:512" json:"mrvBasis"`
	Status                string     `gorm:"size:16;index" json:"status"` // planned|implementing|verifying|verified
	VerifiedBy            string     `gorm:"size:64" json:"verifiedBy"`
	VerifiedAt            *time.Time `json:"verifiedAt"`
	PlantName             string     `gorm:"-" json:"plantName,omitempty"`
	StatusName            string     `gorm:"-" json:"statusName,omitempty"`
}

func (T45EnergySavingProject) TableName() string { return "t45_energy_saving_projects" }

// ---------------------------------------------------------------- 常量与字典

const (
	t45CarbonDefaultGridFactor = 0.5703
	t45CarbonHoursPerMonthMax  = 24.0 * 31.0
)

var (
	t45CarbonSeq uint32

	t45CarbonRequiredFactorCats = []string{
		"grid_power",
		"ch4_cod",
		"n2o_tn",
		"chem_pac",
		"chem_pam",
		"chem_carbon",
		"chem_naocl",
	}

	t45CarbonFactorCatName = map[string]string{
		"grid_power":  "外购电网电力",
		"ch4_cod":     "生物处理甲烷(CH4/COD)",
		"n2o_tn":      "生物脱氮氧化亚氮(N2O/TN)",
		"chem_pac":    "絮凝剂 PAC",
		"chem_pam":    "助凝剂 PAM",
		"chem_carbon": "外加碳源(乙酸钠)",
		"chem_naocl":  "消毒剂次氯酸钠",
	}

	t45CarbonFactorStatusName = map[string]string{
		"draft":      "草稿待锁定",
		"locked":     "已锁定生效",
		"deprecated": "已废止归档",
	}

	t45CarbonInvStatusName = map[string]string{
		"draft":     "草稿待提交",
		"submitted": "已提交待签发",
		"certified": "已核证签发",
	}

	t45CarbonSourceTypeName = map[string]string{
		"pv":         "分布式光伏",
		"biogas_chp": "沼气热电联产 CHP",
		"heat_pump":  "污水源热泵",
	}

	t45CarbonGreenStatusName = map[string]string{
		"draft":    "待核证",
		"verified": "已核证可抵扣",
	}

	t45CarbonProjCategories = map[string]bool{
		"精准曝气":    true,
		"高效磁悬浮风机": true,
		"光伏扩建":    true,
		"泵组变频":    true,
		"热泵余热":    true,
	}

	t45CarbonProjStatusName = map[string]string{
		"planned":      "规划立项",
		"implementing": "实施建设中",
		"verifying":    "MRV核验中",
		"verified":     "已核验确认",
	}
)

// ---------------------------------------------------------------- 快照与辅助结构

type t45CarbonFactorSnap struct {
	FactorCode string  `json:"factorCode"`
	VersionTag string  `json:"versionTag"`
	Category   string  `json:"category"`
	Name       string  `json:"name"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit"`
	SourceDoc  string  `json:"sourceDoc"`
}

type t45CarbonGreenSnap struct {
	LedgerCode   string  `json:"ledgerCode"`
	SourceType   string  `json:"sourceType"`
	GeneratedKwh float64 `json:"generatedKwh"`
	AvoidedTco2e float64 `json:"avoidedTco2e"`
	CertNo       string  `json:"certNo"`
}

type t45CarbonInvSnapshot struct {
	Month        string                         `json:"month"`
	CalculatedAt string                         `json:"calculatedAt"`
	DataSources  []string                       `json:"dataSources"`
	FormulaDesc  string                         `json:"formulaDesc"`
	Factors      map[string]t45CarbonFactorSnap `json:"factors"`
	ChemDetail   map[string]float64             `json:"chemDetail"`
	GreenLedgers []t45CarbonGreenSnap           `json:"greenLedgers"`
}

// ---------------------------------------------------------------- 通用工具函数

func t45CarbonRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t45CarbonRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t45CarbonClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t45CarbonNextCode(prefix string) string {
	n := atomic.AddUint32(&t45CarbonSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t45CarbonID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t45CarbonActor(c *gin.Context) string {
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

func t45CarbonParseMonth(raw string) (string, bool) {
	m := strings.TrimSpace(raw)
	if m == "" {
		m = bizNow().Format("2006-01")
	}
	t, err := time.ParseInLocation("2006-01", m, bizLoc)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

func t45CarbonPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t45CarbonBumpVersion(ver string) string {
	v := strings.TrimSpace(ver)
	if v == "" {
		return fmt.Sprintf("v%d.1", bizNow().Year())
	}
	dot := strings.LastIndex(v, ".")
	if dot >= 0 && dot+1 < len(v) {
		if n, err := strconv.Atoi(v[dot+1:]); err == nil {
			return fmt.Sprintf("%s.%d", v[:dot], n+1)
		}
	}
	return v + ".2"
}

func t45CarbonFillFactor(f *T45CarbonFactor) {
	if f == nil {
		return
	}
	if n, ok := t45CarbonFactorCatName[f.Category]; ok {
		f.CategoryName = n
	} else {
		f.CategoryName = f.Category
	}
	if n, ok := t45CarbonFactorStatusName[f.Status]; ok {
		f.StatusName = n
	} else {
		f.StatusName = f.Status
	}
}

func t45CarbonFillInv(inv *T45CarbonInventory, pnames map[uint]string) {
	if inv == nil {
		return
	}
	inv.PlantName = pnames[inv.PlantID]
	if n, ok := t45CarbonInvStatusName[inv.Status]; ok {
		inv.StatusName = n
	} else {
		inv.StatusName = inv.Status
	}
}

func t45CarbonFillGreen(g *T45GreenEnergyLedger, pnames map[uint]string) {
	if g == nil {
		return
	}
	g.PlantName = pnames[g.PlantID]
	if n, ok := t45CarbonSourceTypeName[g.SourceType]; ok {
		g.SourceTypeName = n
	} else {
		g.SourceTypeName = g.SourceType
	}
	if n, ok := t45CarbonGreenStatusName[g.Status]; ok {
		g.StatusName = n
	} else {
		g.StatusName = g.Status
	}
}

func t45CarbonFillProj(p *T45EnergySavingProject, pnames map[uint]string) {
	if p == nil {
		return
	}
	p.PlantName = pnames[p.PlantID]
	if n, ok := t45CarbonProjStatusName[p.Status]; ok {
		p.StatusName = n
	} else {
		p.StatusName = p.Status
	}
}

func t45CarbonLoadLockedFactors(db *gorm.DB) (map[string]T45CarbonFactor, []string) {
	var rows []T45CarbonFactor
	db.Where("status = ?", "locked").Order("id desc").Find(&rows)
	byCat := make(map[string]T45CarbonFactor, len(rows))
	for _, r := range rows {
		if _, exists := byCat[r.Category]; !exists {
			byCat[r.Category] = r
		}
	}
	var missing []string
	for _, cat := range t45CarbonRequiredFactorCats {
		if _, ok := byCat[cat]; !ok {
			missing = append(missing, cat)
		}
	}
	return byCat, missing
}

func t45CarbonCurrentGridFactor(db *gorm.DB) float64 {
	var f T45CarbonFactor
	err := db.Where("category = ? AND status = ?", "grid_power", "locked").Order("id desc").First(&f).Error
	if err == nil && f.Value > 0 {
		return f.Value
	}
	return t45CarbonDefaultGridFactor
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT45CarbonOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T45CarbonFactor{},
			&T45CarbonInventory{},
			&T45GreenEnergyLedger{},
			&T45EnergySavingProject{},
		); err != nil {
			fmt.Println("t45carbon automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT45CarbonDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t45-carbon", h.bizAudit(), h.bizLoad(), bizMenuGuard("finance"))

	// 1. 总览看板
	bizR(g, "GET", "/overview", "查询双碳排放与碳中和总览", h.t45CarbonOverview)

	// 2. 排放因子版本库（草稿/锁定/废止/派生）
	bizR(g, "GET", "/factors", "查询碳排放因子版本库", h.t45CarbonFactorList)
	bizR(g, "POST", "/factors", "新建碳排放因子草稿", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonFactorCreate)
	bizR(g, "PUT", "/factors/:id", "编辑碳排放因子草稿", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonFactorUpdate)
	bizR(g, "POST", "/factors/:id/lock", "锁定碳排放因子版本", bizNeedAny("finance.approve", "assess.score"), h.t45CarbonFactorLock)
	bizR(g, "POST", "/factors/:id/fork", "派生碳排放因子新版本", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonFactorFork)

	// 3. 厂站月度碳盘查与核证签发
	bizR(g, "GET", "/inventories", "查询月度碳盘查核算单", h.t45CarbonInvList)
	bizR(g, "POST", "/inventories/calculate", "执行月度碳盘查核算", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonInvCalculate)
	bizR(g, "POST", "/inventories/:id/submit", "提交月度碳盘查报告", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonInvSubmit)
	bizR(g, "POST", "/inventories/:id/certify", "异人核证签发碳盘查报告", bizNeedAny("finance.approve", "assess.score"), h.t45CarbonInvCertify)

	// 4. 绿电/沼气CHP/水源热泵抵扣台账
	bizR(g, "GET", "/green-energy", "查询绿电核证抵扣台账", h.t45CarbonGreenList)
	bizR(g, "POST", "/green-energy", "登记绿电/沼气/热泵台账", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonGreenCreate)
	bizR(g, "POST", "/green-energy/:id/verify", "核证签发绿电抵扣资格", bizNeedAny("finance.approve", "assess.score"), h.t45CarbonGreenVerify)

	// 5. 节能降碳技改项目与 MRV 核验
	bizR(g, "GET", "/projects", "查询节能降碳技改项目台账", h.t45CarbonProjList)
	bizR(g, "POST", "/projects", "新增节能降碳技改项目", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonProjCreate)
	bizR(g, "POST", "/projects/:id/advance", "推进节能技改项目阶段", bizNeedAny("finance.edit", "finance.approve", "assess.score"), h.t45CarbonProjAdvance)
	bizR(g, "POST", "/projects/:id/mrv-verify", "节能技改项目MRV核验确认", bizNeedAny("finance.approve", "assess.score"), h.t45CarbonProjMrvVerify)
}

// ---------------------------------------------------------------- 1. 总览看板

func (h *H) t45CarbonOverview(c *gin.Context) {
	sc := mw.Get(c)
	month, ok := t45CarbonParseMonth(c.Query("month"))
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "月份格式须为 YYYY-MM")
		return
	}

	scopePlantIDs := sc.PlantIDs
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || pid == 0 {
			resp.Fail(c, http.StatusBadRequest, "厂站 ID 格式不正确")
			return
		}
		if !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站双碳总览数据")
			return
		}
		scopePlantIDs = []uint{uint(pid)}
	}

	var lockedFactorCount int64
	h.DB.Model(&T45CarbonFactor{}).Where("status = ?", "locked").Count(&lockedFactorCount)

	dataSource, adsCarbonSummary := h.t45CarbonLoadAdsSummary(c.Request.Context(), scopePlantIDs, month)

	if len(scopePlantIDs) == 0 {
		resp.OK(c, gin.H{
			"month":            month,
			"dataSource":       dataSource,
			"adsCarbonSummary": adsCarbonSummary,
			"summary": gin.H{
				"grossTco2e":            nil,
				"netTco2e":              nil,
				"greenOffsetTco2e":      nil,
				"avgNeutralityPct":      nil,
				"avgIntensityKgPerM3":   nil,
				"inventoryCount":        0,
				"certifiedCount":        0,
				"verifiedGreenCount":    0,
				"projectCount":          0,
				"verifiedReduceTco2eYr": 0,
				"lockedFactorCount":     lockedFactorCount,
			},
			"structure": gin.H{
				"directCh4":     0,
				"directN2o":     0,
				"indirectPower": 0,
				"indirectChem":  0,
				"greenOffset":   0,
			},
			"greenBySource": gin.H{
				"pv":         0,
				"biogas_chp": 0,
				"heat_pump":  0,
			},
			"plantRanking": []gin.H{},
			"monthlyTrend": []gin.H{},
		})
		return
	}

	var invs []T45CarbonInventory
	h.DB.Where("plant_id IN ? AND month = ?", scopePlantIDs, month).Order("plant_id asc").Find(&invs)

	var pIDs []uint
	for _, inv := range invs {
		pIDs = append(pIDs, inv.PlantID)
	}
	pnames := t45CarbonPlantMap(h.DB, pIDs)

	var (
		grossSum       float64
		netSum         float64
		offsetSum      float64
		inflowSum      float64
		ch4Sum         float64
		n2oSum         float64
		powerSum       float64
		chemSum        float64
		certifiedCount int
	)
	ranking := make([]gin.H, 0, len(invs))
	for _, inv := range invs {
		grossSum += inv.GrossTco2e
		netSum += inv.NetTco2e
		offsetSum += inv.GreenOffsetTco2e
		inflowSum += inv.InflowWanM3
		ch4Sum += inv.DirectCh4Tco2e
		n2oSum += inv.DirectN2oTco2e
		powerSum += inv.IndirectPowerTco2e
		chemSum += inv.IndirectChemTco2e
		if inv.Status == "certified" {
			certifiedCount++
		}
		ranking = append(ranking, gin.H{
			"plantId":          inv.PlantID,
			"plantName":        pnames[inv.PlantID],
			"invCode":          inv.InvCode,
			"status":           inv.Status,
			"statusName":       t45CarbonInvStatusName[inv.Status],
			"inflowWanM3":      inv.InflowWanM3,
			"grossTco2e":       t45CarbonRound2(inv.GrossTco2e),
			"greenOffsetTco2e": t45CarbonRound2(inv.GreenOffsetTco2e),
			"netTco2e":         t45CarbonRound2(inv.NetTco2e),
			"intensityKgPerM3": t45CarbonRound4(inv.IntensityKgPerM3),
			"neutralityPct":    t45CarbonRound2(inv.NeutralityPct),
		})
	}
	sort.Slice(ranking, func(i, j int) bool {
		return ranking[i]["neutralityPct"].(float64) > ranking[j]["neutralityPct"].(float64)
	})

	var greenRows []T45GreenEnergyLedger
	h.DB.Where("plant_id IN ? AND month = ? AND status = ? AND verified = ?", scopePlantIDs, month, "verified", true).Find(&greenRows)
	greenBySource := map[string]float64{"pv": 0, "biogas_chp": 0, "heat_pump": 0}
	for _, g := range greenRows {
		greenBySource[g.SourceType] = t45CarbonRound2(greenBySource[g.SourceType] + g.AvoidedTco2e)
	}

	var projs []T45EnergySavingProject
	h.DB.Where("plant_id IN ?", scopePlantIDs).Find(&projs)
	var verifiedReduce float64
	for _, p := range projs {
		if p.Status == "verified" {
			verifiedReduce += p.ActualReduceTco2eYr
		}
	}

	// 近 6 个月趋势聚合
	var allInvs []T45CarbonInventory
	h.DB.Where("plant_id IN ?", scopePlantIDs).Order("month asc").Find(&allInvs)
	type t45CarbonTrendAgg struct {
		Month  string
		Gross  float64
		Offset float64
		Net    float64
	}
	trendMap := map[string]*t45CarbonTrendAgg{}
	var months []string
	for _, inv := range allInvs {
		ag, ok := trendMap[inv.Month]
		if !ok {
			ag = &t45CarbonTrendAgg{Month: inv.Month}
			trendMap[inv.Month] = ag
			months = append(months, inv.Month)
		}
		ag.Gross += inv.GrossTco2e
		ag.Offset += inv.GreenOffsetTco2e
		ag.Net += inv.NetTco2e
	}
	sort.Strings(months)
	if len(months) > 6 {
		months = months[len(months)-6:]
	}
	trend := make([]gin.H, 0, len(months))
	for _, m := range months {
		ag := trendMap[m]
		pct := 0.0
		if ag.Gross > 0 {
			pct = t45CarbonRound2(ag.Offset / ag.Gross * 100)
		}
		trend = append(trend, gin.H{
			"month":            m,
			"grossTco2e":       t45CarbonRound2(ag.Gross),
			"greenOffsetTco2e": t45CarbonRound2(ag.Offset),
			"netTco2e":         t45CarbonRound2(ag.Net),
			"neutralityPct":    pct,
		})
	}

	var (
		grossOut      any
		netOut        any
		offsetOut     any
		neutralityOut any
		intensityOut  any
	)
	if len(invs) > 0 {
		grossOut = t45CarbonRound2(grossSum)
		netOut = t45CarbonRound2(netSum)
		offsetOut = t45CarbonRound2(offsetSum)
		if grossSum > 0 {
			neutralityOut = t45CarbonRound2(offsetSum / grossSum * 100)
		}
		if inflowSum > 0 {
			intensityOut = t45CarbonRound4(netSum * 0.1 / inflowSum)
		}
	}

	resp.OK(c, gin.H{
		"month":            month,
		"dataSource":       dataSource,
		"adsCarbonSummary": adsCarbonSummary,
		"summary": gin.H{
			"grossTco2e":            grossOut,
			"netTco2e":              netOut,
			"greenOffsetTco2e":      offsetOut,
			"avgNeutralityPct":      neutralityOut,
			"avgIntensityKgPerM3":   intensityOut,
			"inventoryCount":        len(invs),
			"certifiedCount":        certifiedCount,
			"verifiedGreenCount":    len(greenRows),
			"projectCount":          len(projs),
			"verifiedReduceTco2eYr": t45CarbonRound2(verifiedReduce),
			"lockedFactorCount":     lockedFactorCount,
		},
		"structure": gin.H{
			"directCh4":     t45CarbonRound2(ch4Sum),
			"directN2o":     t45CarbonRound2(n2oSum),
			"indirectPower": t45CarbonRound2(powerSum),
			"indirectChem":  t45CarbonRound2(chemSum),
			"greenOffset":   t45CarbonRound2(offsetSum),
		},
		"greenBySource": greenBySource,
		"plantRanking":  ranking,
		"monthlyTrend":  trend,
	})
}

// t45CarbonLoadAdsSummary 从数据中台 ADS 宽表加载双碳核算汇总，未命中或表缺失时优雅回退。
func (h *H) t45CarbonLoadAdsSummary(ctx context.Context, plantIDs []uint, targetMonth string) (string, gin.H) {
	empty := gin.H{
		"month":                  targetMonth,
		"statDay":                "",
		"plantCount":             0,
		"monthlyCarbonEmissionT": 0.0,
		"monthlyPowerMwh":        0.0,
		"dailyCarbonEmissionT":   0.0,
		"dailyPowerKwh":          0.0,
		"carbonIntensityKgPerT":  0.0,
		"avgQualityScore":        0.0,
	}
	if h.DB == nil || len(plantIDs) == 0 {
		return "ods_fallback", empty
	}

	var govRows []dataplatform.AdsGovReport
	if h.DB.Migrator().HasTable(&dataplatform.AdsGovReport{}) {
		if rows, err := dataplatform.LoadAdsGovReport(ctx, h.DB, h.Cache, plantIDs, ""); err == nil {
			govRows = rows
		}
	}

	var cockpitRows []dataplatform.AdsCockpitKpi
	if h.DB.Migrator().HasTable(&dataplatform.AdsCockpitKpi{}) {
		if rows, err := dataplatform.LoadAdsCockpit(ctx, h.DB, h.Cache, plantIDs); err == nil {
			cockpitRows = rows
		}
	}

	if len(govRows) == 0 && len(cockpitRows) == 0 {
		return "ods_fallback", empty
	}

	// 优先选用请求月份的月报；若未命中该月，则回退至 ADS 最新月份。
	summaryMonth := targetMonth
	var selectedGov []dataplatform.AdsGovReport
	if len(govRows) > 0 {
		for _, r := range govRows {
			if r.Month == targetMonth {
				selectedGov = append(selectedGov, r)
			}
		}
		if len(selectedGov) == 0 {
			latestMonth := govRows[0].Month // LoadAdsGovReport 已按 month DESC 排序
			summaryMonth = latestMonth
			for _, r := range govRows {
				if r.Month == latestMonth {
					selectedGov = append(selectedGov, r)
				}
			}
		}
	}

	plantSet := make(map[uint]struct{}, len(plantIDs))
	var (
		monthlyCarbon   float64
		monthlyPowerMwh float64
		monthlyInflowKt float64
		govQualitySum   float64
	)
	for _, r := range selectedGov {
		plantSet[r.PlantID] = struct{}{}
		monthlyCarbon += r.TotalCarbonEmissionT
		monthlyPowerMwh += r.TotalPowerMwh
		monthlyInflowKt += r.TotalInflowKt
		govQualitySum += r.QualityScore
	}

	var (
		statDay           string
		dailyCarbon       float64
		dailyPowerKwh     float64
		dailyInflow       float64
		cockpitQualitySum float64
	)
	for _, r := range cockpitRows {
		plantSet[r.PlantID] = struct{}{}
		if r.StatDay > statDay {
			statDay = r.StatDay
		}
		dailyCarbon += r.CarbonEmissionT
		dailyPowerKwh += r.Power
		dailyInflow += r.Inflow
		cockpitQualitySum += r.DataQualityScore
	}

	// 吨水碳排强度（kg CO2e/t）：1 kt = 1000 t，1 t CO2e = 1000 kg CO2e。
	intensity := 0.0
	if monthlyInflowKt > 0 {
		intensity = monthlyCarbon / monthlyInflowKt
	} else if dailyInflow > 0 {
		intensity = dailyCarbon * 1000.0 / dailyInflow
	}

	avgQuality := 0.0
	if len(cockpitRows) > 0 {
		avgQuality = cockpitQualitySum / float64(len(cockpitRows))
	} else if len(selectedGov) > 0 {
		avgQuality = govQualitySum / float64(len(selectedGov))
	}

	return "ads", gin.H{
		"month":                  summaryMonth,
		"statDay":                statDay,
		"plantCount":             len(plantSet),
		"monthlyCarbonEmissionT": t45CarbonRound2(monthlyCarbon),
		"monthlyPowerMwh":        t45CarbonRound2(monthlyPowerMwh),
		"dailyCarbonEmissionT":   t45CarbonRound2(dailyCarbon),
		"dailyPowerKwh":          t45CarbonRound2(dailyPowerKwh),
		"carbonIntensityKgPerT":  t45CarbonRound4(intensity),
		"avgQualityScore":        t45CarbonRound2(avgQuality),
	}
}

// ---------------------------------------------------------------- 2. 碳排放因子版本库

func (h *H) t45CarbonFactorList(c *gin.Context) {
	q := h.DB.Model(&T45CarbonFactor{})
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("factor_code LIKE ? OR name LIKE ? OR source_doc LIKE ? OR version_tag LIKE ?", like, like, like, like)
	}
	var rows []T45CarbonFactor
	if err := q.Order("factor_code asc, id desc").Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询排放因子失败")
		return
	}
	lockedCnt := 0
	for i := range rows {
		t45CarbonFillFactor(&rows[i])
		if rows[i].Status == "locked" {
			lockedCnt++
		}
	}
	resp.OK(c, gin.H{
		"list":        rows,
		"total":       len(rows),
		"lockedCount": lockedCnt,
	})
}

func (h *H) t45CarbonFactorCreate(c *gin.Context) {
	var in struct {
		FactorCode string  `json:"factorCode"`
		VersionTag string  `json:"versionTag"`
		Category   string  `json:"category"`
		Name       string  `json:"name"`
		Value      float64 `json:"value"`
		Unit       string  `json:"unit"`
		SourceDoc  string  `json:"sourceDoc"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	cat := strings.TrimSpace(in.Category)
	if _, ok := t45CarbonFactorCatName[cat]; !ok {
		resp.Fail(c, http.StatusBadRequest, "排放因子类别不合法")
		return
	}
	code := t45CarbonClip(in.FactorCode, 48)
	name := t45CarbonClip(in.Name, 128)
	ver := t45CarbonClip(in.VersionTag, 24)
	if code == "" || name == "" || ver == "" {
		resp.Fail(c, http.StatusBadRequest, "因子编码、名称与版本号不能为空")
		return
	}
	if in.Value < 0 || math.IsNaN(in.Value) || math.IsInf(in.Value, 0) {
		resp.Fail(c, http.StatusBadRequest, "排放因子数值须为非负有效数字")
		return
	}
	unit := t45CarbonClip(in.Unit, 32)
	if unit == "" {
		if cat == "grid_power" {
			unit = "kgCO2e/kWh"
		} else {
			unit = "kgCO2e/kg"
		}
	}
	var dup int64
	h.DB.Model(&T45CarbonFactor{}).Where("factor_code = ? AND version_tag = ?", code, ver).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "相同因子编码与版本号已存在")
		return
	}
	row := T45CarbonFactor{
		FactorCode: code,
		VersionTag: ver,
		Category:   cat,
		Name:       name,
		Value:      t45CarbonRound4(in.Value),
		Unit:       unit,
		SourceDoc:  t45CarbonClip(in.SourceDoc, 128),
		Status:     "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增排放因子失败")
		return
	}
	t45CarbonFillFactor(&row)
	resp.OK(c, row)
}

func (h *H) t45CarbonFactorUpdate(c *gin.Context) {
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var row T45CarbonFactor
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "排放因子不存在")
		return
	}
	// 硬门禁：已锁定或已废止因子禁止直接 PUT 修改
	if row.Status == "locked" || row.Status == "deprecated" {
		resp.Fail(c, http.StatusBadRequest, "已锁定或已废止的排放因子禁止修改，请派生新版本")
		return
	}
	var in struct {
		Name       *string  `json:"name"`
		Value      *float64 `json:"value"`
		Unit       *string  `json:"unit"`
		SourceDoc  *string  `json:"sourceDoc"`
		VersionTag *string  `json:"versionTag"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	updates := map[string]any{}
	if in.Name != nil {
		n := t45CarbonClip(*in.Name, 128)
		if n == "" {
			resp.Fail(c, http.StatusBadRequest, "因子名称不能为空")
			return
		}
		updates["name"] = n
	}
	if in.Value != nil {
		if *in.Value < 0 || math.IsNaN(*in.Value) || math.IsInf(*in.Value, 0) {
			resp.Fail(c, http.StatusBadRequest, "排放因子数值须为非负有效数字")
			return
		}
		updates["value"] = t45CarbonRound4(*in.Value)
	}
	if in.Unit != nil {
		updates["unit"] = t45CarbonClip(*in.Unit, 32)
	}
	if in.SourceDoc != nil {
		updates["source_doc"] = t45CarbonClip(*in.SourceDoc, 128)
	}
	if in.VersionTag != nil {
		vt := t45CarbonClip(*in.VersionTag, 24)
		if vt == "" {
			resp.Fail(c, http.StatusBadRequest, "版本号不能为空")
			return
		}
		if vt != row.VersionTag {
			var dup int64
			h.DB.Model(&T45CarbonFactor{}).Where("factor_code = ? AND version_tag = ? AND id <> ?", row.FactorCode, vt, row.ID).Count(&dup)
			if dup > 0 {
				resp.Fail(c, http.StatusBadRequest, "相同因子编码与版本号已存在")
				return
			}
			updates["version_tag"] = vt
		}
	}
	if len(updates) > 0 {
		if err := h.DB.Model(&row).Updates(updates).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新排放因子失败")
			return
		}
	}
	h.DB.First(&row, id)
	t45CarbonFillFactor(&row)
	resp.OK(c, row)
}

func (h *H) t45CarbonFactorLock(c *gin.Context) {
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	actor := t45CarbonActor(c)
	now := bizNow()
	var locked T45CarbonFactor

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&locked, id).Error; err != nil {
			return err
		}
		if locked.Status == "deprecated" {
			return fmt.Errorf("BAD:已废止的排放因子禁止重新锁定，请派生新版本")
		}
		if locked.Status == "locked" {
			return fmt.Errorf("BAD:该排放因子已处于锁定生效状态")
		}
		// 事务内将同 FactorCode 原锁定版本自动置为 deprecated
		if err := tx.Model(&T45CarbonFactor{}).
			Where("factor_code = ? AND status = ? AND id <> ?", locked.FactorCode, "locked", locked.ID).
			Updates(map[string]any{"status": "deprecated"}).Error; err != nil {
			return err
		}
		if err := tx.Model(&locked).Updates(map[string]any{
			"status":    "locked",
			"locked_by": actor,
			"locked_at": &now,
		}).Error; err != nil {
			return err
		}
		return tx.First(&locked, id).Error
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "BAD:") {
			resp.Fail(c, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "BAD:"))
			return
		}
		if err == gorm.ErrRecordNotFound {
			resp.Fail(c, http.StatusNotFound, "排放因子不存在")
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "锁定排放因子失败")
		return
	}
	t45CarbonFillFactor(&locked)
	resp.OK(c, locked)
}

func (h *H) t45CarbonFactorFork(c *gin.Context) {
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var src T45CarbonFactor
	if err := h.DB.First(&src, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "源排放因子不存在")
		return
	}
	var in struct {
		VersionTag string   `json:"versionTag"`
		Name       string   `json:"name"`
		Value      *float64 `json:"value"`
		SourceDoc  string   `json:"sourceDoc"`
	}
	_ = c.ShouldBindJSON(&in)

	ver := t45CarbonClip(in.VersionTag, 24)
	if ver == "" {
		ver = t45CarbonBumpVersion(src.VersionTag)
		// 确保自动递增版本号唯一
		for i := 0; i < 20; i++ {
			var cnt int64
			h.DB.Model(&T45CarbonFactor{}).Where("factor_code = ? AND version_tag = ?", src.FactorCode, ver).Count(&cnt)
			if cnt == 0 {
				break
			}
			ver = t45CarbonBumpVersion(ver)
		}
	} else {
		var cnt int64
		h.DB.Model(&T45CarbonFactor{}).Where("factor_code = ? AND version_tag = ?", src.FactorCode, ver).Count(&cnt)
		if cnt > 0 {
			resp.Fail(c, http.StatusBadRequest, "目标版本号已存在")
			return
		}
	}
	val := src.Value
	if in.Value != nil {
		if *in.Value < 0 || math.IsNaN(*in.Value) || math.IsInf(*in.Value, 0) {
			resp.Fail(c, http.StatusBadRequest, "排放因子数值须为非负有效数字")
			return
		}
		val = t45CarbonRound4(*in.Value)
	}
	name := src.Name
	if strings.TrimSpace(in.Name) != "" {
		name = t45CarbonClip(in.Name, 128)
	}
	doc := src.SourceDoc
	if strings.TrimSpace(in.SourceDoc) != "" {
		doc = t45CarbonClip(in.SourceDoc, 128)
	}
	forked := T45CarbonFactor{
		FactorCode: src.FactorCode,
		VersionTag: ver,
		Category:   src.Category,
		Name:       name,
		Value:      val,
		Unit:       src.Unit,
		SourceDoc:  doc,
		Status:     "draft",
	}
	if err := h.DB.Create(&forked).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "派生排放因子新版本失败")
		return
	}
	t45CarbonFillFactor(&forked)
	resp.OK(c, forked)
}

// ---------------------------------------------------------------- 3. 月度碳盘查与核证签发

func (h *H) t45CarbonInvList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45CarbonInventory{}, "total": 0, "summary": gin.H{}})
		return
	}
	q := h.DB.Model(&T45CarbonInventory{}).Where("plant_id IN ?", sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站碳盘查报告")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("inv_code LIKE ? OR submitted_by LIKE ? OR certified_by LIKE ?", like, like, like)
	}

	var total int64
	q.Count(&total)
	var rows []T45CarbonInventory
	q.Order("month desc, id desc").Offset((page - 1) * size).Limit(size).Find(&rows)

	var pIDs []uint
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t45CarbonPlantMap(h.DB, pIDs)
	for i := range rows {
		t45CarbonFillInv(&rows[i], pnames)
	}

	var grossAll, offsetAll, netAll float64
	for _, r := range rows {
		grossAll += r.GrossTco2e
		offsetAll += r.GreenOffsetTco2e
		netAll += r.NetTco2e
	}
	resp.OK(c, gin.H{
		"list":  rows,
		"total": total,
		"summary": gin.H{
			"pageGrossTco2e":       t45CarbonRound2(grossAll),
			"pageGreenOffsetTco2e": t45CarbonRound2(offsetAll),
			"pageNetTco2e":         t45CarbonRound2(netAll),
		},
	})
}

func (h *H) t45CarbonInvCalculate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID     uint     `json:"plantId"`
		Month       string   `json:"month"`
		InflowWanM3 *float64 `json:"inflowWanM3"`
		PowerKwh    *float64 `json:"powerKwh"`
		CodRemovedT *float64 `json:"codRemovedT"`
		TnRemovedT  *float64 `json:"tnRemovedT"`
		PacKg       *float64 `json:"pacKg"`
		PamKg       *float64 `json:"pamKg"`
		CarbonKg    *float64 `json:"carbonKg"`
		NaoclKg     *float64 `json:"naoclKg"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择核算厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站执行碳盘查核算")
		return
	}
	month, ok := t45CarbonParseMonth(in.Month)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "月份格式须为 YYYY-MM")
		return
	}

	// 硬门禁：已签发 certified 报告禁止重新覆盖核算
	var existing T45CarbonInventory
	h.DB.Where("plant_id = ? AND month = ?", in.PlantID, month).Limit(1).Find(&existing)
	if existing.ID > 0 && existing.Status == "certified" {
		resp.Fail(c, http.StatusBadRequest, "已核证签发的碳盘查报告禁止重新覆盖核算")
		return
	}

	// 必须具备全量 7 类已锁定碳因子
	factors, missing := t45CarbonLoadLockedFactors(h.DB)
	if len(missing) > 0 {
		resp.Fail(c, http.StatusBadRequest, "缺少已锁定的标准碳排放因子: "+strings.Join(missing, ", "))
		return
	}

	var dataSources []string
	var inflowWanM3, powerKwh, codRemovedT, tnRemovedT float64
	var pacKg, pamKg, carbonKg, naoclKg float64
	var hasInflow, hasPower, hasPac, hasPam, hasCarbon, hasNaocl bool

	if in.InflowWanM3 != nil {
		inflowWanM3 = *in.InflowWanM3
		hasInflow = true
	}
	if in.PowerKwh != nil {
		powerKwh = *in.PowerKwh
		hasPower = true
	}
	if in.CodRemovedT != nil {
		codRemovedT = *in.CodRemovedT
	}
	if in.TnRemovedT != nil {
		tnRemovedT = *in.TnRemovedT
	}
	if in.PacKg != nil {
		pacKg = *in.PacKg
		hasPac = true
	}
	if in.PamKg != nil {
		pamKg = *in.PamKg
		hasPam = true
	}
	if in.CarbonKg != nil {
		carbonKg = *in.CarbonKg
		hasCarbon = true
	}
	if in.NaoclKg != nil {
		naoclKg = *in.NaoclKg
		hasNaocl = true
	}

	// 跨表读取 T29b4MonthlyReport（存在时自动补齐缺省值）
	if h.DB.Migrator().HasTable(&T29b4MonthlyReport{}) && (!hasInflow || !hasPower || !hasPac || !hasCarbon) {
		var mr T29b4MonthlyReport
		if err := h.DB.Where("plant_id = ? AND month = ?", in.PlantID, month).Limit(1).Find(&mr).Error; err == nil && mr.ID > 0 {
			usedMR := false
			if !hasInflow && mr.InflowTotal != nil {
				inflowWanM3 = t45CarbonRound4(*mr.InflowTotal / 10000.0)
				hasInflow = true
				usedMR = true
			}
			if !hasPower && mr.PowerTotal != nil {
				powerKwh = *mr.PowerTotal
				hasPower = true
				usedMR = true
			}
			if !hasPac && mr.PacTotal != nil {
				pacKg = *mr.PacTotal
				hasPac = true
				usedMR = true
			}
			if !hasCarbon && mr.CarbonTotal != nil {
				carbonKg = *mr.CarbonTotal
				hasCarbon = true
				usedMR = true
			}
			if usedMR {
				dataSources = append(dataSources, "t29b4_monthly_reports")
			}
		}
	}

	// 跨表读取 T41ChemReconcile（存在时自动补齐四类药剂消耗量）
	if h.DB.Migrator().HasTable(&T41ChemReconcile{}) && (!hasPac || !hasPam || !hasCarbon || !hasNaocl) {
		var recs []T41ChemReconcile
		if err := h.DB.Where("plant_id = ? AND period_month = ?", in.PlantID, month).Find(&recs).Error; err == nil && len(recs) > 0 {
			usedChem := false
			for _, rec := range recs {
				switch strings.ToUpper(strings.TrimSpace(rec.ChemCode)) {
				case "PAC":
					if !hasPac {
						pacKg = rec.BookUsedKg
						hasPac = true
						usedChem = true
					}
				case "PAM":
					if !hasPam {
						pamKg = rec.BookUsedKg
						hasPam = true
						usedChem = true
					}
				case "SODIUM_ACETATE", "CARBON":
					if !hasCarbon {
						carbonKg = rec.BookUsedKg
						hasCarbon = true
						usedChem = true
					}
				case "NAOCL":
					if !hasNaocl {
						naoclKg = rec.BookUsedKg
						hasNaocl = true
						usedChem = true
					}
				}
			}
			if usedChem {
				dataSources = append(dataSources, "t41_chem_reconciles")
			}
		}
	}
	if len(dataSources) == 0 {
		dataSources = append(dataSources, "manual_input")
	}

	for _, pair := range []struct {
		name string
		val  float64
	}{
		{"进水量", inflowWanM3},
		{"电耗", powerKwh},
		{"COD削减量", codRemovedT},
		{"TN削减量", tnRemovedT},
		{"PAC投加量", pacKg},
		{"PAM投加量", pamKg},
		{"碳源投加量", carbonKg},
		{"次氯酸钠投加量", naoclKg},
	} {
		if pair.val < 0 || math.IsNaN(pair.val) || math.IsInf(pair.val, 0) {
			resp.Fail(c, http.StatusBadRequest, pair.name+"不能为负数或非法值")
			return
		}
	}

	// 按已锁定因子分项核算直接排放 + 间接排放
	directCh4 := t45CarbonRound4(codRemovedT * factors["ch4_cod"].Value)
	directN2o := t45CarbonRound4(tnRemovedT * factors["n2o_tn"].Value)
	indirectPower := t45CarbonRound4(powerKwh * factors["grid_power"].Value / 1000.0)
	pacTco2e := t45CarbonRound4(pacKg * factors["chem_pac"].Value / 1000.0)
	pamTco2e := t45CarbonRound4(pamKg * factors["chem_pam"].Value / 1000.0)
	carbonTco2e := t45CarbonRound4(carbonKg * factors["chem_carbon"].Value / 1000.0)
	naoclTco2e := t45CarbonRound4(naoclKg * factors["chem_naocl"].Value / 1000.0)
	indirectChem := t45CarbonRound4(pacTco2e + pamTco2e + carbonTco2e + naoclTco2e)
	gross := t45CarbonRound4(directCh4 + directN2o + indirectPower + indirectChem)

	// 硬门禁：仅计入 status='verified' 且 verified=true 的绿电抵扣
	var verifiedGreen []T45GreenEnergyLedger
	h.DB.Where("plant_id = ? AND month = ? AND status = ? AND verified = ?", in.PlantID, month, "verified", true).
		Order("id asc").Find(&verifiedGreen)
	var offset float64
	greenSnaps := make([]t45CarbonGreenSnap, 0, len(verifiedGreen))
	for _, g := range verifiedGreen {
		offset += g.AvoidedTco2e
		greenSnaps = append(greenSnaps, t45CarbonGreenSnap{
			LedgerCode:   g.LedgerCode,
			SourceType:   g.SourceType,
			GeneratedKwh: g.GeneratedKwh,
			AvoidedTco2e: g.AvoidedTco2e,
			CertNo:       g.CertNo,
		})
	}
	offset = t45CarbonRound4(offset)
	net := t45CarbonRound4(gross - offset)

	intensity := 0.0
	if inflowWanM3 > 0 {
		intensity = t45CarbonRound4(net * 0.1 / inflowWanM3)
	}
	neutrality := 0.0
	if gross > 0 {
		neutrality = t45CarbonRound2(offset / gross * 100.0)
	}

	factorSnaps := make(map[string]t45CarbonFactorSnap, len(factors))
	for cat, f := range factors {
		factorSnaps[cat] = t45CarbonFactorSnap{
			FactorCode: f.FactorCode,
			VersionTag: f.VersionTag,
			Category:   f.Category,
			Name:       f.Name,
			Value:      f.Value,
			Unit:       f.Unit,
			SourceDoc:  f.SourceDoc,
		}
	}
	snap := t45CarbonInvSnapshot{
		Month:        month,
		CalculatedAt: bizNow().Format("2006-01-02 15:04:05"),
		DataSources:  dataSources,
		FormulaDesc:  "净排放 = 直接(CH4 + N2O) + 间接(外购电 + 四类药剂) - 已核证绿电抵扣",
		Factors:      factorSnaps,
		ChemDetail: map[string]float64{
			"pacTco2e":    pacTco2e,
			"pamTco2e":    pamTco2e,
			"carbonTco2e": carbonTco2e,
			"naoclTco2e":  naoclTco2e,
		},
		GreenLedgers: greenSnaps,
	}
	snapBytes, _ := json.Marshal(snap)

	if existing.ID == 0 {
		existing = T45CarbonInventory{
			InvCode:            fmt.Sprintf("INV-T45-%d-%s", in.PlantID, strings.ReplaceAll(month, "-", "")),
			PlantID:            in.PlantID,
			Month:              month,
			InflowWanM3:        t45CarbonRound4(inflowWanM3),
			PowerKwh:           t45CarbonRound2(powerKwh),
			CodRemovedT:        t45CarbonRound2(codRemovedT),
			TnRemovedT:         t45CarbonRound2(tnRemovedT),
			PacKg:              t45CarbonRound2(pacKg),
			PamKg:              t45CarbonRound2(pamKg),
			CarbonKg:           t45CarbonRound2(carbonKg),
			NaoclKg:            t45CarbonRound2(naoclKg),
			DirectCh4Tco2e:     directCh4,
			DirectN2oTco2e:     directN2o,
			IndirectPowerTco2e: indirectPower,
			IndirectChemTco2e:  indirectChem,
			GrossTco2e:         gross,
			GreenOffsetTco2e:   offset,
			NetTco2e:           net,
			IntensityKgPerM3:   intensity,
			NeutralityPct:      neutrality,
			FactorSnapshotJson: string(snapBytes),
			Status:             "draft",
		}
		if err := h.DB.Create(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "创建碳盘查核算单失败")
			return
		}
	} else {
		updates := map[string]any{
			"inflow_wan_m3":        t45CarbonRound4(inflowWanM3),
			"power_kwh":            t45CarbonRound2(powerKwh),
			"cod_removed_t":        t45CarbonRound2(codRemovedT),
			"tn_removed_t":         t45CarbonRound2(tnRemovedT),
			"pac_kg":               t45CarbonRound2(pacKg),
			"pam_kg":               t45CarbonRound2(pamKg),
			"carbon_kg":            t45CarbonRound2(carbonKg),
			"naocl_kg":             t45CarbonRound2(naoclKg),
			"direct_ch4_tco2e":     directCh4,
			"direct_n2o_tco2e":     directN2o,
			"indirect_power_tco2e": indirectPower,
			"indirect_chem_tco2e":  indirectChem,
			"gross_tco2e":          gross,
			"green_offset_tco2e":   offset,
			"net_tco2e":            net,
			"intensity_kg_per_m3":  intensity,
			"neutrality_pct":       neutrality,
			"factor_snapshot_json": string(snapBytes),
			"status":               "draft",
			"submitted_by":         "",
			"certified_by":         "",
			"certified_at":         nil,
		}
		if err := h.DB.Model(&existing).Updates(updates).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "重算更新碳盘查报告失败")
			return
		}
		h.DB.First(&existing, existing.ID)
	}

	pnames := t45CarbonPlantMap(h.DB, []uint{existing.PlantID})
	t45CarbonFillInv(&existing, pnames)
	resp.OK(c, existing)
}

func (h *H) t45CarbonInvSubmit(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var inv T45CarbonInventory
	if err := h.DB.First(&inv, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "碳盘查报告不存在")
		return
	}
	if !bizHasPlant(sc, inv.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权提交该厂站碳盘查报告")
		return
	}
	if inv.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅草稿状态的碳盘查报告允许提交")
		return
	}
	actor := t45CarbonActor(c)
	if err := h.DB.Model(&inv).Updates(map[string]any{
		"status":       "submitted",
		"submitted_by": actor,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交碳盘查报告失败")
		return
	}
	h.DB.First(&inv, id)
	pnames := t45CarbonPlantMap(h.DB, []uint{inv.PlantID})
	t45CarbonFillInv(&inv, pnames)
	resp.OK(c, inv)
}

func (h *H) t45CarbonInvCertify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var inv T45CarbonInventory
	if err := h.DB.First(&inv, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "碳盘查报告不存在")
		return
	}
	if !bizHasPlant(sc, inv.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权签发该厂站碳盘查报告")
		return
	}
	if inv.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅已提交状态的碳盘查报告允许核证签发")
		return
	}
	actor := t45CarbonActor(c)
	// 硬门禁：严禁同人自提自签
	if strings.TrimSpace(inv.SubmittedBy) == actor {
		resp.Fail(c, http.StatusBadRequest, "严禁同人自提自签，须由异人复核签发")
		return
	}
	now := bizNow()
	if err := h.DB.Model(&inv).Updates(map[string]any{
		"status":       "certified",
		"certified_by": actor,
		"certified_at": &now,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "核证签发失败")
		return
	}
	h.DB.First(&inv, id)
	pnames := t45CarbonPlantMap(h.DB, []uint{inv.PlantID})
	t45CarbonFillInv(&inv, pnames)
	resp.OK(c, inv)
}

// ---------------------------------------------------------------- 4. 绿电/沼气CHP/水源热泵核证抵扣

func (h *H) t45CarbonGreenList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45GreenEnergyLedger{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45GreenEnergyLedger{}).Where("plant_id IN ?", sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站绿电台账")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if st := strings.TrimSpace(c.Query("sourceType")); st != "" {
		q = q.Where("source_type = ?", st)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}

	var total int64
	q.Count(&total)
	var rows []T45GreenEnergyLedger
	q.Order("month desc, id desc").Offset((page - 1) * size).Limit(size).Find(&rows)

	var pIDs []uint
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t45CarbonPlantMap(h.DB, pIDs)
	for i := range rows {
		t45CarbonFillGreen(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) t45CarbonGreenCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		Month        string  `json:"month"`
		SourceType   string  `json:"sourceType"`
		InstalledKw  float64 `json:"installedKw"`
		GeneratedKwh float64 `json:"generatedKwh"`
		CertNo       string  `json:"certNo"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站登记绿电台账")
		return
	}
	month, ok := t45CarbonParseMonth(in.Month)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "月份格式须为 YYYY-MM")
		return
	}
	st := strings.TrimSpace(in.SourceType)
	if _, ok := t45CarbonSourceTypeName[st]; !ok {
		resp.Fail(c, http.StatusBadRequest, "绿电能源类型须为 pv / biogas_chp / heat_pump")
		return
	}
	if in.InstalledKw <= 0 || math.IsNaN(in.InstalledKw) || math.IsInf(in.InstalledKw, 0) {
		resp.Fail(c, http.StatusBadRequest, "装机容量须大于 0 kW")
		return
	}
	// 硬门禁：物理发电上限校验
	maxPossible := t45CarbonRound2(in.InstalledKw * t45CarbonHoursPerMonthMax)
	if in.GeneratedKwh <= 0 || math.IsNaN(in.GeneratedKwh) || math.IsInf(in.GeneratedKwh, 0) {
		resp.Fail(c, http.StatusBadRequest, "月发电/等效供能电量须大于 0 kWh")
		return
	}
	if in.GeneratedKwh > maxPossible {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("月发电量(%.2f kWh)超出装机物理上限(%.2f kWh)", in.GeneratedKwh, maxPossible))
		return
	}

	gridFactor := t45CarbonCurrentGridFactor(h.DB)
	row := T45GreenEnergyLedger{
		LedgerCode:     t45CarbonNextCode("GRN"),
		PlantID:        in.PlantID,
		Month:          month,
		SourceType:     st,
		InstalledKw:    t45CarbonRound2(in.InstalledKw),
		GeneratedKwh:   t45CarbonRound2(in.GeneratedKwh),
		MaxPossibleKwh: maxPossible,
		AvoidedTco2e:   t45CarbonRound4(in.GeneratedKwh * gridFactor / 1000.0),
		CertNo:         t45CarbonClip(in.CertNo, 64),
		Verified:       false,
		Status:         "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记绿电台账失败")
		return
	}
	pnames := t45CarbonPlantMap(h.DB, []uint{row.PlantID})
	t45CarbonFillGreen(&row, pnames)
	resp.OK(c, row)
}

func (h *H) t45CarbonGreenVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var row T45GreenEnergyLedger
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "绿电台账记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权核证该厂站绿电台账")
		return
	}
	if row.Status == "verified" && row.Verified {
		resp.Fail(c, http.StatusBadRequest, "该绿电记录已完成核证")
		return
	}
	var in struct {
		CertNo string `json:"certNo"`
	}
	_ = c.ShouldBindJSON(&in)

	certNo := t45CarbonClip(in.CertNo, 64)
	if certNo == "" {
		certNo = strings.TrimSpace(row.CertNo)
	}
	// 硬门禁：物理上限二次复核 + 核证必须有非空绿证编号
	maxPossible := t45CarbonRound2(row.InstalledKw * t45CarbonHoursPerMonthMax)
	if row.GeneratedKwh <= 0 || row.GeneratedKwh > maxPossible {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("月发电量(%.2f kWh)超出装机物理上限(%.2f kWh)，拒绝核证", row.GeneratedKwh, maxPossible))
		return
	}
	if certNo == "" {
		resp.Fail(c, http.StatusBadRequest, "绿电核证须填写非空绿证/核证编号(CertNo)")
		return
	}

	gridFactor := t45CarbonCurrentGridFactor(h.DB)
	actor := t45CarbonActor(c)
	now := bizNow()
	if err := h.DB.Model(&row).Updates(map[string]any{
		"cert_no":          certNo,
		"max_possible_kwh": maxPossible,
		"avoided_tco2e":    t45CarbonRound4(row.GeneratedKwh * gridFactor / 1000.0),
		"verified":         true,
		"verified_by":      actor,
		"verified_at":      &now,
		"status":           "verified",
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "绿电核证失败")
		return
	}
	h.DB.First(&row, id)
	pnames := t45CarbonPlantMap(h.DB, []uint{row.PlantID})
	t45CarbonFillGreen(&row, pnames)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 5. 节能降碳技改项目与 MRV 核验

func (h *H) t45CarbonProjList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45EnergySavingProject{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45EnergySavingProject{}).Where("plant_id IN ?", sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站技改项目")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("proj_code LIKE ? OR proj_name LIKE ? OR mrv_basis LIKE ?", like, like, like)
	}

	var total int64
	q.Count(&total)
	var rows []T45EnergySavingProject
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)

	var pIDs []uint
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t45CarbonPlantMap(h.DB, pIDs)
	for i := range rows {
		t45CarbonFillProj(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) t45CarbonProjCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID               uint    `json:"plantId"`
		ProjName              string  `json:"projName"`
		Category              string  `json:"category"`
		InvestWan             float64 `json:"investWan"`
		ExpectedSaveKwhYr     float64 `json:"expectedSaveKwhYr"`
		ExpectedReduceTco2eYr float64 `json:"expectedReduceTco2eYr"`
		MrvBasis              string  `json:"mrvBasis"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站创建技改项目")
		return
	}
	name := t45CarbonClip(in.ProjName, 128)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "项目名称不能为空")
		return
	}
	cat := strings.TrimSpace(in.Category)
	if !t45CarbonProjCategories[cat] {
		resp.Fail(c, http.StatusBadRequest, "技改类别须为：精准曝气/高效磁悬浮风机/光伏扩建/泵组变频/热泵余热")
		return
	}
	if in.InvestWan < 0 || in.ExpectedSaveKwhYr < 0 || in.ExpectedReduceTco2eYr < 0 {
		resp.Fail(c, http.StatusBadRequest, "投资与预期节能量/减排量不能为负数")
		return
	}
	row := T45EnergySavingProject{
		ProjCode:              t45CarbonNextCode("PRJ"),
		PlantID:               in.PlantID,
		ProjName:              name,
		Category:              cat,
		InvestWan:             t45CarbonRound2(in.InvestWan),
		ExpectedSaveKwhYr:     t45CarbonRound2(in.ExpectedSaveKwhYr),
		ExpectedReduceTco2eYr: t45CarbonRound2(in.ExpectedReduceTco2eYr),
		MrvBasis:              t45CarbonClip(in.MrvBasis, 512),
		Status:                "planned",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建节能技改项目失败")
		return
	}
	pnames := t45CarbonPlantMap(h.DB, []uint{row.PlantID})
	t45CarbonFillProj(&row, pnames)
	resp.OK(c, row)
}

func (h *H) t45CarbonProjAdvance(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var row T45EnergySavingProject
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "节能技改项目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权推进该厂站技改项目")
		return
	}
	var in struct {
		TargetStatus        string   `json:"targetStatus"`
		ActualSaveKwhYr     *float64 `json:"actualSaveKwhYr"`
		ActualReduceTco2eYr *float64 `json:"actualReduceTco2eYr"`
		MrvBasis            *string  `json:"mrvBasis"`
	}
	_ = c.ShouldBindJSON(&in)

	var nextStatus string
	switch row.Status {
	case "planned":
		nextStatus = "implementing"
	case "implementing":
		nextStatus = "verifying"
	case "verifying":
		resp.Fail(c, http.StatusBadRequest, "MRV核验中项目请调用 MRV 核验接口完成确认")
		return
	case "verified":
		resp.Fail(c, http.StatusBadRequest, "已核验确认项目禁止再次推进")
		return
	default:
		resp.Fail(c, http.StatusBadRequest, "项目当前状态异常")
		return
	}
	if ts := strings.TrimSpace(in.TargetStatus); ts != "" && ts != nextStatus {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("仅允许由 %s 推进至 %s", row.Status, nextStatus))
		return
	}

	updates := map[string]any{"status": nextStatus}
	if in.ActualSaveKwhYr != nil {
		if *in.ActualSaveKwhYr < 0 {
			resp.Fail(c, http.StatusBadRequest, "实测年节电量不能为负数")
			return
		}
		updates["actual_save_kwh_yr"] = t45CarbonRound2(*in.ActualSaveKwhYr)
	}
	if in.ActualReduceTco2eYr != nil {
		if *in.ActualReduceTco2eYr < 0 {
			resp.Fail(c, http.StatusBadRequest, "实测年减排量不能为负数")
			return
		}
		updates["actual_reduce_tco2e_yr"] = t45CarbonRound2(*in.ActualReduceTco2eYr)
	}
	if in.MrvBasis != nil {
		updates["mrv_basis"] = t45CarbonClip(*in.MrvBasis, 512)
	}
	if err := h.DB.Model(&row).Updates(updates).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "推进技改项目阶段失败")
		return
	}
	h.DB.First(&row, id)
	pnames := t45CarbonPlantMap(h.DB, []uint{row.PlantID})
	t45CarbonFillProj(&row, pnames)
	resp.OK(c, row)
}

func (h *H) t45CarbonProjMrvVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45CarbonID(c)
	if !ok {
		return
	}
	var row T45EnergySavingProject
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "节能技改项目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权核验该厂站技改项目")
		return
	}
	// 硬门禁：必须处于 verifying 状态
	if row.Status != "verifying" {
		resp.Fail(c, http.StatusBadRequest, "仅处于 verifying(MRV核验中) 状态的项目允许提交 MRV 核验")
		return
	}
	var in struct {
		ActualSaveKwhYr     *float64 `json:"actualSaveKwhYr"`
		ActualReduceTco2eYr *float64 `json:"actualReduceTco2eYr"`
		MrvBasis            string   `json:"mrvBasis"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	basis := t45CarbonClip(in.MrvBasis, 512)
	if basis == "" {
		basis = strings.TrimSpace(row.MrvBasis)
	}
	if basis == "" {
		resp.Fail(c, http.StatusBadRequest, "MRV核验须填写非空核验依据(MrvBasis)")
		return
	}
	actualReduce := row.ActualReduceTco2eYr
	if in.ActualReduceTco2eYr != nil {
		actualReduce = *in.ActualReduceTco2eYr
	}
	if actualReduce <= 0 || math.IsNaN(actualReduce) || math.IsInf(actualReduce, 0) {
		resp.Fail(c, http.StatusBadRequest, "MRV核验实测年减排量(ActualReduceTco2eYr)须大于 0")
		return
	}
	actualSave := row.ActualSaveKwhYr
	if in.ActualSaveKwhYr != nil {
		if *in.ActualSaveKwhYr < 0 {
			resp.Fail(c, http.StatusBadRequest, "实测年节电量不能为负数")
			return
		}
		actualSave = *in.ActualSaveKwhYr
	}
	actor := t45CarbonActor(c)
	now := bizNow()
	if err := h.DB.Model(&row).Updates(map[string]any{
		"actual_save_kwh_yr":     t45CarbonRound2(actualSave),
		"actual_reduce_tco2e_yr": t45CarbonRound2(actualReduce),
		"mrv_basis":              basis,
		"status":                 "verified",
		"verified_by":            actor,
		"verified_at":            &now,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "MRV核验确认失败")
		return
	}
	h.DB.First(&row, id)
	pnames := t45CarbonPlantMap(h.DB, []uint{row.PlantID})
	t45CarbonFillProj(&row, pnames)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等演示数据初始化

// PolishT45CarbonDemoData 幂等写入苏州水务双碳排放核算、绿电抵扣与技改 MRV 演示数据。
// 空库守卫：当不存在 model.Plant 表或无厂站记录时直接返回 nil，不写入任何数据。
func PolishT45CarbonDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}

	if err := db.AutoMigrate(
		&T45CarbonFactor{},
		&T45CarbonInventory{},
		&T45GreenEnergyLedger{},
		&T45EnergySavingProject{},
	); err != nil {
		return err
	}

	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}
	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc).AddDate(0, -1, 0).Format("2006-01")
	twoMonthsAgo := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc).AddDate(0, -2, 0).Format("2006-01")
	lockedTime := time.Date(now.Year(), now.Month(), 1, 9, 0, 0, 0, bizLoc)
	certifiedTime := now.Add(-24 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 碳排放因子版本库（7 个锁定生效 + 1 个已废止历史电网因子）
		factorSeeds := []T45CarbonFactor{
			{
				FactorCode: "EF-GRID-EC",
				VersionTag: "v2022.1",
				Category:   "grid_power",
				Name:       "华东区域电网平均二氧化碳排放因子（历史版）",
				Value:      0.5810,
				Unit:       "kgCO2e/kWh",
				SourceDoc:  "生态环境部 2022 年度全国电网平均排放因子",
				Status:     "deprecated",
				LockedBy:   "集团双碳专员",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-GRID-EC",
				VersionTag: "v2024.1",
				Category:   "grid_power",
				Name:       "华东区域电网平均二氧化碳排放因子",
				Value:      0.5703,
				Unit:       "kgCO2e/kWh",
				SourceDoc:  "2024国家电网华东区域排放因子公告",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-CH4-COD",
				VersionTag: "v2019.1",
				Category:   "ch4_cod",
				Name:       "城镇污水处理甲烷综合排放因子（按COD削减）",
				Value:      0.2100,
				Unit:       "kgCO2e/kgCOD",
				SourceDoc:  "IPCC 2019 国家温室气体清单指南修订版",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-N2O-TN",
				VersionTag: "v2019.1",
				Category:   "n2o_tn",
				Name:       "生物脱氮氧化亚氮综合排放因子（按TN削减）",
				Value:      2.1500,
				Unit:       "kgCO2e/kgTN",
				SourceDoc:  "IPCC 2019 国家温室气体清单指南修订版",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-CHEM-PAC",
				VersionTag: "v2024.1",
				Category:   "chem_pac",
				Name:       "聚合氯化铝 PAC 隐含碳排放因子",
				Value:      1.1200,
				Unit:       "kgCO2e/kg",
				SourceDoc:  "中国城镇供水排水协会双碳核算指南(2024)",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-CHEM-PAM",
				VersionTag: "v2024.1",
				Category:   "chem_pam",
				Name:       "阳离子聚丙烯酰胺 PAM 隐含碳排放因子",
				Value:      1.4500,
				Unit:       "kgCO2e/kg",
				SourceDoc:  "中国城镇供水排水协会双碳核算指南(2024)",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-CHEM-CARB",
				VersionTag: "v2024.1",
				Category:   "chem_carbon",
				Name:       "乙酸钠外加碳源隐含碳排放因子",
				Value:      1.0800,
				Unit:       "kgCO2e/kg",
				SourceDoc:  "中国城镇供水排水协会双碳核算指南(2024)",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
			{
				FactorCode: "EF-CHEM-NAOCL",
				VersionTag: "v2024.1",
				Category:   "chem_naocl",
				Name:       "次氯酸钠消毒剂隐含碳排放因子",
				Value:      0.9200,
				Unit:       "kgCO2e/kg",
				SourceDoc:  "中国城镇供水排水协会双碳核算指南(2024)",
				Status:     "locked",
				LockedBy:   "集团双碳主管",
				LockedAt:   &lockedTime,
			},
		}
		for _, f := range factorSeeds {
			var cnt int64
			if err := tx.Model(&T45CarbonFactor{}).Where("factor_code = ? AND version_tag = ?", f.FactorCode, f.VersionTag).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&f).Error; err != nil {
					return err
				}
			}
		}

		// 载入当前锁定因子
		lockedMap, _ := t45CarbonLoadLockedFactors(tx)
		gridVal := t45CarbonDefaultGridFactor
		if gf, ok := lockedMap["grid_power"]; ok {
			gridVal = gf.Value
		}

		// 2. 绿电/沼气CHP/水源热泵核证抵扣台账（6 条：5 条已核证 + 1 条待核证草稿）
		p0, p1, p2 := pAt(0), pAt(1), pAt(2)
		greenSeeds := []T45GreenEnergyLedger{
			{
				LedgerCode:     "GRN-202612-01",
				PlantID:        p0.ID,
				Month:          curMonth,
				SourceType:     "pv",
				InstalledKw:    2400,
				GeneratedKwh:   216500,
				MaxPossibleKwh: t45CarbonRound2(2400 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(216500 * gridVal / 1000.0),
				CertNo:         "SZ-GEC-2026-0101",
				Verified:       true,
				VerifiedBy:     "苏州电力交易核证员",
				VerifiedAt:     &certifiedTime,
				Status:         "verified",
			},
			{
				LedgerCode:     "GRN-202612-02",
				PlantID:        p0.ID,
				Month:          curMonth,
				SourceType:     "biogas_chp",
				InstalledKw:    800,
				GeneratedKwh:   295000,
				MaxPossibleKwh: t45CarbonRound2(800 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(295000 * gridVal / 1000.0),
				CertNo:         "SZ-CHP-2026-0102",
				Verified:       true,
				VerifiedBy:     "苏州电力交易核证员",
				VerifiedAt:     &certifiedTime,
				Status:         "verified",
			},
			{
				LedgerCode:     "GRN-202612-03",
				PlantID:        p1.ID,
				Month:          curMonth,
				SourceType:     "heat_pump",
				InstalledKw:    600,
				GeneratedKwh:   182000,
				MaxPossibleKwh: t45CarbonRound2(600 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(182000 * gridVal / 1000.0),
				CertNo:         "SZ-HP-2026-0103",
				Verified:       true,
				VerifiedBy:     "能源审计师周敏",
				VerifiedAt:     &certifiedTime,
				Status:         "verified",
			},
			{
				LedgerCode:     "GRN-202612-04",
				PlantID:        p2.ID,
				Month:          curMonth,
				SourceType:     "pv",
				InstalledKw:    650,
				GeneratedKwh:   58400,
				MaxPossibleKwh: t45CarbonRound2(650 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(58400 * gridVal / 1000.0),
				CertNo:         "",
				Verified:       false,
				Status:         "draft",
			},
			{
				LedgerCode:     "GRN-202611-05",
				PlantID:        p0.ID,
				Month:          prevMonth,
				SourceType:     "pv",
				InstalledKw:    2400,
				GeneratedKwh:   198200,
				MaxPossibleKwh: t45CarbonRound2(2400 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(198200 * gridVal / 1000.0),
				CertNo:         "SZ-GEC-2026-0091",
				Verified:       true,
				VerifiedBy:     "苏州电力交易核证员",
				VerifiedAt:     &certifiedTime,
				Status:         "verified",
			},
			{
				LedgerCode:     "GRN-202611-06",
				PlantID:        p1.ID,
				Month:          prevMonth,
				SourceType:     "biogas_chp",
				InstalledKw:    600,
				GeneratedKwh:   164000,
				MaxPossibleKwh: t45CarbonRound2(600 * t45CarbonHoursPerMonthMax),
				AvoidedTco2e:   t45CarbonRound4(164000 * gridVal / 1000.0),
				CertNo:         "SZ-CHP-2026-0092",
				Verified:       true,
				VerifiedBy:     "能源审计师周敏",
				VerifiedAt:     &certifiedTime,
				Status:         "verified",
			},
		}
		for _, g := range greenSeeds {
			var cnt int64
			if err := tx.Model(&T45GreenEnergyLedger{}).Where("ledger_code = ?", g.LedgerCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&g).Error; err != nil {
					return err
				}
			}
		}

		// 3. 厂站月度碳盘查核算单（6 条，覆盖 certified / submitted / draft），水量与一本账对齐并数学闭环重算
		t45CarbonElapsedDays := func(monthStr string) int {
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
		t45CarbonResolveMonthData := func(pl model.Plant, monthStr string, loadFactor float64) (inflowWan, powerKwh, pacKg, carbonKg float64, sources []string) {
			cap := pl.Capacity
			if cap <= 0 {
				cap = 10.0
			}
			// 优先级 1：t29b4_monthly_reports
			if tx.Migrator().HasTable(&T29b4MonthlyReport{}) {
				var mr T29b4MonthlyReport
				if err := tx.Where("plant_id = ? AND month = ?", pl.ID, monthStr).Limit(1).Find(&mr).Error; err == nil && mr.ID != 0 && mr.InflowTotal != nil && *mr.InflowTotal > 0 {
					inflowWan = t45CarbonRound2(*mr.InflowTotal / 10000.0)
					if mr.PowerTotal != nil && *mr.PowerTotal > 0 {
						powerKwh = t45CarbonRound2(*mr.PowerTotal)
					}
					if mr.PacTotal != nil && *mr.PacTotal > 0 {
						pacKg = t45CarbonRound2(*mr.PacTotal)
					}
					if mr.CarbonTotal != nil && *mr.CarbonTotal > 0 {
						carbonKg = t45CarbonRound2(*mr.CarbonTotal)
					}
					sources = append(sources, "t29b4_monthly_reports")
				}
			}
			// 优先级 2：t45_env_exec_reports（monthly）
			if inflowWan <= 0 && tx.Migrator().HasTable(&T45EnvExecReport{}) {
				var er T45EnvExecReport
				if err := tx.Where("plant_id = ? AND period_type = ? AND period_label = ?", pl.ID, "monthly", monthStr).Limit(1).Find(&er).Error; err == nil && er.ID != 0 && er.InflowWanM3 > 0 {
					inflowWan = t45CarbonRound2(er.InflowWanM3)
					sources = append(sources, "t45_env_exec_reports")
				}
			}
			// 优先级 3：按真实产能 × 已过天数 × 负荷率估算（当月绝不超已过天数满负荷）
			if inflowWan <= 0 {
				inflowWan = t45CarbonRound2(cap * float64(t45CarbonElapsedDays(monthStr)) * loadFactor)
				sources = append(sources, "capacity_elapsed_est")
			}
			if powerKwh <= 0 {
				powerKwh = t45CarbonRound2(inflowWan * 10000.0 * 0.295)
			}
			if pacKg <= 0 {
				pacKg = t45CarbonRound2(inflowWan * 10000.0 * 0.013)
			}
			if carbonKg <= 0 {
				carbonKg = t45CarbonRound2(inflowWan * 10000.0 * 0.015)
			}
			return
		}
		type invSeed struct {
			code, month, status, subBy, certBy string
			plant                              model.Plant
			loadFactor                         float64
		}
		invSeeds := []invSeed{
			{code: "INV-202612-PJ", plant: p0, month: curMonth, loadFactor: 0.81, status: "submitted", subBy: "王工"},
			{code: "INV-202612-02", plant: p1, month: curMonth, loadFactor: 0.81, status: "certified", subBy: "陈工", certBy: "环保总师林华"},
			{code: "INV-202612-03", plant: p2, month: curMonth, loadFactor: 0.80, status: "draft"},
			{code: "INV-202611-PJ", plant: p0, month: prevMonth, loadFactor: 0.82, status: "certified", subBy: "王工", certBy: "环保总师林华"},
			{code: "INV-202611-02", plant: p1, month: prevMonth, loadFactor: 0.82, status: "certified", subBy: "陈工", certBy: "环保总师林华"},
			{code: "INV-202610-PJ", plant: p0, month: twoMonthsAgo, loadFactor: 0.80, status: "certified", subBy: "王工", certBy: "环保总师林华"},
		}
		for _, sd := range invSeeds {
			inflow, power, pac, carbon, srcs := t45CarbonResolveMonthData(sd.plant, sd.month, sd.loadFactor)
			cod := t45CarbonRound2(inflow * 2.10)   // 按平均削减 ~210 mg/L 核算
			tn := t45CarbonRound2(inflow * 0.28)    // 按平均削减 ~28 mg/L 核算
			pam := t45CarbonRound2(inflow * 5.0)    // 0.5 mg/L
			naocl := t45CarbonRound2(inflow * 40.0) // 4.0 mg/L

			ch4 := t45CarbonRound4(cod * lockedMap["ch4_cod"].Value)
			n2o := t45CarbonRound4(tn * lockedMap["n2o_tn"].Value)
			pwr := t45CarbonRound4(power * lockedMap["grid_power"].Value / 1000.0)
			p1c := t45CarbonRound4(pac * lockedMap["chem_pac"].Value / 1000.0)
			p2c := t45CarbonRound4(pam * lockedMap["chem_pam"].Value / 1000.0)
			cb := t45CarbonRound4(carbon * lockedMap["chem_carbon"].Value / 1000.0)
			nc := t45CarbonRound4(naocl * lockedMap["chem_naocl"].Value / 1000.0)
			chem := t45CarbonRound4(p1c + p2c + cb + nc)
			gross := t45CarbonRound4(ch4 + n2o + pwr + chem)

			var vGreens []T45GreenEnergyLedger
			tx.Where("plant_id = ? AND month = ? AND status = ? AND verified = ?", sd.plant.ID, sd.month, "verified", true).Find(&vGreens)
			offset := 0.0
			gSnaps := make([]t45CarbonGreenSnap, 0, len(vGreens))
			for _, g := range vGreens {
				offset += g.AvoidedTco2e
				gSnaps = append(gSnaps, t45CarbonGreenSnap{
					LedgerCode:   g.LedgerCode,
					SourceType:   g.SourceType,
					GeneratedKwh: g.GeneratedKwh,
					AvoidedTco2e: g.AvoidedTco2e,
					CertNo:       g.CertNo,
				})
			}
			offset = t45CarbonRound4(offset)
			net := t45CarbonRound4(gross - offset)
			intensity := 0.0
			if inflow > 0 {
				intensity = t45CarbonRound4(net * 0.1 / inflow)
			}
			neutrality := 0.0
			if gross > 0 {
				neutrality = t45CarbonRound2(offset / gross * 100.0)
			}
			fSnaps := map[string]t45CarbonFactorSnap{}
			for cat, f := range lockedMap {
				fSnaps[cat] = t45CarbonFactorSnap{
					FactorCode: f.FactorCode,
					VersionTag: f.VersionTag,
					Category:   f.Category,
					Name:       f.Name,
					Value:      f.Value,
					Unit:       f.Unit,
					SourceDoc:  f.SourceDoc,
				}
			}
			snapBytes, _ := json.Marshal(t45CarbonInvSnapshot{
				Month:        sd.month,
				CalculatedAt: lockedTime.Format("2006-01-02 15:04:05"),
				DataSources:  srcs,
				FormulaDesc:  "净排放 = 直接(CH4 + N2O) + 间接(外购电 + 四类药剂) - 已核证绿电抵扣",
				Factors:      fSnaps,
				ChemDetail:   map[string]float64{"pacTco2e": p1c, "pamTco2e": p2c, "carbonTco2e": cb, "naoclTco2e": nc},
				GreenLedgers: gSnaps,
			})

			var existing T45CarbonInventory
			tx.Where("inv_code = ?", sd.code).Limit(1).Find(&existing)
			if existing.ID == 0 {
				var certAt *time.Time
				if sd.status == "certified" {
					tCopy := certifiedTime
					certAt = &tCopy
				}
				inv := T45CarbonInventory{
					InvCode:            sd.code,
					PlantID:            sd.plant.ID,
					Month:              sd.month,
					InflowWanM3:        inflow,
					PowerKwh:           power,
					CodRemovedT:        cod,
					TnRemovedT:         tn,
					PacKg:              pac,
					PamKg:              pam,
					CarbonKg:           carbon,
					NaoclKg:            naocl,
					DirectCh4Tco2e:     ch4,
					DirectN2oTco2e:     n2o,
					IndirectPowerTco2e: pwr,
					IndirectChemTco2e:  chem,
					GrossTco2e:         gross,
					GreenOffsetTco2e:   offset,
					NetTco2e:           net,
					IntensityKgPerM3:   intensity,
					NeutralityPct:      neutrality,
					FactorSnapshotJson: string(snapBytes),
					Status:             sd.status,
					SubmittedBy:        sd.subBy,
					CertifiedBy:        sd.certBy,
					CertifiedAt:        certAt,
				}
				if err := tx.Create(&inv).Error; err != nil {
					return err
				}
			} else {
				upd := map[string]any{
					"plant_id":             sd.plant.ID,
					"month":                sd.month,
					"inflow_wan_m3":        inflow,
					"power_kwh":            power,
					"cod_removed_t":        cod,
					"tn_removed_t":         tn,
					"pac_kg":               pac,
					"pam_kg":               pam,
					"carbon_kg":            carbon,
					"naocl_kg":             naocl,
					"direct_ch4_tco2e":     ch4,
					"direct_n2o_tco2e":     n2o,
					"indirect_power_tco2e": pwr,
					"indirect_chem_tco2e":  chem,
					"gross_tco2e":          gross,
					"green_offset_tco2e":   offset,
					"net_tco2e":            net,
					"intensity_kg_per_m3":  intensity,
					"neutrality_pct":       neutrality,
					"factor_snapshot_json": string(snapBytes),
				}
				if err := tx.Model(&existing).Updates(upd).Error; err != nil {
					return err
				}
			}
		}

		// 4. 节能降碳技改项目与 MRV 核验台账（5 条，覆盖 5 类技改与 4 种状态）
		projSeeds := []T45EnergySavingProject{
			{
				ProjCode:              "PRJ-ES-2026-01",
				PlantID:               p0.ID,
				ProjName:              "平江厂二期生化池 DO-氨氮精准曝气闭环改造",
				Category:              "精准曝气",
				InvestWan:             185,
				ExpectedSaveKwhYr:     920000,
				ExpectedReduceTco2eYr: 524.68,
				ActualSaveKwhYr:       968000,
				ActualReduceTco2eYr:   552.05,
				MrvBasis:              "依据 GB/T 28750 节能量测量和验证技术通则，对比改造前后 12 个月 SCADA 鼓风机电表计量与进水 COD/NH3-N 负荷归一化报告（MRV-SZ-2026-01）。",
				Status:                "verified",
				VerifiedBy:            "第三方核证机构-华东碳研",
				VerifiedAt:            &certifiedTime,
			},
			{
				ProjCode:              "PRJ-ES-2026-02",
				PlantID:               p1.ID,
				ProjName:              "阳澄厂 2# 高效磁悬浮离心鼓风机替代项目",
				Category:              "高效磁悬浮风机",
				InvestWan:             260,
				ExpectedSaveKwhYr:     1150000,
				ExpectedReduceTco2eYr: 655.85,
				ActualSaveKwhYr:       1085000,
				ActualReduceTco2eYr:   618.78,
				MrvBasis:              "已完成 90 天满负荷运行测试及电表比对记录，待第三方复核签章。",
				Status:                "verifying",
			},
			{
				ProjCode:              "PRJ-ES-2026-03",
				PlantID:               p2.ID,
				ProjName:              "虎丘厂二沉池柔性支架光伏扩建工程（800kWp）",
				Category:              "光伏扩建",
				InvestWan:             310,
				ExpectedSaveKwhYr:     840000,
				ExpectedReduceTco2eYr: 479.05,
				Status:                "implementing",
			},
			{
				ProjCode:              "PRJ-ES-2026-04",
				PlantID:               p0.ID,
				ProjName:              "进水提升泵房高压变频群控改造",
				Category:              "泵组变频",
				InvestWan:             128,
				ExpectedSaveKwhYr:     460000,
				ExpectedReduceTco2eYr: 262.34,
				Status:                "planned",
			},
			{
				ProjCode:              "PRJ-ES-2026-05",
				PlantID:               p1.ID,
				ProjName:              "出水余热污水源热泵供暖制冷联供站",
				Category:              "热泵余热",
				InvestWan:             420,
				ExpectedSaveKwhYr:     1380000,
				ExpectedReduceTco2eYr: 787.01,
				ActualSaveKwhYr:       1412000,
				ActualReduceTco2eYr:   805.26,
				MrvBasis:              "采用热量表与压缩机电耗表双向监测，全年 COP 均值达 4.18，核证报告编号 MRV-SZ-2026-02。",
				Status:                "verified",
				VerifiedBy:            "第三方核证机构-华东碳研",
				VerifiedAt:            &certifiedTime,
			},
		}
		for _, pr := range projSeeds {
			var cnt int64
			if err := tx.Model(&T45EnergySavingProject{}).Where("proj_code = ?", pr.ProjCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&pr).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
