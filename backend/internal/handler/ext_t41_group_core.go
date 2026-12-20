package handler

// T41-08 集团管控与中台底座：涉水工程转固、按效业财结算、EAM 三模预防性维护，以及物联在线率演示校准。
// 路由自注册到 /api/biz/t41-group，只使用 GET / POST / PUT。
// 物联在线率口径与 /api/iot/overview 一致：iot_device.online 为真，且 last_seen 落在产品最短采集周期的 3 倍以内
// （缺省周期 60 秒，见 iotDeviceOnline）。本文件只校准已有演示心跳，不改物联网 handler，也不新建物联表。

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

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41GroupCore(a) })
}

// ---------------------------------------------------------------- 模型

// T41WaterProject 涉水工程全周期台账。
type T41WaterProject struct {
	model.Base
	ProjCode           string  `gorm:"size:64;uniqueIndex" json:"projCode"`
	ProjName           string  `gorm:"size:128" json:"projName"`
	PlantID            uint    `gorm:"index" json:"plantId"`
	ProjType           string  `gorm:"size:32;index" json:"projType"` // 水厂扩建|管网改造|提标改造|泵站新建|智慧水务
	BudgetWan          float64 `json:"budgetWan"`
	ContractWan        float64 `json:"contractWan"`
	ChangeAccumWan     float64 `json:"changeAccumWan"`
	PaidWan            float64 `json:"paidWan"`
	BudgetLight        string  `gorm:"size:16;index" json:"budgetLight"` // green|yellow|red
	ProgressPct        float64 `json:"progressPct"`
	Status             string  `gorm:"size:32;index" json:"status"` // planning|building|completed|accepted|transferred
	AssetEquipSpec     string  `gorm:"size:4000" json:"assetEquipSpec"`
	TransferredToAsset bool    `json:"transferredToAsset"`
	TransferredCount   int     `json:"transferredCount"`
	AssetPrefix        string  `gorm:"size:64" json:"assetPrefix"`
}

func (T41WaterProject) TableName() string { return "t41_water_projects" }

// T41ProjectChange 工程设计变更签证。
type T41ProjectChange struct {
	model.Base
	ProjectID       uint    `gorm:"index" json:"projectId"`
	ChangeCode      string  `gorm:"size:64;uniqueIndex" json:"changeCode"`
	Reason          string  `gorm:"size:512" json:"reason"`
	AmountWan       float64 `json:"amountWan"`
	GroupApproved   bool    `json:"groupApproved"`
	GroupApproveRef string  `gorm:"size:128" json:"groupApproveRef"`
	Status          string  `gorm:"size:16;index" json:"status"` // pending|approved|rejected
	Applicant       string  `gorm:"size:64" json:"applicant"`
	Approver        string  `gorm:"size:64" json:"approver"`
}

func (T41ProjectChange) TableName() string { return "t41_project_changes" }

// T41ProjectPayment 工程进度款支付。
type T41ProjectPayment struct {
	model.Base
	ProjectID    uint    `gorm:"index" json:"projectId"`
	PayCode      string  `gorm:"size:64;uniqueIndex" json:"payCode"`
	Milestone    string  `gorm:"size:128" json:"milestone"`
	PayAmountWan float64 `json:"payAmountWan"`
	PayRatioPct  float64 `json:"payRatioPct"`
	PayDate      string  `gorm:"size:20" json:"payDate"`
	Status       string  `gorm:"size:16;index" json:"status"` // pending|paid
	Handler      string  `gorm:"size:64" json:"handler"`
}

func (T41ProjectPayment) TableName() string { return "t41_project_payments" }

// T41FinanceSettlement 按效水费结算单。实付由服务端核算，不采信客户端总额。
type T41FinanceSettlement struct {
	model.Base
	SettleCode    string  `gorm:"size:64;uniqueIndex" json:"settleCode"`
	PlantID       uint    `gorm:"index" json:"plantId"`
	PeriodMonth   string  `gorm:"size:7;index" json:"periodMonth"`
	VolumeWanT    float64 `json:"volumeWanT"`
	BasePriceYuan float64 `json:"basePriceYuan"`
	QualityFactor float64 `json:"qualityFactor"`
	PenaltyYuan   float64 `json:"penaltyYuan"`
	TotalFeeWan   float64 `json:"totalFeeWan"`
	Status        string  `gorm:"size:16;index" json:"status"` // draft|confirmed|settled
	Creator       string  `gorm:"size:64" json:"creator"`
	Confirmer     string  `gorm:"size:64" json:"confirmer"`
}

func (T41FinanceSettlement) TableName() string { return "t41_finance_settlements" }

// T41FinancePowerBill 峰谷平电费与吨水电耗。吨水电耗、吨水费用由服务端核算。
type T41FinancePowerBill struct {
	model.Base
	PlantID          uint    `gorm:"index" json:"plantId"`
	PeriodMonth      string  `gorm:"size:7;index" json:"periodMonth"`
	PeakKwh          float64 `json:"peakKwh"`
	FlatKwh          float64 `json:"flatKwh"`
	ValleyKwh        float64 `json:"valleyKwh"`
	TotalKwh         float64 `json:"totalKwh"`
	PeakFeeYuan      float64 `json:"peakFeeYuan"`
	FlatFeeYuan      float64 `json:"flatFeeYuan"`
	ValleyFeeYuan    float64 `json:"valleyFeeYuan"`
	TotalFeeYuan     float64 `json:"totalFeeYuan"`
	WaterVolumeWanT  float64 `json:"waterVolumeWanT"`
	UnitKwhPerT      float64 `json:"unitKwhPerT"`
	UnitCostYuanPerT float64 `json:"unitCostYuanPerT"`
	Status           string  `gorm:"size:16;index" json:"status"` // draft|checked
}

func (T41FinancePowerBill) TableName() string { return "t41_finance_power_bills" }

// T41EamSpecialEquip 特种设备定检台账。
type T41EamSpecialEquip struct {
	model.Base
	PlantID         uint      `gorm:"index" json:"plantId"`
	EquipCode       string    `gorm:"size:64;uniqueIndex" json:"equipCode"`
	EquipName       string    `gorm:"size:128" json:"equipName"`
	SpecCategory    string    `gorm:"size:32;index" json:"specCategory"` // 压力容器|起重机械|锅炉管道|防爆电气
	CertNo          string    `gorm:"size:64" json:"certNo"`
	LastInspectAt   time.Time `json:"lastInspectAt"`
	NextInspectAt   time.Time `gorm:"index" json:"nextInspectAt"`
	InspectOrg      string    `gorm:"size:128" json:"inspectOrg"`
	Status          string    `gorm:"size:16;index" json:"status"` // valid|expiring|expired
	LastPmOrderCode string    `gorm:"size:64" json:"lastPmOrderCode"`
}

func (T41EamSpecialEquip) TableName() string { return "t41_eam_special_equips" }

// ---------------------------------------------------------------- 路由

func (h *H) registerT41GroupCore(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T41WaterProject{},
			&T41ProjectChange{},
			&T41ProjectPayment{},
			&T41FinanceSettlement{},
			&T41FinancePowerBill{},
			&T41EamSpecialEquip{},
		); err != nil {
			fmt.Println("t41 group core automigrate:", err)
		}
	}
	g := a.Group("/biz/t41-group", h.bizAudit(), h.bizLoad())
	// 工程建设与转固子组（project 菜单 + project.edit 写权限）
	gp := g.Group("", bizMenuGuard("project"))
	needProj := bizNeed("project.edit")
	bizR(gp, "GET", "/projects", "涉水工程列表", h.t41Projects)
	bizR(gp, "POST", "/projects", "新建涉水工程", needProj, h.t41ProjectCreate)
	bizR(gp, "GET", "/projects/:id", "涉水工程详情", h.t41ProjectGet)
	bizR(gp, "PUT", "/projects/:id", "更新涉水工程", needProj, h.t41ProjectUpdate)
	bizR(gp, "POST", "/projects/:id/accept", "竣工验收合格", needProj, h.t41ProjectAccept)
	bizR(gp, "POST", "/projects/:id/transfer-assets", "竣工一键转固", needProj, h.t41ProjectTransfer)
	bizR(gp, "GET", "/projects/:id/assets", "已转固设备资产", h.t41ProjectAssetList)
	bizR(gp, "GET", "/changes", "设计变更列表", h.t41Changes)
	bizR(gp, "POST", "/changes", "登记设计变更", needProj, h.t41ChangeCreate)
	bizR(gp, "POST", "/changes/:id/approve", "批准设计变更", needProj, h.t41ChangeApprove)
	bizR(gp, "POST", "/changes/:id/reject", "驳回设计变更", needProj, h.t41ChangeReject)
	bizR(gp, "GET", "/payments", "进度款列表", h.t41Payments)
	bizR(gp, "POST", "/payments", "登记进度款", needProj, h.t41PaymentCreate)
	bizR(gp, "PUT", "/payments/:id", "进度款支付", needProj, h.t41PaymentUpdate)
	// 业财结算、电费、绩效与 PM 扫描子组（finance 菜单 + finance.edit/finance.approve/assess.score 写权限）
	gf := g.Group("", bizMenuGuard("finance"))
	needFin := bizNeedAny("finance.edit", "finance.approve", "assess.score")
	bizR(gf, "GET", "/settlements", "按效水费结算列表", h.t41Settlements)
	bizR(gf, "POST", "/settlements", "生成按效水费结算", needFin, h.t41SettlementCreate)
	bizR(gf, "PUT", "/settlements/:id", "确认或办结结算", needFin, h.t41SettlementUpdate)
	bizR(gf, "GET", "/power-bills", "峰谷平电费列表", h.t41PowerBills)
	bizR(gf, "POST", "/power-bills", "登记峰谷平电费", needFin, h.t41PowerBillCreate)
	bizR(gf, "PUT", "/power-bills/:id", "电费对账确认", needFin, h.t41PowerBillUpdate)
	bizR(gf, "GET", "/assess-autofill", "多表绩效自动取数", h.t41AssessAutofill)
	bizR(gf, "POST", "/assess-autofill", "多表绩效自动取数", needFin, h.t41AssessAutofill)
	bizR(gf, "GET", "/special-equips", "特种设备定检台账", h.t41SpecialEquips)
	bizR(gf, "POST", "/special-equips", "登记特种设备", needFin, h.t41SpecialEquipCreate)
	bizR(gf, "PUT", "/special-equips/:id", "更新特种设备定检", needFin, h.t41SpecialEquipUpdate)
	bizR(gf, "POST", "/pm-scan", "EAM三模预防性维护扫描", needFin, h.t41PMScan)
}

// ---------------------------------------------------------------- 常量与小工具

var (
	errT41NotAccepted = errors.New("工程尚未竣工验收合格，不能转固")
	errT41Already     = errors.New("工程已转固，禁止重复生成设备资产")
	errT41BadSpec     = errors.New("待转固设备清单不是合法 JSON")
	errT41State       = errors.New("记录状态已变化，请刷新后重试")
)

var t41ProjTypes = map[string]bool{
	"水厂扩建": true, "管网改造": true, "提标改造": true, "泵站新建": true, "智慧水务": true,
}

var t41OpenProjStatus = map[string]bool{
	"planning": true, "building": true, "completed": true, "accepted": true,
}

var t41SpecCategory = map[string]bool{
	"压力容器": true, "起重机械": true, "锅炉管道": true, "防爆电气": true,
}

var t41PMOpenStatus = []string{"pending", "processing", "review"}

var t41GroupSeq uint32

func t41GroupCode(prefix string) string {
	n := atomic.AddUint32(&t41GroupSeq, 1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, time.Now().Format("060102150405"), n)
}

func t41GroupRound(v float64, n int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

func t41Clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n])
}

func t41GroupID(c *gin.Context) (uint, bool) {
	n, err := strconv.Atoi(c.Param("id"))
	if err != nil || n <= 0 {
		return 0, false
	}
	return uint(n), true
}

func t41AllowPlant(c *gin.Context, pid uint) bool {
	if pid == 0 {
		return false
	}
	return bizHasPlant(bizGet(c).sc, pid)
}

func t41GroupActor(c *gin.Context) string {
	name := strings.TrimSpace(bizGet(c).User.Name)
	if name == "" {
		return "系统"
	}
	return name
}

func t41GroupBind(c *gin.Context, out any) bool {
	if c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(out); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是合法 JSON")
		return false
	}
	return true
}

func t41GroupReady(c *gin.Context, h *H) bool {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusInternalServerError, "数据库未就绪")
		return false
	}
	return true
}

// t41Ratio 承诺额 / 批复概算。概算不大于 0 时不算比率，避免把缺概算伪装成 0%。
func t41Ratio(num, den float64) (float64, bool) {
	if den <= 0 || math.IsNaN(num) || math.IsInf(num, 0) {
		return 0, false
	}
	return t41GroupRound(num/den, 4), true
}

// t41Light 超过 90% 黄灯，超过 100% 红灯，其余绿灯。
func t41Light(ratio float64, has bool) string {
	if !has || ratio > 1 {
		return "red"
	}
	if ratio > 0.9 {
		return "yellow"
	}
	return "green"
}

func t41Pct(num, den int) *float64 {
	if den <= 0 {
		return nil
	}
	v := t41GroupRound(float64(num)/float64(den)*100, 2)
	return &v
}

func t41Avg(vals []float64) *float64 {
	if len(vals) == 0 {
		return nil
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	v := t41GroupRound(sum/float64(len(vals)), 4)
	return &v
}

// t41PowerScore 吨水电耗得分：≤0.30 kWh/t 为 100 分，≥0.80 为 40 分，中间线性内插。
func t41PowerScore(unit float64) float64 {
	if unit <= 0.30 {
		return 100
	}
	if unit >= 0.80 {
		return 40
	}
	return t41GroupRound(100-(unit-0.30)/0.50*60, 2)
}

func t41Month(s string) (string, bool) {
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

func t41GroupParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, true
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02 15:04", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func t41EquipStatus(next, now time.Time) string {
	if next.IsZero() {
		return "valid"
	}
	if !next.After(now) {
		return "expired"
	}
	if !next.After(now.Add(30 * 24 * time.Hour)) {
		return "expiring"
	}
	return "valid"
}

type t41AssetItem struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Model    string  `json:"model"`
	Maker    string  `json:"maker"`
	PowerKW  float64 `json:"powerKw"`
	Critical bool    `json:"critical"`
}

func t41SpecText(raw json.RawMessage) (string, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "", nil
	}
	if s[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", errT41BadSpec
		}
		if _, err := t41ParseAssets(text); err != nil {
			return "", err
		}
		return text, nil
	}
	if _, err := t41ParseAssets(s); err != nil {
		return "", err
	}
	return s, nil
}

func t41ParseAssets(raw string) ([]t41AssetItem, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" || s == "[]" {
		return nil, nil
	}
	var items []t41AssetItem
	if err := json.Unmarshal([]byte(s), &items); err != nil {
		return nil, errT41BadSpec
	}
	return items, nil
}

func t41DefaultAssets() []t41AssetItem {
	return []t41AssetItem{
		{Code: "BLOWER-01", Name: "离心鼓风机", Category: "鼓风机", Model: "多级离心", Maker: "成套供货", PowerKW: 90, Critical: true},
		{Code: "PUMP-01", Name: "提升泵", Category: "水泵", Model: "潜水排污泵", Maker: "成套供货", PowerKW: 45, Critical: true},
		{Code: "DOSE-01", Name: "加药泵", Category: "加药泵", Model: "计量泵", Maker: "成套供货", PowerKW: 1.5, Critical: false},
	}
}

func t41DeviceCode(prefix, code string, idx int) string {
	code = t41Clip(code, 40)
	if code == "" {
		code = fmt.Sprintf("EQ-%02d", idx+1)
	}
	full := prefix + "-" + code
	if strings.HasPrefix(code, prefix+"-") {
		full = code
	}
	return t41Clip(full, 64)
}

func t41MapAssetCategory(cat string) string {
	s := strings.ToLower(strings.TrimSpace(cat))
	switch {
	case strings.Contains(s, "仪表") || strings.Contains(s, "自控") || strings.Contains(s, "传感") || strings.Contains(s, "plc") || strings.Contains(s, "scada") || strings.Contains(s, "流量"):
		return "instrument_it"
	case strings.Contains(s, "电") || strings.Contains(s, "配电") || strings.Contains(s, "变压") || strings.Contains(s, "开关"):
		return "power_equip"
	case strings.Contains(s, "管") || strings.Contains(s, "渠") || strings.Contains(s, "构筑") || strings.Contains(s, "池") || strings.Contains(s, "土建"):
		return "pipe_civil"
	default:
		return "process_equip"
	}
}

func (h *H) t41LoadProject(c *gin.Context) (T41WaterProject, bool) {
	var p T41WaterProject
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "工程编号不正确")
		return p, false
	}
	if err := h.DB.First(&p, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "工程不存在")
		return p, false
	}
	if !t41AllowPlant(c, p.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站工程")
		return p, false
	}
	return p, true
}

func (h *H) t41ProjectAssets(p T41WaterProject) []model.Device {
	var devs []model.Device
	prefix := strings.TrimSpace(p.AssetPrefix)
	if prefix == "" || !h.DB.Migrator().HasTable(&model.Device{}) {
		return devs
	}
	h.DB.Where("plant_id = ? AND code LIKE ?", p.PlantID, prefix+"-%").Order("id").Find(&devs)
	return devs
}

// ---------------------------------------------------------------- 工程台账

func (h *H) t41Projects(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41WaterProject
	q := h.DB.Model(&T41WaterProject{})
	if ids := bizGet(c).sc.PlantIDs; len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	}
	if err := q.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取工程失败")
		return
	}
	green, yellow, red := 0, 0, 0
	var budget, contract, paid, accum float64
	for _, p := range rows {
		switch p.BudgetLight {
		case "yellow":
			yellow++
		case "red":
			red++
		default:
			green++
		}
		budget += p.BudgetWan
		contract += p.ContractWan
		paid += p.PaidWan
		accum += p.ChangeAccumWan
	}
	resp.OK(c, gin.H{
		"list": rows,
		"stats": gin.H{
			"total": len(rows), "green": green, "yellow": yellow, "red": red,
			"budgetWan": t41GroupRound(budget, 4), "contractWan": t41GroupRound(contract, 4),
			"changeAccumWan": t41GroupRound(accum, 4), "paidWan": t41GroupRound(paid, 4),
		},
	})
}

func (h *H) t41ProjectGet(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	p, ok := h.t41LoadProject(c)
	if !ok {
		return
	}
	var changes []T41ProjectChange
	var pays []T41ProjectPayment
	h.DB.Where("project_id = ?", p.ID).Order("id desc").Find(&changes)
	h.DB.Where("project_id = ?", p.ID).Order("id desc").Find(&pays)
	ratio, has := t41Ratio(p.ContractWan+p.ChangeAccumWan, p.BudgetWan)
	var ratioOut any
	if has {
		ratioOut = ratio
	}
	resp.OK(c, gin.H{
		"project": p, "changes": changes, "payments": pays, "assets": h.t41ProjectAssets(p),
		"commitmentRatio": ratioOut,
	})
}

func (h *H) t41ProjectCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		ProjCode       string          `json:"projCode"`
		ProjName       string          `json:"projName"`
		PlantID        uint            `json:"plantId"`
		ProjType       string          `json:"projType"`
		BudgetWan      float64         `json:"budgetWan"`
		ContractWan    float64         `json:"contractWan"`
		ProgressPct    float64         `json:"progressPct"`
		Status         string          `json:"status"`
		AssetEquipSpec json.RawMessage `json:"assetEquipSpec"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	specText, specErr := t41SpecText(in.AssetEquipSpec)
	if specErr != nil {
		resp.Fail(c, http.StatusBadRequest, specErr.Error())
		return
	}
	in.ProjCode = t41Clip(in.ProjCode, 64)
	in.ProjName = t41Clip(in.ProjName, 128)
	in.ProjType = t41Clip(in.ProjType, 32)
	in.Status = t41Clip(in.Status, 32)
	if in.Status == "" {
		in.Status = "planning"
	}
	if in.ProjCode == "" || in.ProjName == "" || !t41ProjTypes[in.ProjType] {
		resp.Fail(c, http.StatusBadRequest, "请填写工程编号、名称，并选择工程类型")
		return
	}
	if !t41AllowPlant(c, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站立项")
		return
	}
	if in.BudgetWan <= 0 || in.ContractWan < 0 || in.ProgressPct < 0 || in.ProgressPct > 100 {
		resp.Fail(c, http.StatusBadRequest, "批复概算须大于 0，进度须在 0 到 100 之间")
		return
	}
	if !t41OpenProjStatus[in.Status] {
		resp.Fail(c, http.StatusBadRequest, "新建工程状态只能是立项、在建、完工或已验收")
		return
	}
	ratio, has := t41Ratio(in.ContractWan, in.BudgetWan)
	p := T41WaterProject{
		ProjCode: in.ProjCode, ProjName: in.ProjName, PlantID: in.PlantID, ProjType: in.ProjType,
		BudgetWan: in.BudgetWan, ContractWan: in.ContractWan, ProgressPct: in.ProgressPct,
		Status: in.Status, AssetEquipSpec: t41Clip(specText, 4000), BudgetLight: t41Light(ratio, has),
	}
	if err := h.DB.Create(&p).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "工程编号已存在或无法保存")
		return
	}
	resp.OK(c, gin.H{"project": p, "commitmentRatio": ratio})
}

func (h *H) t41ProjectUpdate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	p, ok := h.t41LoadProject(c)
	if !ok {
		return
	}
	if p.TransferredToAsset || p.Status == "transferred" {
		resp.Fail(c, http.StatusBadRequest, "已转固工程不能再改台账")
		return
	}
	var in struct {
		ProjName       string          `json:"projName"`
		ProgressPct    float64         `json:"progressPct"`
		Status         string          `json:"status"`
		AssetEquipSpec json.RawMessage `json:"assetEquipSpec"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	in.Status = t41Clip(in.Status, 32)
	if in.Status == "" {
		in.Status = p.Status
	}
	if !t41OpenProjStatus[in.Status] || in.ProgressPct < 0 || in.ProgressPct > 100 {
		resp.Fail(c, http.StatusBadRequest, "进度或状态不合法")
		return
	}
	specText, specErr := t41SpecText(in.AssetEquipSpec)
	if specErr != nil {
		resp.Fail(c, http.StatusBadRequest, specErr.Error())
		return
	}
	spec := p.AssetEquipSpec
	if strings.TrimSpace(specText) != "" {
		spec = t41Clip(specText, 4000)
	}
	name := p.ProjName
	if strings.TrimSpace(in.ProjName) != "" {
		name = t41Clip(in.ProjName, 128)
	}
	if err := h.DB.Model(&p).Updates(map[string]any{
		"proj_name": name, "progress_pct": in.ProgressPct, "status": in.Status, "asset_equip_spec": spec,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新工程失败")
		return
	}
	h.DB.First(&p, p.ID)
	resp.OK(c, gin.H{"project": p})
}

func (h *H) t41ProjectAccept(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	p, ok := h.t41LoadProject(c)
	if !ok {
		return
	}
	if p.TransferredToAsset || p.Status == "transferred" {
		resp.Fail(c, http.StatusBadRequest, "已转固工程不能重复验收")
		return
	}
	if p.Status == "accepted" {
		resp.OK(c, gin.H{"project": p, "accepted": true})
		return
	}
	if p.Status != "planning" && p.Status != "building" && p.Status != "completed" {
		resp.Fail(c, http.StatusBadRequest, "当前状态不能竣工验收")
		return
	}
	if err := h.DB.Model(&p).Updates(map[string]any{"status": "accepted", "progress_pct": 100}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "竣工验收失败")
		return
	}
	h.DB.First(&p, p.ID)
	resp.OK(c, gin.H{"project": p, "accepted": true})
}

func (h *H) t41ProjectTransfer(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "工程编号不正确")
		return
	}
	if !h.DB.Migrator().HasTable(&model.Device{}) {
		resp.Fail(c, http.StatusInternalServerError, "设备台账表不存在，不能转固")
		return
	}
	var created []model.Device
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var p T41WaterProject
		if err := tx.First(&p, id).Error; err != nil {
			return err
		}
		if !t41AllowPlant(c, p.PlantID) {
			return errT41Forbidden
		}
		if p.TransferredToAsset || p.Status == "transferred" {
			return errT41Already
		}
		if p.Status != "accepted" {
			return errT41NotAccepted
		}
		items, err := t41ParseAssets(p.AssetEquipSpec)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			items = t41DefaultAssets()
		}
		prefix := strings.TrimSpace(p.AssetPrefix)
		if prefix == "" {
			prefix = fmt.Sprintf("T41P%d", p.ID)
		}
		year := time.Now().Year()
		for i, it := range items {
			dev := model.Device{
				PlantID: p.PlantID, Code: t41DeviceCode(prefix, it.Code, i),
				Name: t41Clip(it.Name, 128), Category: t41Clip(it.Category, 32),
				Model: t41Clip(it.Model, 64), Maker: t41Clip(it.Maker, 64),
				PowerKW: it.PowerKW, Critical: it.Critical, Status: "stopped",
				Health: 100, InstallYear: year,
			}
			if dev.Name == "" {
				dev.Name = "转固设备"
			}
			if dev.Category == "" {
				dev.Category = "成套设备"
			}
			if err := tx.Create(&dev).Error; err != nil {
				return err
			}
			created = append(created, dev)
		}
		if len(created) > 0 && tx.Migrator().HasTable(&T50FixedAssetCard{}) {
			unitVal := (p.ContractWan + p.ChangeAccumWan) / float64(len(created))
			if unitVal <= 0 {
				unitVal = math.Max(10, p.BudgetWan/float64(len(created)))
			}
			unitVal = t41GroupRound(unitVal, 2)
			commDate := bizNow().Format("2006-01-02")
			custodian := t41GroupActor(c)
			for i, dev := range created {
				assetCode := t41Clip(fmt.Sprintf("FA-PRJ-%s-%d", p.ProjCode, i+1), 48)
				var exist int64
				tx.Model(&T50FixedAssetCard{}).Where("asset_code = ?", assetCode).Count(&exist)
				if exist > 0 {
					continue
				}
				card := T50FixedAssetCard{
					AssetCode:      assetCode,
					PlantID:        p.PlantID,
					AssetName:      t41Clip(dev.Name, 128),
					AssetCategory:  t41MapAssetCategory(dev.Category),
					OriginalValWan: unitVal,
					SalvageRatePct: 5,
					UsefulYears:    15,
					DepMethod:      "straight_line",
					CommissionDate: commDate,
					AssetStatus:    "in_use",
					CustodianName:  t41Clip(custodian, 64),
					Note:           t41Clip(fmt.Sprintf("工程竣工转固自动建卡（工程 %s · %s）", p.ProjCode, p.ProjName), 512),
					EquipmentID:    dev.ID,
					EquipmentCode:  t41Clip(dev.Code, 64),
					ProjectID:      p.ID,
					ProjectCode:    t41Clip(p.ProjCode, 64),
				}
				t50EamScmSyncAssetMetrics(&card)
				if err := tx.Create(&card).Error; err != nil {
					return err
				}
			}
		}
		return tx.Model(&T41WaterProject{}).Where("id = ?", p.ID).Updates(map[string]any{
			"transferred_to_asset": true,
			"transferred_count":    len(created),
			"status":               "transferred",
			"asset_prefix":         prefix,
			"progress_pct":         100,
		}).Error
	})
	if err != nil {
		t41WriteErr(c, err)
		return
	}
	resp.OK(c, gin.H{"transferred": true, "count": len(created), "devices": created})
}

var errT41Forbidden = errors.New("无权操作该厂站数据")

func t41WriteErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errT41NotAccepted), errors.Is(err, errT41Already), errors.Is(err, errT41BadSpec), errors.Is(err, errT41State):
		resp.Fail(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, errT41Forbidden):
		resp.Fail(c, http.StatusForbidden, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		resp.Fail(c, http.StatusNotFound, "记录不存在")
	default:
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
	}
}

func (h *H) t41ProjectAssetList(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	p, ok := h.t41LoadProject(c)
	if !ok {
		return
	}
	resp.OK(c, gin.H{"list": h.t41ProjectAssets(p), "assetPrefix": p.AssetPrefix, "transferred": p.TransferredToAsset, "count": p.TransferredCount})
}

// ---------------------------------------------------------------- 变更超概算门禁

func (h *H) t41Changes(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41ProjectChange
	q := h.DB.Model(&T41ProjectChange{})
	if pid := c.Query("projectId"); pid != "" {
		q = q.Where("project_id = ?", pid)
	}
	if err := q.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取变更失败")
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *H) t41ChangeCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		ProjectID       uint    `json:"projectId"`
		Reason          string  `json:"reason"`
		AmountWan       float64 `json:"amountWan"`
		GroupApproved   bool    `json:"groupApproved"`
		GroupApproveRef string  `json:"groupApproveRef"`
		Applicant       string  `json:"applicant"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	var p T41WaterProject
	if err := h.DB.First(&p, in.ProjectID).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "工程不存在")
		return
	}
	if !t41AllowPlant(c, p.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站变更")
		return
	}
	if p.Status == "transferred" || p.TransferredToAsset {
		resp.Fail(c, http.StatusBadRequest, "已转固工程不能再登记变更")
		return
	}
	if in.AmountWan <= 0 || strings.TrimSpace(in.Reason) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写变更原因和大于 0 的变更金额")
		return
	}
	ref := t41Clip(in.GroupApproveRef, 128)
	ch := T41ProjectChange{
		ProjectID: p.ID, ChangeCode: t41GroupCode("BG"), Reason: t41Clip(in.Reason, 512),
		AmountWan: t41GroupRound(in.AmountWan, 4), GroupApproved: in.GroupApproved && ref != "",
		GroupApproveRef: ref, Status: "pending", Applicant: t41Clip(in.Applicant, 64),
	}
	if ch.Applicant == "" {
		ch.Applicant = t41GroupActor(c)
	}
	if err := h.DB.Create(&ch).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记变更失败")
		return
	}
	ratio, has := t41Ratio(p.ContractWan+p.ChangeAccumWan+ch.AmountWan, p.BudgetWan)
	var ratioOut any
	if has {
		ratioOut = ratio
	}
	resp.OK(c, gin.H{
		"change": ch, "previewRatio": ratioOut, "previewLight": t41Light(ratio, has),
		"willBlock": has && ratio > 1 && !ch.GroupApproved,
	})
}

func (h *H) t41ChangeApprove(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "变更编号不正确")
		return
	}
	var in struct {
		GroupApproved   bool   `json:"groupApproved"`
		GroupApproveRef string `json:"groupApproveRef"`
		Approver        string `json:"approver"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	var ch T41ProjectChange
	if err := h.DB.First(&ch, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "变更不存在")
		return
	}
	if ch.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "只有待审变更可以批准")
		return
	}
	var p T41WaterProject
	if err := h.DB.First(&p, ch.ProjectID).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "工程不存在")
		return
	}
	if !t41AllowPlant(c, p.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权批准该厂站变更")
		return
	}
	ref := strings.TrimSpace(ch.GroupApproveRef)
	groupOK := ch.GroupApproved && ref != ""
	if in.GroupApproved || strings.TrimSpace(in.GroupApproveRef) != "" {
		if strings.TrimSpace(in.GroupApproveRef) != "" {
			ref = t41Clip(in.GroupApproveRef, 128)
		}
		groupOK = in.GroupApproved && ref != ""
	}
	ratio, has := t41Ratio(p.ContractWan+p.ChangeAccumWan+ch.AmountWan, p.BudgetWan)
	if !has {
		resp.Fail(c, http.StatusBadRequest, "批复概算必须大于 0 才能批准变更")
		return
	}
	// 超过 100% 且没有集团超概批复文号：先把红灯落库，再拒绝，避免事务回滚把红灯冲掉。
	if ratio > 1 && !groupOK {
		_ = h.DB.Model(&T41WaterProject{}).Where("id = ?", p.ID).Update("budget_light", "red").Error
		resp.Fail(c, http.StatusForbidden, "累计投资超过批复概算且未附集团超概批复文号，已拒绝批准并标红灯")
		return
	}
	light := t41Light(ratio, true)
	approver := t41Clip(in.Approver, 64)
	if approver == "" {
		approver = t41GroupActor(c)
	}
	accum := t41GroupRound(p.ChangeAccumWan+ch.AmountWan, 4)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T41ProjectChange
		if err := tx.First(&cur, ch.ID).Error; err != nil {
			return err
		}
		if cur.Status != "pending" {
			return errT41State
		}
		if err := tx.Model(&T41ProjectChange{}).Where("id = ?", ch.ID).Updates(map[string]any{
			"status": "approved", "group_approved": groupOK, "group_approve_ref": ref, "approver": approver,
		}).Error; err != nil {
			return err
		}
		return tx.Model(&T41WaterProject{}).Where("id = ?", p.ID).Updates(map[string]any{
			"change_accum_wan": accum, "budget_light": light,
		}).Error
	})
	if err != nil {
		t41WriteErr(c, err)
		return
	}
	h.DB.First(&p, p.ID)
	h.DB.First(&ch, ch.ID)
	resp.OK(c, gin.H{"change": ch, "project": p, "ratio": ratio, "budgetLight": light})
}

func (h *H) t41ChangeReject(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "变更编号不正确")
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	var ch T41ProjectChange
	if err := h.DB.First(&ch, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "变更不存在")
		return
	}
	var p T41WaterProject
	if err := h.DB.First(&p, ch.ProjectID).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "工程不存在")
		return
	}
	if !t41AllowPlant(c, p.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回该厂站变更")
		return
	}
	if ch.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "只有待审变更可以驳回")
		return
	}
	approver := t41Clip(in.Approver, 64)
	if approver == "" {
		approver = t41GroupActor(c)
	}
	if err := h.DB.Model(&ch).Updates(map[string]any{"status": "rejected", "approver": approver}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回变更失败")
		return
	}
	h.DB.First(&ch, ch.ID)
	resp.OK(c, gin.H{"change": ch})
}

// ---------------------------------------------------------------- 进度款

func (h *H) t41Payments(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41ProjectPayment
	q := h.DB.Model(&T41ProjectPayment{})
	if pid := c.Query("projectId"); pid != "" {
		q = q.Where("project_id = ?", pid)
	}
	if err := q.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取进度款失败")
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *H) t41PaymentCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		ProjectID    uint     `json:"projectId"`
		Milestone    string   `json:"milestone"`
		PayAmountWan float64  `json:"payAmountWan"`
		PayRatioPct  *float64 `json:"payRatioPct"`
		PayDate      string   `json:"payDate"`
		Handler      string   `json:"handler"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	var p T41WaterProject
	if err := h.DB.First(&p, in.ProjectID).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "工程不存在")
		return
	}
	if !t41AllowPlant(c, p.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站进度款")
		return
	}
	if in.PayAmountWan <= 0 || strings.TrimSpace(in.Milestone) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写进度节点和大于 0 的支付金额")
		return
	}
	var ratio float64
	switch {
	case in.PayRatioPct != nil:
		ratio = t41GroupRound(*in.PayRatioPct, 2)
	case p.ContractWan > 0:
		ratio = t41GroupRound(in.PayAmountWan/p.ContractWan*100, 2)
	default:
		resp.Fail(c, http.StatusBadRequest, "合同金额为 0 时必须填写支付比例")
		return
	}
	if ratio < 0 || ratio > 100 {
		resp.Fail(c, http.StatusBadRequest, "支付比例须在 0 到 100 之间")
		return
	}
	payDate := t41Clip(in.PayDate, 20)
	if payDate == "" {
		payDate = bizToday()
	}
	row := T41ProjectPayment{
		ProjectID: p.ID, PayCode: t41GroupCode("ZF"), Milestone: t41Clip(in.Milestone, 128),
		PayAmountWan: t41GroupRound(in.PayAmountWan, 4), PayRatioPct: ratio, PayDate: payDate,
		Status: "pending", Handler: t41Clip(in.Handler, 64),
	}
	if row.Handler == "" {
		row.Handler = t41GroupActor(c)
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记进度款失败")
		return
	}
	resp.OK(c, gin.H{"payment": row})
}

func (h *H) t41PaymentUpdate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "进度款编号不正确")
		return
	}
	var in struct {
		Status  string `json:"status"`
		Handler string `json:"handler"`
		PayDate string `json:"payDate"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var row T41ProjectPayment
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		var p T41WaterProject
		if err := tx.First(&p, row.ProjectID).Error; err != nil {
			return err
		}
		if !t41AllowPlant(c, p.PlantID) {
			return errT41Forbidden
		}
		if row.Status == "paid" {
			return errT41Already
		}
		if in.Status != "paid" {
			return errT41BadSpec
		}
		handler := t41Clip(in.Handler, 64)
		if handler == "" {
			handler = row.Handler
		}
		payDate := t41Clip(in.PayDate, 20)
		if payDate == "" {
			payDate = row.PayDate
		}
		if err := tx.Model(&row).Updates(map[string]any{"status": "paid", "handler": handler, "pay_date": payDate}).Error; err != nil {
			return err
		}
		return tx.Model(&T41WaterProject{}).Where("id = ?", p.ID).Update("paid_wan", t41GroupRound(p.PaidWan+row.PayAmountWan, 4)).Error
	})
	if err != nil {
		if errors.Is(err, errT41Already) {
			resp.Fail(c, http.StatusBadRequest, "该笔进度款已支付")
			return
		}
		if errors.Is(err, errT41BadSpec) {
			resp.Fail(c, http.StatusBadRequest, "进度款只能确认支付")
			return
		}
		t41WriteErr(c, err)
		return
	}
	var row T41ProjectPayment
	h.DB.First(&row, id)
	resp.OK(c, gin.H{"payment": row})
}

// ---------------------------------------------------------------- 按效水费与电费

// t41SettleFee 计算按效水费实付金额（万元）。
// volumeWanT 为处理水量（万吨），price 为基准单价（元/吨），factor 为水质绩效系数，penaltyYuan 为扣款（元）。
// 扣款先按 元÷10000 折算为万元，再从应收总额（万元）中扣除；结果下限为 0，保留 2 位小数。
func t41SettleFee(volumeWanT, price, factor, penaltyYuan float64) float64 {
	grossWan := volumeWanT * price * factor
	netWan := grossWan - penaltyYuan/10000.0
	if netWan < 0 {
		netWan = 0
	}
	return t41GroupRound(netWan, 2)
}

func t41DaysInMonth(month string) int {
	t, err := time.ParseInLocation("2006-01", month, time.Local)
	if err != nil {
		return 30
	}
	return t.AddDate(0, 1, -1).Day()
}

// t41ResolvePlantVolume 优先取 t29b4_monthly_reports 同期处理量（m³÷10000），否则按设计规模×当月天数×负荷率估算。
func t41ResolvePlantVolume(db *gorm.DB, p model.Plant, month string, loadFactor float64) float64 {
	if db != nil && db.Migrator().HasTable("t29b4_monthly_reports") {
		var row struct {
			InflowTotal *float64 `gorm:"column:inflow_total"`
		}
		if err := db.Table("t29b4_monthly_reports").
			Select("inflow_total").
			Where("plant_id = ? AND month = ?", p.ID, month).
			Limit(1).Scan(&row).Error; err == nil && row.InflowTotal != nil && *row.InflowTotal > 0 {
			return t41GroupRound(*row.InflowTotal/10000.0, 2)
		}
	}
	capWan := p.Capacity
	if capWan <= 0 {
		capWan = 10.0
	}
	return t41GroupRound(capWan*float64(t41DaysInMonth(month))*loadFactor, 2)
}

// t41CalcPowerBillByCap 按厂站设计规模体现吨水电耗与峰谷平结构差异（大厂规模效应明显、谷电占比更高）。
func t41CalcPowerBillByCap(capWan, volWan float64) (peak, flat, valley, totKwh, pFee, fFee, vFee, totFee, unitKwh, unitCost float64) {
	if capWan <= 0 {
		capWan = 10.0
	}
	var unitRate, peakRatio, flatRatio float64
	switch {
	case capWan >= 12:
		unitRate, peakRatio, flatRatio = 0.30, 0.26, 0.38
	case capWan >= 8:
		unitRate, peakRatio, flatRatio = 0.33, 0.30, 0.40
	default:
		unitRate, peakRatio, flatRatio = 0.36, 0.34, 0.41
	}
	totKwh = t41GroupRound(volWan*10000.0*unitRate, 0)
	peak = math.Round(totKwh * peakRatio)
	flat = math.Round(totKwh * flatRatio)
	valley = totKwh - peak - flat
	pFee = t41GroupRound(peak*1.08, 2)
	fFee = t41GroupRound(flat*0.72, 2)
	vFee = t41GroupRound(valley*0.38, 2)
	totFee = t41GroupRound(pFee+fFee+vFee, 2)
	if volWan > 0 {
		unitKwh = t41GroupRound(totKwh/(volWan*10000.0), 3)
		unitCost = t41GroupRound(totFee/(volWan*10000.0), 3)
	}
	return
}

func (h *H) t41Settlements(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41FinanceSettlement
	q := h.DB.Model(&T41FinanceSettlement{})
	if ids := bizGet(c).sc.PlantIDs; len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	}
	if err := q.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取结算单失败")
		return
	}
	resp.OK(c, gin.H{"list": rows, "formula": "实付万元 = (处理水量万吨 × 10000 × 基准单价元/吨 × 水质绩效系数 − 扣款元) / 10000"})
}

func (h *H) t41SettlementCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		PlantID       uint    `json:"plantId"`
		PeriodMonth   string  `json:"periodMonth"`
		VolumeWanT    float64 `json:"volumeWanT"`
		BasePriceYuan float64 `json:"basePriceYuan"`
		QualityFactor float64 `json:"qualityFactor"`
		PenaltyYuan   float64 `json:"penaltyYuan"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	month, ok := t41Month(in.PeriodMonth)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "结算月份格式应为 YYYY-MM")
		return
	}
	if !t41AllowPlant(c, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站结算")
		return
	}
	if in.VolumeWanT <= 0 || in.BasePriceYuan < 0 || in.QualityFactor <= 0 || in.QualityFactor > 2 || in.PenaltyYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "处理水量须大于 0，绩效系数须在 0 到 2 之间，扣款不能为负")
		return
	}
	row := T41FinanceSettlement{
		SettleCode: t41GroupCode("SF"), PlantID: in.PlantID, PeriodMonth: month,
		VolumeWanT: t41GroupRound(in.VolumeWanT, 4), BasePriceYuan: t41GroupRound(in.BasePriceYuan, 4),
		QualityFactor: t41GroupRound(in.QualityFactor, 4), PenaltyYuan: t41GroupRound(in.PenaltyYuan, 2),
		TotalFeeWan: t41SettleFee(in.VolumeWanT, in.BasePriceYuan, in.QualityFactor, in.PenaltyYuan),
		Status:      "draft", Creator: t41GroupActor(c),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生成结算单失败")
		return
	}
	resp.OK(c, gin.H{"settlement": row})
}

func (h *H) t41SettlementUpdate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "结算单编号不正确")
		return
	}
	var in struct {
		Status    string `json:"status"`
		Confirmer string `json:"confirmer"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	var row T41FinanceSettlement
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "结算单不存在")
		return
	}
	if !t41AllowPlant(c, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权办理该结算单")
		return
	}
	next := t41Clip(in.Status, 16)
	allowed := (row.Status == "draft" && next == "confirmed") || (row.Status == "confirmed" && next == "settled")
	if !allowed {
		resp.Fail(c, http.StatusBadRequest, "结算单只能从草稿确认，再从已确认办结")
		return
	}
	confirmer := t41Clip(in.Confirmer, 64)
	if confirmer == "" {
		confirmer = t41GroupActor(c)
	}
	if err := h.DB.Model(&row).Updates(map[string]any{"status": next, "confirmer": confirmer}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新结算单失败")
		return
	}
	h.DB.First(&row, row.ID)
	resp.OK(c, gin.H{"settlement": row})
}

func (h *H) t41PowerBills(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41FinancePowerBill
	q := h.DB.Model(&T41FinancePowerBill{})
	if ids := bizGet(c).sc.PlantIDs; len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	}
	if err := q.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取电费失败")
		return
	}
	resp.OK(c, gin.H{"list": rows, "formula": "吨水电耗 = 峰谷平电量合计 / (处理水量万吨 × 10000)；吨水费用同理"})
}

func (h *H) t41PowerBillCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		PlantID         uint    `json:"plantId"`
		PeriodMonth     string  `json:"periodMonth"`
		PeakKwh         float64 `json:"peakKwh"`
		FlatKwh         float64 `json:"flatKwh"`
		ValleyKwh       float64 `json:"valleyKwh"`
		PeakFeeYuan     float64 `json:"peakFeeYuan"`
		FlatFeeYuan     float64 `json:"flatFeeYuan"`
		ValleyFeeYuan   float64 `json:"valleyFeeYuan"`
		WaterVolumeWanT float64 `json:"waterVolumeWanT"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	month, ok := t41Month(in.PeriodMonth)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "电费月份格式应为 YYYY-MM")
		return
	}
	if !t41AllowPlant(c, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站电费")
		return
	}
	nums := []float64{in.PeakKwh, in.FlatKwh, in.ValleyKwh, in.PeakFeeYuan, in.FlatFeeYuan, in.ValleyFeeYuan}
	for _, n := range nums {
		if n < 0 || math.IsNaN(n) {
			resp.Fail(c, http.StatusBadRequest, "电量和电费不能为负")
			return
		}
	}
	if in.WaterVolumeWanT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "处理水量必须大于 0，否则吨水电耗缺测，拒绝按 0 入库")
		return
	}
	totalKwh := t41GroupRound(in.PeakKwh+in.FlatKwh+in.ValleyKwh, 4)
	totalFee := t41GroupRound(in.PeakFeeYuan+in.FlatFeeYuan+in.ValleyFeeYuan, 2)
	tons := in.WaterVolumeWanT * 10000
	row := T41FinancePowerBill{
		PlantID: in.PlantID, PeriodMonth: month,
		PeakKwh: t41GroupRound(in.PeakKwh, 4), FlatKwh: t41GroupRound(in.FlatKwh, 4), ValleyKwh: t41GroupRound(in.ValleyKwh, 4),
		TotalKwh:    totalKwh,
		PeakFeeYuan: t41GroupRound(in.PeakFeeYuan, 2), FlatFeeYuan: t41GroupRound(in.FlatFeeYuan, 2), ValleyFeeYuan: t41GroupRound(in.ValleyFeeYuan, 2),
		TotalFeeYuan: totalFee, WaterVolumeWanT: t41GroupRound(in.WaterVolumeWanT, 4),
		UnitKwhPerT: t41GroupRound(totalKwh/tons, 4), UnitCostYuanPerT: t41GroupRound(totalFee/tons, 4),
		Status: "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记电费失败")
		return
	}
	resp.OK(c, gin.H{"bill": row})
}

func (h *H) t41PowerBillUpdate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "电费单编号不正确")
		return
	}
	var row T41FinancePowerBill
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "电费单不存在")
		return
	}
	if !t41AllowPlant(c, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对账该电费单")
		return
	}
	if row.Status == "checked" {
		resp.OK(c, gin.H{"bill": row})
		return
	}
	if err := h.DB.Model(&row).Update("status", "checked").Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "电费对账失败")
		return
	}
	h.DB.First(&row, row.ID)
	resp.OK(c, gin.H{"bill": row})
}

// ---------------------------------------------------------------- 多表绩效自动取数

func t41LabLimits(db *gorm.DB) map[string]float64 {
	lim := map[string]float64{}
	codes := make([]string, 0, len(bizLabCodes))
	for _, d := range bizLabCodes {
		codes = append(codes, d.Code)
		if d.Limit > 0 {
			lim[d.Code] = d.Limit
		}
	}
	if db != nil && db.Migrator().HasTable(&model.MetricDef{}) {
		var ms []model.MetricDef
		if err := db.Where("code IN ?", codes).Find(&ms).Error; err == nil {
			for _, m := range ms {
				if m.Limit > 0 {
					lim[m.Code] = m.Limit
				}
			}
		}
	}
	return lim
}

type t41AssessPart struct {
	Name   string   `json:"name"`
	Weight float64  `json:"weight"`
	Rate   *float64 `json:"rate"`
	Used   bool     `json:"used"`
}

func (h *H) t41AssessAutofill(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	ids := append([]uint{}, bizGet(c).sc.PlantIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	names := map[uint]string{}
	if h.DB.Migrator().HasTable(&model.Plant{}) {
		names = h.plantNames(ids)
	}
	limits := t41LabLimits(h.DB)
	hasWO := h.DB.Migrator().HasTable(&model.WorkOrder{})
	hasAlarm := h.DB.Migrator().HasTable(&model.Alarm{})
	hasLab := h.DB.Migrator().HasTable(&BizLabRecord{})
	hasPower := h.DB.Migrator().HasTable(&T41FinancePowerBill{})
	plants := make([]gin.H, 0, len(ids))
	for _, pid := range ids {
		plants = append(plants, h.t41AssessPlant(pid, names[pid], limits, hasWO, hasAlarm, hasLab, hasPower))
	}
	resp.OK(c, gin.H{
		"basis":  "工单闭环率权重 30、报警响应率 20、报警闭环率 15、水质合格率 25、吨水电耗得分 10。缺测项不计入权重，也不按 0 分处理。",
		"plants": plants,
		"sources": gin.H{
			"workOrder": "work_orders", "alarm": "alarms", "lab": "biz_lab_records", "power": "t41_finance_power_bills",
		},
	})
}

func (h *H) t41AssessPlant(pid uint, name string, limits map[string]float64, hasWO, hasAlarm, hasLab, hasPower bool) gin.H {
	woTotal, woClosed := 0, 0
	if hasWO {
		woTotal = t41Count(h.DB, &model.WorkOrder{}, "plant_id = ?", pid)
		woClosed = t41Count(h.DB, &model.WorkOrder{}, "plant_id = ? AND status = ?", pid, "done")
	}
	alTotal, alResp, alClosed := 0, 0, 0
	if hasAlarm {
		alTotal = t41Count(h.DB, &model.Alarm{}, "plant_id = ?", pid)
		alResp = t41Count(h.DB, &model.Alarm{}, "plant_id = ? AND status IN ?", pid, []string{"ack", "closed"})
		alClosed = t41Count(h.DB, &model.Alarm{}, "plant_id = ? AND status = ?", pid, "closed")
	}
	labN, labOK := 0, 0
	if hasLab {
		var recs []BizLabRecord
		h.DB.Where("plant_id = ?", pid).Find(&recs)
		for _, r := range recs {
			limit, ok := limits[r.Code]
			if !ok || limit <= 0 {
				continue
			}
			labN++
			if r.Value <= limit {
				labOK++
			}
		}
	}
	var kwhs, costs []float64
	if hasPower {
		var bills []T41FinancePowerBill
		h.DB.Where("plant_id = ? AND water_volume_wan_t > 0", pid).Find(&bills)
		for _, b := range bills {
			kwhs = append(kwhs, b.UnitKwhPerT)
			costs = append(costs, b.UnitCostYuanPerT)
		}
	}
	avgKwh := t41Avg(kwhs)
	avgCost := t41Avg(costs)
	var powerScore *float64
	if avgKwh != nil {
		v := t41PowerScore(*avgKwh)
		powerScore = &v
	}
	woRate := t41Pct(woClosed, woTotal)
	respRate := t41Pct(alResp, alTotal)
	alClose := t41Pct(alClosed, alTotal)
	labRate := t41Pct(labOK, labN)
	parts := []t41AssessPart{
		{Name: "工单闭环率", Weight: 30, Rate: woRate},
		{Name: "报警响应率", Weight: 20, Rate: respRate},
		{Name: "报警闭环率", Weight: 15, Rate: alClose},
		{Name: "水质合格率", Weight: 25, Rate: labRate},
		{Name: "吨水电耗得分", Weight: 10, Rate: powerScore},
	}
	sum, weight := 0.0, 0.0
	for i := range parts {
		if parts[i].Rate == nil {
			continue
		}
		parts[i].Used = true
		sum += *parts[i].Rate * parts[i].Weight
		weight += parts[i].Weight
	}
	var score *float64
	if weight > 0 {
		v := t41GroupRound(sum/weight, 2)
		score = &v
	}
	return gin.H{
		"plantId": pid, "plantName": name,
		"workOrders": gin.H{"total": woTotal, "closed": woClosed, "closeRate": woRate},
		"alarms":     gin.H{"total": alTotal, "responded": alResp, "closed": alClosed, "responseRate": respRate, "closeRate": alClose},
		"lab":        gin.H{"assessable": labN, "passed": labOK, "passRate": labRate},
		"power":      gin.H{"billCount": len(kwhs), "avgUnitKwhPerT": avgKwh, "avgUnitCostYuanPerT": avgCost, "score": powerScore},
		"parts":      parts, "score": score,
	}
}

// ---------------------------------------------------------------- 特种设备与三模 PM

func (h *H) t41SpecialEquips(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var rows []T41EamSpecialEquip
	q := h.DB.Model(&T41EamSpecialEquip{})
	if ids := bizGet(c).sc.PlantIDs; len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	}
	if err := q.Order("next_inspect_at, id").Limit(300).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取特种设备失败")
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *H) t41SpecialEquipCreate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	var in struct {
		PlantID       uint   `json:"plantId"`
		EquipCode     string `json:"equipCode"`
		EquipName     string `json:"equipName"`
		SpecCategory  string `json:"specCategory"`
		CertNo        string `json:"certNo"`
		LastInspectAt string `json:"lastInspectAt"`
		NextInspectAt string `json:"nextInspectAt"`
		InspectOrg    string `json:"inspectOrg"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	if !t41AllowPlant(c, in.PlantID) || !t41SpecCategory[in.SpecCategory] || strings.TrimSpace(in.EquipCode) == "" || strings.TrimSpace(in.EquipName) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写厂站、设备编号、名称，并选择特种设备类别")
		return
	}
	lastAt, ok1 := t41GroupParseTime(in.LastInspectAt)
	nextAt, ok2 := t41GroupParseTime(in.NextInspectAt)
	if !ok1 || !ok2 {
		resp.Fail(c, http.StatusBadRequest, "定检日期格式应为 YYYY-MM-DD")
		return
	}
	row := T41EamSpecialEquip{
		PlantID: in.PlantID, EquipCode: t41Clip(in.EquipCode, 64), EquipName: t41Clip(in.EquipName, 128),
		SpecCategory: in.SpecCategory, CertNo: t41Clip(in.CertNo, 64),
		LastInspectAt: lastAt, NextInspectAt: nextAt, InspectOrg: t41Clip(in.InspectOrg, 128),
		Status: t41EquipStatus(nextAt, time.Now()),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "设备编号已存在或无法保存")
		return
	}
	resp.OK(c, gin.H{"equip": row})
}

func (h *H) t41SpecialEquipUpdate(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	id, ok := t41GroupID(c)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "设备编号不正确")
		return
	}
	var row T41EamSpecialEquip
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "特种设备不存在")
		return
	}
	if !t41AllowPlant(c, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权修改该特种设备")
		return
	}
	var in struct {
		CertNo        string `json:"certNo"`
		LastInspectAt string `json:"lastInspectAt"`
		NextInspectAt string `json:"nextInspectAt"`
		InspectOrg    string `json:"inspectOrg"`
	}
	if !t41GroupBind(c, &in) {
		return
	}
	lastAt, ok1 := t41GroupParseTime(in.LastInspectAt)
	nextAt, ok2 := t41GroupParseTime(in.NextInspectAt)
	if !ok1 || !ok2 || strings.TrimSpace(in.NextInspectAt) == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写下次定检日期，格式 YYYY-MM-DD")
		return
	}
	if err := h.DB.Model(&row).Updates(map[string]any{
		"cert_no": t41Clip(in.CertNo, 64), "inspect_org": t41Clip(in.InspectOrg, 128),
		"last_inspect_at": lastAt, "next_inspect_at": nextAt, "status": t41EquipStatus(nextAt, time.Now()),
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新定检台账失败")
		return
	}
	h.DB.First(&row, row.ID)
	resp.OK(c, gin.H{"equip": row})
}

func t41Count(db *gorm.DB, model any, query string, args ...any) int {
	var n int64
	if err := db.Model(model).Where(query, args...).Count(&n).Error; err != nil {
		return 0
	}
	return int(n)
}

func t41PMMarker(kind string, id uint) string {
	return fmt.Sprintf("t41pm:%s:%d;", kind, id)
}

func t41FindOpenPM(tx *gorm.DB, marker string) (model.WorkOrder, bool, error) {
	var w model.WorkOrder
	err := tx.Where("type = ? AND status IN ? AND content LIKE ?", "保养", t41PMOpenStatus, "%"+marker+"%").Limit(1).Find(&w).Error
	if err != nil {
		return w, false, err
	}
	return w, w.ID != 0, nil
}

type t41PMTarget struct {
	Kind     string
	ID       uint
	PlantID  uint
	Title    string
	Content  string
	Priority int
	Assignee string
}

func (h *H) t41PMScan(c *gin.Context) {
	if !t41GroupReady(c, h) {
		return
	}
	if !h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		resp.Fail(c, http.StatusInternalServerError, "工单表不存在，无法生成保养工单")
		return
	}
	now := time.Now()
	plants := map[uint]bool{}
	for _, id := range bizGet(c).sc.PlantIDs {
		plants[id] = true
	}
	allow := func(pid uint) bool { return plants[pid] }
	var targets []t41PMTarget
	specialN, deviceN, planN := 0, 0, 0
	planTable := h.DB.Migrator().HasTable("t29b4_maint_plans")
	if h.DB.Migrator().HasTable(&T41EamSpecialEquip{}) {
		var equips []T41EamSpecialEquip
		h.DB.Order("id").Find(&equips)
		for _, e := range equips {
			if !allow(e.PlantID) || !t41SpecialDue(e, now) {
				continue
			}
			specialN++
			prio := 2
			if e.Status == "expired" || (!e.NextInspectAt.IsZero() && !e.NextInspectAt.After(now)) {
				prio = 1
			}
			targets = append(targets, t41PMTarget{
				Kind: "special", ID: e.ID, PlantID: e.PlantID, Priority: prio, Assignee: "特种设备管理员",
				Title:   "特种设备定检保养：" + e.EquipName,
				Content: fmt.Sprintf("类别 %s，编号 %s，证书 %s，下次定检 %s", e.SpecCategory, e.EquipCode, e.CertNo, e.NextInspectAt.In(bizLoc).Format("2006-01-02")),
			})
		}
	}
	if h.DB.Migrator().HasTable(&model.Device{}) {
		var devs []model.Device
		h.DB.Where("critical = ? AND run_hours >= ?", true, 4000).Order("id").Find(&devs)
		for _, d := range devs {
			if !allow(d.PlantID) {
				continue
			}
			deviceN++
			targets = append(targets, t41PMTarget{
				Kind: "device", ID: d.ID, PlantID: d.PlantID, Priority: 2, Assignee: "设备主管",
				Title:   "关键设备运行时长保养：" + d.Name,
				Content: fmt.Sprintf("设备编码 %s，类别 %s，累计运行 %.0f 小时", d.Code, d.Category, d.RunHours),
			})
		}
	}
	if planTable {
		var plans []T29b4MaintPlan
		h.DB.Where("status = ? AND next_due_at <= ?", "enabled", now).Order("id").Find(&plans)
		for _, p := range plans {
			if !allow(p.PlantID) {
				continue
			}
			planN++
			title := p.Title
			if title == "" {
				title = p.DeviceName
			}
			targets = append(targets, t41PMTarget{
				Kind: "plan", ID: p.ID, PlantID: p.PlantID, Priority: 2, Assignee: p.Owner,
				Title:   "维保计划到期保养：" + title,
				Content: fmt.Sprintf("计划编号 %s，设备 %s %s，周期 %d 天", p.Code, p.DeviceCode, p.DeviceName, p.CycleDays),
			})
		}
	}
	created := make([]gin.H, 0)
	skipped := make([]gin.H, 0)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		due := now.Add(7 * 24 * time.Hour)
		for _, tg := range targets {
			marker := t41PMMarker(tg.Kind, tg.ID)
			exist, hit, err := t41FindOpenPM(tx, marker)
			if err != nil {
				return err
			}
			if hit {
				skipped = append(skipped, gin.H{"kind": tg.Kind, "targetId": tg.ID, "code": exist.Code, "title": exist.Title, "reason": "已有进行中保养工单"})
				continue
			}
			w := model.WorkOrder{
				Code: t41GroupCode("PM"), PlantID: tg.PlantID, Type: "保养", Title: t41Clip(tg.Title, 255),
				Content: marker + tg.Content, Priority: tg.Priority, Status: "pending",
				Assignee: t41Clip(tg.Assignee, 64), Creator: "T41预防维护", DueAt: &due,
			}
			if err := tx.Create(&w).Error; err != nil {
				return err
			}
			switch tg.Kind {
			case "special":
				if err := tx.Model(&T41EamSpecialEquip{}).Where("id = ?", tg.ID).Update("last_pm_order_code", w.Code).Error; err != nil {
					return err
				}
			case "plan":
				if err := tx.Model(&T29b4MaintPlan{}).Where("id = ?", tg.ID).Update("active_order_id", w.ID).Error; err != nil {
					return err
				}
			}
			created = append(created, gin.H{"kind": tg.Kind, "targetId": tg.ID, "code": w.Code, "title": w.Title})
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "预防性维护扫描失败")
		return
	}
	resp.OK(c, gin.H{
		"created": created, "skipped": skipped,
		"createdCount": len(created), "skippedCount": len(skipped),
		"scanned": gin.H{"special": specialN, "device": deviceN, "plan": planN, "planTable": planTable},
	})
}

func t41SpecialDue(e T41EamSpecialEquip, now time.Time) bool {
	if e.Status == "expiring" || e.Status == "expired" {
		return true
	}
	if e.NextInspectAt.IsZero() {
		return false
	}
	return !e.NextInspectAt.After(now.Add(30 * 24 * time.Hour))
}

// ---------------------------------------------------------------- 物联在线率演示校准

// PolishT41GroupCoreDemoData 把长期过期的演示物联心跳校准到当前时间，并置为在线。
// /api/iot/overview 的在线率 = iotDeviceOnline 为真的设备数 / iot_device 行数。
// iotDeviceOnline 要求 online 为真且 last_seen 不超过 3 个采集周期（缺省 180 秒）。
// 种子设备往往没有心跳或心跳停在入库当时，分母很大、分子接近 0，在线率会被压到约 0.8%。
// 表不存在或 0 行时直接返回；不建表、不改字段。已在线或 1 小时内仍有心跳的设备不动。
// 重复执行在在线率已经不低于 95% 时不再写库。
func PolishT41GroupCoreDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := t41PolishIotOnlineRate(db); err != nil {
		return err
	}
	return t41PolishGroupBizDemo(db)
}

func t41PolishGroupBizDemo(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&T41WaterProject{}) {
		return nil
	}
	var pc int64
	if db.Model(&model.Plant{}).Count(&pc).Error != nil || pc == 0 {
		return nil
	}
	var ps []model.Plant
	if err := db.Order("id asc").Limit(3).Find(&ps).Error; err != nil || len(ps) == 0 {
		return nil
	}
	p0 := ps[0]
	p1 := ps[len(ps)-1]
	now := time.Now()
	month := now.Format("2006-01")

	var projBuild T41WaterProject
	if db.Where("proj_code = ?", "PRJ-T41-2026-01").First(&projBuild).Error != nil {
		projBuild = T41WaterProject{
			ProjCode:       "PRJ-T41-2026-01",
			ProjName:       p0.Name + "二期智慧化提标改造工程",
			PlantID:        p0.ID,
			ProjType:       "提标改造",
			BudgetWan:      1200,
			ContractWan:    1050,
			ChangeAccumWan: 80,
			PaidWan:        680,
			BudgetLight:    "yellow",
			ProgressPct:    78,
			Status:         "building",
			AssetPrefix:    "T41-PRJ01",
			AssetEquipSpec: `[{"name":"精细格栅除污机","category":"预处理","model":"GSHZ-1200","maker":"苏州水务装备","powerKw":7.5,"critical":true},{"name":"高速离心脱水机","category":"污泥脱水","model":"LW-450","maker":"华东环保","powerKw":45,"critical":true}]`,
		}
		if err := db.Create(&projBuild).Error; err != nil {
			return err
		}
	}
	var projReady T41WaterProject
	if db.Where("proj_code = ?", "PRJ-T41-2026-02").First(&projReady).Error != nil {
		projReady = T41WaterProject{
			ProjCode:       "PRJ-T41-2026-02",
			ProjName:       p1.Name + "加压泵站及智慧监测成套建设",
			PlantID:        p1.ID,
			ProjType:       "泵站新建",
			BudgetWan:      850,
			ContractWan:    760,
			ChangeAccumWan: 20,
			PaidWan:        720,
			BudgetLight:    "yellow",
			ProgressPct:    100,
			Status:         "accepted",
			AssetPrefix:    "T41-PRJ02",
			AssetEquipSpec: `[{"name":"智能变频加压泵组 #1","category":"提升泵组","model":"KQL250-315","maker":"凯泉泵业","powerKw":55,"critical":true},{"name":"在线多参数水质一体柜","category":"在线仪表","model":"SW-WQ600","maker":"聚光科技","powerKw":1.2,"critical":false}]`,
		}
		if err := db.Create(&projReady).Error; err != nil {
			return err
		}
	}

	var chg T41ProjectChange
	if db.Where("change_code = ?", "CHG-T41-001").First(&chg).Error != nil {
		db.Create(&T41ProjectChange{
			ProjectID: projBuild.ID, ChangeCode: "CHG-T41-001",
			Reason: "深度脱氮滤池反冲洗管路材质升级为不锈钢", AmountWan: 45,
			Status: "pending", Applicant: "工程部",
		})
	}
	var pay T41ProjectPayment
	if db.Where("pay_code = ?", "PAY-T41-001").First(&pay).Error != nil {
		db.Create(&T41ProjectPayment{
			ProjectID: projBuild.ID, PayCode: "PAY-T41-001",
			Milestone: "主体设备安装与联动试车款", PayAmountWan: 280, PayRatioPct: 26.7,
			PayDate: now.Format("2006-01-02"), Status: "paid", Handler: "财务部",
		})
	}
	for i, p := range ps {
		loadFactor := 0.82 - float64(i%3)*0.01
		vol := t41ResolvePlantVolume(db, p, month, loadFactor)
		scode := fmt.Sprintf("JS-%s-P%02d", now.Format("200601"), p.ID)
		var st T41FinanceSettlement
		if db.Where("settle_code = ?", scode).First(&st).Error != nil {
			factor := 1.02 - float64(i%3)*0.02
			penaltyYuan := 0.0
			if i == 1 {
				penaltyYuan = 8000
			} else if i == 2 {
				penaltyYuan = 5000
			}
			total := t41SettleFee(vol, 1.85, factor, penaltyYuan)
			db.Create(&T41FinanceSettlement{
				SettleCode: scode, PlantID: p.ID, PeriodMonth: month,
				VolumeWanT: vol, BasePriceYuan: 1.85, QualityFactor: factor,
				PenaltyYuan: penaltyYuan, TotalFeeWan: total, Status: "confirmed",
				Creator: "林晓峰", Confirmer: "赵雪梅",
			})
		}
		var pb T41FinancePowerBill
		if db.Where("plant_id = ? AND period_month = ?", p.ID, month).First(&pb).Error != nil {
			peak, flat, valley, totKwh, pFee, fFee, vFee, totFee, unitKwh, unitCost := t41CalcPowerBillByCap(p.Capacity, vol)
			db.Create(&T41FinancePowerBill{
				PlantID: p.ID, PeriodMonth: month,
				PeakKwh: peak, FlatKwh: flat, ValleyKwh: valley, TotalKwh: totKwh,
				PeakFeeYuan: pFee, FlatFeeYuan: fFee, ValleyFeeYuan: vFee, TotalFeeYuan: totFee,
				WaterVolumeWanT:  vol,
				UnitKwhPerT:      unitKwh,
				UnitCostYuanPerT: unitCost,
				Status:           "checked",
			})
		}
	}
	var eq1 T41EamSpecialEquip
	if db.Where("equip_code = ?", "SPEC-T41-PV01").First(&eq1).Error != nil {
		db.Create(&T41EamSpecialEquip{
			PlantID: p0.ID, EquipCode: "SPEC-T41-PV01", EquipName: "臭氧接触氧化压力储罐 #1",
			SpecCategory: "压力容器", CertNo: "TS213205-2026-018",
			LastInspectAt: now.AddDate(-1, 0, 10), NextInspectAt: now.AddDate(0, 0, 10),
			InspectOrg: "市特检院", Status: "expiring",
		})
	}
	var eq2 T41EamSpecialEquip
	if db.Where("equip_code = ?", "SPEC-T41-CR01").First(&eq2).Error != nil {
		db.Create(&T41EamSpecialEquip{
			PlantID: p1.ID, EquipCode: "SPEC-T41-CR01", EquipName: "污泥车间双梁桥式行车",
			SpecCategory: "起重机械", CertNo: "TS413205-2025-092",
			LastInspectAt: now.AddDate(0, -6, 0), NextInspectAt: now.AddDate(0, 6, 0),
			InspectOrg: "省特检院分院", Status: "valid",
		})
	}
	return nil
}

func t41PolishIotOnlineRate(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("iot_device") {
		return nil
	}
	var devs []IotDevice
	if err := db.Model(&IotDevice{}).Select("id", "product_key", "online", "last_seen").Find(&devs).Error; err != nil {
		return err
	}
	total := len(devs)
	if total == 0 {
		return nil
	}
	secOf := t41SampleSec(db)
	now := time.Now()
	online := 0
	type cand struct {
		id   uint
		seen *time.Time
		tier int
	}
	cands := make([]cand, 0)
	for _, d := range devs {
		sec := secOf[d.ProductKey]
		if iotDeviceOnline(d, sec, now) {
			online++
			continue
		}
		tier := 0
		switch {
		case d.LastSeen == nil:
			tier = 1
		case now.Sub(*d.LastSeen) >= 24*time.Hour:
			tier = 1
		case now.Sub(*d.LastSeen) >= time.Hour:
			tier = 2
		default:
			continue
		}
		cands = append(cands, cand{id: d.ID, seen: d.LastSeen, tier: tier})
	}
	target := int(math.Ceil(float64(total) * 0.95))
	if target > total {
		target = total
	}
	if online >= target || len(cands) == 0 {
		return nil
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].tier != cands[j].tier {
			return cands[i].tier < cands[j].tier
		}
		if cands[i].seen == nil && cands[j].seen != nil {
			return true
		}
		if cands[i].seen != nil && cands[j].seen == nil {
			return false
		}
		if cands[i].seen == nil || cands[j].seen == nil {
			return cands[i].id < cands[j].id
		}
		return cands[i].seen.Before(*cands[j].seen)
	})
	need := target - online
	if need > len(cands) {
		need = len(cands)
	}
	ids := make([]uint, 0, need)
	for _, c := range cands[:need] {
		ids = append(ids, c.id)
	}
	stamp := time.Now()
	for i := 0; i < len(ids); i += 200 {
		j := i + 200
		if j > len(ids) {
			j = len(ids)
		}
		if err := db.Model(&IotDevice{}).Where("id IN ?", ids[i:j]).Updates(map[string]any{
			"online": true, "last_seen": stamp, "updated_at": stamp,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

func t41SampleSec(db *gorm.DB) map[string]int {
	out := map[string]int{}
	if db == nil || !db.Migrator().HasTable("iot_property") {
		return out
	}
	var rows []struct {
		ProductKey string `gorm:"column:product_key"`
		SampleSec  int    `gorm:"column:sample_sec"`
	}
	if err := db.Table("iot_property").Select("product_key, sample_sec").Where("sample_sec > 0").Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		if r.SampleSec <= 0 {
			continue
		}
		if out[r.ProductKey] == 0 || r.SampleSec < out[r.ProductKey] {
			out[r.ProductKey] = r.SampleSec
		}
	}
	return out
}
