package spareparts

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(1).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	p := plants[0].ID
	now := time.Now()
	catalogs := []SpareCatalog{
		{Base: model.Base{CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-72 * time.Hour)}, PlantID: p, PartCode: "BJF-AX-001", PartName: "鼓风机轴承组件", AbcClass: "A类关键", SafeStock: 4, OnHandQty: 6, UnitCostYuan: 2860, Status: "正常"},
		{Base: model.Base{CreatedAt: now.Add(-70 * time.Hour), UpdatedAt: now.Add(-70 * time.Hour)}, PlantID: p, PartCode: "BJF-MF-002", PartName: "鼓风机密封件", AbcClass: "B类重要", SafeStock: 8, OnHandQty: 11, UnitCostYuan: 680, Status: "正常"},
		{Base: model.Base{CreatedAt: now.Add(-68 * time.Hour), UpdatedAt: now.Add(-68 * time.Hour)}, PlantID: p, PartCode: "YB-LS-003", PartName: "液位计接线端子", AbcClass: "C类通用", SafeStock: 20, OnHandQty: 16, UnitCostYuan: 45, Status: "低库存预警"},
	}
	for _, seed := range catalogs {
		var row SpareCatalog
		if err := db.Unscoped().Where("plant_id = ? AND part_code = ?", seed.PlantID, seed.PartCode).Attrs(seed).FirstOrCreate(&row).Error; err != nil {
			return err
		}
	}
	var critical SpareCatalog
	if err := db.Where("plant_id = ? AND part_code = ?", p, "BJF-AX-001").First(&critical).Error; err != nil {
		return err
	}
	var common SpareCatalog
	if err := db.Where("plant_id = ? AND part_code = ?", p, "YB-LS-003").First(&common).Error; err != nil {
		return err
	}
	var issue StockIssueOrder
	if err := db.Unscoped().Where("plant_id = ? AND order_no = ?", p, "领用-鼓风机-024").Attrs(StockIssueOrder{
		Base: model.Base{CreatedAt: now.Add(-24 * time.Hour), UpdatedAt: now.Add(-24 * time.Hour)}, PlantID: p, CatalogID: critical.ID, OrderNo: "领用-鼓风机-024", WorkOrderNo: "检修-鼓风机-024", IssueQty: 1, RequireOldReturn: true, Applicant: "机修班李强", ApplicantUserID: 0, Approver: "设备主管周宁", ApproverUserID: 0, Status: "已核销", ApprovedAt: ptrTime(now.Add(-20 * time.Hour)),
	}).FirstOrCreate(&issue).Error; err != nil {
		return err
	}
	var ret OldPartReturn
	if err := db.Unscoped().Where("plant_id = ? AND return_no = ?", p, "还旧-鼓风机-024").Attrs(OldPartReturn{
		Base: model.Base{CreatedAt: now.Add(-18 * time.Hour), UpdatedAt: now.Add(-18 * time.Hour)}, PlantID: p, IssueID: issue.ID, ReturnNo: "还旧-鼓风机-024", OldSerialNo: "AX-OLD-24024", ScrapDisposal: "返修", Receiver: "仓管员宋洁", ReturnedAt: ptrTime(now.Add(-18 * time.Hour)),
	}).FirstOrCreate(&ret).Error; err != nil {
		return err
	}
	var replenish ReplenishReq
	if err := db.Unscoped().Where("plant_id = ? AND req_no = ?", p, "补货-液位计-003").Attrs(ReplenishReq{
		Base: model.Base{CreatedAt: now.Add(-12 * time.Hour), UpdatedAt: now.Add(-12 * time.Hour)}, PlantID: p, CatalogID: common.ID, ReqNo: "补货-液位计-003", RequestQty: 3, EstAmountYuan: 135, Proposer: "物资专员何敏", Status: "待审批",
	}).FirstOrCreate(&replenish).Error; err != nil {
		return err
	}
	return nil
}

func ptrTime(t time.Time) *time.Time { return &t }
