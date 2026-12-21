package waterinstall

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
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		for i, p := range plants {
			appNo := []string{"WI-QY-001", "WI-NX-002"}[i]
			status := "设计施工中"
			if i == 1 {
				status = "待勘察"
			}
			var app InstallApplication
			seed := InstallApplication{PlantID: p.ID, AppNo: appNo, ApplicantName: []string{"清源便利店", "南溪居民李女士"}[i], UserType: []string{"小微企业", "居民"}[i], CaliberDN: 50, Address: []string{"清源路18号", "南溪街6号"}[i], Creator: []string{"受理员林岚", "受理员周宁"}[i], CreatorUserID: uint(810 + i), Status: status}
			if err := tx.Unscoped().Where("plant_id = ? AND app_no = ?", p.ID, appNo).Attrs(seed).FirstOrCreate(&app).Error; err != nil {
				return err
			}
			if i == 0 {
				at := time.Now().Add(-2 * time.Hour)
				s := SiteSurvey{}
				ss := SiteSurvey{PlantID: p.ID, AppID: app.ID, SurveyNo: "SV-" + appNo, PipeLengthM: 46, PlanSummary: "沿道路东侧铺设入户支管，设置独立计量点", Surveyor: "勘察员陈工", SurveyorUserID: 821, Reviewer: "审核员赵工", ReviewerUserID: 822, Status: "已通过", SurveyedAt: &at, ReviewedAt: &at}
				if err := tx.Unscoped().Where("plant_id = ? AND survey_no = ?", p.ID, ss.SurveyNo).Attrs(ss).FirstOrCreate(&s).Error; err != nil {
					return err
				}
				acc := ConnectAcceptance{}
				as := ConnectAcceptance{PlantID: p.ID, AppID: app.ID, AcceptNo: "AC-" + appNo, PressureMpa: .68, PressurePassed: true, FlushTurbidityNTU: .42, QualityPassed: true, MeterNo: "M74-0018", Submitter: "施工员吴工", SubmitterUserID: 831, Status: "待验收", SubmittedAt: &at}
				if err := tx.Unscoped().Where("plant_id = ? AND accept_no = ?", p.ID, as.AcceptNo).Attrs(as).FirstOrCreate(&acc).Error; err != nil {
					return err
				}
				fee := FeeExemption{}
				fs := FeeExemption{PlantID: p.ID, AppID: app.ID, ExemptNo: "EX-" + appNo, OuterLineYuan: 3200, Reason: "符合小微企业三零服务政策", Applicant: "企业经办人王女士", ApplicantUserID: 841, Status: "待核销"}
				if err := tx.Unscoped().Where("plant_id = ? AND exempt_no = ?", p.ID, fs.ExemptNo).Attrs(fs).FirstOrCreate(&fee).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
