package citizenopen

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	SessionStatusOpen      = "报名中"
	SessionStatusFull      = "已满员"
	SessionStatusReleased  = "安全放行"
	SessionStatusClosed    = "已结案"
	SessionStatusCancelled = "已取消"

	BookingStatusBooked    = "已预约"
	BookingStatusEntered   = "已入场"
	BookingStatusCancelled = "已取消"

	SignoffStatusPending  = "待双签"
	SignoffStatusReleased = "已放行"

	FeedbackStatusPending  = "待回访"
	FeedbackStatusArchived = "已归档"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(s string) error  { return requestError{code: http.StatusBadRequest, message: s} }
func conflict(s string) error { return requestError{code: http.StatusConflict, message: s} }
func denied(s string) error   { return requestError{code: http.StatusForbidden, message: s} }

var writeMu sync.Mutex

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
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
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "error 1062")
}

// EnsureSchema 自动迁移 T80-01 水厂公众开放日四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&OpenSession{}, &OpenBooking{}, &SafetyBriefSignoff{}, &OpenFeedback{})
}

// CreateSession 新增水厂公众开放日场次，服务端强制初始化剩余座位数与报名中状态。
func CreateSession(db *gorm.DB, row *OpenSession, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.SessionCode = strings.TrimSpace(row.SessionCode)
	row.Title = strings.TrimSpace(row.Title)
	row.LeadGuide = strings.TrimSpace(row.LeadGuide)
	if row.SessionCode == "" || row.Title == "" || row.LeadGuide == "" {
		return invalid("场次编号、开放主题与带队讲解员均不能为空")
	}
	if row.MaxCapacity <= 0 {
		return invalid("最大接待容量必须大于 0")
	}
	if row.OpenDate == nil || row.OpenDate.IsZero() {
		return invalid("开放日期时间不能为空")
	}
	row.ID = 0
	row.RemainingSeats = row.MaxCapacity
	row.Status = SessionStatusOpen

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("场次编号已存在")
		}
		return err
	}
	return nil
}

// CreateBooking 原子扣减同厂站开放场次剩余名额并登记团体预约，严禁超卖或负余位。
func CreateBooking(db *gorm.DB, row *OpenBooking, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.BookingNo = strings.TrimSpace(row.BookingNo)
	row.GroupName = strings.TrimSpace(row.GroupName)
	row.ContactName = strings.TrimSpace(row.ContactName)
	row.ContactPhone = strings.TrimSpace(row.ContactPhone)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.SessionID == 0 || row.BookingNo == "" || row.GroupName == "" || row.ContactName == "" || row.ContactPhone == "" {
		return invalid("关联场次、预约单号、团体名称、联系人与联系电话均不能为空")
	}
	if row.VisitorCount <= 0 {
		return invalid("参观人数必须大于 0")
	}
	if row.Creator == "" || row.CreatorUserID == 0 {
		return invalid("无法识别当前预约登记人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.BookedAt == nil || row.BookedAt.IsZero() {
		ts := now
		row.BookedAt = &ts
	} else if isFuture(row.BookedAt, now) {
		return invalid("预约时间不得晚于当前时间")
	}
	row.ID = 0
	row.Status = BookingStatusBooked

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var sess OpenSession
		if err := httputil.ApplyPlantScope(tx.Model(&OpenSession{}), "plant_id", plantIDs).
			First(&sess, "id = ? AND plant_id = ?", row.SessionID, row.PlantID).Error; err != nil {
			return err
		}
		// status 置于 remaining_seats 之前，保证 MySQL 8.0（从左到右求值）与 SQLite 行为一致。
		res := tx.Exec(
			"UPDATE t80_co_sessions "+
				"SET status = CASE WHEN remaining_seats - ? = 0 THEN ? ELSE status END, "+
				"remaining_seats = remaining_seats - ?, "+
				"updated_at = ? "+
				"WHERE id = ? AND plant_id = ? AND status = ? AND remaining_seats >= ?",
			row.VisitorCount, SessionStatusFull,
			row.VisitorCount,
			now,
			row.SessionID, row.PlantID, SessionStatusOpen, row.VisitorCount,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("开放场次余位不足或当前非报名中状态")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("预约单号已存在")
			}
			return err
		}
		return nil
	})
}

// CancelBooking 取消已预约状态的团体预约单，并在同一事务内原子退回场次名额。
func CancelBooking(db *gorm.DB, id uint, plantIDs []uint, now time.Time) (*OpenBooking, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var probe OpenBooking
	if err := httputil.ApplyPlantScope(db.Model(&OpenBooking{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}
	var updated OpenBooking
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁父表 t80_co_sessions FOR UPDATE，再锁子表 t80_co_bookings FOR UPDATE，与 ApproveSignoff 锁序完全一致。
		var sess OpenSession
		if err := httputil.ApplyPlantScope(tx.Model(&OpenSession{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sess, "id = ? AND plant_id = ?", probe.SessionID, probe.PlantID).Error; err != nil {
			return err
		}
		var b OpenBooking
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&b, "id = ? AND plant_id = ? AND session_id = ?", probe.ID, probe.PlantID, sess.ID).Error; err != nil {
			return err
		}
		if b.Status != BookingStatusBooked {
			return invalid("仅已预约状态的预约单允许取消")
		}
		res := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", b.ID, b.PlantID, BookingStatusBooked).
			Update("status", BookingStatusCancelled)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("预约单状态已变化，请刷新后重试")
		}
		// 仅当场次未放行且未结案/取消（处于报名中或已满员）且退回后不超过最大容量时原子归还名额。
		res = tx.Exec(
			"UPDATE t80_co_sessions "+
				"SET status = CASE WHEN status = ? THEN ? ELSE status END, "+
				"remaining_seats = remaining_seats + ?, "+
				"updated_at = ? "+
				"WHERE id = ? AND plant_id = ? AND (status = ? OR status = ?) AND remaining_seats + ? <= max_capacity",
			SessionStatusFull, SessionStatusOpen,
			b.VisitorCount,
			now,
			b.SessionID, b.PlantID, SessionStatusOpen, SessionStatusFull, b.VisitorCount,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("场次状态已变化或名额归还超过上限，无法取消预约")
		}
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			First(&updated, "id = ?", b.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateSignoff 提交水厂开放日安全告知放行双签申请。
// 门禁：场次未结案/取消/已放行、至少存在 1 条有效预约；若含未成年人团体则必须 PPEVerified && MinorEscortOk。
func CreateSignoff(db *gorm.DB, row *SafetyBriefSignoff, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.SignoffNo = strings.TrimSpace(row.SignoffNo)
	row.SafetyChecklist = strings.TrimSpace(row.SafetyChecklist)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.SessionID == 0 || row.SignoffNo == "" || row.SafetyChecklist == "" {
		return invalid("关联场次、双签单号与安全告知核查清单均不能为空")
	}
	if row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("无法识别有效的安全放行提请人")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = SignoffStatusPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var sess OpenSession
		if err := httputil.ApplyPlantScope(tx.Model(&OpenSession{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sess, "id = ? AND plant_id = ?", row.SessionID, row.PlantID).Error; err != nil {
			return err
		}
		if sess.Status == SessionStatusClosed || sess.Status == SessionStatusCancelled {
			return invalid("当前场次已结案或已取消，不可提交安全放行申请")
		}
		if sess.Status == SessionStatusReleased {
			return invalid("当前场次已完成安全放行，无需重复提交")
		}
		var activeCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("plant_id = ? AND session_id = ? AND status = ?", row.PlantID, row.SessionID, BookingStatusBooked).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount == 0 {
			return invalid("当前场次尚无有效预约，禁止提交安全放行申请")
		}
		var minorCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("plant_id = ? AND session_id = ? AND status = ? AND has_minors = ?", row.PlantID, row.SessionID, BookingStatusBooked, true).
			Count(&minorCount).Error; err != nil {
			return err
		}
		if minorCount > 0 && (!row.PPEVerified || !row.MinorEscortOk) {
			return invalid("该场次含未成年人参观团体，必须完成防护装备核验与未成年人专人护送确认")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("安全双签单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveSignoff 异人双签批准安全放行，同事务将场次更新为安全放行并将该场次所有已预约单更新为已入场。
func ApproveSignoff(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*SafetyBriefSignoff, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别有效的安全放行审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated SafetyBriefSignoff
	err := db.Transaction(func(tx *gorm.DB) error {
		var sf SafetyBriefSignoff
		if err := httputil.ApplyPlantScope(tx.Model(&SafetyBriefSignoff{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sf, "id = ?", id).Error; err != nil {
			return err
		}
		if sf.Status != SignoffStatusPending {
			return invalid("安全双签单当前状态不可放行")
		}
		if sf.ProposerUserID == 0 {
			return invalid("提请人身份编号缺失，无法完成异人双签校验")
		}
		if sameActor(approverID, sf.ProposerUserID, approver, sf.Proposer) {
			return invalid("安全放行审批人与提请人必须为不同人员")
		}
		var sess OpenSession
		if err := httputil.ApplyPlantScope(tx.Model(&OpenSession{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sess, "id = ? AND plant_id = ?", sf.SessionID, sf.PlantID).Error; err != nil {
			return err
		}
		if sess.Status != SessionStatusOpen && sess.Status != SessionStatusFull {
			return invalid("关联场次当前状态不可执行安全放行")
		}
		var activeCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("plant_id = ? AND session_id = ? AND status = ?", sf.PlantID, sf.SessionID, BookingStatusBooked).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount == 0 {
			return invalid("该场次当前无有效预约，无法放行")
		}
		var minorCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("plant_id = ? AND session_id = ? AND status = ? AND has_minors = ?", sf.PlantID, sf.SessionID, BookingStatusBooked, true).
			Count(&minorCount).Error; err != nil {
			return err
		}
		if minorCount > 0 && (!sf.PPEVerified || !sf.MinorEscortOk) {
			return invalid("该场次含未成年人参观团体，缺少防护装备核验或未成年人专人护送确认，禁止放行")
		}
		res := httputil.ApplyPlantScope(tx.Model(&SafetyBriefSignoff{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", sf.ID, sf.PlantID, SignoffStatusPending).
			Updates(map[string]any{
				"status":           SignoffStatusReleased,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("安全双签单状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&OpenSession{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND (status = ? OR status = ?)", sf.SessionID, sf.PlantID, SessionStatusOpen, SessionStatusFull).
			Update("status", SessionStatusReleased)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("关联场次状态已变化，无法更新为安全放行")
		}
		res = httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Where("plant_id = ? AND session_id = ? AND status = ?", sf.PlantID, sf.SessionID, BookingStatusBooked).
			Update("status", BookingStatusEntered)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return conflict("预约状态已变化，未能推进团体入场")
		}
		if err := httputil.ApplyPlantScope(tx.Model(&SafetyBriefSignoff{}), "plant_id", plantIDs).
			First(&updated, "id = ?", sf.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateFeedback 提交已入场同厂站预约单的科普满意度回访记录。
func CreateFeedback(db *gorm.DB, row *OpenFeedback, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.FeedbackNo = strings.TrimSpace(row.FeedbackNo)
	row.Comment = strings.TrimSpace(row.Comment)
	if row.BookingID == 0 || row.FeedbackNo == "" {
		return invalid("关联预约单与回访单号不能为空")
	}
	if row.Rating < 1 || row.Rating > 5 {
		return invalid("科普满意度评分必须为 1 至 5 分")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.SubmittedAt == nil || row.SubmittedAt.IsZero() {
		ts := now
		row.SubmittedAt = &ts
	} else if isFuture(row.SubmittedAt, now) {
		return invalid("回访提交时间不得晚于当前时间")
	}
	row.ID = 0
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.Status = FeedbackStatusPending
	row.ArchivedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var b OpenBooking
		if err := httputil.ApplyPlantScope(tx.Model(&OpenBooking{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&b, "id = ? AND plant_id = ?", row.BookingID, row.PlantID).Error; err != nil {
			return err
		}
		if b.Status != BookingStatusEntered {
			return invalid("仅已入场状态的预约单允许提交科普满意度回访")
		}
		if row.SessionID > 0 && row.SessionID != b.SessionID {
			return invalid("所选场次与预约单归属不一致")
		}
		row.SessionID = b.SessionID
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("回访单号已存在")
			}
			return err
		}
		return nil
	})
}

// ArchiveFeedback 审核归档同厂站待回访状态的科普满意度记录。
func ArchiveFeedback(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) (*OpenFeedback, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" || reviewerID == 0 {
		return nil, invalid("无法识别当前回访归档人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated OpenFeedback
	err := db.Transaction(func(tx *gorm.DB) error {
		var fb OpenFeedback
		if err := httputil.ApplyPlantScope(tx.Model(&OpenFeedback{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&fb, "id = ?", id).Error; err != nil {
			return err
		}
		if fb.Status != FeedbackStatusPending {
			return invalid("科普回访记录当前状态不可归档")
		}
		res := httputil.ApplyPlantScope(tx.Model(&OpenFeedback{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", fb.ID, fb.PlantID, FeedbackStatusPending).
			Updates(map[string]any{
				"status":           FeedbackStatusArchived,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"archived_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("回访记录状态已变化，请刷新后重试")
		}
		if err := httputil.ApplyPlantScope(tx.Model(&OpenFeedback{}), "plant_id", plantIDs).
			First(&updated, "id = ?", fb.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
