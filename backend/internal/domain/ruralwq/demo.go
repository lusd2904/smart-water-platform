package ruralwq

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
	if e := db.Order("id").Limit(2).Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	now := time.Now()
	for i, p := range plants {
		code := []string{"RW-QH-001", "RW-NX-002"}[i]
		w := RuralWaterWorks{}
		if e := db.Where("plant_id = ? AND works_code = ?", p.ID, code).First(&w).Error; e != nil {
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			status := "超标停供"
			if i == 1 {
				status = "应急保障中"
			}
			w = RuralWaterWorks{PlantID: p.ID, WorksCode: code, TownName: []string{"清源镇", "南溪镇"}[i], VillageName: []string{"青禾村", "南溪村"}[i], ScaleType: "千人以上", DesignM3Day: 680, CoveredPop: 2360, DisinfectMode: "次氯酸钠连续投加", Status: status}
			if e = db.Create(&w).Error; e != nil {
				return e
			}
		}
		findSample := func(point string, passed bool, at time.Time) (DisinfectSample, error) {
			var s DisinfectSample
			e := db.Where("works_id = ? AND sample_point = ? AND passed = ?", w.ID, point, passed).First(&s).Error
			if errors.Is(e, gorm.ErrRecordNotFound) {
				s = DisinfectSample{PlantID: p.ID, WorksID: w.ID, SamplePoint: point, ResidualChlorine: .08, TurbidityNTU: .42, ColiformMPN: 0, Analyst: "水质员林晓", AnalystUserID: uint(700 + i), Passed: passed, SampledAt: &at}
				if !passed {
					s.ResidualChlorine = .02
				}
				e = db.Create(&s).Error
			}
			return s, e
		}
		bad, e := findSample("村口末梢取水点", false, now.Add(-4*time.Hour))
		if e != nil {
			return e
		}
		good, e := findSample("学校供水末梢复检点", true, now.Add(-time.Hour))
		if e != nil {
			return e
		}
		truck := EmergencyTruckOrder{}
		if e = db.Where("plant_id = ? AND order_no = ?", p.ID, "TRK-2026-"+code).First(&truck).Error; e != nil {
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			truck = EmergencyTruckOrder{PlantID: p.ID, WorksID: w.ID, OrderNo: "TRK-2026-" + code, AffectedPop: w.CoveredPop, TruckPlate: "苏A·WQ70", WaterTon: 5, Dispatcher: "调度员周宁", DispatcherUserID: 900, Status: "已送达签收", Receiver: "村干部李梅", ReceiverUserID: 901, ReceivedAt: ptrTime(now.Add(-30 * time.Minute))}
			if e = db.Create(&truck).Error; e != nil {
				return e
			}
		}
		review := WorksRestoreReview{}
		if e = db.Where("plant_id = ? AND review_no = ?", p.ID, "RST-2026-"+code).First(&review).Error; e != nil {
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			review = WorksRestoreReview{PlantID: p.ID, WorksID: w.ID, ReviewNo: "RST-2026-" + code, RectifyMeasure: "已校准加氯泵并冲洗末梢管网，连续复测合格", Applicant: "厂站负责人陈工", ApplicantUserID: 910, RetestSampleID: good.ID, Status: "待复核"}
			if e = db.Create(&review).Error; e != nil {
				return e
			}
		}
		approved := WorksRestoreReview{}
		if e = db.Where("plant_id = ? AND review_no = ?", p.ID, "RST-OK-2026-"+code).First(&approved).Error; e != nil {
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			approved = WorksRestoreReview{PlantID: p.ID, WorksID: w.ID, ReviewNo: "RST-OK-2026-" + code, RectifyMeasure: "完成加氯设备校准和末梢管网冲洗，复检合格后双签复供", Applicant: "厂站负责人赵敏", ApplicantUserID: 912, Approver: "水务平台主管孙工", ApproverUserID: 913, RetestSampleID: good.ID, Status: "已准予复供", ApprovedAt: ptrTime(now.Add(-20 * time.Minute))}
			if e = db.Create(&approved).Error; e != nil {
				return e
			}
		}
		_ = bad
	}
	return nil
}
func ptrTime(t time.Time) *time.Time { return &t }
