package fixedasset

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

type ruleError string

func (e ruleError) Error() string { return string(e) }
func bad(s string) error          { return ruleError(s) }
func IsRuleError(e error) bool    { var r ruleError; return errors.As(e, &r) }

type forbiddenError string

func (e forbiddenError) Error() string { return string(e) }
func forbidden(s string) error         { return forbiddenError(s) }

var transitionMu sync.Mutex
var categories = map[string]bool{"构筑物": true, "工艺设备": true, "管网资产": true, "自控仪表": true, "运输车辆": true}

func Round2(v float64) float64 { return math.Round(v*100) / 100 }
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return bad("数据库不能为空")
	}
	return db.AutoMigrate(&AssetCard{}, &AssetTransfer{}, &AssetScrap{}, &AssetStocktake{})
}
func validName(s string) bool { return strings.TrimSpace(s) != "" }
func sameActor(uid uint, name string, otherID uint, other string) bool {
	return (uid > 0 && otherID > 0 && uid == otherID) || (validName(name) && validName(other) && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(other)))
}
func CreateCard(db *gorm.DB, plantIDs []uint, r *AssetCard) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if r == nil {
		return bad("固定资产卡片信息或金额无效")
	}
	if !httputil.ContainsPlant(plantIDs, r.PlantID) {
		return forbidden("无权写入该厂站数据")
	}
	if r.PlantID == 0 || strings.TrimSpace(r.AssetNo) == "" || strings.TrimSpace(r.AssetName) == "" || !categories[r.Category] || math.IsNaN(r.OriginalValue) || math.IsInf(r.OriginalValue, 0) || math.IsNaN(r.AccumDepr) || math.IsInf(r.AccumDepr, 0) || r.OriginalValue < 0 || r.AccumDepr < 0 || r.AccumDepr > r.OriginalValue || r.UsefulYears < 0 {
		return bad("固定资产卡片信息或金额无效")
	}
	r.ID = 0
	r.NetValue = Round2(r.OriginalValue - r.AccumDepr)
	r.Status = "在用"
	return db.Create(r).Error
}
func AccrueDepreciation(db *gorm.DB, plantIDs []uint, id uint, amount float64) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if id == 0 || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return bad("折旧金额无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, id).Error; e != nil {
			return e
		}
		if a.Status != "在用" {
			return bad("仅在用资产可计提折旧")
		}
		if a.AccumDepr+amount > a.OriginalValue+0.000001 {
			return bad("折旧金额超过资产原值")
		}
		next := Round2(a.AccumDepr + amount)
		res := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Where("id = ? AND status = ? AND accum_depr + ? <= original_value + 0.000001", id, "在用", amount).Updates(map[string]any{"accum_depr": next, "net_value": Round2(a.OriginalValue - next)})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("折旧状态已变化或金额超提")
		}
		return nil
	})
}
func CreateTransfer(db *gorm.DB, plantIDs []uint, r *AssetTransfer) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if r == nil {
		return bad("调拨信息无效")
	}
	if !httputil.ContainsPlant(plantIDs, r.PlantID) || !httputil.ContainsPlant(plantIDs, r.ToPlantID) {
		return forbidden("调出与调入厂站均须在授权范围内")
	}
	if r.PlantID == 0 || r.ToPlantID == 0 || r.ToPlantID == r.PlantID || r.AssetID == 0 || strings.TrimSpace(r.TransferNo) == "" || !validName(r.Reason) || !validName(r.Applicant) {
		return bad("调拨信息无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", r.AssetID, r.PlantID).First(&a).Error; e != nil {
			return bad("资产不存在或调出厂站不匹配")
		}
		if a.Status != "在用" {
			return bad("资产当前状态不可调拨")
		}
		res := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Where("id=? AND plant_id=? AND status=?", a.ID, r.PlantID, "在用").Update("status", "调拨中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("资产状态已变化")
		}
		r.ID = 0
		r.Status = "待接收"
		r.Receiver = ""
		r.ReceiverUserID = 0
		r.CompletedAt = nil
		return tx.Create(r).Error
	})
}
func ReceiveTransfer(db *gorm.DB, plantIDs []uint, id, uid uint, name string) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if id == 0 || uid == 0 || !validName(name) {
		return bad("签收人身份无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var t AssetTransfer
		if e := httputil.ApplyPlantScope(httputil.ApplyPlantScope(tx.Model(&AssetTransfer{}), "plant_id", plantIDs), "to_plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, id).Error; e != nil {
			return e
		}
		if !httputil.ContainsPlant(plantIDs, t.PlantID) || !httputil.ContainsPlant(plantIDs, t.ToPlantID) {
			return forbidden("无权操作该调拨单")
		}
		if t.Status != "待接收" {
			return bad("调拨单已处理")
		}
		if sameActor(uid, name, t.ApplicantUserID, t.Applicant) {
			return bad("调拨发起人与接收人必须不同")
		}
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=? AND status=?", t.AssetID, t.PlantID, "调拨中").First(&a).Error; e != nil {
			return bad("待调拨资产不存在")
		}
		res := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Where("id=? AND plant_id=? AND status=?", a.ID, t.PlantID, "调拨中").Updates(map[string]any{"plant_id": t.ToPlantID, "status": "在用"})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("资产状态已变化")
		}
		now := time.Now()
		res = httputil.ApplyPlantScope(httputil.ApplyPlantScope(tx.Model(&AssetTransfer{}), "plant_id", plantIDs), "to_plant_id", plantIDs).Where("id=? AND status=?", id, "待接收").Updates(map[string]any{"receiver": strings.TrimSpace(name), "receiver_user_id": uid, "status": "已完成", "completed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("调拨单已处理")
		}
		return nil
	})
}
func CreateScrap(db *gorm.DB, plantIDs []uint, r *AssetScrap) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if r == nil {
		return bad("报废申请信息无效")
	}
	if !httputil.ContainsPlant(plantIDs, r.PlantID) {
		return forbidden("无权写入该厂站数据")
	}
	if r.PlantID == 0 || r.AssetID == 0 || strings.TrimSpace(r.ScrapNo) == "" || !validName(r.Reason) || !validName(r.Applicant) {
		return bad("报废申请信息无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", r.AssetID, r.PlantID).First(&a).Error; e != nil {
			return bad("资产不存在或厂站不匹配")
		}
		if a.Status != "在用" {
			return bad("仅在用资产可申请报废")
		}
		res := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Where("id=? AND status=?", a.ID, "在用").Update("status", "待报废")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("资产状态已变化")
		}
		r.ID = 0
		r.Status = "待审批"
		r.TechAppraisalDocNo = ""
		r.ResolutionDocNo = ""
		r.SalvageValue = 0
		r.SalvageVoucherNo = ""
		r.Approver = ""
		r.ApproverUserID = 0
		r.WrittenOffAt = nil
		return tx.Create(r).Error
	})
}
func ApproveScrap(db *gorm.DB, plantIDs []uint, id, uid uint, name, tech, resolution, voucher string, salvage float64) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if id == 0 || uid == 0 || !validName(name) || salvage < 0 || math.IsNaN(salvage) || math.IsInf(salvage, 0) {
		return bad("报废核销信息无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var s AssetScrap
		if e := httputil.ApplyPlantScope(tx.Model(&AssetScrap{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; e != nil {
			return e
		}
		if s.Status != "待审批" {
			return bad("报废申请已处理")
		}
		if sameActor(uid, name, s.ApplicantUserID, s.Applicant) {
			return bad("报废申请人与审批人必须不同")
		}
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=? AND status=?", s.AssetID, s.PlantID, "待报废").First(&a).Error; e != nil {
			return bad("待报废资产不存在")
		}
		if (a.NetValue > 0 || a.OriginalValue >= 500000) && (!validName(tech) || !validName(resolution)) {
			return bad("未折旧完或高价值资产必须提供技术鉴定文号和决策决议号")
		}
		if salvage > 0 && !validName(voucher) {
			return bad("残值大于零时必须提供收款凭证号")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Where("id=? AND status=?", a.ID, "待报废").Update("status", "已报废核销")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("资产状态已变化")
		}
		res = httputil.ApplyPlantScope(tx.Model(&AssetScrap{}), "plant_id", plantIDs).Where("id=? AND status=?", id, "待审批").Updates(map[string]any{"tech_appraisal_doc_no": strings.TrimSpace(tech), "resolution_doc_no": strings.TrimSpace(resolution), "salvage_value": Round2(salvage), "salvage_voucher_no": strings.TrimSpace(voucher), "approver": strings.TrimSpace(name), "approver_user_id": uid, "status": "已报废核销", "written_off_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("报废申请已处理")
		}
		return nil
	})
}
func CreateStocktake(db *gorm.DB, plantIDs []uint, r *AssetStocktake) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if r == nil {
		return bad("盘点信息无效")
	}
	if !httputil.ContainsPlant(plantIDs, r.PlantID) {
		return forbidden("无权写入该厂站数据")
	}
	if r.PlantID == 0 || r.AssetID == 0 || strings.TrimSpace(r.StocktakeNo) == "" || r.StocktakeYear < 2000 || (r.Result != "相符" && r.Result != "盘盈" && r.Result != "盘亏") || !validName(r.Counter) {
		return bad("盘点信息无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var a AssetCard
		if e := httputil.ApplyPlantScope(tx.Model(&AssetCard{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", r.AssetID, r.PlantID).First(&a).Error; e != nil {
			return bad("资产不存在或厂站不匹配")
		}
		r.ID = 0
		r.BookNetValue = a.NetValue
		r.Status = "待复核"
		r.Reviewer = ""
		r.ReviewerUserID = 0
		r.WrittenOffAt = nil
		return tx.Create(r).Error
	})
}
func ReviewStocktake(db *gorm.DB, plantIDs []uint, id, uid uint, name string) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问厂站数据")
	}
	if id == 0 || uid == 0 || !validName(name) {
		return bad("复核人身份无效")
	}
	transitionMu.Lock()
	defer transitionMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var s AssetStocktake
		if e := httputil.ApplyPlantScope(tx.Model(&AssetStocktake{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; e != nil {
			return e
		}
		if s.Status != "待复核" {
			return bad("盘点单已核销")
		}
		if sameActor(uid, name, s.CounterUserID, s.Counter) {
			return bad("盘点人与复核人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&AssetStocktake{}), "plant_id", plantIDs).Where("id=? AND status=?", id, "待复核").Updates(map[string]any{"reviewer": strings.TrimSpace(name), "reviewer_user_id": uid, "status": "已核销", "written_off_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("盘点单已核销")
		}
		return nil
	})
}
