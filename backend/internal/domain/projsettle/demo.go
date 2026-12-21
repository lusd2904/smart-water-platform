package projsettle

import (
	"fmt"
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
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plants []uint
	if err := db.Table("plants").Order("id").Limit(20).Pluck("id", &plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for _, pid := range plants {
			code := fmt.Sprintf("PS-2026-%03d", pid)
			var p CapitalProject
			if e := tx.Where("plant_id = ? AND project_code = ?", pid, code).First(&p).Error; e == gorm.ErrRecordNotFound {
				p = CapitalProject{PlantID: pid, ProjectCode: code, ProjectName: "清水厂深度处理改造工程", ApprovedBudgetWan: 1200, ApprovedChangeWan: 96, PaidWan: 560, Status: "已决算归档"}
				if e = tx.Create(&p).Error; e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
			var ch DesignChangeOrder
			if e := tx.Where("plant_id = ? AND change_no = ?", pid, code+"-变更一").First(&ch).Error; e == gorm.ErrRecordNotFound {
				at := now.Add(-72 * time.Hour)
				ch = DesignChangeOrder{PlantID: pid, ProjectID: p.ID, ChangeNo: code + "-变更一", Reason: "地下既有管线迁改及设备基础加固", ChangeAmountWan: 96, BoardResolutionNo: "水务董纪〔2026〕01号", Proposer: "工程管理部李工", ProposerUserID: 900001, Approver: "分管负责人周主任", ApproverUserID: 900002, Status: "已审定", ApprovedAt: &at}
				if e = tx.Create(&ch).Error; e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
			var s FinalSettlement
			if e := tx.Where("plant_id = ? AND settle_no = ?", pid, code+"-决算").First(&s).Error; e == gorm.ErrRecordNotFound {
				at := now.Add(-24 * time.Hour)
				s = FinalSettlement{PlantID: pid, ProjectID: p.ID, SettleNo: code + "-决算", SubmittedWan: 800, AuditedWan: 760, ReductionRatePct: 5, AuditFirm: "华衡工程造价咨询有限公司", Submitter: "施工单位赵工", SubmitterUserID: 900003, FinalApprover: "财务审计部陈主任", FinalApproverUserID: 900004, Status: "已审定", ApprovedAt: &at}
				if e = tx.Create(&s).Error; e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
			var pay SettlePayment
			if e := tx.Where("plant_id = ? AND idempotency_key = ?", pid, code+"-PAY-01").First(&pay).Error; e == gorm.ErrRecordNotFound {
				at := now.Add(-12 * time.Hour)
				pay = SettlePayment{PlantID: pid, ProjectID: p.ID, SettlementID: s.ID, IdempotencyKey: code + "-PAY-01", PayAmountWan: 560, Handler: "资金科王会计", HandlerUserID: 900005, Approver: "财务科孙科长", ApproverUserID: 900006, Status: "已拨付", PaidAt: &at}
				if e = tx.Create(&pay).Error; e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
		}
		return nil
	})
}
