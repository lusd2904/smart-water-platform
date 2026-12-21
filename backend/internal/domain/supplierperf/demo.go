package supplierperf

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
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil {
		return err
	}
	tx := db
	for i, p := range plants {
		code := []string{"SP-WT-001", "SP-WT-002"}[i]
		v := VendorProfile{}
		if err := tx.Unscoped().Where("plant_id = ? AND vendor_code = ?", p.ID, code).Attrs(VendorProfile{PlantID: p.ID, VendorCode: code, VendorName: []string{"清源水务药剂有限公司", "江南管材供应有限公司"}[i], Category: []string{"药剂", "管材"}[i], CreditCode: []string{"91320100MA01SP001A", "91320100MA01SP002B"}[i], Grade: "B", Status: "正常准入"}).FirstOrCreate(&v).Error; err != nil {
			return err
		}
		quarter := time.Now().Format("2006-Q1")
		e := QuarterlyEval{}
		if err := tx.Unscoped().Where("plant_id = ? AND eval_no = ?", p.ID, "SP-EVAL-"+code).Attrs(QuarterlyEval{PlantID: p.ID, VendorID: v.ID, EvalNo: "SP-EVAL-" + code, Quarter: quarter, QualityScore: 88, DeliveryScore: 92, ServiceScore: 86, TotalScore: 88.4, GradeResult: "B", Evaluator: "履约管理员", EvaluatorUserID: 975}).FirstOrCreate(&e).Error; err != nil {
			return err
		}
		b := VendorBlacklist{}
		until := time.Now().AddDate(0, 0, 30)
		if err := tx.Unscoped().Where("plant_id = ? AND case_no = ?", p.ID, "SP-BL-"+code).Attrs(VendorBlacklist{PlantID: p.ID, VendorID: v.ID, CaseNo: "SP-BL-" + code, Reason: "供货批次质量抽检异常", BannedUntil: &until, Applicant: "供应链审查员", ApplicantUserID: 976, Status: "冻结中"}).FirstOrCreate(&b).Error; err != nil {
			return err
		}
		c := QualityClaim{}
		if err := tx.Unscoped().Where("plant_id = ? AND claim_no = ?", p.ID, "SP-CL-"+code).Attrs(QualityClaim{PlantID: p.ID, VendorID: v.ID, ClaimNo: "SP-CL-" + code, IssueDesc: "到货批次与验收标准存在偏差", ClaimAmountYuan: 6800, Proposer: "质量专员", ProposerUserID: 977, Status: "待核销"}).FirstOrCreate(&c).Error; err != nil {
			return err
		}
	}
	return nil
}
