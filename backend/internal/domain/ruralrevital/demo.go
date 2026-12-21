package ruralrevital

import (
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	pick := func(i int) uint { return ids[i%len(ids)] }
	now := time.Now()
	seed := func(model, rows any) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	stewards := []GridSteward{{PlantID: pick(0), StewardCode: "YX-01-036", StewardName: "周建国", VillageName: "柳溪村", AnnualFundWan: 8, AssessStatus: "合格"}, {PlantID: pick(1), StewardCode: "HS-02-018", StewardName: "陈秀兰", VillageName: "河畔村", AnnualFundWan: 6, AssessStatus: "待整改"}, {PlantID: pick(0), StewardCode: "YX-01-041", StewardName: "李海峰", VillageName: "上湾村", AnnualFundWan: 5, AssessStatus: "合格"}}
	if err := seed(&GridSteward{}, &stewards); err != nil {
		return err
	}
	var ss []GridSteward
	if err := db.Order("id").Find(&ss).Error; err != nil {
		return err
	}
	if len(ss) == 0 {
		return nil
	}
	s := func(i int) GridSteward { return ss[i%len(ss)] }
	fees := []FeeCollect{{PlantID: s(0).PlantID, StewardID: s(0).ID, Period: "2026-11", DueYuan: 12000, CollectedYuan: 11520, CollectRatePct: 96, TargetMet: true}, {PlantID: s(1).PlantID, StewardID: s(1).ID, Period: "2026-11", DueYuan: 9800, CollectedYuan: 8820, CollectRatePct: 90, TargetMet: false}}
	if err := seed(&FeeCollect{}, &fees); err != nil {
		return err
	}
	grants := []FundGrant{{PlantID: s(0).PlantID, StewardID: s(0).ID, GrantNo: "维修拨付-2026-021", AcceptDocNo: "验收-柳溪-021", AuditedWan: 1.2, Applicant: "工程员赵明", Status: "待拨付"}, {PlantID: s(2).PlantID, StewardID: s(2).ID, GrantNo: "维修拨付-2026-014", AcceptDocNo: "验收-上湾-014", AuditedWan: 0.8, Applicant: "工程员孙强", Approver: "财务员吴敏", Status: "已拨付", DisbursedAt: &now}}
	var grantCount int64
	if err := db.Model(&FundGrant{}).Count(&grantCount).Error; err != nil {
		return err
	}
	if grantCount == 0 {
		if err := db.Create(&grants).Error; err != nil {
			return err
		}
		if err := db.Model(&GridSteward{}).Where("id = ?", s(2).ID).Update("used_fund_wan", 0.8).Error; err != nil {
			return err
		}
	}
	audits := []QualityAudit{{PlantID: s(0).PlantID, StewardID: s(0).ID, AuditNo: "末梢抽检-柳溪-1120", ResidualClMgL: 0.08, TurbidityNTU: 0.42, Passed: true, AuditedAt: now.Add(-48 * time.Hour)}, {PlantID: s(1).PlantID, StewardID: s(1).ID, AuditNo: "末梢抽检-河畔-1121", ResidualClMgL: 0.03, TurbidityNTU: 1.24, Passed: false, AuditedAt: now.Add(-24 * time.Hour)}}
	return seed(&QualityAudit{}, &audits)
}
