package dataexport

import (
	"errors"
	"fmt"
	"net/http"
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

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// writeMu 配合事务内严格全局锁序（ExportDataset -> ExportOrder -> LeakIncident -> DatasetUnfreezeReq）
// 削峰并序列化 SQLite 单写连接，核心一致性由事务行锁与条件原子更新共同保证。
var writeMu sync.Mutex

// EnsureSchema 初始化政务涉敏数据导出水印门禁领域四张表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ExportDataset{}, &ExportOrder{}, &LeakIncident{}, &DatasetUnfreezeReq{})
}

func normNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func validDomainName(s string) bool {
	switch strings.TrimSpace(s) {
	case DomainSCADA, DomainMarketing, DomainFinance, DomainBasin:
		return true
	default:
		return false
	}
}

func validSecLevel(s string) bool {
	switch strings.TrimSpace(s) {
	case SecLevelNormal, SecLevelImportant, SecLevelCore:
		return true
	default:
		return false
	}
}

func validSeverity(s string) bool {
	switch strings.TrimSpace(s) {
	case SeverityMinor, SeverityMajor:
		return true
	default:
		return false
	}
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && t.After(now.Add(time.Minute))
}

func sameActor(actorID, otherID uint, actorName, otherName string) bool {
	if actorID == 0 || strings.TrimSpace(actorName) == "" {
		return true
	}
	if otherID > 0 && actorID == otherID {
		return true
	}
	a, b := strings.TrimSpace(actorName), strings.TrimSpace(otherName)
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

// CreateDataset 登记涉敏可导出政务数据集目录台账；当密级为重要或核心时，服务端强制开启脱敏水印门禁。
func CreateDataset(db *gorm.DB, row *ExportDataset, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("涉敏数据集参数不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}

	row.DatasetCode = strings.TrimSpace(row.DatasetCode)
	row.DatasetName = strings.TrimSpace(row.DatasetName)
	row.DomainName = strings.TrimSpace(row.DomainName)
	row.SecLevel = strings.TrimSpace(row.SecLevel)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.DatasetCode == "" || utf8.RuneCountInString(row.DatasetCode) > 64 {
		return invalid("数据集编码不能为空且不超过64个字符")
	}
	if row.DatasetName == "" {
		row.DatasetName = row.DatasetCode
	}
	if utf8.RuneCountInString(row.DatasetName) > 128 {
		return invalid("数据集名称不能超过128个字符")
	}
	if !validDomainName(row.DomainName) {
		return invalid("业务域无效，须为水厂SCADA、营销户表、财务票据或流域监测")
	}
	if !validSecLevel(row.SecLevel) {
		return invalid("数据密级无效，须为一般、重要或核心")
	}
	if row.MaxRowsPerExport < 1 {
		return invalid("单次最大导出行数必须大于等于 1")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前建档操作人身份或姓名超过64个字符")
	}

	// 服务端强制：重要或核心密级数据集一律开启脱敏水印门禁，严禁信任前端勾选状态。
	if row.SecLevel == SecLevelImportant || row.SecLevel == SecLevelCore {
		row.RequireWatermark = true
	}

	row.ID = 0
	row.Status = DatasetStatusOpen
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("数据集编码已存在，请勿重复提交")
		}
		return err
	}
	return nil
}

// CreateOrder 发起批量数据导出审批与下载次数配额单；校验所属数据集处于开放审批状态且导出行数未超上限。
func CreateOrder(db *gorm.DB, row *ExportOrder, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("导出审批单参数不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}

	now = normNow(now)
	row.OrderNo = strings.TrimSpace(row.OrderNo)
	row.TargetOrg = strings.TrimSpace(row.TargetOrg)
	row.WatermarkCode = strings.TrimSpace(row.WatermarkCode)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.DatasetID == 0 {
		return invalid("必须指定关联涉敏数据集")
	}
	if row.OrderNo == "" || utf8.RuneCountInString(row.OrderNo) > 64 {
		return invalid("导出单号不能为空且不超过64个字符")
	}
	if row.TargetOrg == "" || utf8.RuneCountInString(row.TargetOrg) > 128 {
		return invalid("数据接收单位不能为空且不超过128个字符")
	}
	if row.RowCount < 1 {
		return invalid("申请导出行数必须大于等于 1")
	}
	if utf8.RuneCountInString(row.WatermarkCode) > 64 {
		return invalid("数字水印编码不能超过64个字符")
	}
	if row.MaxDownloads < MinMaxDownloads || row.MaxDownloads > MaxMaxDownloads {
		return invalid(fmt.Sprintf("允许下载次数上限必须在 %d 至 %d 次范围内", MinMaxDownloads, MaxMaxDownloads))
	}
	if row.ExpireAt == nil || row.ExpireAt.IsZero() {
		return invalid("必须指定导出有效期截止时间")
	}
	exp := row.ExpireAt.UTC()
	if !exp.After(now) {
		return invalid("导出有效期截止时间必须晚于当前时间")
	}
	row.ExpireAt = &exp

	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前导出申请人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.UsedDownloads = 0
	row.Status = OrderStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：ExportDataset -> ExportOrder
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", row.DatasetID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联涉敏数据集不存在或不属于当前厂站")
			}
			return err
		}
		if ds.Status != DatasetStatusOpen {
			return conflict("目标涉敏数据集处于安全熔断禁出状态，禁止发起批量导出申请")
		}
		if row.RowCount > ds.MaxRowsPerExport {
			return invalid(fmt.Sprintf("申请导出行数（%d）超过该数据集单次导出上限（%d）", row.RowCount, ds.MaxRowsPerExport))
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("导出审批单号已存在，请勿重复提交")
			}
			return err
		}
		return nil
	})
}

// ApproveOrder 核准批量数据导出单：事务外先读 DatasetID，事务内按 ExportDataset -> ExportOrder 锁序
// 校验开放审批、脱敏水印门禁、有效期与异人双签，原子置已核准可下并校验 RowsAffected == 1。
func ApproveOrder(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, reviewNote string, now time.Time) (*ExportOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("导出单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前导出审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外预查 DatasetID 与 PlantID，避免事务内先做非锁定读建立旧快照。
	var probe ExportOrder
	if err := httputil.ApplyPlantScope(db.Model(&ExportOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated ExportOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 事务首条 SQL 即锁 ExportDataset FOR UPDATE，严格遵守 ExportDataset -> ExportOrder 锁序。
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var order ExportOrder
		if err := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if order.DatasetID != ds.ID || order.PlantID != ds.PlantID {
			return conflict("导出单与数据集归属关系不一致")
		}
		if ds.Status != DatasetStatusOpen {
			return conflict("所属涉敏数据集已处于安全熔断禁出状态，禁止核准导出")
		}
		if order.Status != OrderStatusPending {
			return conflict("仅待审批状态的导出单允许执行核准")
		}
		if order.RowCount < 1 || order.RowCount > ds.MaxRowsPerExport {
			return invalid("导出单行数超出所属数据集核定单次上限")
		}
		needWatermark := ds.RequireWatermark || ds.SecLevel == SecLevelImportant || ds.SecLevel == SecLevelCore
		if needWatermark && (!order.MaskVerified || strings.TrimSpace(order.WatermarkCode) == "") {
			return invalid("该数据集强制要求脱敏水印门禁，须完成脱敏核验且具备非空数字水印编码后方可核准")
		}
		if order.ExpireAt == nil || !order.ExpireAt.UTC().After(now) {
			return conflict("导出单已超过有效期截止时间，禁止核准")
		}
		if sameActor(approverUID, order.CreatorUserID, approver, order.Creator) {
			return invalid("导出核准人与导出申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, OrderStatusPending).
			Updates(map[string]any{
				"status":           OrderStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("导出单审批状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", order.ID, order.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectOrder 异人驳回待审批批量数据导出单；驳回人须不同于申请人，校验 RowsAffected == 1。
func RejectOrder(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, reviewNote string, now time.Time) (*ExportOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("导出单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前导出驳回人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe ExportOrder
	if err := httputil.ApplyPlantScope(db.Model(&ExportOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated ExportOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var order ExportOrder
		if err := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if order.DatasetID != ds.ID || order.PlantID != ds.PlantID {
			return conflict("导出单与数据集归属关系不一致")
		}
		if order.Status != OrderStatusPending {
			return conflict("仅待审批状态的导出单允许执行驳回")
		}
		if sameActor(approverUID, order.CreatorUserID, approver, order.Creator) {
			return invalid("导出驳回人与导出申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, OrderStatusPending).
			Updates(map[string]any{
				"status":           OrderStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("导出单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", order.ID, order.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DownloadOrder 执行批量数据下载原子核销：事务外先读 DatasetID，事务内按 ExportDataset -> ExportOrder 锁序
// 校验开放审批、已核准可下、未过期及剩余下载配额，Go 端计算字面量条件更新，严防并发超次下载。
func DownloadOrder(db *gorm.DB, id uint, plantIDs []uint, operator string, operatorUID uint, now time.Time) (*ExportOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("导出单编号无效")
	}
	operator = strings.TrimSpace(operator)
	if operatorUID == 0 || operator == "" || utf8.RuneCountInString(operator) > 64 {
		return nil, invalid("无法识别当前下载操作人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外先读 DatasetID 与 PlantID。
	var probe ExportOrder
	if err := httputil.ApplyPlantScope(db.Model(&ExportOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated ExportOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：ExportDataset -> ExportOrder
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var order ExportOrder
		if err := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if order.DatasetID != ds.ID || order.PlantID != ds.PlantID {
			return conflict("导出单与数据集归属关系不一致")
		}
		if ds.Status != DatasetStatusOpen {
			return conflict("所属涉敏数据集已安全熔断禁出，禁止执行下载")
		}
		if order.Status != OrderStatusApproved {
			return conflict("仅已核准可下状态的导出单允许执行下载核销")
		}
		if order.ExpireAt == nil || !order.ExpireAt.UTC().After(now) {
			return conflict("导出单已过有效期，禁止下载")
		}
		if order.UsedDownloads < 0 || order.UsedDownloads >= order.MaxDownloads {
			return conflict("导出单下载次数配额已耗尽，禁止继续下载")
		}

		// Go 端计算字面量 newUsed 与 newStatus，严禁 MySQL UPDATE SET 多列相互引用。
		newUsed := order.UsedDownloads + 1
		newStatus := OrderStatusApproved
		if newUsed >= order.MaxDownloads {
			newStatus = OrderStatusExhausted
		}

		res := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND used_downloads = ? AND used_downloads < max_downloads",
				order.ID, order.PlantID, OrderStatusApproved, order.UsedDownloads).
			Updates(map[string]any{
				"used_downloads": newUsed,
				"status":         newStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("导出单下载配额核销冲突，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", order.ID, order.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateIncident 上报数据外泄或违规传播水印溯源事件；若级别为严重外泄，事务内按
// ExportDataset -> ExportOrder -> LeakIncident 锁序持久化落库不回滚，原子熔断数据集、单调推进锁基线，
// 并将该数据集下关联的已核准可下导出单原子吊销为安全吊销。
func CreateIncident(db *gorm.DB, row *LeakIncident, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("外泄事件参数不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}

	now = normNow(now)
	row.IncidentNo = strings.TrimSpace(row.IncidentNo)
	row.Severity = strings.TrimSpace(row.Severity)
	row.EvidenceDesc = strings.TrimSpace(row.EvidenceDesc)
	row.Reporter = strings.TrimSpace(row.Reporter)

	if row.DatasetID == 0 {
		return invalid("必须指定关联涉敏数据集")
	}
	if row.IncidentNo == "" || utf8.RuneCountInString(row.IncidentNo) > 64 {
		return invalid("外泄事件单号不能为空且不超过64个字符")
	}
	if !validSeverity(row.Severity) {
		return invalid("外泄事件严重级别无效，须为一般违规或严重外泄")
	}
	if row.EvidenceDesc == "" {
		return invalid("水印溯源证据描述不能为空")
	}
	if row.ReporterUserID == 0 || row.Reporter == "" || utf8.RuneCountInString(row.Reporter) > 64 {
		return invalid("无法识别当前外泄事件上报人身份或姓名超过64个字符")
	}

	if row.DetectedAt == nil || row.DetectedAt.IsZero() {
		ts := now
		row.DetectedAt = &ts
	} else {
		ts := row.DetectedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("外泄发现时间不得晚于当前时间")
		}
		row.DetectedAt = &ts
	}

	row.ID = 0
	row.Status = IncidentStatusPending
	row.Closer = ""
	row.CloserUserID = 0
	row.ClosedAt = nil
	row.CloseNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 严格按全局锁序：ExportDataset -> ExportOrder -> LeakIncident
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", row.DatasetID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联涉敏数据集不存在或不属于当前厂站")
			}
			return err
		}

		if row.OrderID > 0 {
			var ord ExportOrder
			if err := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&ord, "id = ? AND plant_id = ?", row.OrderID, row.PlantID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return invalid("关联导出审批单不存在或不属于当前厂站")
				}
				return err
			}
			if ord.DatasetID != ds.ID {
				return invalid("所选导出审批单与关联涉敏数据集不匹配")
			}
		}

		if row.Severity == SeverityMajor {
			// 在插入 LeakIncident 之前按主键升序锁定关联导出单，严格维持 ExportDataset -> ExportOrder -> LeakIncident 锁序。
			var approvedOrders []ExportOrder
			if err := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("plant_id = ? AND dataset_id = ? AND status = ?", ds.PlantID, ds.ID, OrderStatusApproved).
				Order("id ASC").
				Find(&approvedOrders).Error; err != nil {
				return err
			}
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("外泄事件单号已存在，请勿重复提交")
			}
			return err
		}

		if row.Severity == SeverityMajor {
			nextLockID := row.ID
			if ds.LastLockID > nextLockID {
				nextLockID = ds.LastLockID
			}
			nextLockAt := row.DetectedAt.UTC()
			if ds.LastLockAt != nil && ds.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = ds.LastLockAt.UTC()
			}

			resDS := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ?", ds.ID, ds.PlantID).
				Updates(map[string]any{
					"status":              DatasetStatusFrozen,
					"last_lock_id":        nextLockID,
					"last_lock_at":        nextLockAt,
					"last_locker":         row.Reporter,
					"last_locker_user_id": row.ReporterUserID,
				})
			if resDS.Error != nil {
				return resDS.Error
			}
			if resDS.RowsAffected != 1 {
				return conflict("涉敏数据集安全熔断状态更新冲突")
			}

			// 原子吊销该数据集下所有处于已核准可下状态的导出单（包含指定的关联导出单）。
			resOrd := httputil.ApplyPlantScope(tx.Model(&ExportOrder{}), "plant_id", plantIDs).
				Where("plant_id = ? AND dataset_id = ? AND status = ?", ds.PlantID, ds.ID, OrderStatusApproved).
				Update("status", OrderStatusRevoked)
			if resOrd.Error != nil {
				return resOrd.Error
			}
		}
		return nil
	})
}

// CloseIncident 异人双签核销外泄事件闭环；核销人须不同于上报人，校验 RowsAffected == 1。
func CloseIncident(db *gorm.DB, id uint, plantIDs []uint, closer string, closerUID uint, closeNote string, now time.Time) (*LeakIncident, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("外泄事件编号无效")
	}
	closer = strings.TrimSpace(closer)
	closeNote = strings.TrimSpace(closeNote)
	if closerUID == 0 || closer == "" || utf8.RuneCountInString(closer) > 64 {
		return nil, invalid("无法识别当前外泄事件核销人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe LeakIncident
	if err := httputil.ApplyPlantScope(db.Model(&LeakIncident{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated LeakIncident
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：ExportDataset -> LeakIncident
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var inc LeakIncident
		if err := httputil.ApplyPlantScope(tx.Model(&LeakIncident{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&inc, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if inc.DatasetID != ds.ID || inc.PlantID != ds.PlantID {
			return conflict("外泄事件与数据集归属关系不一致")
		}
		if inc.Status != IncidentStatusPending {
			return conflict("外泄事件当前非待处置状态，不可重复核销")
		}
		if sameActor(closerUID, inc.ReporterUserID, closer, inc.Reporter) {
			return invalid("外泄事件核销人与上报人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&LeakIncident{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", inc.ID, inc.PlantID, IncidentStatusPending).
			Updates(map[string]any{
				"status":         IncidentStatusClosed,
				"closer":         closer,
				"closer_user_id": closerUID,
				"closed_at":      now,
				"close_note":     closeNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("外泄事件核销状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&LeakIncident{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", inc.ID, inc.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateUnfreezeReq 提交熔断数据集整改解封审批单；仅安全熔断禁出数据集允许提交，拦截同 dataset_id 重复待审批单。
func CreateUnfreezeReq(db *gorm.DB, row *DatasetUnfreezeReq, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("解封审批单参数不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}

	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.AuditNote = strings.TrimSpace(row.AuditNote)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.DatasetID == 0 {
		return invalid("必须指定关联熔断数据集")
	}
	if row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("解封申请单号不能为空且不超过64个字符")
	}
	if row.AuditNote == "" {
		return invalid("整改复核说明不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前解封申请人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.Status = UnfreezeStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：ExportDataset -> DatasetUnfreezeReq
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", row.DatasetID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联涉敏数据集不存在或不属于当前厂站")
			}
			return err
		}
		if ds.Status != DatasetStatusFrozen {
			return conflict("仅处于安全熔断禁出状态的数据集允许提交整改解封申请")
		}

		var pending []DatasetUnfreezeReq
		if err := httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND dataset_id = ? AND status = ?", row.PlantID, ds.ID, UnfreezeStatusPending).
			Order("id ASC").
			Find(&pending).Error; err != nil {
			return err
		}
		if len(pending) > 0 {
			return conflict("该熔断数据集已存在待审批的解封申请单，禁止重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("解封申请单号已存在，请勿重复提交")
			}
			return err
		}
		return nil
	})
}

// ApproveUnfreezeReq 核准熔断数据集整改解封：事务外先读 DatasetID，事务首条 SQL 锁 ExportDataset FOR UPDATE，
// 按 ExportDataset -> LeakIncident -> DatasetUnfreezeReq 全锁定当前读校验无任何待处置事件且存在已闭环事件，
// 严格三方异人双签（审批人 != 申请人 且 != 熔断触发人），原子置已核准解封并恢复数据集为开放审批。
func ApproveUnfreezeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, reviewNote string, now time.Time) (*DatasetUnfreezeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解封申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前解封审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外先读 DatasetID 与 PlantID，杜绝 MySQL 8.0 REPEATABLE READ 过期快照绕过。
	var probe DatasetUnfreezeReq
	if err := httputil.ApplyPlantScope(db.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated DatasetUnfreezeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 首条 SQL 锁 ExportDataset FOR UPDATE，严格遵守 ExportDataset -> LeakIncident -> DatasetUnfreezeReq 锁序。
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var incidents []LeakIncident
		if err := httputil.ApplyPlantScope(tx.Model(&LeakIncident{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND dataset_id = ?", probe.PlantID, ds.ID).
			Order("id ASC").
			Find(&incidents).Error; err != nil {
			return err
		}

		var req DatasetUnfreezeReq
		if err := httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.DatasetID != ds.ID || req.PlantID != ds.PlantID {
			return conflict("解封申请与数据集归属关系不一致")
		}
		if req.Status != UnfreezeStatusPending {
			return conflict("解封申请单当前非待审批状态，不可重复审批")
		}
		if ds.Status != DatasetStatusFrozen {
			return conflict("数据集当前非安全熔断禁出状态，无法执行核准解封")
		}

		if ds.LastLockID == 0 {
			return conflict("熔断数据集缺少关联严重外泄锁基线记录，禁止核准解封")
		}
		closedCount := 0
		foundLockIncident := false
		for _, inc := range incidents {
			if inc.Status == IncidentStatusPending {
				return conflict("该数据集下仍存在待处置外泄事件，必须全部核销闭环后方可核准解封")
			}
			if inc.Status == IncidentStatusClosed {
				closedCount++
			}
			if inc.ID == ds.LastLockID {
				if inc.Status != IncidentStatusClosed {
					return conflict("触发熔断的严重外泄事件尚未核销闭环，禁止核准解封")
				}
				foundLockIncident = true
			}
		}
		if closedCount == 0 {
			return conflict("未检索到该熔断数据集对应的已闭环外泄事件，禁止核准解封")
		}
		if !foundLockIncident {
			return conflict("触发熔断的关联外泄事件记录缺失或未闭环，禁止核准解封")
		}

		if sameActor(approverUID, req.CreatorUserID, approver, req.Creator) {
			return invalid("解封审批人与解封申请人必须为不同人员")
		}
		if sameActor(approverUID, ds.LastLockerUserID, approver, ds.LastLocker) {
			return invalid("解封审批人与熔断触发人必须为不同人员（三方异人双签约束）")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnfreezeStatusPending).
			Updates(map[string]any{
				"status":           UnfreezeStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("解封申请单状态已变化，请刷新后重试")
		}

		resDS := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ds.ID, ds.PlantID, DatasetStatusFrozen).
			Update("status", DatasetStatusOpen)
		if resDS.Error != nil {
			return resDS.Error
		}
		if resDS.RowsAffected != 1 {
			return conflict("数据集恢复开放审批状态冲突")
		}

		return httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectUnfreezeReq 异人驳回熔断数据集整改解封申请；驳回人须不同于申请人，校验 RowsAffected == 1。
func RejectUnfreezeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, reviewNote string, now time.Time) (*DatasetUnfreezeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解封申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前解封驳回人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe DatasetUnfreezeReq
	if err := httputil.ApplyPlantScope(db.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "dataset_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated DatasetUnfreezeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：ExportDataset -> DatasetUnfreezeReq
		var ds ExportDataset
		if err := httputil.ApplyPlantScope(tx.Model(&ExportDataset{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ds, "id = ? AND plant_id = ?", probe.DatasetID, probe.PlantID).Error; err != nil {
			return err
		}

		var req DatasetUnfreezeReq
		if err := httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.DatasetID != ds.ID || req.PlantID != ds.PlantID {
			return conflict("解封申请与数据集归属关系不一致")
		}
		if req.Status != UnfreezeStatusPending {
			return conflict("解封申请单当前非待审批状态，不可驳回")
		}
		if sameActor(approverUID, req.CreatorUserID, approver, req.Creator) {
			return invalid("解封驳回人与解封申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnfreezeStatusPending).
			Updates(map[string]any{
				"status":           UnfreezeStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解封申请单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&DatasetUnfreezeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
