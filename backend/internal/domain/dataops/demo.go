package dataops

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if e := db.Order("id").Limit(1).Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	var n int64
	if e := db.Model(&DataPipelineSla{}).Where("plant_id = ?", plants[0].ID).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		p := DataPipelineSla{PlantID: plants[0].ID, PipelineCode: "ODS-WATER-DAILY", PipelineName: "日供水数据入湖", Layer: "ODS", SlaMinutes: 30, MinScore: 90, Status: "运行正常"}
		if e := tx.Create(&p).Error; e != nil {
			return e
		}
		t := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
		bad := QualityCheckRun{PlantID: p.PlantID, PipelineID: p.ID, RunNo: "RUN-261220-01", RowCount: 1000, NullRatePct: 8, OnTimePct: 70, Score: 0, Passed: false, ExecutedAt: &t}
		if e := tx.Create(&bad).Error; e != nil {
			return e
		}
		t2 := t.Add(time.Hour)
		good := QualityCheckRun{PlantID: p.PlantID, PipelineID: p.ID, RunNo: "RUN-261220-02", RowCount: 1010, NullRatePct: 1, OnTimePct: 99, Score: 97, Passed: true, ExecutedAt: &t2}
		if e := tx.Create(&good).Error; e != nil {
			return e
		}
		closed := t2.Add(time.Minute)
		inc := QualityIncident{PlantID: p.PlantID, PipelineID: p.ID, RunID: bad.ID, IncidentNo: "DQI-261220-01", RootCause: "空值超标", OwnerName: "数据运维员", RectifyAction: "补齐采集点并校验数据", Verifier: "质量复核员", Status: "已闭环", ClosedAt: &closed}
		if e := tx.Create(&inc).Error; e != nil {
			return e
		}
		approved := closed.Add(time.Minute)
		rel := PipelineRelease{PlantID: p.PlantID, PipelineID: p.ID, ReleaseNo: "DQR-261220-01", Reason: "整改完成且重跑通过，恢复调度", Applicant: "数据运维员", ApplicantUserID: 9001, Approver: "质量复核员", ApproverUserID: 9002, Status: "已解封", ApprovedAt: &approved}
		return tx.Create(&rel).Error
	})
}
