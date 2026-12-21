package scadactrl

import (
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&InterlockRule{}, &ControlTicket{}, &CommandReceipt{}, &OverrideAudit{})
}

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []struct{ ID uint }
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	pick := func(i int) uint { return plants[i%len(plants)].ID }
	seed := func(m any, rows any) error {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	now := time.Now()
	rules := []InterlockRule{{PlantID: pick(0), RuleCode: "联锁-泵压-01", DeviceTag: "P-101", MetricName: "出口压力", Unit: "兆帕", MinLimit: 0.2, MaxLimit: 0.8, Enabled: true, Description: "泵出口压力安全范围"}, {PlantID: pick(1), RuleCode: "联锁-风量-02", DeviceTag: "B-201", MetricName: "风机频率", Unit: "赫兹", MinLimit: 25, MaxLimit: 50, Enabled: true, Description: "风机频率调节范围"}}
	if err := seed(&InterlockRule{}, &rules); err != nil {
		return err
	}
	tickets := []ControlTicket{{PlantID: pick(0), TicketNo: "操作票-63-001", DeviceTag: "P-101", ActionType: "遥调设定", TargetValue: 0.55, Unit: "兆帕", InterlockRuleID: 1, Operator: "值班员甲", Reason: "按运行计划调整出口压力", Status: "待复核"}, {PlantID: pick(1), TicketNo: "操作票-63-002", DeviceTag: "B-201", ActionType: "遥调设定", TargetValue: 42, Unit: "赫兹", InterlockRuleID: 2, Operator: "值班员乙", Guardian: "监护员丙", Reason: "优化曝气供风", Status: "已复核", ReviewedAt: &now}}
	if err := seed(&ControlTicket{}, &tickets); err != nil {
		return err
	}
	var done ControlTicket
	if err := db.Where("ticket_no = ?", "操作票-63-003").First(&done).Error; err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	commands := []CommandReceipt{{PlantID: pick(2), TicketID: done.ID, CommandNo: "指令-63-003", DeviceTag: "P-301", TargetValue: 1, IssuedBy: "值班员丁", ResultStatus: "执行成功", ReceiptMsg: "远程合闸成功，回路状态正常", IssuedAt: now}}
	if done.ID > 0 {
		if err := seed(&CommandReceipt{}, &commands); err != nil {
			return err
		}
	}
	audits := []OverrideAudit{{PlantID: pick(0), AuditNo: "强解审批-63-001", InterlockRuleID: 1, DeviceTag: "P-101", Applicant: "值班员甲", Approver: "运行主管", Reason: "特殊工况临时调整", ExpiresAt: now.Add(8 * time.Hour), Status: "已批准", ApprovedAt: &now}, {PlantID: pick(1), AuditNo: "强解审批-63-002", InterlockRuleID: 2, DeviceTag: "B-201", Applicant: "值班员乙", Reason: "待审批", ExpiresAt: now.Add(24 * time.Hour), Status: "待审批"}}
	return seed(&OverrideAudit{}, &audits)
}
