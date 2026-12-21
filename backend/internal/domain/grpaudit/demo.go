package grpaudit

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema 创建集团审计合规领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&Decision{}, &AuditIssue{}, &BidCase{}, &LegalCase{})
}

// PolishDemoData 仅在各业务表为空时写入有代表性的中文业务记录。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if e := db.Order("id").Limit(1).Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	p := plants[0].ID
	if e := seed(db, &Decision{}, []Decision{{PlantID: p, Title: "污水处理厂提标改造项目", Category: "重大项目", AmountWan: 1280, PartyRecord: "党委会前置研究，同意按程序论证", LegalOpinion: "合同与招采程序审查通过", Status: "已通过"}, {PlantID: p, Title: "年度关键岗位任用", Category: "重要人事", Status: "审议中"}, {PlantID: p, Title: "年度设备更新安排", Category: "重大决策", Status: "待审议"}}); e != nil {
		return e
	}
	if e := seed(db, &AuditIssue{}, []AuditIssue{{PlantID: p, Title: "工程结算资料不完整", Owner: "工程管理部", DueDate: "2026-12-30", Auditor: "审计员甲", Status: "整改中"}, {PlantID: p, Title: "采购验收记录归档滞后", Owner: "采购中心", DueDate: "2027-01-15", Evidence: "补充验收单及归档目录", Auditor: "审计员乙", Reviewer: "审计员丙", Status: "已销号"}, {PlantID: p, Title: "备用金盘点差异待核实", Owner: "财务部", DueDate: "2027-01-08", Status: "待整改"}}); e != nil {
		return e
	}
	if e := seed(db, &BidCase{}, []BidCase{{PlantID: p, Lot: "泵站改造标段一", Bidder: "华东机电建设", IP: "10.20.1.11", Contact: "陈工", QuoteWan: 286, Status: "frozen"}, {PlantID: p, Lot: "泵站改造标段一", Bidder: "江南水务工程", IP: "10.20.1.11", Contact: "刘工", QuoteWan: 288, Status: "frozen"}, {PlantID: p, Lot: "在线仪表采购", Bidder: "清源仪器", IP: "10.20.2.8", Contact: "周工", QuoteWan: 46, Status: "已定标", CheckSign: "纪检核查员"}}); e != nil {
		return e
	}
	return seed(db, &LegalCase{}, []LegalCase{{PlantID: p, Title: "建设工程合同履约争议", Kind: "诉讼", AmountWan: 320, RiskLevel: "高", Status: "办理中"}, {PlantID: p, Title: "设备供货质量仲裁", Kind: "仲裁", AmountWan: 86, RiskLevel: "中", Status: "证据整理"}, {PlantID: p, Title: "委托运营服务履约预警", Kind: "履约风险", AmountWan: 45, RiskLevel: "低", Status: "已闭环", Note: "完成服务复核与费用核验"}})
}
func seed[T any](db *gorm.DB, m any, rows []T) error {
	var n int64
	if e := db.Model(m).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return db.Create(&rows).Error
	}
	return nil
}
