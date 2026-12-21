package bimtwin

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func sameActor(aid, bid uint, a, b string) bool {
	return aid > 0 && bid > 0 && aid == bid || strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func createModel(db *gorm.DB, row *BimModel) error {
	if strings.TrimSpace(row.ModelCode) == "" || strings.TrimSpace(row.VersionTag) == "" || strings.TrimSpace(row.ModelName) == "" {
		return invalid("模型编号、版本和名称不能为空")
	}
	if row.Discipline != "水厂构筑物" && row.Discipline != "管网廊道" && row.Discipline != "电气自控" && row.Discipline != "综合CIM" {
		return invalid("模型专业无效")
	}
	if row.FormatSpec != "IFC4" && row.FormatSpec != "3DTiles" && row.FormatSpec != "Revit" {
		return invalid("模型格式无效")
	}
	row.ID = 0
	row.Status = "草稿"
	row.PublishedAt = nil
	return db.Create(row).Error
}
func createCheck(db *gorm.DB, row *HandoverCheck) error {
	if strings.TrimSpace(row.CheckNo) == "" {
		return invalid("质检单号不能为空")
	}
	if !finite(row.GeometryScore) || !finite(row.AttributeScore) || !finite(row.CodingScore) || row.GeometryScore < 0 || row.GeometryScore > 100 || row.AttributeScore < 0 || row.AttributeScore > 100 || row.CodingScore < 0 || row.CodingScore > 100 {
		return invalid("质检分数必须在 0 到 100 之间")
	}
	now := time.Now()
	if row.CheckedAt == nil || row.CheckedAt.IsZero() {
		row.CheckedAt = &now
	} else if row.CheckedAt.After(now.Add(time.Minute)) {
		return invalid("质检时间不得晚于当前时间")
	}
	row.TotalScore = math.Round((row.GeometryScore*.4+row.AttributeScore*.3+row.CodingScore*.3)*100) / 100
	row.Passed = row.TotalScore >= 90
	return db.Transaction(func(tx *gorm.DB) error {
		var m BimModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, "id = ? AND plant_id = ?", row.ModelID, row.PlantID).Error; err != nil {
			return err
		}
		return tx.Create(row).Error
	})
}
func createAssetLink(db *gorm.DB, row *AssetLink) error {
	if row.AssetType != "设备" && row.AssetType != "管段" && row.AssetType != "仪表" && row.AssetType != "阀门" {
		return invalid("资产类型无效")
	}
	row.ID = 0
	row.Status = "待复核"
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewedAt = nil
	return db.Transaction(func(tx *gorm.DB) error {
		var m BimModel
		if err := tx.First(&m, "id = ? AND plant_id = ?", row.ModelID, row.PlantID).Error; err != nil {
			return err
		}
		return tx.Create(row).Error
	})
}
func reviewAssetLink(db *gorm.DB, id uint, plantIDs []uint, name string, uid uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row AssetLink
		if err := httputil.ApplyPlantScope(tx.Model(&AssetLink{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待复核" {
			return invalid("挂接记录已复核")
		}
		if sameActor(uid, row.CreatorUserID, name, row.Creator) {
			return invalid("复核人必须与创建人不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&AssetLink{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待复核").Updates(map[string]any{"status": "已生效", "reviewer": name, "reviewer_user_id": uid, "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("挂接状态已变化，请刷新后重试")
		}
		return nil
	})
}
func hasPassedCheck(tx *gorm.DB, plantID, modelID uint) bool {
	var latest HandoverCheck
	if err := tx.Model(&HandoverCheck{}).
		Where("plant_id = ? AND model_id = ?", plantID, modelID).
		Order("checked_at DESC, id DESC").
		First(&latest).Error; err != nil {
		return false
	}
	return latest.Passed
}
func createRelease(db *gorm.DB, row *ChangeRelease) error {
	if strings.TrimSpace(row.ReleaseNo) == "" {
		return invalid("发布单号不能为空")
	}
	row.ID = 0
	row.Status = "待批准"
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	return db.Transaction(func(tx *gorm.DB) error {
		var m BimModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, "id = ? AND plant_id = ?", row.ModelID, row.PlantID).Error; err != nil {
			return err
		}
		if m.Status != "草稿" {
			return invalid("仅草稿模型可创建升版发布单")
		}
		if !hasPassedCheck(tx, row.PlantID, row.ModelID) {
			return invalid("模型缺少合格移交质检记录")
		}
		return tx.Create(row).Error
	})
}
func approveRelease(db *gorm.DB, id uint, plantIDs []uint, name string, uid uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ChangeRelease
		if err := httputil.ApplyPlantScope(tx.Model(&ChangeRelease{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; err != nil {
			return err
		}
		if r.Status != "待批准" {
			return invalid("升版发布单已处理")
		}
		if sameActor(uid, r.ProposerUserID, name, r.Proposer) {
			return invalid("批准人必须与申请人不同")
		}
		var target BimModel
		if err := httputil.ApplyPlantScope(tx.Model(&BimModel{}), "plant_id", plantIDs).First(&target, "id = ? AND plant_id = ?", r.ModelID, r.PlantID).Error; err != nil {
			return err
		}
		var family []BimModel
		if err := httputil.ApplyPlantScope(tx.Model(&BimModel{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND model_code = ?", target.PlantID, target.ModelCode).
			Order("id ASC").
			Find(&family).Error; err != nil {
			return err
		}
		var m BimModel
		found := false
		for _, item := range family {
			if item.ID == r.ModelID {
				m = item
				found = true
				break
			}
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
		if m.Status != "草稿" {
			return invalid("仅草稿模型可批准发布")
		}
		if !hasPassedCheck(tx, r.PlantID, r.ModelID) {
			return invalid("模型缺少合格移交质检记录")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&BimModel{}), "plant_id", plantIDs).Where("plant_id = ? AND model_code = ? AND status = ?", m.PlantID, m.ModelCode, "已发布").Update("status", "已归档")
		if res.Error != nil {
			return res.Error
		}
		res = httputil.ApplyPlantScope(tx.Model(&BimModel{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", m.ID, m.PlantID, "草稿").Updates(map[string]any{"status": "已发布", "published_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("模型状态已变化，无法发布")
		}
		res = httputil.ApplyPlantScope(tx.Model(&ChangeRelease{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, "待批准").Updates(map[string]any{"status": "已发布", "approver": name, "approver_user_id": uid, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("升版发布单状态已变化")
		}
		return nil
	})
}
func ensureModelBelongs(db *gorm.DB, plantID, modelID uint) error {
	var m BimModel
	if err := db.First(&m, "id = ? AND plant_id = ?", modelID, plantID).Error; err != nil {
		return err
	}
	return nil
}
func isNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
