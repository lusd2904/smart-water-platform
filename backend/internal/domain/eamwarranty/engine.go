package eamwarranty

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

const (
	ContractStatusActive   = "质保履约中"
	ContractStatusLocked   = "故障锁付中"
	ContractStatusReleased = "已结清解付"

	SeverityNormal = "一般"
	SeverityMajor  = "重大"

	DefectStatusPending  = "待厂商响应"
	DefectStatusFixed    = "已修复待验收"
	DefectStatusVerified = "已验收闭环"

	DeductStatusPending  = "待核定"
	DeductStatusApproved = "已核定扣款"
	DeductStatusRejected = "已驳回"

	ReleaseStatusPending  = "待审批"
	ReleaseStatusApproved = "已核准解付"
	ReleaseStatusRejected = "已驳回"

	MaxRetentionRatio = 0.05
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(s string) error  { return requestError{code: http.StatusBadRequest, message: s} }
func denied(s string) error   { return requestError{code: http.StatusForbidden, message: s} }
func conflict(s string) error { return requestError{code: http.StatusConflict, message: s} }

var writeMu sync.Mutex

func parsePositiveMoney(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	r := httputil.Round2(v)
	return r, r > 0
}

func validSeverity(s string) bool {
	switch strings.TrimSpace(s) {
	case SeverityNormal, SeverityMajor:
		return true
	default:
		return false
	}
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 || id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	if a == "" || b == "" {
		return true
	}
	return strings.EqualFold(a, b)
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "duplicated key") ||
		strings.Contains(msg, "error 1062")
}

// EnsureSchema 自动迁移 T84-03 水厂核心设备质保期锁赔、扣款与期满解付四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&WarrantyContract{}, &WarrantyDefect{}, &BondDeduction{}, &BondReleaseReq{})
}

// CreateContract 登记核心设备质保合同与质保金托管台账，严格强制校验质保金不超过合同额 5%。
func CreateContract(db *gorm.DB, row *WarrantyContract, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ContractNo = strings.TrimSpace(row.ContractNo)
	row.EquipName = strings.TrimSpace(row.EquipName)
	row.VendorName = strings.TrimSpace(row.VendorName)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ContractNo == "" || utf8.RuneCountInString(row.ContractNo) > 64 {
		return invalid("合同编号不能为空且不超过64个字符")
	}
	if row.EquipName == "" || utf8.RuneCountInString(row.EquipName) > 128 {
		return invalid("核心设备名称不能为空且不超过128个字符")
	}
	if row.VendorName == "" || utf8.RuneCountInString(row.VendorName) > 128 {
		return invalid("设备厂商名称不能为空且不超过128个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前登记人身份或姓名超过64个字符")
	}
	contractYuan, ok := parsePositiveMoney(row.ContractYuan)
	if !ok {
		return invalid("合同总金额必须大于 0")
	}
	retentionYuan, ok := parsePositiveMoney(row.RetentionYuan)
	if !ok {
		return invalid("质保金总额必须大于 0")
	}
	if retentionYuan > contractYuan*MaxRetentionRatio+1e-9 {
		return invalid("质保金总额不得超过合同总金额的 5%")
	}
	if row.StartAt == nil || row.StartAt.IsZero() {
		return invalid("质保起始时间不能为空")
	}
	if row.ExpireAt == nil || row.ExpireAt.IsZero() {
		return invalid("质保到期时间不能为空")
	}
	startUTC := row.StartAt.UTC()
	expireUTC := row.ExpireAt.UTC()
	if !expireUTC.After(startUTC) {
		return invalid("质保到期时间必须晚于质保起始时间")
	}

	row.ID = 0
	row.ContractYuan = contractYuan
	row.RetentionYuan = retentionYuan
	row.DeductedYuan = 0
	row.RemainingYuan = retentionYuan
	row.StartAt = &startUTC
	row.ExpireAt = &expireUTC
	row.Status = ContractStatusActive

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("质保合同编号已存在")
		}
		return err
	}
	return nil
}

// CreateDefect 登记质保期设备故障报修单，并在事务内锁合同自动置为故障锁付中。
func CreateDefect(db *gorm.DB, row *WarrantyDefect, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.DefectNo = strings.TrimSpace(row.DefectNo)
	row.Severity = strings.TrimSpace(row.Severity)
	row.FaultDesc = strings.TrimSpace(row.FaultDesc)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.ContractID == 0 || row.DefectNo == "" || utf8.RuneCountInString(row.DefectNo) > 64 {
		return invalid("关联质保合同与故障单号不能为空且单号不超过64个字符")
	}
	if !validSeverity(row.Severity) {
		return invalid("故障级别无效，仅支持一般或重大")
	}
	if row.FaultDesc == "" {
		return invalid("故障现象描述不能为空")
	}
	if row.ReporterUserID == 0 || row.Reporter == "" || utf8.RuneCountInString(row.Reporter) > 64 {
		return invalid("无法识别当前报修人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.ReportedAt == nil || row.ReportedAt.IsZero() {
		ts := now.UTC()
		row.ReportedAt = &ts
	} else {
		if isFuture(row.ReportedAt, now) {
			return invalid("故障上报时间不得晚于当前时间")
		}
		ts := row.ReportedAt.UTC()
		row.ReportedAt = &ts
	}

	row.ID = 0
	row.Status = DefectStatusPending
	row.Verifier = ""
	row.VerifierUserID = 0
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", row.ContractID, row.PlantID).Error; err != nil {
			return err
		}
		if contract.Status == ContractStatusReleased {
			return conflict("质保合同已结清解付，禁止登记质保故障")
		}
		if contract.ExpireAt == nil || row.ReportedAt.After(*contract.ExpireAt) {
			return invalid("故障上报时间已超过合同质保到期时间，禁止登记")
		}
		if contract.StartAt != nil && row.ReportedAt.Before(*contract.StartAt) {
			return invalid("故障上报时间早于合同质保起始时间，禁止登记")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("故障单号已存在")
			}
			return err
		}
		if contract.Status != ContractStatusLocked {
			res := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", contract.ID, contract.PlantID, contract.Status).
				Update("status", ContractStatusLocked)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("合同状态已变化，无法自动切换为故障锁付中")
			}
		}
		return nil
	})
}

// VerifyDefect 异人验收闭环设备故障单；若合同下已无未闭环故障单，自动将合同恢复为质保履约中。
func VerifyDefect(db *gorm.DB, id uint, plantIDs []uint, verifier string, verifierID uint, now time.Time) (*WarrantyDefect, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	verifier = strings.TrimSpace(verifier)
	if verifierID == 0 || verifier == "" || utf8.RuneCountInString(verifier) > 64 {
		return nil, invalid("无法识别当前验收人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁定位归属合同，避免事务内首条快照读固化旧 ReadView
	var probe struct {
		ID         uint
		PlantID    uint
		ContractID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&WarrantyDefect{}), "plant_id", plantIDs).
		Select("id, plant_id, contract_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated WarrantyDefect
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", probe.ContractID, probe.PlantID).Error; err != nil {
			return err
		}
		var defect WarrantyDefect
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&defect, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if defect.PlantID != contract.PlantID || defect.ContractID != contract.ID {
			return conflict("故障单归属合同已变化，请刷新后重试")
		}
		if defect.Status == DefectStatusVerified {
			return conflict("该故障单已验收闭环，不可重复验收")
		}
		if defect.Status != DefectStatusPending && defect.Status != DefectStatusFixed {
			return conflict("故障单当前状态不可验收闭环")
		}
		if sameActor(verifierID, defect.ReporterUserID, verifier, defect.Reporter) {
			return invalid("验收闭环人与故障报修人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", defect.ID, defect.PlantID, defect.Status).
			Updates(map[string]any{
				"status":           DefectStatusVerified,
				"verifier":         verifier,
				"verifier_user_id": verifierID,
				"verified_at":      nowUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("故障单状态已变化，请刷新后重试")
		}

		var openCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status <> ?", defect.PlantID, defect.ContractID, DefectStatusVerified).
			Count(&openCnt).Error; err != nil {
			return err
		}
		if openCnt == 0 && contract.Status == ContractStatusLocked {
			res = httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", contract.ID, contract.PlantID, ContractStatusLocked).
				Update("status", ContractStatusActive)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("合同锁付状态已变化，无法自动恢复质保履约中")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", defect.ID, defect.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateDeduction 发起厂商响应超时或代修违约质保金扣减单，校验同厂站合同/故障归属与余额上限。
func CreateDeduction(db *gorm.DB, row *BondDeduction, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.DeductNo = strings.TrimSpace(row.DeductNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ContractID == 0 || row.DefectID == 0 || row.DeductNo == "" || utf8.RuneCountInString(row.DeductNo) > 64 {
		return invalid("关联合同、故障单与扣款单号不能为空且单号不超过64个字符")
	}
	if row.Reason == "" {
		return invalid("扣款违约事由不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前扣款发起人身份或姓名超过64个字符")
	}
	amountYuan, ok := parsePositiveMoney(row.AmountYuan)
	if !ok {
		return invalid("扣款金额必须大于 0")
	}

	row.ID = 0
	row.AmountYuan = amountYuan
	row.Status = DeductStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", row.ContractID, row.PlantID).Error; err != nil {
			return err
		}
		var defect WarrantyDefect
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&defect, "id = ? AND plant_id = ?", row.DefectID, row.PlantID).Error; err != nil {
			return err
		}
		if defect.ContractID != contract.ID {
			return invalid("所选故障单与质保合同归属不一致")
		}
		if contract.Status == ContractStatusReleased {
			return conflict("质保合同已结清解付，禁止新增质保金扣减单")
		}
		if contract.RemainingYuan+1e-9 < amountYuan {
			return invalid("扣款金额超出当前剩余质保金余额")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("扣款单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveDeduction 异人双签核定质保金扣款，按统一锁序行锁并在 Go 端用 Round2 计算字面量写入防超扣。
func ApproveDeduction(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*BondDeduction, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前核定审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe struct {
		ID         uint
		PlantID    uint
		ContractID uint
		DefectID   uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&BondDeduction{}), "plant_id", plantIDs).
		Select("id, plant_id, contract_id, defect_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BondDeduction
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect -> BondDeduction
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", probe.ContractID, probe.PlantID).Error; err != nil {
			return err
		}
		var defect WarrantyDefect
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&defect, "id = ? AND plant_id = ?", probe.DefectID, probe.PlantID).Error; err != nil {
			return err
		}
		var ded BondDeduction
		if err := httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ded, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if ded.PlantID != contract.PlantID || ded.ContractID != contract.ID || ded.DefectID != defect.ID {
			return conflict("扣款单归属合同或故障单已变化，请刷新后重试")
		}
		if ded.Status != DeductStatusPending {
			return conflict("扣款单当前非待核定状态，不可重复审批")
		}
		if defect.PlantID != contract.PlantID || defect.ContractID != contract.ID {
			return invalid("关联故障单与质保合同归属不一致")
		}
		if contract.Status == ContractStatusReleased {
			return conflict("质保合同已结清解付，禁止核定扣款")
		}
		if sameActor(approverID, ded.CreatorUserID, approver, ded.Creator) {
			return invalid("核定审批人与扣款发起人必须为不同人员")
		}
		amountYuan, ok := parsePositiveMoney(ded.AmountYuan)
		if !ok {
			return invalid("扣款金额无效")
		}
		if contract.RemainingYuan+1e-9 < amountYuan {
			return conflict("剩余质保金余额不足，严禁超扣导致负质保金")
		}

		newDeducted := httputil.Round2(contract.DeductedYuan + amountYuan)
		newRemaining := httputil.Round2(contract.RemainingYuan - amountYuan)
		if newRemaining < 0 {
			if newRemaining > -1e-6 {
				newRemaining = 0
			} else {
				return conflict("剩余质保金余额不足，严禁超扣导致负质保金")
			}
		}

		res := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_yuan >= ?", contract.ID, contract.PlantID, contract.Status, amountYuan-1e-9).
			Updates(map[string]any{
				"deducted_yuan":  newDeducted,
				"remaining_yuan": newRemaining,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("合同质保金余额或状态已变化，无法完成扣款")
		}

		res = httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ded.ID, ded.PlantID, DeductStatusPending).
			Updates(map[string]any{
				"status":           DeductStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      nowUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("扣款单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", ded.ID, ded.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectDeduction 异人双签驳回待核定质保金扣减单。
func RejectDeduction(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*BondDeduction, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe struct {
		ID         uint
		PlantID    uint
		ContractID uint
		DefectID   uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&BondDeduction{}), "plant_id", plantIDs).
		Select("id, plant_id, contract_id, defect_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BondDeduction
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect -> BondDeduction
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", probe.ContractID, probe.PlantID).Error; err != nil {
			return err
		}
		var defect WarrantyDefect
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&defect, "id = ? AND plant_id = ?", probe.DefectID, probe.PlantID).Error; err != nil {
			return err
		}
		var ded BondDeduction
		if err := httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ded, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if ded.PlantID != contract.PlantID || ded.ContractID != contract.ID || ded.DefectID != defect.ID {
			return conflict("扣款单归属合同或故障单已变化，请刷新后重试")
		}
		if defect.PlantID != contract.PlantID || defect.ContractID != contract.ID {
			return invalid("关联故障单与质保合同归属不一致")
		}
		if ded.Status != DeductStatusPending {
			return conflict("扣款单当前非待核定状态，不可驳回")
		}
		if sameActor(approverID, ded.CreatorUserID, approver, ded.Creator) {
			return invalid("审批人与扣款发起人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ded.ID, ded.PlantID, DeductStatusPending).
			Updates(map[string]any{
				"status":           DeductStatusRejected,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      nowUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("扣款单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", ded.ID, ded.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateRelease 提交质保期满余款解付申请，校验期满、无未闭环故障、无待核定扣款且无同合同待审批单。
func CreateRelease(db *gorm.DB, row *BondReleaseReq, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReleaseNo = strings.TrimSpace(row.ReleaseNo)
	row.BankVoucher = strings.TrimSpace(row.BankVoucher)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ContractID == 0 || row.ReleaseNo == "" || utf8.RuneCountInString(row.ReleaseNo) > 64 {
		return invalid("关联合同与解付单号不能为空且单号不超过64个字符")
	}
	if row.BankVoucher == "" || utf8.RuneCountInString(row.BankVoucher) > 64 {
		return invalid("银行解付凭证号不能为空且不超过64个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前解付申请人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	row.ID = 0
	row.Status = ReleaseStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect -> BondDeduction -> BondReleaseReq
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", row.ContractID, row.PlantID).Error; err != nil {
			return err
		}
		if contract.Status == ContractStatusReleased {
			return conflict("质保合同已结清解付，禁止重复申请解付")
		}
		if contract.ExpireAt == nil || nowUTC.Before(contract.ExpireAt.UTC()) {
			return invalid("合同质保期尚未届满，禁止申请解付质保金")
		}

		var openDefects int64
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status <> ?", row.PlantID, contract.ID, DefectStatusVerified).
			Count(&openDefects).Error; err != nil {
			return err
		}
		if openDefects > 0 || contract.Status == ContractStatusLocked {
			return conflict("合同存在未闭环故障单或处于故障锁付状态，禁止申请解付")
		}

		var pendingDeducts int64
		if err := httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status = ?", row.PlantID, contract.ID, DeductStatusPending).
			Count(&pendingDeducts).Error; err != nil {
			return err
		}
		if pendingDeducts > 0 {
			return conflict("合同存在待核定质保金扣减单，禁止申请解付")
		}

		var pendingReleases int64
		if err := httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status = ?", row.PlantID, contract.ID, ReleaseStatusPending).
			Count(&pendingReleases).Error; err != nil {
			return err
		}
		if pendingReleases > 0 {
			return conflict("该合同已存在待审批的质保金解付单，禁止重复提交")
		}

		releaseYuan := httputil.Round2(contract.RemainingYuan)
		if releaseYuan < 0 {
			return conflict("合同剩余质保金余额异常")
		}
		row.ReleaseYuan = releaseYuan

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("解付单号或银行解付凭证号已存在，禁止重复解付")
			}
			return err
		}
		return nil
	})
}

// ApproveRelease 异人双签核准质保期满余款解付，按最新剩余质保金核定（允许 0 元扣完结清）并原子结清合同。
func ApproveRelease(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*BondReleaseReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前双签审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe struct {
		ID         uint
		PlantID    uint
		ContractID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&BondReleaseReq{}), "plant_id", plantIDs).
		Select("id, plant_id, contract_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BondReleaseReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> WarrantyDefect -> BondDeduction -> BondReleaseReq
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", probe.ContractID, probe.PlantID).Error; err != nil {
			return err
		}
		var openDefects int64
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyDefect{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status <> ?", contract.PlantID, contract.ID, DefectStatusVerified).
			Count(&openDefects).Error; err != nil {
			return err
		}
		var pendingDeducts int64
		if err := httputil.ApplyPlantScope(tx.Model(&BondDeduction{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND contract_id = ? AND status = ?", contract.PlantID, contract.ID, DeductStatusPending).
			Count(&pendingDeducts).Error; err != nil {
			return err
		}
		var rel BondReleaseReq
		if err := httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rel, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if rel.PlantID != contract.PlantID || rel.ContractID != contract.ID {
			return conflict("解付审批单归属合同已变化，请刷新后重试")
		}

		if rel.Status != ReleaseStatusPending {
			return conflict("解付审批单当前非待审批状态，不可重复核准")
		}
		if contract.Status == ContractStatusReleased {
			return conflict("质保合同已结清解付，严禁重复解付")
		}
		if contract.ExpireAt == nil || nowUTC.Before(contract.ExpireAt.UTC()) {
			return invalid("合同质保期尚未届满，禁止核准解付")
		}
		if openDefects > 0 || contract.Status == ContractStatusLocked {
			return conflict("合同存在未闭环故障单或处于故障锁付状态，禁止核准解付")
		}
		if pendingDeducts > 0 {
			return conflict("合同存在待核定质保金扣减单，禁止核准解付")
		}
		if sameActor(approverID, rel.CreatorUserID, approver, rel.Creator) {
			return invalid("核准解付审批人与解付申请人必须为不同人员")
		}

		releaseYuan := httputil.Round2(contract.RemainingYuan)
		if releaseYuan < 0 {
			return conflict("合同剩余质保金余额异常")
		}

		res := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", contract.ID, contract.PlantID, contract.Status).
			Updates(map[string]any{
				"status":         ContractStatusReleased,
				"remaining_yuan": 0.0,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("合同状态已变化，无法完成结清解付")
		}

		res = httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rel.ID, rel.PlantID, ReleaseStatusPending).
			Updates(map[string]any{
				"status":           ReleaseStatusApproved,
				"release_yuan":     releaseYuan,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      nowUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解付审批单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", rel.ID, rel.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectRelease 异人双签驳回待审批质保金解付单。
func RejectRelease(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*BondReleaseReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe struct {
		ID         uint
		PlantID    uint
		ContractID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&BondReleaseReq{}), "plant_id", plantIDs).
		Select("id, plant_id, contract_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BondReleaseReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：WarrantyContract -> BondReleaseReq
		var contract WarrantyContract
		if err := httputil.ApplyPlantScope(tx.Model(&WarrantyContract{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contract, "id = ? AND plant_id = ?", probe.ContractID, probe.PlantID).Error; err != nil {
			return err
		}
		var rel BondReleaseReq
		if err := httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rel, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if rel.PlantID != contract.PlantID || rel.ContractID != contract.ID {
			return conflict("解付审批单归属合同已变化，请刷新后重试")
		}
		if rel.Status != ReleaseStatusPending {
			return conflict("解付审批单当前非待审批状态，不可驳回")
		}
		if sameActor(approverID, rel.CreatorUserID, approver, rel.Creator) {
			return invalid("审批人与解付申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rel.ID, rel.PlantID, ReleaseStatusPending).
			Updates(map[string]any{
				"status":           ReleaseStatusRejected,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      nowUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解付审批单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&BondReleaseReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", rel.ID, rel.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
