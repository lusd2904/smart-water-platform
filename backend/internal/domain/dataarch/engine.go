package dataarch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	DomainSupplySCADA = "供水SCADA"
	DomainQualityCMA  = "水质CMA"
	DomainHotline     = "热线工单"
	DomainFinanceBill = "财务计费"
	DomainGovReport   = "政务报送"

	SecLevelInternal   = "内部"
	SecLevelControlled = "受控"
	SecLevelSecret     = "涉密"

	MinDaysInternal   = 365
	MinDaysControlled = 1095
	MinDaysSecret     = 1825

	BatchStatusProtected      = "留存保护中"
	BatchStatusFrozen         = "司法保全冻结"
	BatchStatusPendingDestroy = "待销毁"
	BatchStatusDestroyed      = "已销毁"

	HoldStatusActive   = "生效中"
	HoldStatusReleased = "已解除"

	MethodDegauss     = "物理消磁"
	MethodCryptoErase = "密码擦除"
	MethodOverwrite   = "受控覆写"

	DestroyStatusPending  = "待审批"
	DestroyStatusApproved = "已核准"
	DestroyStatusRejected = "已驳回"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// writeMu 配合数据库事务行锁（严格遵循 ArchiveBatch -> LegalHold -> DestroyRequest 锁序）保障 SQLite 测试与高并发下无锁冲突。
var writeMu sync.Mutex

// EnsureSchema 确保政务数据归档留存与销毁双签领域四张表结构存在。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ArchiveBatch{}, &LegalHold{}, &DestroyRequest{}, &DestroyCert{})
}

func validDataDomain(s string) bool {
	switch strings.TrimSpace(s) {
	case DomainSupplySCADA, DomainQualityCMA, DomainHotline, DomainFinanceBill, DomainGovReport:
		return true
	default:
		return false
	}
}

// MinRetentionDays 返回数据分级对应的最短法定留存天数，无效分级返回 0。
func MinRetentionDays(secLevel string) int {
	switch strings.TrimSpace(secLevel) {
	case SecLevelSecret:
		return MinDaysSecret
	case SecLevelControlled:
		return MinDaysControlled
	case SecLevelInternal:
		return MinDaysInternal
	default:
		return 0
	}
}

func validDestroyMethod(s string) bool {
	switch strings.TrimSpace(s) {
	case MethodDegauss, MethodCryptoErase, MethodOverwrite:
		return true
	default:
		return false
	}
}

func validFinitePositive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") ||
		strings.Contains(s, "duplicate entry") ||
		strings.Contains(s, "duplicate key") ||
		strings.Contains(s, "duplicated key") ||
		strings.Contains(s, "error 1062")
}

func computeDestroyDigest(batch ArchiveBatch, req DestroyRequest, certNo, issuer string, issuedAt time.Time) string {
	payload := fmt.Sprintf("cert=%s|plant=%d|batch=%d:%s|domain=%s|sec=%s|records=%d|sizeMb=%.2f|req=%d:%s|method=%s|creator=%d:%s|approver=%d:%s|issuedAt=%s",
		certNo,
		batch.PlantID,
		batch.ID, batch.BatchNo,
		batch.DataDomain,
		batch.SecLevel,
		batch.RecordCount,
		batch.SizeMB,
		req.ID, req.ReqNo,
		req.Method,
		req.CreatorUserID, strings.TrimSpace(req.Creator),
		req.ApproverUserID, strings.TrimSpace(issuer),
		issuedAt.UTC().Format(time.RFC3339Nano),
	)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// CreateBatch 登记政务数据归档批次，强制校验数据域、分级最短留存天数、数值有限正数及非未来归档时间。
func CreateBatch(db *gorm.DB, row *ArchiveBatch, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("归档批次参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.BatchNo = strings.TrimSpace(row.BatchNo)
	row.DatasetName = strings.TrimSpace(row.DatasetName)
	row.DataDomain = strings.TrimSpace(row.DataDomain)
	row.SecLevel = strings.TrimSpace(row.SecLevel)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.BatchNo == "" || utf8.RuneCountInString(row.BatchNo) > 64 {
		return invalid("归档批次号不能为空且不超过64个字符")
	}
	if utf8.RuneCountInString(row.DatasetName) > 128 {
		return invalid("数据集名称长度不能超过128个字符")
	}
	if !validDataDomain(row.DataDomain) {
		return invalid("数据域无效，须为供水SCADA、水质CMA、热线工单、财务计费或政务报送")
	}
	minDays := MinRetentionDays(row.SecLevel)
	if minDays == 0 {
		return invalid("数据分级无效，须为内部、受控或涉密")
	}
	if row.RecordCount <= 0 {
		return invalid("归档记录条数必须大于 0")
	}
	if !validFinitePositive(row.SizeMB) {
		return invalid("归档数据体量(MB)必须为大于 0 的有限数值")
	}
	roundedSize := httputil.Round2(row.SizeMB)
	if !validFinitePositive(roundedSize) {
		return invalid("归档数据体量(MB)四舍五入后必须大于 0")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前归档登记人身份或姓名长度超限")
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.ArchivedAt == nil || row.ArchivedAt.IsZero() {
		ts := now
		row.ArchivedAt = &ts
	} else {
		ts := row.ArchivedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("归档时间不得晚于当前时间")
		}
		row.ArchivedAt = &ts
	}
	if row.RetainUntil == nil || row.RetainUntil.IsZero() {
		return invalid("留存到期时间不能为空")
	}
	retainUTC := row.RetainUntil.UTC()
	if !retainUTC.After(*row.ArchivedAt) {
		return invalid("留存到期时间必须晚于归档时间")
	}
	minDuration := time.Duration(minDays) * 24 * time.Hour
	if retainUTC.Sub(*row.ArchivedAt) < minDuration {
		return invalid(fmt.Sprintf("%s级归档数据最短留存期不得少于 %d 天", row.SecLevel, minDays))
	}
	row.RetainUntil = &retainUTC

	row.ID = 0
	row.SizeMB = roundedSize
	row.Status = BatchStatusProtected

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("归档批次号已存在")
		}
		return err
	}
	return nil
}

// CreateLegalHold 下达司法保全/审计冻结单，在事务内按 ArchiveBatch -> LegalHold 锁序原子置批次为司法保全冻结。
func CreateLegalHold(db *gorm.DB, row *LegalHold, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("司法保全冻结参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.HoldNo = strings.TrimSpace(row.HoldNo)
	row.CaseNo = strings.TrimSpace(row.CaseNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Issuer = strings.TrimSpace(row.Issuer)

	if row.BatchID == 0 || row.HoldNo == "" || utf8.RuneCountInString(row.HoldNo) > 64 {
		return invalid("关联归档批次与冻结单号不能为空且单号不超过64个字符")
	}
	if row.CaseNo == "" || utf8.RuneCountInString(row.CaseNo) > 64 {
		return invalid("案件号或审计文号不能为空且不超过64个字符")
	}
	if row.Reason == "" {
		return invalid("司法保全冻结事由不能为空")
	}
	if row.IssuerUserID == 0 || row.Issuer == "" || utf8.RuneCountInString(row.Issuer) > 64 {
		return invalid("无法识别当前冻结下达人身份或姓名长度超限")
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.IssuedAt == nil || row.IssuedAt.IsZero() {
		ts := now
		row.IssuedAt = &ts
	} else {
		ts := row.IssuedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("冻结下达时间不得晚于当前时间")
		}
		row.IssuedAt = &ts
	}

	row.ID = 0
	row.Status = HoldStatusActive
	row.Releaser = ""
	row.ReleaserUserID = 0
	row.ReleasedAt = nil
	row.ReleaseNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var batch ArchiveBatch
		if err := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ? AND plant_id = ?", row.BatchID, row.PlantID).Error; err != nil {
			return err
		}
		if batch.Status == BatchStatusDestroyed {
			return conflict("已销毁的归档批次禁止施加司法保全冻结")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("司法保全冻结单号已存在")
			}
			return err
		}

		if batch.Status == BatchStatusProtected || batch.Status == BatchStatusPendingDestroy {
			res := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status IN ?", batch.ID, batch.PlantID, []string{BatchStatusProtected, BatchStatusPendingDestroy}).
				Update("status", BatchStatusFrozen)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("归档批次状态已变化，无法置为司法保全冻结")
			}
		}
		return nil
	})
}

// ReleaseLegalHold 异人双签解除司法保全冻结；严格遵循 ArchiveBatch -> LegalHold -> DestroyRequest 锁序，无剩余生效冻结单时按待审销毁单恢复为待销毁或留存保护中。
func ReleaseLegalHold(db *gorm.DB, id uint, plantIDs []uint, releaser string, releaserUserID uint, releaseNote string, now time.Time) (*LegalHold, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("冻结单编号无效")
	}
	releaser = strings.TrimSpace(releaser)
	releaseNote = strings.TrimSpace(releaseNote)
	if releaserUserID == 0 || releaser == "" || utf8.RuneCountInString(releaser) > 64 {
		return nil, invalid("无法识别当前解除冻结审批人身份或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读预查 batch_id，避免事务内非加锁首查过早固化 ReadView；事务内严格按 ArchiveBatch -> LegalHold -> DestroyRequest 顺序加行锁。
	var probe LegalHold
	if err := httputil.ApplyPlantScope(db.Model(&LegalHold{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated LegalHold
	err := db.Transaction(func(tx *gorm.DB) error {
		var batch ArchiveBatch
		if err := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ? AND plant_id = ?", probe.BatchID, probe.PlantID).Error; err != nil {
			return err
		}

		var hold LegalHold
		if err := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&hold, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if hold.BatchID != batch.ID {
			return conflict("冻结单与归档批次归属关系不一致")
		}
		if hold.Status != HoldStatusActive {
			return conflict("司法保全冻结单当前非生效中状态，不可重复解除")
		}
		if sameActor(releaserUserID, hold.IssuerUserID, releaser, hold.Issuer) {
			return invalid("解除冻结审批人与冻结下达人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", hold.ID, hold.PlantID, HoldStatusActive).
			Updates(map[string]any{
				"status":           HoldStatusReleased,
				"releaser":         releaser,
				"releaser_user_id": releaserUserID,
				"released_at":      now,
				"release_note":     releaseNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("司法保全冻结单状态已变化，请刷新后重试")
		}

		// 以 FOR UPDATE 当前读统计剩余生效冻结单，杜绝 REPEATABLE READ 快照读漏见并发冻结单。
		var remainingHolds []LegalHold
		if err := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND batch_id = ? AND status = ?", hold.PlantID, batch.ID, HoldStatusActive).
			Find(&remainingHolds).Error; err != nil {
			return err
		}
		if len(remainingHolds) == 0 && batch.Status == BatchStatusFrozen {
			// 检查该批次是否存在待审批销毁申请：存在则恢复为「待销毁」，否则恢复为「留存保护中」。
			var pendingReqs []DestroyRequest
			if err := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id").
				Where("plant_id = ? AND batch_id = ? AND status = ?", hold.PlantID, batch.ID, DestroyStatusPending).
				Find(&pendingReqs).Error; err != nil {
				return err
			}
			nextStatus := BatchStatusProtected
			if len(pendingReqs) > 0 {
				nextStatus = BatchStatusPendingDestroy
			}
			resBatch := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", batch.ID, batch.PlantID, BatchStatusFrozen).
				Update("status", nextStatus)
			if resBatch.Error != nil {
				return resBatch.Error
			}
			if resBatch.RowsAffected != 1 {
				return conflict("归档批次状态已变化，无法恢复解冻后状态")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", hold.ID, hold.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateDestroyRequest 提交期满销毁申请，严格校验非冻结、无生效冻结单、已到期(now >= retain_until)与同批次无重复待审批单。
func CreateDestroyRequest(db *gorm.DB, row *DestroyRequest, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("销毁申请参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.Method = strings.TrimSpace(row.Method)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.BatchID == 0 || row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("关联归档批次与销毁申请单号不能为空且单号不超过64个字符")
	}
	if !validDestroyMethod(row.Method) {
		return invalid("销毁方式无效，须为物理消磁、密码擦除或受控覆写")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前销毁申请人身份或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	row.ID = 0
	row.Status = DestroyStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 严格锁序：ArchiveBatch -> LegalHold -> DestroyRequest
		var batch ArchiveBatch
		if err := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ? AND plant_id = ?", row.BatchID, row.PlantID).Error; err != nil {
			return err
		}
		if batch.Status == BatchStatusDestroyed {
			return conflict("该归档批次已销毁，禁止重复发起销毁申请")
		}
		if batch.Status == BatchStatusFrozen {
			return conflict("该归档批次处于司法保全冻结状态，禁止申请销毁")
		}

		var activeHolds []LegalHold
		if err := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND batch_id = ? AND status = ?", row.PlantID, batch.ID, HoldStatusActive).
			Find(&activeHolds).Error; err != nil {
			return err
		}
		if len(activeHolds) > 0 {
			return conflict("该归档批次存在生效中的司法保全冻结单，禁止申请销毁")
		}

		if batch.RetainUntil == nil || now.Before(batch.RetainUntil.UTC()) {
			return invalid("该归档批次尚在留存保护期内，未到期严禁销毁")
		}

		var pendingReqs []DestroyRequest
		if err := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND batch_id = ? AND status = ?", row.PlantID, batch.ID, DestroyStatusPending).
			Find(&pendingReqs).Error; err != nil {
			return err
		}
		if len(pendingReqs) > 0 {
			return conflict("该归档批次已存在待审批的销毁申请单，禁止重复提交")
		}

		var existingCerts []DestroyCert
		if err := httputil.ApplyPlantScope(tx.Model(&DestroyCert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND batch_id = ?", row.PlantID, batch.ID).
			Find(&existingCerts).Error; err != nil {
			return err
		}
		if len(existingCerts) > 0 {
			return conflict("该归档批次已颁发销毁电子存证，禁止重复申请")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("销毁申请单号已存在")
			}
			return err
		}

		if batch.Status == BatchStatusProtected {
			res := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", batch.ID, batch.PlantID, BatchStatusProtected).
				Update("status", BatchStatusPendingDestroy)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("归档批次状态已变化，无法置为待销毁")
			}
		}
		return nil
	})
}

// ApproveDestroyRequest 异人双签核准销毁申请：严格按 ArchiveBatch -> LegalHold -> DestroyRequest 加行锁，再次复核无生效冻结单且已到期，原子更新申请为已核准、批次为已销毁并颁发唯一 DestroyCert。
func ApproveDestroyRequest(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*DestroyRequest, *DestroyCert, error) {
	if db == nil {
		return nil, nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, nil, invalid("销毁申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, nil, invalid("无法识别当前双签审批人身份或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读预查 batch_id，避免事务内非加锁首查过早固化 ReadView；事务内严格按 ArchiveBatch -> LegalHold -> DestroyRequest 顺序加行锁。
	var probe DestroyRequest
	if err := httputil.ApplyPlantScope(db.Model(&DestroyRequest{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, nil, err
	}

	var updated DestroyRequest
	var issuedCert DestroyCert
	err := db.Transaction(func(tx *gorm.DB) error {
		var batch ArchiveBatch
		if err := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ? AND plant_id = ?", probe.BatchID, probe.PlantID).Error; err != nil {
			return err
		}

		var activeHolds []LegalHold
		if err := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND batch_id = ? AND status = ?", probe.PlantID, batch.ID, HoldStatusActive).
			Find(&activeHolds).Error; err != nil {
			return err
		}

		var req DestroyRequest
		if err := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.BatchID != batch.ID {
			return conflict("销毁申请与归档批次归属关系不一致")
		}
		if req.Status != DestroyStatusPending {
			return conflict("销毁申请单当前非待审批状态，不可重复审批")
		}
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("销毁双签审批人与申请人必须为不同人员")
		}
		if batch.Status == BatchStatusDestroyed {
			return conflict("该归档批次已销毁，禁止重复核准")
		}
		if batch.Status == BatchStatusFrozen || len(activeHolds) > 0 {
			return conflict("该归档批次存在生效中的司法保全冻结，禁止核准销毁")
		}
		if batch.RetainUntil == nil || now.Before(batch.RetainUntil.UTC()) {
			return invalid("该归档批次留存保护期尚未届满，禁止核准销毁")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, DestroyStatusPending).
			Updates(map[string]any{
				"status":           DestroyStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("销毁申请单状态已变化，请刷新后重试")
		}

		resBatch := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status IN ?", batch.ID, batch.PlantID, []string{BatchStatusProtected, BatchStatusPendingDestroy}).
			Update("status", BatchStatusDestroyed)
		if resBatch.Error != nil {
			return resBatch.Error
		}
		if resBatch.RowsAffected != 1 {
			return conflict("归档批次状态已变化，无法置为已销毁")
		}

		req.Approver = approver
		req.ApproverUserID = approverUserID
		req.ApprovedAt = &now
		req.Status = DestroyStatusApproved
		req.ReviewNote = reviewNote

		certNo := fmt.Sprintf("DA-CERT-%d-%06d", req.PlantID, req.ID)
		digest := computeDestroyDigest(batch, req, certNo, approver, now)
		issuedAt := now
		issuedCert = DestroyCert{
			PlantID:      req.PlantID,
			CertNo:       certNo,
			BatchID:      batch.ID,
			ReqID:        req.ID,
			BatchNo:      batch.BatchNo,
			Method:       req.Method,
			DigestSHA256: digest,
			IssuedAt:     &issuedAt,
			Issuer:       approver,
			IssuerUserID: approverUserID,
		}
		if err := tx.Create(&issuedCert).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该归档批次或申请单已颁发销毁电子存证，严禁重复发证")
			}
			return err
		}

		return httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &updated, &issuedCert, nil
}

// RejectDestroyRequest 异人双签驳回销毁申请；严格按 ArchiveBatch -> LegalHold -> DestroyRequest 锁序，若批次为待销毁且无生效冻结单与其他待审批申请则恢复为留存保护中。
func RejectDestroyRequest(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*DestroyRequest, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("销毁申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前审批人身份或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读预查 batch_id，避免事务内非加锁首查过早固化 ReadView；事务内严格按 ArchiveBatch -> LegalHold -> DestroyRequest 顺序加行锁。
	var probe DestroyRequest
	if err := httputil.ApplyPlantScope(db.Model(&DestroyRequest{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated DestroyRequest
	err := db.Transaction(func(tx *gorm.DB) error {
		var batch ArchiveBatch
		if err := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ? AND plant_id = ?", probe.BatchID, probe.PlantID).Error; err != nil {
			return err
		}

		var activeHolds []LegalHold
		if err := httputil.ApplyPlantScope(tx.Model(&LegalHold{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND batch_id = ? AND status = ?", probe.PlantID, batch.ID, HoldStatusActive).
			Find(&activeHolds).Error; err != nil {
			return err
		}

		var req DestroyRequest
		if err := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.BatchID != batch.ID {
			return conflict("销毁申请与归档批次归属关系不一致")
		}
		if req.Status != DestroyStatusPending {
			return conflict("销毁申请单当前非待审批状态，不可驳回")
		}
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("销毁审批人与申请人必须为不同人员")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, DestroyStatusPending).
			Updates(map[string]any{
				"status":           DestroyStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("销毁申请单状态已变化，请刷新后重试")
		}

		if batch.Status == BatchStatusPendingDestroy && len(activeHolds) == 0 {
			var pendingReqs []DestroyRequest
			if err := httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id").
				Where("plant_id = ? AND batch_id = ? AND status = ?", req.PlantID, batch.ID, DestroyStatusPending).
				Find(&pendingReqs).Error; err != nil {
				return err
			}
			if len(pendingReqs) == 0 {
				resBatch := httputil.ApplyPlantScope(tx.Model(&ArchiveBatch{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ? AND status = ?", batch.ID, batch.PlantID, BatchStatusPendingDestroy).
					Update("status", BatchStatusProtected)
				if resBatch.Error != nil {
					return resBatch.Error
				}
				if resBatch.RowsAffected != 1 {
					return conflict("归档批次状态已变化，无法恢复为留存保护中")
				}
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&DestroyRequest{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
