package spareparts

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"swplatform/internal/httputil"
	"swplatform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{status: 400, message: message} }
func forbidden(message string) error { return requestError{status: 403, message: message} }

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&SpareCatalog{}, &StockIssueOrder{}, &OldPartReturn{}, &ReplenishReq{})
}

func validFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func normalizeStatus(c *SpareCatalog) {
	if c.OnHandQty < c.SafeStock {
		c.Status = "低库存预警"
	} else {
		c.Status = "正常"
	}
}

func createCatalog(db *gorm.DB, c *SpareCatalog) error {
	if db == nil || c == nil {
		return errors.New("提交数据不能为空")
	}
	c.ID = 0
	c.PartCode, c.PartName, c.AbcClass = strings.TrimSpace(c.PartCode), strings.TrimSpace(c.PartName), strings.TrimSpace(c.AbcClass)
	if c.PlantID == 0 || c.PartCode == "" || c.PartName == "" {
		return invalid("厂站、备件编码和备件名称不能为空")
	}
	if c.AbcClass != "A类关键" && c.AbcClass != "B类重要" && c.AbcClass != "C类通用" {
		return invalid("ABC分类无效")
	}
	if c.SafeStock < 0 || c.OnHandQty < 0 || !validFinite(c.UnitCostYuan) || c.UnitCostYuan < 0 {
		return invalid("安全库存、现有库存和单价必须为有效非负数")
	}
	normalizeStatus(c)
	return db.Create(c).Error
}

func createIssue(db *gorm.DB, issue *StockIssueOrder, applicant string, applicantUserID uint, plantIDs []uint) error {
	if db == nil || issue == nil {
		return errors.New("提交数据不能为空")
	}
	issue.ID = 0
	issue.OrderNo, issue.WorkOrderNo = strings.TrimSpace(issue.OrderNo), strings.TrimSpace(issue.WorkOrderNo)
	applicant = strings.TrimSpace(applicant)
	if issue.PlantID == 0 || !httputil.ContainsPlant(plantIDs, issue.PlantID) {
		return forbidden("无权写入该厂站数据")
	}
	if issue.CatalogID == 0 || issue.OrderNo == "" || issue.IssueQty <= 0 || applicant == "" {
		return invalid("厂站、备件、领用单号、领用数量和申请人不能为空")
	}
	issue.Applicant, issue.ApplicantUserID = applicant, applicantUserID
	issue.Approver, issue.ApproverUserID, issue.ApprovedAt = "", 0, nil
	issue.Status = "待审批"
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var catalog SpareCatalog
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ?", issue.CatalogID).First(&catalog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("备件不存在或不属于该厂站")
			}
			return err
		}
		if catalog.PlantID != issue.PlantID {
			return forbidden("备件与厂站不匹配")
		}
		if catalog.AbcClass == "A类关键" {
			issue.RequireOldReturn = true
		}
		return tx.Create(issue).Error
	})
}

func approveIssue(db *gorm.DB, id uint, approver string, approverUserID uint, plantIDs []uint) error {
	if db == nil || id == 0 {
		return invalid("领用单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("审批人不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var issue StockIssueOrder
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&StockIssueOrder{}), "plant_id", plantIDs).First(&issue, id).Error; err != nil {
			return err
		}
		if issue.Status != "待审批" {
			return invalid("仅待审批领用单可审批")
		}
		if samePerson(approver, approverUserID, issue.Applicant, issue.ApplicantUserID) {
			return invalid("审批人不得与申请人相同")
		}
		var catalog SpareCatalog
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", issue.CatalogID, issue.PlantID).First(&catalog).Error; err != nil {
			return err
		}
		if catalog.OnHandQty < issue.IssueQty {
			return invalid("库存不足，无法出库")
		}
		updated := httputil.ApplyPlantScope(tx.Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ? AND on_hand_qty >= ?", catalog.ID, issue.IssueQty).UpdateColumn("on_hand_qty", gorm.Expr("on_hand_qty - ?", issue.IssueQty))
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return invalid("库存已变化，请刷新后重试")
		}
		remaining := catalog.OnHandQty - issue.IssueQty
		status := "正常"
		if remaining < catalog.SafeStock {
			status = "低库存预警"
			if err := tx.Create(&ReplenishReq{Base: model.Base{CreatedAt: time.Now(), UpdatedAt: time.Now()}, PlantID: catalog.PlantID, CatalogID: catalog.ID, ReqNo: issue.OrderNo + "-补货", RequestQty: catalog.SafeStock - remaining, EstAmountYuan: float64(catalog.SafeStock-remaining) * catalog.UnitCostYuan, Proposer: issue.Applicant, ProposerUserID: issue.ApplicantUserID, Status: "待审批"}).Error; err != nil {
				return err
			}
		}
		statusRes := tx.Model(&SpareCatalog{}).Where("id = ? AND plant_id = ?", catalog.ID, catalog.PlantID).Update("status", status)
		if statusRes.Error != nil {
			return statusRes.Error
		}
		if statusRes.RowsAffected != 1 {
			return invalid("备件状态已变化，请刷新后重试")
		}
		now := time.Now()
		newStatus := "已核销"
		if issue.RequireOldReturn {
			newStatus = "已出库待还旧"
		}
		res := httputil.ApplyPlantScope(tx.Model(&StockIssueOrder{}), "plant_id", plantIDs).Where("id = ? AND status = ?", issue.ID, "待审批").Updates(map[string]any{"approver": approver, "approver_user_id": approverUserID, "status": newStatus, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("领用单状态已变化，请刷新后重试")
		}
		return nil
	})
}

func createReturn(db *gorm.DB, r *OldPartReturn, receiver string, receiverUserID uint, plantIDs []uint) error {
	if db == nil || r == nil {
		return errors.New("提交数据不能为空")
	}
	r.ID = 0
	r.ReturnNo, r.OldSerialNo, r.ScrapDisposal = strings.TrimSpace(r.ReturnNo), strings.TrimSpace(r.OldSerialNo), strings.TrimSpace(r.ScrapDisposal)
	receiver = strings.TrimSpace(receiver)
	if r.IssueID == 0 || r.ReturnNo == "" || r.OldSerialNo == "" || receiver == "" {
		return invalid("领用单、还旧单号、旧件序列号和核收人不能为空")
	}
	if r.ScrapDisposal != "返修" && r.ScrapDisposal != "报废入库" {
		return invalid("旧件处置方式无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var issue StockIssueOrder
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&StockIssueOrder{}), "plant_id", plantIDs).First(&issue, r.IssueID).Error; err != nil {
			return err
		}
		if issue.Status != "已出库待还旧" {
			return invalid("仅已出库待还旧领用单可登记还旧")
		}
		if samePerson(receiver, receiverUserID, issue.Applicant, issue.ApplicantUserID) || samePerson(receiver, receiverUserID, issue.Approver, issue.ApproverUserID) {
			return invalid("核收人不得与申请人或审批人相同")
		}
		r.PlantID, r.Receiver, r.ReceiverUserID = issue.PlantID, receiver, receiverUserID
		now := time.Now()
		r.ReturnedAt = &now
		if err := tx.Create(r).Error; err != nil {
			return err
		}
		res := httputil.ApplyPlantScope(tx.Model(&StockIssueOrder{}), "plant_id", plantIDs).Where("id = ? AND status = ?", issue.ID, "已出库待还旧").Update("status", "已核销")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("领用单状态已变化，请刷新后重试")
		}
		return nil
	})
}

func createReplenish(db *gorm.DB, r *ReplenishReq, proposer string, proposerUserID uint, plantIDs []uint) error {
	if db == nil || r == nil {
		return errors.New("提交数据不能为空")
	}
	r.ID = 0
	r.ReqNo, proposer = strings.TrimSpace(r.ReqNo), strings.TrimSpace(proposer)
	if r.PlantID == 0 || !httputil.ContainsPlant(plantIDs, r.PlantID) {
		return forbidden("无权写入该厂站数据")
	}
	if r.CatalogID == 0 || r.ReqNo == "" || r.RequestQty <= 0 || !validFinite(r.EstAmountYuan) || r.EstAmountYuan < 0 || proposer == "" {
		return invalid("厂站、备件、补货单号、申请数量、估算金额和申请人不能为空")
	}
	r.Proposer, r.ProposerUserID, r.Approver, r.ApproverUserID, r.ApprovedAt, r.Status = proposer, proposerUserID, "", 0, nil, "待审批"
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var catalog SpareCatalog
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ?", r.CatalogID).First(&catalog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("备件不存在或不属于该厂站")
			}
			return err
		}
		if catalog.PlantID != r.PlantID {
			return forbidden("备件与厂站不匹配")
		}
		return tx.Create(r).Error
	})
}

func approveReplenish(db *gorm.DB, id uint, approver string, approverUserID uint, plantIDs []uint) error {
	if db == nil || id == 0 {
		return invalid("补货单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("审批人不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ReplenishReq
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&ReplenishReq{}), "plant_id", plantIDs).First(&r, id).Error; err != nil {
			return err
		}
		if r.Status != "待审批" {
			return invalid("仅待审批补货单可审批")
		}
		if samePerson(approver, approverUserID, r.Proposer, r.ProposerUserID) {
			return invalid("审批人不得与申请人相同")
		}
		var catalog SpareCatalog
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", r.CatalogID, r.PlantID).First(&catalog).Error; err != nil {
			return err
		}
		updated := httputil.ApplyPlantScope(tx.Model(&SpareCatalog{}), "plant_id", plantIDs).Where("id = ?", catalog.ID).UpdateColumn("on_hand_qty", gorm.Expr("on_hand_qty + ?", r.RequestQty))
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return invalid("库存回补失败，请刷新后重试")
		}
		res := httputil.ApplyPlantScope(tx.Model(&ReplenishReq{}), "plant_id", plantIDs).Where("id = ? AND status = ?", r.ID, "待审批").Updates(map[string]any{"approver": approver, "approver_user_id": approverUserID, "status": "已批准", "approved_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("补货单状态已变化，请刷新后重试")
		}
		status := func() string {
			if catalog.OnHandQty+r.RequestQty < catalog.SafeStock {
				return "低库存预警"
			}
			return "正常"
		}()
		statusRes := tx.Model(&SpareCatalog{}).Where("id = ? AND plant_id = ?", catalog.ID, catalog.PlantID).Update("status", status)
		if statusRes.Error != nil {
			return statusRes.Error
		}
		if statusRes.RowsAffected != 1 {
			return invalid("备件状态已变化，请刷新后重试")
		}
		return nil
	})
}

func samePerson(name string, userID uint, otherName string, otherUserID uint) bool {
	name, otherName = strings.TrimSpace(name), strings.TrimSpace(otherName)
	return (userID > 0 && otherUserID > 0 && userID == otherUserID) || (name != "" && otherName != "" && strings.EqualFold(name, otherName))
}
