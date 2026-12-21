package shiftdispatch

import (
	"errors"
	"fmt"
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
	if e := EnsureSchema(db); e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if e := tx.Order("id").Limit(2).Find(&plants).Error; e != nil {
			return e
		}
		now := time.Now()
		for i, p := range plants {
			suffix := fmt.Sprintf("%02d", i+1)
			hand := ShiftHandover{PlantID: p.ID, HandoverNo: "SD-HO-" + suffix, ShiftCode: []string{"早班", "夜班"}[i%2], Summary: "供水运行平稳，重点事项已交代", HandoverBy: "值班员周宁", HandoverUserID: uint(750 + i*2), Receiver: "值班员陈雨", ReceiverUserID: uint(751 + i*2), Status: "已交接", HandoverAt: timePtr(now.Add(-2 * time.Hour)), ReceivedAt: timePtr(now.Add(-time.Hour))}
			curHand := ShiftHandover{}
			if e := tx.Unscoped().Where("plant_id = ? AND handover_no = ?", p.ID, hand.HandoverNo).Attrs(hand).FirstOrCreate(&curHand).Error; e != nil {
				return e
			}
			occurred := now.Add(-30 * time.Minute)
			bulletin := EventBulletin{PlantID: p.ID, BulletinNo: "SD-EB-" + suffix, Stage: "初报", Severity: []string{"较大", "重大"}[i%2], OccurredAt: &occurred, ReportedAt: timePtr(now.Add(-20 * time.Minute)), Title: "进水水质异常快报", Reporter: "值班员周宁", ReporterUserID: uint(750 + i*2)}
			curBulletin := EventBulletin{}
			if e := tx.Unscoped().Where("plant_id = ? AND bulletin_no = ?", p.ID, bulletin.BulletinNo).Attrs(bulletin).FirstOrCreate(&curBulletin).Error; e != nil {
				return e
			}
			dir := DispatchDirective{PlantID: p.ID, DirectiveNo: "SD-DD-" + suffix, TargetUnit: "运行班组", Content: "加强进水监测并按频次反馈", Issuer: "调度长林工", IssuerUserID: 760, Acceptor: "值班员周宁", AcceptorUserID: 761, Executor: "值班员周宁", ExecutorUserID: 761, Status: "已完成", DueAt: timePtr(now.Add(time.Hour)), AcceptedAt: timePtr(now.Add(-90 * time.Minute)), FinishedAt: timePtr(now.Add(-45 * time.Minute))}
			curDirective := DispatchDirective{}
			if e := tx.Unscoped().Where("plant_id = ? AND directive_no = ?", p.ID, dir.DirectiveNo).Attrs(dir).FirstOrCreate(&curDirective).Error; e != nil {
				return e
			}
			esc := DutyEscalation{PlantID: p.ID, DirectiveID: 0, EscalationNo: "SD-ES-" + suffix, Level: []string{"黄牌", "红牌"}[i%2], Reason: "指令反馈超时，需值班督办", Creator: "值班长王工", CreatorUserID: 770, Status: "督办中"}
			curEscalation := DutyEscalation{}
			if e := tx.Unscoped().Where("plant_id = ? AND escalation_no = ?", p.ID, esc.EscalationNo).Attrs(esc).FirstOrCreate(&curEscalation).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
func timePtr(t time.Time) *time.Time { return &t }
