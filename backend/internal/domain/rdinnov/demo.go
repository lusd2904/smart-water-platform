package rdinnov

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var ids []uint
	if e := db.Model(&model.Plant{}).Order("id").Limit(2).Pluck("id", &ids).Error; e != nil {
		return e
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if e := tx.Model(&RdProject{}).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return nil
		}
		now := time.Now()
		p := []RdProject{{PlantID: ids[0], ProjectCode: "KY-2026-041", ProjectName: "MBR膜污染智能诊断与清洗优化", LeadDept: "技术研发部", Category: "膜材料", BudgetWan: 180, SpentWan: 72, Status: "立项在研"}, {PlantID: ids[len(ids)-1], ProjectCode: "KY-2026-052", ProjectName: "污水处理节能降碳控制研究", LeadDept: "工艺研究中心", Category: "节能降碳", BudgetWan: 120, Status: "立项在研"}}
		if e := tx.Create(&p).Error; e != nil {
			return e
		}
		if e := tx.Create(&RdExpenseLedger{PlantID: p[0].PlantID, ProjectID: p[0].ID, VoucherNo: "FY-2026-0081", CostType: "直接投入", AmountWan: 18, Collector: "陈工", CollectorUserID: 901, Reviewer: "周工", ReviewerUserID: 902, Status: "已入账", ApprovedAt: &now}).Error; e != nil {
			return e
		}
		if e := tx.Create(&PatentAsset{PlantID: p[0].PlantID, ProjectID: p[0].ID, AppNo: "CN202610284731", PatentName: "一种膜污染在线识别方法", PatentType: "发明专利", FirstInventor: "陈工", Status: "受理中"}).Error; e != nil {
			return e
		}
		return tx.Create(&ProjectClosure{PlantID: p[1].PlantID, ProjectID: p[1].ID, ClosureNo: "YS-2026-0017", AchieveRatePct: 86, Applicant: "王工", ApplicantUserID: 903, Status: "待验收"}).Error
	})
}
