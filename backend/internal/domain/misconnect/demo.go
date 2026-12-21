package misconnect

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入演示数据；仅供启动打磨流程显式调用。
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
		now := time.Now()
		for _, p := range plants {
			// 点位一：待整改。
			foundA := now.Add(-72 * time.Hour)
			codeA := fmt.Sprintf("MC-PT-%d-A", p.ID)
			pa := MisconnectPoint{}
			if err := tx.Unscoped().Where("point_code = ?", codeA).Attrs(MisconnectPoint{PlantID: p.ID, PointCode: codeA, Location: "沿河路与解放路交叉口东侧检查井", MixType: "污入雨", Severity: "严重", SourceUnit: "沿河路沿街餐饮商户", FoundAt: &foundA, Reporter: "管网巡检员", ReporterUserID: 7701, Status: PointPending}).FirstOrCreate(&pa).Error; err != nil {
				return err
			}
			// 点位二：整改完工待复检，已有合格复检待异人销号。
			foundB := now.Add(-96 * time.Hour)
			codeB := fmt.Sprintf("MC-PT-%d-B", p.ID)
			pb := MisconnectPoint{}
			if err := tx.Unscoped().Where("point_code = ?", codeB).Attrs(MisconnectPoint{PlantID: p.ID, PointCode: codeB, Location: "城东小区北门雨水篦子下游", MixType: "雨入污", Severity: "一般", SourceUnit: "城东花园物业", FoundAt: &foundB, Reporter: "管网巡检员", ReporterUserID: 7701, Status: PointWorking}).FirstOrCreate(&pb).Error; err != nil {
				return err
			}
			orderNo := fmt.Sprintf("MC-RF-%d-B", p.ID)
			finished := now.Add(-3 * time.Hour)
			rb := MisconnectRectify{}
			if err := tx.Unscoped().Where("order_no = ?", orderNo).Attrs(MisconnectRectify{PlantID: p.ID, PointID: pb.ID, OrderNo: orderNo, PlanDesc: "新建雨水立管并封堵原污水接口", Contractor: "市政管网工程队", Creator: "整改责任人", CreatorUserID: 7702, FinishedAt: &finished, Status: RectRecheck}).FirstOrCreate(&rb).Error; err != nil {
				return err
			}
			recheckNo := fmt.Sprintf("MC-RC-%d-B", p.ID)
			checked := now.Add(-2 * time.Hour)
			cb := MisconnectRecheck{}
			if err := tx.Unscoped().Where("recheck_no = ?", recheckNo).Attrs(MisconnectRecheck{PlantID: p.ID, PointID: pb.ID, RectifyID: rb.ID, RecheckNo: recheckNo, Passed: true, TurbidityNtu: 3.2, CodMgL: 28, CheckedAt: &checked, Checker: "水质检测员", CheckerUserID: 7703, Status: CheckPending}).FirstOrCreate(&cb).Error; err != nil {
				return err
			}
			// 涉排施工保护：待交底、停工整改各一例。
			for i, spec := range []struct {
				code, name, zone string
				briefed          bool
				settle, limit    float64
				status           string
			}{
				{fmt.Sprintf("MC-PR-%d-A", p.ID), "滨江大道地铁接驳段基坑开挖", "DN1200 污水干管 K2+300 至 K2+560", false, 0, 30, ProtBrief},
				{fmt.Sprintf("MC-PR-%d-B", p.ID), "科创路燃气管线改迁工程", "DN800 雨水干管 K0+120 至 K0+340", true, 36.5, 30, ProtStopped},
			} {
				checkedAt := now.Add(-time.Duration(i+1) * time.Hour)
				pr := ThirdPartyProtect{}
				attrs := ThirdPartyProtect{PlantID: p.ID, ProjectCode: spec.code, ProjectName: spec.name, PipeZone: spec.zone, Briefed: spec.briefed, SettlementMm: spec.settle, LimitMm: spec.limit, Creator: "涉排施工协管员", CreatorUserID: 7704, Status: spec.status}
				if spec.briefed {
					attrs.UpdatedCheckAt = &checkedAt
					attrs.LastMonitor = "沉降监测员"
					attrs.LastMonitorUserID = 7706
				}
				if spec.status == ProtStopped {
					stopAt := checkedAt
					attrs.LastStopAt = &stopAt
				}
				if err := tx.Unscoped().Where("project_code = ?", spec.code).Attrs(attrs).FirstOrCreate(&pr).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
