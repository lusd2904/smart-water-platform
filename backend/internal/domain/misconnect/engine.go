package misconnect

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

// 状态字典。
const (
	PointPending  = "待整改"
	PointWorking  = "整改中"
	PointClosed   = "已销号"
	RectWorking   = "整改中"
	RectRecheck   = "待复检"
	RectDone      = "已完工"
	CheckRework   = "不合格返工"
	CheckPending  = "待销号"
	CheckClosed   = "已销号"
	ProtBrief     = "待交底"
	ProtControl   = "受控施工"
	ProtStopped   = "停工整改"
	ProtResumed   = "已恢复"
	maxSettlement = 10000.0
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{http.StatusBadRequest, s} }
func forbidden() error               { return requestError{http.StatusForbidden, "无权访问该厂站数据"} }
func conflict(s string) error        { return requestError{http.StatusConflict, s} }

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique") || strings.Contains(s, "duplicate")
}

// writeMu 串行化本包全部写事务，配合事务内条件更新实现原子门禁。
var writeMu sync.Mutex

// 业务时间允许的最大时钟偏差。
const clockSkew = time.Minute

func future(t *time.Time) bool { return t != nil && t.After(time.Now().Add(clockSkew)) }

func sameActor(id, other uint, name, otherName string) bool {
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return (id > 0 && other > 0 && id == other) || (a != "" && b != "" && strings.EqualFold(a, b))
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func oneOf(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}

func plantAllowed(plantIDs []uint, id uint) bool {
	return id > 0 && httputil.ContainsPlant(plantIDs, id)
}

func required(label, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid(label + "不能为空")
	}
	if utf8.RuneCountInString(v) > max {
		return "", invalid(label + "过长")
	}
	return v, nil
}

func checkNow(now time.Time) error {
	if now.IsZero() || now.After(time.Now().Add(clockSkew)) {
		return invalid("业务时间不得晚于当前时间")
	}
	return nil
}

func lockScoped(tx *gorm.DB, plantIDs []uint, out any, id uint) error {
	if len(plantIDs) == 0 {
		return forbidden()
	}
	return httputil.ApplyPlantScope(tx.Model(out), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(out, id).Error
}

func notDuplicate(tx *gorm.DB, m any, col, val, label string) error {
	var n int64
	if e := tx.Unscoped().Model(m).Where(col+" = ?", val).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict(label + "已存在")
	}
	return nil
}

func expectOne(res *gorm.DB, msg string) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return invalid(msg)
	}
	return nil
}

// createPoint 登记混错接点位，状态固定为待整改。
func createPoint(db *gorm.DB, row *MisconnectPoint, plantIDs []uint) error {
	if !plantAllowed(plantIDs, row.PlantID) {
		return forbidden()
	}
	var e error
	if row.PointCode, e = required("点位编号", row.PointCode, 64); e != nil {
		return e
	}
	if row.Location, e = required("点位位置", row.Location, 255); e != nil {
		return e
	}
	if row.SourceUnit, e = required("来源单位", row.SourceUnit, 128); e != nil {
		return e
	}
	if row.Reporter, e = required("上报人", row.Reporter, 64); e != nil {
		return e
	}
	if !oneOf(row.MixType, "雨入污", "污入雨", "错接合流") {
		return invalid("混错接类型无效")
	}
	if !oneOf(row.Severity, "一般", "严重", "重大") {
		return invalid("严重程度无效")
	}
	if row.FoundAt == nil {
		return invalid("发现时间不能为空")
	}
	if future(row.FoundAt) {
		return invalid("发现时间不得晚于当前时间")
	}
	row.ID = 0
	row.Status = PointPending
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if e := notDuplicate(tx, &MisconnectPoint{}, "point_code", row.PointCode, "点位编号"); e != nil {
			return e
		}
		return tx.Create(row).Error
	})
}

// createRectify 为待整改点位开立整改单，点位随之进入整改中。
func createRectify(db *gorm.DB, row *MisconnectRectify, plantIDs []uint) error {
	if !plantAllowed(plantIDs, row.PlantID) {
		return forbidden()
	}
	var e error
	if row.OrderNo, e = required("整改单号", row.OrderNo, 64); e != nil {
		return e
	}
	if row.PlanDesc, e = required("整改方案", row.PlanDesc, 2000); e != nil {
		return e
	}
	if row.Contractor, e = required("施工单位", row.Contractor, 128); e != nil {
		return e
	}
	if row.Creator, e = required("开单人", row.Creator, 64); e != nil {
		return e
	}
	row.ID = 0
	row.Status = RectWorking
	row.FinishedAt = nil
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p MisconnectPoint
		if e := lockScoped(tx, plantIDs, &p, row.PointID); e != nil {
			return e
		}
		if p.PlantID != row.PlantID {
			return invalid("点位与整改单厂站不一致")
		}
		if p.Status != PointPending {
			return invalid("仅待整改点位可开立整改单")
		}
		if e := notDuplicate(tx, &MisconnectRectify{}, "order_no", row.OrderNo, "整改单号"); e != nil {
			return e
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectPoint{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, PointPending).Update("status", PointWorking), "点位状态已变化")
	})
}

// finishRectify 整改完工：整改中 -> 待复检，完工时间由服务端写入。
func finishRectify(db *gorm.DB, id uint, plantIDs []uint, now time.Time) error {
	if e := checkNow(now); e != nil {
		return e
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r MisconnectRectify
		if e := lockScoped(tx, plantIDs, &r, id); e != nil {
			return e
		}
		if r.Status != RectWorking {
			return invalid("整改单状态已变化")
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectRectify{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, RectWorking).
			Updates(map[string]any{"status": RectRecheck, "finished_at": now}), "整改单状态已变化")
	})
}

// createRecheck 登记复检结果；不合格自动退回点位与整改单为整改中。
func createRecheck(db *gorm.DB, row *MisconnectRecheck, plantIDs []uint) error {
	if !plantAllowed(plantIDs, row.PlantID) {
		return forbidden()
	}
	var e error
	if row.RecheckNo, e = required("复检单号", row.RecheckNo, 64); e != nil {
		return e
	}
	if row.Checker, e = required("检测人", row.Checker, 64); e != nil {
		return e
	}
	if !finite(row.TurbidityNtu) || !finite(row.CodMgL) || row.TurbidityNtu < 0 || row.CodMgL < 0 {
		return invalid("水质检测数值无效")
	}
	if row.CheckedAt == nil {
		return invalid("检测时间不能为空")
	}
	if future(row.CheckedAt) {
		return invalid("检测时间不得晚于当前时间")
	}
	row.ID = 0
	row.Reviewer, row.ReviewerUserID, row.ClosedAt = "", 0, nil
	row.Status = CheckPending
	if !row.Passed {
		row.Status = CheckRework
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一事务行锁顺序：Point -> Rectify -> Recheck，消除多实例 AB-BA 死锁。
		var p MisconnectPoint
		if e := lockScoped(tx, plantIDs, &p, row.PointID); e != nil {
			return e
		}
		if p.PlantID != row.PlantID || p.Status != PointWorking {
			return invalid("点位状态不允许复检")
		}
		var r MisconnectRectify
		if e := lockScoped(tx, plantIDs, &r, row.RectifyID); e != nil {
			return e
		}
		if r.PlantID != row.PlantID || r.PointID != p.ID {
			return invalid("整改单与点位或厂站不一致")
		}
		if r.Status != RectRecheck {
			return invalid("整改单尚未完工待复检")
		}
		var open int64
		if e := tx.Model(&MisconnectRecheck{}).Where("rectify_id = ? AND status = ?", r.ID, CheckPending).Count(&open).Error; e != nil {
			return e
		}
		if open > 0 {
			return invalid("该整改单已有待销号的合格复检")
		}
		if e := notDuplicate(tx, &MisconnectRecheck{}, "recheck_no", row.RecheckNo, "复检单号"); e != nil {
			return e
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if row.Passed {
			return nil
		}
		if e := expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectRectify{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, RectRecheck).
			Updates(map[string]any{"status": RectWorking, "finished_at": nil}), "整改单状态已变化"); e != nil {
			return e
		}
		// 点位已处于整改中，显式回写以保证不合格后点位状态确定。
		return httputil.ApplyPlantScope(tx.Model(&MisconnectPoint{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ?", p.ID, p.PlantID).Update("status", PointWorking).Error
	})
}

// closeRecheck 销号：合格 + 晚于最近失败/发现 + 异人核销 + 事务内条件更新。
func closeRecheck(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden()
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" || reviewerID == 0 {
		return invalid("无法识别当前核销人")
	}
	if e := checkNow(now); e != nil {
		return e
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 先无锁定位关联主键，再按统一行锁顺序 Point -> Rectify -> Recheck 加锁，避免多实例 AB-BA 死锁。
		var refCheck MisconnectRecheck
		if e := httputil.ApplyPlantScope(tx.Model(&MisconnectRecheck{}), "plant_id", plantIDs).First(&refCheck, id).Error; e != nil {
			return e
		}
		var p MisconnectPoint
		if e := lockScoped(tx, plantIDs, &p, refCheck.PointID); e != nil {
			return e
		}
		var r MisconnectRectify
		if e := lockScoped(tx, plantIDs, &r, refCheck.RectifyID); e != nil {
			return e
		}
		var c MisconnectRecheck
		if e := lockScoped(tx, plantIDs, &c, id); e != nil {
			return e
		}
		if c.Status != CheckPending {
			return invalid("复检记录已销号或状态已变化")
		}
		if !c.Passed {
			return invalid("复检不合格，禁止销号")
		}
		if c.PointID != p.ID || c.RectifyID != r.ID || p.PlantID != c.PlantID || r.PlantID != c.PlantID || r.PointID != p.ID {
			return invalid("复检、整改单与点位厂站或关联不一致")
		}
		if p.Status != PointWorking || r.Status != RectRecheck {
			return invalid("点位或整改单状态已变化")
		}
		if c.CheckedAt == nil {
			return invalid("复检缺少检测时间")
		}
		var ref time.Time
		if p.FoundAt != nil {
			ref = *p.FoundAt
		} else {
			ref = p.CreatedAt
		}
		var lastFailID uint
		var fail MisconnectRecheck
		ferr := tx.Where("point_id = ? AND plant_id = ? AND passed = ?", p.ID, p.PlantID, false).Order("id DESC").First(&fail).Error
		if ferr == nil {
			lastFailID = fail.ID
			if fail.CheckedAt != nil && fail.CheckedAt.After(ref) {
				ref = *fail.CheckedAt
			}
		} else if !errors.Is(ferr, gorm.ErrRecordNotFound) {
			return ferr
		}
		if !c.CheckedAt.After(ref) || c.ID <= lastFailID {
			return invalid("复检必须晚于最近一次不合格复检或发现时间")
		}
		if sameActor(reviewerID, c.CheckerUserID, reviewer, c.Checker) {
			return invalid("核销人与检测人必须为不同人员")
		}
		if sameActor(reviewerID, r.CreatorUserID, reviewer, r.Creator) {
			return invalid("核销人与整改人必须为不同人员")
		}
		if e := expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectRecheck{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", c.ID, c.PlantID, CheckPending).
			Updates(map[string]any{"status": CheckClosed, "reviewer": reviewer, "reviewer_user_id": reviewerID, "closed_at": now}), "复检记录状态已变化"); e != nil {
			return e
		}
		if e := expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectPoint{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, PointWorking).
			Update("status", PointClosed), "点位状态已变化"); e != nil {
			return e
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&MisconnectRectify{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, RectRecheck).
			Update("status", RectDone), "整改单状态已变化")
	})
}

// createProtection 登记涉排施工保护项目，初始待交底。
func createProtection(db *gorm.DB, row *ThirdPartyProtect, plantIDs []uint) error {
	if !plantAllowed(plantIDs, row.PlantID) {
		return forbidden()
	}
	var e error
	if row.ProjectCode, e = required("施工项目编号", row.ProjectCode, 64); e != nil {
		return e
	}
	if row.ProjectName, e = required("施工项目名称", row.ProjectName, 128); e != nil {
		return e
	}
	if row.PipeZone, e = required("涉排管段", row.PipeZone, 128); e != nil {
		return e
	}
	if row.Creator, e = required("登记人", row.Creator, 64); e != nil {
		return e
	}
	if !finite(row.LimitMm) || row.LimitMm <= 0 || row.LimitMm > maxSettlement {
		return invalid("沉降限值必须大于 0")
	}
	row.ID = 0
	row.Briefed = false
	row.SettlementMm = 0
	row.LastMonitor, row.LastMonitorUserID, row.LastStopAt = "", 0, nil
	row.ResumeApprover, row.ResumeApproverUserID = "", 0
	row.UpdatedCheckAt = nil
	row.Status = ProtBrief
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if e := notDuplicate(tx, &ThirdPartyProtect{}, "project_code", row.ProjectCode, "施工项目编号"); e != nil {
			return e
		}
		return tx.Create(row).Error
	})
}

// briefProtection 记录保护交底完成；待交底项目转入受控施工。
func briefProtection(db *gorm.DB, id uint, plantIDs []uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ThirdPartyProtect
		if e := lockScoped(tx, plantIDs, &r, id); e != nil {
			return e
		}
		if r.Briefed {
			return invalid("该项目已完成交底")
		}
		updates := map[string]any{"briefed": true}
		if r.Status == ProtBrief {
			updates["status"] = ProtControl
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&ThirdPartyProtect{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND briefed = ?", r.ID, r.PlantID, false).Updates(updates), "项目状态已变化")
	})
}

// monitorProtection 登记沉降监测；记录监测上报人，未交底或超限自动停工整改并记录最近停工时间与清除既有复工签批。
func monitorProtection(db *gorm.DB, id uint, plantIDs []uint, settlement float64, monitor string, monitorID uint, now time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden()
	}
	monitor = strings.TrimSpace(monitor)
	if monitor == "" || monitorID == 0 {
		return invalid("无法识别当前监测上报人")
	}
	if !finite(settlement) || settlement < 0 || settlement > maxSettlement {
		return invalid("沉降监测值无效")
	}
	if e := checkNow(now); e != nil {
		return e
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ThirdPartyProtect
		if e := lockScoped(tx, plantIDs, &r, id); e != nil {
			return e
		}
		updates := map[string]any{
			"settlement_mm":        settlement,
			"updated_check_at":     now,
			"last_monitor":         monitor,
			"last_monitor_user_id": monitorID,
		}
		if !r.Briefed || settlement > r.LimitMm {
			updates["status"] = ProtStopped
			updates["resume_approver"] = ""
			updates["resume_approver_user_id"] = 0
			updates["last_stop_at"] = now
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&ThirdPartyProtect{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, r.Status).Updates(updates), "项目状态已变化")
	})
}

// resumeProtection 复工：已交底、停工后已有最新合规沉降监测、审批人异于登记人与最新监测上报人，条件更新停工整改 -> 已恢复。
func resumeProtection(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint) error {
	if len(plantIDs) == 0 {
		return forbidden()
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return invalid("无法识别当前复工审批人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ThirdPartyProtect
		if e := lockScoped(tx, plantIDs, &r, id); e != nil {
			return e
		}
		if r.Status != ProtStopped {
			return invalid("仅停工整改项目可申请复工")
		}
		if !r.Briefed {
			return invalid("未完成保护交底，禁止复工")
		}
		if r.SettlementMm > r.LimitMm {
			return invalid("最新沉降超限，禁止复工")
		}
		if r.UpdatedCheckAt == nil || (r.LastStopAt != nil && !r.UpdatedCheckAt.After(*r.LastStopAt)) {
			return invalid("停工后须重新提交晚于停工时间的合规沉降监测方可复工")
		}
		if sameActor(approverID, r.CreatorUserID, approver, r.Creator) {
			return invalid("复工审批人与登记人必须为不同人员")
		}
		if sameActor(approverID, r.LastMonitorUserID, approver, r.LastMonitor) {
			return invalid("复工审批人与最新沉降监测上报人必须为不同人员")
		}
		return expectOne(httputil.ApplyPlantScope(tx.Model(&ThirdPartyProtect{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND briefed = ? AND settlement_mm <= limit_mm", r.ID, r.PlantID, ProtStopped, true).
			Updates(map[string]any{"status": ProtResumed, "resume_approver": approver, "resume_approver_user_id": approverID}), "复工条件已变化")
	})
}
