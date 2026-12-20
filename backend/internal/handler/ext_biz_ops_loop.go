package handler

// T29-B4：运行与设备维保闭环（A05 Task-4）
// 1. 供水/污水按业态区分化验指标与限值校验（GET/PUT /api/biz/report/ops/lab）
// 2. 运行月报自动月度聚合、填报保存、提交与审核入库（/api/biz/report/ops/monthly*）
// 3. 统一巡检计划(EqInspectPlan) -> 巡检执行(BizInspection/EqInspectRecord) -> 异常转工单 -> 工单闭环自动联动验收(T29b4InspectAccept)
// 4. 设备定期维保计划(T29b4MaintPlan) -> 到期触发工单 -> 完工自动回写 MaintRecord 与设备状态
// 5. 主厂站/管网设备故障报修(T29b4OrderDeviceMap -> WorkOrder) 与 设备完好率 / MTBF / MTTR 真实口径统计

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29b4Register(a) })
}

// ---------------------------------------------------------------- 数据模型

// T29b4MonthlyReport 运行月报（厂 + 月唯一）
type T29b4MonthlyReport struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:idx_t29b4_monthly_once,priority:1" json:"plantId"`
	Month          string     `gorm:"size:7;uniqueIndex:idx_t29b4_monthly_once,priority:2;index" json:"month"` // YYYY-MM
	InflowTotal    *float64   `json:"inflowTotal"`
	PowerTotal     *float64   `json:"powerTotal"`
	PacTotal       *float64   `json:"pacTotal"`
	CarbonTotal    *float64   `json:"carbonTotal"`
	SludgeTotal    *float64   `json:"sludgeTotal"`
	DailyCount     int        `json:"dailyCount"`
	ApprovedDaily  int        `json:"approvedDaily"`
	LabSampleCount int        `json:"labSampleCount"`
	WaterPassRate  *float64   `json:"waterPassRate"`
	FaultCount     int        `json:"faultCount"`
	MaintDoneCount int        `json:"maintDoneCount"`
	SummaryNote    string     `gorm:"type:text" json:"summaryNote"`
	EquipNote      string     `gorm:"type:text" json:"equipNote"`
	PlanNextMonth  string     `gorm:"type:text" json:"planNextMonth"`
	Status         string     `gorm:"size:16;index" json:"status"` // draft|submitted|approved|rejected
	Submitter      string     `gorm:"size:64" json:"submitter"`
	SubmitterID    uint       `gorm:"index" json:"submitterId"`
	SubmittedAt    *time.Time `json:"submittedAt"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverID     uint       `gorm:"index" json:"approverId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	Opinion        string     `gorm:"type:text" json:"opinion"`
	Source         string     `gorm:"size:16" json:"source"` // measured|estimated|missing
	IsDemo         bool       `json:"isDemo"`
	AsOf           *time.Time `json:"asOf"`
	PlantName      string     `gorm:"-" json:"plantName,omitempty"`
	StatusName     string     `gorm:"-" json:"statusName"`
}

func (T29b4MonthlyReport) TableName() string { return "t29b4_monthly_reports" }

// T29b4MaintPlan 设备定期维保计划
type T29b4MaintPlan struct {
	model.Base
	Code          string     `gorm:"size:32;uniqueIndex" json:"code"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	DeviceID      uint       `gorm:"index" json:"deviceId"`
	DeviceCode    string     `gorm:"size:64" json:"deviceCode"`
	DeviceName    string     `gorm:"size:128" json:"deviceName"`
	Kind          string     `gorm:"size:16" json:"kind"` // 保养|巡检|维修|大修
	Title         string     `gorm:"size:128" json:"title"`
	CycleDays     int        `json:"cycleDays"`
	Content       string     `gorm:"type:text" json:"content"`
	Owner         string     `gorm:"size:64" json:"owner"`
	Status        string     `gorm:"size:16;index" json:"status"` // enabled|paused
	LastDoneAt    *time.Time `json:"lastDoneAt"`
	NextDueAt     time.Time  `gorm:"index" json:"nextDueAt"`
	ActiveOrderID uint       `gorm:"index" json:"activeOrderId"`
	LastCost      float64    `json:"lastCost"`
	Source        string     `gorm:"size:16" json:"source"` // measured|seed
	IsDemo        bool       `json:"isDemo"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
	Overdue       bool       `gorm:"-" json:"overdue"`
	DueSoon       bool       `gorm:"-" json:"dueSoon"`
	WoCode        string     `gorm:"-" json:"woCode,omitempty"`
	WoStatus      string     `gorm:"-" json:"woStatus,omitempty"`
	WoStatusName  string     `gorm:"-" json:"woStatusName,omitempty"`
}

func (T29b4MaintPlan) TableName() string { return "t29b4_maint_plans" }

// T29b4OrderDeviceMap 工单-设备-维保计划关联映射（支撑主厂故障报修与维保完工回写）
type T29b4OrderDeviceMap struct {
	model.Base
	WorkOrderID   uint       `gorm:"uniqueIndex" json:"workOrderId"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	DeviceID      uint       `gorm:"index" json:"deviceId"`
	DeviceCode    string     `gorm:"size:64" json:"deviceCode"`
	DeviceName    string     `gorm:"size:128" json:"deviceName"`
	StationType   string     `gorm:"size:16" json:"stationType"`
	MaintPlanID   uint       `gorm:"index" json:"maintPlanId"` // >0 表示定期维保触发，0 表示故障报修
	FaultSeverity string     `gorm:"size:16" json:"faultSeverity"`
	FaultSymptom  string     `gorm:"type:text" json:"faultSymptom"`
	ReportedBy    string     `gorm:"size:64" json:"reportedBy"`
	ReportedAt    time.Time  `gorm:"index" json:"reportedAt"`
	ResolvedAt    *time.Time `json:"resolvedAt"`
	MaintSynced   bool       `json:"maintSynced"`
	MaintRecordID uint       `json:"maintRecordId"`
}

func (T29b4OrderDeviceMap) TableName() string { return "t29b4_order_device_maps" }

// T29b4InspectAccept 统一巡检计划关联与工单关闭联动验收记录
type T29b4InspectAccept struct {
	model.Base
	InspectionID uint       `gorm:"index" json:"inspectionId"` // BizInspection.ID
	ItemID       uint       `gorm:"index" json:"itemId"`       // BizInspectItem.ID（0 表示整单）
	PlanID       uint       `gorm:"index" json:"planId"`       // EqInspectPlan.ID
	EqRecordID   uint       `gorm:"index" json:"eqRecordId"`   // EqInspectRecord.ID
	PlantID      uint       `gorm:"index" json:"plantId"`
	WorkOrderID  uint       `gorm:"index" json:"workOrderId"`
	AcceptStatus string     `gorm:"size:24;index" json:"acceptStatus"` // none|wait_wo|ready_accept|accepted|rejected
	AcceptedBy   string     `gorm:"size:64" json:"acceptedBy"`
	AcceptedByID uint       `json:"acceptedById"`
	AcceptedAt   *time.Time `json:"acceptedAt"`
	AcceptNote   string     `gorm:"type:text" json:"acceptNote"`
	AutoSynced   bool       `json:"autoSynced"`
}

func (T29b4InspectAccept) TableName() string { return "t29b4_inspect_accepts" }

// ---------------------------------------------------------------- 路由注册

func (h *H) t29b4Register(a *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(
		&T29b4MonthlyReport{},
		&T29b4MaintPlan{},
		&T29b4OrderDeviceMap{},
		&T29b4InspectAccept{},
	); err != nil {
		fmt.Println("t29b4 automigrate:", err)
	}
	if h.DemoSeedEnabled() {
		h.t29b4SeedMaintPlans()
	}

	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	rg := b.Group("/report/ops", bizMenuGuard("report"))

	// 1. 按业态区分化验
	bizR(rg, "GET", "/lab", "按业态化验数据查询", h.t29b4LabGet)
	bizR(rg, "PUT", "/lab", "按业态化验录入保存", bizNeed("report.lab.edit"), h.t29b4LabSave)

	// 2. 运行月报
	bizR(rg, "GET", "/monthly", "运行月报详情与聚合", h.t29b4MonthlyGet)
	bizR(rg, "GET", "/monthly/list", "运行月报列表", h.t29b4MonthlyList)
	bizR(rg, "POST", "/monthly", "运行月报保存提交", bizNeed("report.daily.edit"), h.t29b4MonthlySave)
	bizR(rg, "POST", "/monthly/:id/approve", "运行月报审核", bizNeed("report.daily.approve"), h.t29b4MonthlyApprove)

	// 3. 统一巡检计划 - 执行 - 工单 - 验收闭环
	bizR(rg, "GET", "/inspect/plans", "统一巡检计划列表", h.t29b4InspectPlans)
	bizR(rg, "POST", "/inspect/plans", "新增巡检计划", bizNeed("equip.inspect.edit"), h.t29b4InspectPlanSave)
	bizR(rg, "POST", "/inspect/plans/:id/status", "巡检计划启停", bizNeed("equip.inspect.edit"), h.t29b4InspectPlanToggle)
	bizR(rg, "GET", "/inspect/records", "统一巡检记录列表", h.t29b4InspectRecords)
	bizR(rg, "GET", "/inspect/records/:id", "统一巡检记录详情", h.t29b4InspectDetail)
	bizR(rg, "POST", "/inspect/records", "统一巡检登记", bizNeed("report.inspect.edit"), h.t29b4InspectCreate)
	bizR(rg, "POST", "/inspect/items/:id/towo", "巡检异常转工单", bizNeed("report.inspect.towo"), h.t29b4InspectItemToWo)
	bizR(rg, "POST", "/inspect/accept", "巡检工单闭环验收", bizNeed("report.daily.approve"), h.t29b4InspectAcceptAction)

	// 4. 定期维保计划与执行回写
	bizR(rg, "GET", "/maint/plans", "定期维保计划列表", h.t29b4MaintPlanList)
	bizR(rg, "POST", "/maint/plans", "新增定期维保计划", bizNeed("equip.inspect.edit"), h.t29b4MaintPlanCreate)
	bizR(rg, "POST", "/maint/plans/:id/status", "维保计划启停", bizNeed("equip.inspect.edit"), h.t29b4MaintPlanToggle)
	bizR(rg, "POST", "/maint/plans/:id/trigger", "到期触发维保工单", bizNeed("order.create"), h.t29b4MaintPlanTrigger)
	bizR(rg, "POST", "/maint/plans/:id/complete", "维保完工回写台账", bizNeed("order.handle"), h.t29b4MaintPlanComplete)
	bizR(rg, "GET", "/maint/records", "设备维保记录列表", h.t29b4MaintRecordList)

	// 5. 主厂站/管网设备故障报修 & 设备完好率统计
	bizR(rg, "GET", "/devices", "可报修设备列表", h.t29b4DeviceList)
	bizR(rg, "GET", "/devices/availability", "设备完好率与MTBF统计", h.t29b4DeviceAvailability)
	bizR(rg, "GET", "/faults", "主厂设备故障报修列表", h.t29b4DeviceFaultList)
	bizR(rg, "POST", "/faults", "主厂设备故障报修", bizNeed("order.create"), h.t29b4DeviceFaultCreate)
	bizR(rg, "POST", "/faults/:id/sync", "故障工单完工同步维保", bizNeed("order.handle"), h.t29b4DeviceFaultSync)
}

// ---------------------------------------------------------------- 工具函数

var t29b4Seq uint32

func t29b4Code(prefix string) string {
	n := atomic.AddUint32(&t29b4Seq, 1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, bizNow().Format("0601021504"), n)
}

func t29b4Round(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

func t29b4FloatPtr(v float64) *float64 { return &v }

func t29b4MonthArg(s string) (string, bool) {
	s = strings.TrimSpace(s)
	cur := bizNow().Format("2006-01")
	if s == "" {
		return cur, true
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return "", false
	}
	m := t.Format("2006-01")
	if m > cur {
		return "", false
	}
	return m, true
}

func t29b4SplitPlanItems(items string) []struct {
	Area  string `json:"area"`
	Point string `json:"point"`
} {
	parts := strings.FieldsFunc(items, func(r rune) bool {
		return r == '；' || r == ';' || r == '\n' || r == '\r' || r == '、'
	})
	var out []struct {
		Area  string `json:"area"`
		Point string `json:"point"`
	}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, struct {
			Area  string `json:"area"`
			Point string `json:"point"`
		}{Area: "计划点位", Point: p})
	}
	return out
}

// ---------------------------------------------------------------- 1. 供水/污水按业态区分化验

type t29b4LabDef struct {
	Code   string   `json:"code"`
	Name   string   `json:"name"`
	Unit   string   `json:"unit"`
	Min    *float64 `json:"min,omitempty"`
	Limit  float64  `json:"limit"`
	HasMax bool     `json:"hasMax"`
	Rule   string   `json:"rule"`
}

var t29b4SupplyLabDefs = []t29b4LabDef{
	{Code: "turbidity", Name: "出厂水浊度", Unit: "NTU", Limit: 1.0, HasMax: true, Rule: "≤ 1.0 NTU"},
	{Code: "cl_factory", Name: "出厂水游离余氯", Unit: "mg/L", Min: t29b4FloatPtr(0.3), Limit: 4.0, HasMax: true, Rule: "0.3–4.0 mg/L"},
	{Code: "cl_tap", Name: "管网末梢余氯", Unit: "mg/L", Min: t29b4FloatPtr(0.05), Limit: 4.0, HasMax: true, Rule: "≥ 0.05 mg/L"},
	{Code: "ph", Name: "pH 值", Unit: "无量纲", Min: t29b4FloatPtr(6.5), Limit: 8.5, HasMax: true, Rule: "6.5–8.5"},
	{Code: "codmn", Name: "高锰酸盐指数 (CODMn)", Unit: "mg/L", Limit: 3.0, HasMax: true, Rule: "≤ 3.0 mg/L"},
	{Code: "nh3n", Name: "氨氮 (以N计)", Unit: "mg/L", Limit: 0.5, HasMax: true, Rule: "≤ 0.5 mg/L"},
	{Code: "coliform", Name: "总大肠菌群", Unit: "MPN/100mL", Limit: 0, HasMax: true, Rule: "0（不得检出）"},
	{Code: "colony", Name: "菌落总数", Unit: "CFU/mL", Limit: 100, HasMax: true, Rule: "≤ 100 CFU/mL"},
	{Code: "iron", Name: "铁", Unit: "mg/L", Limit: 0.3, HasMax: true, Rule: "≤ 0.3 mg/L"},
	{Code: "manganese", Name: "锰", Unit: "mg/L", Limit: 0.1, HasMax: true, Rule: "≤ 0.1 mg/L"},
}

func (h *H) t29b4LabDefs(sector, standard string) (string, []t29b4LabDef) {
	sec := strings.TrimSpace(strings.ToLower(sector))
	std := strings.TrimSpace(strings.ToLower(standard))
	if sec == "" || sec == "auto" {
		if std == "supply" {
			sec = "supply"
		} else {
			sec = "wwtp"
		}
	}
	if sec == "supply" {
		out := make([]t29b4LabDef, len(t29b4SupplyLabDefs))
		copy(out, t29b4SupplyLabDefs)
		return "supply", out
	}
	base := h.bizLabDefs()
	gbLimits := map[string]float64{"cod_out": 50, "nh3_out": 5, "tn_out": 15, "tp_out": 0.5}
	out := make([]t29b4LabDef, 0, len(base))
	for _, d := range base {
		lim := d.Limit
		if std == "gb" {
			if gl, ok := gbLimits[d.Code]; ok {
				lim = gl
			}
		}
		rule := "仅记录"
		if lim > 0 {
			rule = fmt.Sprintf("≤ %g %s", lim, d.Unit)
		}
		out = append(out, t29b4LabDef{
			Code: d.Code, Name: d.Name, Unit: d.Unit,
			Limit: lim, HasMax: lim > 0, Rule: rule,
		})
	}
	return "wwtp", out
}

func t29b4LabExceeds(def t29b4LabDef, v float64) bool {
	if def.Min != nil && v < *def.Min {
		return true
	}
	if def.HasMax && v > def.Limit {
		return true
	}
	return false
}

func (h *H) t29b4DetectSupplyPlant(pid uint) bool {
	if !h.DB.Migrator().HasTable(&SupPlant{}) {
		return false
	}
	var cnt int64
	h.DB.Model(&SupPlant{}).Where("plant_id = ?", pid).Count(&cnt)
	return cnt > 0
}

func (h *H) t29b4LabGet(c *gin.Context) {
	pid, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		resp.Fail(c, 403, "无权查看该厂站")
		return
	}
	day, ok := bizDayArg(c.Query("day"))
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	sector := c.Query("sector")
	standard := c.Query("standard")
	sec, defs := h.t29b4LabDefs(sector, standard)
	codes := make([]string, 0, len(defs))
	for _, d := range defs {
		codes = append(codes, d.Code)
	}
	var recs []BizLabRecord
	h.DB.Where("plant_id = ? AND day = ? AND code IN ?", pid, day, codes).Find(&recs)
	vm := map[string]BizLabRecord{}
	operator, updated := "", time.Time{}
	for _, r := range recs {
		vm[r.Code] = r
		if r.UpdatedAt.After(updated) {
			updated, operator = r.UpdatedAt, r.Operator
		}
	}
	items, over := []gin.H{}, 0
	for _, d := range defs {
		it := gin.H{
			"code": d.Code, "name": d.Name, "unit": d.Unit,
			"min": d.Min, "limit": d.Limit, "hasMax": d.HasMax, "rule": d.Rule,
			"value": nil, "over": false, "source": "missing", "isDemo": false, "asOf": nil,
		}
		if r, has := vm[d.Code]; has {
			it["value"] = r.Value
			it["source"] = "measured"
			it["asOf"] = r.UpdatedAt
			if t29b4LabExceeds(d, r.Value) {
				it["over"] = true
				over++
			}
		}
		items = append(items, it)
	}
	t, _ := time.ParseInLocation("2006-01-02", day, bizLoc)
	from := t.AddDate(0, 0, -13).Format("2006-01-02")
	var hist []BizLabRecord
	h.DB.Where("plant_id = ? AND day >= ? AND day <= ? AND code IN ?", pid, from, day, codes).Order("day").Find(&hist)
	hm, days := map[string]map[string]float64{}, []string{}
	for _, r := range hist {
		if hm[r.Day] == nil {
			hm[r.Day] = map[string]float64{}
			days = append(days, r.Day)
		}
		hm[r.Day][r.Code] = r.Value
	}
	history := []gin.H{}
	for _, d := range days {
		history = append(history, gin.H{"day": d, "values": hm[d]})
	}
	var upd any
	if !updated.IsZero() {
		upd = updated
	}
	resp.OK(c, gin.H{
		"plantId": pid, "day": day, "sector": sec, "standard": standard,
		"hasSupplyPlant": h.t29b4DetectSupplyPlant(pid),
		"items":          items, "over": over, "filled": len(recs),
		"operator": operator, "updatedAt": upd, "history": history,
	})
}

func (h *H) t29b4LabSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID  uint                `json:"plantId"`
		Day      string              `json:"day"`
		Sector   string              `json:"sector"`
		Standard string              `json:"standard"`
		Values   map[string]*float64 `json:"values"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Values) == 0 {
		resp.Fail(c, 400, "请填写化验数据")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权录入该厂站数据")
		return
	}
	day, ok := bizDayArg(in.Day)
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	sec, defs := h.t29b4LabDefs(in.Sector, in.Standard)
	dm := map[string]t29b4LabDef{}
	for _, d := range defs {
		dm[d.Code] = d
	}
	for code, v := range in.Values {
		d, exists := dm[code]
		if !exists {
			resp.Fail(c, 400, "当前业态不支持该化验指标："+code)
			return
		}
		if v != nil && (*v < 0 || *v > 100000 || math.IsNaN(*v)) {
			resp.Fail(c, 400, d.Name+" 数值不合理")
			return
		}
	}
	saved := 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for code, v := range in.Values {
			if v == nil {
				if err := tx.Where("plant_id = ? AND day = ? AND code = ?", in.PlantID, day, code).Delete(&BizLabRecord{}).Error; err != nil {
					return err
				}
				continue
			}
			var r BizLabRecord
			tx.Where("plant_id = ? AND day = ? AND code = ?", in.PlantID, day, code).Limit(1).Find(&r)
			r.PlantID, r.Day, r.Code = in.PlantID, day, code
			r.Value = math.Round(*v*1000) / 1000
			r.OperatorID, r.Operator = b.User.ID, b.User.Name
			if err := tx.Save(&r).Error; err != nil {
				return err
			}
			saved++
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	overs := []string{}
	orgPath := h.bizPlantOrgPath(in.PlantID)
	pname := h.plantNames([]uint{in.PlantID})[in.PlantID]
	for _, d := range defs {
		v := in.Values[d.Code]
		if v == nil || !t29b4LabExceeds(d, *v) {
			continue
		}
		overs = append(overs, fmt.Sprintf("%s %g%s（标准 %s）", d.Name, *v, d.Unit, d.Rule))
		title := fmt.Sprintf("%s %s %s化验%s超限", pname, day, map[string]string{"supply": "供水", "wwtp": "污水"}[sec], d.Name)
		var n int64
		h.DB.Model(&model.Alarm{}).Where("plant_id = ? AND title = ?", in.PlantID, title).Count(&n)
		if n > 0 {
			continue
		}
		h.DB.Create(&model.Alarm{
			PlantID: in.PlantID, OrgPath: orgPath, Level: 2, Category: "水质", Source: "rule",
			Title: title, Status: "open",
			Content: fmt.Sprintf("化验录入(%s) %s %g %s，超出标准 %s。录入人：%s。", sec, d.Name, *v, d.Unit, d.Rule, b.User.Name),
		})
	}
	if len(overs) > 0 {
		h.bizNotify(orgPath, b.User.ID, "report", pname+" "+day+" 化验数据超限", strings.Join(overs, "；"), "/biz/report/lab", b.User.Name)
	}
	resp.OK(c, gin.H{"saved": saved, "over": overs, "sector": sec})
}

// ---------------------------------------------------------------- 2. 运行月报聚合、填报与审核

type t29b4MonthlyAgg struct {
	InflowTotal     *float64   `json:"inflowTotal"`
	PowerTotal      *float64   `json:"powerTotal"`
	PacTotal        *float64   `json:"pacTotal"`
	CarbonTotal     *float64   `json:"carbonTotal"`
	SludgeTotal     *float64   `json:"sludgeTotal"`
	DailyCount      int        `json:"dailyCount"`
	ApprovedDaily   int        `json:"approvedDaily"`
	LabSampleCount  int        `json:"labSampleCount"`
	WaterPassRate   *float64   `json:"waterPassRate"`
	WaterPassSource string     `json:"waterPassSource"`
	FaultCount      int        `json:"faultCount"`
	MaintDoneCount  int        `json:"maintDoneCount"`
	Source          string     `json:"source"`
	IsDemo          bool       `json:"isDemo"`
	AsOf            *time.Time `json:"asOf"`
}

func (h *H) t29b4AggregateMonth(pid uint, month string) t29b4MonthlyAgg {
	agg := t29b4MonthlyAgg{Source: "missing", WaterPassSource: "missing", IsDemo: false}
	var dailies []BizDailyReport
	h.DB.Where("plant_id = ? AND day LIKE ?", pid, month+"-%").Order("day").Find(&dailies)

	var appList []BizDailyReport
	for _, d := range dailies {
		agg.DailyCount++
		if d.Status == "approved" {
			agg.ApprovedDaily++
			appList = append(appList, d)
		}
	}
	useList := appList
	if len(useList) > 0 {
		agg.Source = "measured"
	} else if len(dailies) > 0 {
		useList = dailies
		agg.Source = "estimated" // 含未审核日报的暂估汇总
	}
	var latest time.Time
	if len(useList) > 0 {
		var inflow, power, pac, carbon, sludge float64
		for _, d := range useList {
			inflow += d.Inflow
			power += d.Power
			pac += d.Pac
			carbon += d.Carbon
			sludge += d.Sludge
			if d.UpdatedAt.After(latest) {
				latest = d.UpdatedAt
			}
		}
		agg.InflowTotal = t29b4FloatPtr(t29b4Round(inflow, 1))
		agg.PowerTotal = t29b4FloatPtr(t29b4Round(power, 1))
		agg.PacTotal = t29b4FloatPtr(t29b4Round(pac, 1))
		agg.CarbonTotal = t29b4FloatPtr(t29b4Round(carbon, 1))
		agg.SludgeTotal = t29b4FloatPtr(t29b4Round(sludge, 2))
	}

	// 化验达标率（合并污水与供水有标准限值的实测化验项）
	ruleMap := map[string]t29b4LabDef{}
	for _, d := range t29b4SupplyLabDefs {
		ruleMap[d.Code] = d
	}
	for _, d := range h.bizLabDefs() {
		if d.Limit > 0 {
			ruleMap[d.Code] = t29b4LabDef{Code: d.Code, Name: d.Name, Unit: d.Unit, Limit: d.Limit, HasMax: true}
		}
	}
	var labs []BizLabRecord
	h.DB.Where("plant_id = ? AND day LIKE ?", pid, month+"-%").Find(&labs)
	checked, passed := 0, 0
	for _, l := range labs {
		if def, ok := ruleMap[l.Code]; ok {
			checked++
			if !t29b4LabExceeds(def, l.Value) {
				passed++
			}
			if l.UpdatedAt.After(latest) {
				latest = l.UpdatedAt
			}
		}
	}
	agg.LabSampleCount = checked
	if checked > 0 {
		agg.WaterPassRate = t29b4FloatPtr(t29b4Round(float64(passed)/float64(checked)*100, 1))
		agg.WaterPassSource = "measured"
	}

	// 月区间统计维保与维修工单
	mStart, err := time.ParseInLocation("2006-01", month, bizLoc)
	if err == nil {
		mEnd := mStart.AddDate(0, 1, 0)
		var maintCnt, faultCnt int64
		h.DB.Model(&model.MaintRecord{}).Where("plant_id = ? AND done_at >= ? AND done_at < ?", pid, mStart, mEnd).Count(&maintCnt)
		h.DB.Model(&model.WorkOrder{}).Where("plant_id = ? AND type = ? AND created_at >= ? AND created_at < ?", pid, "维修", mStart, mEnd).Count(&faultCnt)
		agg.MaintDoneCount = int(maintCnt)
		agg.FaultCount = int(faultCnt)
	}
	if !latest.IsZero() {
		t := latest
		agg.AsOf = &t
	}
	return agg
}

func (h *H) t29b4MonthlyGet(c *gin.Context) {
	b := bizGet(c)
	pid, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		resp.Fail(c, 403, "无权查看该厂站")
		return
	}
	month, ok := t29b4MonthArg(c.Query("month"))
	if !ok {
		resp.Fail(c, 400, "月份格式错误或晚于本月")
		return
	}
	var mr T29b4MonthlyReport
	h.DB.Where("plant_id = ? AND month = ?", pid, month).Limit(1).Find(&mr)
	names := h.plantNames(b.sc.PlantIDs)
	agg := h.t29b4AggregateMonth(pid, month)
	if mr.ID == 0 {
		mr = T29b4MonthlyReport{
			PlantID: pid, Month: month,
			InflowTotal: agg.InflowTotal, PowerTotal: agg.PowerTotal,
			PacTotal: agg.PacTotal, CarbonTotal: agg.CarbonTotal, SludgeTotal: agg.SludgeTotal,
			DailyCount: agg.DailyCount, ApprovedDaily: agg.ApprovedDaily,
			LabSampleCount: agg.LabSampleCount, WaterPassRate: agg.WaterPassRate,
			FaultCount: agg.FaultCount, MaintDoneCount: agg.MaintDoneCount,
			Source: agg.Source, IsDemo: false, AsOf: agg.AsOf,
			StatusName: "未填报",
		}
	} else {
		mr.StatusName = bizDailyStatusName[mr.Status]
	}
	mr.PlantName = names[pid]
	editable := b.can("report.daily.edit") && (mr.Status == "" || mr.Status == "draft" || mr.Status == "rejected")
	approvable := b.can("report.daily.approve") && mr.Status == "submitted"

	var recent []T29b4MonthlyReport
	h.DB.Where("plant_id = ?", pid).Order("month desc").Limit(12).Find(&recent)
	for i := range recent {
		recent[i].StatusName = bizDailyStatusName[recent[i].Status]
	}

	qualityLock := gin.H{"locked": false}
	if msg := h.t43DataMonthlyUnlockBlock(pid, month); msg != "" {
		ql := gin.H{"locked": true, "reason": msg}
		if h.DB.Migrator().HasTable(&T43DataQualityLock{}) {
			var lk T43DataQualityLock
			if h.DB.Where("plant_id = ? AND month = ? AND status = ?", pid, month, "locked").
				Order("id desc").Limit(1).Find(&lk).Error == nil && lk.ID > 0 {
				ql["compositeScore"] = lk.CompositeScore
				ql["thresholdScore"] = lk.ThresholdScore
				ql["openSevereCount"] = lk.OpenSevereCount
			}
		}
		qualityLock = ql
	}

	resp.OK(c, gin.H{
		"report":      mr,
		"aggregation": agg,
		"editable":    editable,
		"approvable":  approvable,
		"recent":      recent,
		"qualityLock": qualityLock,
	})
}

func (h *H) t29b4MonthlyList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&T29b4MonthlyReport{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if m := c.Query("month"); m != "" {
		q = q.Where("month = ?", m)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T29b4MonthlyReport
	q.Order("month desc, plant_id").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].StatusName = bizDailyStatusName[list[i].Status]
	}
	var pending int64
	h.DB.Model(&T29b4MonthlyReport{}).Where("plant_id IN ? AND status = ?", b.sc.PlantIDs, "submitted").Count(&pending)
	resp.OK(c, gin.H{"list": list, "total": total, "pending": pending})
}

func (h *H) t29b4MonthlySave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID       uint     `json:"plantId"`
		Month         string   `json:"month"`
		Action        string   `json:"action"` // save|submit
		InflowTotal   *float64 `json:"inflowTotal"`
		PowerTotal    *float64 `json:"powerTotal"`
		PacTotal      *float64 `json:"pacTotal"`
		CarbonTotal   *float64 `json:"carbonTotal"`
		SludgeTotal   *float64 `json:"sludgeTotal"`
		SummaryNote   string   `json:"summaryNote"`
		EquipNote     string   `json:"equipNote"`
		PlanNextMonth string   `json:"planNextMonth"`
		RefreshAgg    bool     `json:"refreshAgg"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权填报该厂站月报")
		return
	}
	month, ok := t29b4MonthArg(in.Month)
	if !ok {
		resp.Fail(c, 400, "月份格式错误或晚于本月")
		return
	}
	for _, ptr := range []*float64{in.InflowTotal, in.PowerTotal, in.PacTotal, in.CarbonTotal, in.SludgeTotal} {
		if ptr != nil && (*ptr < 0 || math.IsNaN(*ptr)) {
			resp.Fail(c, 400, "月报汇总数值不能为负")
			return
		}
	}
	submit := in.Action == "submit"
	if submit && strings.TrimSpace(in.SummaryNote) == "" {
		resp.Fail(c, 400, "提交审核前请填写本月运行总结说明")
		return
	}
	var mr T29b4MonthlyReport
	h.DB.Where("plant_id = ? AND month = ?", in.PlantID, month).Limit(1).Find(&mr)
	if mr.Status == "submitted" || mr.Status == "approved" {
		resp.Fail(c, 400, "月报"+bizDailyStatusName[mr.Status]+"，不能修改")
		return
	}
	prev := mr.Status
	agg := h.t29b4AggregateMonth(in.PlantID, month)

	mr.PlantID, mr.Month = in.PlantID, month
	mr.DailyCount, mr.ApprovedDaily = agg.DailyCount, agg.ApprovedDaily
	mr.LabSampleCount, mr.WaterPassRate = agg.LabSampleCount, agg.WaterPassRate
	mr.FaultCount, mr.MaintDoneCount = agg.FaultCount, agg.MaintDoneCount
	mr.Source, mr.IsDemo, mr.AsOf = agg.Source, false, agg.AsOf

	if in.RefreshAgg || (in.InflowTotal == nil && in.PowerTotal == nil && mr.ID == 0) {
		mr.InflowTotal, mr.PowerTotal = agg.InflowTotal, agg.PowerTotal
		mr.PacTotal, mr.CarbonTotal, mr.SludgeTotal = agg.PacTotal, agg.CarbonTotal, agg.SludgeTotal
	} else {
		mr.InflowTotal, mr.PowerTotal = in.InflowTotal, in.PowerTotal
		mr.PacTotal, mr.CarbonTotal, mr.SludgeTotal = in.PacTotal, in.CarbonTotal, in.SludgeTotal
	}
	mr.SummaryNote = strings.TrimSpace(in.SummaryNote)
	mr.EquipNote = strings.TrimSpace(in.EquipNote)
	mr.PlanNextMonth = strings.TrimSpace(in.PlanNextMonth)
	mr.Submitter, mr.SubmitterID = b.User.Name, b.User.ID
	if submit {
		now := time.Now()
		mr.Status, mr.SubmittedAt = "submitted", &now
		mr.Approver, mr.ApproverID, mr.ApprovedAt = "", 0, nil
	} else {
		mr.Status = "draft"
	}

	var err error
	if mr.ID == 0 {
		err = h.DB.Create(&mr).Error
	} else {
		r := h.DB.Model(&T29b4MonthlyReport{}).Where("id = ? AND status = ?", mr.ID, prev).Select("*").Omit("id", "created_at").Updates(&mr)
		err = r.Error
		if err == nil && r.RowsAffected == 0 {
			resp.Fail(c, 409, "月报状态已变化，请刷新后重试")
			return
		}
	}
	if err != nil {
		resp.Fail(c, 409, "保存失败："+err.Error())
		return
	}
	if submit {
		pname := h.plantNames([]uint{mr.PlantID})[mr.PlantID]
		h.bizNotify(h.bizPlantOrgPath(mr.PlantID), b.User.ID, "report", pname+" "+month+" 运行月报待审核",
			fmt.Sprintf("%s 已提交月报（覆盖日报 %d 天，已审核 %d 天）。", b.User.Name, mr.DailyCount, mr.ApprovedDaily),
			fmt.Sprintf("/biz/report/monthly?plantId=%d&month=%s", mr.PlantID, month), b.User.Name)
	}
	mr.StatusName = bizDailyStatusName[mr.Status]
	resp.OK(c, mr)
}

func (h *H) t29b4MonthlyApprove(c *gin.Context) {
	b := bizGet(c)
	var mr T29b4MonthlyReport
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&mr)
	if mr.ID == 0 {
		resp.Fail(c, 404, "月报不存在或无权查看")
		return
	}
	if mr.Status != "submitted" {
		resp.Fail(c, 400, "仅待审核的月报可以审核")
		return
	}
	var in struct {
		Pass    bool   `json:"pass"`
		Opinion string `json:"opinion"`
	}
	c.ShouldBindJSON(&in)
	op := strings.TrimSpace(in.Opinion)
	if !in.Pass && op == "" {
		resp.Fail(c, 400, "请填写退回原因")
		return
	}
	if in.Pass {
		if msg := h.t43DataMonthlyUnlockBlock(mr.PlantID, mr.Month); msg != "" {
			resp.Fail(c, 400, msg)
			return
		}
	}
	if op == "" {
		op = "审核通过"
	}
	st := "approved"
	if !in.Pass {
		st = "rejected"
	}
	r := h.DB.Model(&T29b4MonthlyReport{}).Where("id = ? AND status = ?", mr.ID, "submitted").
		Updates(map[string]any{"status": st, "approver": b.User.Name, "approver_id": b.User.ID, "approved_at": time.Now(), "opinion": op})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, 409, "月报状态已变化，请刷新后重试")
		return
	}
	pname := h.plantNames([]uint{mr.PlantID})[mr.PlantID]
	h.bizNotify(h.bizPlantOrgPath(mr.PlantID), b.User.ID, "report", fmt.Sprintf("%s %s 运行月报%s", pname, mr.Month, bizDailyStatusName[st]),
		b.User.Name+"："+op, fmt.Sprintf("/biz/report/monthly?plantId=%d&month=%s", mr.PlantID, mr.Month), b.User.Name)
	resp.OK(c, gin.H{"id": mr.ID, "status": st, "statusName": bizDailyStatusName[st]})
}

// ---------------------------------------------------------------- 3. 统一巡检计划 - 执行 - 工单 - 验收闭环

var t29b4AcceptStatusName = map[string]string{
	"none":         "无需验收",
	"wait_wo":      "工单处理中",
	"ready_accept": "待验收（工单已结案）",
	"accepted":     "已验收闭环",
	"rejected":     "验收退回",
}

func (h *H) t29b4ReconcileInspect(plantIDs []uint) {
	if len(plantIDs) == 0 {
		return
	}
	var items []BizInspectItem
	h.DB.Where("plant_id IN ? AND work_order_id > 0", plantIDs).Find(&items)
	woIDs := []uint{}
	for _, it := range items {
		woIDs = append(woIDs, it.WorkOrderID)
	}
	var accepts []T29b4InspectAccept
	h.DB.Where("plant_id IN ? AND work_order_id > 0", plantIDs).Find(&accepts)
	for _, ac := range accepts {
		woIDs = append(woIDs, ac.WorkOrderID)
	}
	if len(woIDs) == 0 {
		return
	}
	var wos []model.WorkOrder
	h.DB.Where("id IN ?", woIDs).Find(&wos)
	woMap := map[uint]model.WorkOrder{}
	for _, w := range wos {
		woMap[w.ID] = w
	}
	acByItem := map[uint]T29b4InspectAccept{}
	for _, ac := range accepts {
		if ac.ItemID > 0 {
			acByItem[ac.ItemID] = ac
		}
	}
	for _, it := range items {
		w, ok := woMap[it.WorkOrderID]
		if !ok {
			continue
		}
		ac, exists := acByItem[it.ID]
		if !exists {
			st := "wait_wo"
			auto := false
			if w.Status == "done" {
				st, auto = "ready_accept", true
			}
			var insLink T29b4InspectAccept
			h.DB.Where("inspection_id = ? AND item_id = 0", it.InspectionID).Limit(1).Find(&insLink)
			h.DB.Create(&T29b4InspectAccept{
				InspectionID: it.InspectionID, ItemID: it.ID, PlanID: insLink.PlanID, EqRecordID: insLink.EqRecordID,
				PlantID: it.PlantID, WorkOrderID: w.ID, AcceptStatus: st, AutoSynced: auto,
			})
			continue
		}
		if w.Status == "done" && (ac.AcceptStatus == "" || ac.AcceptStatus == "none" || ac.AcceptStatus == "wait_wo") {
			h.DB.Model(&T29b4InspectAccept{}).Where("id = ?", ac.ID).Updates(map[string]any{
				"accept_status": "ready_accept", "auto_synced": true,
			})
		}
	}
}

func (h *H) t29b4InspectPlans(c *gin.Context) {
	b := bizGet(c)
	ids := b.sc.PlantIDs
	if v := c.Query("plantId"); v != "" {
		pid, ok := bizPlantIDArg(c, v)
		if !ok {
			resp.Fail(c, 403, "无权查看该厂站")
			return
		}
		ids = []uint{pid}
	}
	var plans []EqInspectPlan
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, id desc").Find(&plans)
	names := h.plantNames(ids)

	type st struct {
		PlanID uint
		Status string
		N      int64
	}
	var rows []st
	if h.DB.Migrator().HasTable(&EqInspectRecord{}) {
		h.DB.Model(&EqInspectRecord{}).Select("plan_id, status, count(*) n").Where("plant_id IN ? AND start_at >= ?", ids, time.Now().AddDate(0, 0, -14)).Group("plan_id, status").Scan(&rows)
	}
	agg := map[uint]map[string]int64{}
	for _, r := range rows {
		if agg[r.PlanID] == nil {
			agg[r.PlanID] = map[string]int64{}
		}
		agg[r.PlanID][r.Status] = r.N
	}
	out := make([]gin.H, 0, len(plans))
	for _, p := range plans {
		a := agg[p.ID]
		tot := a["done"] + a["abnormal"] + a["missed"]
		rate := 0.0
		if tot > 0 {
			rate = float64(a["done"]+a["abnormal"]) / float64(tot) * 100
		}
		parsed := t29b4SplitPlanItems(p.Items)
		if len(parsed) == 0 {
			for _, pt := range bizInspectPoints {
				parsed = append(parsed, struct {
					Area  string `json:"area"`
					Point string `json:"point"`
				}{Area: pt.Area, Point: pt.Point})
			}
		}
		out = append(out, gin.H{
			"id": p.ID, "code": p.Code, "plantId": p.PlantID, "plantName": names[p.PlantID],
			"name": p.Name, "kind": p.Kind, "route": p.Route, "cycle": p.Cycle,
			"points": p.Points, "items": p.Items, "parsedItems": parsed,
			"team": p.Team, "owner": p.Owner, "status": p.Status, "lastAt": p.LastAt, "nextAt": p.NextAt,
			"count14": tot, "missed14": a["missed"], "abnormal14": a["abnormal"], "rate14": t29b4Round(rate, 1),
		})
	}
	resp.OK(c, out)
}

func (h *H) t29b4InspectPlanSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID uint   `json:"plantId"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Route   string `json:"route"`
		Cycle   string `json:"cycle"`
		Items   string `json:"items"`
		Team    string `json:"team"`
		Owner   string `json:"owner"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Items) == "" {
		resp.Fail(c, 400, "计划名称与巡检检查项必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站新增巡检计划")
		return
	}
	if strings.TrimSpace(in.Kind) == "" {
		in.Kind = "日常巡检"
	}
	if strings.TrimSpace(in.Route) == "" {
		in.Route = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Cycle) == "" {
		in.Cycle = "每日"
	}
	if strings.TrimSpace(in.Owner) == "" {
		in.Owner = b.User.Name
	}
	parsed := t29b4SplitPlanItems(in.Items)
	pts := len(parsed)
	if pts == 0 {
		pts = 1
	}
	now := time.Now()
	next := now.Add(24 * time.Hour)
	if in.Cycle == "每班" {
		next = now.Add(12 * time.Hour)
	} else if in.Cycle == "每周" {
		next = now.AddDate(0, 0, 7)
	}
	plan := EqInspectPlan{
		PlantID: in.PlantID, Code: t29b4Code("XJ"), Name: strings.TrimSpace(in.Name),
		Kind: strings.TrimSpace(in.Kind), Route: strings.TrimSpace(in.Route),
		Cycle: strings.TrimSpace(in.Cycle), Points: pts, Items: strings.TrimSpace(in.Items),
		Team: strings.TrimSpace(in.Team), Owner: strings.TrimSpace(in.Owner),
		Status: "enabled", NextAt: &next,
	}
	if err := h.DB.Create(&plan).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, plan)
}

func (h *H) t29b4InspectPlanToggle(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Status string `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "enabled" && in.Status != "paused") {
		resp.Fail(c, 400, "状态仅支持 enabled 或 paused")
		return
	}
	res := h.DB.Model(&EqInspectPlan{}).Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Update("status", in.Status)
	if res.Error != nil {
		resp.Fail(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, 404, "巡检计划不存在或无权修改")
		return
	}
	resp.OK(c, gin.H{"status": in.Status})
}

func (h *H) t29b4InspectRecords(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileInspect(b.sc.PlantIDs)
	q := h.bizInspQuery(b)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if d := c.Query("day"); d != "" {
		q = q.Where("day = ?", d)
	}
	if c.Query("abnormal") == "1" {
		q = q.Where("abnormal > 0")
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizInspection
	q.Order("day desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)

	insIDs := make([]uint, 0, len(list))
	for _, x := range list {
		insIDs = append(insIDs, x.ID)
	}
	acceptsByIns := map[uint][]T29b4InspectAccept{}
	planIDs := []uint{}
	if len(insIDs) > 0 {
		var acs []T29b4InspectAccept
		h.DB.Where("inspection_id IN ?", insIDs).Find(&acs)
		for _, ac := range acs {
			acceptsByIns[ac.InspectionID] = append(acceptsByIns[ac.InspectionID], ac)
			if ac.PlanID > 0 {
				planIDs = append(planIDs, ac.PlanID)
			}
		}
	}
	planMap := map[uint]EqInspectPlan{}
	if len(planIDs) > 0 {
		var ps []EqInspectPlan
		h.DB.Where("id IN ?", planIDs).Find(&ps)
		for _, pl := range ps {
			planMap[pl.ID] = pl
		}
	}

	out := make([]gin.H, 0, len(list))
	var readyAccept int64
	for _, x := range list {
		acs := acceptsByIns[x.ID]
		var planID uint
		planName := ""
		acceptSt := "none"
		if x.Abnormal > 0 {
			acceptSt = "wait_wo"
		}
		hasReady, hasAccepted, hasRejected, hasWait := false, false, false, false
		for _, ac := range acs {
			if ac.PlanID > 0 {
				planID = ac.PlanID
				planName = planMap[ac.PlanID].Name
			}
			switch ac.AcceptStatus {
			case "ready_accept":
				hasReady = true
			case "accepted":
				hasAccepted = true
			case "rejected":
				hasRejected = true
			case "wait_wo":
				hasWait = true
			}
		}
		if hasRejected {
			acceptSt = "rejected"
		} else if hasReady {
			acceptSt = "ready_accept"
		} else if hasWait {
			acceptSt = "wait_wo"
		} else if hasAccepted {
			acceptSt = "accepted"
		}
		out = append(out, gin.H{
			"id": x.ID, "plantId": x.PlantID, "plantName": names[x.PlantID],
			"day": x.Day, "shift": x.Shift, "route": x.Route,
			"inspector": x.Inspector, "total": x.Total, "abnormal": x.Abnormal,
			"remark": x.Remark, "createdAt": x.CreatedAt,
			"planId": planID, "planName": planName,
			"acceptStatus": acceptSt, "acceptStatusName": t29b4AcceptStatusName[acceptSt],
		})
	}
	h.DB.Model(&T29b4InspectAccept{}).Where("plant_id IN ? AND accept_status = ?", b.sc.PlantIDs, "ready_accept").Count(&readyAccept)
	var today, pendingAbn int64
	h.bizInspQuery(b).Where("day = ?", bizToday()).Count(&today)
	h.DB.Model(&BizInspectItem{}).Where("plant_id IN ? AND result = ? AND work_order_id = 0", b.sc.PlantIDs, "abnormal").
		Where("inspection_id IN (?)", h.bizInspQuery(b).Select("id")).Count(&pendingAbn)
	resp.OK(c, gin.H{
		"list":  out,
		"total": total,
		"stats": gin.H{"today": today, "pendingAbnormal": pendingAbn, "readyAccept": readyAccept},
	})
}

func (h *H) t29b4InspectDetail(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileInspect(b.sc.PlantIDs)
	var ins BizInspection
	h.bizInspQuery(b).Where("id = ?", c.Param("id")).Limit(1).Find(&ins)
	if ins.ID == 0 {
		resp.Fail(c, 404, "巡检记录不存在或无权查看")
		return
	}
	ins.PlantName = h.plantNames([]uint{ins.PlantID})[ins.PlantID]
	var items []BizInspectItem
	h.DB.Where("inspection_id = ?", ins.ID).Order("id").Find(&items)
	woIDs := []uint{}
	for _, it := range items {
		if it.WorkOrderID > 0 {
			woIDs = append(woIDs, it.WorkOrderID)
		}
	}
	wo := map[uint]model.WorkOrder{}
	if len(woIDs) > 0 {
		var ws []model.WorkOrder
		h.DB.Where("id IN ?", woIDs).Find(&ws)
		for _, w := range ws {
			wo[w.ID] = w
		}
	}
	var acs []T29b4InspectAccept
	h.DB.Where("inspection_id = ?", ins.ID).Find(&acs)
	acByItem := map[uint]T29b4InspectAccept{}
	var planID uint
	for _, ac := range acs {
		if ac.PlanID > 0 {
			planID = ac.PlanID
		}
		if ac.ItemID > 0 {
			acByItem[ac.ItemID] = ac
		}
	}
	planName := ""
	if planID > 0 {
		var pl EqInspectPlan
		if h.DB.Limit(1).Find(&pl, planID); pl.ID > 0 {
			planName = pl.Name
		}
	}
	canAccept := b.can("report.daily.approve")
	rows := []gin.H{}
	for _, it := range items {
		r := gin.H{
			"id": it.ID, "area": it.Area, "point": it.Point,
			"result": it.Result, "detail": it.Detail, "workOrderId": it.WorkOrderID,
		}
		if w, ok := wo[it.WorkOrderID]; ok {
			r["woCode"], r["woStatus"], r["woStatusName"] = w.Code, w.Status, bizWoStatusName[w.Status]
		}
		if ac, ok := acByItem[it.ID]; ok {
			r["acceptStatus"] = ac.AcceptStatus
			r["acceptStatusName"] = t29b4AcceptStatusName[ac.AcceptStatus]
			r["acceptedBy"] = ac.AcceptedBy
			r["acceptedAt"] = ac.AcceptedAt
			r["acceptNote"] = ac.AcceptNote
		} else if it.Result == "abnormal" {
			r["acceptStatus"] = "wait_wo"
			r["acceptStatusName"] = t29b4AcceptStatusName["wait_wo"]
		}
		rows = append(rows, r)
	}
	resp.OK(c, gin.H{
		"inspection": ins,
		"planId":     planID, "planName": planName,
		"items":     rows,
		"canToWo":   b.can("report.inspect.towo"),
		"canAccept": canAccept,
	})
}

func (h *H) t29b4InspectCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID uint   `json:"plantId"`
		PlanID  uint   `json:"planId"`
		Day     string `json:"day"`
		Shift   string `json:"shift"`
		Route   string `json:"route"`
		Remark  string `json:"remark"`
		Items   []struct {
			Area   string `json:"area"`
			Point  string `json:"point"`
			Result string `json:"result"`
			Detail string `json:"detail"`
		} `json:"items"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权登记该厂站巡检")
		return
	}
	day, ok := bizDayArg(in.Day)
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	var plan EqInspectPlan
	if in.PlanID > 0 {
		h.DB.Where("id = ? AND plant_id = ?", in.PlanID, in.PlantID).Limit(1).Find(&plan)
		if plan.ID == 0 {
			resp.Fail(c, 404, "所选巡检计划不存在或不属于该厂站")
			return
		}
		if strings.TrimSpace(in.Route) == "" {
			in.Route = plan.Route
		}
	}
	if len(in.Items) == 0 {
		resp.Fail(c, 400, "请至少登记一个巡检点")
		return
	}
	if in.Shift != "夜班" {
		in.Shift = "白班"
	}
	if strings.TrimSpace(in.Route) == "" {
		in.Route = "全厂巡检路线"
	}
	items := []BizInspectItem{}
	abn := []string{}
	for _, x := range in.Items {
		pt := strings.TrimSpace(x.Point)
		if pt == "" {
			continue
		}
		it := BizInspectItem{PlantID: in.PlantID, Area: strings.TrimSpace(x.Area), Point: pt, Result: "normal", Detail: strings.TrimSpace(x.Detail)}
		if x.Result == "abnormal" {
			if it.Detail == "" {
				resp.Fail(c, 400, fmt.Sprintf("「%s」为异常，请填写情况说明", pt))
				return
			}
			it.Result = "abnormal"
			abn = append(abn, pt+"："+it.Detail)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		resp.Fail(c, 400, "请至少登记一个巡检点")
		return
	}
	ins := BizInspection{
		PlantID: in.PlantID, Day: day, Shift: in.Shift, Route: strings.TrimSpace(in.Route),
		InspectorID: b.User.ID, Inspector: b.User.Name, Total: len(items), Abnormal: len(abn), Remark: strings.TrimSpace(in.Remark),
	}
	var eqRecID uint
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ins).Error; err != nil {
			return err
		}
		for i := range items {
			items[i].InspectionID = ins.ID
		}
		if err := tx.Create(&items).Error; err != nil {
			return err
		}
		if plan.ID > 0 && tx.Migrator().HasTable(&EqInspectRecord{}) {
			now := time.Now()
			st := "done"
			if len(abn) > 0 {
				st = "abnormal"
			}
			rec := EqInspectRecord{
				PlanID: plan.ID, PlantID: in.PlantID, StartAt: now, EndAt: &now,
				Executor: b.User.Name, Status: st, Checked: len(items), Points: len(items),
				Abnormal: len(abn), Findings: strings.Join(abn, "；"),
			}
			if err := tx.Create(&rec).Error; err == nil {
				eqRecID = rec.ID
			}
			tx.Model(&EqInspectPlan{}).Where("id = ?", plan.ID).Update("last_at", now)
		}
		acSt := "none"
		if len(abn) > 0 {
			acSt = "wait_wo"
		}
		return tx.Create(&T29b4InspectAccept{
			InspectionID: ins.ID, ItemID: 0, PlanID: plan.ID, EqRecordID: eqRecID,
			PlantID: in.PlantID, AcceptStatus: acSt,
		}).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if len(abn) > 0 {
		pname := h.plantNames([]uint{in.PlantID})[in.PlantID]
		h.bizNotify(h.bizPlantOrgPath(in.PlantID), b.User.ID, "report", fmt.Sprintf("%s %s%s巡检发现 %d 项异常", pname, day, in.Shift, len(abn)),
			strings.Join(abn, "；"), fmt.Sprintf("/biz/report/inspect?id=%d", ins.ID), b.User.Name)
	}
	resp.OK(c, gin.H{"id": ins.ID, "abnormal": len(abn), "planId": plan.ID, "eqRecordId": eqRecID})
}

func (h *H) t29b4InspectItemToWo(c *gin.Context) {
	b := bizGet(c)
	var it BizInspectItem
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&it)
	if it.ID == 0 {
		resp.Fail(c, 404, "巡检项不存在或无权查看")
		return
	}
	if it.Result != "abnormal" {
		resp.Fail(c, 400, "仅异常项可以转工单")
		return
	}
	if it.WorkOrderID > 0 {
		resp.Fail(c, 400, "该异常项已转过工单")
		return
	}
	var in struct {
		Type     string `json:"type"`
		Priority int    `json:"priority"`
		Assignee string `json:"assignee"`
	}
	c.ShouldBindJSON(&in)
	if in.Type == "" {
		in.Type = "维修"
	}
	const claim = uint(1) << 62
	if r := h.DB.Model(&BizInspectItem{}).Where("id = ? AND work_order_id = 0", it.ID).Update("work_order_id", claim); r.RowsAffected == 0 {
		resp.Fail(c, 409, "该异常项正在或已经转工单")
		return
	}
	w, err := h.bizCreateWO(b, it.PlantID, in.Type, "巡检异常："+it.Area+" · "+it.Point, it.Detail, in.Priority, strings.TrimSpace(in.Assignee), 0, 0, "towo", "由统一巡检异常项转工单")
	if err != nil {
		h.DB.Model(&BizInspectItem{}).Where("id = ?", it.ID).Update("work_order_id", 0)
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Model(&BizInspectItem{}).Where("id = ?", it.ID).Update("work_order_id", w.ID)

	var insLink T29b4InspectAccept
	h.DB.Where("inspection_id = ? AND item_id = 0", it.InspectionID).Limit(1).Find(&insLink)
	if insLink.EqRecordID > 0 {
		h.DB.Model(&EqInspectRecord{}).Where("id = ? AND work_order_id = 0", insLink.EqRecordID).Update("work_order_id", w.ID)
	}
	var itemAc T29b4InspectAccept
	h.DB.Where("item_id = ?", it.ID).Limit(1).Find(&itemAc)
	if itemAc.ID == 0 {
		h.DB.Create(&T29b4InspectAccept{
			InspectionID: it.InspectionID, ItemID: it.ID, PlanID: insLink.PlanID, EqRecordID: insLink.EqRecordID,
			PlantID: it.PlantID, WorkOrderID: w.ID, AcceptStatus: "wait_wo",
		})
	} else {
		h.DB.Model(&T29b4InspectAccept{}).Where("id = ?", itemAc.ID).Updates(map[string]any{
			"work_order_id": w.ID, "accept_status": "wait_wo",
		})
	}
	resp.OK(c, w)
}

func (h *H) t29b4InspectAcceptAction(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		ItemID uint   `json:"itemId"`
		Pass   bool   `json:"pass"`
		Note   string `json:"note"`
	}
	if c.ShouldBindJSON(&in) != nil || in.ItemID == 0 {
		resp.Fail(c, 400, "请指定待验收的巡检异常项")
		return
	}
	var it BizInspectItem
	h.DB.Where("id = ? AND plant_id IN ?", in.ItemID, b.sc.PlantIDs).Limit(1).Find(&it)
	if it.ID == 0 {
		resp.Fail(c, 404, "巡检项不存在或无权验收")
		return
	}
	if it.WorkOrderID == 0 {
		resp.Fail(c, 400, "该异常项尚未转工单")
		return
	}
	var w model.WorkOrder
	h.DB.Limit(1).Find(&w, it.WorkOrderID)
	if w.ID == 0 || w.Status != "done" {
		resp.Fail(c, 400, "关联工单尚未结案，无法验收")
		return
	}
	note := strings.TrimSpace(in.Note)
	if !in.Pass && note == "" {
		resp.Fail(c, 400, "退回验收时请填写不合格原因")
		return
	}
	if note == "" {
		note = "工单闭环复核合格，准予验收"
	}
	now := time.Now()
	st := "accepted"
	if !in.Pass {
		st = "rejected"
	}
	var ac T29b4InspectAccept
	h.DB.Where("item_id = ?", it.ID).Limit(1).Find(&ac)
	if ac.ID == 0 {
		ac = T29b4InspectAccept{
			InspectionID: it.InspectionID, ItemID: it.ID, PlantID: it.PlantID, WorkOrderID: w.ID,
		}
		h.DB.Create(&ac)
	}
	h.DB.Model(&T29b4InspectAccept{}).Where("id = ?", ac.ID).Updates(map[string]any{
		"accept_status": st, "accepted_by": b.User.Name, "accepted_by_id": b.User.ID,
		"accepted_at": &now, "accept_note": note,
	})
	if in.Pass && ac.EqRecordID > 0 {
		// 若该巡检单下全部异常项都已验收，同步把 EqInspectRecord 置为 done
		var unaccepted int64
		h.DB.Model(&T29b4InspectAccept{}).Where("inspection_id = ? AND item_id > 0 AND accept_status <> ?", it.InspectionID, "accepted").Count(&unaccepted)
		if unaccepted == 0 {
			h.DB.Model(&EqInspectRecord{}).Where("id = ?", ac.EqRecordID).Update("status", "done")
		}
	}
	if !in.Pass {
		// 验收退回：派生整改复查工单
		newWo, err := h.bizCreateWO(b, it.PlantID, "维修", "巡检验收退回复查："+it.Point, note+"（原工单 "+w.Code+"）", 1, w.Assignee, 0, 0, "towo", "巡检验收退回重派")
		if err == nil {
			h.DB.Model(&BizInspectItem{}).Where("id = ?", it.ID).Update("work_order_id", newWo.ID)
			h.DB.Model(&T29b4InspectAccept{}).Where("id = ?", ac.ID).Updates(map[string]any{"work_order_id": newWo.ID, "accept_status": "rejected"})
		}
	}
	resp.OK(c, gin.H{"itemId": it.ID, "acceptStatus": st, "acceptStatusName": t29b4AcceptStatusName[st]})
}

// ---------------------------------------------------------------- 4. 设备定期维保计划与执行回写 & 5. 主厂故障报修与完好率

func (h *H) t29b4SeedMaintPlans() {
	var n int64
	h.DB.Model(&T29b4MaintPlan{}).Count(&n)
	if n > 0 {
		return
	}
	var plants []model.Plant
	if h.DB.Order("id").Find(&plants); len(plants) == 0 {
		return
	}
	now := bizNow()
	cycles := []int{30, 90, 180}
	var plans []T29b4MaintPlan
	seq := 0
	for _, pl := range plants {
		var devs []model.Device
		h.DB.Where("plant_id = ? AND critical = ?", pl.ID, true).Order("id").Limit(2).Find(&devs)
		if len(devs) == 0 {
			h.DB.Where("plant_id = ?", pl.ID).Order("id").Limit(2).Find(&devs)
		}
		for i, d := range devs {
			seq++
			cyc := cycles[(seq+i)%len(cycles)]
			last := now.AddDate(0, 0, -cyc+((i*5)-3)) // 一部分临期/逾期，便于演示触发
			next := last.AddDate(0, 0, cyc)
			plans = append(plans, T29b4MaintPlan{
				Code: fmt.Sprintf("MP%02d-%03d", pl.ID, seq), PlantID: pl.ID,
				DeviceID: d.ID, DeviceCode: d.Code, DeviceName: d.Name,
				Kind: "保养", Title: d.Name + "定期预防性维保", CycleDays: cyc,
				Content: fmt.Sprintf("检查 %s 轴承润滑、密封件磨损、紧固件力矩及绝缘电阻测试", d.Name),
				Owner:   []string{"王工", "李工", "张工", "陈工"}[seq%4], Status: "enabled",
				LastDoneAt: &last, NextDueAt: next, Source: "seed", IsDemo: true,
			})
		}
	}
	if len(plans) > 0 {
		h.DB.CreateInBatches(plans, 100)
	}
}

func (h *H) t29b4ReconcileOrders(plantIDs []uint) {
	if len(plantIDs) == 0 {
		return
	}
	var maps []T29b4OrderDeviceMap
	h.DB.Where("plant_id IN ? AND maint_synced = ?", plantIDs, false).Find(&maps)
	if len(maps) == 0 {
		return
	}
	woIDs := make([]uint, 0, len(maps))
	planIDs := []uint{}
	for _, m := range maps {
		woIDs = append(woIDs, m.WorkOrderID)
		if m.MaintPlanID > 0 {
			planIDs = append(planIDs, m.MaintPlanID)
		}
	}
	var wos []model.WorkOrder
	h.DB.Where("id IN ?", woIDs).Find(&wos)
	woMap := map[uint]model.WorkOrder{}
	for _, w := range wos {
		woMap[w.ID] = w
	}
	planMap := map[uint]T29b4MaintPlan{}
	if len(planIDs) > 0 {
		var ps []T29b4MaintPlan
		h.DB.Where("id IN ?", planIDs).Find(&ps)
		for _, p := range ps {
			planMap[p.ID] = p
		}
	}
	for _, m := range maps {
		w, ok := woMap[m.WorkOrderID]
		if !ok || w.Status != "done" {
			continue
		}
		doneAt := w.UpdatedAt
		if doneAt.IsZero() {
			doneAt = time.Now()
		}
		kind := "维修"
		content := fmt.Sprintf("故障报修工单 %s 完工：%s", w.Code, m.FaultSymptom)
		var plan T29b4MaintPlan
		if m.MaintPlanID > 0 {
			plan = planMap[m.MaintPlanID]
			if plan.Kind != "" {
				kind = plan.Kind
			} else {
				kind = "保养"
			}
			content = fmt.Sprintf("定期维保工单 %s 完工：%s", w.Code, plan.Content)
		}
		op := w.Assignee
		if op == "" {
			op = w.Creator
		}
		if op == "" {
			op = "系统自动回写"
		}
		_ = h.DB.Transaction(func(tx *gorm.DB) error {
			var cur T29b4OrderDeviceMap
			if tx.Where("id = ? AND maint_synced = ?", m.ID, false).Limit(1).Find(&cur); cur.ID == 0 {
				return nil
			}
			rec := model.MaintRecord{
				DeviceID: m.DeviceID, PlantID: m.PlantID,
				Kind: kind, Content: content, Operator: op, Cost: 0, DoneAt: doneAt,
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
			if err := tx.Model(&T29b4OrderDeviceMap{}).Where("id = ?", m.ID).Updates(map[string]any{
				"maint_synced": true, "resolved_at": &doneAt, "maint_record_id": rec.ID,
			}).Error; err != nil {
				return err
			}
			if m.MaintPlanID > 0 && plan.ID > 0 {
				cyc := plan.CycleDays
				if cyc <= 0 {
					cyc = 30
				}
				nextDue := doneAt.AddDate(0, 0, cyc)
				tx.Model(&T29b4MaintPlan{}).Where("id = ?", plan.ID).Updates(map[string]any{
					"last_done_at": &doneAt, "next_due_at": nextDue, "active_order_id": 0,
				})
			}
			tx.Model(&model.Device{}).Where("id = ? AND status IN ?", m.DeviceID, []string{"fault", "maintain"}).Update("status", "running")
			return nil
		})
	}
}

func (h *H) t29b4MaintPlanList(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	q := h.DB.Model(&T29b4MaintPlan{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if st := c.Query("status"); st != "" {
		q = q.Where("status = ?", st)
	}
	if did := c.Query("deviceId"); did != "" {
		q = q.Where("device_id = ?", did)
	}
	if c.Query("due") == "1" {
		q = q.Where("status = ? AND next_due_at <= ?", "enabled", time.Now().AddDate(0, 0, 7))
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T29b4MaintPlan
	q.Order("next_due_at asc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	woIDs := []uint{}
	for _, x := range list {
		if x.ActiveOrderID > 0 {
			woIDs = append(woIDs, x.ActiveOrderID)
		}
	}
	woMap := map[uint]model.WorkOrder{}
	if len(woIDs) > 0 {
		var wos []model.WorkOrder
		h.DB.Where("id IN ?", woIDs).Find(&wos)
		for _, w := range wos {
			woMap[w.ID] = w
		}
	}
	now := time.Now()
	soon := now.AddDate(0, 0, 7)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		if list[i].Status == "enabled" {
			list[i].Overdue = list[i].NextDueAt.Before(now)
			list[i].DueSoon = !list[i].Overdue && list[i].NextDueAt.Before(soon)
		}
		if w, ok := woMap[list[i].ActiveOrderID]; ok {
			list[i].WoCode = w.Code
			list[i].WoStatus = w.Status
			list[i].WoStatusName = bizWoStatusName[w.Status]
		}
	}
	var overdueN, dueSoonN, activeWoN int64
	h.DB.Model(&T29b4MaintPlan{}).Where("plant_id IN ? AND status = ? AND next_due_at < ?", b.sc.PlantIDs, "enabled", now).Count(&overdueN)
	h.DB.Model(&T29b4MaintPlan{}).Where("plant_id IN ? AND status = ? AND next_due_at >= ? AND next_due_at < ?", b.sc.PlantIDs, "enabled", now, soon).Count(&dueSoonN)
	h.DB.Model(&T29b4MaintPlan{}).Where("plant_id IN ? AND active_order_id > 0", b.sc.PlantIDs).Count(&activeWoN)
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"stats": gin.H{"overdue": overdueN, "dueSoon": dueSoonN, "activeOrder": activeWoN},
	})
}

func (h *H) t29b4MaintPlanCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID   uint   `json:"plantId"`
		DeviceID  uint   `json:"deviceId"`
		Kind      string `json:"kind"`
		Title     string `json:"title"`
		CycleDays int    `json:"cycleDays"`
		Content   string `json:"content"`
		Owner     string `json:"owner"`
		NextDueAt string `json:"nextDueAt"`
	}
	if c.ShouldBindJSON(&in) != nil || in.DeviceID == 0 || in.CycleDays <= 0 || strings.TrimSpace(in.Title) == "" {
		resp.Fail(c, 400, "设备、维保标题与周期天数必填且周期须大于 0")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站新增维保计划")
		return
	}
	var dev model.Device
	h.DB.Where("id = ? AND plant_id = ?", in.DeviceID, in.PlantID).Limit(1).Find(&dev)
	if dev.ID == 0 {
		resp.Fail(c, 404, "设备不存在或不属于该厂站")
		return
	}
	if strings.TrimSpace(in.Kind) == "" {
		in.Kind = "保养"
	}
	if strings.TrimSpace(in.Owner) == "" {
		in.Owner = b.User.Name
	}
	next := time.Now().AddDate(0, 0, in.CycleDays)
	if strings.TrimSpace(in.NextDueAt) != "" {
		if t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(in.NextDueAt), bizLoc); err == nil {
			next = t
		}
	}
	plan := T29b4MaintPlan{
		Code: t29b4Code("MP"), PlantID: in.PlantID,
		DeviceID: dev.ID, DeviceCode: dev.Code, DeviceName: dev.Name,
		Kind: strings.TrimSpace(in.Kind), Title: strings.TrimSpace(in.Title),
		CycleDays: in.CycleDays, Content: strings.TrimSpace(in.Content),
		Owner: strings.TrimSpace(in.Owner), Status: "enabled", NextDueAt: next,
		Source: "measured", IsDemo: false,
	}
	if err := h.DB.Create(&plan).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, plan)
}

func (h *H) t29b4MaintPlanToggle(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Status string `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Status != "enabled" && in.Status != "paused") {
		resp.Fail(c, 400, "状态仅支持 enabled 或 paused")
		return
	}
	res := h.DB.Model(&T29b4MaintPlan{}).Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Update("status", in.Status)
	if res.Error != nil {
		resp.Fail(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, 404, "维保计划不存在")
		return
	}
	resp.OK(c, gin.H{"status": in.Status})
}

func (h *H) t29b4MaintPlanTrigger(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	var plan T29b4MaintPlan
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan)
	if plan.ID == 0 {
		resp.Fail(c, 404, "维保计划不存在或无权操作")
		return
	}
	if plan.Status != "enabled" {
		resp.Fail(c, 400, "计划已暂停，请先启用后再触发工单")
		return
	}
	if plan.ActiveOrderID > 0 {
		var w model.WorkOrder
		if h.DB.Limit(1).Find(&w, plan.ActiveOrderID); w.ID > 0 && w.Status != "done" {
			resp.Fail(c, 400, "已有进行中的维保工单 "+w.Code)
			return
		}
	}
	var in struct {
		Assignee string `json:"assignee"`
		Priority int    `json:"priority"`
	}
	c.ShouldBindJSON(&in)
	assignee := strings.TrimSpace(in.Assignee)
	if assignee == "" {
		assignee = plan.Owner
	}
	prio := in.Priority
	if prio < 1 || prio > 3 {
		prio = 2
	}
	content := fmt.Sprintf("维保计划：%s（%s）\n设备：%s %s\n周期：每 %d 天\n内容：%s", plan.Title, plan.Code, plan.DeviceCode, plan.DeviceName, plan.CycleDays, plan.Content)
	w, err := h.bizCreateWO(b, plan.PlantID, "保养", "定期维保："+plan.Title, content, prio, assignee, 0, 0, "create", "定期维保计划到期触发")
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	now := time.Now()
	_ = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&T29b4MaintPlan{}).Where("id = ?", plan.ID).Update("active_order_id", w.ID).Error; err != nil {
			return err
		}
		return tx.Create(&T29b4OrderDeviceMap{
			WorkOrderID: w.ID, PlantID: plan.PlantID, DeviceID: plan.DeviceID,
			DeviceCode: plan.DeviceCode, DeviceName: plan.DeviceName, StationType: "plant",
			MaintPlanID: plan.ID, FaultSymptom: plan.Content, ReportedBy: b.User.Name, ReportedAt: now,
		}).Error
	})
	resp.OK(c, w)
}

func (h *H) t29b4MaintPlanComplete(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	var plan T29b4MaintPlan
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan)
	if plan.ID == 0 {
		resp.Fail(c, 404, "维保计划不存在或无权操作")
		return
	}
	if plan.ActiveOrderID > 0 {
		var w model.WorkOrder
		if h.DB.Limit(1).Find(&w, plan.ActiveOrderID); w.ID > 0 && w.Status != "done" {
			resp.Fail(c, 400, "关联工单 "+w.Code+" 尚未结案，请先在工单中心结案后自动回写")
			return
		}
	}
	var in struct {
		Operator string  `json:"operator"`
		Cost     float64 `json:"cost"`
		Content  string  `json:"content"`
	}
	c.ShouldBindJSON(&in)
	if in.Cost < 0 || math.IsNaN(in.Cost) {
		resp.Fail(c, 400, "维保费用不能为负")
		return
	}
	op := strings.TrimSpace(in.Operator)
	if op == "" {
		op = b.User.Name
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		content = plan.Content
	}
	doneAt := time.Now()
	cyc := plan.CycleDays
	if cyc <= 0 {
		cyc = 30
	}
	nextDue := doneAt.AddDate(0, 0, cyc)
	var rec model.MaintRecord
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		rec = model.MaintRecord{
			DeviceID: plan.DeviceID, PlantID: plan.PlantID,
			Kind: plan.Kind, Content: content, Operator: op, Cost: in.Cost, DoneAt: doneAt,
		}
		if rec.Kind == "" {
			rec.Kind = "保养"
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		return tx.Model(&T29b4MaintPlan{}).Where("id = ?", plan.ID).Updates(map[string]any{
			"last_done_at": &doneAt, "next_due_at": nextDue, "active_order_id": 0, "last_cost": in.Cost,
		}).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"record": rec, "nextDueAt": nextDue})
}

func (h *H) t29b4MaintRecordList(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	q := h.DB.Model(&model.MaintRecord{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if did := c.Query("deviceId"); did != "" {
		q = q.Where("device_id = ?", did)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []model.MaintRecord
	q.Order("done_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	devIDs := make([]uint, 0, len(list))
	for _, x := range list {
		devIDs = append(devIDs, x.DeviceID)
	}
	devMap := map[uint]model.Device{}
	if len(devIDs) > 0 {
		var ds []model.Device
		h.DB.Where("id IN ?", devIDs).Find(&ds)
		for _, d := range ds {
			devMap[d.ID] = d
		}
	}
	names := h.plantNames(b.sc.PlantIDs)
	out := make([]gin.H, 0, len(list))
	for _, x := range list {
		d := devMap[x.DeviceID]
		out = append(out, gin.H{
			"id": x.ID, "deviceId": x.DeviceID, "deviceCode": d.Code, "deviceName": d.Name,
			"plantId": x.PlantID, "plantName": names[x.PlantID],
			"kind": x.Kind, "content": x.Content, "operator": x.Operator,
			"cost": x.Cost, "doneAt": x.DoneAt,
		})
	}
	resp.OK(c, gin.H{"list": out, "total": total})
}

func (h *H) t29b4DeviceList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&model.Device{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if st := c.Query("stationType"); st != "" {
		q = q.Where("station_type = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("name LIKE ? OR code LIKE ? OR category LIKE ?", lk, lk, lk)
	}
	var devs []model.Device
	q.Order("plant_id, critical desc, id").Limit(300).Find(&devs)
	names := h.plantNames(b.sc.PlantIDs)
	out := make([]gin.H, 0, len(devs))
	for _, d := range devs {
		out = append(out, gin.H{
			"id": d.ID, "plantId": d.PlantID, "plantName": names[d.PlantID],
			"code": d.Code, "name": d.Name, "stationType": d.StationType,
			"category": d.Category, "status": d.Status, "health": d.Health, "critical": d.Critical,
		})
	}
	resp.OK(c, out)
}

func (h *H) t29b4DeviceAvailability(c *gin.Context) {
	b := bizGet(c)
	ids := b.sc.PlantIDs
	if pidStr := c.Query("plantId"); pidStr != "" {
		pid, ok := bizPlantIDArg(c, pidStr)
		if !ok {
			resp.Fail(c, 403, "无权查看该厂站")
			return
		}
		ids = []uint{pid}
	}
	h.t29b4ReconcileOrders(ids)
	type kv struct {
		Status string
		N      int64
	}
	var stRows []kv
	h.DB.Model(&model.Device{}).Select("status, count(*) n").Where("plant_id IN ?", ids).Group("status").Scan(&stRows)
	byStatus := map[string]int64{}
	var total int64
	for _, r := range stRows {
		byStatus[r.Status] = r.N
		total += r.N
	}
	faultN := byStatus["fault"]
	maintainN := byStatus["maintain"]
	runningN := byStatus["running"]
	stoppedN := byStatus["stopped"]

	var availPct *float64
	availSource := "missing"
	if total > 0 {
		intact := total - faultN
		availPct = t29b4FloatPtr(t29b4Round(float64(intact)/float64(total)*100, 1))
		availSource = "measured"
	}

	var runSum struct {
		Sum float64
	}
	h.DB.Model(&model.Device{}).Select("COALESCE(sum(run_hours), 0) as sum").Where("plant_id IN ?", ids).Scan(&runSum)
	var repairCount int64
	h.DB.Model(&model.MaintRecord{}).Where("plant_id IN ? AND kind IN ?", ids, []string{"维修", "大修"}).Count(&repairCount)
	var mtbfHours *float64
	mtbfSource := "missing"
	if repairCount > 0 && runSum.Sum > 0 {
		mtbfHours = t29b4FloatPtr(t29b4Round(runSum.Sum/float64(repairCount), 1))
		mtbfSource = "measured"
	}

	var resolved []T29b4OrderDeviceMap
	h.DB.Where("plant_id IN ? AND maint_plan_id = 0 AND resolved_at IS NOT NULL", ids).Find(&resolved)
	var mttrSum float64
	var mttrCnt int
	for _, m := range resolved {
		if m.ResolvedAt != nil && m.ResolvedAt.After(m.ReportedAt) {
			mttrSum += m.ResolvedAt.Sub(m.ReportedAt).Hours()
			mttrCnt++
		}
	}
	var mttrHours *float64
	mttrSource := "missing"
	if mttrCnt > 0 {
		mttrHours = t29b4FloatPtr(t29b4Round(mttrSum/float64(mttrCnt), 2))
		mttrSource = "measured"
	}

	var openFaultOrders int64
	h.DB.Model(&T29b4OrderDeviceMap{}).Where("plant_id IN ? AND maint_plan_id = 0 AND maint_synced = ?", ids, false).Count(&openFaultOrders)
	now := time.Now()
	resp.OK(c, gin.H{
		"total": total, "running": runningN, "stopped": stoppedN, "maintain": maintainN, "fault": faultN,
		"availabilityPct": availPct, "availabilitySource": availSource,
		"mtbfHours": mtbfHours, "mtbfSource": mtbfSource, "repairCount": repairCount,
		"mttrHours": mttrHours, "mttrSource": mttrSource, "resolvedFaultCount": mttrCnt,
		"openFaultOrders": openFaultOrders,
		"source":          availSource, "isDemo": false, "asOf": now,
	})
}

func (h *H) t29b4DeviceFaultList(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	q := h.DB.Model(&T29b4OrderDeviceMap{}).Where("plant_id IN ? AND maint_plan_id = 0", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if did := c.Query("deviceId"); did != "" {
		q = q.Where("device_id = ?", did)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T29b4OrderDeviceMap
	q.Order("reported_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	woIDs := make([]uint, 0, len(list))
	for _, x := range list {
		woIDs = append(woIDs, x.WorkOrderID)
	}
	woMap := map[uint]model.WorkOrder{}
	if len(woIDs) > 0 {
		var wos []model.WorkOrder
		h.DB.Where("id IN ?", woIDs).Find(&wos)
		for _, w := range wos {
			woMap[w.ID] = w
		}
	}
	names := h.plantNames(b.sc.PlantIDs)
	out := make([]gin.H, 0, len(list))
	for _, x := range list {
		w := woMap[x.WorkOrderID]
		out = append(out, gin.H{
			"id": x.ID, "workOrderId": x.WorkOrderID, "woCode": w.Code, "woStatus": w.Status, "woStatusName": bizWoStatusName[w.Status],
			"assignee": w.Assignee, "plantId": x.PlantID, "plantName": names[x.PlantID],
			"deviceId": x.DeviceID, "deviceCode": x.DeviceCode, "deviceName": x.DeviceName, "stationType": x.StationType,
			"faultSeverity": x.FaultSeverity, "faultSymptom": x.FaultSymptom,
			"reportedBy": x.ReportedBy, "reportedAt": x.ReportedAt, "resolvedAt": x.ResolvedAt,
			"maintSynced": x.MaintSynced, "maintRecordId": x.MaintRecordID,
		})
	}
	resp.OK(c, gin.H{"list": out, "total": total})
}

func (h *H) t29b4DeviceFaultCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID  uint   `json:"plantId"`
		DeviceID uint   `json:"deviceId"`
		Severity string `json:"severity"` // 紧急|重要|一般
		Symptom  string `json:"symptom"`
		Assignee string `json:"assignee"`
		SetFault bool   `json:"setFault"`
	}
	if c.ShouldBindJSON(&in) != nil || in.DeviceID == 0 || strings.TrimSpace(in.Symptom) == "" {
		resp.Fail(c, 400, "请选择设备并填写故障现象")
		return
	}
	var dev model.Device
	h.DB.Where("id = ? AND plant_id IN ?", in.DeviceID, b.sc.PlantIDs).Limit(1).Find(&dev)
	if dev.ID == 0 {
		resp.Fail(c, 404, "设备不存在或无权报修")
		return
	}
	if in.PlantID != 0 && in.PlantID != dev.PlantID {
		resp.Fail(c, 400, "设备与所选厂站不匹配")
		return
	}
	prio := 2
	sev := strings.TrimSpace(in.Severity)
	switch sev {
	case "紧急":
		prio = 1
	case "一般":
		prio = 3
	default:
		sev = "重要"
	}
	symptom := strings.TrimSpace(in.Symptom)
	title := fmt.Sprintf("设备故障报修：%s（%s）", dev.Name, dev.Code)
	content := fmt.Sprintf("设备编号：%s\n设备名称：%s（%s / %s）\n严重程度：%s\n故障现象：%s",
		dev.Code, dev.Name, dev.StationType, dev.Category, sev, symptom)
	w, err := h.bizCreateWO(b, dev.PlantID, "维修", title, content, prio, strings.TrimSpace(in.Assignee), 0, 0, "create", "主厂/泵站设备故障报修")
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	now := time.Now()
	m := T29b4OrderDeviceMap{
		WorkOrderID: w.ID, PlantID: dev.PlantID, DeviceID: dev.ID, DeviceCode: dev.Code, DeviceName: dev.Name,
		StationType: dev.StationType, MaintPlanID: 0, FaultSeverity: sev, FaultSymptom: symptom,
		ReportedBy: b.User.Name, ReportedAt: now,
	}
	if err := h.DB.Create(&m).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if in.SetFault {
		h.DB.Model(&model.Device{}).Where("id = ?", dev.ID).Update("status", "fault")
	}
	resp.OK(c, gin.H{"workOrder": w, "mapping": m})
}

func (h *H) t29b4DeviceFaultSync(c *gin.Context) {
	b := bizGet(c)
	h.t29b4ReconcileOrders(b.sc.PlantIDs)
	var m T29b4OrderDeviceMap
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&m)
	if m.ID == 0 {
		resp.Fail(c, 404, "报修记录不存在或无权操作")
		return
	}
	var w model.WorkOrder
	h.DB.Limit(1).Find(&w, m.WorkOrderID)
	if w.Status != "done" {
		resp.Fail(c, 400, "关联维修工单尚未结案，无法同步维保记录")
		return
	}
	resp.OK(c, m)
}
