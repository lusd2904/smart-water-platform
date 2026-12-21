package drainsilt

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }

const (
	clockSkew = time.Minute
	MaxTon    = 1e9
)

var writeMu sync.Mutex

// EnsureSchema 初始化排水检查井淤积排查、淤泥外运联单与防坠网双签销号数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ManholeAsset{}, &SiltInspectLog{}, &SiltDisposalManifest{}, &WellAcceptClose{})
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(clockSkew))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 || id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isRedCardStatus(status string) bool {
	return status == StatusManholeSiltRed || status == StatusManholeMissingNet
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "duplicate") || strings.Contains(s, "unique constraint") || strings.Contains(s, "error 1062")
}

func requireText(label, v string, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid(label + "不能为空")
	}
	if utf8.RuneCountInString(v) > maxLen {
		return "", invalid(label + "长度超出限制")
	}
	return v, nil
}

// CreateManhole 登记排水管网检查井台账；防坠网缺失时初始自动置为防坠缺失红牌。
func CreateManhole(db *gorm.DB, row *ManholeAsset) error {
	if db == nil || row == nil {
		return invalid("检查井参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	var err error
	if row.WellCode, err = requireText("检查井编码", row.WellCode, 64); err != nil {
		return err
	}
	if row.RoadName, err = requireText("所在道路位置", row.RoadName, 128); err != nil {
		return err
	}
	if row.PipeDiameterMm <= 0 {
		return invalid("接入管径必须大于 0 mm")
	}
	if !isFinite(row.MaxSiltPct) || row.MaxSiltPct <= 0 || row.MaxSiltPct > 100 {
		return invalid("淤积率上限阈值必须在 0 到 100% 之间")
	}
	roundedMaxSilt := httputil.Round2(row.MaxSiltPct)
	if roundedMaxSilt <= 0 || roundedMaxSilt > 100 {
		return invalid("淤积率上限阈值必须在 0 到 100% 之间")
	}
	row.MaxSiltPct = roundedMaxSilt

	row.ID = 0
	row.LastAlertID = 0
	row.LastAlertAt = nil
	if !row.HasSafetyNet {
		row.Status = StatusManholeMissingNet
	} else {
		row.Status = StatusManholeNormal
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateInspect 录入淤积与防坠网排查记录；不合格时事务内行锁检查井自动挂红牌并单调推进告警基线。
func CreateInspect(db *gorm.DB, row *SiltInspectLog, now time.Time) error {
	if db == nil || row == nil {
		return invalid("排查记录参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.PlantID == 0 || row.ManholeID == 0 {
		return invalid("厂站或检查井编号无效")
	}
	var err error
	if row.InspectNo, err = requireText("排查单号", row.InspectNo, 64); err != nil {
		return err
	}
	if row.Inspector, err = requireText("排查人", row.Inspector, 64); err != nil {
		return err
	}
	if row.InspectorUserID == 0 {
		return invalid("无法识别当前排查人编号")
	}
	if !isFinite(row.SiltPct) || row.SiltPct < 0 || row.SiltPct > 100 {
		return invalid("实测淤积率必须在 0 到 100% 之间")
	}
	row.SiltPct = httputil.Round2(row.SiltPct)

	if row.InspectedAt == nil || row.InspectedAt.IsZero() {
		t := now.UTC()
		row.InspectedAt = &t
	} else if isFuture(row.InspectedAt, now) {
		return invalid("排查时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var well ManholeAsset
		if err := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&well, "id = ? AND plant_id = ?", row.ManholeID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.Passed = row.SiltPct <= well.MaxSiltPct && row.NetIntact
		if err := tx.Create(row).Error; err != nil {
			return err
		}

		if !row.Passed {
			nextStatus := StatusManholeSiltRed
			if !row.NetIntact {
				nextStatus = StatusManholeMissingNet
			}
			nextAlertID := row.ID
			if well.LastAlertID > nextAlertID {
				nextAlertID = well.LastAlertID
			}
			nextAlertAt := *row.InspectedAt
			if well.LastAlertAt != nil && well.LastAlertAt.After(nextAlertAt) {
				nextAlertAt = *well.LastAlertAt
			}

			up := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ? AND last_alert_id = ?",
					well.ID, row.PlantID, well.Status, well.LastAlertID).
				Updates(map[string]any{
					"status":         nextStatus,
					"last_alert_id":  nextAlertID,
					"last_alert_at":  nextAlertAt,
					"has_safety_net": row.NetIntact,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("检查井红牌状态更新冲突")
			}
		}
		return nil
	})
}

// CreateManifest 登记清淤作业与淤泥外运电子联单。
func CreateManifest(db *gorm.DB, row *SiltDisposalManifest) error {
	if db == nil || row == nil {
		return invalid("淤泥外运联单参数无效")
	}
	if row.PlantID == 0 || row.ManholeID == 0 {
		return invalid("厂站或检查井编号无效")
	}
	var err error
	if row.ManifestNo, err = requireText("电子联单号", row.ManifestNo, 64); err != nil {
		return err
	}
	if row.SiteName, err = requireText("淤泥消纳处置场", row.SiteName, 128); err != nil {
		return err
	}
	if row.Creator, err = requireText("联单登记人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
		return invalid("无法识别当前联单登记人编号")
	}
	if !isFinite(row.DredgeTon) || row.DredgeTon <= 0 || row.DredgeTon > MaxTon {
		return invalid("清淤出车重量必须大于 0 吨且不超过合理上限")
	}
	roundedDredge := httputil.Round2(row.DredgeTon)
	if roundedDredge <= 0 || roundedDredge > MaxTon {
		return invalid("清淤出车重量必须大于 0 吨且不超过合理上限")
	}
	row.DredgeTon = roundedDredge

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var well ManholeAsset
		if err := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&well, "id = ? AND plant_id = ?", row.ManholeID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.ReceiveTon = 0
		row.DeviationPct = 0
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.VerifiedAt = nil
		row.Status = StatusManifestPending
		return tx.Create(row).Error
	})
}

// VerifyManifest 执行淤泥外运电子联单过磅核销；偏差超 5% 落库「偏差拦截」提交后返回业务错误。
func VerifyManifest(db *gorm.DB, id uint, plantIDs []uint, receiveTon float64, reviewer string, reviewerID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("联单核销参数无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	var err error
	if reviewer, err = requireText("过磅核销复核人", reviewer, 64); err != nil {
		return err
	}
	if reviewerID == 0 {
		return invalid("无法识别当前过磅核销复核人")
	}
	if !isFinite(receiveTon) || receiveTon <= 0 || receiveTon > MaxTon {
		return invalid("消纳场过磅接收重量必须大于 0 吨且不超过合理上限")
	}
	roundedRecv := httputil.Round2(receiveTon)
	if roundedRecv <= 0 || roundedRecv > MaxTon {
		return invalid("消纳场过磅接收重量必须大于 0 吨且不超过合理上限")
	}
	receiveTon = roundedRecv
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var blocked error
	err = db.Transaction(func(tx *gorm.DB) error {
		var m SiltDisposalManifest
		if err := httputil.ApplyPlantScope(tx.Model(&SiltDisposalManifest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&m, id).Error; err != nil {
			return err
		}
		if m.Status != StatusManifestPending {
			return invalid("该淤泥外运联单当前状态不支持过磅核销")
		}
		if !isFinite(m.DredgeTon) || m.DredgeTon <= 0 {
			return invalid("联单清淤出车重量数据异常")
		}
		if sameActor(reviewerID, m.CreatorUserID, reviewer, m.Creator) {
			return invalid("过磅核销复核人与清淤联单登记人必须为不同人员")
		}

		rawDevPct := math.Abs(m.DredgeTon-receiveTon) / m.DredgeTon * 100
		if !isFinite(rawDevPct) {
			return invalid("过磅重量偏差计算结果溢出，拒绝核销")
		}
		devPct := httputil.Round2(rawDevPct)
		if !isFinite(devPct) {
			return invalid("过磅重量偏差计算结果溢出，拒绝核销")
		}
		targetStatus := StatusManifestVerified
		if devPct > MaxManifestDeviationPct {
			targetStatus = StatusManifestBlocked
			blocked = invalid(fmt.Sprintf("过磅重量偏差 %.2f%% 超过 5%% 红线，疑似中途偷倒渣土，联单已自动拦截", devPct))
		}

		res := httputil.ApplyPlantScope(tx.Model(&SiltDisposalManifest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", m.ID, m.PlantID, StatusManifestPending).
			Updates(map[string]any{
				"receive_ton":      receiveTon,
				"deviation_pct":    devPct,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"status":           targetStatus,
				"verified_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			blocked = nil
			return invalid("淤泥外运联单核销状态更新冲突")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}

// CreateClose 提交红牌检查井验收销号申请；仅红牌检查井且确认防坠网已安装后允许申请。
func CreateClose(db *gorm.DB, row *WellAcceptClose) error {
	if db == nil || row == nil {
		return invalid("验收销号参数无效")
	}
	if row.PlantID == 0 || row.ManholeID == 0 {
		return invalid("厂站或检查井编号无效")
	}
	var err error
	if row.CloseNo, err = requireText("验收销号单号", row.CloseNo, 64); err != nil {
		return err
	}
	if row.CloseNote, err = requireText("整改与验收说明", row.CloseNote, 2000); err != nil {
		return err
	}
	if row.Applicant, err = requireText("销号申请人", row.Applicant, 64); err != nil {
		return err
	}
	if row.ApplicantUserID == 0 {
		return invalid("无法识别当前销号申请人编号")
	}
	if !row.NetInstalled {
		return invalid("申请验收销号前必须确认井盖防坠网已安装到位")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var well ManholeAsset
		if err := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&well, "id = ? AND plant_id = ?", row.ManholeID, row.PlantID).Error; err != nil {
			return err
		}
		if !isRedCardStatus(well.Status) {
			return invalid("仅处于红牌管控状态的检查井可提交验收销号申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusClosePending
		return tx.Create(row).Error
	})
}

// ApproveClose 执行检查井双签验收销号，校验红牌后合格复测、外运联单全部核销与三方异人门禁。
func ApproveClose(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("销号审批参数无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	var err error
	if approver, err = requireText("双签审批人", approver, 64); err != nil {
		return err
	}
	if approverID == 0 {
		return invalid("无法识别当前双签审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外仅预查父键 ManholeID/PlantID，事务内严格执行父->子统一锁序（ManholeAsset -> WellAcceptClose），杜绝死锁与 ReadView 漂移。
	var meta WellAcceptClose
	if err = httputil.ApplyPlantScope(db.Model(&WellAcceptClose{}), "plant_id", plantIDs).
		Select("id", "plant_id", "manhole_id").
		First(&meta, id).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var well ManholeAsset
		if err := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&well, "id = ? AND plant_id = ?", meta.ManholeID, meta.PlantID).Error; err != nil {
			return err
		}

		var req WellAcceptClose
		if err := httputil.ApplyPlantScope(tx.Model(&WellAcceptClose{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", meta.ID, meta.PlantID).Error; err != nil {
			return err
		}
		if req.ManholeID != well.ID {
			return invalid("销号单关联检查井已变化，禁止审批")
		}
		if req.Status != StatusClosePending {
			return invalid("该验收销号单状态已变化，无法重复审批")
		}
		if !req.NetInstalled {
			return invalid("销号单未确认井盖防坠网安装到位，禁止审批恢复")
		}
		if sameActor(approverID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("双签审批人与销号申请人必须为不同人员")
		}
		if !isRedCardStatus(well.Status) {
			return invalid("仅处于红牌管控状态的检查井可办理双签验收销号")
		}

		// (a) 去除 passed=true 预过滤，按时间+主键倒序取锁后最新一条巡检记录再断言 NetIntact && Passed；
		// 对初始红牌（LastAlertID == 0）检查井亦强制要求存在至少一条最新合格复测记录，禁止零复测销号。
		var latestLog SiltInspectLog
		if well.LastAlertID > 0 {
			if well.LastAlertAt == nil || well.LastAlertAt.IsZero() {
				return invalid("检查井缺少有效红牌告警基线时间，无法校验复测时序")
			}
			err := httputil.ApplyPlantScope(tx.Model(&SiltInspectLog{}), "plant_id", []uint{req.PlantID}).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("manhole_id = ? AND plant_id = ? AND id > ? AND inspected_at > ?",
					well.ID, req.PlantID, well.LastAlertID, *well.LastAlertAt).
				Order("inspected_at DESC, id DESC").
				First(&latestLog).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("未查到红牌告警之后的复测排查记录，禁止验收销号")
			}
			if err != nil {
				return err
			}
		} else {
			err := httputil.ApplyPlantScope(tx.Model(&SiltInspectLog{}), "plant_id", []uint{req.PlantID}).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("manhole_id = ? AND plant_id = ?", well.ID, req.PlantID).
				Order("inspected_at DESC, id DESC").
				First(&latestLog).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("未查到该红牌检查井的合格复测排查记录，禁止零复测验收销号")
			}
			if err != nil {
				return err
			}
		}

		if isFuture(latestLog.InspectedAt, now) {
			return invalid("复测排查时间异常晚于当前时间，禁止验收销号")
		}
		if !latestLog.NetIntact || !latestLog.Passed {
			return invalid("最新一次复测排查未合格或防坠网未完好，禁止验收销号")
		}
		if sameActor(approverID, latestLog.InspectorUserID, approver, latestLog.Inspector) {
			return invalid("双签审批人不得与最新合格复测排查人为同一人")
		}

		// (b) 校验该检查井不存在待过磅核销或偏差拦截未处置的淤泥外运联单（FOR UPDATE 当前读）。
		var openManifestRows []SiltDisposalManifest
		if err := httputil.ApplyPlantScope(tx.Model(&SiltDisposalManifest{}), "plant_id", []uint{req.PlantID}).
			Select("id").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("manhole_id = ? AND plant_id = ? AND (status = ? OR status = ?)",
				well.ID, req.PlantID, StatusManifestPending, StatusManifestBlocked).
			Find(&openManifestRows).Error; err != nil {
			return err
		}
		if len(openManifestRows) > 0 {
			return invalid("该检查井仍存在待过磅核销或偏差拦截的淤泥外运联单，禁止验收销号")
		}

		// (d) 双条件更新销号单与检查井状态，均严格校验 RowsAffected == 1。
		resClose := httputil.ApplyPlantScope(tx.Model(&WellAcceptClose{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusClosePending).
			Updates(map[string]any{
				"status":           StatusCloseApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resClose.Error != nil {
			return resClose.Error
		}
		if resClose.RowsAffected != 1 {
			return invalid("验收销号单状态更新冲突")
		}

		resWell := httputil.ApplyPlantScope(tx.Model(&ManholeAsset{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_alert_id = ?",
				well.ID, req.PlantID, well.Status, well.LastAlertID).
			Updates(map[string]any{
				"status":         StatusManholeNormal,
				"has_safety_net": true,
			})
		if resWell.Error != nil {
			return resWell.Error
		}
		if resWell.RowsAffected != 1 {
			return invalid("检查井恢复通水状态更新冲突")
		}
		return nil
	})
}
