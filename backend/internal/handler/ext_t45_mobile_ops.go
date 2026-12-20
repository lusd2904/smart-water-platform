package handler

// ============================================================================
// T45-03：一线移动外勤 H5 工作台（/m）与离线巡检/扫码报修/山洪叫应同步闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t45-mobile/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST，遵循 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限控制；
//   - 文件内所有非导出函数/变量/常量/辅助类型均以 t45Mobile 为前缀；
//   - 导出 PolishT45MobileDemoData(db *gorm.DB) error 供幂等演示初始化与空库守卫校验。
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT45MobileOps(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T45MobileCheckin 移动巡检定位/扫码打卡记录
type T45MobileCheckin struct {
	model.Base
	ClientTxnID      string    `gorm:"size:64;uniqueIndex" json:"clientTxnId"`
	PlantID          uint      `gorm:"index" json:"plantId"`
	DeviceCode       string    `gorm:"size:64;index" json:"deviceCode"`
	DeviceName       string    `gorm:"size:128" json:"deviceName"`
	PointLabel       string    `gorm:"size:128" json:"pointLabel"`
	ScanMode         string    `gorm:"size:16" json:"scanMode"` // qr|nfc|gps
	Lat              float64   `json:"lat"`
	Lng              float64   `json:"lng"`
	Condition        string    `gorm:"column:check_condition;size:16;index" json:"condition"` // normal|abnormal（避开 MySQL 8.0 保留字 CONDITION）
	Note             string    `gorm:"size:512" json:"note"`
	PhotoTag         string    `gorm:"size:128" json:"photoTag"`
	WorkOrderID      uint      `json:"workOrderId"`
	WorkOrderCode    string    `gorm:"size:32" json:"workOrderCode"`
	OfflineCreatedAt time.Time `json:"offlineCreatedAt"`
	SyncedAt         time.Time `json:"syncedAt"`
	Operator         string    `gorm:"size:64" json:"operator"`
	PlantName        string    `gorm:"size:128" json:"plantName"`
}

func (T45MobileCheckin) TableName() string { return "t45_mobile_checkins" }

// T45MobileReport 一线隐患/故障随手拍快报
type T45MobileReport struct {
	model.Base
	ClientTxnID   string    `gorm:"size:64;uniqueIndex" json:"clientTxnId"`
	PlantID       uint      `gorm:"index" json:"plantId"`
	Category      string    `gorm:"size:32;index" json:"category"` // 设备故障|管网漏损|水质异常|安全隐患|防汛险情
	Severity      string    `gorm:"size:16;index" json:"severity"` // urgent|normal
	Location      string    `gorm:"size:128" json:"location"`
	Description   string    `gorm:"size:512" json:"description"`
	PhotoSummary  string    `gorm:"size:255" json:"photoSummary"`
	AutoWorkOrder bool      `json:"autoWorkOrder"`
	WorkOrderID   uint      `json:"workOrderId"`
	WorkOrderCode string    `gorm:"size:32" json:"workOrderCode"`
	Status        string    `gorm:"size:16;index" json:"status"` // submitted|dispatched|closed
	Reporter      string    `gorm:"size:64" json:"reporter"`
	ReportedAt    time.Time `json:"reportedAt"`
	PlantName     string    `gorm:"-" json:"plantName,omitempty"`
}

func (T45MobileReport) TableName() string { return "t45_mobile_reports" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t45MobileSeq uint32

	t45MobileScanModes = map[string]bool{
		"qr":  true,
		"nfc": true,
		"gps": true,
	}

	t45MobileConditions = map[string]bool{
		"normal":   true,
		"abnormal": true,
	}

	t45MobileReportCategories = map[string]bool{
		"设备故障": true,
		"管网漏损": true,
		"水质异常": true,
		"安全隐患": true,
		"防汛险情": true,
	}

	t45MobileReportWoType = map[string]string{
		"设备故障": "维修",
		"管网漏损": "养护",
		"水质异常": "工艺调整",
		"安全隐患": "安全",
		"防汛险情": "安全",
	}

	t45MobileSeverities = map[string]bool{
		"urgent": true,
		"normal": true,
	}

	t45MobileMountainStatusNames = map[string]string{
		"issued":    "待叫应签收",
		"acked":     "已签收待转移",
		"evacuated": "已转移待核销",
		"closed":    "已闭环",
	}
)

type t45MobileFlashAlertView struct {
	ID                  uint       `json:"id"`
	AlertCode           string     `json:"alertCode"`
	TownName            string     `json:"townName"`
	VillageName         string     `json:"villageName"`
	RainfallMm          *float64   `json:"rainfallMm"`
	WhoOrganize         string     `json:"whoOrganize"`
	WhoEvacuate         string     `json:"whoEvacuate"`
	WhereToGo           string     `json:"whereToGo"`
	ResponseDeadlineMin *int       `json:"responseDeadlineMin"`
	Status              string     `json:"status"`
	StatusName          string     `json:"statusName"`
	IsTimeout           bool       `json:"isTimeout"`
	IssuedAt            *time.Time `json:"issuedAt"`
	SourceTable         string     `json:"sourceTable"`
}

type t45MobileRecommendedDevice struct {
	ID        uint    `json:"id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	PlantID   uint    `json:"plantId"`
	PlantName string  `json:"plantName"`
	Category  string  `json:"category"`
	Status    string  `json:"status"`
	Health    float64 `json:"health"`
}

type t45MobileCheckinReq struct {
	ClientTxnID      string  `json:"clientTxnId"`
	PlantID          uint    `json:"plantId"`
	DeviceCode       string  `json:"deviceCode"`
	DeviceName       string  `json:"deviceName"`
	PointLabel       string  `json:"pointLabel"`
	ScanMode         string  `json:"scanMode"`
	Lat              float64 `json:"lat"`
	Lng              float64 `json:"lng"`
	Condition        string  `json:"condition"`
	Note             string  `json:"note"`
	PhotoTag         string  `json:"photoTag"`
	CreateWorkOrder  bool    `json:"createWorkOrder"`
	OfflineCreatedAt string  `json:"offlineCreatedAt"`
}

type t45MobileReportReq struct {
	ClientTxnID   string `json:"clientTxnId"`
	PlantID       uint   `json:"plantId"`
	Category      string `json:"category"`
	Severity      string `json:"severity"`
	Location      string `json:"location"`
	Description   string `json:"description"`
	PhotoSummary  string `json:"photoSummary"`
	AutoWorkOrder bool   `json:"autoWorkOrder"`
	ReportedAt    string `json:"reportedAt"`
}

type t45MobileOfflineSyncItem struct {
	Kind        string          `json:"kind"`
	ClientTxnID string          `json:"clientTxnId"`
	Payload     json.RawMessage `json:"payload"`
}

type t45MobileOfflineSyncResult struct {
	Index         int    `json:"index"`
	Kind          string `json:"kind"`
	ClientTxnID   string `json:"clientTxnId"`
	Status        string `json:"status"` // accepted|duplicate_skipped|failed
	ID            uint   `json:"id,omitempty"`
	WorkOrderCode string `json:"workOrderCode,omitempty"`
	Message       string `json:"message"`
}

type t45MobileErr struct {
	status int
	msg    string
}

func (e *t45MobileErr) Error() string { return e.msg }

func t45MobileNewErr(status int, msg string) *t45MobileErr {
	return &t45MobileErr{status: status, msg: msg}
}

func t45MobileClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t45MobileNextTxnID(prefix string) string {
	n := atomic.AddUint32(&t45MobileSeq, 1) % 100000
	return fmt.Sprintf("%s-%s-%05d", prefix, bizNow().Format("20060102150405"), n)
}

func t45MobileParseTimeOrNow(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return bizNow()
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return t.In(bizLoc)
		}
		if t, err := time.Parse(layout, s); err == nil {
			return t.In(bizLoc)
		}
	}
	return bizNow()
}

func t45MobileActor(c *gin.Context) (uint, string) {
	b := bizGet(c)
	if b != nil {
		name := strings.TrimSpace(b.User.Name)
		if name == "" {
			name = strings.TrimSpace(b.User.Username)
		}
		if name == "" {
			name = "外勤人员"
		}
		return b.User.ID, name
	}
	return 0, "外勤人员"
}

func t45MobilePlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t45MobilePlantName(db *gorm.DB, plantID uint) string {
	m := t45MobilePlantMap(db, []uint{plantID})
	return m[plantID]
}

func t45MobileWoCode() string {
	n := atomic.AddUint32(&t45MobileSeq, 1) % 1000
	return fmt.Sprintf("MWO%s%03d", bizNow().Format("060102150405"), n)
}

func t45MobileIsDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT45MobileOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&T45MobileCheckin{}, &T45MobileReport{}); err != nil {
			fmt.Println("t45mobile automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT45MobileDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t45-mobile", h.bizAudit(), h.bizLoad(), bizMenuGuard("work"))

	bizR(g, http.MethodGet, "/summary", "移动端外勤工作台汇总", h.t45MobileSummary)
	bizR(g, http.MethodGet, "/checkins", "查询移动巡检打卡记录", h.t45MobileCheckinList)
	bizR(g, http.MethodPost, "/checkin", "提交移动巡检定位扫码打卡", h.t45MobileCheckinCreate)
	bizR(g, http.MethodGet, "/reports", "查询一线隐患随手拍快报", h.t45MobileReportList)
	bizR(g, http.MethodPost, "/quick-report", "提交一线隐患故障随手拍快报", h.t45MobileReportCreate)
	bizR(g, http.MethodPost, "/offline-sync", "移动端离线队列批量幂等同步", h.t45MobileOfflineSync)
	bizR(g, http.MethodGet, "/device-scan/:code", "移动端设备二维码扫码直查", h.t45MobileDeviceScan)
	bizR(g, http.MethodPost, "/workorders/:id/quick-action", "移动端工单快捷接单与完工流转", h.t45MobileWorkOrderQuickAction)

	// T51-06 专项现场作业闭环（二供五步洗消 / 阀门保养 / 第三方旁站沉降签到 / 大坝巡测录数）
	needFieldWrite := bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit")
	bizR(g, http.MethodGet, "/field-targets", "查询移动端专项现场作业对象清单", h.t45MobFieldTargets)
	bizR(g, http.MethodPost, "/sec-clean", "移动端登记二供水箱五步洗消", needFieldWrite, h.t45MobSecCleanCreate)
	bizR(g, http.MethodPost, "/valve-exercise", "移动端登记管网阀门启闭保养", needFieldWrite, h.t45MobValveExercise)
	bizR(g, http.MethodPost, "/tp-checkin", "移动端登记第三方施工旁站沉降签到", needFieldWrite, h.t45MobTpCheckin)
	bizR(g, http.MethodPost, "/dam-reading", "移动端录入大坝人工巡测读数", needFieldWrite, h.t45MobDamReading)
}

// ---------------------------------------------------------------- 核心业务实现

func (h *H) t45MobileLoadFlashAlerts(sc *mw.Scope) []t45MobileFlashAlertView {
	out := make([]t45MobileFlashAlertView, 0)
	if h == nil || h.DB == nil {
		return out
	}
	rootPath := ""
	if sc != nil {
		rootPath = strings.TrimSpace(sc.RootPath)
	}

	// 优先检查 t41_hydro_flash_alerts（按接口契约兼容）
	if h.DB.Migrator().HasTable("t41_hydro_flash_alerts") {
		type rawFlash struct {
			ID                  uint       `gorm:"column:id"`
			AlertCode           string     `gorm:"column:alert_code"`
			OrgPath             string     `gorm:"column:org_path"`
			TownName            string     `gorm:"column:town_name"`
			VillageName         string     `gorm:"column:village_name"`
			RainfallMm          *float64   `gorm:"column:rainfall_mm"`
			WhoOrganize         string     `gorm:"column:who_organize"`
			WhoEvacuate         string     `gorm:"column:who_evacuate"`
			WhereToGo           string     `gorm:"column:where_to_go"`
			ResponseDeadlineMin *int       `gorm:"column:response_deadline_min"`
			Status              string     `gorm:"column:status"`
			IsTimeout           bool       `gorm:"column:is_timeout"`
			IssuedAt            *time.Time `gorm:"column:issued_at"`
		}
		var rows []rawFlash
		q := h.DB.Table("t41_hydro_flash_alerts").Where("status <> ?", "closed")
		if rootPath != "" {
			q = q.Where("org_path LIKE ? OR org_path = ''", rootPath+"%")
		}
		if err := q.Order("id desc").Limit(10).Find(&rows).Error; err == nil {
			for _, r := range rows {
				stName := t45MobileMountainStatusNames[r.Status]
				if stName == "" {
					stName = "待响应"
				}
				out = append(out, t45MobileFlashAlertView{
					ID:                  r.ID,
					AlertCode:           r.AlertCode,
					TownName:            r.TownName,
					VillageName:         r.VillageName,
					RainfallMm:          r.RainfallMm,
					WhoOrganize:         r.WhoOrganize,
					WhoEvacuate:         r.WhoEvacuate,
					WhereToGo:           r.WhereToGo,
					ResponseDeadlineMin: r.ResponseDeadlineMin,
					Status:              r.Status,
					StatusName:          stName,
					IsTimeout:           r.IsTimeout,
					IssuedAt:            r.IssuedAt,
					SourceTable:         "t41_hydro_flash_alerts",
				})
			}
			return out
		}
	}

	// 兼容现有山洪灾害“叫应”闭环台账 t41_hydro_mountain_alerts
	if h.DB.Migrator().HasTable("t41_hydro_mountain_alerts") {
		var rows []T41HydroMountainAlert
		q := h.DB.Model(&T41HydroMountainAlert{}).Where("status <> ?", "closed")
		if rootPath != "" {
			q = q.Where("org_path LIKE ? OR org_path = ''", rootPath+"%")
		}
		if err := q.Order("updated_at desc, id desc").Limit(10).Find(&rows).Error; err == nil {
			for _, r := range rows {
				rain := r.RainfallMm
				dl := r.ResponseDeadlineMin
				stName := t45MobileMountainStatusNames[r.Status]
				if stName == "" {
					stName = "待响应"
				}
				out = append(out, t45MobileFlashAlertView{
					ID:                  r.ID,
					AlertCode:           r.AlertCode,
					TownName:            r.TownName,
					VillageName:         r.VillageName,
					RainfallMm:          &rain,
					WhoOrganize:         r.WhoOrganize,
					WhoEvacuate:         r.WhoEvacuate,
					WhereToGo:           r.WhereToGo,
					ResponseDeadlineMin: &dl,
					Status:              r.Status,
					StatusName:          stName,
					IsTimeout:           r.IsTimeout,
					IssuedAt:            r.IssuedAt,
					SourceTable:         "t41_hydro_mountain_alerts",
				})
			}
		}
	}
	return out
}

func (h *H) t45MobileSummary(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	now := bizNow()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	sevenDaysAgo := now.AddDate(0, 0, -7)

	plants := make([]model.Plant, 0)
	plantNames := map[uint]string{}
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.Plant{}) {
		h.DB.Where("id IN ?", sc.PlantIDs).Order("id asc").Find(&plants)
		for _, p := range plants {
			n := strings.TrimSpace(p.ShortName)
			if n == "" {
				n = strings.TrimSpace(p.Name)
			}
			plantNames[p.ID] = n
		}
	}

	pendingWOs := make([]model.WorkOrder, 0)
	var pendingWOCount int64
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		q := h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ? AND status IN ?", sc.PlantIDs, []string{"pending", "processing"})
		q.Count(&pendingWOCount)
		q.Order("priority asc, id desc").Limit(30).Find(&pendingWOs)
		for i := range pendingWOs {
			pendingWOs[i].PlantName = plantNames[pendingWOs[i].PlantID]
		}
	}

	var todayCheckins int64
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&T45MobileCheckin{}) {
		h.DB.Model(&T45MobileCheckin{}).
			Where("plant_id IN ? AND synced_at >= ?", sc.PlantIDs, todayStart).
			Count(&todayCheckins)
	}

	var recentReports7d int64
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&T45MobileReport{}) {
		h.DB.Model(&T45MobileReport{}).
			Where("plant_id IN ? AND reported_at >= ?", sc.PlantIDs, sevenDaysAgo).
			Count(&recentReports7d)
	}

	alarms := make([]model.Alarm, 0)
	var alarmCount int64
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.Alarm{}) {
		q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "open")
		q.Count(&alarmCount)
		q.Order("level asc, id desc").Limit(10).Find(&alarms)
		for i := range alarms {
			alarms[i].PlantName = plantNames[alarms[i].PlantID]
		}
	}

	flashAlerts := h.t45MobileLoadFlashAlerts(sc)

	recDevices := make([]t45MobileRecommendedDevice, 0)
	if len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.Device{}) {
		var devs []model.Device
		h.DB.Where("plant_id IN ? AND code <> ''", sc.PlantIDs).
			Order("critical desc, id asc").Limit(6).Find(&devs)
		for _, d := range devs {
			recDevices = append(recDevices, t45MobileRecommendedDevice{
				ID:        d.ID,
				Code:      d.Code,
				Name:      d.Name,
				PlantID:   d.PlantID,
				PlantName: plantNames[d.PlantID],
				Category:  d.Category,
				Status:    d.Status,
				Health:    d.Health,
			})
		}
	}

	roleLabel := ""
	orgName := sc.Org.Name
	actorName := "外勤人员"
	username := ""
	if b != nil {
		roleLabel = bizLabelNames[b.Label]
		if strings.TrimSpace(b.User.Name) != "" {
			actorName = b.User.Name
		} else if strings.TrimSpace(b.User.Username) != "" {
			actorName = b.User.Username
		}
		username = b.User.Username
		if orgName == "" {
			orgName = b.Root.Name
		}
	}

	resp.OK(c, gin.H{
		"plants":                plants,
		"pendingWorkOrders":     pendingWOs,
		"pendingWorkOrderCount": pendingWOCount,
		"todayCheckins":         todayCheckins,
		"recentReports7d":       recentReports7d,
		"alarms":                alarms,
		"alarmCount":            alarmCount,
		"flashAlerts":           flashAlerts,
		"recommendedDevices":    recDevices,
		"actor": gin.H{
			"name":      actorName,
			"username":  username,
			"role":      sc.Role,
			"roleLabel": roleLabel,
			"orgName":   orgName,
		},
		"serverTime": now.Format(time.RFC3339),
	})
}

func (h *H) t45MobileCheckinList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45MobileCheckin{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45MobileCheckin{}).Where("plant_id IN ?", sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || pid == 0 {
			resp.Fail(c, http.StatusBadRequest, "plantId 格式不正确")
			return
		}
		if !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站巡检记录")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if cond := strings.TrimSpace(c.Query("condition")); cond != "" {
		if !t45MobileConditions[cond] {
			resp.Fail(c, http.StatusBadRequest, "condition 仅支持 normal 或 abnormal")
			return
		}
		q = q.Where("check_condition = ?", cond)
	}
	if code := strings.TrimSpace(c.Query("deviceCode")); code != "" {
		q = q.Where("device_code = ?", code)
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	if limit < 1 || limit > 100 {
		limit = 30
	}

	var total int64
	q.Count(&total)
	var list []T45MobileCheckin
	q.Order("synced_at desc, id desc").Limit(limit).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total})
}

func (h *H) t45MobileProcessCheckin(sc *mw.Scope, actorID uint, actorName string, req t45MobileCheckinReq, fromSync bool) (*T45MobileCheckin, bool, *t45MobileErr) {
	if req.PlantID == 0 {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "请选择巡检厂站")
	}
	if !bizHasPlant(sc, req.PlantID) {
		return nil, false, t45MobileNewErr(http.StatusForbidden, "无权操作该厂站巡检打卡")
	}

	deviceCode := t45MobileClip(req.DeviceCode, 64)
	pointLabel := t45MobileClip(req.PointLabel, 128)
	if deviceCode == "" && pointLabel == "" {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "请填写设备编码或巡检点位")
	}

	scanMode := strings.ToLower(strings.TrimSpace(req.ScanMode))
	if scanMode == "" {
		scanMode = "qr"
	}
	if !t45MobileScanModes[scanMode] {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "scanMode 仅支持 qr|nfc|gps")
	}

	cond := strings.ToLower(strings.TrimSpace(req.Condition))
	if !t45MobileConditions[cond] {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "condition 仅支持 normal 或 abnormal")
	}

	txnID := t45MobileClip(req.ClientTxnID, 64)
	if txnID == "" {
		if fromSync {
			return nil, false, t45MobileNewErr(http.StatusBadRequest, "离线同步条目缺少 clientTxnId")
		}
		txnID = t45MobileNextTxnID("MOB-CHK")
	}

	// 幂等去重预检查
	var existing T45MobileCheckin
	if err := h.DB.Where("client_txn_id = ?", txnID).Limit(1).Find(&existing).Error; err == nil && existing.ID > 0 {
		if !bizHasPlant(sc, existing.PlantID) {
			return nil, false, t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
		}
		return &existing, true, nil
	}

	plantName := t45MobilePlantName(h.DB, req.PlantID)
	deviceName := t45MobileClip(req.DeviceName, 128)
	if deviceName == "" && deviceCode != "" && h.DB.Migrator().HasTable(&model.Device{}) {
		var dev model.Device
		if err := h.DB.Where("code = ? AND plant_id = ?", deviceCode, req.PlantID).Limit(1).Find(&dev).Error; err == nil && dev.ID > 0 {
			deviceName = dev.Name
		}
	}
	if pointLabel == "" {
		if deviceName != "" {
			pointLabel = deviceName
		} else {
			pointLabel = deviceCode
		}
	}

	now := bizNow()
	offlineAt := t45MobileParseTimeOrNow(req.OfflineCreatedAt)
	note := t45MobileClip(req.Note, 512)
	photoTag := t45MobileClip(req.PhotoTag, 128)
	orgPath := h.bizPlantOrgPath(req.PlantID)

	var created T45MobileCheckin
	var dupSkipped bool
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var again T45MobileCheckin
		if e := tx.Where("client_txn_id = ?", txnID).Limit(1).Find(&again).Error; e == nil && again.ID > 0 {
			if !bizHasPlant(sc, again.PlantID) {
				return t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
			}
			created = again
			dupSkipped = true
			return nil
		}

		var woID uint
		var woCode string
		if cond == "abnormal" && req.CreateWorkOrder {
			if !tx.Migrator().HasTable(&model.WorkOrder{}) {
				return t45MobileNewErr(http.StatusInternalServerError, "工单表不可用，无法自动建单")
			}
			target := pointLabel
			if deviceCode != "" {
				target = fmt.Sprintf("%s（%s）", pointLabel, deviceCode)
			}
			title := t45MobileClip("移动巡检异常："+target, 250)
			content := fmt.Sprintf("外勤打卡发现异常（模式：%s，坐标：%.6f, %.6f）。说明：%s", scanMode, req.Lat, req.Lng, note)
			due := now.Add(12 * time.Hour)
			wo := model.WorkOrder{
				Code:     t45MobileWoCode(),
				PlantID:  req.PlantID,
				OrgPath:  orgPath,
				Type:     "维修",
				Title:    title,
				Content:  content,
				Priority: 2,
				Status:   "pending",
				Assignee: actorName,
				Creator:  actorName,
				DueAt:    &due,
			}
			if e := tx.Create(&wo).Error; e != nil {
				return e
			}
			woID = wo.ID
			woCode = wo.Code
			if tx.Migrator().HasTable(&BizWoLog{}) {
				_ = tx.Create(&BizWoLog{
					WorkOrderID: wo.ID,
					PlantID:     wo.PlantID,
					WoCode:      wo.Code,
					WoTitle:     wo.Title,
					Action:      "towo",
					FromStatus:  "",
					ToStatus:    "pending",
					ActorID:     actorID,
					Actor:       actorName,
					Opinion:     "移动端巡检异常自动转工单（流水号：" + txnID + "）",
				}).Error
			}
		}

		rec := T45MobileCheckin{
			ClientTxnID:      txnID,
			PlantID:          req.PlantID,
			DeviceCode:       deviceCode,
			DeviceName:       deviceName,
			PointLabel:       pointLabel,
			ScanMode:         scanMode,
			Lat:              req.Lat,
			Lng:              req.Lng,
			Condition:        cond,
			Note:             note,
			PhotoTag:         photoTag,
			WorkOrderID:      woID,
			WorkOrderCode:    woCode,
			OfflineCreatedAt: offlineAt,
			SyncedAt:         now,
			Operator:         actorName,
			PlantName:        plantName,
		}
		if e := tx.Create(&rec).Error; e != nil {
			if t45MobileIsDuplicateErr(e) {
				var race T45MobileCheckin
				if fe := tx.Where("client_txn_id = ?", txnID).Limit(1).Find(&race).Error; fe == nil && race.ID > 0 {
					if !bizHasPlant(sc, race.PlantID) {
						return t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
					}
					created = race
					dupSkipped = true
					return nil
				}
			}
			return e
		}
		created = rec
		return nil
	})
	if err != nil {
		if me, ok := err.(*t45MobileErr); ok {
			return nil, false, me
		}
		return nil, false, t45MobileNewErr(http.StatusInternalServerError, "保存巡检打卡失败："+err.Error())
	}
	return &created, dupSkipped, nil
}

func (h *H) t45MobileCheckinCreate(c *gin.Context) {
	sc := mw.Get(c)
	actorID, actorName := t45MobileActor(c)
	var req t45MobileCheckinReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	rec, dup, merr := h.t45MobileProcessCheckin(sc, actorID, actorName, req, false)
	if merr != nil {
		resp.Fail(c, merr.status, merr.msg)
		return
	}
	resp.OK(c, gin.H{
		"checkin":          rec,
		"duplicateSkipped": dup,
		"workOrderId":      rec.WorkOrderID,
		"workOrderCode":    rec.WorkOrderCode,
	})
}

func (h *H) t45MobileReportList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45MobileReport{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45MobileReport{}).Where("plant_id IN ?", sc.PlantIDs)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || pid == 0 {
			resp.Fail(c, http.StatusBadRequest, "plantId 格式不正确")
			return
		}
		if !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站快报记录")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if sev := strings.TrimSpace(c.Query("severity")); sev != "" {
		q = q.Where("severity = ?", sev)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	if limit < 1 || limit > 100 {
		limit = 30
	}

	var total int64
	q.Count(&total)
	var list []T45MobileReport
	q.Order("reported_at desc, id desc").Limit(limit).Find(&list)
	pnames := t45MobilePlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pnames[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": total})
}

func (h *H) t45MobileProcessReport(sc *mw.Scope, actorID uint, actorName string, req t45MobileReportReq, fromSync bool) (*T45MobileReport, bool, *t45MobileErr) {
	if req.PlantID == 0 {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "请选择上报厂站")
	}
	if !bizHasPlant(sc, req.PlantID) {
		return nil, false, t45MobileNewErr(http.StatusForbidden, "无权在该厂站提交隐患快报")
	}

	cat := strings.TrimSpace(req.Category)
	if !t45MobileReportCategories[cat] {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "隐患类别仅支持：设备故障|管网漏损|水质异常|安全隐患|防汛险情")
	}

	sev := strings.ToLower(strings.TrimSpace(req.Severity))
	if sev == "" {
		sev = "normal"
	}
	if !t45MobileSeverities[sev] {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "severity 仅支持 urgent 或 normal")
	}

	location := t45MobileClip(req.Location, 128)
	desc := t45MobileClip(req.Description, 512)
	if location == "" || desc == "" {
		return nil, false, t45MobileNewErr(http.StatusBadRequest, "隐患位置与问题描述均不能为空")
	}

	txnID := t45MobileClip(req.ClientTxnID, 64)
	if txnID == "" {
		if fromSync {
			return nil, false, t45MobileNewErr(http.StatusBadRequest, "离线同步条目缺少 clientTxnId")
		}
		txnID = t45MobileNextTxnID("MOB-RPT")
	}

	// 幂等去重预检查
	var existing T45MobileReport
	if err := h.DB.Where("client_txn_id = ?", txnID).Limit(1).Find(&existing).Error; err == nil && existing.ID > 0 {
		if !bizHasPlant(sc, existing.PlantID) {
			return nil, false, t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
		}
		existing.PlantName = t45MobilePlantName(h.DB, existing.PlantID)
		return &existing, true, nil
	}

	photoSummary := t45MobileClip(req.PhotoSummary, 255)
	reportedAt := t45MobileParseTimeOrNow(req.ReportedAt)
	now := bizNow()
	orgPath := h.bizPlantOrgPath(req.PlantID)

	var created T45MobileReport
	var dupSkipped bool
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var again T45MobileReport
		if e := tx.Where("client_txn_id = ?", txnID).Limit(1).Find(&again).Error; e == nil && again.ID > 0 {
			if !bizHasPlant(sc, again.PlantID) {
				return t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
			}
			created = again
			dupSkipped = true
			return nil
		}

		var woID uint
		var woCode string
		status := "submitted"
		if req.AutoWorkOrder {
			if !tx.Migrator().HasTable(&model.WorkOrder{}) {
				return t45MobileNewErr(http.StatusInternalServerError, "工单表不可用，无法自动建单")
			}
			woType := t45MobileReportWoType[cat]
			if woType == "" {
				woType = "维修"
			}
			prio := 2
			due := now.Add(24 * time.Hour)
			if sev == "urgent" {
				prio = 1
				due = now.Add(4 * time.Hour)
			}
			title := t45MobileClip(fmt.Sprintf("随手拍快报[%s]：%s", cat, location), 250)
			content := fmt.Sprintf("隐患等级：%s；位置：%s；描述：%s；影像备注：%s", sev, location, desc, photoSummary)
			wo := model.WorkOrder{
				Code:     t45MobileWoCode(),
				PlantID:  req.PlantID,
				OrgPath:  orgPath,
				Type:     woType,
				Title:    title,
				Content:  content,
				Priority: prio,
				Status:   "pending",
				Assignee: actorName,
				Creator:  actorName,
				DueAt:    &due,
			}
			if e := tx.Create(&wo).Error; e != nil {
				return e
			}
			woID = wo.ID
			woCode = wo.Code
			status = "dispatched"
			if tx.Migrator().HasTable(&BizWoLog{}) {
				_ = tx.Create(&BizWoLog{
					WorkOrderID: wo.ID,
					PlantID:     wo.PlantID,
					WoCode:      wo.Code,
					WoTitle:     wo.Title,
					Action:      "create",
					FromStatus:  "",
					ToStatus:    "pending",
					ActorID:     actorID,
					Actor:       actorName,
					Opinion:     "移动端随手拍快报自动派单（流水号：" + txnID + "）",
				}).Error
			}
		}

		rec := T45MobileReport{
			ClientTxnID:   txnID,
			PlantID:       req.PlantID,
			Category:      cat,
			Severity:      sev,
			Location:      location,
			Description:   desc,
			PhotoSummary:  photoSummary,
			AutoWorkOrder: req.AutoWorkOrder,
			WorkOrderID:   woID,
			WorkOrderCode: woCode,
			Status:        status,
			Reporter:      actorName,
			ReportedAt:    reportedAt,
		}
		if e := tx.Create(&rec).Error; e != nil {
			if t45MobileIsDuplicateErr(e) {
				var race T45MobileReport
				if fe := tx.Where("client_txn_id = ?", txnID).Limit(1).Find(&race).Error; fe == nil && race.ID > 0 {
					if !bizHasPlant(sc, race.PlantID) {
						return t45MobileNewErr(http.StatusForbidden, "clientTxnId 已被其他厂站占用")
					}
					created = race
					dupSkipped = true
					return nil
				}
			}
			return e
		}
		created = rec
		return nil
	})
	if err != nil {
		if me, ok := err.(*t45MobileErr); ok {
			return nil, false, me
		}
		return nil, false, t45MobileNewErr(http.StatusInternalServerError, "保存随手拍快报失败："+err.Error())
	}
	created.PlantName = t45MobilePlantName(h.DB, created.PlantID)
	return &created, dupSkipped, nil
}

func (h *H) t45MobileReportCreate(c *gin.Context) {
	sc := mw.Get(c)
	actorID, actorName := t45MobileActor(c)
	var req t45MobileReportReq
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	rec, dup, merr := h.t45MobileProcessReport(sc, actorID, actorName, req, false)
	if merr != nil {
		resp.Fail(c, merr.status, merr.msg)
		return
	}
	resp.OK(c, gin.H{
		"report":           rec,
		"duplicateSkipped": dup,
		"workOrderId":      rec.WorkOrderID,
		"workOrderCode":    rec.WorkOrderCode,
	})
}

func (h *H) t45MobileOfflineSync(c *gin.Context) {
	sc := mw.Get(c)
	actorID, actorName := t45MobileActor(c)
	var body struct {
		Items []t45MobileOfflineSyncItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		resp.Fail(c, http.StatusBadRequest, "离线同步请求体格式不正确")
		return
	}
	if len(body.Items) == 0 {
		resp.Fail(c, http.StatusBadRequest, "离线队列 items 不能为空")
		return
	}
	if len(body.Items) > 100 {
		resp.Fail(c, http.StatusBadRequest, "单次最多同步 100 条离线记录")
		return
	}

	results := make([]t45MobileOfflineSyncResult, 0, len(body.Items))
	accepted := 0
	duplicateSkipped := 0
	failed := 0

	for i, item := range body.Items {
		kind := strings.ToLower(strings.TrimSpace(item.Kind))
		txnID := t45MobileClip(item.ClientTxnID, 64)

		switch kind {
		case "checkin":
			var req t45MobileCheckinReq
			if err := json.Unmarshal(item.Payload, &req); err != nil {
				failed++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: txnID, Status: "failed",
					Message: "打卡载荷 JSON 解析失败",
				})
				continue
			}
			if txnID != "" {
				req.ClientTxnID = txnID
			} else {
				txnID = t45MobileClip(req.ClientTxnID, 64)
			}
			rec, dup, merr := h.t45MobileProcessCheckin(sc, actorID, actorName, req, true)
			if merr != nil {
				failed++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: txnID, Status: "failed",
					Message: merr.msg,
				})
				continue
			}
			if dup {
				duplicateSkipped++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: rec.ClientTxnID, Status: "duplicate_skipped",
					ID: rec.ID, WorkOrderCode: rec.WorkOrderCode,
					Message: "重复流水号已幂等跳过",
				})
			} else {
				accepted++
				msg := "打卡记录已同步入库"
				if rec.WorkOrderCode != "" {
					msg = "打卡已同步并自动派单 " + rec.WorkOrderCode
				}
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: rec.ClientTxnID, Status: "accepted",
					ID: rec.ID, WorkOrderCode: rec.WorkOrderCode,
					Message: msg,
				})
			}

		case "report":
			var req t45MobileReportReq
			if err := json.Unmarshal(item.Payload, &req); err != nil {
				failed++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: txnID, Status: "failed",
					Message: "快报载荷 JSON 解析失败",
				})
				continue
			}
			if txnID != "" {
				req.ClientTxnID = txnID
			} else {
				txnID = t45MobileClip(req.ClientTxnID, 64)
			}
			rec, dup, merr := h.t45MobileProcessReport(sc, actorID, actorName, req, true)
			if merr != nil {
				failed++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: txnID, Status: "failed",
					Message: merr.msg,
				})
				continue
			}
			if dup {
				duplicateSkipped++
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: rec.ClientTxnID, Status: "duplicate_skipped",
					ID: rec.ID, WorkOrderCode: rec.WorkOrderCode,
					Message: "重复流水号已幂等跳过",
				})
			} else {
				accepted++
				msg := "随手拍快报已同步入库"
				if rec.WorkOrderCode != "" {
					msg = "快报已同步并自动派单 " + rec.WorkOrderCode
				}
				results = append(results, t45MobileOfflineSyncResult{
					Index: i, Kind: kind, ClientTxnID: rec.ClientTxnID, Status: "accepted",
					ID: rec.ID, WorkOrderCode: rec.WorkOrderCode,
					Message: msg,
				})
			}

		default:
			failed++
			results = append(results, t45MobileOfflineSyncResult{
				Index: i, Kind: kind, ClientTxnID: txnID, Status: "failed",
				Message: "未知条目类型，仅支持 checkin 或 report",
			})
		}
	}

	resp.OK(c, gin.H{
		"accepted":         accepted,
		"duplicateSkipped": duplicateSkipped,
		"failed":           failed,
		"results":          results,
	})
}

func (h *H) t45MobileDeviceScan(c *gin.Context) {
	sc := mw.Get(c)
	code := strings.TrimSpace(c.Param("code"))
	if code == "" {
		resp.Fail(c, http.StatusBadRequest, "设备编码不能为空")
		return
	}
	if !h.DB.Migrator().HasTable(&model.Device{}) {
		resp.Fail(c, http.StatusNotFound, "设备档案库暂不可用")
		return
	}

	var dev model.Device
	if err := h.DB.Where("code = ?", code).Limit(1).Find(&dev).Error; err != nil || dev.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到设备编码："+code)
		return
	}
	if !bizHasPlant(sc, dev.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站设备档案")
		return
	}

	plantName := t45MobilePlantName(h.DB, dev.PlantID)

	checkins := make([]T45MobileCheckin, 0)
	if h.DB.Migrator().HasTable(&T45MobileCheckin{}) {
		h.DB.Where("plant_id = ? AND device_code = ?", dev.PlantID, dev.Code).
			Order("synced_at desc, id desc").Limit(5).Find(&checkins)
	}

	workOrders := make([]model.WorkOrder, 0)
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		q := h.DB.Where("plant_id = ?", dev.PlantID)
		likeCode := "%" + dev.Code + "%"
		if strings.TrimSpace(dev.Name) != "" {
			likeName := "%" + strings.TrimSpace(dev.Name) + "%"
			q = q.Where("title LIKE ? OR content LIKE ? OR title LIKE ? OR content LIKE ?", likeCode, likeCode, likeName, likeName)
		} else {
			q = q.Where("title LIKE ? OR content LIKE ?", likeCode, likeCode)
		}
		q.Order("id desc").Limit(5).Find(&workOrders)
		for i := range workOrders {
			workOrders[i].PlantName = plantName
		}
	}

	resp.OK(c, gin.H{
		"device":            dev,
		"plantName":         plantName,
		"recentCheckins":    checkins,
		"relatedWorkOrders": workOrders,
	})
}

func (h *H) t45MobileWorkOrderQuickAction(c *gin.Context) {
	sc := mw.Get(c)
	actorID, actorName := t45MobileActor(c)

	idVal, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || idVal == 0 {
		resp.Fail(c, http.StatusBadRequest, "工单 ID 格式不正确")
		return
	}

	var req struct {
		Action string `json:"action"`
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	remark := t45MobileClip(req.Remark, 500)
	var expectStatus, nextStatus, logAction, defaultOpinion string
	switch action {
	case "accept":
		expectStatus = "pending"
		nextStatus = "processing"
		logAction = "accept"
		defaultOpinion = "移动端一键接单处置"
	case "finish":
		if remark == "" {
			resp.Fail(c, http.StatusBadRequest, "完工提交审核必须填写处置说明")
			return
		}
		expectStatus = "processing"
		nextStatus = "review"
		logAction = "submit"
		defaultOpinion = remark
	default:
		resp.Fail(c, http.StatusBadRequest, "action 仅支持 accept 或 finish")
		return
	}
	if remark == "" {
		remark = defaultOpinion
	}

	var wo model.WorkOrder
	if err := h.DB.Limit(1).Find(&wo, uint(idVal)).Error; err != nil || wo.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工单不存在")
		return
	}
	if !bizHasPlant(sc, wo.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站工单")
		return
	}
	if wo.Status != expectStatus {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("非法状态流转：动作 %s 需要状态 %s，当前状态为 %s", action, expectStatus, wo.Status))
		return
	}

	fromStatus := wo.Status
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"status": nextStatus,
		}
		if action == "accept" && strings.TrimSpace(wo.Assignee) == "" {
			updates["assignee"] = actorName
		}
		res := tx.Model(&model.WorkOrder{}).
			Where("id = ? AND status = ?", wo.ID, expectStatus).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t45MobileNewErr(http.StatusBadRequest, "工单状态已变更，请刷新后重试")
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			_ = tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     wo.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      logAction,
				FromStatus:  fromStatus,
				ToStatus:    nextStatus,
				ActorID:     actorID,
				Actor:       actorName,
				Opinion:     remark,
			}).Error
		}
		return nil
	})
	if err != nil {
		if me, ok := err.(*t45MobileErr); ok {
			resp.Fail(c, me.status, me.msg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "更新工单状态失败："+err.Error())
		return
	}

	h.DB.Limit(1).Find(&wo, wo.ID)
	wo.PlantName = t45MobilePlantName(h.DB, wo.PlantID)
	resp.OK(c, gin.H{
		"workOrder":  wo,
		"action":     action,
		"fromStatus": fromStatus,
		"toStatus":   nextStatus,
	})
}

// ---------------------------------------------------------------- T51-06 专项现场作业闭环（二供洗消/阀门保养/旁站签到/大坝巡测）

var (
	t45MobWellConds = map[string]string{
		"good":    "完好正常",
		"silted":  "井室淤积",
		"flooded": "井室积水",
		"stuck":   "锈死卡涩",
	}
	t45MobSecSoakClMin      = 50.0
	t45MobSecSoakMinMinutes = 30
	t45MobSecRinseTurbMax   = 1.0
	t45MobSecRinseClMin     = 0.3
	t45MobSecRinseClMax     = 2.0
	t45MobSecCleanCycleDays = 180
)

func t45MobRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t45MobNextCode(prefix string) string {
	n := atomic.AddUint32(&t45MobileSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t45MobParseDateOrToday(raw string) (time.Time, string) {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 {
		if t, err := time.ParseInLocation("2006-01-02", s[:10], bizLoc); err == nil {
			return t, t.Format("2006-01-02")
		}
	}
	now := bizNow()
	return now, now.Format("2006-01-02")
}

func (h *H) t45MobFieldTargets(c *gin.Context) {
	sc := mw.Get(c)
	secRooms := make([]T50SecPumpHandover, 0)
	valves := make([]T50PipeValve, 0)
	tpSites := make([]T48DrainThirdPartyProt, 0)
	damPoints := make([]T50DamMonitorPoint, 0)

	if len(sc.PlantIDs) > 0 && h != nil && h.DB != nil {
		pnames := t45MobilePlantMap(h.DB, sc.PlantIDs)

		if h.DB.Migrator().HasTable("t50_sec_pump_handovers") {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id asc").Limit(100).Find(&secRooms)
			for i := range secRooms {
				secRooms[i].PlantName = pnames[secRooms[i].PlantID]
			}
		}
		if h.DB.Migrator().HasTable("t50_pipe_valves") {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id asc").Limit(100).Find(&valves)
			for i := range valves {
				valves[i].PlantName = pnames[valves[i].PlantID]
				valves[i].WellCondName = t45MobWellConds[valves[i].WellCondition]
			}
		}
		if h.DB.Migrator().HasTable("t48_drain_third_party_prots") {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id desc").Limit(100).Find(&tpSites)
			for i := range tpSites {
				tpSites[i].PlantName = pnames[tpSites[i].PlantID]
			}
		}
		if h.DB.Migrator().HasTable("t50_dam_monitor_points") {
			h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id asc").Limit(100).Find(&damPoints)
			for i := range damPoints {
				damPoints[i].PlantName = pnames[damPoints[i].PlantID]
			}
		}
	}

	resp.OK(c, gin.H{
		"secRooms":  secRooms,
		"valves":    valves,
		"tpSites":   tpSites,
		"damPoints": damPoints,
	})
}

func (h *H) t45MobSecCleanCreate(c *gin.Context) {
	if !h.DB.Migrator().HasTable("t50_sec_pump_handovers") || !h.DB.Migrator().HasTable("t50_sec_clean_records") {
		resp.Fail(c, http.StatusServiceUnavailable, "二供洗消台账表尚未初始化")
		return
	}
	var req struct {
		RoomID            uint    `json:"roomId"`
		CleanDate         string  `json:"cleanDate"`
		DrainConfirmed    bool    `json:"drainConfirmed"`
		ScrubConfirmed    bool    `json:"scrubConfirmed"`
		SoakClMgL         float64 `json:"soakClMgL"`
		SoakMinutes       int     `json:"soakMinutes"`
		RinseTurbidityNtu float64 `json:"rinseTurbidityNtu"`
		RinseClMgL        float64 `json:"rinseClMgL"`
		ColiformPass      bool    `json:"coliformPass"`
		LabReportNo       string  `json:"labReportNo"`
		ExecutorName      string  `json:"executorName"`
		VerifierName      string  `json:"verifierName"`
		Note              string  `json:"note"`
		PhotoRef          string  `json:"photoRef"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "洗消参数格式不正确")
		return
	}
	if req.RoomID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择二供泵房")
		return
	}

	sc := mw.Get(c)
	_, actorName := t45MobileActor(c)

	var room T50SecPumpHandover
	if err := h.DB.Limit(1).Find(&room, req.RoomID).Error; err != nil || room.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该二供泵房")
		return
	}
	if !bizHasPlant(sc, room.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站二供泵房")
		return
	}

	cleanTime, cleanDate := t45MobParseDateOrToday(req.CleanDate)
	var reasons []string
	if !req.DrainConfirmed {
		reasons = append(reasons, "未确认水箱彻底放空")
	}
	if !req.ScrubConfirmed {
		reasons = append(reasons, "未确认内壁机械刷洗")
	}
	if req.SoakClMgL < t45MobSecSoakClMin {
		reasons = append(reasons, fmt.Sprintf("消毒液浓度 %.1f mg/L 低于 %.0f mg/L", req.SoakClMgL, t45MobSecSoakClMin))
	}
	if req.SoakMinutes < t45MobSecSoakMinMinutes {
		reasons = append(reasons, fmt.Sprintf("消毒浸泡时长 %d 分钟不足 %d 分钟", req.SoakMinutes, t45MobSecSoakMinMinutes))
	}
	if req.RinseTurbidityNtu > t45MobSecRinseTurbMax {
		reasons = append(reasons, fmt.Sprintf("冲洗后浊度 %.2f NTU 高于 %.1f NTU", req.RinseTurbidityNtu, t45MobSecRinseTurbMax))
	}
	if req.RinseClMgL < t45MobSecRinseClMin || req.RinseClMgL > t45MobSecRinseClMax {
		reasons = append(reasons, fmt.Sprintf("冲洗后游离氯 %.2f mg/L 超出 %.1f~%.1f mg/L", req.RinseClMgL, t45MobSecRinseClMin, t45MobSecRinseClMax))
	}
	if !req.ColiformPass {
		reasons = append(reasons, "总大肠菌群复检未通过")
	}
	qualified := len(reasons) == 0
	status := "failed"
	if qualified {
		status = "qualified"
	}

	execName := t45MobileClip(req.ExecutorName, 64)
	if execName == "" {
		execName = actorName
	}
	noteText := t45MobileClip(req.Note, 400)
	if ref := t45MobileClip(req.PhotoRef, 100); ref != "" {
		if noteText != "" {
			noteText += " | 影像留证：" + ref
		} else {
			noteText = "影像留证：" + ref
		}
	}

	var rec T50SecCleanRecord
	nextDue := room.NextCleanDueDate
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		rec = T50SecCleanRecord{
			CleanCode:         t45MobNextCode("MQX"),
			PlantID:           room.PlantID,
			RoomID:            room.ID,
			RoomCode:          room.RoomCode,
			CleanDate:         cleanDate,
			DrainConfirmed:    req.DrainConfirmed,
			ScrubConfirmed:    req.ScrubConfirmed,
			SoakClMgL:         t45MobRound(req.SoakClMgL, 1),
			SoakMinutes:       req.SoakMinutes,
			RinseTurbidityNtu: t45MobRound(req.RinseTurbidityNtu, 2),
			RinseClMgL:        t45MobRound(req.RinseClMgL, 2),
			ColiformPass:      req.ColiformPass,
			LabReportNo:       t45MobileClip(req.LabReportNo, 64),
			CleanStatus:       status,
			ExecutorName:      execName,
			VerifierName:      t45MobileClip(req.VerifierName, 64),
			Note:              t45MobileClip(noteText, 512),
		}
		if e := tx.Create(&rec).Error; e != nil {
			return e
		}
		if qualified {
			nextDue = cleanTime.AddDate(0, 0, t45MobSecCleanCycleDays).Format("2006-01-02")
			if e := tx.Model(&room).Updates(map[string]any{
				"last_clean_date":     cleanDate,
				"next_clean_due_date": nextDue,
			}).Error; e != nil {
				return e
			}
			room.LastCleanDate = cleanDate
			room.NextCleanDueDate = nextDue
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "写入二供洗消记录失败："+err.Error())
		return
	}

	resp.OK(c, gin.H{
		"record":           rec,
		"room":             room,
		"qualified":        qualified,
		"failReasons":      reasons,
		"nextCleanDueDate": nextDue,
	})
}

func (h *H) t45MobValveExercise(c *gin.Context) {
	if !h.DB.Migrator().HasTable("t50_pipe_valves") {
		resp.Fail(c, http.StatusServiceUnavailable, "管网阀门台账表尚未初始化")
		return
	}
	var req struct {
		ValveID       uint   `json:"valveId"`
		CurrentTurns  *int   `json:"currentTurns"`
		WellCondition string `json:"wellCondition"`
		ExerciseDate  string `json:"exerciseDate"`
		Note          string `json:"note"`
		PhotoRef      string `json:"photoRef"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "阀门保养参数格式不正确")
		return
	}
	if req.ValveID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择目标管网阀门")
		return
	}
	if req.CurrentTurns == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写阀门实测启闭圈数")
		return
	}

	sc := mw.Get(c)
	var row T50PipeValve
	if err := h.DB.Limit(1).Find(&row, req.ValveID).Error; err != nil || row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该阀门档案")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站阀门")
		return
	}

	turns := *req.CurrentTurns
	if turns < 0 || (row.FullTurns > 0 && turns > row.FullTurns) {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("实测圈数 %d 越界，须在 0 ~ %d 之间", turns, row.FullTurns))
		return
	}
	cond := strings.TrimSpace(req.WellCondition)
	if cond == "" {
		cond = row.WellCondition
	}
	if _, ok := t45MobWellConds[cond]; !ok {
		resp.Fail(c, http.StatusBadRequest, "井室状态仅支持 good|silted|flooded|stuck")
		return
	}
	_, exDate := t45MobParseDateOrToday(req.ExerciseDate)
	openPct := 0.0
	if row.FullTurns > 0 {
		openPct = t45MobRound(float64(turns)*100.0/float64(row.FullTurns), 1)
	}

	noteText := t45MobileClip(req.Note, 400)
	if ref := t45MobileClip(req.PhotoRef, 100); ref != "" {
		if noteText != "" {
			noteText += " | 影像留证：" + ref
		} else {
			noteText = "影像留证：" + ref
		}
	}

	updates := map[string]any{
		"current_turns":      turns,
		"open_pct":           openPct,
		"well_condition":     cond,
		"last_exercise_date": exDate,
	}
	if noteText != "" {
		updates["note"] = t45MobileClip(noteText, 512)
	}
	if err := h.DB.Model(&row).Updates(updates).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新阀门保养状态失败："+err.Error())
		return
	}
	row.CurrentTurns = turns
	row.OpenPct = openPct
	row.WellCondition = cond
	row.WellCondName = t45MobWellConds[cond]
	row.LastExerciseDate = exDate
	if noteText != "" {
		row.Note = t45MobileClip(noteText, 512)
	}
	row.PlantName = t45MobilePlantName(h.DB, row.PlantID)
	resp.OK(c, gin.H{"valve": row})
}

func (h *H) t45MobTpCheckin(c *gin.Context) {
	if !h.DB.Migrator().HasTable("t48_drain_third_party_prots") || !h.DB.Migrator().HasTable("t49_drain_tp_checkins") {
		resp.Fail(c, http.StatusServiceUnavailable, "第三方施工保护台账表尚未初始化")
		return
	}
	var req struct {
		ProtID         uint     `json:"protId"`
		GuardianName   string   `json:"guardianName"`
		CheckinDate    string   `json:"checkinDate"`
		SettlementMm   *float64 `json:"settlementMm"`
		PipeIntact     *bool    `json:"pipeIntact"`
		PhotoVoucherNo string   `json:"photoVoucherNo"`
		FindingNote    string   `json:"findingNote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "旁站签到参数格式不正确")
		return
	}
	if req.ProtID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择第三方施工保护点")
		return
	}
	if req.SettlementMm != nil && *req.SettlementMm < 0 {
		resp.Fail(c, http.StatusBadRequest, "实测管线沉降值不能为负数")
		return
	}

	sc := mw.Get(c)
	_, actorName := t45MobileActor(c)

	var site T48DrainThirdPartyProt
	if err := h.DB.Limit(1).Find(&site, req.ProtID).Error; err != nil || site.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该第三方施工保护点")
		return
	}
	if !bizHasPlant(sc, site.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站第三方施工保护点")
		return
	}
	if site.Stage == "accepted" || site.Stage == "suspended" {
		resp.Fail(c, http.StatusBadRequest, "已验收归档或已停工的施工单不允许继续签到")
		return
	}

	guardian := t45MobileClip(req.GuardianName, 64)
	if guardian == "" {
		guardian = site.GuardianName
	}
	if guardian == "" {
		guardian = actorName
	}
	checkinDate := t45MobileClip(req.CheckinDate, 20)
	if checkinDate == "" {
		checkinDate = bizNow().Format("2006-01-02 15:04")
	}
	pipeIntact := true
	if req.PipeIntact != nil {
		pipeIntact = *req.PipeIntact
	}
	settlement := site.SettlementMm
	if req.SettlementMm != nil {
		settlement = t45MobRound(*req.SettlementMm, 2)
	}
	overLimit := settlement > 20.0
	finding := t45MobileClip(req.FindingNote, 512)

	logRow := T49DrainTpCheckin{
		LogCode:        t45MobNextCode("MTPL"),
		PlantID:        site.PlantID,
		ProtID:         site.ID,
		ProtCode:       site.ProtCode,
		CheckinDate:    checkinDate,
		GuardianName:   guardian,
		SettlementMm:   settlement,
		PipeIntact:     pipeIntact,
		PhotoVoucherNo: t45MobileClip(req.PhotoVoucherNo, 64),
		FindingNote:    finding,
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&logRow).Error; e != nil {
			return e
		}
		newCount := site.CheckinCount + 1
		updates := map[string]any{
			"checkin_count": newCount,
			"guardian_name": guardian,
		}
		if req.SettlementMm != nil {
			updates["settlement_mm"] = settlement
		}
		if finding != "" {
			updates["remark_note"] = finding
		}
		if e := tx.Model(&site).Updates(updates).Error; e != nil {
			return e
		}
		site.CheckinCount = newCount
		site.GuardianName = guardian
		if req.SettlementMm != nil {
			site.SettlementMm = settlement
		}
		if finding != "" {
			site.Note = finding
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存旁站沉降签到失败："+err.Error())
		return
	}

	site.PlantName = t45MobilePlantName(h.DB, site.PlantID)
	resp.OK(c, gin.H{
		"checkin":   logRow,
		"site":      site,
		"overLimit": overLimit,
	})
}

func (h *H) t45MobDamReading(c *gin.Context) {
	if !h.DB.Migrator().HasTable("t50_dam_monitor_points") || !h.DB.Migrator().HasTable("t50_dam_readings") {
		resp.Fail(c, http.StatusServiceUnavailable, "大坝监测台账表尚未初始化")
		return
	}
	var req struct {
		PointID          uint     `json:"pointId"`
		SampleTime       string   `json:"sampleTime"`
		ReservoirLevelM  float64  `json:"reservoirLevelM"`
		FloodLimitLevelM float64  `json:"floodLimitLevelM"`
		MeasuredValue    *float64 `json:"measuredValue"`
		ObserverName     string   `json:"observerName"`
		Remark           string   `json:"remark"`
		PhotoRef         string   `json:"photoRef"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "大坝巡测参数格式不正确")
		return
	}
	if req.PointID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择大坝监测测点")
		return
	}
	if req.MeasuredValue == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写实测读数数值")
		return
	}
	if req.ReservoirLevelM < 0 {
		resp.Fail(c, http.StatusBadRequest, "同期库水位不能为负数")
		return
	}

	sc := mw.Get(c)
	_, actorName := t45MobileActor(c)

	var pt T50DamMonitorPoint
	if err := h.DB.Limit(1).Find(&pt, req.PointID).Error; err != nil || pt.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该大坝监测测点")
		return
	}
	if !bizHasPlant(sc, pt.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站大坝测点")
		return
	}

	measured := t45MobRound(*req.MeasuredValue, 2)
	sampleTime := t45MobileClip(req.SampleTime, 32)
	if sampleTime == "" {
		sampleTime = bizNow().Format("2006-01-02 15:04")
	}
	observer := t45MobileClip(req.ObserverName, 64)
	if observer == "" {
		observer = actorName
	}

	safetyStatus := "normal"
	if measured >= pt.AlertUpper {
		safetyStatus = "danger"
	} else if measured > pt.NormalUpper {
		safetyStatus = "attention"
	}
	uplift := 0.0
	if pt.SensorType == "piezometer" && req.ReservoirLevelM > 0 {
		hydro := math.Max(req.ReservoirLevelM*9.81, 1.0)
		u := measured / hydro
		if u < 0 {
			u = 0
		} else if u > 1.5 {
			u = 1.5
		}
		uplift = t45MobRound(u, 4)
	}
	overFlood := req.FloodLimitLevelM > 0 && req.ReservoirLevelM > req.FloodLimitLevelM

	remarkText := t45MobileClip(req.Remark, 400)
	if ref := t45MobileClip(req.PhotoRef, 100); ref != "" {
		if remarkText != "" {
			remarkText += " | 影像留证：" + ref
		} else {
			remarkText = "影像留证：" + ref
		}
	}

	var reading T50DamReading
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var prev T50DamReading
		deltaPrev := 0.0
		if tx.Where("point_id = ?", pt.ID).Order("sample_time desc, id desc").Limit(1).Find(&prev); prev.ID > 0 {
			deltaPrev = t45MobRound(measured-prev.MeasuredValue, 2)
		}
		reading = T50DamReading{
			ReadingCode:      t45MobNextCode("MRD"),
			PlantID:          pt.PlantID,
			PointID:          pt.ID,
			PointCode:        pt.PointCode,
			SampleTime:       sampleTime,
			ReservoirLevelM:  t45MobRound(req.ReservoirLevelM, 2),
			FloodLimitLevelM: t45MobRound(req.FloodLimitLevelM, 2),
			MeasuredValue:    measured,
			UpliftCoeff:      uplift,
			DeltaPrev:        deltaPrev,
			ReadingGrade:     safetyStatus,
			ObserverName:     observer,
			Remark:           t45MobileClip(remarkText, 512),
			OverFloodLimit:   overFlood,
		}
		if e := tx.Create(&reading).Error; e != nil {
			return e
		}
		if e := tx.Model(&pt).Updates(map[string]any{
			"latest_value":  measured,
			"latest_time":   sampleTime,
			"safety_status": safetyStatus,
		}).Error; e != nil {
			return e
		}
		pt.LatestValue = measured
		pt.LatestTime = sampleTime
		pt.SafetyStatus = safetyStatus
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "写入大坝巡测读数失败："+err.Error())
		return
	}

	triggerIncident := false
	reasons := make([]string, 0)
	if safetyStatus == "danger" {
		triggerIncident = true
		reasons = append(reasons, fmt.Sprintf("实测值 %.2f %s 达到/超过警戒上限 %.2f %s", measured, pt.Unit, pt.AlertUpper, pt.Unit))
	}
	if overFlood {
		triggerIncident = true
		reasons = append(reasons, fmt.Sprintf("同期库水位 %.2fm 超过汛限水位 %.2fm", req.ReservoirLevelM, req.FloodLimitLevelM))
	}

	pt.PlantName = t45MobilePlantName(h.DB, pt.PlantID)
	resp.OK(c, gin.H{
		"reading":         reading,
		"point":           pt,
		"safetyStatus":    safetyStatus,
		"overFloodLimit":  overFlood,
		"triggerIncident": triggerIncident,
		"triggerReasons":  reasons,
	})
}

// ---------------------------------------------------------------- 幂等演示数据初始化（含空库守卫）

// PolishT45MobileDemoData 幂等写入一线移动外勤巡检打卡与隐患随手拍演示数据。
// 空库守卫：无 plants 表或厂站数为 0 时直接返回 nil，不执行 AutoMigrate。
func PolishT45MobileDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCnt int64
	if err := db.Model(&model.Plant{}).Count(&plantCnt).Error; err != nil || plantCnt == 0 {
		return nil
	}

	if err := db.AutoMigrate(&T45MobileCheckin{}, &T45MobileReport{}); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id asc").Limit(2).Find(&plants).Error; err != nil || len(plants) == 0 {
		return nil
	}
	p1 := plants[0]
	p2 := plants[0]
	if len(plants) > 1 {
		p2 = plants[1]
	}
	nameOf := func(p model.Plant) string {
		if strings.TrimSpace(p.ShortName) != "" {
			return p.ShortName
		}
		return p.Name
	}

	devCode1, devName1 := "EQ-BLW-01", "1#磁悬浮鼓风机"
	devCode2, devName2 := "EQ-PMP-02", "2#进水提升泵"
	if db.Migrator().HasTable(&model.Device{}) {
		var devs []model.Device
		db.Where("plant_id = ? AND code <> ''", p1.ID).Order("id asc").Limit(2).Find(&devs)
		if len(devs) >= 1 {
			devCode1 = devs[0].Code
			devName1 = devs[0].Name
		}
		if len(devs) >= 2 {
			devCode2 = devs[1].Code
			devName2 = devs[1].Name
		}
	}

	now := bizNow()
	checkins := []T45MobileCheckin{
		{
			ClientTxnID:      "DEMO-T45-CHK-001",
			PlantID:          p1.ID,
			DeviceCode:       devCode1,
			DeviceName:       devName1,
			PointLabel:       "鼓风机房东侧巡检点",
			ScanMode:         "qr",
			Lat:              30.657421,
			Lng:              104.065832,
			Condition:        "normal",
			Note:             "运行电流平稳，轴承温度 46℃，无异响",
			PhotoTag:         "铭牌核验_正常",
			OfflineCreatedAt: now.Add(-110 * time.Minute),
			SyncedAt:         now.Add(-105 * time.Minute),
			Operator:         "张伟（巡检一班）",
			PlantName:        nameOf(p1),
		},
		{
			ClientTxnID:      "DEMO-T45-CHK-002",
			PlantID:          p1.ID,
			DeviceCode:       devCode2,
			DeviceName:       devName2,
			PointLabel:       "提升泵井值守点",
			ScanMode:         "nfc",
			Lat:              30.658105,
			Lng:              104.064910,
			Condition:        "abnormal",
			Note:             "机械密封处轻微渗水，已提示班组复检",
			PhotoTag:         "渗漏特写_待修",
			OfflineCreatedAt: now.Add(-65 * time.Minute),
			SyncedAt:         now.Add(-60 * time.Minute),
			Operator:         "李明（维修班）",
			PlantName:        nameOf(p1),
		},
		{
			ClientTxnID:      "DEMO-T45-CHK-003",
			PlantID:          p2.ID,
			DeviceCode:       "",
			DeviceName:       "",
			PointLabel:       "出水在线监测间",
			ScanMode:         "gps",
			Lat:              30.672310,
			Lng:              104.091244,
			Condition:        "normal",
			Note:             "COD/氨氮分析仪标液校核在有效期内",
			PhotoTag:         "仪表读数_正常",
			OfflineCreatedAt: now.Add(-35 * time.Minute),
			SyncedAt:         now.Add(-30 * time.Minute),
			Operator:         "王芳（化验值守）",
			PlantName:        nameOf(p2),
		},
	}

	reports := []T45MobileReport{
		{
			ClientTxnID:   "DEMO-T45-RPT-001",
			PlantID:       p1.ID,
			Category:      "管网漏损",
			Severity:      "urgent",
			Location:      "南门主管 DN400 阀门井旁",
			Description:   "路面可见持续清水外溢，初步研判法兰垫片老化渗漏",
			PhotoSummary:  "已拍现场全景与井内积水特写（2张）",
			AutoWorkOrder: false,
			Status:        "submitted",
			Reporter:      "陈强（管网外勤）",
			ReportedAt:    now.Add(-4 * time.Hour),
		},
		{
			ClientTxnID:   "DEMO-T45-RPT-002",
			PlantID:       p1.ID,
			Category:      "安全隐患",
			Severity:      "normal",
			Location:      "深度处理车间护栏转角",
			Description:   "反光警示贴部分脱落，夜间巡检辨识度下降",
			PhotoSummary:  "已上传定位照片（1张）",
			AutoWorkOrder: false,
			Status:        "submitted",
			Reporter:      "张伟（巡检一班）",
			ReportedAt:    now.Add(-26 * time.Hour),
		},
		{
			ClientTxnID:   "DEMO-T45-RPT-003",
			PlantID:       p2.ID,
			Category:      "防汛险情",
			Severity:      "urgent",
			Location:      "厂前低洼雨水篦子排口",
			Description:   "强降雨后存在枯叶淤堵积水风险，需提前清掏疏通",
			PhotoSummary:  "已上传积水边线标记图（2张）",
			AutoWorkOrder: false,
			Status:        "submitted",
			Reporter:      "赵磊（防汛应急组）",
			ReportedAt:    now.Add(-3 * time.Hour),
		},
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, r := range checkins {
			var cnt int64
			if err := tx.Model(&T45MobileCheckin{}).Where("client_txn_id = ?", r.ClientTxnID).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}
		for _, r := range reports {
			var cnt int64
			if err := tx.Model(&T45MobileReport{}).Where("client_txn_id = ?", r.ClientTxnID).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
