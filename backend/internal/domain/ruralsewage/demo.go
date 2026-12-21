package ruralsewage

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
	if len(plants) == 0 {
		return nil
	}
	now := time.Now()
	for i, p := range plants {
		code := []string{"RS-QY-001", "RS-NX-002"}[i]
		status := "停运整改"
		if i == 1 {
			status = "正常运行"
		}
		site := RuralSewageSite{}
		if err := db.Unscoped().Where("plant_id = ? AND site_code = ?", p.ID, code).Attrs(RuralSewageSite{PlantID: p.ID, SiteCode: code, TownName: []string{"清源镇", "南溪镇"}[i], VillageName: []string{"青禾村", "南溪村"}[i], ProcessType: []string{"A2O微动力", "人工湿地"}[i], DesignM3Day: []float64{120, 85}[i], VendorName: []string{"清禾水务运维", "绿溪环境服务"}[i], MonthlyFeeYuan: []float64{6800, 5200}[i], Status: status}).FirstOrCreate(&site).Error; err != nil {
			return err
		}
		addInspect := func(no string, passed, power bool, at time.Time, inspector string, uid uint) error {
			cod, nh := 42.0, 8.5
			if !passed {
				cod, nh = 67.4, 17.2
			}
			x := SiteInspectLog{}
			return db.Unscoped().Where("plant_id = ? AND log_no = ?", p.ID, no).Attrs(SiteInspectLog{PlantID: p.ID, SiteID: site.ID, LogNo: no, PowerOnline: power, EffluentCod: cod, EffluentNh3n: nh, Passed: passed, Inspector: inspector, InspectorUserID: uid, InspectedAt: &at}).FirstOrCreate(&x).Error
		}
		if err := addInspect("巡检-"+code+"-01", false, true, now.Add(-48*time.Hour), "巡检员周宁", uint(730+i)); err != nil {
			return err
		}
		if err := addInspect("巡检-"+code+"-02", true, true, now.Add(-24*time.Hour), "复检员陈晓", uint(740+i)); err != nil {
			return err
		}
		if i == 0 {
			d := VendorDeduction{}
			if e := db.Unscoped().Where("plant_id = ? AND site_id = ? AND period_month = ?", p.ID, site.ID, now.Format("2006-01")).Attrs(VendorDeduction{PlantID: p.ID, SiteID: site.ID, PeriodMonth: now.Format("2006-01"), BaseFeeYuan: site.MonthlyFeeYuan, FailCount: 1, DeductYuan: round2(site.MonthlyFeeYuan * .15), PayableYuan: round2(site.MonthlyFeeYuan - round2(site.MonthlyFeeYuan*.15)), Calculator: "托管核算员林岚", CalculatorUserID: 751, Status: "待复核"}).FirstOrCreate(&d).Error; e != nil {
				return e
			}
		}
		r := SiteResumeOrder{}
		if e := db.Unscoped().Where("plant_id = ? AND order_no = ?", p.ID, "复运申请-"+code).Attrs(SiteResumeOrder{PlantID: p.ID, SiteID: site.ID, OrderNo: "复运申请-" + code, RepairDesc: "完成曝气设备检修并开展出水复检", Applicant: "站点负责人许明", ApplicantUserID: 761, Status: "待复核"}).FirstOrCreate(&r).Error; e != nil {
			return e
		}
	}
	return nil
}
