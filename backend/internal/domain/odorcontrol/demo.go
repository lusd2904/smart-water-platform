package odorcontrol

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []struct{ ID uint }
	if e := db.Table("plants").Select("id").Limit(8).Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	now := time.Now()
	var n int64
	db.Model(&OdorUnit{}).Count(&n)
	if n == 0 {
		for i, p := range plants {
			u := OdorUnit{PlantID: p.ID, UnitCode: fmt.Sprintf("OD-%03d", i+1), UnitName: []string{"生物滤池除臭单元", "活性炭吸附箱", "酸碱喷淋塔"}[i%3], ProcessType: []string{"生物滤池", "活性炭吸附", "酸碱喷淋"}[i%3], Status: "正常运行"}
			if i%3 == 2 {
				u.Status = "超标待处置"
			}
			if e := db.Create(&u).Error; e != nil {
				return e
			}
		}
	}
	var units []OdorUnit
	if e := db.Order("id").Find(&units).Error; e != nil {
		return e
	}
	db.Model(&MonitorLog{}).Count(&n)
	if n == 0 {
		for i, u := range units {
			m := MonitorLog{PlantID: u.PlantID, UnitID: u.ID, LogNo: fmt.Sprintf("OD-M-%03d", i+1), H2SMgM3: 0.012, NH3MgM3: 0.42, OdorDimensionless: 6, Passed: true, MonitoredAt: now.Add(-time.Hour)}
			if u.Status == "超标待处置" {
				m.H2SMgM3 = .052
				m.Passed = false
				m.FailReason = "硫化氢超过厂界限值 0.03 mg/m³"
			}
			if e := db.Create(&m).Error; e != nil {
				return e
			}
		}
	}
	db.Model(&CarbonReplace{}).Count(&n)
	if n == 0 {
		for i, u := range units {
			st := "已验收"
			if u.Status == "超标待处置" {
				st = "待更换"
			}
			r := CarbonReplace{PlantID: u.PlantID, UnitID: u.ID, OrderNo: fmt.Sprintf("CR-%03d", i+1), CertNo: map[bool]string{true: "填料合格证", false: ""}[st == "已验收"], Operator: "设施运维员", Verifier: map[bool]string{true: "环保复核员", false: ""}[st == "已验收"], Status: st, CreatedAt: now.Add(-48 * time.Hour)}
			if st == "已验收" {
				v := now.Add(-24 * time.Hour)
				r.VerifiedAt = &v
			}
			if e := db.Create(&r).Error; e != nil {
				return e
			}
		}
	}
	db.Model(&OdorComplaint{}).Count(&n)
	if n == 0 {
		for i, u := range units {
			c := OdorComplaint{PlantID: u.PlantID, UnitID: u.ID, ComplaintNo: fmt.Sprintf("OC-%03d", i+1), LocationDesc: []string{"厂界东侧居民区", "厂界北侧道路"}[i%2], Handler: "环境运维员", Status: "待处置"}
			if i%2 == 1 {
				c.MeasureDesc = "已完成管线密闭及周边清洗，复核无明显异味"
				c.Satisfaction = "基本满意"
				c.Reviewer = "环保专员"
				c.Status = "已闭环"
				v := now.Add(-time.Hour)
				c.ClosedAt = &v
			}
			if e := db.Create(&c).Error; e != nil {
				return e
			}
		}
	}
	return nil
}
