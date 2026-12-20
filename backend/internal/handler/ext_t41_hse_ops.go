package handler

// T41-03 八大高危作业票硬门禁与生产电子交接班。
// 气体合格、签发、复工、关票均在服务端判定，不接受客户端传入的 passed。
// 路由只使用 GET / POST / PUT，供前端 kit.jsx 的 biz.get / biz.post / biz.put 调用。

import (
	"encoding/json"
	"fmt"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41HseOps(a) })
}

func (h *H) registerT41HseOps(a *gin.RouterGroup) {
	_ = h.DB.AutoMigrate(&T41HsePermit{}, &T41HseGasLog{}, &T41HseWorkerCert{}, &T41OpsHandover{}, &T41OpsProcessAdjust{}, &T41OpsEnvReport{})

	g := a.Group("/biz/t41-hse", h.bizAudit(), h.bizLoad(), bizMenuGuard("safety"))
	needApprove := bizNeedAny("safety.permit.approve", "safety.hazard.accept")
	needWrite := bizNeedAny("safety.hazard.handle", "safety.hazard.accept", "report.daily.edit")
	bizR(g, "GET", "/summary", "八大作业票门禁摘要", h.t41PermitSummary)
	bizR(g, "GET", "/permits", "八大作业票列表", h.t41HsePermitList)
	bizR(g, "POST", "/permits", "新建八大作业票", needWrite, h.t41HsePermitCreate)
	bizR(g, "GET", "/permits/:id", "八大作业票详情", h.t41PermitGet)
	bizR(g, "PUT", "/permits/:id", "修改八大作业票", needWrite, h.t41HsePermitUpdate)
	bizR(g, "POST", "/permits/:id/gas", "录入气体检测", needWrite, h.t41PermitGas)
	bizR(g, "POST", "/permits/:id/approve", "签发作业票", needApprove, h.t41PermitApprove)
	bizR(g, "POST", "/permits/:id/start", "作业票开工", needWrite, h.t41PermitStart)
	bizR(g, "POST", "/permits/:id/suspend", "作业票暂停", needWrite, h.t41PermitSuspend)
	bizR(g, "POST", "/permits/:id/resume", "作业票复工", needWrite, h.t41PermitResume)
	bizR(g, "POST", "/permits/:id/close", "作业票关票", needApprove, h.t41PermitClose)
	bizR(g, "POST", "/permits/:id/reject", "作业票驳回", needApprove, h.t41PermitReject)
	bizR(g, "GET", "/gas-logs", "气体检测历史", h.t41GasList)
	bizR(g, "GET", "/certs", "特种作业持证台账", h.t41CertList)
	bizR(g, "POST", "/certs", "登记特种作业证", needWrite, h.t41CertCreate)
	bizR(g, "PUT", "/certs/:id", "更新特种作业证", needWrite, h.t41CertUpdate)

	o := a.Group("/biz/t41-ops", h.bizAudit(), h.bizLoad(), bizMenuGuard("safety"))
	bizR(o, "GET", "/snapshot", "厂站工况快照", h.t41SnapshotPreview)
	bizR(o, "GET", "/handovers", "电子交接班列表", h.t41HandoverList)
	bizR(o, "POST", "/handovers", "新建电子交接班", needWrite, h.t41HandoverCreate)
	bizR(o, "GET", "/handovers/:id", "电子交接班详情", h.t41HandoverGet)
	bizR(o, "PUT", "/handovers/:id", "修改待确认交接班", needWrite, h.t41HandoverUpdate)
	bizR(o, "POST", "/handovers/:id/confirm", "接班确认", needWrite, h.t41HandoverConfirm)
	bizR(o, "GET", "/adjusts", "工艺调整列表", h.t41AdjustList)
	bizR(o, "POST", "/adjusts", "下达工艺调整", needWrite, h.t41AdjustCreate)
	bizR(o, "PUT", "/adjusts/:id", "修改工艺调整", needWrite, h.t41AdjustUpdate)
	bizR(o, "POST", "/adjusts/:id/track", "登记工艺调整追踪", needWrite, h.t41AdjustTrack)
	bizR(o, "POST", "/adjusts/:id/verify", "核验工艺调整效果", needApprove, h.t41AdjustVerify)
	bizR(o, "GET", "/env-reports", "环保异常专报列表", h.t41EnvList)
	bizR(o, "POST", "/env-reports", "登记环保异常专报", needWrite, h.t41EnvCreate)
	bizR(o, "PUT", "/env-reports/:id", "修改环保异常专报", needWrite, h.t41EnvUpdate)
	bizR(o, "POST", "/env-reports/:id/report", "上报环保异常专报", needWrite, h.t41EnvReport)
	bizR(o, "POST", "/env-reports/:id/close", "闭环环保异常专报", needApprove, h.t41EnvClose)
}

// ---------------------------------------------------------------- 模型

// T41HsePermit 八大高危作业票。
type T41HsePermit struct {
	model.Base
	Code          string     `gorm:"size:64;uniqueIndex" json:"code"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	PermitType    string     `gorm:"size:32;index" json:"permitType"`
	Title         string     `gorm:"size:255" json:"title"`
	WorkArea      string     `gorm:"size:255" json:"workArea"`
	Applicant     string     `gorm:"size:64" json:"applicant"`
	Guardian      string     `gorm:"size:64" json:"guardian"`
	WorkerCertIDs string     `gorm:"size:1000" json:"workerCertIds"`
	Status        string     `gorm:"size:32;index" json:"status"`
	LastGasAt     *time.Time `json:"lastGasAt"`
	LastGasPass   bool       `json:"lastGasPass"`
	SuspendedAt   *time.Time `json:"suspendedAt"`
	ResumedAt     *time.Time `json:"resumedAt"`
	ApprovedBy    string     `gorm:"size:64" json:"approvedBy"`
	ApprovedAt    *time.Time `json:"approvedAt"`
	ClosedAt      *time.Time `json:"closedAt"`
	CloseSummary  string     `gorm:"size:1000" json:"closeSummary"`
}

func (T41HsePermit) TableName() string { return "t41_hse_permits" }

// T41HseGasLog 作业票气体检测记录。
type T41HseGasLog struct {
	model.Base
	PermitID   uint      `gorm:"index" json:"permitId"`
	Phase      string    `gorm:"size:32;index" json:"phase"`
	O2Pct      float64   `json:"o2Pct"`
	LelPct     float64   `json:"lelPct"`
	H2sPpm     float64   `json:"h2sPpm"`
	CoPpm      float64   `json:"coPpm"`
	Passed     bool      `json:"passed"`
	Tester     string    `gorm:"size:64" json:"tester"`
	MeasuredAt time.Time `gorm:"index" json:"measuredAt"`
	Remark     string    `gorm:"size:500" json:"remark"`
}

func (T41HseGasLog) TableName() string { return "t41_hse_gas_logs" }

// T41HseWorkerCert 特种作业人员与监护人持证台账。
type T41HseWorkerCert struct {
	model.Base
	PlantID    uint      `gorm:"index" json:"plantId"`
	PersonName string    `gorm:"size:64" json:"personName"`
	CertType   string    `gorm:"size:64" json:"certType"`
	CertNo     string    `gorm:"size:64;uniqueIndex" json:"certNo"`
	ExpireAt   time.Time `json:"expireAt"`
	Status     string    `gorm:"size:16;index" json:"status"`
}

func (T41HseWorkerCert) TableName() string { return "t41_hse_worker_certs" }

// T41OpsHandover 生产电子交接班。
type T41OpsHandover struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ShiftDate      string     `gorm:"size:16;index" json:"shiftDate"`
	ShiftName      string     `gorm:"size:16;index" json:"shiftName"`
	HandoverFrom   string     `gorm:"size:64" json:"handoverFrom"`
	HandoverTo     string     `gorm:"size:64" json:"handoverTo"`
	PlantSnapshot  string     `gorm:"size:4000" json:"plantSnapshot"`
	CarryoverItems string     `gorm:"size:4000" json:"carryoverItems"`
	KeyEvents      string     `gorm:"size:2000" json:"keyEvents"`
	Status         string     `gorm:"size:16;index" json:"status"`
	ConfirmedAt    *time.Time `json:"confirmedAt"`
}

func (T41OpsHandover) TableName() string { return "t41_ops_handovers" }

// T41OpsProcessAdjust 工艺调整指令与 24 小时效果追踪。
type T41OpsProcessAdjust struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	UnitName       string     `gorm:"size:64" json:"unitName"`
	ParamName      string     `gorm:"size:64" json:"paramName"`
	BeforeVal      float64    `json:"beforeVal"`
	TargetVal      float64    `json:"targetVal"`
	Reason         string     `gorm:"size:500" json:"reason"`
	Track24hResult string     `gorm:"size:1000;column:track_24h_result" json:"track24hResult"`
	EffectVerdict  string     `gorm:"size:32" json:"effectVerdict"`
	Status         string     `gorm:"size:16;index" json:"status"`
	Operator       string     `gorm:"size:64" json:"operator"`
	IssuedAt       *time.Time `json:"issuedAt"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (T41OpsProcessAdjust) TableName() string { return "t41_ops_process_adjusts" }

// T41OpsEnvReport 环保异常专报与上级报备台账。
type T41OpsEnvReport struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	ReportCode    string     `gorm:"size:64;uniqueIndex" json:"reportCode"`
	EventType     string     `gorm:"size:64" json:"eventType"`
	MetricName    string     `gorm:"size:64" json:"metricName"`
	MeasuredVal   float64    `json:"measuredVal"`
	StandardLimit float64    `json:"standardLimit"`
	ReportTarget  string     `gorm:"size:128" json:"reportTarget"`
	MeasureTaken  string     `gorm:"size:1000" json:"measureTaken"`
	Status        string     `gorm:"size:16;index" json:"status"`
	Reporter      string     `gorm:"size:64" json:"reporter"`
	OccurredAt    *time.Time `json:"occurredAt"`
}

func (T41OpsEnvReport) TableName() string { return "t41_ops_env_reports" }

// ---------------------------------------------------------------- 常量与纯判定

const (
	t41GasIssueWindow  = 30 * time.Minute
	t41GasRetestWindow = 120 * time.Minute
	t41ResumeGap       = 60 * time.Minute
	t41CertWarnWindow  = 30 * 24 * time.Hour
)

var t41PermitTypeName = map[string]string{
	"confined_space": "受限空间",
	"hot_work":       "动火作业",
	"height":         "高处作业",
	"hoist":          "吊装作业",
	"temp_elec":      "临时用电",
	"blind_plate":    "盲板抽堵",
	"excavation":     "动土作业",
	"road_break":     "断路作业",
}

var t41StatusName = map[string]string{
	"draft":       "草稿",
	"gas_checked": "已测气",
	"approved":    "已签发",
	"working":     "作业中",
	"suspended":   "已暂停",
	"closed":      "已关闭",
	"rejected":    "已驳回",
}

var t41GasPhaseName = map[string]string{
	"pre_approve": "签发前检测",
	"periodic":    "作业中复测",
	"resume":      "复工重测",
	"close":       "关票检测",
}

var t41ShiftNames = map[string]bool{"早班": true, "中班": true, "晚班": true}

var t41CoreMetrics = []struct{ code, name, unit string }{
	{"inflow", "进水流量", "m³/h"},
	{"cod_out", "出水COD", "mg/L"},
	{"nh3_out", "出水氨氮", "mg/L"},
	{"tn_out", "出水总氮", "mg/L"},
	{"tp_out", "出水总磷", "mg/L"},
	{"do_avg", "好氧池溶解氧", "mg/L"},
	{"mlss", "生化池污泥浓度", "mg/L"},
}

// t41GasQualified 按 GB 30871 判定四合一气体是否合格。边界：氧含端点，其余三项为严格小于。
func t41GasQualified(o2, lel, h2s, co float64) bool {
	return o2 >= 19.5 && o2 <= 23.5 && lel < 10.0 && h2s < 10.0 && co < 24.0
}

// t41NeedsContinuousGas 受限空间与动火作业需要签发前测气和作业中连续复测。
func t41NeedsContinuousGas(permitType string) bool {
	return permitType == "confined_space" || permitType == "hot_work"
}

func t41CertStatus(expireAt, now time.Time) string {
	if expireAt.IsZero() || !expireAt.After(now) {
		return "expired"
	}
	if expireAt.Before(now.Add(t41CertWarnWindow)) {
		return "expiring"
	}
	return "valid"
}

func t41ParseCertIDs(raw string) []uint {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var ids []uint
		if json.Unmarshal([]byte(raw), &ids) == nil {
			return t41DedupUint(ids)
		}
	}
	var ids []uint
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.ParseUint(part, 10, 64)
		if err == nil && n > 0 {
			ids = append(ids, uint(n))
		}
	}
	return t41DedupUint(ids)
}

func t41CertIDsJSON(ids []uint) string {
	ids = t41DedupUint(ids)
	if len(ids) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func t41DedupUint(ids []uint) []uint {
	seen := map[uint]bool{}
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func t41ParseLooseTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"}
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, raw, time.Local)
		if err != nil {
			continue
		}
		if layout == "2006-01-02" {
			t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
		return t, true
	}
	return time.Time{}, false
}

func t41HseActorName(b *bizCtx) string {
	if b == nil {
		return ""
	}
	if name := strings.TrimSpace(b.User.Name); name != "" {
		return name
	}
	return strings.TrimSpace(b.User.Username)
}

func t41PermitActions(status string) []string {
	switch status {
	case "draft", "gas_checked":
		return []string{"edit", "gas", "approve", "reject"}
	case "approved":
		return []string{"gas", "start"}
	case "working":
		return []string{"gas", "suspend", "close"}
	case "suspended":
		return []string{"gas", "resume", "close"}
	default:
		return []string{}
	}
}

// ---------------------------------------------------------------- 视图

type t41PermitView struct {
	T41HsePermit
	PlantName       string   `json:"plantName"`
	PermitTypeName  string   `json:"permitTypeName"`
	StatusName      string   `json:"statusName"`
	NeedsGas        bool     `json:"needsGas"`
	Actions         []string `json:"actions"`
	IssueRemainSec  *int64   `json:"issueRemainSec"`
	RetestRemainSec *int64   `json:"retestRemainSec"`
	IssueLevel      string   `json:"issueLevel"`
	RetestLevel     string   `json:"retestLevel"`
}

func t41FillPermitView(p T41HsePermit, names map[uint]string, now time.Time) t41PermitView {
	view := t41PermitView{
		T41HsePermit:   p,
		PlantName:      names[p.PlantID],
		PermitTypeName: t41PermitTypeName[p.PermitType],
		StatusName:     t41StatusName[p.Status],
		NeedsGas:       t41NeedsContinuousGas(p.PermitType),
		Actions:        t41PermitActions(p.Status),
		IssueLevel:     "none",
		RetestLevel:    "none",
	}
	if view.PermitTypeName == "" {
		view.PermitTypeName = p.PermitType
	}
	if view.StatusName == "" {
		view.StatusName = p.Status
	}
	if p.LastGasAt == nil {
		if view.NeedsGas {
			view.IssueLevel = "bad"
			view.RetestLevel = "bad"
		}
		return view
	}
	issue := int64(t41GasIssueWindow.Seconds() - now.Sub(*p.LastGasAt).Seconds())
	retest := int64(t41GasRetestWindow.Seconds() - now.Sub(*p.LastGasAt).Seconds())
	view.IssueRemainSec = &issue
	view.RetestRemainSec = &retest
	view.IssueLevel = t41WindowLevel(p.LastGasPass, issue, 10*60)
	view.RetestLevel = t41WindowLevel(p.LastGasPass, retest, 30*60)
	return view
}

func t41WindowLevel(passed bool, remainSec, warnSec int64) string {
	if !passed {
		return "bad"
	}
	if remainSec <= 0 {
		return "bad"
	}
	if remainSec <= warnSec {
		return "warn"
	}
	return "ok"
}

type t41SnapMetric struct {
	Code  string    `json:"code"`
	Name  string    `json:"name"`
	Unit  string    `json:"unit"`
	Value float64   `json:"value"`
	At    time.Time `json:"at"`
}

type t41Snapshot struct {
	AlarmOpen     *int64          `json:"alarmOpen"`
	WorkOrderOpen *int64          `json:"workOrderOpen"`
	DeviceOnline  *int64          `json:"deviceOnline"`
	DeviceTotal   *int64          `json:"deviceTotal"`
	Metrics       []t41SnapMetric `json:"metrics"`
	TakenAt       time.Time       `json:"takenAt"`
}

type t41CarryItem struct {
	Kind   string `json:"kind"`
	RefID  uint   `json:"refId"`
	Title  string `json:"title"`
	Closed bool   `json:"closed"`
}

type t41HandoverView struct {
	T41OpsHandover
	PlantName string         `json:"plantName"`
	Snapshot  t41Snapshot    `json:"snapshot"`
	Carryover []t41CarryItem `json:"carryover"`
}

func t41FillHandover(row T41OpsHandover, names map[uint]string) t41HandoverView {
	return t41HandoverView{
		T41OpsHandover: row,
		PlantName:      names[row.PlantID],
		Snapshot:       t41DecodeSnapshot(row.PlantSnapshot),
		Carryover:      t41DecodeCarryover(row.CarryoverItems),
	}
}

func t41DecodeSnapshot(raw string) t41Snapshot {
	var snap t41Snapshot
	if strings.TrimSpace(raw) == "" {
		snap.Metrics = []t41SnapMetric{}
		return snap
	}
	if json.Unmarshal([]byte(raw), &snap) != nil {
		snap.Metrics = []t41SnapMetric{}
	}
	if snap.Metrics == nil {
		snap.Metrics = []t41SnapMetric{}
	}
	return snap
}

func t41DecodeCarryover(raw string) []t41CarryItem {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []t41CarryItem{}
	}
	var items []t41CarryItem
	if json.Unmarshal([]byte(raw), &items) != nil || items == nil {
		return []t41CarryItem{}
	}
	return items
}

func t41Encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// ---------------------------------------------------------------- 工况快照与遗留滚存

func t41CountPtr(db *gorm.DB, sample any, build func(*gorm.DB) *gorm.DB) *int64 {
	if db == nil || !db.Migrator().HasTable(sample) {
		return nil
	}
	var n int64
	if err := build(db.Model(sample)).Count(&n).Error; err != nil {
		return nil
	}
	return &n
}

func (h *H) t41BuildSnapshot(pid uint) t41Snapshot {
	now := time.Now()
	snap := t41Snapshot{TakenAt: now, Metrics: []t41SnapMetric{}}
	snap.AlarmOpen = t41CountPtr(h.DB, &model.Alarm{}, func(q *gorm.DB) *gorm.DB {
		return q.Where("plant_id = ? AND status IN ?", pid, []string{"open", "ack"})
	})
	snap.WorkOrderOpen = t41CountPtr(h.DB, &model.WorkOrder{}, func(q *gorm.DB) *gorm.DB {
		return q.Where("plant_id = ? AND status IN ?", pid, []string{"pending", "processing", "review"})
	})
	snap.DeviceOnline = t41CountPtr(h.DB, &model.Device{}, func(q *gorm.DB) *gorm.DB {
		return q.Where("plant_id = ? AND status = ?", pid, "running")
	})
	snap.DeviceTotal = t41CountPtr(h.DB, &model.Device{}, func(q *gorm.DB) *gorm.DB {
		return q.Where("plant_id = ?", pid)
	})
	if h.DB.Migrator().HasTable(&model.MetricPoint{}) {
		for _, spec := range t41CoreMetrics {
			var pt model.MetricPoint
			err := h.DB.Where("plant_id = ? AND code = ?", pid, spec.code).Order("ts desc").Limit(1).Find(&pt).Error
			if err != nil || pt.ID == 0 {
				continue
			}
			snap.Metrics = append(snap.Metrics, t41SnapMetric{Code: spec.code, Name: spec.name, Unit: spec.unit, Value: pt.Value, At: pt.TS})
		}
	}
	return snap
}

func (h *H) t41BuildCarryover(pid uint) []t41CarryItem {
	items := make([]t41CarryItem, 0)
	seen := map[string]bool{}
	add := func(it t41CarryItem) {
		title := strings.TrimSpace(it.Title)
		if title == "" || it.Closed {
			return
		}
		it.Title = title
		key := it.Kind + "|" + strconv.FormatUint(uint64(it.RefID), 10) + "|" + title
		if seen[key] {
			return
		}
		seen[key] = true
		items = append(items, it)
	}
	var prev T41OpsHandover
	h.DB.Where("plant_id = ?", pid).Order("shift_date desc, id desc").Limit(1).Find(&prev)
	if prev.ID > 0 {
		for _, it := range t41DecodeCarryover(prev.CarryoverItems) {
			if !it.Closed {
				add(it)
			}
		}
	}
	if h.DB.Migrator().HasTable(&model.Alarm{}) {
		var alarms []model.Alarm
		h.DB.Where("plant_id = ? AND status IN ?", pid, []string{"open", "ack"}).Order("id desc").Limit(20).Find(&alarms)
		for _, al := range alarms {
			add(t41CarryItem{Kind: "alarm", RefID: al.ID, Title: al.Title})
		}
	}
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var orders []model.WorkOrder
		h.DB.Where("plant_id = ? AND status IN ?", pid, []string{"pending", "processing", "review"}).Order("id desc").Limit(20).Find(&orders)
		for _, wo := range orders {
			add(t41CarryItem{Kind: "workorder", RefID: wo.ID, Title: wo.Title})
		}
	}
	if len(items) > 40 {
		items = items[:40]
	}
	return items
}

func (h *H) t41PlantNames(ids []uint) map[uint]string {
	names := map[uint]string{}
	if len(ids) == 0 || h.DB == nil || !h.DB.Migrator().HasTable(&model.Plant{}) {
		return names
	}
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Find(&plants)
	for _, p := range plants {
		if p.ShortName != "" {
			names[p.ID] = p.ShortName
		} else {
			names[p.ID] = p.Name
		}
	}
	return names
}

// ---------------------------------------------------------------- 演示数据

// PolishT41HseOpsDemoData 幂等写入八大作业票与交接班演示样本。
// 无 plants 表或厂站为零时直接返回，不创建业务表。
func PolishT41HseOpsDemoData(db *gorm.DB) error {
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
	if err := db.AutoMigrate(&T41HsePermit{}, &T41HseGasLog{}, &T41HseWorkerCert{}, &T41OpsHandover{}, &T41OpsProcessAdjust{}, &T41OpsEnvReport{}); err != nil {
		return err
	}
	var plant model.Plant
	if err := db.Order("id").First(&plant).Error; err != nil {
		return err
	}
	if plant.ID == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		h := &H{DB: tx}
		now := time.Now()
		certs := []T41HseWorkerCert{
			{PlantID: plant.ID, PersonName: "林晓峰", CertType: "监护作业", CertNo: "T41-CERT-VALID", ExpireAt: now.Add(400 * 24 * time.Hour)},
			{PlantID: plant.ID, PersonName: "陈志远", CertType: "受限空间", CertNo: "T41-CERT-EXPIRING", ExpireAt: now.Add(15 * 24 * time.Hour)},
			{PlantID: plant.ID, PersonName: "孙明辉", CertType: "动火作业", CertNo: "T41-CERT-EXPIRED", ExpireAt: now.Add(-10 * 24 * time.Hour)},
		}
		certByNo := map[string]uint{}
		for i := range certs {
			certs[i].Status = t41CertStatus(certs[i].ExpireAt, now)
			saved, err := t41UpsertCert(tx, certs[i])
			if err != nil {
				return err
			}
			certByNo[saved.CertNo] = saved.ID
		}
		validIDs := t41CertIDsJSON([]uint{certByNo["T41-CERT-VALID"], certByNo["T41-CERT-EXPIRING"]})
		expiredIDs := t41CertIDsJSON([]uint{certByNo["T41-CERT-EXPIRED"]})
		fresh := now.Add(-10 * time.Minute)
		csApprovedAt := now.Add(-20 * time.Minute)
		hwApprovedAt := now.Add(-5 * time.Minute)
		staleIssue := now.Add(-45 * time.Minute)
		staleRetest := now.Add(-150 * time.Minute)
		hwRetestApprovedAt := now.Add(-165 * time.Minute)
		suspendedAt := now.Add(-90 * time.Minute)
		csSuspendApprovedAt := now.Add(-95 * time.Minute)
		gasBeforeSuspend := now.Add(-100 * time.Minute)
		type demoPermit struct {
			row T41HsePermit
			gas T41HseGasLog
		}
		samples := []demoPermit{
			{row: T41HsePermit{Code: "HSE-CS-202612-01", PlantID: plant.ID, PermitType: "confined_space", Title: "进水泵房集水井清淤", WorkArea: "进水泵房集水井", Applicant: "陈志远", Guardian: "林晓峰", WorkerCertIDs: validIDs, Status: "working", LastGasAt: &fresh, LastGasPass: true, ApprovedBy: "沈建国", ApprovedAt: &csApprovedAt},
				gas: T41HseGasLog{Phase: "periodic", O2Pct: 20.8, LelPct: 0.2, H2sPpm: 0.4, CoPpm: 1.2, Passed: true, Tester: "王海涛", MeasuredAt: fresh, Remark: "GAS-HSE-CS-202612-01"}},
			{row: T41HsePermit{Code: "HSE-CS-202612-02", PlantID: plant.ID, PermitType: "confined_space", Title: "储泥池清掏（测气已超 30 分钟）", WorkArea: "储泥池", Applicant: "周文杰", Guardian: "林晓峰", WorkerCertIDs: validIDs, Status: "draft", LastGasAt: &staleIssue, LastGasPass: true},
				gas: T41HseGasLog{Phase: "pre_approve", O2Pct: 20.6, LelPct: 0.4, H2sPpm: 0.6, CoPpm: 2.0, Passed: true, Tester: "王海涛", MeasuredAt: staleIssue, Remark: "GAS-HSE-CS-202612-02"}},
			{row: T41HsePermit{Code: "HSE-HW-202612-03", PlantID: plant.ID, PermitType: "hot_work", Title: "脱水机房管道焊接", WorkArea: "脱水机房", Applicant: "陈志远", Guardian: "林晓峰", WorkerCertIDs: validIDs, Status: "approved", LastGasAt: &fresh, LastGasPass: true, ApprovedBy: "沈建国", ApprovedAt: &hwApprovedAt},
				gas: T41HseGasLog{Phase: "pre_approve", O2Pct: 20.9, LelPct: 0.1, H2sPpm: 0.2, CoPpm: 0.8, Passed: true, Tester: "王海涛", MeasuredAt: fresh, Remark: "GAS-HSE-HW-202612-03"}},
			{row: T41HsePermit{Code: "HSE-HW-202612-04", PlantID: plant.ID, PermitType: "hot_work", Title: "加药间支架动火（复测已超 120 分钟）", WorkArea: "加药间", Applicant: "周文杰", Guardian: "林晓峰", WorkerCertIDs: validIDs, Status: "working", LastGasAt: &staleRetest, LastGasPass: true, ApprovedBy: "沈建国", ApprovedAt: &hwRetestApprovedAt},
				gas: T41HseGasLog{Phase: "periodic", O2Pct: 20.7, LelPct: 0.3, H2sPpm: 0.5, CoPpm: 1.5, Passed: true, Tester: "王海涛", MeasuredAt: staleRetest, Remark: "GAS-HSE-HW-202612-04"}},
			{row: T41HsePermit{Code: "HSE-CS-202612-05", PlantID: plant.ID, PermitType: "confined_space", Title: "生物池检修（中断已超 60 分钟）", WorkArea: "生物池", Applicant: "陈志远", Guardian: "林晓峰", WorkerCertIDs: validIDs, Status: "suspended", LastGasAt: &gasBeforeSuspend, LastGasPass: true, ApprovedBy: "沈建国", ApprovedAt: &csSuspendApprovedAt, SuspendedAt: &suspendedAt},
				gas: T41HseGasLog{Phase: "pre_approve", O2Pct: 20.9, LelPct: 0.2, H2sPpm: 0.3, CoPpm: 1.0, Passed: true, Tester: "王海涛", MeasuredAt: gasBeforeSuspend, Remark: "GAS-HSE-CS-202612-05"}},
			{row: T41HsePermit{Code: "HSE-CS-202612-06", PlantID: plant.ID, PermitType: "confined_space", Title: "格栅井检修（持证已过期）", WorkArea: "粗格栅", Applicant: "周文杰", Guardian: "孙明辉", WorkerCertIDs: expiredIDs, Status: "draft", LastGasAt: &fresh, LastGasPass: true},
				gas: T41HseGasLog{Phase: "pre_approve", O2Pct: 20.9, LelPct: 0.1, H2sPpm: 0.2, CoPpm: 0.6, Passed: true, Tester: "王海涛", MeasuredAt: fresh, Remark: "GAS-HSE-CS-202612-06"}},
		}
		for _, sample := range samples {
			saved, err := t41UpsertPermit(tx, sample.row)
			if err != nil {
				return err
			}
			sample.gas.PermitID = saved.ID
			sample.gas.Passed = t41GasQualified(sample.gas.O2Pct, sample.gas.LelPct, sample.gas.H2sPpm, sample.gas.CoPpm)
			if _, err = t41UpsertGas(tx, sample.gas); err != nil {
				return err
			}
		}
		prevCarry := []t41CarryItem{{Kind: "prev", Title: "曝气机异响未消缺，待下一班复核振动", Closed: false}}
		prevDate := now.Add(-24 * time.Hour).Format("2006-01-02")
		prev := T41OpsHandover{
			PlantID: plant.ID, ShiftDate: prevDate, ShiftName: "晚班", HandoverFrom: "王海涛", HandoverTo: "赵雪梅",
			CarryoverItems: t41Encode(prevCarry), KeyEvents: "HB-202612-PREV 上一班已确认，遗留事项继续滚存",
			Status: "confirmed", ConfirmedAt: &gasBeforeSuspend,
		}
		prev.PlantSnapshot = t41Encode(h.t41BuildSnapshot(plant.ID))
		if _, err := t41UpsertHandover(tx, prev, "HB-202612-PREV"); err != nil {
			return err
		}
		current := T41OpsHandover{
			PlantID: plant.ID, ShiftDate: now.Format("2006-01-02"), ShiftName: "早班", HandoverFrom: "赵雪梅", HandoverTo: "林晓峰",
			KeyEvents: "HB-202612-NOW 当班工况已自动抓取，待接班人确认", Status: "pending",
		}
		current.PlantSnapshot = t41Encode(h.t41BuildSnapshot(plant.ID))
		current.CarryoverItems = t41Encode(h.t41BuildCarryover(plant.ID))
		if _, err := t41UpsertHandover(tx, current, "HB-202612-NOW"); err != nil {
			return err
		}
		issuedAt := now.Add(-2 * time.Hour)
		verifiedAt := now.Add(-30 * time.Minute)
		adjusts := []T41OpsProcessAdjust{
			{PlantID: plant.ID, UnitName: "好氧池", ParamName: "溶解氧", BeforeVal: 1.2, TargetVal: 2.0, Reason: "好氧池溶解氧偏低，上调曝气量", Status: "tracking", Operator: "赵雪梅", IssuedAt: &issuedAt},
			{PlantID: plant.ID, UnitName: "二沉池", ParamName: "回流比", BeforeVal: 80, TargetVal: 100, Reason: "回流比上调并完成 24 小时核验", Track24hResult: "出水氨氮由 1.8 mg/L 降至 0.6 mg/L，污泥沉降未见恶化", EffectVerdict: "有效", Status: "verified", Operator: "赵雪梅", IssuedAt: &issuedAt, VerifiedAt: &verifiedAt},
		}
		for _, row := range adjusts {
			if _, err := t41UpsertAdjust(tx, row); err != nil {
				return err
			}
		}
		occurred := now.Add(-3 * time.Hour)
		reports := []T41OpsEnvReport{
			{PlantID: plant.ID, ReportCode: "ENV-202612-001", EventType: "出水超标", MetricName: "出水COD", MeasuredVal: 46, StandardLimit: 30, ReportTarget: "生态环境局", MeasureTaken: "加大碳源投加并加密出水化验，已电话报备值班负责人", Status: "reported", Reporter: "孙明辉", OccurredAt: &occurred},
			{PlantID: plant.ID, ReportCode: "ENV-202612-002", EventType: "污泥外运异常", MetricName: "含水率", MeasuredVal: 82, StandardLimit: 80, ReportTarget: "集团生产调度", MeasureTaken: "暂停外运，回调脱水机差速", Status: "draft", Reporter: "孙明辉", OccurredAt: &occurred},
		}
		for _, row := range reports {
			if _, err := t41UpsertEnv(tx, row); err != nil {
				return err
			}
		}
		return nil
	})
}

func t41UpsertPermit(tx *gorm.DB, row T41HsePermit) (T41HsePermit, error) {
	var old T41HsePermit
	if err := tx.Where("code = ?", row.Code).Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func t41UpsertGas(tx *gorm.DB, row T41HseGasLog) (T41HseGasLog, error) {
	var old T41HseGasLog
	if err := tx.Where("remark = ?", row.Remark).Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func t41UpsertCert(tx *gorm.DB, row T41HseWorkerCert) (T41HseWorkerCert, error) {
	var old T41HseWorkerCert
	if err := tx.Where("cert_no = ?", row.CertNo).Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func t41UpsertHandover(tx *gorm.DB, row T41OpsHandover, marker string) (T41OpsHandover, error) {
	var old T41OpsHandover
	if err := tx.Where("plant_id = ? AND key_events LIKE ?", row.PlantID, "%"+marker+"%").Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func t41UpsertAdjust(tx *gorm.DB, row T41OpsProcessAdjust) (T41OpsProcessAdjust, error) {
	var old T41OpsProcessAdjust
	if err := tx.Where("plant_id = ? AND reason = ?", row.PlantID, row.Reason).Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

func t41UpsertEnv(tx *gorm.DB, row T41OpsEnvReport) (T41OpsEnvReport, error) {
	var old T41OpsEnvReport
	if err := tx.Where("report_code = ?", row.ReportCode).Limit(1).Find(&old).Error; err != nil {
		return row, err
	}
	if old.ID == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return row, err
		}
		return row, nil
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := tx.Save(&row).Error; err != nil {
		return row, err
	}
	return row, nil
}

// ---------------------------------------------------------------- 作业票接口

func (h *H) t41PlantOK(c *gin.Context, pid uint) bool {
	if pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return false
	}
	if !bizHasPlant(bizGet(c).sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return false
	}
	return true
}

func t41PathID(c *gin.Context) (uint, bool) {
	n, err := strconv.Atoi(c.Param("id"))
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "编号无效")
		return 0, false
	}
	return uint(n), true
}

func (h *H) t41HseLoadPermit(c *gin.Context) (T41HsePermit, bool) {
	id, ok := t41PathID(c)
	if !ok {
		return T41HsePermit{}, false
	}
	var row T41HsePermit
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "作业票读取失败")
		return T41HsePermit{}, false
	}
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "作业票不存在或无权访问")
		return T41HsePermit{}, false
	}
	return row, true
}

func (h *H) t41PermitOut(c *gin.Context, row T41HsePermit) {
	resp.OK(c, t41FillPermitView(row, h.t41PlantNames([]uint{row.PlantID}), time.Now()))
}

func (h *H) t41PermitSummary(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41HsePermit{}), "plant_id")
	if !ok {
		return
	}
	if pid, okPlant := t41QueryPlant(c); okPlant {
		q = q.Where("plant_id = ?", pid)
	}
	type kv struct {
		K string
		N int64
	}
	var grouped []kv
	if err := q.Session(&gorm.Session{}).Select("status k, count(*) n").Group("status").Scan(&grouped).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "摘要统计失败")
		return
	}
	byStatus := map[string]int64{}
	var total int64
	for _, item := range grouped {
		byStatus[item.K] = item.N
		total += item.N
	}
	now := time.Now()
	base, ok := h.t41ScopeQuery(c, h.DB.Model(&T41HsePermit{}), "plant_id")
	if !ok {
		return
	}
	if pid, okPlant := t41QueryPlant(c); okPlant {
		base = base.Where("plant_id = ?", pid)
	}
	var issueReady, retestDue int64
	base.Session(&gorm.Session{}).Where("permit_type IN ? AND status IN ? AND last_gas_pass = ? AND last_gas_at >= ?",
		[]string{"confined_space", "hot_work"}, []string{"draft", "gas_checked"}, true, now.Add(-t41GasIssueWindow)).Count(&issueReady)
	base.Session(&gorm.Session{}).Where("permit_type IN ? AND status IN ? AND (last_gas_pass = ? OR last_gas_at IS NULL OR last_gas_at < ?)",
		[]string{"confined_space", "hot_work"}, []string{"working", "suspended"}, false, now.Add(-t41GasRetestWindow)).Count(&retestDue)
	resp.OK(c, gin.H{"total": total, "byStatus": byStatus, "issueReady": issueReady, "retestDue": retestDue})
}

func t41QueryPlant(c *gin.Context) (uint, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 || !bizHasPlant(bizGet(c).sc, uint(n)) {
		return 0, false
	}
	return uint(n), true
}

func (h *H) t41ScopeQuery(c *gin.Context, q *gorm.DB, column string) (*gorm.DB, bool) {
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []any{}, "total": 0, "byStatus": map[string]int64{}, "issueReady": 0, "retestDue": 0})
		return nil, false
	}
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || !bizHasPlant(bizGet(c).sc, uint(n)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return nil, false
		}
	}
	return q.Where(column+" IN ?", ids), true
}

func (h *H) t41HsePermitList(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41HsePermit{}), "plant_id")
	if !ok {
		return
	}
	if pid, ok := t41QueryPlant(c); ok {
		q = q.Where("plant_id = ?", pid)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := strings.TrimSpace(c.Query("permitType")); v != "" {
		q = q.Where("permit_type = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		like := "%" + v + "%"
		q = q.Where("code LIKE ? OR title LIKE ? OR work_area LIKE ? OR applicant LIKE ? OR guardian LIKE ?", like, like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "作业票查询失败")
		return
	}
	page, size := bizPageArgs(c)
	var rows []T41HsePermit
	if err := q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "作业票查询失败")
		return
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PlantID)
	}
	names := h.t41PlantNames(ids)
	now := time.Now()
	list := make([]t41PermitView, 0, len(rows))
	for _, row := range rows {
		list = append(list, t41FillPermitView(row, names, now))
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

type t41PermitIn struct {
	PlantID       uint            `json:"plantId"`
	PermitType    string          `json:"permitType"`
	Title         string          `json:"title"`
	WorkArea      string          `json:"workArea"`
	Applicant     string          `json:"applicant"`
	Guardian      string          `json:"guardian"`
	WorkerCertIDs json.RawMessage `json:"workerCertIds"`
	Code          string          `json:"code"`
}

func t41ReadCertIDs(raw json.RawMessage) ([]uint, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	var ids []uint
	if json.Unmarshal(raw, &ids) == nil {
		return t41DedupUint(ids), true
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return t41ParseCertIDs(text), true
	}
	return nil, false
}

func (h *H) t41HsePermitCreate(c *gin.Context) {
	var in t41PermitIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if !h.t41PlantOK(c, in.PlantID) {
		return
	}
	row, msg := h.t41PermitFromInput(in, T41HsePermit{Status: "draft"})
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if row.Code == "" {
		row.Code = h.t41NextPermitCode()
	}
	var exists int64
	h.DB.Model(&T41HsePermit{}).Where("code = ?", row.Code).Count(&exists)
	if exists > 0 {
		resp.Fail(c, http.StatusBadRequest, "作业票编号已存在")
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "作业票保存失败")
		return
	}
	h.t41PermitOut(c, row)
}

func (h *H) t41HsePermitUpdate(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "draft" && row.Status != "gas_checked" {
		resp.Fail(c, http.StatusBadRequest, "只有草稿或已测气的作业票可以修改")
		return
	}
	var in t41PermitIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	in.PlantID = row.PlantID
	in.Code = row.Code
	next, msg := h.t41PermitFromInput(in, row)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	next.ID = row.ID
	next.CreatedAt = row.CreatedAt
	next.Status = row.Status
	next.LastGasAt = row.LastGasAt
	next.LastGasPass = row.LastGasPass
	if err := h.DB.Save(&next).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "作业票保存失败")
		return
	}
	h.t41PermitOut(c, next)
}

func (h *H) t41PermitFromInput(in t41PermitIn, base T41HsePermit) (T41HsePermit, string) {
	if _, ok := t41PermitTypeName[in.PermitType]; !ok {
		return base, "作业类型无效，须为八大高危作业之一"
	}
	title := strings.TrimSpace(in.Title)
	applicant := strings.TrimSpace(in.Applicant)
	if title == "" || applicant == "" {
		return base, "作业名称和申请人不能为空"
	}
	ids, ok := t41ReadCertIDs(in.WorkerCertIDs)
	if !ok {
		return base, "持证人员格式无效"
	}
	if msg := h.t41CertsBelong(in.PlantID, ids); msg != "" {
		return base, msg
	}
	base.PlantID = in.PlantID
	base.PermitType = in.PermitType
	base.Title = title
	base.WorkArea = strings.TrimSpace(in.WorkArea)
	base.Applicant = applicant
	base.Guardian = strings.TrimSpace(in.Guardian)
	base.WorkerCertIDs = t41CertIDsJSON(ids)
	if code := strings.TrimSpace(in.Code); code != "" {
		base.Code = code
	}
	if base.Status == "" {
		base.Status = "draft"
	}
	return base, ""
}

func (h *H) t41CertsBelong(pid uint, ids []uint) string {
	if len(ids) == 0 {
		return ""
	}
	var n int64
	if err := h.DB.Model(&T41HseWorkerCert{}).Where("id IN ? AND plant_id = ?", ids, pid).Count(&n).Error; err != nil {
		return "持证台账读取失败"
	}
	if int(n) != len(ids) {
		return "所选证书不存在或不属于本厂站"
	}
	return ""
}

func (h *H) t41NextPermitCode() string {
	day := time.Now().Format("20060102")
	for i := 1; i <= 1000; i++ {
		var n int64
		h.DB.Model(&T41HsePermit{}).Count(&n)
		code := fmt.Sprintf("T41-HSE-%s-%04d", day, n+int64(i))
		var exists int64
		h.DB.Model(&T41HsePermit{}).Where("code = ?", code).Count(&exists)
		if exists == 0 {
			return code
		}
	}
	return fmt.Sprintf("T41-HSE-%d", time.Now().UnixNano())
}

func (h *H) t41PermitGet(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	h.t41PermitOut(c, row)
}

type t41GasIn struct {
	Phase      string   `json:"phase"`
	O2Pct      *float64 `json:"o2Pct"`
	LelPct     *float64 `json:"lelPct"`
	H2sPpm     *float64 `json:"h2sPpm"`
	CoPpm      *float64 `json:"coPpm"`
	Passed     *bool    `json:"passed"`
	Tester     string   `json:"tester"`
	MeasuredAt string   `json:"measuredAt"`
	Remark     string   `json:"remark"`
}

func (h *H) t41PermitGas(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status == "closed" || row.Status == "rejected" {
		resp.Fail(c, http.StatusBadRequest, "已关闭或已驳回的作业票不能再录入气体检测")
		return
	}
	var in t41GasIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if in.O2Pct == nil || in.LelPct == nil || in.H2sPpm == nil || in.CoPpm == nil {
		resp.Fail(c, http.StatusBadRequest, "请完整填写氧气、可燃气体、硫化氢、一氧化碳四项实测值")
		return
	}
	phase := strings.TrimSpace(in.Phase)
	if phase == "" {
		switch row.Status {
		case "working":
			phase = "periodic"
		case "suspended":
			phase = "resume"
		default:
			phase = "pre_approve"
		}
	}
	if _, ok := t41GasPhaseName[phase]; !ok {
		resp.Fail(c, http.StatusBadRequest, "检测阶段无效")
		return
	}
	measured := time.Now()
	if strings.TrimSpace(in.MeasuredAt) != "" {
		parsed, ok := t41ParseLooseTime(in.MeasuredAt)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "测气时间格式无效")
			return
		}
		measured = parsed
	}
	if measured.After(time.Now().Add(2 * time.Minute)) {
		resp.Fail(c, http.StatusBadRequest, "测气时间不能晚于当前时间")
		return
	}
	passed := t41GasQualified(*in.O2Pct, *in.LelPct, *in.H2sPpm, *in.CoPpm)
	forged := in.Passed != nil && *in.Passed != passed
	log := T41HseGasLog{
		PermitID: row.ID, Phase: phase, O2Pct: *in.O2Pct, LelPct: *in.LelPct, H2sPpm: *in.H2sPpm, CoPpm: *in.CoPpm,
		Passed: passed, Tester: strings.TrimSpace(in.Tester), MeasuredAt: measured, Remark: strings.TrimSpace(in.Remark),
	}
	if log.Tester == "" {
		log.Tester = t41HseActorName(bizGet(c))
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&log).Error; err != nil {
			return err
		}
		updates := map[string]any{"last_gas_at": measured, "last_gas_pass": passed}
		if row.Status == "draft" && passed {
			updates["status"] = "gas_checked"
		}
		return tx.Model(&T41HsePermit{}).Where("id = ?", row.ID).Updates(updates).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "气体检测保存失败")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	if forged && !passed {
		resp.Fail(c, http.StatusBadRequest, "气体合格与否须由服务端按 GB 30871 判定，客户端 passed 已忽略。本次实测不合格，记录已保存，不能作为签发或复工依据")
		return
	}
	resp.OK(c, gin.H{"log": log, "permit": t41FillPermitView(saved, h.t41PlantNames([]uint{saved.PlantID}), time.Now()), "passed": passed, "forgedIgnored": forged})
}

func (h *H) t41PermitApprove(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "draft" && row.Status != "gas_checked" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("当前状态「%s」不能签发", t41StatusName[row.Status]))
		return
	}
	now := time.Now()
	if msg := h.t41ApproveBlock(row, t41HseActorName(bizGet(c)), now); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	approver := t41HseActorName(bizGet(c))
	updates := map[string]any{"status": "approved", "approved_by": approver, "approved_at": now}
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, row.Status).Updates(updates)
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "签发保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

func (h *H) t41ApproveBlock(row T41HsePermit, approver string, now time.Time) string {
	needGas := t41NeedsContinuousGas(row.PermitType) || row.LastGasAt != nil
	if needGas {
		if row.LastGasAt == nil || !row.LastGasPass || row.LastGasAt.After(now.Add(2*time.Minute)) || now.Sub(*row.LastGasAt) > t41GasIssueWindow {
			return "签发被拒绝：受限空间或动火作业须在签发前 30 分钟内有合格气体检测（GB 30871：氧 19.5%～23.5%，可燃气体 < 10%LEL，硫化氢 < 10ppm，一氧化碳 < 24ppm）"
		}
	}
	ids := t41ParseCertIDs(row.WorkerCertIDs)
	if t41NeedsContinuousGas(row.PermitType) && len(ids) == 0 {
		return "签发被拒绝：受限空间或动火作业必须关联未过期的作业人与监护人证书"
	}
	if t41NeedsContinuousGas(row.PermitType) && strings.TrimSpace(row.Guardian) == "" {
		return "签发被拒绝：受限空间或动火作业必须填写监护人"
	}
	if msg := h.t41ExpiredCertMessage(ids, now); msg != "" {
		return msg
	}
	if approver != "" && approver == strings.TrimSpace(row.Applicant) {
		return "签发被拒绝：审批人与申请人不能为同一人"
	}
	if msg, eq := h.t42EamSpecialEquipLockMsg(row.PlantID, row.WorkArea, now); msg != "" {
		if eq != nil && h.DB != nil && h.DB.Migrator().HasTable(&T42EamSpecialLock{}) {
			_, _ = h.t42EamRecordLock(h.DB, row.PlantID, eq, row.WorkArea, row.Code, msg)
		}
		return msg
	}
	return ""
}

func (h *H) t41ExpiredCertMessage(ids []uint, now time.Time) string {
	if len(ids) == 0 {
		return ""
	}
	var certs []T41HseWorkerCert
	if err := h.DB.Where("id IN ?", ids).Find(&certs).Error; err != nil {
		return "签发被拒绝：持证台账读取失败"
	}
	if len(certs) != len(ids) {
		return "签发被拒绝：关联证书不存在或已删除"
	}
	for _, cert := range certs {
		status := t41CertStatus(cert.ExpireAt, now)
		if cert.Status != status {
			h.DB.Model(&T41HseWorkerCert{}).Where("id = ?", cert.ID).Update("status", status)
		}
		if status == "expired" {
			return fmt.Sprintf("签发被拒绝：关联证书已过期（%s / %s / %s，到期 %s）", cert.PersonName, cert.CertType, cert.CertNo, cert.ExpireAt.Format("2006-01-02"))
		}
	}
	return ""
}

func (h *H) t41PermitStart(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "approved" {
		resp.Fail(c, http.StatusBadRequest, "只有已签发的作业票可以开工")
		return
	}
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, "approved").Update("status", "working")
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "开工保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

func (h *H) t41PermitSuspend(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "working" {
		resp.Fail(c, http.StatusBadRequest, "只有作业中的作业票可以暂停")
		return
	}
	now := time.Now()
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, "working").Updates(map[string]any{"status": "suspended", "suspended_at": now})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "暂停保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

func (h *H) t41PermitResume(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "suspended" {
		resp.Fail(c, http.StatusBadRequest, "只有已暂停的作业票可以复工")
		return
	}
	now := time.Now()
	if row.SuspendedAt == nil {
		resp.Fail(c, http.StatusBadRequest, "复工被拒绝：缺少暂停时间，不能复工")
		return
	}
	if now.Sub(*row.SuspendedAt) > t41ResumeGap {
		var n int64
		h.DB.Model(&T41HseGasLog{}).Where("permit_id = ? AND passed = ? AND measured_at > ?", row.ID, true, *row.SuspendedAt).Count(&n)
		if n == 0 {
			resp.Fail(c, http.StatusBadRequest, "复工被拒绝：作业中断已超过 60 分钟，须在暂停之后重新检测合格气体方可复工")
			return
		}
	}
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, "suspended").Updates(map[string]any{"status": "working", "resumed_at": now})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "复工保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

type t41CloseIn struct {
	CloseSummary string `json:"closeSummary"`
}

func (h *H) t41PermitClose(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "working" && row.Status != "suspended" {
		resp.Fail(c, http.StatusBadRequest, "只有作业中或已暂停的作业票可以关票")
		return
	}
	var in t41CloseIn
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			resp.Fail(c, http.StatusBadRequest, "参数错误")
			return
		}
	}
	if msg := t41CloseBlock(row, time.Now()); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	now := time.Now()
	summary := strings.TrimSpace(in.CloseSummary)
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, row.Status).Updates(map[string]any{"status": "closed", "closed_at": now, "close_summary": summary})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "关票保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

func t41CloseBlock(row T41HsePermit, now time.Time) string {
	if !t41NeedsContinuousGas(row.PermitType) {
		return ""
	}
	if row.LastGasAt == nil || !row.LastGasPass {
		return "关票被拒绝：受限空间或动火作业关票前须有合格气体检测，请先补测"
	}
	if row.LastGasAt.After(now.Add(2*time.Minute)) || now.Sub(*row.LastGasAt) > t41GasRetestWindow {
		return "关票被拒绝：距上次合格气体检测已超过 120 分钟，须补测合格后方可关票或继续作业"
	}
	return ""
}

func (h *H) t41PermitReject(c *gin.Context) {
	row, ok := h.t41HseLoadPermit(c)
	if !ok {
		return
	}
	if row.Status != "draft" && row.Status != "gas_checked" {
		resp.Fail(c, http.StatusBadRequest, "只有草稿或已测气的作业票可以驳回")
		return
	}
	res := h.DB.Model(&T41HsePermit{}).Where("id = ? AND status = ?", row.ID, row.Status).Update("status", "rejected")
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回保存失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	var saved T41HsePermit
	h.DB.First(&saved, row.ID)
	h.t41PermitOut(c, saved)
}

func (h *H) t41GasList(c *gin.Context) {
	q := h.DB.Model(&T41HseGasLog{})
	rawPermit := strings.TrimSpace(c.Query("permitId"))
	if rawPermit == "" {
		resp.Fail(c, http.StatusBadRequest, "请指定作业票")
		return
	}
	pid, err := strconv.Atoi(rawPermit)
	if err != nil || pid <= 0 {
		resp.Fail(c, http.StatusBadRequest, "作业票编号无效")
		return
	}
	var permit T41HsePermit
	h.DB.Limit(1).Find(&permit, pid)
	if permit.ID == 0 || !bizHasPlant(bizGet(c).sc, permit.PlantID) {
		resp.Fail(c, http.StatusNotFound, "作业票不存在或无权访问")
		return
	}
	q = q.Where("permit_id = ?", permit.ID)
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []T41HseGasLog
	q.Order("measured_at desc, id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	if rows == nil {
		rows = []T41HseGasLog{}
	}
	resp.OK(c, gin.H{"list": rows, "total": total, "page": page, "size": size, "permit": t41FillPermitView(permit, h.t41PlantNames([]uint{permit.PlantID}), time.Now())})
}

type t41CertIn struct {
	PlantID    uint   `json:"plantId"`
	PersonName string `json:"personName"`
	CertType   string `json:"certType"`
	CertNo     string `json:"certNo"`
	ExpireAt   string `json:"expireAt"`
}

func (h *H) t41CertList(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41HseWorkerCert{}), "plant_id")
	if !ok {
		return
	}
	if pid, ok := t41QueryPlant(c); ok {
		q = q.Where("plant_id = ?", pid)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		like := "%" + v + "%"
		q = q.Where("person_name LIKE ? OR cert_no LIKE ? OR cert_type LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []T41HseWorkerCert
	q.Order("expire_at, id").Offset((page - 1) * size).Limit(size).Find(&rows)
	now := time.Now()
	for i := range rows {
		status := t41CertStatus(rows[i].ExpireAt, now)
		if rows[i].Status != status {
			rows[i].Status = status
			h.DB.Model(&T41HseWorkerCert{}).Where("id = ?", rows[i].ID).Update("status", status)
		}
	}
	if rows == nil {
		rows = []T41HseWorkerCert{}
	}
	resp.OK(c, gin.H{"list": rows, "total": total, "page": page, "size": size})
}

func (h *H) t41CertCreate(c *gin.Context) {
	row, msg := h.t41CertFromBody(c, T41HseWorkerCert{})
	if t41Wrote(c, msg) {
		return
	}
	var exists int64
	h.DB.Model(&T41HseWorkerCert{}).Where("cert_no = ?", row.CertNo).Count(&exists)
	if exists > 0 {
		resp.Fail(c, http.StatusBadRequest, "证书编号已存在")
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "证书保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41CertUpdate(c *gin.Context) {
	id, ok := t41PathID(c)
	if !ok {
		return
	}
	var old T41HseWorkerCert
	h.DB.Limit(1).Find(&old, id)
	if old.ID == 0 || !bizHasPlant(bizGet(c).sc, old.PlantID) {
		resp.Fail(c, http.StatusNotFound, "证书不存在或无权访问")
		return
	}
	row, msg := h.t41CertFromBody(c, old)
	if t41Wrote(c, msg) {
		return
	}
	var exists int64
	h.DB.Model(&T41HseWorkerCert{}).Where("cert_no = ? AND id <> ?", row.CertNo, old.ID).Count(&exists)
	if exists > 0 {
		resp.Fail(c, http.StatusBadRequest, "证书编号已存在")
		return
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "证书保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41CertFromBody(c *gin.Context, base T41HseWorkerCert) (T41HseWorkerCert, string) {
	var in t41CertIn
	if err := c.ShouldBindJSON(&in); err != nil {
		return base, "参数错误"
	}
	if base.ID > 0 {
		in.PlantID = base.PlantID
	}
	if !h.t41PlantOK(c, in.PlantID) {
		return base, "forbidden"
	}
	name := strings.TrimSpace(in.PersonName)
	certType := strings.TrimSpace(in.CertType)
	certNo := strings.TrimSpace(in.CertNo)
	if name == "" || certType == "" || certNo == "" || strings.TrimSpace(in.ExpireAt) == "" {
		return base, "姓名、证书类型、证书编号和到期时间不能为空"
	}
	expireAt, ok := t41ParseLooseTime(in.ExpireAt)
	if !ok {
		return base, "到期时间格式无效"
	}
	base.PlantID = in.PlantID
	base.PersonName = name
	base.CertType = certType
	base.CertNo = certNo
	base.ExpireAt = expireAt
	base.Status = t41CertStatus(expireAt, time.Now())
	return base, ""
}

func t41Wrote(c *gin.Context, msg string) bool {
	if msg == "" {
		return false
	}
	if msg != "forbidden" {
		resp.Fail(c, http.StatusBadRequest, msg)
	}
	return true
}

// ---------------------------------------------------------------- 交接班与生产运行

func (h *H) t41SnapshotPreview(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("plantId"))
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !h.t41PlantOK(c, uint(n)) {
		return
	}
	resp.OK(c, gin.H{"plantId": uint(n), "snapshot": h.t41BuildSnapshot(uint(n)), "carryover": h.t41BuildCarryover(uint(n))})
}

func (h *H) t41HandoverList(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41OpsHandover{}), "plant_id")
	if !ok {
		return
	}
	if pid, ok := t41QueryPlant(c); ok {
		q = q.Where("plant_id = ?", pid)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []T41OpsHandover
	q.Order("shift_date desc, id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PlantID)
	}
	names := h.t41PlantNames(ids)
	list := make([]t41HandoverView, 0, len(rows))
	for _, row := range rows {
		list = append(list, t41FillHandover(row, names))
	}
	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

type t41HandoverIn struct {
	PlantID      uint   `json:"plantId"`
	ShiftDate    string `json:"shiftDate"`
	ShiftName    string `json:"shiftName"`
	HandoverFrom string `json:"handoverFrom"`
	HandoverTo   string `json:"handoverTo"`
	KeyEvents    string `json:"keyEvents"`
}

func (h *H) t41HandoverCreate(c *gin.Context) {
	var in t41HandoverIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	row, msg := h.t41HandoverFromInput(c, in)
	if t41Wrote(c, msg) {
		return
	}
	row.Status = "pending"
	row.PlantSnapshot = t41Encode(h.t41BuildSnapshot(row.PlantID))
	row.CarryoverItems = t41Encode(h.t41BuildCarryover(row.PlantID))
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "交接班保存失败")
		return
	}
	resp.OK(c, t41FillHandover(row, h.t41PlantNames([]uint{row.PlantID})))
}

func (h *H) t41HandoverFromInput(c *gin.Context, in t41HandoverIn) (T41OpsHandover, string) {
	if !h.t41PlantOK(c, in.PlantID) {
		return T41OpsHandover{}, "forbidden"
	}
	shiftName := strings.TrimSpace(in.ShiftName)
	if !t41ShiftNames[shiftName] {
		return T41OpsHandover{}, "班次仅支持早班、中班、晚班"
	}
	shiftDate := strings.TrimSpace(in.ShiftDate)
	if shiftDate == "" {
		shiftDate = bizToday()
	}
	if _, err := time.Parse("2006-01-02", shiftDate); err != nil {
		return T41OpsHandover{}, "交接日期格式无效"
	}
	from := strings.TrimSpace(in.HandoverFrom)
	to := strings.TrimSpace(in.HandoverTo)
	if from == "" || to == "" {
		return T41OpsHandover{}, "交班人和接班人不能为空"
	}
	return T41OpsHandover{
		PlantID: in.PlantID, ShiftDate: shiftDate, ShiftName: shiftName,
		HandoverFrom: from, HandoverTo: to, KeyEvents: strings.TrimSpace(in.KeyEvents),
	}, ""
}

func (h *H) t41LoadHandover(c *gin.Context) (T41OpsHandover, bool) {
	id, ok := t41PathID(c)
	if !ok {
		return T41OpsHandover{}, false
	}
	var row T41OpsHandover
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "交接班不存在或无权访问")
		return T41OpsHandover{}, false
	}
	return row, true
}

func (h *H) t41HandoverGet(c *gin.Context) {
	row, ok := h.t41LoadHandover(c)
	if !ok {
		return
	}
	resp.OK(c, t41FillHandover(row, h.t41PlantNames([]uint{row.PlantID})))
}

func (h *H) t41HandoverUpdate(c *gin.Context) {
	row, ok := h.t41LoadHandover(c)
	if !ok {
		return
	}
	if row.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "已确认的交接班不能修改")
		return
	}
	var in t41HandoverIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	in.PlantID = row.PlantID
	next, msg := h.t41HandoverFromInput(c, in)
	if t41Wrote(c, msg) {
		return
	}
	updates := map[string]any{
		"shift_date": next.ShiftDate, "shift_name": next.ShiftName,
		"handover_from": next.HandoverFrom, "handover_to": next.HandoverTo, "key_events": next.KeyEvents,
	}
	if err := h.DB.Model(&T41OpsHandover{}).Where("id = ? AND status = ?", row.ID, "pending").Updates(updates).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "交接班保存失败")
		return
	}
	var saved T41OpsHandover
	h.DB.First(&saved, row.ID)
	resp.OK(c, t41FillHandover(saved, h.t41PlantNames([]uint{saved.PlantID})))
}

type t41ConfirmIn struct {
	HandoverTo string `json:"handoverTo"`
}

func (h *H) t41HandoverConfirm(c *gin.Context) {
	row, ok := h.t41LoadHandover(c)
	if !ok {
		return
	}
	if row.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "只有待确认的交接班可以接班")
		return
	}
	var in t41ConfirmIn
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			resp.Fail(c, http.StatusBadRequest, "参数错误")
			return
		}
	}
	from := strings.TrimSpace(row.HandoverFrom)
	to := strings.TrimSpace(row.HandoverTo)
	if strings.TrimSpace(in.HandoverTo) != "" {
		to = strings.TrimSpace(in.HandoverTo)
	}
	if from == "" || to == "" {
		resp.Fail(c, http.StatusBadRequest, "交班人与接班人不能为空")
		return
	}
	if from == to {
		resp.Fail(c, http.StatusBadRequest, "接班被拒绝：接班人与交班人不能为同一人")
		return
	}
	actor := t41HseActorName(bizGet(c))
	if actor != "" && actor == from {
		resp.Fail(c, http.StatusBadRequest, "接班被拒绝：接班确认人与交班人不能为同一人")
		return
	}
	now := time.Now()
	res := h.DB.Model(&T41OpsHandover{}).Where("id = ? AND status = ?", row.ID, "pending").Updates(map[string]any{
		"status": "confirmed", "confirmed_at": now, "handover_to": to,
	})
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "接班确认失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "交接班状态已变化，请刷新")
		return
	}
	var saved T41OpsHandover
	h.DB.First(&saved, row.ID)
	resp.OK(c, t41FillHandover(saved, h.t41PlantNames([]uint{saved.PlantID})))
}

func (h *H) t41AdjustList(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41OpsProcessAdjust{}), "plant_id")
	if !ok {
		return
	}
	if pid, ok := t41QueryPlant(c); ok {
		q = q.Where("plant_id = ?", pid)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []T41OpsProcessAdjust
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	if rows == nil {
		rows = []T41OpsProcessAdjust{}
	}
	resp.OK(c, gin.H{"list": rows, "total": total, "page": page, "size": size})
}

type t41AdjustIn struct {
	PlantID        uint     `json:"plantId"`
	UnitName       string   `json:"unitName"`
	ParamName      string   `json:"paramName"`
	BeforeVal      *float64 `json:"beforeVal"`
	TargetVal      *float64 `json:"targetVal"`
	Reason         string   `json:"reason"`
	Track24hResult string   `json:"track24hResult"`
	EffectVerdict  string   `json:"effectVerdict"`
	Operator       string   `json:"operator"`
}

func (h *H) t41AdjustCreate(c *gin.Context) {
	var in t41AdjustIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if !h.t41PlantOK(c, in.PlantID) {
		return
	}
	if in.BeforeVal == nil || in.TargetVal == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写调整前数值和目标数值")
		return
	}
	unit := strings.TrimSpace(in.UnitName)
	param := strings.TrimSpace(in.ParamName)
	reason := strings.TrimSpace(in.Reason)
	if unit == "" || param == "" || reason == "" {
		resp.Fail(c, http.StatusBadRequest, "工艺单元、参数名称和调整原因不能为空")
		return
	}
	now := time.Now()
	operator := strings.TrimSpace(in.Operator)
	if operator == "" {
		operator = t41HseActorName(bizGet(c))
	}
	row := T41OpsProcessAdjust{
		PlantID: in.PlantID, UnitName: unit, ParamName: param, BeforeVal: *in.BeforeVal, TargetVal: *in.TargetVal,
		Reason: reason, Status: "issued", Operator: operator, IssuedAt: &now,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "工艺调整保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41LoadAdjust(c *gin.Context) (T41OpsProcessAdjust, bool) {
	id, ok := t41PathID(c)
	if !ok {
		return T41OpsProcessAdjust{}, false
	}
	var row T41OpsProcessAdjust
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "工艺调整不存在或无权访问")
		return T41OpsProcessAdjust{}, false
	}
	return row, true
}

func (h *H) t41AdjustUpdate(c *gin.Context) {
	row, ok := h.t41LoadAdjust(c)
	if !ok {
		return
	}
	if row.Status == "verified" {
		resp.Fail(c, http.StatusBadRequest, "已核验的工艺调整不能修改指令")
		return
	}
	var in t41AdjustIn
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if in.BeforeVal == nil || in.TargetVal == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写调整前数值和目标数值")
		return
	}
	unit := strings.TrimSpace(in.UnitName)
	param := strings.TrimSpace(in.ParamName)
	reason := strings.TrimSpace(in.Reason)
	if unit == "" || param == "" || reason == "" {
		resp.Fail(c, http.StatusBadRequest, "工艺单元、参数名称和调整原因不能为空")
		return
	}
	updates := map[string]any{"unit_name": unit, "param_name": param, "before_val": *in.BeforeVal, "target_val": *in.TargetVal, "reason": reason}
	if op := strings.TrimSpace(in.Operator); op != "" {
		updates["operator"] = op
	}
	if err := h.DB.Model(&T41OpsProcessAdjust{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "工艺调整保存失败")
		return
	}
	var saved T41OpsProcessAdjust
	h.DB.First(&saved, row.ID)
	resp.OK(c, saved)
}

func (h *H) t41AdjustTrack(c *gin.Context) {
	row, ok := h.t41LoadAdjust(c)
	if !ok {
		return
	}
	if row.Status == "verified" {
		resp.Fail(c, http.StatusBadRequest, "已核验的工艺调整不再进入追踪")
		return
	}
	var in struct {
		Track24hResult string `json:"track24hResult"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	note := strings.TrimSpace(in.Track24hResult)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写 24 小时追踪情况")
		return
	}
	if err := h.DB.Model(&T41OpsProcessAdjust{}).Where("id = ?", row.ID).Updates(map[string]any{"status": "tracking", "track_24h_result": note}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "追踪记录保存失败")
		return
	}
	var saved T41OpsProcessAdjust
	h.DB.First(&saved, row.ID)
	resp.OK(c, saved)
}

func (h *H) t41AdjustVerify(c *gin.Context) {
	row, ok := h.t41LoadAdjust(c)
	if !ok {
		return
	}
	if row.Status == "verified" {
		resp.Fail(c, http.StatusBadRequest, "该工艺调整已核验")
		return
	}
	var in struct {
		Track24hResult string `json:"track24hResult"`
		EffectVerdict  string `json:"effectVerdict"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	verdict := strings.TrimSpace(in.EffectVerdict)
	if verdict != "有效" && verdict != "偏差" && verdict != "无效" {
		resp.Fail(c, http.StatusBadRequest, "效果结论仅支持有效、偏差、无效")
		return
	}
	note := strings.TrimSpace(in.Track24hResult)
	if note == "" {
		note = row.Track24hResult
	}
	if strings.TrimSpace(note) == "" {
		resp.Fail(c, http.StatusBadRequest, "核验前请填写 24 小时效果说明")
		return
	}
	now := time.Now()
	if err := h.DB.Model(&T41OpsProcessAdjust{}).Where("id = ?", row.ID).Updates(map[string]any{
		"status": "verified", "effect_verdict": verdict, "track_24h_result": note, "verified_at": now,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "效果核验保存失败")
		return
	}
	var saved T41OpsProcessAdjust
	h.DB.First(&saved, row.ID)
	resp.OK(c, saved)
}

func (h *H) t41EnvList(c *gin.Context) {
	q, ok := h.t41ScopeQuery(c, h.DB.Model(&T41OpsEnvReport{}), "plant_id")
	if !ok {
		return
	}
	if pid, ok := t41QueryPlant(c); ok {
		q = q.Where("plant_id = ?", pid)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		q = q.Where("status = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []T41OpsEnvReport
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	if rows == nil {
		rows = []T41OpsEnvReport{}
	}
	resp.OK(c, gin.H{"list": rows, "total": total, "page": page, "size": size})
}

type t41EnvIn struct {
	PlantID       uint     `json:"plantId"`
	ReportCode    string   `json:"reportCode"`
	EventType     string   `json:"eventType"`
	MetricName    string   `json:"metricName"`
	MeasuredVal   *float64 `json:"measuredVal"`
	StandardLimit *float64 `json:"standardLimit"`
	ReportTarget  string   `json:"reportTarget"`
	MeasureTaken  string   `json:"measureTaken"`
	Reporter      string   `json:"reporter"`
	OccurredAt    string   `json:"occurredAt"`
}

func (h *H) t41EnvCreate(c *gin.Context) {
	row, msg := h.t41EnvFromBody(c, T41OpsEnvReport{Status: "draft"})
	if msg != "" {
		if msg == "forbidden" {
			return
		}
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if row.ReportCode == "" {
		row.ReportCode = h.t41NextEnvCode()
	}
	var exists int64
	h.DB.Model(&T41OpsEnvReport{}).Where("report_code = ?", row.ReportCode).Count(&exists)
	if exists > 0 {
		resp.Fail(c, http.StatusBadRequest, "专报编号已存在")
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "环保专报保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41NextEnvCode() string {
	day := time.Now().Format("20060102")
	for i := 1; i <= 1000; i++ {
		var n int64
		h.DB.Model(&T41OpsEnvReport{}).Count(&n)
		code := fmt.Sprintf("T41-ENV-%s-%04d", day, n+int64(i))
		var exists int64
		h.DB.Model(&T41OpsEnvReport{}).Where("report_code = ?", code).Count(&exists)
		if exists == 0 {
			return code
		}
	}
	return fmt.Sprintf("T41-ENV-%d", time.Now().UnixNano())
}

func (h *H) t41LoadEnv(c *gin.Context) (T41OpsEnvReport, bool) {
	id, ok := t41PathID(c)
	if !ok {
		return T41OpsEnvReport{}, false
	}
	var row T41OpsEnvReport
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "环保专报不存在或无权访问")
		return T41OpsEnvReport{}, false
	}
	return row, true
}

func (h *H) t41EnvUpdate(c *gin.Context) {
	old, ok := h.t41LoadEnv(c)
	if !ok {
		return
	}
	if old.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "只有草稿专报可以修改")
		return
	}
	row, msg := h.t41EnvFromBody(c, old)
	if msg != "" {
		if msg == "forbidden" {
			return
		}
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	row.ID = old.ID
	row.CreatedAt = old.CreatedAt
	row.Status = old.Status
	row.ReportCode = old.ReportCode
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "环保专报保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t41EnvFromBody(c *gin.Context, base T41OpsEnvReport) (T41OpsEnvReport, string) {
	var in t41EnvIn
	if err := c.ShouldBindJSON(&in); err != nil {
		return base, "参数错误"
	}
	if base.ID > 0 {
		in.PlantID = base.PlantID
	}
	if !h.t41PlantOK(c, in.PlantID) {
		return base, "forbidden"
	}
	if in.MeasuredVal == nil || in.StandardLimit == nil {
		return base, "请填写实测值和标准限值"
	}
	eventType := strings.TrimSpace(in.EventType)
	metric := strings.TrimSpace(in.MetricName)
	if eventType == "" || metric == "" {
		return base, "事件类型和指标名称不能为空"
	}
	occurred := time.Now()
	if strings.TrimSpace(in.OccurredAt) != "" {
		parsed, ok := t41ParseLooseTime(in.OccurredAt)
		if !ok {
			return base, "发生时间格式无效"
		}
		occurred = parsed
	}
	reporter := strings.TrimSpace(in.Reporter)
	if reporter == "" {
		reporter = t41HseActorName(bizGet(c))
	}
	base.PlantID = in.PlantID
	if code := strings.TrimSpace(in.ReportCode); code != "" && base.ID == 0 {
		base.ReportCode = code
	}
	base.EventType = eventType
	base.MetricName = metric
	base.MeasuredVal = *in.MeasuredVal
	base.StandardLimit = *in.StandardLimit
	base.ReportTarget = strings.TrimSpace(in.ReportTarget)
	base.MeasureTaken = strings.TrimSpace(in.MeasureTaken)
	base.Reporter = reporter
	base.OccurredAt = &occurred
	if base.Status == "" {
		base.Status = "draft"
	}
	return base, ""
}

func (h *H) t41EnvReport(c *gin.Context) {
	row, ok := h.t41LoadEnv(c)
	if !ok {
		return
	}
	if row.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "只有草稿专报可以上报")
		return
	}
	var in struct {
		ReportTarget string `json:"reportTarget"`
		MeasureTaken string `json:"measureTaken"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			resp.Fail(c, http.StatusBadRequest, "参数错误")
			return
		}
	}
	target := strings.TrimSpace(in.ReportTarget)
	if target == "" {
		target = strings.TrimSpace(row.ReportTarget)
	}
	measure := strings.TrimSpace(in.MeasureTaken)
	if measure == "" {
		measure = strings.TrimSpace(row.MeasureTaken)
	}
	if target == "" || measure == "" {
		resp.Fail(c, http.StatusBadRequest, "上报前请填写报备对象和已采取措施")
		return
	}
	if err := h.DB.Model(&T41OpsEnvReport{}).Where("id = ? AND status = ?", row.ID, "draft").Updates(map[string]any{
		"status": "reported", "report_target": target, "measure_taken": measure,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "专报上报失败")
		return
	}
	var saved T41OpsEnvReport
	h.DB.First(&saved, row.ID)
	resp.OK(c, saved)
}

func (h *H) t41EnvClose(c *gin.Context) {
	row, ok := h.t41LoadEnv(c)
	if !ok {
		return
	}
	if row.Status != "reported" {
		resp.Fail(c, http.StatusBadRequest, "只有已上报的专报可以闭环")
		return
	}
	if err := h.DB.Model(&T41OpsEnvReport{}).Where("id = ? AND status = ?", row.ID, "reported").Update("status", "closed").Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "专报闭环失败")
		return
	}
	var saved T41OpsEnvReport
	h.DB.First(&saved, row.ID)
	resp.OK(c, saved)
}
