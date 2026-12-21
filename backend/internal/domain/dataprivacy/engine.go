package dataprivacy

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&DataCatalog{}, &ShareRequest{}, &ShareToken{}, &ShareAuditLog{})
}

func validateCatalog(v DataCatalog) error {
	if v.PlantID == 0 || strings.TrimSpace(v.CatalogCode) == "" || strings.TrimSpace(v.DatasetName) == "" {
		return errors.New("厂站、目录编码和数据集名称不能为空")
	}
	if v.SecLevel != "一般数据" && v.SecLevel != "重要数据" && v.SecLevel != "核心数据" {
		return errors.New("数据级别无效")
	}
	return nil
}
func validateRequest(v ShareRequest, cat DataCatalog) error {
	if v.MaxCalls <= 0 {
		return errors.New("令牌调用配额必须大于零")
	}
	if cat.SecLevel == "核心数据" {
		return errors.New("核心数据禁止对外共享")
	}
	if (cat.SecLevel == "重要数据" || cat.HasPII) && strings.TrimSpace(v.MaskRule) == "" {
		return errors.New("重要数据或个人信息必须配置脱敏策略")
	}
	return nil
}
func issueToken(tx *gorm.DB, req ShareRequest) error {
	var code string
	for attempt := 0; attempt < 5; attempt++ {
		candidate, err := randomMaskedCode()
		if err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&ShareToken{}).Where("token_code = ?", candidate).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			code = candidate
			break
		}
	}
	if code == "" {
		return errors.New("无法生成唯一令牌编号")
	}
	return tx.Create(&ShareToken{PlantID: req.PlantID, ReqID: req.ID, TokenCode: code, MaxCalls: req.MaxCalls, WatermarkTag: fmt.Sprintf("WM-%d-%d", req.PlantID, req.ID), Status: "生效中"}).Error
}
func randomMaskedCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	x := hex.EncodeToString(b)
	return "****" + x, nil
}
func approve(db *gorm.DB, id uint, approver string, plantIDs []uint) error {
	return approveByActor(db, id, approver, 0, plantIDs)
}
func approveByActor(db *gorm.DB, id uint, approver string, approverUserID uint, plantIDs []uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return errors.New("审批人不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var req ShareRequest
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), "plant_id", plantIDs).Where("id = ?", id).First(&req).Error; err != nil {
			return errors.New("申请单不存在或无权访问")
		}
		if req.Status != "待审批" {
			return errors.New("申请单已处理")
		}
		var cat DataCatalog
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", req.CatalogID, req.PlantID).First(&cat).Error; err != nil {
			return errors.New("数据目录不存在")
		}
		if err := validateRequest(req, cat); err != nil {
			return err
		}
		if (approverUserID > 0 && req.ApplicantUserID > 0 && approverUserID == req.ApplicantUserID) || strings.EqualFold(approver, strings.TrimSpace(req.Applicant)) {
			return errors.New("申请人与审批人必须为不同人员")
		}
		now := time.Now()
		res := tx.Model(&ShareRequest{}).Where("id = ? AND plant_id = ? AND status = ?", id, req.PlantID, "待审批").Updates(map[string]any{"approver": approver, "approver_user_id": approverUserID, "status": "已批准", "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("申请单状态已变化")
		}
		req.Approver = approver
		req.ApproverUserID = approverUserID
		req.Status = "已批准"
		req.ApprovedAt = &now
		return issueToken(tx, req)
	})
}
func consume(db *gorm.DB, id uint, calledBy string, plantIDs []uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	calledBy = strings.TrimSpace(calledBy)
	if calledBy == "" {
		return errors.New("调用人不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var tok ShareToken
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), "plant_id", plantIDs).Where("id = ?", id).First(&tok).Error; err != nil {
			return errors.New("令牌不存在或无权访问")
		}
		if tok.Status != "生效中" || tok.UsedCalls >= tok.MaxCalls {
			return errors.New("令牌不可调用或配额已耗尽")
		}
		res := tx.Model(&ShareToken{}).Where("id = ? AND plant_id = ? AND status = ? AND used_calls < max_calls", id, tok.PlantID, "生效中").UpdateColumn("used_calls", gorm.Expr("used_calls + 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("令牌配额已耗尽")
		}
		tok.UsedCalls++
		if tok.UsedCalls == tok.MaxCalls {
			if err := tx.Model(&tok).Update("status", "已耗尽").Error; err != nil {
				return err
			}
		}
		var req ShareRequest
		if err := tx.Where("id = ? AND plant_id = ?", tok.ReqID, tok.PlantID).First(&req).Error; err != nil {
			return err
		}
		return tx.Create(&ShareAuditLog{PlantID: tok.PlantID, TokenID: tok.ID, ConsumerName: req.ConsumerName, WatermarkTag: tok.WatermarkTag, CalledBy: calledBy, CalledAt: time.Now()}).Error
	})
}
