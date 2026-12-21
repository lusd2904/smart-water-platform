package eamlease

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	GearStatusAvailable      = "在库可借"
	GearStatusLoaned         = "已出借"
	GearStatusInspectLocked  = "检定超期锁借"
	GearStatusRepairDisabled = "待修停用"

	LoanStatusPending  = "待双签出库"
	LoanStatusActive   = "出借中"
	LoanStatusReturned = "已归还"

	ReturnStatusPending = "待复核归库"
	ReturnStatusDone    = "已办结"

	ClaimStatusPending  = "待核销"
	ClaimStatusApproved = "已核销"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 确保特检与抢修专用共享装备池四张业务表存在，并在升级旧表时将 return_check_id 索引升级为唯一索引。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if db.Migrator().HasTable(&GearDamageClaim{}) {
		if indexes, err := db.Migrator().GetIndexes(&GearDamageClaim{}); err == nil {
			for _, idx := range indexes {
				cols := idx.Columns()
				if len(cols) == 1 && strings.EqualFold(cols[0], "return_check_id") {
					if unique, ok := idx.Unique(); !ok || !unique {
						if err := db.Migrator().DropIndex(&GearDamageClaim{}, idx.Name()); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return db.AutoMigrate(&SharedGear{}, &GearLoanOrder{}, &GearReturnCheck{}, &GearDamageClaim{})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validCategory(s string) bool {
	switch strings.TrimSpace(s) {
	case "大流量泵车", "气测仪", "漏点相关仪", "吊装工器具":
		return true
	default:
		return false
	}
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

func inspectExpired(dueAt *time.Time, now time.Time) bool {
	return dueAt != nil && !dueAt.IsZero() && !dueAt.After(now)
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
		strings.Contains(s, "error 1062")
}

// CreateGear 专用装备入库：校验检定到期时间非空，已超期自动置检定超期锁借，否则置在库可借。
func CreateGear(db *gorm.DB, row *SharedGear) error {
	if db == nil || row == nil {
		return invalid("装备参数无效")
	}
	row.GearCode = strings.TrimSpace(row.GearCode)
	row.GearName = strings.TrimSpace(row.GearName)
	row.Category = strings.TrimSpace(row.Category)
	if row.PlantID == 0 || row.GearCode == "" || row.GearName == "" || !validCategory(row.Category) {
		return invalid("专用装备基础信息无效")
	}
	if row.InspectDueAt == nil || row.InspectDueAt.IsZero() {
		return invalid("检定到期时间不能为空")
	}
	dueUTC := row.InspectDueAt.UTC()
	row.InspectDueAt = &dueUTC
	row.ID = 0
	if inspectExpired(row.InspectDueAt, time.Now().UTC()) {
		row.Status = GearStatusInspectLocked
	} else {
		row.Status = GearStatusAvailable
	}
	return db.Create(row).Error
}

// CreateLoan 提交跨厂装备出借申请：校验装备在库可借与预计归还时间有效；发现检定超期则原子落库检定超期锁借并于事务外返回业务错误。
func CreateLoan(db *gorm.DB, row *GearLoanOrder) error {
	if db == nil || row == nil {
		return invalid("借用申请参数无效")
	}
	row.LoanNo = strings.TrimSpace(row.LoanNo)
	row.Purpose = strings.TrimSpace(row.Purpose)
	row.Borrower = strings.TrimSpace(row.Borrower)
	if row.PlantID == 0 || row.GearID == 0 || row.BorrowerPlantID == 0 || row.LoanNo == "" || row.Purpose == "" || row.Borrower == "" || row.BorrowerUserID == 0 {
		return invalid("借用申请基础信息不完整")
	}
	now := time.Now().UTC()
	if row.DueReturnAt == nil || row.DueReturnAt.IsZero() || !row.DueReturnAt.After(now) {
		return invalid("预计归还时间必须晚于当前时间")
	}
	dueUTC := row.DueReturnAt.UTC()
	row.DueReturnAt = &dueUTC
	row.ID = 0
	row.Status = LoanStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReturnedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var gear SharedGear
		if e := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&gear, "id = ? AND plant_id = ?", row.GearID, row.PlantID).Error; e != nil {
			return e
		}
		if gear.Status == GearStatusInspectLocked {
			return invalid("该装备处于检定超期锁借状态，禁止申请出借")
		}
		if gear.Status != GearStatusAvailable {
			return invalid("该装备当前非在库可借状态，禁止申请出借")
		}
		if gear.InspectDueAt == nil || gear.InspectDueAt.IsZero() || inspectExpired(gear.InspectDueAt, now) {
			res := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ?", gear.ID, gear.PlantID, GearStatusAvailable).
				Update("status", GearStatusInspectLocked)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("装备状态已变化，请刷新后重试")
			}
			blocked = invalid("装备检定已超期，已自动锁定禁止出借")
			return nil
		}
		return tx.Create(row).Error
	})
	if err != nil {
		return err
	}
	return blocked
}

// ApproveLoan 异人双签审批出库：复检检定效期（超期先提交锁借再报错），校验异人双签，先条件原子占库装备再条件更新借用单。
func ApproveLoan(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("借用单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverUserID == 0 {
		return invalid("无法识别当前双签审批人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var loan GearLoanOrder
		if e := httputil.ApplyPlantScope(tx.Model(&GearLoanOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&loan, "id = ?", id).Error; e != nil {
			return e
		}
		if loan.Status != LoanStatusPending {
			return conflict("借用单当前状态不可审批出库")
		}
		if sameActor(approverUserID, loan.BorrowerUserID, approver, loan.Borrower) {
			return invalid("双签审批人必须与借用申请人不同")
		}

		var gear SharedGear
		if e := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&gear, "id = ? AND plant_id = ?", loan.GearID, loan.PlantID).Error; e != nil {
			return e
		}
		if gear.Status == GearStatusInspectLocked {
			return invalid("装备处于检定超期锁借状态，禁止审批出库")
		}
		if gear.Status != GearStatusAvailable {
			return conflict("装备已被占库或当前不可出借")
		}
		if gear.InspectDueAt == nil || gear.InspectDueAt.IsZero() || inspectExpired(gear.InspectDueAt, at.UTC()) {
			res := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", gear.ID, loan.PlantID, GearStatusAvailable).
				Update("status", GearStatusInspectLocked)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("装备状态已变化，请刷新后重试")
			}
			blocked = invalid("装备检定已超期，已自动锁定禁止出库")
			return nil
		}

		// 先条件原子占库装备，彻底杜绝多条待审批借单并发抢占同一台装备。
		gearRes := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", gear.ID, loan.PlantID, GearStatusAvailable).
			Update("status", GearStatusLoaned)
		if gearRes.Error != nil {
			return gearRes.Error
		}
		if gearRes.RowsAffected != 1 {
			return conflict("装备已被其他借用单抢占出库")
		}

		approvedAt := at.UTC()
		loanRes := httputil.ApplyPlantScope(tx.Model(&GearLoanOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", loan.ID, loan.PlantID, LoanStatusPending).
			Updates(map[string]any{
				"status":           LoanStatusActive,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &approvedAt,
			})
		if loanRes.Error != nil {
			return loanRes.Error
		}
		if loanRes.RowsAffected != 1 {
			return conflict("借用单状态已变化，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}

// CreateReturn 登记跨厂归还验收单：校验同厂站借用单处于出借中、检验时间不晚于当前+1m、损坏时损坏说明非空。
func CreateReturn(db *gorm.DB, row *GearReturnCheck) error {
	if db == nil || row == nil {
		return invalid("归还检验参数无效")
	}
	row.CheckNo = strings.TrimSpace(row.CheckNo)
	row.DamageNote = strings.TrimSpace(row.DamageNote)
	row.Inspector = strings.TrimSpace(row.Inspector)
	if row.PlantID == 0 || row.LoanID == 0 || row.CheckNo == "" || row.Inspector == "" || row.InspectorUserID == 0 {
		return invalid("归还检验单基础信息不完整")
	}
	if !row.Intact && row.DamageNote == "" {
		return invalid("装备损坏归还必须填写损坏情况说明")
	}
	now := time.Now().UTC()
	if row.CheckedAt == nil || row.CheckedAt.IsZero() {
		t := now
		row.CheckedAt = &t
	} else if row.CheckedAt.After(now.Add(time.Minute)) {
		return invalid("归还检验时间不得晚于当前时间")
	} else {
		t := row.CheckedAt.UTC()
		row.CheckedAt = &t
	}

	row.ID = 0
	row.Status = ReturnStatusPending
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var loan GearLoanOrder
		if e := httputil.ApplyPlantScope(tx.Model(&GearLoanOrder{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&loan, "id = ? AND plant_id = ?", row.LoanID, row.PlantID).Error; e != nil {
			return e
		}
		if loan.Status != LoanStatusActive {
			return invalid("仅出借中的借用单允许登记归还检验")
		}
		if row.GearID != 0 && row.GearID != loan.GearID {
			return invalid("归还检验装备与借用单不匹配")
		}
		row.GearID = loan.GearID
		return tx.Create(row).Error
	})
}

// VerifyReturn 异人复核归库：校验异人复核，原子办结归还单、标记借用单已归还，并依完好状态与检定效期更新装备状态。
func VerifyReturn(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("归还检验单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" || reviewerUserID == 0 {
		return invalid("无法识别当前归库复核人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("复核时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var ret GearReturnCheck
		if e := httputil.ApplyPlantScope(tx.Model(&GearReturnCheck{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ret, "id = ?", id).Error; e != nil {
			return e
		}
		if ret.Status != ReturnStatusPending {
			return conflict("归还检验单当前状态不可复核")
		}
		if sameActor(reviewerUserID, ret.InspectorUserID, reviewer, ret.Inspector) {
			return invalid("归库复核人必须与归还检验人不同")
		}

		var loan GearLoanOrder
		if e := httputil.ApplyPlantScope(tx.Model(&GearLoanOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&loan, "id = ? AND plant_id = ?", ret.LoanID, ret.PlantID).Error; e != nil {
			return e
		}
		if loan.Status != LoanStatusActive {
			return conflict("关联借用单已归还或状态异常")
		}

		var gear SharedGear
		if e := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&gear, "id = ? AND plant_id = ?", ret.GearID, ret.PlantID).Error; e != nil {
			return e
		}
		if gear.Status != GearStatusLoaned {
			return conflict("关联装备当前非已出借状态")
		}

		verifiedAt := at.UTC()
		retRes := httputil.ApplyPlantScope(tx.Model(&GearReturnCheck{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ret.ID, ret.PlantID, ReturnStatusPending).
			Updates(map[string]any{
				"status":           ReturnStatusDone,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerUserID,
				"verified_at":      &verifiedAt,
			})
		if retRes.Error != nil {
			return retRes.Error
		}
		if retRes.RowsAffected != 1 {
			return conflict("归还检验单状态已变化")
		}

		loanRes := httputil.ApplyPlantScope(tx.Model(&GearLoanOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", loan.ID, ret.PlantID, LoanStatusActive).
			Updates(map[string]any{
				"status":      LoanStatusReturned,
				"returned_at": &verifiedAt,
			})
		if loanRes.Error != nil {
			return loanRes.Error
		}
		if loanRes.RowsAffected != 1 {
			return conflict("借用单状态已变化")
		}

		nextGearStatus := GearStatusAvailable
		if !ret.Intact {
			nextGearStatus = GearStatusRepairDisabled
		} else if inspectExpired(gear.InspectDueAt, verifiedAt) {
			nextGearStatus = GearStatusInspectLocked
		}
		gearRes := httputil.ApplyPlantScope(tx.Model(&SharedGear{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", gear.ID, ret.PlantID, GearStatusLoaned).
			Update("status", nextGearStatus)
		if gearRes.Error != nil {
			return gearRes.Error
		}
		if gearRes.RowsAffected != 1 {
			return conflict("装备状态已变化")
		}
		return nil
	})
}

// CreateClaim 提交损坏定责赔偿单：校验同厂站归还单已办结且存在损坏、维修定损金额大于 0。
func CreateClaim(db *gorm.DB, row *GearDamageClaim) error {
	if db == nil || row == nil {
		return invalid("定责赔偿参数无效")
	}
	row.ClaimNo = strings.TrimSpace(row.ClaimNo)
	row.LiableUnit = strings.TrimSpace(row.LiableUnit)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.ReturnCheckID == 0 || row.ClaimNo == "" || row.LiableUnit == "" || row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("定责赔偿基础信息不完整")
	}
	if !finite(row.RepairYuan) || row.RepairYuan <= 0 || row.RepairYuan > 1e11 {
		return invalid("维修定损金额必须大于 0 且不超过合理上限")
	}
	row.RepairYuan = httputil.Round2(row.RepairYuan)
	if row.RepairYuan <= 0 {
		return invalid("维修定损金额必须大于 0")
	}
	row.ID = 0
	row.Status = ClaimStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var ret GearReturnCheck
		if e := httputil.ApplyPlantScope(tx.Model(&GearReturnCheck{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ret, "id = ? AND plant_id = ?", row.ReturnCheckID, row.PlantID).Error; e != nil {
			return e
		}
		if ret.Status != ReturnStatusDone || ret.Intact {
			return invalid("仅已办结且存在损坏的归还检验单允许发起损坏定责赔偿")
		}
		if row.GearID != 0 && row.GearID != ret.GearID {
			return invalid("损坏定责装备与归还检验单不匹配")
		}
		var existing GearDamageClaim
		if e := tx.Unscoped().Model(&GearDamageClaim{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("return_check_id = ?", row.ReturnCheckID).
			Limit(1).
			Take(&existing).Error; e == nil {
			return conflict("该损坏归还检验单已存在定责赔偿单，禁止重复发起索赔")
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		row.GearID = ret.GearID
		if e := tx.Create(row).Error; e != nil {
			if isDuplicateErr(e) {
				return conflict("定责单号或关联归还检验单已存在索赔记录，请勿重复提交")
			}
			return e
		}
		return nil
	})
}

// ApproveClaim 损坏定责赔偿异人双签核销。
func ApproveClaim(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("定责赔偿单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverUserID == 0 {
		return invalid("无法识别当前核销审批人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("核销时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var claim GearDamageClaim
		if e := httputil.ApplyPlantScope(tx.Model(&GearDamageClaim{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&claim, "id = ?", id).Error; e != nil {
			return e
		}
		if claim.Status != ClaimStatusPending {
			return conflict("定责赔偿单当前状态不可核销")
		}
		if sameActor(approverUserID, claim.ProposerUserID, approver, claim.Proposer) {
			return invalid("核销审批人必须与定责提报人不同")
		}
		approvedAt := at.UTC()
		res := httputil.ApplyPlantScope(tx.Model(&GearDamageClaim{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", claim.ID, claim.PlantID, ClaimStatusPending).
			Updates(map[string]any{
				"status":           ClaimStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("定责赔偿单状态已变化")
		}
		return nil
	})
}
