package occhealth

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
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
	var plants []model.Plant
	if e := db.Order("id").Limit(1).Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	p := plants[0]
	now := time.Now()
	past := now.Add(-48 * time.Hour)
	future := now.AddDate(1, 0, 0)
	return db.Transaction(func(tx *gorm.DB) error {
		post := HazardPost{PlantID: p.ID, PostCode: "HSE-CHL-01", PostName: "加氯间巡检岗", HazardFactor: "氯气", LimitVal: 1, Unit: "mg/m³", Status: "超标整改", LastExceedAt: &past}
		if e := tx.Unscoped().Where("plant_id = ? AND post_code = ?", p.ID, post.PostCode).Attrs(post).FirstOrCreate(&post).Error; e != nil {
			return e
		}
		mon := EnvMonitor{PlantID: p.ID, PostID: post.ID, MonitorNo: "OH-MON-001", MeasuredVal: 1.2, Passed: false, SampledAt: &past, Monitor: "监测员林晓", MonitorUserID: 700}
		if e := tx.Unscoped().Where("plant_id = ? AND monitor_no = ?", p.ID, mon.MonitorNo).Attrs(mon).FirstOrCreate(&mon).Error; e != nil {
			return e
		}
		examAt := now.Add(-30 * 24 * time.Hour)
		exam := MedicalExam{PlantID: p.ID, PostID: post.ID, ExamNo: "OH-EX-001", EmployeeName: "周海", EmployeeCode: "EMP-OH-001", ExamType: "在岗期间", Conclusion: "职业禁忌症", Qualification: "锁定调离", ExaminedAt: &examAt, Registrar: "职业健康员陈岚", RegistrarUserID: 701}
		if e := tx.Unscoped().Where("plant_id = ? AND exam_no = ?", p.ID, exam.ExamNo).Attrs(exam).FirstOrCreate(&exam).Error; e != nil {
			return e
		}
		ppe := PPEIssue{PlantID: p.ID, EquipmentCode: "PPE-APR-001", EquipmentName: "正压式空呼", StockQty: 4, ExpiryDate: &future, Status: "在库"}
		if e := tx.Unscoped().Where("plant_id = ? AND equipment_code = ?", p.ID, ppe.EquipmentCode).Attrs(ppe).FirstOrCreate(&ppe).Error; e != nil {
			return e
		}
		log := PPEIssueLog{PlantID: p.ID, PPEIssueID: ppe.ID, IssueNo: "OH-PPE-001", EmployeeName: "值守员吴强", Qty: 1, IssuedAt: &past, Issuer: "安全员赵宁", IssuerUserID: 702}
		return tx.Unscoped().Where("plant_id = ? AND issue_no = ?", p.ID, log.IssueNo).Attrs(log).FirstOrCreate(&log).Error
	})
}
